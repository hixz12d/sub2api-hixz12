package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// 分组「强制 Fast / Ultrafast」遇到上游容量降载时的临时让位。
//
// 强制档位会把请求的 service_tier 统一改写成 priority（或 ultrafast）。OpenAI 的
// Fast 通道可能按模型单独降载：同一账号、同一模型的普通档仍然正常，带 priority
// 的请求却在流内收到 server_is_overloaded，并附带数分钟的 retry-after。强制档位
// 每次转发都会重新写回 priority，所以网关自带的出字前重试和客户端重试都会继续
// 撞上同一条满载通道，用户看到的就是连续的 503。
//
// 这里按「账号 + 上游模型 + 强制档位」记一个进程内短时标记：带强制档位的请求被
// 判定为容量降载后，标记有效期内 openAIGroupForcedServiceTier 不再强制该档位，
// 请求按客户端原样发出（客户端自己选了 Fast 的仍然保留）。本次请求自带的出字前
// 重试会立刻以普通档重新发出。标记只存在本实例内存里，到期自动恢复强制。
const (
	openAIForcedTierOverloadDefaultCooldown = 5 * time.Minute
	openAIForcedTierOverloadMinCooldown     = time.Minute
	openAIForcedTierOverloadMaxCooldown     = 10 * time.Minute
)

type openAIForcedTierOverloadKey struct {
	accountID int64
	model     string
	tier      string
}

// openAIForcedTierOverloads: openAIForcedTierOverloadKey -> time.Time（让位截止时间）。
// 键的数量受「账号 × 模型 × 档位」约束，过期键在下次查询时删除。
var openAIForcedTierOverloads sync.Map

func newOpenAIForcedTierOverloadKey(accountID int64, model, tier string) openAIForcedTierOverloadKey {
	return openAIForcedTierOverloadKey{
		accountID: accountID,
		model:     strings.ToLower(strings.TrimSpace(model)),
		tier:      strings.ToLower(strings.TrimSpace(tier)),
	}
}

// openAIForcedTierSuppressed 报告该账号该模型的强制档位当前是否因上游降载而让位。
func openAIForcedTierSuppressed(accountID int64, model, tier string) bool {
	if accountID <= 0 || strings.TrimSpace(model) == "" || strings.TrimSpace(tier) == "" {
		return false
	}
	key := newOpenAIForcedTierOverloadKey(accountID, model, tier)
	value, ok := openAIForcedTierOverloads.Load(key)
	if !ok {
		return false
	}
	if until, _ := value.(time.Time); time.Now().Before(until) {
		return true
	}
	openAIForcedTierOverloads.CompareAndDelete(key, value)
	return false
}

// suppressOpenAIForcedTier 打开或延长让位标记，返回截止时间以及是否为新打开。
func suppressOpenAIForcedTier(accountID int64, model, tier string, retryAfter time.Duration) (time.Time, bool) {
	cooldown := retryAfter
	if cooldown <= 0 {
		cooldown = openAIForcedTierOverloadDefaultCooldown
	}
	if cooldown < openAIForcedTierOverloadMinCooldown {
		cooldown = openAIForcedTierOverloadMinCooldown
	}
	if cooldown > openAIForcedTierOverloadMaxCooldown {
		cooldown = openAIForcedTierOverloadMaxCooldown
	}
	now := time.Now()
	until := now.Add(cooldown)
	previous, loaded := openAIForcedTierOverloads.Swap(newOpenAIForcedTierOverloadKey(accountID, model, tier), until)
	if !loaded {
		return until, true
	}
	previousUntil, _ := previous.(time.Time)
	return until, !now.Before(previousUntil)
}

type openAIForcedTierTraceKey struct{}

// openAIForcedTierTrace 记录一次转发里分组强制写入的档位，失败时据此判断要不要让位。
type openAIForcedTierTrace struct {
	mu        sync.Mutex
	accountID int64
	model     string
	tier      string
}

