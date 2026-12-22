package service

import (
	"io"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/cespare/xxhash/v2"
	"github.com/tidwall/gjson"
)

// explicitSessionBodyPaths 是正文里表示"同一段对话"的字段，按优先级排列。
// 请求编号每次都变，metadata.user_id 可能只代表用户，都不能放进来。
var explicitSessionBodyPaths = []string{
	"session_id",
	"conversation_id",
	"prompt_cache_key",
	"metadata.session_id",
}

// explicitSessionHash 用客户端自带的会话 ID（请求头优先，其次正文字段）计算粘性标识。
// 不同 API Key 的相同 ID 互不影响；没有有效 ID 时返回空串。
func explicitSessionHash(parsed *ParsedRequest) string {
	if parsed == nil || parsed.protocol == domain.PlatformGemini {
		return ""
	}
	sessionID := ""
	if parsed.SessionContext != nil {
		sessionID = sanitizeSessionID(parsed.SessionContext.ClientSessionID)
	}
	if sessionID == "" && parsed.Body != nil {
		body := parsed.Body.Bytes()
		for _, path := range explicitSessionBodyPaths {
			value := gjson.GetBytes(body, path)
			if value.Type != gjson.String {
				continue
			}
			if sessionID = sanitizeSessionID(value.String()); sessionID != "" {
				break
			}
		}
	}
	if sessionID == "" {
		return ""
	}
	d := xxhash.New()
	writeSessionSeedScope(d, "explicit_session", parsed)
	writeSessionSeedText(d, sessionID)
	return strconv.FormatUint(d.Sum64(), 36)
}

// contentSessionHash 为不带会话 ID 的客户端计算粘性标识，由 API Key、模型、system 和
// 直到第一条 user 消息为止的对话开头组成。末尾追加消息、移动 cache_control 都不改变结果；
// 这些内容自身变化时，上游的消息缓存本来也会失效。
// 结果只用于选号，不得写进转发的请求：开头相同的不同对话会得到同一个标识。
// 找不到有内容的第一条 user 消息时返回空串。
func contentSessionHash(parsed *ParsedRequest) string {
	if parsed == nil || parsed.protocol == domain.PlatformGemini {
		return ""
	}
	d := xxhash.New()
	writeSessionSeedScope(d, "content_session", parsed)
	writeSessionSeedText(d, strings.TrimSpace(parsed.Model))
	writeSessionSeedSystem(d, parsed.SystemRaw())

	if !writeSessionSeedOpening(d, parsed.MessagesRaw()) {
		var anchor strings.Builder
		appendResponsesSessionAnchorFromRaw(&anchor, parsed.InputRaw())
		if strings.TrimSpace(anchor.String()) == "" {
			return ""
		}
		writeSessionSeedText(d, anchor.String())
	}
	return strconv.FormatUint(d.Sum64(), 36)
}

func writeSessionSeedScope(w io.Writer, kind string, parsed *ParsedRequest) {
	writeSessionSeedText(w, kind)
	if parsed.SessionContext != nil {
		writeSessionSeedText(w, "key="+strconv.FormatInt(parsed.SessionContext.APIKeyID, 10))
	}
}

// writeSessionSeedText 带长度前缀写入，避免相邻字段拼接后相同。
func writeSessionSeedText(w io.Writer, text string) {
	_, _ = io.WriteString(w, strconv.Itoa(len(text)))
	_, _ = io.WriteString(w, ":")
	_, _ = io.WriteString(w, text)
}

func writeSessionSeedSystem(w io.Writer, raw []byte) {
	system := parseRawJSONView(raw)
	if !system.IsArray() {
		writeSessionSeedContent(w, system)
		return
	}
	system.ForEach(func(_, block gjson.Result) bool {
		// Claude Code 的计费头块每次请求都变，不属于对话内容。
		if !strings.HasPrefix(strings.TrimSpace(block.Get("text").String()), claudeCodeBillingHeaderPrefix) {
			writeSessionSeedBlock(w, block)
		}
		return true
	})
}

// writeSessionSeedOpening 写入直到第一条 user 消息（含）为止的内容，返回该消息是否存在且有内容。
func writeSessionSeedOpening(w io.Writer, raw []byte) bool {
	messages := parseRawJSONView(raw)
	if !messages.IsArray() {
		return false
	}
	found := false
	messages.ForEach(func(_, msg gjson.Result) bool {
		role := msg.Get("role").String()
		content := msg.Get("content")
		if role == "user" {
			if found = hasSessionSeedContent(content); !found {
				return false
			}
		}
		writeSessionSeedText(w, role)
		writeSessionSeedContent(w, content)
		return role != "user"
	})
	return found
}

func hasSessionSeedContent(content gjson.Result) bool {
	if content.Type == gjson.String {
		return strings.TrimSpace(content.String()) != ""
	}
	if !content.IsArray() {
		return false
	}
	found := false
	content.ForEach(func(_, block gjson.Result) bool {
		if text := block.Get("text"); text.Exists() {
			found = strings.TrimSpace(text.String()) != ""
		} else {
			found = block.IsObject()
		}
		return !found
	})
	return found
}

// writeSessionSeedContent 让字符串与单个文本块两种写法结果一致：不少客户端给消息加
// cache_control 时会把字符串改成块数组，标记移走后又改回字符串。
func writeSessionSeedContent(w io.Writer, content gjson.Result) {
	if content.IsArray() {
		content.ForEach(func(_, block gjson.Result) bool {
			writeSessionSeedBlock(w, block)
			return true
		})
		return
	}
	if content.Type == gjson.String {
		writeSessionSeedText(w, content.String())
	}
}

func writeSessionSeedBlock(w io.Writer, block gjson.Result) {
	if block.Type == gjson.String {
		writeSessionSeedText(w, block.String())
		return
	}
	if text := block.Get("text"); text.Type == gjson.String {
		writeSessionSeedText(w, text.String())
		return
	}
	writeSessionSeedJSON(w, block)
}

// writeSessionSeedJSON 流式写入任意 JSON 值，忽略各层的 cache_control，不复制图片等大内容。
func writeSessionSeedJSON(w io.Writer, value gjson.Result) {
	switch {
	case value.IsObject():
		_, _ = io.WriteString(w, "{")
		value.ForEach(func(key, item gjson.Result) bool {
			if key.String() != "cache_control" {
				writeSessionSeedText(w, key.String())
				writeSessionSeedJSON(w, item)
			}
			return true
		})
		_, _ = io.WriteString(w, "}")
	case value.IsArray():
		_, _ = io.WriteString(w, "[")
		value.ForEach(func(_, item gjson.Result) bool {
			writeSessionSeedJSON(w, item)
			return true
		})
		_, _ = io.WriteString(w, "]")
	default:
		writeSessionSeedText(w, value.Raw)
	}
}
