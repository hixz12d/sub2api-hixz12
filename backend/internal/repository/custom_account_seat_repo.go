package repository

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const accountSeatLockClass = 731205

type accountSeatRepository struct {
	db *sql.DB
}

func NewAccountSeatRepository(db *sql.DB) service.AccountSeatRepository {
	return &accountSeatRepository{db: db}
}

type seatQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func eachSeatRow(ctx context.Context, q seatQueryer, scan func(*sql.Rows) error, query string, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (r *accountSeatRepository) ListGroups(ctx context.Context) ([]service.SeatGroup, error) {
	out := []service.SeatGroup{}
	err := eachSeatRow(ctx, r.db, func(rows *sql.Rows) error {
		var g service.SeatGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Mode, &g.Accounts); err != nil {
			return err
		}
		out = append(out, g)
		return nil
	}, `
		SELECT g.id, g.name, COALESCE(sg.mode, 'off'),
		       (SELECT COUNT(*) FROM account_groups ag JOIN accounts a ON a.id = ag.account_id
		        WHERE ag.group_id = g.id AND a.deleted_at IS NULL)
		FROM groups g LEFT JOIN account_seat_groups sg ON sg.group_id = g.id
		WHERE g.deleted_at IS NULL AND g.platform = 'anthropic'
		ORDER BY g.id`)
	return out, err
}

