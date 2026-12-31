package service

import (
	"math"
	"sort"
	"time"
)

// 固定分号的分配规则。这里只做纯计算：输入当前名单和用量，直接改写 SeatState，
// 读写数据库和请求期过滤在 account_seats.go。
//
// 首要约束是每个账号一共见过多少用户：真正用过的人数永久累计，用户离开后名额不恢复。
// 专用号只给一个用户，合用号最多 seatMaxUsersPerShared 人；已经超过的账号只留给以前用过它的用户。
// 名额不够时宁可拒绝新用户，也不往账号里多塞人。只有管理员手动指定不受限制。
//
// 分配顺序：1 个合用号 → 每个大用户单独一个号 → 给新用户留出合用名额 → 按用量满足比例给大用户加号。
// 普通用户在真正发请求时才入座，名单里的号都快用满时再补备用号。已经分好的关系只在账号失效、
// 用户长期不用、大用户的备用号闲置、普通用户升为大用户或有新账号时改变。
//
// 近 7 天用量满 seatHeavyWeeklyUSD，或在合用号上用满一半周额度的用户算大用户。

const (
	SeatRoleIdle      = ""
	SeatRoleShared    = "shared"
	SeatRoleDedicated = "dedicated"

	seatHeavyWeeklyUSD      = 200.0
	SeatDefaultWeeklyUSD    = 250.0
	seatUsableCapacityRatio = 0.9
	seatMaxUsersPerShared   = 4
	seatMaxUsersPerOwned    = 1
	seatSharedPerUser       = 2
	seatMinFreeSlots        = 2
	seatSoftWeekly          = 0.85
	seatSoftSession         = 0.80
	seatBackupSession       = 0.70
	seatRefuseUsage         = 0.90 // CRelay 默认从这里起拒绝新对话
	seatFairShareWeekly     = 0.50
	seatSpareWeekly         = 0.10
	seatSizeGap             = 1.5

	seatReleaseSpareAfter = 3 * 24 * time.Hour // 和 SeatUsage.Affinity 的统计时长一致
	seatReleaseExtraAfter = 7 * 24 * time.Hour
	seatReleaseAllAfter   = 14 * 24 * time.Hour
	seatDeadConfirm       = 3 * time.Minute
	seatLongLimit         = 6 * time.Hour
	seatBoostInterval     = time.Hour
	seatUnusedAfter       = 30 * time.Minute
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
	People      int        `json:"people"`
	DeadSince   *time.Time `json:"-"`
}

// Seat 是一个用户在一个账号上的固定位置，Position 越小越先用。
type Seat struct {
	UserID    int64     `json:"user_id"`
	AccountID int64     `json:"account_id"`
	Position  int       `json:"position"`
	Locked    bool      `json:"locked"`
	CreatedAt time.Time `json:"created_at"`
	// OverShare 表示用户在这个合用号上已用满本周的份额，暂停新对话；只在管理端概览里计算。
	OverShare bool `json:"over_share"`
}

// SeatDemand 是一个用户近期的标准价用量。
type SeatDemand struct {
	Email    string
	Username string
	Admin    bool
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
	Met      map[int64]map[int64]bool    // 账号 → 用过它的全部用户，管理员不算
	Cycle    map[int64]map[int64]float64 // 账号 → 用户 → 本 7 天周期用量，管理员不算
}

type seatPlanner struct {
	state   *SeatState
	usage   *SeatUsage
	now     time.Time
	seeding bool
	// requester 是正在发请求、等着分号的用户；后台定时计算时为 0。
	requester int64
	// onShared 是本轮开始时在合用号上，或本轮刚成为大用户的用户。
	onShared map[int64]bool
}

