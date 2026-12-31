package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/sync/singleflight"
)

// 固定分号：开启后，分组内的用户只使用自己名单里的账号。规则见 account_seats_plan.go。
// 预览档只计算名单，不影响选号。

const (
	SeatModeOff     = "off"
	SeatModePreview = "preview"
	SeatModeOn      = "on"

	seatRuntimeInterval = 10 * time.Second
	seatPlanInterval    = time.Minute
	seatUsageTTL        = 10 * time.Minute
	seatOpTimeout       = 20 * time.Second
	seatHealthInterval  = 5 * time.Minute
	seatFullLogInterval = 6 * time.Hour
	seatLimitNotice     = 2 * time.Minute // 比这更快恢复的限额让客户端自己重试
)

var (
	ErrSeatGroupInvalid = infraerrors.BadRequest("ACCOUNT_SEAT_GROUP_INVALID", "group does not support account seats")
	ErrSeatInvalid      = infraerrors.BadRequest("ACCOUNT_SEAT_INVALID", "invalid account seat operation")
	// ErrAccountSeatsFull 表示合用号都已见满人数上限，也没有空闲号，不再接新用户。
	ErrAccountSeatsFull = errors.New("account seats are full")
	// ErrAccountSeatShare 表示用户在合用号上用满了本周的份额，又没有别的号可用，暂时不能开新对话。
	ErrAccountSeatShare = errors.New("account seat weekly share is used up")
)

// SeatsLimitedError 表示用户名单里的号额度都用完了，Until 是最早恢复的时间。
type SeatsLimitedError struct{ Until time.Time }

func (e *SeatsLimitedError) Error() string {
	return "account seats are out of quota until " + e.Until.Format(time.RFC3339)
}

type SeatGroup struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Mode     string `json:"mode"`
	Accounts int    `json:"accounts"`
}

// SeatRuntime 是请求期使用的只读快照。
type SeatRuntime struct {
	Seats    map[int64][]Seat         // 用户 → 名单，按先后排序
	Accounts map[int64]*SeatAccount   // 账号 → 用量
	Over     map[int64]map[int64]bool // 账号 → 用满本周份额、暂停开新对话的用户
}

type AccountSeatRepository interface {
	ListGroups(ctx context.Context) ([]SeatGroup, error)
	SetMode(ctx context.Context, groupID int64, mode string) error
	LoadState(ctx context.Context, groupID int64) (*SeatState, error)
	// LoadCycleUsage 返回账号在当前 7 天周期里每个用户的用量，管理员不算。
	LoadCycleUsage(ctx context.Context, accountIDs []int64) (map[int64]map[int64]float64, error)
	// LoadUsage 汇总分组用户的用量；wide 为真时加上同平台其他分组里近期活跃的用户。
	LoadUsage(ctx context.Context, groupID, extraUserID int64, wide bool) (*SeatUsage, error)
	// Update 在分组锁内读取最新名单、执行 fn 并保存；fn 返回 false 时不保存名单。
	Update(ctx context.Context, groupID int64, fn func(*SeatState) (bool, error)) error
	ListEvents(ctx context.Context, groupID int64, limit int) ([]SeatEvent, error)
}

type seatSnapshot struct {
	modes  map[int64]string
	groups map[int64]*SeatRuntime
}

type seatUsageEntry struct {
	usage *SeatUsage
	at    time.Time
}

type AccountSeatService struct {
	repo     AccountSeatRepository
	gateway  *GatewayService
	snapshot atomic.Pointer[seatSnapshot]
	flight   singleflight.Group

	mu     sync.Mutex
	usage  map[int64]seatUsageEntry
	noSeat map[string]time.Time
	full   map[string]time.Time
}

func NewAccountSeatService(repo AccountSeatRepository) *AccountSeatService {
	return &AccountSeatService{repo: repo, usage: map[int64]seatUsageEntry{}, noSeat: map[string]time.Time{}, full: map[string]time.Time{}}
}

