package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type UserMessageHandler struct {
	repo service.UserMessageRepository
}

func NewUserMessageHandler(repo service.UserMessageRepository) *UserMessageHandler {
	return &UserMessageHandler{repo: repo}
}

func (h *UserMessageHandler) UserList(c *gin.Context)    { h.list(c, service.RoleUser) }
func (h *UserMessageHandler) UserUnread(c *gin.Context)  { h.unread(c, service.RoleUser) }
func (h *UserMessageHandler) UserDetail(c *gin.Context)  { h.detail(c, service.RoleUser) }
func (h *UserMessageHandler) UserReply(c *gin.Context)   { h.reply(c, service.RoleUser) }
func (h *UserMessageHandler) UserRead(c *gin.Context)    { h.read(c, service.RoleUser) }
func (h *UserMessageHandler) AdminList(c *gin.Context)   { h.list(c, service.RoleAdmin) }
func (h *UserMessageHandler) AdminUnread(c *gin.Context) { h.unread(c, service.RoleAdmin) }
func (h *UserMessageHandler) AdminDetail(c *gin.Context) { h.detail(c, service.RoleAdmin) }
func (h *UserMessageHandler) AdminReply(c *gin.Context)  { h.reply(c, service.RoleAdmin) }
func (h *UserMessageHandler) AdminRead(c *gin.Context)   { h.read(c, service.RoleAdmin) }

func (h *UserMessageHandler) list(c *gin.Context, role string) {
	var userID, before int64
	params := map[string]*int64{"before": &before}
	if role == service.RoleAdmin {
		params["user_id"] = &userID
	}
	actor, ok := messageActor(c, role, params)
	if !ok {
		return
	}
	page, err := h.repo.List(c.Request.Context(), actor, userID, before)
	messageResult(c, page, err)
}

func (h *UserMessageHandler) unread(c *gin.Context, role string) {
	actor, ok := messageActor(c, role, nil)
	if !ok {
		return
	}
	unread, err := h.repo.Unread(c.Request.Context(), actor)
	messageResult(c, unread, err)
}

func (h *UserMessageHandler) detail(c *gin.Context, role string) {
	var before int64
	actor, threadID, ok := messageThreadRequest(c, role, map[string]*int64{"before": &before})
	if !ok {
		return
	}
	page, err := h.repo.Detail(c.Request.Context(), actor, threadID, before)
	messageResult(c, page, err)
}

func (h *UserMessageHandler) AdminCreate(c *gin.Context) {
	actor, ok := messageActor(c, service.RoleAdmin, nil)
	if !ok {
		return
	}
	var userID int64
	var title, body, requestID string
	if !decodeMessageFields(c, map[string]any{
		"user_id": &userID, "title": &title, "body": &body, "request_id": &requestID,
	}) || userID <= 0 || !validMessageText(title, service.MessageTitleLimit) || !validMessageSend(body, requestID) {
		response.BadRequest(c, "Invalid message")
		return
	}
	sent, err := h.repo.Create(c.Request.Context(), actor, userID, title, body, requestID)
	messageResult(c, sent, err)
}

func (h *UserMessageHandler) reply(c *gin.Context, role string) {
	actor, threadID, ok := messageThreadRequest(c, role, nil)
	if !ok {
		return
	}
	var body, requestID string
	if !decodeMessageFields(c, map[string]any{"body": &body, "request_id": &requestID}) || !validMessageSend(body, requestID) {
		response.BadRequest(c, "Invalid reply")
		return
	}
	sent, err := h.repo.Reply(c.Request.Context(), actor, threadID, body, requestID)
	messageResult(c, sent, err)
}

func (h *UserMessageHandler) read(c *gin.Context, role string) {
	actor, threadID, ok := messageThreadRequest(c, role, nil)
	if !ok {
		return
	}
	var ids []int64
	if !decodeMessageFields(c, map[string]any{"message_ids": &ids}) || len(ids) == 0 || len(ids) > service.MessagePageSize {
		response.BadRequest(c, "Invalid message IDs")
		return
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			response.BadRequest(c, "Invalid message IDs")
			return
		}
		seen[id] = true
	}
	err := h.repo.MarkRead(c.Request.Context(), actor, threadID, ids)
	messageResult(c, gin.H{"message": "ok"}, err)
}

