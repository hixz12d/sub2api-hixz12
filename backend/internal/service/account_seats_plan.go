package service

import (
	"math"
	"sort"
	"time"
)

// 固定分号的分配规则。这里只做纯计算：输入当前名单和用量，直接改写 SeatState，
// 读写数据库和请求期过滤在 account_seats.go。
//
// 分配顺序：1 个合用号 → 每个大用户至少有号（不够时大用户之间合用）→ 每个大用户单独一个号
// → 第 2 个合用号 → 按用量满足比例给大用户加号。已经分好的关系只在账号失效、
// 用户长期不用、普通用户升为大用户或有新账号时改变。

const (
	SeatRoleIdle      = ""
	SeatRoleShared    = "shared"
	SeatRoleDedicated = "dedicated"

	seatHeavyWeeklyUSD      = 400.0
	seatDefaultWeeklyUSD    = 250.0
	seatUsableCapacityRatio = 0.9
	seatMaxUsersPerShared   = 6
	seatSharedPerUser       = 2
	seatMinShared           = 2
	seatSharedExpandRatio   = 0.7
	seatSoftWeekly          = 0.85
	seatSoftSession         = 0.80
	seatFairShareSession    = 0.70

	seatReleaseExtraAfter = 7 * 24 * time.Hour
	seatReleaseAllAfter   = 14 * 24 * time.Hour
	seatDeadConfirm       = 3 * time.Minute
	seatLongLimit         = 6 * time.Hour
	seatBoostInterval     = time.Hour
)

// SeatAccount 是参与固定分号的一个上游账号。
type SeatAccount struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Role        string     `json:"role"`
	Locked      bool       `json:"locked"`
	Active      bool       `json:"active"`
	Schedulable bool       `json:"schedulable"`
	LimitedTill *time.Time `json:"limited_until,omitempty"`
	Session     float64    `json:"session_utilization"`
	Weekly      float64    `json:"weekly_utilization"`
	SessionEnd  *time.Time `json:"session_reset_at,omitempty"`
	WeeklyReset *time.Time `json:"weekly_reset_at,omitempty"`
	Capacity    float64    `json:"weekly_capacity"`
	DeadSince   *time.Time `json:"-"`
}

// Seat 是一个用户在一个账号上的固定位置，Position 越小越先用。
type Seat struct {
	UserID    int64     `json:"user_id"`
	AccountID int64     `json:"account_id"`
	Position  int       `json:"position"`
	Locked    bool      `json:"locked"`
	CreatedAt time.Time `json:"created_at"`
}

// SeatDemand 是一个用户近期的标准价用量。
type SeatDemand struct {
	Email    string
	Username string
	Week     float64
	PrevWeek float64
	LastUsed time.Time
}

type SeatEvent struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	AccountID int64     `json:"account_id"`
	Action    string    `json:"action"`
	CreatedAt time.Time `json:"created_at"`
}

// SeatState 是一个分组的完整名单。
type SeatState struct {
	Accounts []*SeatAccount
	Seats    []*Seat
	Events   []SeatEvent
}

// SeatUsage 是规则需要的用量数据。Users 只含仍可用的用户；Known 为本次查过的全部用户，
// 在 Known 里却不在 Users 里的用户已停用或删除。
type SeatUsage struct {
	Users    map[int64]*SeatDemand
	Known    map[int64]bool
	Affinity map[int64]map[int64]float64 // 用户 → 账号 → 近 3 天用量
	Capacity map[int64]float64           // 账号 → 实测 7 天容量
}

type seatPlanner struct {
	state   *SeatState
	usage   *SeatUsage
	now     time.Time
	seeding bool
	// onShared 是本轮开始时在合用号上，或本轮刚成为大用户的用户。
	onShared map[int64]bool
}