// ProvideAccountSeatService 创建固定分号服务，接入 Claude 选号并启动后台任务。
func ProvideAccountSeatService(repo AccountSeatRepository, gateway *GatewayService) *AccountSeatService {
	s := NewAccountSeatService(repo)
	gateway.accountSeats = s
	s.gateway = gateway
	go s.run()
	go s.runHealth()
	return s
}

func (s *AccountSeatService) run() {
	runtimeTick := time.NewTicker(seatRuntimeInterval)
	planTick := time.NewTicker(seatPlanInterval)
	defer runtimeTick.Stop()
	defer planTick.Stop()
	s.safely("refresh", s.refresh)
	for {
		select {
		case <-runtimeTick.C:
			s.safely("refresh", s.refresh)
		case <-planTick.C:
			s.safely("plan", s.planAll)
		}
	}
}

func (s *AccountSeatService) runHealth() {
	tick := time.NewTicker(seatHealthInterval)
	defer tick.Stop()
	for range tick.C {
		s.safely("health", s.checkDisabled)
	}
}

var seatHealthClient = &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}}

// checkDisabled 主动读 CRelay 账号的健康页，已被停用的立刻标成错误。
// 限额中的账号没有请求，不查的话要等恢复后有用户撞上才会发现。
func (s *AccountSeatService) checkDisabled(ctx context.Context) error {
	snap := s.snapshot.Load()
	if snap == nil {
		return nil
	}
	var failed error
	for groupID := range snap.groups {
		accounts, err := s.gateway.accountRepo.ListByGroup(ctx, groupID)
		if err != nil {
			return err
		}
		for i := range accounts {
			base := cRelayBaseURL(&accounts[i])
			if base == "" {
				continue
			}
			disabled, err := cRelayAccountDisabled(ctx, base)
			if err != nil {
				failed = errors.Join(failed, fmt.Errorf("account %d: %w", accounts[i].ID, err))
				continue
			}
			if disabled {
				s.gateway.rateLimitService.handleAuthError(ctx, &accounts[i], "健康检查：CRelay 账号已被停用（上游报告组织被封/停用），需要人工处理后重启服务")
			}
		}
	}
	return failed
}

