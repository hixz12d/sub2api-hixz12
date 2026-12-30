package service

import (
	"context"
	"log/slog"
	"strings"
)

// ClaudeLockedMessage 是 Claude 分组被关闭后返回给客户的提示。
const ClaudeLockedMessage = "你的 Claude 使用权限已暂停：请求触发了官方安全限制，请联系管理员解开（其他分组不受影响）"

const maxClaudeLockReasonRunes = 200

// claudeRefusalLocker 由用户仓储实现：仅当用户开启了敏感限制且尚未锁定时才写入，
// 条件与写入在同一条 UPDATE 里完成，并发拒答只会有一次返回 true。
type claudeRefusalLocker interface {
	LockClaudeOnRefusal(ctx context.Context, userID int64, reason string) (bool, error)
}

// IsClaudeLockedForGroup 报告该用户是否因上游拒答被关闭了此分组（仅 Claude 分组受影响）。
func (u *User) IsClaudeLockedForGroup(group *Group) bool {
	return u != nil && u.ClaudeLockedAt != nil && group != nil && group.Platform == PlatformAnthropic
}

// LockClaudeOnRefusal 在上游 Claude 拒答后关闭该用户的 Claude 分组使用权限。
// 未开启敏感限制的用户不受影响。不依赖风控总开关与审核范围。
func (s *ContentModerationService) LockClaudeOnRefusal(ctx context.Context, userID int64, category, model string) {
	if s == nil || userID <= 0 {
		return
	}
	locker, ok := s.userRepo.(claudeRefusalLocker)
	if !ok {
		return
	}
	reason := strings.TrimSpace(category)
	if model = strings.TrimSpace(model); model != "" {
		reason = strings.TrimSpace(reason + " · " + model)
	}
	locked, err := locker.LockClaudeOnRefusal(ctx, userID, trimRunes(reason, maxClaudeLockReasonRunes))
	if err != nil {
		slog.Error("claude_refusal_guard.lock_failed", "user_id", userID, "error", err)
		return
	}
	if !locked {
		return
	}
	if s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, userID)
	}
	slog.Warn("claude_refusal_guard.locked", "user_id", userID, "category", category, "model", model)
}