// PlanSeats 按规则调整名单，返回是否有变化。requester 是正在等号的用户，没有时传 0。
func PlanSeats(state *SeatState, usage *SeatUsage, now time.Time, requester int64) bool {
	p := &seatPlanner{state: state, usage: usage, now: now, requester: requester, seeding: len(state.Seats) == 0, onShared: map[int64]bool{}}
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
	p.reserveSlots()
	p.boostHeavy(heavy)
	p.seatLightUsers(append(light, p.leaveShared(heavy)...))
	p.renumber()
	reordered := p.orderBySize()
	return len(state.Events) > before || reordered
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

// open 表示账号现在能接新对话，而且离限额还有余量。
func (a *SeatAccount) open(now time.Time) bool {
	return a.ready(now) && a.Session < seatBackupSession && a.Weekly < seatSoftWeekly
}

// quotaReset 返回额度用完的账号什么时候恢复；没用完或恢复时间未知时返回零值。
// refused 为真时，用到 seatRefuseUsage 但还没标限额的号也算用完。
func (a *SeatAccount) quotaReset(now time.Time, refused bool) time.Time {
	var reset time.Time
	if a.LimitedTill != nil && a.LimitedTill.After(now) {
		// 用量不高却停用的，是上游过载之类的短暂故障，不算额度用完。
		if a.Session >= seatRefuseUsage || a.Weekly >= seatRefuseUsage {
			reset = *a.LimitedTill
		}
		return reset
	}
	if refused && a.Session >= seatRefuseUsage && a.SessionEnd != nil {
		reset = *a.SessionEnd
	}
	if refused && a.Weekly >= seatRefuseUsage && a.WeeklyReset != nil && a.WeeklyReset.After(reset) {
		reset = *a.WeeklyReset
	}
	return reset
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
	return SeatDefaultWeeklyUSD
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

// people 返回用过这个号或名单上有它的用户，管理员不算。
func (p *seatPlanner) people(accountID int64) map[int64]bool {
	out := map[int64]bool{}
	for userID := range p.usage.Met[accountID] {
		out[userID] = true
	}
	for _, s := range p.accountSeats(accountID) {
		if d := p.usage.Users[s.UserID]; d == nil || !d.Admin {
			out[s.UserID] = true
		}
	}
	return out
}

// fits 表示让用户用这个号不会超过人数上限；以前用过的不算新增。
func (p *seatPlanner) fits(a *SeatAccount, userID int64, limit int) bool {
	people := p.people(a.ID)
	return people[userID] || len(people) < limit
}

// slots 是账号还能接待的新用户数。
func (p *seatPlanner) slots(a *SeatAccount) int {
	return max(seatMaxUsersPerShared-len(p.people(a.ID)), 0)
}

func (p *seatPlanner) demand(userID int64) float64 {
	if d := p.usage.Users[userID]; d != nil {
		return math.Max(d.Week, d.PrevWeek)
	}
	return 0
}

// overWeeklyShare 返回在合用号上已用掉本周期一半额度的用户。名单上没有别人在用时不限制。
func overWeeklyShare(a *SeatAccount, seated map[int64]bool, used map[int64]float64) map[int64]bool {
	if a == nil || a.Role != SeatRoleShared || a.Weekly < seatFairShareWeekly {
		return nil
	}
	out := map[int64]bool{}
	for userID, cost := range used {
		if !seated[userID] || cost < a.capacity()*seatFairShareWeekly {
			continue
		}
		for other, otherCost := range used {
			if other != userID && seated[other] && otherCost > 0 {
				out[userID] = true
				break
			}
		}
	}
	return out
}

func (p *seatPlanner) overShare(userID, accountID int64) bool {
	seated := map[int64]bool{}
	for _, s := range p.accountSeats(accountID) {
		seated[s.UserID] = true
	}
	return overWeeklyShare(p.account(accountID), seated, p.usage.Cycle[accountID])[userID]
}

// heavy 表示用户该用专用号：已经有专用号、近 7 天用量大，或在合用号上用满了份额。
func (p *seatPlanner) heavy(userID int64) bool {
	if len(p.userSeats(userID, SeatRoleDedicated)) > 0 {
		return true
	}
	if d := p.usage.Users[userID]; d == nil || d.Week >= seatHeavyWeeklyUSD {
		return d != nil
	}
	return p.overAnyShare(userID)
}

// overAnyShare 表示用户在名单里的某个合用号上用满了本周的份额。
func (p *seatPlanner) overAnyShare(userID int64) bool {
	for _, s := range p.userSeats(userID, SeatRoleShared) {
		if p.overShare(userID, s.AccountID) {
			return true
		}
	}
	return false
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

// releaseUnused 收回长期不用的位置和占了名额却没用过的合用号位置，并把没人用的专用号放回空闲。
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
		d := p.usage.Users[s.UserID]
		return !s.Locked && d != nil && !d.Admin && p.account(s.AccountID).Role == SeatRoleShared &&
			p.now.Sub(s.CreatedAt) > seatUnusedAfter && !p.usage.Met[s.AccountID][s.UserID]
	}, "unused")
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
	for _, userID := range p.dedicatedUsers() {
		p.releaseSpare(userID)
	}
	for _, a := range p.byRole(SeatRoleDedicated) {
		if !a.Locked && len(p.accountSeats(a.ID)) == 0 {
			a.Role = SeatRoleIdle
		}
	}
}

// releaseSpare 收回大用户闲置的备用号：分到满 3 天、这 3 天几乎没用过，而且他手里还有别的号有余量。
func (p *seatPlanner) releaseSpare(userID int64) {
	if p.usage.Users[userID] == nil {
		return // 用量还没查过，不判断
	}
	seats := p.userSeats(userID, SeatRoleDedicated)
	for i := len(seats) - 1; i > 0; i-- {
		s, a := seats[i], p.account(seats[i].AccountID)
		if s.Locked || a.Locked || p.now.Sub(s.CreatedAt) < seatReleaseSpareAfter ||
			p.usage.Affinity[userID][a.ID] >= a.capacity()*seatSpareWeekly {
			continue
		}
		rest := append(append([]*Seat(nil), seats[:i]...), seats[i+1:]...)
		if !p.hasOpen(rest) {
			continue
		}
		p.remove(func(own *Seat) bool { return own == s }, "released")
		seats = rest
	}
}