func cRelayAccountDisabled(ctx context.Context, base string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
	if err != nil {
		return false, err
	}
	resp, err := seatHealthClient.Do(req)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("health status %d", resp.StatusCode)
	}
	var health struct {
		Disabled bool `json:"account_disabled"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&health); err != nil {
		return false, err
	}
	return health.Disabled, nil
}

func (s *AccountSeatService) safely(name string, fn func(context.Context) error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("account_seats_panic", "task", name, "panic", r)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), seatOpTimeout)
	defer cancel()
	if err := fn(ctx); err != nil {
		slog.Warn("account_seats_task_failed", "task", name, "error", err)
	}
}

func (s *AccountSeatService) refresh(ctx context.Context) error {
	groups, err := s.repo.ListGroups(ctx)
	if err != nil {
		return err
	}
	next := &seatSnapshot{modes: map[int64]string{}, groups: map[int64]*SeatRuntime{}}
	for _, g := range groups {
		next.modes[g.ID] = g.Mode
		if g.Mode != SeatModeOn {
			continue
		}
		state, err := s.repo.LoadState(ctx, g.ID)
		if err != nil {
			return err
		}
		runtime, err := s.buildRuntime(ctx, state)
		if err != nil {
			return err
		}
		next.groups[g.ID] = runtime
	}
	s.snapshot.Store(next)
	return nil
}

func (s *AccountSeatService) buildRuntime(ctx context.Context, state *SeatState) (*SeatRuntime, error) {
	r := &SeatRuntime{Seats: map[int64][]Seat{}, Accounts: map[int64]*SeatAccount{}}
	for _, a := range state.Accounts {
		r.Accounts[a.ID] = a
	}
	seated := map[int64]map[int64]bool{}
	for _, seat := range state.Seats {
		r.Seats[seat.UserID] = append(r.Seats[seat.UserID], *seat)
		if seated[seat.AccountID] == nil {
			seated[seat.AccountID] = map[int64]bool{}
		}
		seated[seat.AccountID][seat.UserID] = true
	}
	var halfUsed []int64
	for _, a := range state.Accounts {
		if len(seated[a.ID]) >= 2 && a.Role == SeatRoleShared && a.Weekly >= seatFairShareWeekly {
			halfUsed = append(halfUsed, a.ID)
		}
	}
	if len(halfUsed) > 0 {
		cycle, err := s.repo.LoadCycleUsage(ctx, halfUsed)
		if err != nil {
			return nil, err
		}
		r.Over = map[int64]map[int64]bool{}
		for accountID, byUser := range cycle {
			r.Over[accountID] = overWeeklyShare(r.Accounts[accountID], seated[accountID], byUser)
		}
	}
	return r, nil
}

func (s *AccountSeatService) current(ctx context.Context) (*seatSnapshot, error) {
	// 已有快照时一直沿用，由后台任务更新；名单很少变化，数据库短暂故障不影响选号。
	if snap := s.snapshot.Load(); snap != nil {
		return snap, nil
	}
	if err := s.reload(ctx); err != nil {
		return nil, err
	}
	return s.snapshot.Load(), nil
}

func (s *AccountSeatService) reload(ctx context.Context) error {
	_, err, _ := s.flight.Do("refresh", func() (any, error) {
		opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), seatOpTimeout)
		defer cancel()
		return nil, s.refresh(opCtx)
	})
	return err
}

func (s *AccountSeatService) planAll(ctx context.Context) error {
	groups, err := s.repo.ListGroups(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, g := range groups {
		if g.Mode == SeatModeOff {
			continue
		}
		if err := s.plan(ctx, g.ID, g.Mode, 0, false); err != nil {
			failed = errors.Join(failed, fmt.Errorf("group %d: %w", g.ID, err))
		}
	}
	return failed
}

func (s *AccountSeatService) loadUsage(ctx context.Context, groupID, extraUserID int64, mode string, fresh bool) (*SeatUsage, error) {
	s.mu.Lock()
	entry, ok := s.usage[groupID]
	s.mu.Unlock()
	// 正在发请求的用户一定是可用的；缓存里没有他（新用户，或停用后刚恢复）就重新查。
	if ok && !fresh && time.Since(entry.at) < seatUsageTTL && (extraUserID == 0 || entry.usage.Users[extraUserID] != nil) {
		return entry.usage, nil
	}
	usage, err := s.repo.LoadUsage(ctx, groupID, extraUserID, mode == SeatModePreview)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.usage[groupID] = seatUsageEntry{usage: usage, at: time.Now()}
	s.mu.Unlock()
	return usage, nil
}

func (s *AccountSeatService) plan(ctx context.Context, groupID int64, mode string, extraUserID int64, fresh bool) error {
	usage, err := s.loadUsage(ctx, groupID, extraUserID, mode, fresh)
	if err != nil {
		return err
	}
	return s.repo.Update(ctx, groupID, func(state *SeatState) (bool, error) {
		now := time.Now()
		changed := false
		for _, a := range state.Accounts {
			if capacity := usage.Capacity[a.ID]; capacity > 0 && capacity != a.Capacity {
				a.Capacity, changed = capacity, true
			}
			switch {
			case a.Active && a.DeadSince != nil:
				a.DeadSince, changed = nil, true
			case !a.Active && a.DeadSince == nil:
				a.DeadSince, changed = &now, true
			}
		}
		changed = PlanSeats(state, usage, now, extraUserID) || changed
		return s.logFull(state, groupID, extraUserID, now) || changed, nil
	})
}

// logFull 在用户没分到号时留一条变更记录，方便管理员知道该加号了；同一用户几小时内只记一次。
func (s *AccountSeatService) logFull(state *SeatState, groupID, userID int64, now time.Time) bool {
	if userID <= 0 {
		return false
	}
	for _, seat := range state.Seats {
		if seat.UserID == userID {
			return false
		}
	}
	key := seatUserKey(groupID, userID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.full[key]) < seatFullLogInterval {
		return false
	}
	s.full[key] = now
	state.Events = append(state.Events, SeatEvent{UserID: userID, Action: "full", CreatedAt: now})
	return true
}

func seatUserKey(groupID, userID int64) string {
	return strconv.FormatInt(groupID, 10) + ":" + strconv.FormatInt(userID, 10)
}

// seatNewUser 为没有号、名单里的号都长期限额或快用满的用户安排名单；距上次安排不到 wait 时跳过。
func (s *AccountSeatService) seatNewUser(ctx context.Context, groupID, userID int64, wait time.Duration) error {
	key := seatUserKey(groupID, userID)
	s.mu.Lock()
	waiting := time.Since(s.noSeat[key]) < wait
	s.mu.Unlock()
	if waiting {
		return nil
	}
	_, err, _ := s.flight.Do(key, func() (any, error) {
		opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), seatOpTimeout)
		defer cancel()
		if err := s.plan(opCtx, groupID, SeatModeOn, userID, false); err != nil {
			return nil, err
		}
		if err := s.refresh(opCtx); err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.noSeat[key] = time.Now()
		s.mu.Unlock()
		return nil, nil
	})
	return err
}

type seatStickyAccountKey struct{}

// withSeatStickyAccount 记下本次对话正在使用的账号：平均份额和停接线只拦新对话。
func withSeatStickyAccount(ctx context.Context, accountID int64) context.Context {
	if accountID <= 0 {
		return ctx
	}
	return context.WithValue(ctx, seatStickyAccountKey{}, accountID)
}

// seatsFor 返回用户的名单；enforced 为 false 表示该分组没有开启固定分号。
func (s *AccountSeatService) seatsFor(ctx context.Context, groupID int64) (seats []Seat, runtime *SeatRuntime, enforced bool, err error) {
	if s == nil || groupID <= 0 || IsAvailabilityProbeRequest(ctx) {
		return nil, nil, false, nil
	}
	snap, err := s.current(ctx)
	if err != nil {
		return nil, nil, true, fmt.Errorf("load account seats: %w", err)
	}
	if snap.modes[groupID] != SeatModeOn {
		return nil, nil, false, nil
	}
	userID, _ := ctx.Value(ctxkey.UserID).(int64)
	if userID <= 0 {
		return nil, nil, true, fmt.Errorf("%w: account seats require a user", ErrNoAvailableAccounts)
	}
	runtime = snap.groups[groupID]
	now := time.Now()
	usable := runtime.usableFor(userID, now)
	if !usable || runtime.needsBackup(userID, now) {
		wait := seatRuntimeInterval
		if usable {
			wait = seatPlanInterval // 只是补备用号，没有合适的号时不必每 10 秒重算
		}
		if err := s.seatNewUser(ctx, groupID, userID, wait); err != nil {
			if !usable {
				return nil, nil, true, fmt.Errorf("assign account seats: %w", err)
			}
			slog.Warn("account_seats_backup_failed", "group_id", groupID, "user_id", userID, "error", err)
		}
		if latest := s.snapshot.Load().groups[groupID]; latest != nil {
			runtime = latest
		}
	}
	if len(runtime.Seats[userID]) == 0 {
		return nil, nil, true, ErrAccountSeatsFull
	}
	return runtime.Seats[userID], runtime, true, nil
}

// usableFor 表示用户名单里有现在能用或几小时内就会恢复的号。
func (r *SeatRuntime) usableFor(userID int64, now time.Time) bool {
	for _, seat := range r.Seats[userID] {
		if a := r.Accounts[seat.AccountID]; a != nil && a.usable(now) {
			return true
		}
	}
	return false
}

// needsBackup 表示用户只有合用号，而且都快用满了，该补一个备用号。
func (r *SeatRuntime) needsBackup(userID int64, now time.Time) bool {
	seats := r.Seats[userID]
	if len(seats) == 0 || len(seats) > seatSharedPerUser {
		return false
	}
	for _, seat := range seats {
		if a := r.Accounts[seat.AccountID]; a != nil && (a.Role != SeatRoleShared || a.open(now)) {
			return false
		}
	}
	return true
}

// limitedError 在用户名单里的号额度都用完、而且都要等几分钟以上才恢复时，返回带恢复时间的错误。
// refused 表示上游刚以额度为由拒绝过，这时快到上限但还没标限额的号也算用完。
func (r *SeatRuntime) limitedError(userID int64, now time.Time, refused bool) *SeatsLimitedError {
	var until time.Time
	for _, seat := range r.Seats[userID] {
		a := r.Accounts[seat.AccountID]
		if a == nil || !a.Active || !a.Schedulable {
			continue
		}
		reset := a.quotaReset(now, refused)
		if reset.IsZero() {
			return nil
		}
		if until.IsZero() || reset.Before(until) {
			until = reset
		}
	}
	if until.Sub(now) < seatLimitNotice {
		return nil
	}
	return &SeatsLimitedError{Until: until}
}

// SeatsLimitedError 判断上游的拒绝是不是因为用户名单里的号额度都用完了；不是时返回 nil，照常让客户端重试。
func (s *GatewayService) SeatsLimitedError(ctx context.Context, groupID *int64, failure *UpstreamFailoverError) error {
	if s == nil || s.accountSeats == nil || failure == nil {
		return nil
	}
	if failure.StatusCode != http.StatusTooManyRequests && !strings.Contains(ExtractUpstreamErrorMessage(failure.ResponseBody), "额度上限") {
		return nil
	}
	snap := s.accountSeats.snapshot.Load()
	if snap == nil || snap.groups[derefGroupID(groupID)] == nil {
		return nil
	}
	userID, _ := ctx.Value(ctxkey.UserID).(int64)
	if err := snap.groups[derefGroupID(groupID)].limitedError(userID, time.Now(), true); err != nil {
		return err
	}
	return nil
}

// Filter 只保留用户名单内的账号，并按名单先后改写优先级。
func (s *AccountSeatService) Filter(ctx context.Context, groupID *int64, accounts []Account) ([]Account, error) {
	seats, runtime, enforced, err := s.seatsFor(ctx, derefGroupID(groupID))
	if errors.Is(err, ErrAccountSeatsFull) {
		return nil, err
	}
	if err != nil {
		slog.Error("account_seats_filter_failed", "group_id", derefGroupID(groupID), "error", err)
		return nil, err
	}
	if !enforced {
		return accounts, nil
	}
	userID, _ := ctx.Value(ctxkey.UserID).(int64)
	sticky, _ := ctx.Value(seatStickyAccountKey{}).(int64)
	out := make([]Account, 0, len(seats))
	overShare := false
	for i := range accounts {
		for _, seat := range seats {
			if seat.AccountID != accounts[i].ID {
				continue
			}
			if seat.AccountID != sticky && runtime.Over[seat.AccountID][userID] {
				overShare = true
				break
			}
			account := accounts[i]
			account.Priority = seat.Position
			if a := runtime.Accounts[account.ID]; a != nil && (a.Session >= seatSoftSession || a.Weekly >= seatSoftWeekly) {
				account.Priority += 1000 // 快到上限的号排到最后，新对话先用其他号
			}
			out = append(out, account)
			break
		}
	}
	if len(out) == 0 && overShare {
		return nil, ErrAccountSeatShare
	}
	if err := runtime.limitedError(userID, time.Now(), false); err != nil {
		return nil, err
	}
	return out, nil
}

// Allows 供不经过账号列表的会话粘住路径检查名单。
func (s *AccountSeatService) Allows(ctx context.Context, accountID int64) bool {
	if s == nil {
		return true
	}
	group, ok := ctx.Value(ctxkey.Group).(*Group)
	if !ok || group == nil {
		return true
	}
	seats, _, enforced, err := s.seatsFor(ctx, group.ID)
	if err != nil {
		return false
	}
	if !enforced {
		return true
	}
	for _, seat := range seats {
		if seat.AccountID == accountID {
			return true
		}
	}
	return false
}

// ---- 管理端 ----

type SeatUserView struct {
	ID         int64      `json:"id"`
	Email      string     `json:"email"`
	Username   string     `json:"username"`
	Heavy      bool       `json:"heavy"`
	Weekly     float64    `json:"weekly_usage"`
	Satisfied  float64    `json:"satisfaction"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	Seats      []Seat     `json:"seats"`
}

