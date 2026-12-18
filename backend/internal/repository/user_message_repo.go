package repository

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type userMessageRepository struct {
	db *sql.DB
}

func NewUserMessageRepository(db *sql.DB) service.UserMessageRepository {
	return &userMessageRepository{db: db}
}

// $1、$2 始终来自登录主体。管理员共用收件箱，普通用户只能进入自己的主题。
const messageParticipants = `
	JOIN users actor ON actor.id = $1 AND actor.deleted_at IS NULL AND actor.status = 'active'
		AND actor.role = CASE WHEN $2::boolean THEN 'admin' ELSE 'user' END
		AND u.deleted_at IS NULL AND u.role = 'user'
		AND ($2 OR u.id = actor.id)`

const messageThreads = `
	FROM user_message_threads t
	JOIN users u ON u.id = t.user_id` + messageParticipants

const messageThreadQuery = `
	SELECT t.id, t.title, t.last_message_id, latest.created_at, u.id AS user_id, u.email, u.username,
	       (SELECT COUNT(*) FROM user_messages m
	        WHERE m.thread_id = t.id AND m.from_admin = (NOT $2) AND m.read_at IS NULL) AS unread` +
	messageThreads + `
	JOIN user_messages latest ON latest.id = t.last_message_id AND latest.thread_id = t.id`

func scanMessageThread(rows *sql.Rows, admin bool, thread *service.MessageThread, extra ...any) error {
	var user service.MessageRecipient
	dest := []any{&thread.ID, &thread.Title, &thread.LastMessageID, &thread.UpdatedAt,
		&user.ID, &user.Email, &user.Username, &thread.Unread}
	if err := rows.Scan(append(dest, extra...)...); err != nil {
		return err
	}
	if admin {
		thread.User = &user
	}
	return nil
}

// 把不含游标的上界转换成索引可直接使用的范围，首页不设上限。
func messagePageUpperBound(before int64) int64 {
	if before == 0 {
		return math.MaxInt64
	}
	return before - 1
}

func (r *userMessageRepository) List(ctx context.Context, actor service.MessageActor, userID, before int64) (*service.ThreadPage, error) {
	rows, err := r.db.QueryContext(ctx, messageThreadQuery+`
		WHERE ($3::bigint = 0 OR t.user_id = $3) AND t.last_message_id <= $4
		ORDER BY t.last_message_id DESC LIMIT $5`,
		actor.ID, actor.Admin, userID, messagePageUpperBound(before), service.MessagePageSize+1)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	page := &service.ThreadPage{Items: make([]service.MessageThread, 0, service.MessagePageSize)}
	for rows.Next() {
		if len(page.Items) == service.MessagePageSize {
			page.HasMore = true
			break
		}
		var thread service.MessageThread
		if err := scanMessageThread(rows, actor.Admin, &thread); err != nil {
			return nil, err
		}
		page.Items = append(page.Items, thread)
	}
	return page, rows.Err()
}

func (r *userMessageRepository) Unread(ctx context.Context, actor service.MessageActor) (*service.MessageUnread, error) {
	// 只统计收件侧尚未读的记录。最新未读可能在已有回复的主题中。
	var unread service.MessageUnread
	err := r.db.QueryRowContext(ctx, `
		SELECT counts.n, COALESCE(counts.latest_id, 0), COALESCE(latest.thread_id, 0)
		FROM (
			SELECT COUNT(*) AS n, MAX(m.id) AS latest_id`+messageThreads+`
			JOIN user_messages m ON m.thread_id = t.id
			WHERE m.from_admin = (NOT $2) AND m.read_at IS NULL
		) counts
		LEFT JOIN user_messages latest ON latest.id = counts.latest_id`,
		actor.ID, actor.Admin).Scan(&unread.Count, &unread.LatestID, &unread.ThreadID)
	return &unread, err
}