// PlanSeats 按规则调整名单，返回是否有变化。
func PlanSeats(state *SeatState, usage *SeatUsage, now time.Time) bool {
	p := &seatPlanner{state: state, usage: usage, now: now, seeding: len(state.Seats) == 0, onShared: map[int64]bool{}}
	before := len(state.Events)
	for _, s := range state.Seats {
		if a := p.account(s.AccountID); a != nil && a.Role == SeatRoleShared {
			p.onShared[s.UserID] = true
		}
	}
	p.dropGone()
	p.releaseUnused()
	heavy, light := p.splitUsers()
	p.ensureShared()
	p.ensureHeavySeats(heavy)
	p.splitCoTenants()
	p.ensureSecondShared(light)
	p.boostHeavy(heavy)
	p.seatLightUsers(append(light, p.leaveShared(heavy)...))
	p.renumber()
	return len(state.Events) > before
}

func (p *seatPlanner) log(action string, userID, accountID int64) {
	p.state.Events = append(p.state.Events, SeatEvent{UserID: userID, AccountID: accountID, Action: action, CreatedAt: p.now})
}

func (a *SeatAccount) confirmedDead(now time.Time) bool {
	return !a.Active && a.DeadSince != nil && now.Sub(*a.DeadSince) >= seatDeadConfirm
}

// usable 表示账号现在能接请求，或几小时内就会恢复。
func (a *SeatAccount) usable(now time.Time) bool {
	return a.Active && a.Schedulable && (a.LimitedTill == nil || a.LimitedTill.Sub(now) < seatLongLimit)
}

// ready 表示账号现在就能接请求。换号时用它判断，避免把用户换到正在限额的号上。
func (a *SeatAccount) ready(now time.Time) bool {
	return a.Active && a.Schedulable && (a.LimitedTill == nil || !a.LimitedTill.After(now))
}

// readiness 用于挑号排序：现在能用 > 几小时内恢复 > 长期限额或停用。
func (a *SeatAccount) readiness(now time.Time) int {
	switch {
	case a.ready(now):
		return 2
	case a.usable(now):
		return 1
	}
	return 0
}

func (a *SeatAccount) capacity() float64 {
	if a.Capacity > 0 {
		return a.Capacity
	}
	return seatDefaultWeeklyUSD
}

func (p *seatPlanner) account(id int64) *SeatAccount {
	for _, a := range p.state.Accounts {
		if a.ID == id {
			return a
		}
	}
	return nil
}

func (p *seatPlanner) byRole(role string) []*SeatAccount {
	out := make([]*SeatAccount, 0, len(p.state.Accounts))
	for _, a := range p.state.Accounts {
		if a.Role == role && !a.confirmedDead(p.now) {
			out = append(out, a)
		}
	}
	return out
}

func (p *seatPlanner) userSeats(userID int64, role string) []*Seat {
	var out []*Seat
	for _, s := range p.state.Seats {
		if s.UserID != userID {
			continue
		}
		if a := p.account(s.AccountID); a != nil && a.Role == role {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Position < out[j].Position })
	return out
}