type SeatOverview struct {
	Group    SeatGroup      `json:"group"`
	Accounts []*SeatAccount `json:"accounts"`
	Users    []SeatUserView `json:"users"`
	Events   []SeatEvent    `json:"events"`
	// UserNames 是变更记录里提到、但现在没有号的用户。
	UserNames map[int64]string `json:"user_names"`
	// SharedLimit 是合用号最多能见的用户数。
	SharedLimit int `json:"shared_limit"`
}

func (s *AccountSeatService) ListGroups(ctx context.Context) ([]SeatGroup, error) {
	return s.repo.ListGroups(ctx)
}

func (s *AccountSeatService) group(ctx context.Context, groupID int64) (SeatGroup, error) {
	groups, err := s.repo.ListGroups(ctx)
	if err != nil {
		return SeatGroup{}, err
	}
	for _, g := range groups {
		if g.ID == groupID {
			return g, nil
		}
	}
	return SeatGroup{}, ErrSeatGroupInvalid
}

func (s *AccountSeatService) Overview(ctx context.Context, groupID int64) (*SeatOverview, error) {
	g, err := s.group(ctx, groupID)
	if err != nil {
		return nil, err
	}
	state, err := s.repo.LoadState(ctx, groupID)
	if err != nil {
		return nil, err
	}
	out := &SeatOverview{Group: g, Accounts: state.Accounts, Users: []SeatUserView{}, Events: []SeatEvent{}}
	if g.Mode == SeatModeOff {
		return out, nil
	}
	usage, err := s.loadUsage(ctx, groupID, 0, g.Mode, false)
	if err != nil {
		return nil, err
	}
	if out.Events, err = s.repo.ListEvents(ctx, groupID, 50); err != nil {
		return nil, err
	}
	p := &seatPlanner{state: state, usage: usage, now: time.Now()}
	for _, a := range state.Accounts {
		a.People = len(p.people(a.ID))
	}
	out.SharedLimit = seatMaxUsersPerShared
	index := map[int64]int{}
	for _, seat := range state.Seats {
		i, ok := index[seat.UserID]
		if !ok {
			i = len(out.Users)
			index[seat.UserID] = i
			view := SeatUserView{ID: seat.UserID, Heavy: len(p.userSeats(seat.UserID, SeatRoleDedicated)) > 0}
			if d := usage.Users[seat.UserID]; d != nil {
				view.Email, view.Username, view.Weekly = d.Email, d.Username, d.Week
				if !d.LastUsed.IsZero() {
					last := d.LastUsed
					view.LastUsedAt = &last
				}
			}
			if view.Heavy {
				view.Satisfied = min(p.satisfaction(seat.UserID), 1)
			}
			out.Users = append(out.Users, view)
		}
		view := *seat
		view.OverShare = p.overShare(seat.UserID, seat.AccountID)
		out.Users[i].Seats = append(out.Users[i].Seats, view)
	}
	out.UserNames = map[int64]string{}
	for _, e := range out.Events {
		d := usage.Users[e.UserID]
		if _, seated := index[e.UserID]; seated || d == nil {
			continue
		}
		if out.UserNames[e.UserID] = d.Username; d.Username == "" {
			out.UserNames[e.UserID] = d.Email
		}
	}
	return out, nil
}

