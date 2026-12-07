package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 号池逐号状态取值（前端按此渲染，不得新增含身份信息的取值）。
const (
	PlazaPoolSlotAvailable   = "available"
	PlazaPoolSlotCooling     = "cooling"
	PlazaPoolSlotNoData      = "no_data"
	PlazaPoolSlotUnavailable = "unavailable"
)

const (
	// plazaPoolTransparencyMinAccounts 号数少于该值的分组不输出（单个号的用量等于暴露个人用量）。
	plazaPoolTransparencyMinAccounts = 3
	plazaPoolTransparencyCacheTTL    = 2 * time.Minute
	plazaPoolTransparencyErrorTTL    = 30 * time.Second
	plazaPoolTransparencyPctStep     = 5.0
	plazaPoolTransparencyTimeCeil    = 10 * time.Minute
	plazaPoolTransparencyUpdatedStep = 5 * time.Minute
)

// 只读取下列通用窗口字段；严禁读取 passive_usage_7d_oi_* 等特定套餐才有的窗口。
const (
	plazaPoolExtraFiveHourUtil = "session_window_utilization"
	plazaPoolExtraWeeklyUtil   = "passive_usage_7d_utilization"
	plazaPoolExtraWeeklyReset  = "passive_usage_7d_reset"
	plazaPoolExtraSampledAt    = "passive_usage_sampled_at"
)

// PlazaPoolTransparency 模型广场号池实时额度匿名快照（白名单：只含百分比、计数与取整时间）。
// 结果会被缓存并在多个请求间共享，调用方只读不改。
type PlazaPoolTransparency struct {
	FiveHourRemainingPct *int
	WeeklyRemainingPct   *int
	AvailableAccounts    int
	TotalAccounts        int
	NextRecoverAt        *time.Time
	UpdatedAt            *time.Time
	Accounts             []PlazaPoolAccountSlot
}

// PlazaPoolAccountSlot 单个号的匿名额度条：只有排序编号、状态、窗口剩余与取整时间，不含任何身份信息。
type PlazaPoolAccountSlot struct {
	Index                int
	Status               string
	RecoverAt            *time.Time
	FiveHourRemainingPct *int
	FiveHourResetAt      *time.Time
	WeeklyRemainingPct   *int
	WeeklyResetAt        *time.Time
}

type plazaPoolTransparencyCacheEntry struct {
	value     *PlazaPoolTransparency
	expiresAt time.Time
}

// plazaPoolWindow 单个号单个窗口的中间计算结果。
type plazaPoolWindow struct {
	has       bool
	remaining float64    // 未取整剩余 %，0～100
	exhausted bool       // 用量 ≥100% 且重置时间未到
	resetAt   *time.Time // 未到期的重置时间（缺失或已过为 nil）
}

// plazaPoolSlotCalc 单个号的中间计算结果；id 只用于稳定排序，绝不输出。
type plazaPoolSlotCalc struct {
	id        int64
	status    string
	recoverAt *time.Time
	five      plazaPoolWindow
	week      plazaPoolWindow
}

// getPoolTransparency 返回分组号池透明快照（每实例内存缓存 2 分钟；查库失败缓存 30 秒）。
// 号数不足或无法取数时返回 nil。
func (s *ModelPlazaService) getPoolTransparency(ctx context.Context, groupID int64) *PlazaPoolTransparency {
	if s == nil || s.accountRepo == nil || groupID <= 0 {
		return nil
	}

	s.poolTransparencyMu.Lock()
	if entry, ok := s.poolTransparencyCache[groupID]; ok && time.Now().Before(entry.expiresAt) {
		s.poolTransparencyMu.Unlock()
		return entry.value
	}
	s.poolTransparencyMu.Unlock()

	accounts, err := s.accountRepo.ListAllWithFilters(ctx, "", "", "", "", groupID, "")
	var value *PlazaPoolTransparency
	ttl := plazaPoolTransparencyCacheTTL
	if err != nil {
		if ctx.Err() != nil {
			// 请求本身已取消/超时，不代表数据库异常，不写入错误缓存。
			return nil
		}
		slog.Warn("model_plaza_pool_transparency_query_failed", "group_id", groupID, "error", err)
		ttl = plazaPoolTransparencyErrorTTL
	} else {
		value = buildPlazaPoolTransparency(accounts, time.Now())
	}

	s.poolTransparencyMu.Lock()
	if s.poolTransparencyCache == nil {
		s.poolTransparencyCache = make(map[int64]plazaPoolTransparencyCacheEntry)
	}
	s.poolTransparencyCache[groupID] = plazaPoolTransparencyCacheEntry{
		value:     value,
		expiresAt: time.Now().Add(ttl),
	}
	s.poolTransparencyMu.Unlock()
	return value
}