func (p *seatPlanner) splitUsers() (heavy, light []int64) {
	seen := map[int64]bool{}
	add := func(id int64) {
		if seen[id] {
			return
		}
		seen[id] = true
		if p.heavy(id) {
			heavy = append(heavy, id)
		} else {
			light = append(light, id)
		}
	}
	for id, d := range p.usage.Users {
		if len(p.userSeats(id, SeatRoleShared))+len(p.userSeats(id, SeatRoleDedicated)) == 0 &&
			id != p.requester && !d.LastUsed.IsZero() && p.now.Sub(d.LastUsed) > seatReleaseAllAfter {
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
		if p.usage.Users[id] == nil {
			continue
		}
		if p.heavy(id) {
			total -= byAccount[accountID]
		} else {
			total += byAccount[accountID]
		}
	}
	return total
}

// takeIdle 取一个空闲号，userID 为 0 时用作合用号。优先现在能用的；合用号再看剩余名额，
// 专用号只取没有别人用过或自己用过的；然后是正在用的，最后按容量：专用号先给大的，合用号先给小的。
func (p *seatPlanner) takeIdle(userID int64, onlyReady bool) *SeatAccount {
	var candidates []*SeatAccount
	for _, a := range p.byRole(SeatRoleIdle) {
		if a.Active && !a.Locked && (!onlyReady || a.ready(p.now)) && (userID == 0 || p.fits(a, userID, seatMaxUsersPerOwned)) {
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
		if userID == 0 && p.slots(a) != p.slots(b) {
			return p.slots(a) > p.slots(b)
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

// takeExtra 从号最多的大用户那里永久转走最后一个号，同样受人数上限约束。对方至少留一个号；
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
			met := p.usage.Met[a.ID]
			if exceptUser == 0 && len(met) >= seatMaxUsersPerShared || exceptUser > 0 && len(met) > 0 && !met[exceptUser] {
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
	// 每个号都是大用户的唯一号：腾出负担最轻的一个作合用号，它的用户也改用合用号。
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

// ensureHeavySeats 让每个大用户至少有一个专用号；没有合适的号时先用合用号，等加了号再分。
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
		if a != nil {
			p.toDedicated(a, userID, "dedicated")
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

// reserveSlots 给新用户留出合用名额，不够时把空闲号设为合用号。
func (p *seatPlanner) reserveSlots() {
	free := 0
	for _, a := range p.byRole(SeatRoleShared) {
		if !a.Locked && a.usable(p.now) {
			free += p.slots(a)
		}
	}
	for free < seatMinFreeSlots {
		a := p.takeIdle(0, false)
		if a == nil || p.slots(a) == 0 {
			return
		}
		p.toShared(a)
		free += p.slots(a)
	}
}

// boostHeavy 把剩下的空闲号给号都快用满的大用户：先给只有一个号的，再给满足比例最低的。
// 首次分配时没有实时状态可看，按满足比例预先分好。
func (p *seatPlanner) boostHeavy(heavy []int64) {
	skipped := map[int64]bool{}
	for {
		var pick int64
		pickSeats, pickSatisfaction := 0, 0.0
		for _, userID := range heavy {
			seats := p.userSeats(userID, SeatRoleDedicated)
			satisfaction := p.satisfaction(userID)
			if len(seats) == 0 || skipped[userID] || (p.seeding && satisfaction >= 1) {
				continue
			}
			if !p.seeding && (p.now.Sub(newestSeat(seats)) < seatBoostInterval || p.hasOpen(seats)) {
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
			skipped[pick] = true
			continue
		}
		p.toDedicated(a, pick, "boost")
	}
}

// hasOpen 表示名单里还有现在能接新对话、离限额有余量的号，不必再加。
func (p *seatPlanner) hasOpen(seats []*Seat) bool {
	for _, s := range seats {
		if p.account(s.AccountID).open(p.now) {
			return true
		}
	}
	return false
}

// orderBySize 让大用户先用容量大的号，小号留作后备；合用的号按人数平分后比较。
// 差距不到 seatSizeGap 倍时保持原来的先后，避免估算的小波动让顺序来回变。
func (p *seatPlanner) orderBySize() bool {
	share := func(s *Seat) float64 {
		return p.account(s.AccountID).capacity() / float64(len(p.accountSeats(s.AccountID)))
	}
	changed := false
	for _, userID := range p.dedicatedUsers() {
		seats := p.userSeats(userID, SeatRoleDedicated)
		for i := 1; i < len(seats); i++ {
			for j := i; j > 0 && share(seats[j]) >= share(seats[j-1])*seatSizeGap; j-- {
				seats[j].Position, seats[j-1].Position = seats[j-1].Position, seats[j].Position
				seats[j], seats[j-1] = seats[j-1], seats[j]
				changed = true
			}
		}
	}
	return changed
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

// seatLightUsers 给普通用户安排合用号。只有正在发请求的用户才占新名额：没有号，或名单里的号
// 都长期限额、都快用满时分一个。平时的备用号只从他用过的号里选，不增加账号见过的人数。
func (p *seatPlanner) seatLightUsers(light []int64) {
	for _, userID := range light {
		seats := p.userSeats(userID, SeatRoleShared)
		usable := false
		for _, s := range seats {
			usable = usable || p.account(s.AccountID).usable(p.now)
		}
		// 用满一周份额的用户不补合用号，只等专用号。
		if userID == p.requester && usable && len(seats) <= seatSharedPerUser && !p.hasOpen(seats) && !p.overAnyShare(userID) {
			if a := p.pickBackup(userID); a != nil {
				if a.Role == SeatRoleIdle {
					p.toShared(a)
				}
				p.add(userID, a.ID, "backup")
			}
		}
		if (userID == p.requester || p.seeding) && !usable && len(seats) <= seatSharedPerUser {
			a := p.pickShared(userID, false)
			if a == nil || !a.usable(p.now) {
				if idle := p.takeIdle(0, true); idle != nil && p.fits(idle, userID, seatMaxUsersPerShared) {
					p.toShared(idle)
					a = idle
				}
			}
			switch {
			case a == nil:
			case len(seats) == 0:
				p.add(userID, a.ID, "shared")
			case a.usable(p.now):
				p.add(userID, a.ID, "backup")
			}
		}
		if n := len(p.userSeats(userID, SeatRoleShared)); n > 0 && n < seatSharedPerUser {
			if a := p.pickShared(userID, true); a != nil {
				p.add(userID, a.ID, "backup")
			}
		}
	}
}

// pickShared 给用户挑一个还没在名单里的合用号，onlyMet 为真时只挑他用过的。
// 几小时内能用的优先，其次是他用过的，再看现在能不能用、近期用量和负担。
func (p *seatPlanner) pickShared(userID int64, onlyMet bool) *SeatAccount {
	used := map[int64]bool{}
	for _, s := range p.userSeats(userID, SeatRoleShared) {
		used[s.AccountID] = true
	}
	var best *SeatAccount
	better := func(a, b *SeatAccount) bool {
		if au, bu := a.usable(p.now), b.usable(p.now); au != bu {
			return au
		}
		if am, bm := p.usage.Met[a.ID][userID], p.usage.Met[b.ID][userID]; am != bm {
			return am
		}
		if ao, bo := a.open(p.now), b.open(p.now); ao != bo {
			return ao
		}
		if ar, br := a.ready(p.now), b.ready(p.now); ar != br {
			return ar
		}
		if aa, ba := p.affinityTo(a.ID, userID), p.affinityTo(b.ID, userID); aa != ba {
			return aa > ba
		}
		return p.load(a.ID, 0) < p.load(b.ID, 0)
	}
	for _, a := range p.byRole(SeatRoleShared) {
		if used[a.ID] || a.Locked || !a.Active || !p.fits(a, userID, seatMaxUsersPerShared) || (onlyMet && !p.usage.Met[a.ID][userID]) {
			continue
		}
		if best == nil || better(a, best) {
			best = a
		}
	}
	return best
}

// pickBackup 给号都快用满的普通用户挑一个还有余量的号，空闲号也算：先挑他用过的，再挑负担最轻的。
// 没用过的号要占一个新名额；老用户能接着用优先于给新用户留名额。
func (p *seatPlanner) pickBackup(userID int64) *SeatAccount {
	if d := p.usage.Users[userID]; d == nil || d.Admin {
		return nil
	}
	used := map[int64]bool{}
	for _, s := range p.userSeats(userID, SeatRoleShared) {
		used[s.AccountID] = true
	}
	var best *SeatAccount
	for _, a := range append(p.byRole(SeatRoleShared), p.byRole(SeatRoleIdle)...) {
		met := p.usage.Met[a.ID][userID]
		if used[a.ID] || a.Locked || !a.open(p.now) || !p.fits(a, userID, seatMaxUsersPerShared) {
			continue
		}
		if best == nil || (met && !p.usage.Met[best.ID][userID]) ||
			(met == p.usage.Met[best.ID][userID] && p.load(a.ID, 0) < p.load(best.ID, 0)) {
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