func (s *AccountSeatService) SetMode(ctx context.Context, groupID int64, mode string) error {
	if mode != SeatModeOff && mode != SeatModePreview && mode != SeatModeOn {
		return ErrSeatInvalid
	}
	if _, err := s.group(ctx, groupID); err != nil {
		return err
	}
	if mode != SeatModeOff {
		// 先算好名单再切换，避免开启瞬间没有名单。
		if err := s.plan(ctx, groupID, mode, 0, true); err != nil {
			return err
		}
	}
	if err := s.repo.SetMode(ctx, groupID, mode); err != nil {
		return err
	}
	return s.reload(ctx)
}

// Replan 立即按规则重算一次。
func (s *AccountSeatService) Replan(ctx context.Context, groupID int64) error {
	g, err := s.group(ctx, groupID)
	if err != nil {
		return err
	}
	if g.Mode == SeatModeOff {
		return ErrSeatInvalid
	}
	if err := s.plan(ctx, groupID, g.Mode, 0, true); err != nil {
		return err
	}
	return s.reload(ctx)
}

func (s *AccountSeatService) edit(ctx context.Context, groupID int64, fn func(*SeatState) error) error {
	g, err := s.group(ctx, groupID)
	if err != nil {
		return err
	}
	if g.Mode == SeatModeOff {
		return ErrSeatInvalid
	}
	if err := s.repo.Update(ctx, groupID, func(state *SeatState) (bool, error) {
		if err := fn(state); err != nil {
			return false, err
		}
		(&seatPlanner{state: state}).renumber()
		return true, nil
	}); err != nil {
		return err
	}
	return s.Replan(ctx, groupID)
}