// buildPlazaPoolTransparency 纯计算：由分组下全部未删除的号生成匿名快照；号数 < 3 返回 nil。
func buildPlazaPoolTransparency(accounts []Account, now time.Time) *PlazaPoolTransparency {
	if len(accounts) < plazaPoolTransparencyMinAccounts {
		return nil
	}
	now = now.UTC()

	calcs := make([]plazaPoolSlotCalc, 0, len(accounts))
	var latestSample time.Time
	for i := range accounts {
		acc := &accounts[i]
		calcs = append(calcs, plazaPoolCalcAccount(acc, now))
		if sampled := parseExtraTime(acc.Extra[plazaPoolExtraSampledAt]); !sampled.IsZero() && sampled.After(latestSample) {
			latestSample = sampled
		}
	}

	out := &PlazaPoolTransparency{TotalAccounts: len(accounts)}

	var fiveSum, weekSum float64
	var fiveN, weekN int
	var nextRecover *time.Time
	for i := range calcs {
		c := &calcs[i]
		switch c.status {
		case PlazaPoolSlotAvailable:
			out.AvailableAccounts++
		case PlazaPoolSlotCooling:
			if c.recoverAt != nil && (nextRecover == nil || c.recoverAt.Before(*nextRecover)) {
				t := *c.recoverAt
				nextRecover = &t
			}
		default:
			continue
		}
		if c.five.has {
			fiveSum += c.five.remaining
			fiveN++
		}
		if c.week.has {
			weekSum += c.week.remaining
			weekN++
		}
	}
	if fiveN > 0 {
		out.FiveHourRemainingPct = plazaPoolRoundPctPtr(fiveSum / float64(fiveN))
	}
	if weekN > 0 {
		out.WeeklyRemainingPct = plazaPoolRoundPctPtr(weekSum / float64(weekN))
	}
	out.NextRecoverAt = plazaPoolCeilTimePtr(nextRecover)
	if !latestSample.IsZero() {
		if latestSample.After(now) {
			latestSample = now
		}
		t := latestSample.UTC().Truncate(plazaPoolTransparencyUpdatedStep)
		out.UpdatedAt = &t
	}

	slots := make([]PlazaPoolAccountSlot, 0, len(calcs))
	for i := range calcs {
		c := &calcs[i]
		slot := PlazaPoolAccountSlot{Status: c.status}
		if c.status == PlazaPoolSlotCooling {
			slot.RecoverAt = plazaPoolCeilTimePtr(c.recoverAt)
		}
		if c.five.has {
			slot.FiveHourRemainingPct = plazaPoolRoundPctPtr(c.five.remaining)
			slot.FiveHourResetAt = plazaPoolCeilTimePtr(c.five.resetAt)
		}
		if c.week.has {
			slot.WeeklyRemainingPct = plazaPoolRoundPctPtr(c.week.remaining)
			slot.WeeklyResetAt = plazaPoolCeilTimePtr(c.week.resetAt)
		}
		slots = append(slots, slot)
	}

	// 排序：available（5h 剩余降序 → 本周剩余降序）→ cooling（恢复时间升序）→ no_data → unavailable；
	// 同档按账号 ID 升序保证稳定（ID 只参与排序，不输出）。
	order := make([]int, len(slots))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		sa, sb := &slots[order[a]], &slots[order[b]]
		ra, rb := plazaPoolStatusRank(sa.Status), plazaPoolStatusRank(sb.Status)
		if ra != rb {
			return ra < rb
		}
		switch sa.Status {
		case PlazaPoolSlotAvailable:
			if fa, fb := plazaPoolPctOrMinus(sa.FiveHourRemainingPct), plazaPoolPctOrMinus(sb.FiveHourRemainingPct); fa != fb {
				return fa > fb
			}
			if wa, wb := plazaPoolPctOrMinus(sa.WeeklyRemainingPct), plazaPoolPctOrMinus(sb.WeeklyRemainingPct); wa != wb {
				return wa > wb
			}
		case PlazaPoolSlotCooling:
			ta, tb := sa.RecoverAt, sb.RecoverAt
			switch {
			case ta != nil && tb != nil && !ta.Equal(*tb):
				return ta.Before(*tb)
			case ta != nil && tb == nil:
				return true
			case ta == nil && tb != nil:
				return false
			}
		}
		return calcs[order[a]].id < calcs[order[b]].id
	})

	out.Accounts = make([]PlazaPoolAccountSlot, 0, len(slots))
	for pos, idx := range order {
		slot := slots[idx]
		slot.Index = pos + 1
		out.Accounts = append(out.Accounts, slot)
	}
	return out
}