// expected_user_id guards against retries after account switches. Only the
// authenticated subject and role determine whose inbox is accessible.
func messageActor(c *gin.Context, requiredRole string, params map[string]*int64) (service.MessageActor, bool) {
	c.Header("Cache-Control", "private, no-store")
	var actor service.MessageActor
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Authorization required")
		return actor, false
	}
	role, ok := middleware.GetUserRoleFromContext(c)
	_, machine := middleware.MachineCredentialReason(c)
	if machine || !ok || role != requiredRole {
		response.Forbidden(c, "Message access denied")
		return actor, false
	}

	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || len(query["expected_user_id"]) != 1 || len(query["timezone"]) > 1 {
		response.BadRequest(c, "Invalid message query")
		return actor, false
	}
	if query.Get("expected_user_id") != strconv.FormatInt(subject.UserID, 10) {
		response.Forbidden(c, "Message account mismatch")
		return actor, false
	}
	delete(query, "expected_user_id")
	if c.Request.Method == http.MethodGet {
		// The shared API client attaches the browser timezone to every GET.
		delete(query, "timezone")
		if c.Request.ContentLength != 0 {
			response.BadRequest(c, "Unexpected request body")
			return actor, false
		}
	}
	for name, values := range query {
		dst := params[name]
		id, valid := parseMessageID(query.Get(name))
		if dst == nil || len(values) != 1 || !valid {
			response.BadRequest(c, "Invalid message query")
			return actor, false
		}
		*dst = id
	}
	return service.MessageActor{ID: subject.UserID, Admin: role == service.RoleAdmin}, true
}

func messageThreadRequest(c *gin.Context, role string, params map[string]*int64) (service.MessageActor, int64, bool) {
	actor, ok := messageActor(c, role, params)
	if !ok {
		return actor, 0, false
	}
	id, valid := parseMessageID(c.Param("id"))
	if !valid {
		response.BadRequest(c, "Invalid thread ID")
	}
	return actor, id, valid
}

func parseMessageID(s string) (int64, bool) {
	id, err := strconv.ParseUint(s, 10, 63)
	return int64(id), err == nil && id > 0
}

// Each endpoint supplies its exact required keys. Consume each key once so
// duplicate recipients, extra identity fields and trailing JSON cannot pass.
func decodeMessageFields(c *gin.Context, fields map[string]any) bool {
	if c.ContentType() != gin.MIMEJSON {
		return false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
	if err != nil || !utf8.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	for d.More() {
		token, err := d.Token()
		name, ok := token.(string)
		if err != nil || !ok || fields[name] == nil || d.Decode(fields[name]) != nil {
			return false
		}
		delete(fields, name)
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') || len(fields) != 0 {
		return false
	}
	_, err = d.Token()
	return err == io.EOF
}

func validMessageSend(body, requestID string) bool {
	id, err := uuid.Parse(requestID)
	return err == nil && id != uuid.Nil && id.String() == requestID && validMessageText(body, service.MessageBodyLimit)
}

func validMessageText(text string, limit int) bool {
	if utf8.RuneCountInString(text) > limit || strings.ContainsRune(text, '\x00') {
		return false
	}
	return strings.IndexFunc(text, func(r rune) bool {
		return !unicode.IsSpace(r) && !unicode.IsControl(r) && !unicode.Is(unicode.Cf, r)
	}) >= 0
}

func messageResult(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		response.Success(c, data)
	case errors.Is(err, service.ErrMessageNotFound):
		response.NotFound(c, "Message thread or recipient not found")
	case errors.Is(err, service.ErrMessageConflict):
		response.Error(c, http.StatusConflict, "Message request already used")
	default:
		// Driver errors can include message text. Keep them out of logs and responses.
		response.InternalError(c, "Message operation failed")
	}
}