// AssignSeat 手动指定：用户固定使用这个账号，自动规则不再移除。空闲号会变成专用号。
func (s *AccountSeatService) AssignSeat(ctx context.Context, groupID, userID, accountID int64) error {
	if userID <= 0 || accountID <= 0 {
		return ErrSeatInvalid
	}
	return s.edit(ctx, groupID, func(state *SeatState) error {
		p := &seatPlanner{state: state, now: time.Now()}
		a := p.account(accountID)
		if a == nil || !a.Active {
			return ErrSeatInvalid
		}
		if a.Role == SeatRoleIdle {
			a.Role = SeatRoleDedicated
		}
		p.add(userID, accountID, "manual_add")
		for _, seat := range state.Seats {
			if seat.UserID == userID && seat.AccountID == accountID {
				seat.Locked = true
			}
		}
		return nil
	})
}

func (s *AccountSeatService) RemoveSeat(ctx context.Context, groupID, userID, accountID int64) error {
	return s.edit(ctx, groupID, func(state *SeatState) error {
		p := &seatPlanner{state: state, now: time.Now()}
		p.remove(func(seat *Seat) bool { return seat.UserID == userID && seat.AccountID == accountID }, "manual_remove")
		return nil
	})
}

func (s *AccountSeatService) SetSeatLocked(ctx context.Context, groupID, userID, accountID int64, locked bool) error {
	return s.edit(ctx, groupID, func(state *SeatState) error {
		for _, seat := range state.Seats {
			if seat.UserID == userID && seat.AccountID == accountID {
				seat.Locked = locked
				return nil
			}
		}
		return ErrSeatInvalid
	})
}

// UpdateSeatAccount 手动改账号类型或锁定。改类型时清掉原有未锁定的名单，由规则重新安排。
func (s *AccountSeatService) UpdateSeatAccount(ctx context.Context, groupID, accountID int64, role string, locked bool) error {
	if role != SeatRoleIdle && role != SeatRoleShared && role != SeatRoleDedicated {
		return ErrSeatInvalid
	}
	return s.edit(ctx, groupID, func(state *SeatState) error {
		p := &seatPlanner{state: state, now: time.Now()}
		a := p.account(accountID)
		if a == nil {
			return ErrSeatInvalid
		}
		if a.Role != role {
			p.remove(func(seat *Seat) bool { return seat.AccountID == accountID && !seat.Locked }, "manual_remove")
			a.Role = role
			p.log("manual_role", 0, accountID)
		}
		a.Locked = locked
		return nil
	})
}