// plazaPoolCalcAccount 计算单个号的状态与两个窗口（只读通用窗口字段）。
func plazaPoolCalcAccount(acc *Account, now time.Time) plazaPoolSlotCalc {
	c := plazaPoolSlotCalc{id: acc.ID}

	fiveUtil, fiveHas := plazaPoolExtraFloat(acc.Extra, plazaPoolExtraFiveHourUtil)
	c.five = plazaPoolBuildWindow(fiveUtil, fiveHas, acc.SessionWindowEnd, now)

	weekUtil, weekHas := plazaPoolExtraFloat(acc.Extra, plazaPoolExtraWeeklyUtil)
	var weekReset *time.Time
	if raw, ok := plazaPoolExtraFloat(acc.Extra, plazaPoolExtraWeeklyReset); ok && raw > 0 {
		sec := int64(raw)
		if sec > 1e11 { // 兼容毫秒时间戳
			sec /= 1000
		}
		t := time.Unix(sec, 0).UTC()
		weekReset = &t
	}
	c.week = plazaPoolBuildWindow(weekUtil, weekHas, weekReset, now)

	if acc.Status != StatusActive || !acc.Schedulable {
		c.status = PlazaPoolSlotUnavailable
		return c
	}

	var recoverAt *time.Time
	consider := func(t *time.Time) {
		if t == nil || !t.After(now) {
			return
		}
		if recoverAt == nil || t.After(*recoverAt) {
			v := t.UTC()
			recoverAt = &v
		}
	}
	consider(acc.RateLimitResetAt)
	consider(acc.OverloadUntil)
	consider(acc.TempUnschedulableUntil)
	if c.five.exhausted {
		consider(c.five.resetAt)
	}
	if c.week.exhausted {
		consider(c.week.resetAt)
	}
	if recoverAt != nil {
		c.status = PlazaPoolSlotCooling
		c.recoverAt = recoverAt
		return c
	}

	if !c.five.has && !c.week.has {
		c.status = PlazaPoolSlotNoData
		return c
	}
	c.status = PlazaPoolSlotAvailable
	return c
}

// plazaPoolBuildWindow 按口径计算窗口剩余：用量不存在视为无数据；重置时间已过按 100% 剩余且不返回重置时间。
func plazaPoolBuildWindow(util float64, has bool, resetAt *time.Time, now time.Time) plazaPoolWindow {
	if !has {
		return plazaPoolWindow{}
	}
	w := plazaPoolWindow{has: true}
	if resetAt != nil && !resetAt.After(now) {
		w.remaining = 100
		return w
	}
	w.remaining = math.Max(0, math.Min(100, 100-util*100))
	if resetAt != nil {
		t := resetAt.UTC()
		w.resetAt = &t
		w.exhausted = util >= 1
	}
	return w
}

// plazaPoolExtraFloat 宽松解析 Extra 数值，并区分"没有"（缺失/nil/空串/非数字）与 0。
func plazaPoolExtraFloat(extra map[string]any, key string) (float64, bool) {
	raw, ok := extra[key]
	if !ok || raw == nil {
		return 0, false
	}
	var f float64
	switch v := raw.(type) {
	case float64:
		f = v
	case float32:
		f = float64(v)
	case int:
		f = float64(v)
	case int32:
		f = float64(v)
	case int64:
		f = float64(v)
	case json.Number:
		parsed, err := v.Float64()
		if err != nil {
			return 0, false
		}
		f = parsed
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return 0, false
		}
		f = parsed
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func plazaPoolRoundPctPtr(x float64) *int {
	v := int(math.Round(x/plazaPoolTransparencyPctStep)) * int(plazaPoolTransparencyPctStep)
	if v < 0 {
		v = 0
	} else if v > 100 {
		v = 100
	}
	return &v
}

// plazaPoolCeilTimePtr 向上取整到 10 分钟（已在整 10 分钟上的不动），统一为 UTC。
func plazaPoolCeilTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	utc := t.UTC()
	out := utc.Truncate(plazaPoolTransparencyTimeCeil)
	if !out.Equal(utc) {
		out = out.Add(plazaPoolTransparencyTimeCeil)
	}
	return &out
}

func plazaPoolStatusRank(status string) int {
	switch status {
	case PlazaPoolSlotAvailable:
		return 0
	case PlazaPoolSlotCooling:
		return 1
	case PlazaPoolSlotNoData:
		return 2
	default:
		return 3
	}
}

func plazaPoolPctOrMinus(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}