func (r *accountSeatRepository) SetMode(ctx context.Context, groupID int64, mode string) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO account_seat_groups (group_id, mode) VALUES ($1, $2)
		ON CONFLICT (group_id) DO UPDATE SET mode = EXCLUDED.mode, updated_at = NOW()`, groupID, mode)
	return err
}

func seatFloat(v sql.NullString) float64 {
	f, err := strconv.ParseFloat(v.String, 64)
	if err != nil || f < 0 {
		return 0
	}
	return f
}

func loadSeatState(ctx context.Context, q seatQueryer, groupID int64) (*service.SeatState, error) {
	state := &service.SeatState{Accounts: []*service.SeatAccount{}}
	now := time.Now()
	err := eachSeatRow(ctx, q, func(rows *sql.Rows) error {
		a := &service.SeatAccount{}
		var status string
		var limited, sessionEnd, deadSince sql.NullTime
		var session, weekly, weeklyReset sql.NullString
		if err := rows.Scan(&a.ID, &a.Name, &status, &a.Schedulable, &limited, &session, &sessionEnd,
			&weekly, &weeklyReset, &a.Role, &a.Locked, &a.Capacity, &deadSince); err != nil {
			return err
		}
		a.Active = status == service.StatusActive
		if limited.Valid && limited.Time.After(now) {
			a.LimitedTill = &limited.Time
		}
		if deadSince.Valid {
			a.DeadSince = &deadSince.Time
		}
		// 窗口已经重置的读数作废。
		if sessionEnd.Valid && sessionEnd.Time.After(now) {
			a.Session, a.SessionEnd = seatFloat(session), &sessionEnd.Time
		}
		if reset := time.Unix(int64(seatFloat(weeklyReset)), 0); reset.After(now) {
			a.Weekly, a.WeeklyReset = seatFloat(weekly), &reset
		}
		state.Accounts = append(state.Accounts, a)
		return nil
	}, `
		SELECT a.id, a.name, a.status, a.schedulable,
		       GREATEST(a.rate_limit_reset_at, a.overload_until, a.temp_unschedulable_until),
		       a.extra->>'session_window_utilization', a.session_window_end,
		       a.extra->>'passive_usage_7d_utilization', a.extra->>'passive_usage_7d_reset',
		       COALESCE(sa.role, ''), COALESCE(sa.locked, FALSE), COALESCE(sa.weekly_capacity, 0), sa.dead_since
		FROM account_groups ag
		JOIN accounts a ON a.id = ag.account_id AND a.deleted_at IS NULL AND a.platform = 'anthropic'
		LEFT JOIN account_seat_accounts sa ON sa.group_id = ag.group_id AND sa.account_id = a.id
		WHERE ag.group_id = $1 ORDER BY a.id`, groupID)
	if err != nil {
		return nil, err
	}
	err = eachSeatRow(ctx, q, func(rows *sql.Rows) error {
		s := &service.Seat{}
		if err := rows.Scan(&s.UserID, &s.AccountID, &s.Position, &s.Locked, &s.CreatedAt); err != nil {
			return err
		}
		state.Seats = append(state.Seats, s)
		return nil
	}, `SELECT user_id, account_id, position, locked, created_at FROM account_seats
		WHERE group_id = $1 ORDER BY user_id, position`, groupID)
	return state, err
}

func (r *accountSeatRepository) LoadState(ctx context.Context, groupID int64) (*service.SeatState, error) {
	return loadSeatState(ctx, r.db, groupID)
}

func (r *accountSeatRepository) LoadSessionUsage(ctx context.Context, accountIDs []int64) (map[int64]map[int64]float64, error) {
	out := map[int64]map[int64]float64{}
	err := eachSeatRow(ctx, r.db, func(rows *sql.Rows) error {
		return scanSeatCost(rows, out)
	}, `
		SELECT a.id, u.user_id, u.cost FROM accounts a
		CROSS JOIN LATERAL (
			SELECT CASE WHEN us.role = 'admin' THEN 0 ELSE l.user_id END AS user_id, SUM(l.total_cost)::float8 AS cost
			FROM usage_logs l LEFT JOIN users us ON us.id = l.user_id
			WHERE l.account_id = a.id AND l.created_at >= a.session_window_end - INTERVAL '5 hours'
			GROUP BY 1) u
		WHERE a.id = ANY($1)`, pq.Array(accountIDs))
	return out, err
}

// LoadCycleUsage 只接受 7 天周期还没重置的账号，调用方负责筛选。
func (r *accountSeatRepository) LoadCycleUsage(ctx context.Context, accountIDs []int64) (map[int64]map[int64]float64, error) {
	out := map[int64]map[int64]float64{}
	err := eachSeatRow(ctx, r.db, func(rows *sql.Rows) error {
		return scanSeatCost(rows, out)
	}, `
		SELECT a.id, c.user_id, c.cost FROM accounts a
		CROSS JOIN LATERAL (
			SELECT l.user_id, SUM(l.total_cost)::float8 AS cost FROM usage_logs l
			WHERE l.account_id = a.id
			  AND l.created_at >= to_timestamp((a.extra->>'passive_usage_7d_reset')::float8) - INTERVAL '7 days'
			GROUP BY l.user_id) c
		WHERE a.id = ANY($1)
		  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = c.user_id AND u.role = 'admin')`, pq.Array(accountIDs))
	return out, err
}

func scanSeatCost(rows *sql.Rows, out map[int64]map[int64]float64) error {
	var outer, inner int64
	var cost float64
	if err := rows.Scan(&outer, &inner, &cost); err != nil {
		return err
	}
	if out[outer] == nil {
		out[outer] = map[int64]float64{}
	}
	out[outer][inner] = cost
	return nil
}

func (r *accountSeatRepository) LoadUsage(ctx context.Context, groupID, extraUserID int64, wide bool) (*service.SeatUsage, error) {
	usage := &service.SeatUsage{
		Users: map[int64]*service.SeatDemand{}, Known: map[int64]bool{},
		Affinity: map[int64]map[int64]float64{}, Capacity: map[int64]float64{},
		Met: map[int64]map[int64]bool{},
	}
	var ids []int64
	if err := eachSeatRow(ctx, r.db, func(rows *sql.Rows) error {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
		usage.Known[id] = true
		return nil
	}, `
		SELECT user_id FROM account_seats WHERE group_id = $1
		UNION SELECT $2::bigint WHERE $2::bigint > 0
		UNION SELECT k.user_id FROM api_keys k JOIN groups g ON g.id = k.group_id
		WHERE k.deleted_at IS NULL AND k.last_used_at >= NOW() - INTERVAL '14 days'
		  AND (g.id = $1 OR ($3 AND g.platform = 'anthropic' AND g.deleted_at IS NULL
		       AND EXISTS (SELECT 1 FROM users u WHERE u.id = k.user_id AND u.role <> 'admin')))`,
		groupID, extraUserID, wide); err != nil {
		return nil, err
	}
	if err := eachSeatRow(ctx, r.db, func(rows *sql.Rows) error {
		var id int64
		d := &service.SeatDemand{}
		var last sql.NullTime
		if err := rows.Scan(&id, &d.Email, &d.Username, &d.Admin, &d.Week, &d.PrevWeek, &last); err != nil {
			return err
		}
		d.LastUsed = last.Time
		usage.Users[id] = d
		return nil
	}, `
		SELECT u.id, u.email, u.username, u.role = 'admin', d.week, d.prev, GREATEST(d.last, k.last)
		FROM users u
		CROSS JOIN LATERAL (
			SELECT COALESCE(SUM(l.total_cost) FILTER (WHERE l.created_at >= NOW() - INTERVAL '7 days'), 0)::float8 AS week,
			       COALESCE(SUM(l.total_cost) FILTER (WHERE l.created_at < NOW() - INTERVAL '7 days'), 0)::float8 AS prev,
			       MAX(l.created_at) AS last
			FROM usage_logs l
			WHERE l.user_id = u.id AND l.created_at >= NOW() - INTERVAL '14 days'
			  AND (l.group_id = $2 OR (u.role <> 'admin'
			       AND l.group_id IN (SELECT id FROM groups WHERE platform = 'anthropic')))) d
		LEFT JOIN LATERAL (
			SELECT MAX(last_used_at) AS last FROM api_keys
			WHERE user_id = u.id AND group_id = $2 AND deleted_at IS NULL) k ON TRUE
		WHERE u.id = ANY($1) AND u.deleted_at IS NULL AND u.status = 'active'`, pq.Array(ids), groupID); err != nil {
		return nil, err
	}
	if err := eachSeatRow(ctx, r.db, func(rows *sql.Rows) error {
		return scanSeatCost(rows, usage.Affinity)
	}, `
		SELECT l.user_id, l.account_id, SUM(l.total_cost)::float8 FROM usage_logs l
		WHERE l.account_id IN (SELECT account_id FROM account_groups WHERE group_id = $1)
		  AND l.created_at >= NOW() - INTERVAL '3 days'
		GROUP BY 1, 2`, groupID); err != nil {
		return nil, err
	}
	// 账号见过的人数按全部历史累计，不限分组和时间。
	if err := eachSeatRow(ctx, r.db, func(rows *sql.Rows) error {
		var accountID, userID int64
		if err := rows.Scan(&accountID, &userID); err != nil {
			return err
		}
		if usage.Met[accountID] == nil {
			usage.Met[accountID] = map[int64]bool{}
		}
		usage.Met[accountID][userID] = true
		return nil
	}, `
		SELECT DISTINCT l.account_id, l.user_id FROM usage_logs l
		WHERE l.account_id IN (SELECT account_id FROM account_groups WHERE group_id = $1)
		  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = l.user_id AND u.role = 'admin')`, groupID); err != nil {
		return nil, err
	}
	err := eachSeatRow(ctx, r.db, func(rows *sql.Rows) error {
		var id int64
		var weekly, reset sql.NullString
		if err := rows.Scan(&id, &weekly, &reset); err != nil {
			return err
		}
		// 用量太少时百分比误差大，沿用之前的估算。
		ratio, end := seatFloat(weekly), time.Unix(int64(seatFloat(reset)), 0)
		if ratio < 0.05 || !end.After(time.Now()) {
			return nil
		}
		usage.Capacity[id] = ratio
		return nil
	}, `
		SELECT a.id, a.extra->>'passive_usage_7d_utilization', a.extra->>'passive_usage_7d_reset'
		FROM account_groups ag JOIN accounts a ON a.id = ag.account_id AND a.deleted_at IS NULL
		WHERE ag.group_id = $1`, groupID)
	if err != nil {
		return nil, err
	}
	cycling := make([]int64, 0, len(usage.Capacity))
	for id := range usage.Capacity {
		cycling = append(cycling, id)
	}
	if usage.Cycle, err = r.LoadCycleUsage(ctx, cycling); err != nil {
		return nil, err
	}
	for id, ratio := range usage.Capacity {
		var cost float64
		var added bool
		if err := r.db.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(l.total_cost), 0)::float8, a.created_at > w.start
			FROM accounts a
			CROSS JOIN LATERAL (SELECT to_timestamp((a.extra->>'passive_usage_7d_reset')::float8) - INTERVAL '7 days' AS start) w
			LEFT JOIN usage_logs l ON l.account_id = a.id AND l.created_at >= w.start
			WHERE a.id = $1 GROUP BY a.created_at, w.start`,
			id).Scan(&cost, &added); err != nil {
			return nil, err
		}
		lowest := 100.0
		if added {
			// 本周期中途才添加的账号，之前在别处的用量算不进来，估算会偏低。
			lowest = service.SeatDefaultWeeklyUSD
		}
		usage.Capacity[id] = float64(int64(min(max(cost/ratio, lowest), 5000)))
	}
	return usage, nil
}