func (p *seatPlanner) accountSeats(accountID int64) []*Seat {
	var out []*Seat
	for _, s := range p.state.Seats {
		if s.AccountID == accountID {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (p *seatPlanner) demand(userID int64) float64 {
	if d := p.usage.Users[userID]; d != nil {
		return math.Max(d.Week, d.PrevWeek)
	}
	return 0
}

func (p *seatPlanner) add(userID, accountID int64, action string) {
	for _, s := range p.state.Seats {
		if s.UserID == userID && s.AccountID == accountID {
			return
		}
	}
	p.state.Seats = append(p.state.Seats, &Seat{
		UserID: userID, AccountID: accountID, Position: math.MaxInt32, CreatedAt: p.now,
	})
	p.log(action, userID, accountID)
}

func (p *seatPlanner) remove(match func(*Seat) bool, action string) {
	kept := p.state.Seats[:0:0]
	for _, s := range p.state.Seats {
		if match(s) {
			p.log(action, s.UserID, s.AccountID)
			continue
		}
		kept = append(kept, s)
	}
	p.state.Seats = kept
}

// dropGone 清掉失效账号和已删除用户的名单。
func (p *seatPlanner) dropGone() {
	for _, a := range p.state.Accounts {
		if a.confirmedDead(p.now) && (a.Role != SeatRoleIdle || a.Locked) {
			p.log("account_dead", 0, a.ID)
			a.Role, a.Locked = SeatRoleIdle, false
		}
	}
	p.remove(func(s *Seat) bool {
		a := p.account(s.AccountID)
		return a == nil || a.confirmedDead(p.now)
	}, "seat_lost")
	p.remove(func(s *Seat) bool {
		return p.usage.Known[s.UserID] && p.usage.Users[s.UserID] == nil
	}, "user_gone")
}

// releaseUnused 收回长期不用的位置，并把没人用的专用号放回空闲。
func (p *seatPlanner) releaseUnused() {
	idleFor := func(s *Seat) time.Duration {
		last := s.CreatedAt
		d := p.usage.Users[s.UserID]
		if d == nil {
			return 0 // 用量还没查过，不判断
		}
		if d.LastUsed.After(last) {
			last = d.LastUsed
		}
		return p.now.Sub(last)
	}
	p.remove(func(s *Seat) bool { return !s.Locked && idleFor(s) > seatReleaseAllAfter }, "released")
	p.remove(func(s *Seat) bool {
		if s.Locked || idleFor(s) <= seatReleaseExtraAfter {
			return false
		}
		seats := p.userSeats(s.UserID, SeatRoleDedicated)
		for i, own := range seats {
			if own == s {
				return i > 0
			}
		}
		return false
	}, "released")
	for _, a := range p.byRole(SeatRoleDedicated) {
		if !a.Locked && len(p.accountSeats(a.ID)) == 0 {
			a.Role = SeatRoleIdle
		}
	}
}

func (p *seatPlanner) splitUsers() (heavy, light []int64) {
	seen := map[int64]bool{}
	add := func(id int64) {
		if seen[id] {
			return
		}
		seen[id] = true
		if len(p.userSeats(id, SeatRoleDedicated)) > 0 || (p.usage.Users[id] != nil && p.usage.Users[id].Week >= seatHeavyWeeklyUSD) {
			heavy = append(heavy, id)
		} else {
			light = append(light, id)
		}
	}
	for id, d := range p.usage.Users {
		if len(p.userSeats(id, SeatRoleShared))+len(p.userSeats(id, SeatRoleDedicated)) == 0 &&
			!d.LastUsed.IsZero() && p.now.Sub(d.LastUsed) > seatReleaseAllAfter {
			continue
		}
		add(id)
	}
	for _, s := range p.state.Seats {
		add(s.UserID)
	}
	byDemand := func(ids []int64) {
		sort.Slice(ids, func(i, j int) bool {
			a, b := p.demand(ids[i]), p.demand(ids[j])
			if a != b {
				return a > b
			}
			return ids[i] < ids[j]
		})
	}
	byDemand(heavy)
	byDemand(light)
	return heavy, light
}

// affinityTo 返回账号近期被 users 使用的金额；users 为空时统计普通用户。
func (p *seatPlanner) affinityTo(accountID int64, userID int64) float64 {
	if userID > 0 {
		return p.usage.Affinity[userID][accountID]
	}
	total := 0.0
	for id, byAccount := range p.usage.Affinity {
		d := p.usage.Users[id]
		if d == nil {
			continue
		}
		if d.Week >= seatHeavyWeeklyUSD || len(p.userSeats(id, SeatRoleDedicated)) > 0 {
			total -= byAccount[accountID]
		} else {
			total += byAccount[accountID]
		}
	}
	return total
}

// takeIdle 取一个空闲号。优先现在能用的，其次是这个用户（userID 为 0 时为普通用户）正在用的，
// 再按容量：专用号先给大的，合用号先给小的。
func (p *seatPlanner) takeIdle(userID int64, onlyReady bool) *SeatAccount {
	var candidates []*SeatAccount
	for _, a := range p.byRole(SeatRoleIdle) {
		if a.Active && !a.Locked && (!onlyReady || a.ready(p.now)) {
			candidates = append(candidates, a)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if ar, br := a.readiness(p.now), b.readiness(p.now); ar != br {
			return ar > br
		}
		if aa, ba := p.affinityTo(a.ID, userID), p.affinityTo(b.ID, userID); aa != ba {
			return aa > ba
		}
		if a.capacity() != b.capacity() {
			return (a.capacity() > b.capacity()) == (userID > 0)
		}
		return a.ID < b.ID
	})
	return candidates[0]
}

// takeExtra 从号最多的大用户那里永久转走最后一个号。对方至少留一个号；
// 对方现在有能用的号时，转走后也必须还有。
func (p *seatPlanner) takeExtra(exceptUser int64, onlyReady bool) *SeatAccount {
	var best *Seat
	bestCount, bestSatisfaction := 0, 0.0
	for _, userID := range p.dedicatedUsers() {
		if userID == exceptUser {
			continue
		}
		seats := p.userSeats(userID, SeatRoleDedicated)
		if len(seats) < 2 {
			continue
		}
		for i := len(seats) - 1; i >= 0; i-- {
			a := p.account(seats[i].AccountID)
			if seats[i].Locked || a.Locked || !a.Active || (onlyReady && !a.ready(p.now)) || len(p.accountSeats(a.ID)) != 1 {
				continue
			}
			otherReady := false
			for j, other := range seats {
				if j != i && p.account(other.AccountID).ready(p.now) {
					otherReady = true
				}
			}
			if a.ready(p.now) && !otherReady {
				continue
			}
			satisfaction := p.satisfaction(userID)
			if len(seats) > bestCount || (len(seats) == bestCount && satisfaction > bestSatisfaction) {
				best, bestCount, bestSatisfaction = seats[i], len(seats), satisfaction
			}
			break
		}
	}
	if best == nil {
		return nil
	}
	a := p.account(best.AccountID)
	p.remove(func(s *Seat) bool { return s == best }, "transferred")
	a.Role = SeatRoleIdle
	return a
}

func (p *seatPlanner) dedicatedUsers() []int64 {
	seen := map[int64]bool{}
	var out []int64
	for _, s := range p.state.Seats {
		if a := p.account(s.AccountID); a != nil && a.Role == SeatRoleDedicated && !seen[s.UserID] {
			seen[s.UserID] = true
			out = append(out, s.UserID)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// satisfaction 是名单容量占用量的比例。所有号都已用到停接线时，真实需求被压住了，按一半计。
func (p *seatPlanner) satisfaction(userID int64) float64 {
	total, exhausted := 0.0, true
	for _, s := range p.userSeats(userID, SeatRoleDedicated) {
		a := p.account(s.AccountID)
		total += a.capacity() * seatUsableCapacityRatio / float64(len(p.accountSeats(a.ID)))
		if a.usable(p.now) && a.Weekly < seatSoftWeekly {
			exhausted = false
		}
	}
	result := total / math.Max(p.demand(userID), 1)
	if exhausted {
		result /= 2
	}
	return result
}

func (p *seatPlanner) hasUsable(accounts []*SeatAccount) bool {
	for _, a := range accounts {
		if a.usable(p.now) {
			return true
		}
	}
	return false
}

func (p *seatPlanner) toShared(a *SeatAccount) {
	a.Role = SeatRoleShared
	p.log("role_shared", 0, a.ID)
}

// ensureShared 保证至少有一个合用号，并尽量有一个现在能用的。
func (p *seatPlanner) ensureShared() {
	shared := p.byRole(SeatRoleShared)
	if p.hasUsable(shared) {
		return
	}
	if a := p.takeIdle(0, true); a != nil {
		p.toShared(a)
		return
	}
	if a := p.takeExtra(0, true); a != nil {
		p.toShared(a)
		return
	}
	if len(shared) > 0 {
		return
	}
	if a := p.takeIdle(0, false); a != nil {
		p.toShared(a)
		return
	}
	// 每个号都是大用户的唯一号：腾出负担最轻的一个，它的用户改去与其他大用户合用。
	var pick *SeatAccount
	dedicated := p.byRole(SeatRoleDedicated)
	for _, a := range dedicated {
		if a.Locked || !a.Active || p.anyLocked(a.ID) {
			continue
		}
		if pick == nil || p.load(a.ID, 0) < p.load(pick.ID, 0) {
			pick = a
		}
	}
	if pick == nil {
		return
	}
	if len(dedicated) > 1 {
		p.remove(func(s *Seat) bool { return s.AccountID == pick.ID }, "transferred")
	}
	p.toShared(pick)
}

func (p *seatPlanner) anyLocked(accountID int64) bool {
	for _, s := range p.accountSeats(accountID) {
		if s.Locked {
			return true
		}
	}
	return false
}

// load 是账号上用户的用量总和除以容量，extra 为准备加入的用量。
func (p *seatPlanner) load(accountID int64, extra float64) float64 {
	total := extra
	for _, s := range p.accountSeats(accountID) {
		n := len(p.userSeats(s.UserID, p.account(accountID).Role))
		total += p.demand(s.UserID) / float64(max(n, 1))
	}
	return total / p.account(accountID).capacity()
}

func (p *seatPlanner) toDedicated(a *SeatAccount, userID int64, action string) {
	a.Role = SeatRoleDedicated
	p.add(userID, a.ID, action)
}

// leaveShared 让有专用号可用的大用户离开合用号，返回专用号都在限额、还要留在合用号上的大用户。
// 已经离开过合用号的大用户，之后专用号用满也不再回来。
func (p *seatPlanner) leaveShared(heavy []int64) []int64 {
	var waiting []int64
	for _, userID := range heavy {
		if !p.onShared[userID] {
			continue
		}
		ready := false
		for _, s := range p.userSeats(userID, SeatRoleDedicated) {
			ready = ready || p.account(s.AccountID).ready(p.now)
		}
		if !ready {
			waiting = append(waiting, userID)
			continue
		}
		p.remove(func(s *Seat) bool {
			a := p.account(s.AccountID)
			return s.UserID == userID && !s.Locked && a != nil && a.Role == SeatRoleShared
		}, "left_shared")
	}
	return waiting
}

// ensureHeavySeats 让每个大用户至少有一个专用号；不够时固定与其他大用户合用。
// 分到的号还在限额时，用户先继续用合用号，等专用号能用了再离开。
func (p *seatPlanner) ensureHeavySeats(heavy []int64) {
	// 正在用某个空闲号的大用户先入座，避免他的号被别人领走。
	ordered := append([]int64(nil), heavy...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return p.hasIdleAffinity(ordered[i]) && !p.hasIdleAffinity(ordered[j])
	})
	for _, userID := range ordered {
		seats := p.userSeats(userID, SeatRoleDedicated)
		if len(seats) > 0 {
			accounts := make([]*SeatAccount, 0, len(seats))
			for _, s := range seats {
				accounts = append(accounts, p.account(s.AccountID))
			}
			if !p.hasUsable(accounts) {
				if a := p.takeIdle(userID, true); a != nil {
					p.toDedicated(a, userID, "boost")
				}
			}
			continue
		}
		p.onShared[userID] = true
		a := p.takeIdle(userID, false)
		if a == nil {
			a = p.takeExtra(userID, false)
		}
		if shared := p.byRole(SeatRoleShared); a == nil && len(shared) > 1 {
			a = p.releaseShared(shared)
		}
		if a != nil {
			p.toDedicated(a, userID, "dedicated")
			continue
		}
		if a = p.lightestDedicated(userID); a != nil {
			p.add(userID, a.ID, "co_tenant")
			continue
		}
		// 只有一个号时所有人合用。
		if shared := p.byRole(SeatRoleShared); len(shared) > 0 && len(p.userSeats(userID, SeatRoleShared)) == 0 {
			p.add(userID, shared[0].ID, "shared")
		}
	}
}

func (p *seatPlanner) hasIdleAffinity(userID int64) bool {
	for accountID, cost := range p.usage.Affinity[userID] {
		if a := p.account(accountID); cost > 0 && a != nil && a.Role == SeatRoleIdle {
			return true
		}
	}
	return false
}

func (p *seatPlanner) lightestDedicated(userID int64) *SeatAccount {
	var best *SeatAccount
	for _, a := range p.byRole(SeatRoleDedicated) {
		if a.Locked || !a.Active {
			continue
		}
		if best == nil || a.readiness(p.now) > best.readiness(p.now) ||
			(a.readiness(p.now) == best.readiness(p.now) && p.load(a.ID, p.demand(userID)) < p.load(best.ID, p.demand(userID))) {
			best = a
		}
	}
	return best
}

// releaseShared 让出一个合用号，保留的合用号里必须有现在能用的；原用户由后续步骤重新安排。
func (p *seatPlanner) releaseShared(shared []*SeatAccount) *SeatAccount {
	var pick *SeatAccount
	for _, a := range shared {
		if a.Locked || !a.Active || p.anyLocked(a.ID) {
			continue
		}
		restReady := false
		for _, other := range shared {
			restReady = restReady || (other != a && other.ready(p.now))
		}
		if !restReady {
			continue
		}
		if pick == nil || len(p.accountSeats(a.ID)) < len(p.accountSeats(pick.ID)) {
			pick = a
		}
	}
	if pick != nil {
		p.remove(func(s *Seat) bool { return s.AccountID == pick.ID }, "transferred")
		pick.Role = SeatRoleIdle
	}
	return pick
}

// splitCoTenants 有号时把合用的大用户分开，负担最重的号先拆。合用的号现在能用时，只换到同样能用的号。
func (p *seatPlanner) splitCoTenants() {
	skipped := map[int64]bool{}
	for {
		var crowded *SeatAccount
		for _, a := range p.byRole(SeatRoleDedicated) {
			if a.Locked || skipped[a.ID] || len(p.accountSeats(a.ID)) < 2 {
				continue
			}
			if crowded == nil || p.load(a.ID, 0) > p.load(crowded.ID, 0) {
				crowded = a
			}
		}
		if crowded == nil {
			return
		}
		var move *Seat
		for _, s := range p.accountSeats(crowded.ID)[1:] {
			if !s.Locked {
				move = s
			}
		}
		if move == nil {
			skipped[crowded.ID] = true
			continue
		}
		onlyReady := crowded.ready(p.now)
		a := p.takeIdle(move.UserID, onlyReady)
		if a == nil {
			a = p.takeExtra(move.UserID, onlyReady)
		}
		if a == nil {
			skipped[crowded.ID] = true
			continue
		}
		p.toDedicated(a, move.UserID, "split")
		p.remove(func(s *Seat) bool { return s == move }, "split_from")
	}
}

func (p *seatPlanner) ensureSecondShared(light []int64) {
	shared := p.byRole(SeatRoleShared)
	if len(shared) == 0 {
		return
	}
	if len(shared) < seatMinShared {
		a := p.takeIdle(0, false)
		if a == nil {
			a = p.takeExtra(0, false)
		}
		if a == nil {
			return
		}
		p.toShared(a)
		shared = append(shared, a)
	}
	// 合用号长期限额时，有能用的空闲号就先补给普通用户。
	usable := 0
	for _, a := range shared {
		if a.usable(p.now) {
			usable++
		}
	}
	for ; usable < seatMinShared; usable++ {
		a := p.takeIdle(0, true)
		if a == nil {
			break
		}
		p.toShared(a)
		shared = append(shared, a)
	}
	for {
		demand, capacity := 0.0, 0.0
		for _, id := range light {
			demand += p.demand(id)
		}
		for _, a := range shared {
			capacity += a.capacity()
		}
		if demand <= capacity*seatSharedExpandRatio && len(light) < len(shared)*seatMaxUsersPerShared {
			return
		}
		a := p.takeIdle(0, false)
		if a == nil {
			return
		}
		p.toShared(a)
		shared = append(shared, a)
	}
}

// boostHeavy 把剩下的空闲号给大用户：先给只有一个号的，再给满足比例最低的。
func (p *seatPlanner) boostHeavy(heavy []int64) {
	for {
		var pick int64
		pickSeats, pickSatisfaction := 0, 0.0
		for _, userID := range heavy {
			seats := p.userSeats(userID, SeatRoleDedicated)
			satisfaction := p.satisfaction(userID)
			if len(seats) == 0 || satisfaction >= 1 {
				continue
			}
			if !p.seeding && p.now.Sub(newestSeat(seats)) < seatBoostInterval {
				continue
			}
			group, pickGroup := min(len(seats), 2), min(pickSeats, 2)
			if pick == 0 || group < pickGroup || (group == pickGroup && satisfaction < pickSatisfaction) {
				pick, pickSeats, pickSatisfaction = userID, len(seats), satisfaction
			}
		}
		if pick == 0 {
			return
		}
		a := p.takeIdle(pick, false)
		if a == nil {
			return
		}
		p.toDedicated(a, pick, "boost")
	}
}

func newestSeat(seats []*Seat) time.Time {
	var newest time.Time
	for _, s := range seats {
		if s.CreatedAt.After(newest) {
			newest = s.CreatedAt
		}
	}
	return newest
}

// seatLightUsers 给普通用户安排合用号：一个常用，一个备用；名单里长期限额的号太多时再补能用的。
func (p *seatPlanner) seatLightUsers(light []int64) {
	shared := p.byRole(SeatRoleShared)
	for _, userID := range light {
		for len(p.userSeats(userID, SeatRoleShared)) < seatSharedPerUser {
			seats := p.userSeats(userID, SeatRoleShared)
			a := p.pickShared(shared, userID, seats, false)
			if a == nil {
				break
			}
			action := "backup"
			if len(seats) == 0 {
				action = "shared"
			}
			p.add(userID, a.ID, action)
		}
		for {
			seats := p.userSeats(userID, SeatRoleShared)
			usable, limited := 0, (*Seat)(nil)
			for _, s := range seats {
				if p.account(s.AccountID).usable(p.now) {
					usable++
				} else if !s.Locked {
					limited = s
				}
			}
			if usable >= seatSharedPerUser {
				break
			}
			a := p.pickShared(shared, userID, seats, true)
			if a == nil {
				break
			}
			if len(seats) > seatSharedPerUser {
				if limited == nil {
					break
				}
				p.remove(func(s *Seat) bool { return s == limited }, "replaced")
			}
			p.add(userID, a.ID, "backup")
		}
	}
}

func (p *seatPlanner) pickShared(shared []*SeatAccount, userID int64, have []*Seat, onlyUsable bool) *SeatAccount {
	used := map[int64]bool{}
	for _, s := range have {
		used[s.AccountID] = true
	}
	var best *SeatAccount
	better := func(a, b *SeatAccount) bool {
		if ar, br := a.readiness(p.now), b.readiness(p.now); ar != br {
			return ar > br
		}
		af, bf := len(p.accountSeats(a.ID)) >= seatMaxUsersPerShared, len(p.accountSeats(b.ID)) >= seatMaxUsersPerShared
		if af != bf {
			return !af
		}
		if aa, ba := p.affinityTo(a.ID, userID), p.affinityTo(b.ID, userID); aa != ba {
			return aa > ba
		}
		return p.load(a.ID, 0) < p.load(b.ID, 0)
	}
	for _, a := range shared {
		if used[a.ID] || a.Locked || !a.Active || (onlyUsable && !a.usable(p.now)) {
			continue
		}
		if best == nil || better(a, best) {
			best = a
		}
	}
	return best
}

func (p *seatPlanner) renumber() {
	sort.SliceStable(p.state.Seats, func(i, j int) bool {
		a, b := p.state.Seats[i], p.state.Seats[j]
		if a.UserID != b.UserID {
			return a.UserID < b.UserID
		}
		return a.Position < b.Position
	})
	position, last := 0, int64(-1)
	for _, s := range p.state.Seats {
		if s.UserID != last {
			position, last = 0, s.UserID
		}
		s.Position = position
		position++
	}
}