// withOpenAIForcedTierTrace 给一次转发挂上档位记录；已有记录时沿用（嵌套转发共用一份）。
func withOpenAIForcedTierTrace(ctx context.Context) context.Context {
	if ctx == nil {
		return ctx
	}
	if _, ok := ctx.Value(openAIForcedTierTraceKey{}).(*openAIForcedTierTrace); ok {
		return ctx
	}
	return context.WithValue(ctx, openAIForcedTierTraceKey{}, &openAIForcedTierTrace{})
}

func recordOpenAIForcedTier(ctx context.Context, accountID int64, model, tier string) {
	if ctx == nil {
		return
	}
	trace, _ := ctx.Value(openAIForcedTierTraceKey{}).(*openAIForcedTierTrace)
	if trace == nil {
		return
	}
	trace.mu.Lock()
	trace.accountID = accountID
	trace.model = strings.TrimSpace(model)
	trace.tier = tier
	trace.mu.Unlock()
}

// openAIFailoverIsCapacityShed 识别上游明确的容量降载（server_is_overloaded /
// "Our servers are currently overloaded"），其他瞬时错误不触发让位。
func openAIFailoverIsCapacityShed(err error) (*UpstreamFailoverError, bool) {
	var failoverErr *UpstreamFailoverError
	if err == nil || !errors.As(err, &failoverErr) || failoverErr == nil {
		return nil, false
	}
	if failoverErr.IsOpenAICapacityShed() {
		return failoverErr, true
	}
	return failoverErr, failoverErr.RequestScopedTransient && isOpenAICapacityShedMessage(failoverErr.ClientMessage)
}

// noteOpenAIForcedTierCapacityShed 在 HTTP 转发返回容量降载时，让本次强制写入的档位让位。
func (s *OpenAIGatewayService) noteOpenAIForcedTierCapacityShed(ctx context.Context, account *Account, err error) {
	if ctx == nil || account == nil || account.Platform != PlatformOpenAI {
		return
	}
	failoverErr, ok := openAIFailoverIsCapacityShed(err)
	if !ok {
		return
	}
	trace, _ := ctx.Value(openAIForcedTierTraceKey{}).(*openAIForcedTierTrace)
	if trace == nil {
		return
	}
	trace.mu.Lock()
	accountID, model, tier := trace.accountID, trace.model, trace.tier
	trace.mu.Unlock()
	if accountID != account.ID || model == "" || tier == "" {
		return
	}
	markOpenAIForcedTierOverloaded(ctx, account, model, tier, failoverErr.UpstreamRetryAfter, "http")
}

// noteOpenAIForcedTierCapacityShedFromBody 供 WebSocket 桥接路径使用：档位在入站帧上
// 已写好，这里按实际发出的请求体判断它是否就是分组强制的档位。
func (s *OpenAIGatewayService) noteOpenAIForcedTierCapacityShedFromBody(ctx context.Context, account *Account, body []byte, headers http.Header, payload []byte) {
	if ctx == nil || account == nil || account.Platform != PlatformOpenAI || len(body) == 0 {
		return
	}
	model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	sentTier := normalizedOpenAIServiceTierValue(gjson.GetBytes(body, "service_tier").String())
	if model == "" || sentTier == "" {
		return
	}
	if forced := openAIGroupForcedServiceTier(ctx, account, model); forced == "" || forced != sentTier {
		return
	}
	retryAfter, _ := parseUpstreamRetryAfterDelay(headers, payload)
	markOpenAIForcedTierOverloaded(ctx, account, model, sentTier, retryAfter, "ws_http_bridge")
}

func markOpenAIForcedTierOverloaded(ctx context.Context, account *Account, model, tier string, retryAfter time.Duration, path string) {
	until, opened := suppressOpenAIForcedTier(account.ID, model, tier, retryAfter)
	if !opened {
		return
	}
	logger.FromContext(ctx).Warn("openai.forced_service_tier_suppressed",
		zap.Int64("account_id", account.ID),
		zap.String("model", model),
		zap.String("tier", tier),
		zap.Time("until", until),
		zap.Duration("upstream_retry_after", retryAfter),
		zap.String("path", path),
	)
}