func (r *userMessageRepository) Detail(ctx context.Context, actor service.MessageActor, threadID, before int64) (*service.MessagePage, error) {
	// 同一快照读取主题和当前页，未读数只算一次。空页也返回可见的主题。
	rows, err := r.db.QueryContext(ctx, `
		WITH thread AS MATERIALIZED (`+messageThreadQuery+` WHERE t.id = $3)
		SELECT thread.*, COALESCE(m.id, 0), COALESCE(m.from_admin, false), COALESCE(m.body, ''),
		       COALESCE(m.created_at, thread.created_at), m.read_at
		FROM thread
		LEFT JOIN LATERAL (
			SELECT id, from_admin, body, created_at, read_at
			FROM user_messages
			WHERE thread_id = thread.id AND id <= $4
			ORDER BY id DESC LIMIT $5
		) m ON TRUE
		ORDER BY m.id DESC`, actor.ID, actor.Admin, threadID, messagePageUpperBound(before), service.MessagePageSize+1)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	page := &service.MessagePage{Items: make([]service.ThreadMessage, 0, service.MessagePageSize)}
	for rows.Next() {
		if len(page.Items) == service.MessagePageSize {
			page.HasMore = true
			break
		}
		var m service.ThreadMessage
		if err := scanMessageThread(rows, actor.Admin, &page.Thread, &m.ID, &m.FromAdmin, &m.Body, &m.CreatedAt, &m.ReadAt); err != nil {
			return nil, err
		}
		if m.ID != 0 {
			page.Items = append(page.Items, m)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if page.Thread.ID == 0 {
		return nil, service.ErrMessageNotFound
	}
	slices.Reverse(page.Items)
	return page, nil
}

func (r *userMessageRepository) MarkRead(ctx context.Context, actor service.MessageActor, threadID int64, messageIDs []int64) error {
	// 已读重放也是成功。只按本页展示的 ID 更新，保留更早页的空隙和并发新消息。
	var id int64
	err := r.db.QueryRowContext(ctx, `
		WITH visible AS (SELECT t.id`+messageThreads+` WHERE t.id = $3),
		marked AS (
			UPDATE user_messages m SET read_at = statement_timestamp()
			FROM visible
			WHERE m.thread_id = visible.id AND m.id = ANY($4::bigint[])
			  AND m.from_admin = (NOT $2) AND m.read_at IS NULL
		)
		SELECT id FROM visible`, actor.ID, actor.Admin, threadID, pq.Array(messageIDs)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrMessageNotFound
	}
	return err
}

type messageWrite struct {
	userID, threadID       int64
	title, body, requestID string
}

func (r *userMessageRepository) Create(ctx context.Context, actor service.MessageActor, userID int64, title, body, requestID string) (*service.MessageSent, error) {
	if !actor.Admin || userID <= 0 {
		return nil, service.ErrMessageNotFound
	}
	return r.send(ctx, actor, messageWrite{userID: userID, title: title, body: body, requestID: requestID})
}

func (r *userMessageRepository) Reply(ctx context.Context, actor service.MessageActor, threadID int64, body, requestID string) (*service.MessageSent, error) {
	return r.send(ctx, actor, messageWrite{threadID: threadID, body: body, requestID: requestID})
}

func (r *userMessageRepository) send(ctx context.Context, actor service.MessageActor, req messageWrite) (*service.MessageSent, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var sent service.MessageSent
	if req.userID != 0 {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO user_message_threads (user_id, title)
			SELECT u.id, $4 FROM users u`+messageParticipants+`
			WHERE u.id = $3 FOR SHARE OF u, actor
			RETURNING id`, actor.ID, actor.Admin, req.userID, req.title).Scan(&sent.ThreadID)
	} else {
		// 同一主题先锁行，再分配消息 ID，防止并发回复使最近消息倒退。
		err = tx.QueryRowContext(ctx, `SELECT t.id`+messageThreads+`
			WHERE t.id = $3 FOR UPDATE OF t FOR SHARE OF u, actor`,
			actor.ID, actor.Admin, req.threadID).Scan(&sent.ThreadID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrMessageNotFound
	}
	if err != nil {
		return nil, err
	}

	// 用户提示按最新消息 ID 去重。同一收件人的不同主题也要按分配 ID 的顺序提交。
	// 使用独立的事务锁命名空间，不锁定余额等业务字段。
	if actor.Admin {
		if _, err := tx.ExecContext(ctx, `
			SELECT pg_advisory_xact_lock(731206, (user_id % 2147483647)::int)
			FROM user_message_threads WHERE id = $1`, sent.ThreadID); err != nil {
			return nil, err
		}
	}

	err = tx.QueryRowContext(ctx, `
		INSERT INTO user_messages (sender_id, from_admin, thread_id, body, request_id)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (sender_id, request_id) DO NOTHING RETURNING id`,
		actor.ID, actor.Admin, sent.ThreadID, req.body, req.requestID).Scan(&sent.ID)
	if errors.Is(err, sql.ErrNoRows) {
		// 冲突后用新快照读取已提交的原请求。返回时回滚本次可能新建的空主题。
		return req.replay(ctx, tx, actor)
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE user_message_threads SET last_message_id = $2 WHERE id = $1`,
		sent.ThreadID, sent.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &sent, nil
}

func (req messageWrite) replay(ctx context.Context, tx *sql.Tx, actor service.MessageActor) (*service.MessageSent, error) {
	// 首条消息对应新建主题，不能与同一主题内正文相同的回复互相重放。
	var sent service.MessageSent
	var userID int64
	var title, body string
	var first bool
	err := tx.QueryRowContext(ctx, `
		SELECT t.id, m.id, t.user_id, t.title, m.body,
		       m.id = (SELECT id FROM user_messages WHERE thread_id = t.id ORDER BY id LIMIT 1)`+messageThreads+`
		JOIN user_messages m ON m.thread_id = t.id
		WHERE m.sender_id = $1 AND m.from_admin = $2 AND m.request_id = $3`,
		actor.ID, actor.Admin, req.requestID).Scan(&sent.ThreadID, &sent.ID, &userID, &title, &body, &first)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrMessageConflict
	}
	if err != nil {
		return nil, err
	}
	match := !first && req.threadID == sent.ThreadID
	if req.userID != 0 {
		match = first && req.userID == userID && req.title == title
	}
	if !match || req.body != body {
		return nil, service.ErrMessageConflict
	}
	return &sent, nil
}
