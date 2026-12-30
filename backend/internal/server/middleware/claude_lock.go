package middleware

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// isClaudeLockedRequest 报告该请求是否应因 Claude 分组被关闭而拒绝。
// 只读的 GET（用量查询、模型列表）不会触达上游，照常放行。
func isClaudeLockedRequest(c *gin.Context, apiKey *service.APIKey) bool {
	if c == nil || c.Request == nil || apiKey == nil || c.Request.Method == http.MethodGet {
		return false
	}
	return apiKey.User.IsClaudeLockedForGroup(apiKey.Group)
}

// abortIfClaudeLocked 拦截 Claude 分组已被关闭的用户。返回 400 而不是 401/403：
// Claude Code 远程会话会把后两者当临时故障反复重试。响应体同时满足 Anthropic 与 OpenAI 客户端的解析格式。
func abortIfClaudeLocked(c *gin.Context, apiKey *service.APIKey) bool {
	if !isClaudeLockedRequest(c, apiKey) {
		return false
	}
	service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonAPIKeyGroupUnavailable)
	MarkIngressRejected(c, IngressRejectGroupNotAllowed)
	c.JSON(http.StatusBadRequest, gin.H{
		"type": "error",
		"error": gin.H{
			"type":    "invalid_request_error",
			"code":    "claude_access_locked",
			"message": service.ClaudeLockedMessage,
		},
	})
	c.Abort()
	return true
}