func (r *accountSeatRepository) Update(ctx context.Context, groupID int64, fn func(*service.SeatState) (bool, error)) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// 主备两个实例都会计算名单，用分组锁串行。
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1::int, ($2::bigint % 2147483647)::int)`, accountSeatLockClass, groupID); err != nil {
		return err
	}
	state, err := loadSeatState(ctx, tx, groupID)
	if err != nil {
		return err
	}
	changed, err := fn(state)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	for _, table := range []string{"account_seats", "account_seat_accounts"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE group_id = $1`, groupID); err != nil {
			return err
		}
	}
	for _, a := range state.Accounts {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO account_seat_accounts (group_id, account_id, role, locked, weekly_capacity, dead_since)
			VALUES ($1, $2, $3, $4, $5, $6)`, groupID, a.ID, a.Role, a.Locked, a.Capacity, a.DeadSince); err != nil {
			return err
		}
	}
	for _, s := range state.Seats {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO account_seats (group_id, user_id, account_id, position, locked, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)`, groupID, s.UserID, s.AccountID, s.Position, s.Locked, s.CreatedAt); err != nil {
			return err
		}
	}
	for _, e := range state.Events {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO account_seat_events (group_id, user_id, account_id, action) VALUES ($1, $2, $3, $4)`,
			groupID, e.UserID, e.AccountID, e.Action); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *accountSeatRepository) ListEvents(ctx context.Context, groupID int64, limit int) ([]service.SeatEvent, error) {
	out := []service.SeatEvent{}
	err := eachSeatRow(ctx, r.db, func(rows *sql.Rows) error {
		var e service.SeatEvent
		if err := rows.Scan(&e.ID, &e.UserID, &e.AccountID, &e.Action, &e.CreatedAt); err != nil {
			return err
		}
		out = append(out, e)
		return nil
	}, `SELECT id, user_id, account_id, action, created_at FROM account_seat_events
		WHERE group_id = $1 ORDER BY id DESC LIMIT $2`, groupID, limit)
	return out, err
}
