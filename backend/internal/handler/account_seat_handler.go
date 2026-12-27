package handler

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// AccountSeatHandler 是固定分号的管理端接口。
type AccountSeatHandler struct {
	seats *service.AccountSeatService
}

func NewAccountSeatHandler(seats *service.AccountSeatService) *AccountSeatHandler {
	return &AccountSeatHandler{seats: seats}
}

func (h *AccountSeatHandler) Groups(c *gin.Context) {
	groups, err := h.seats.ListGroups(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, groups)
}

func (h *AccountSeatHandler) Overview(c *gin.Context) {
	h.respond(c, func(int64) error { return nil })
}

func (h *AccountSeatHandler) SetMode(c *gin.Context) {
	var req struct {
		Mode string `json:"mode"`
	}
	h.bindAndRespond(c, &req, func(groupID int64) error {
		return h.seats.SetMode(c.Request.Context(), groupID, req.Mode)
	})
}

func (h *AccountSeatHandler) Replan(c *gin.Context) {
	h.respond(c, func(groupID int64) error { return h.seats.Replan(c.Request.Context(), groupID) })
}

type seatRequest struct {
	UserID    int64  `json:"user_id"`
	AccountID int64  `json:"account_id"`
	Role      string `json:"role"`
	Locked    bool   `json:"locked"`
}

func (h *AccountSeatHandler) Assign(c *gin.Context) {
	var req seatRequest
	h.bindAndRespond(c, &req, func(groupID int64) error {
		return h.seats.AssignSeat(c.Request.Context(), groupID, req.UserID, req.AccountID)
	})
}

func (h *AccountSeatHandler) Remove(c *gin.Context) {
	var req seatRequest
	h.bindAndRespond(c, &req, func(groupID int64) error {
		return h.seats.RemoveSeat(c.Request.Context(), groupID, req.UserID, req.AccountID)
	})
}

func (h *AccountSeatHandler) LockSeat(c *gin.Context) {
	var req seatRequest
	h.bindAndRespond(c, &req, func(groupID int64) error {
		return h.seats.SetSeatLocked(c.Request.Context(), groupID, req.UserID, req.AccountID, req.Locked)
	})
}

func (h *AccountSeatHandler) UpdateAccount(c *gin.Context) {
	var req seatRequest
	h.bindAndRespond(c, &req, func(groupID int64) error {
		return h.seats.UpdateSeatAccount(c.Request.Context(), groupID, req.AccountID, req.Role, req.Locked)
	})
}

func (h *AccountSeatHandler) bindAndRespond(c *gin.Context, req any, fn func(groupID int64) error) {
	if err := c.ShouldBindJSON(req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	h.respond(c, fn)
}

// respond 执行操作后返回最新名单，页面不用再请求一次。
func (h *AccountSeatHandler) respond(c *gin.Context, fn func(groupID int64) error) {
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		response.ErrorFrom(c, service.ErrSeatGroupInvalid)
		return
	}
	if err := fn(groupID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	overview, err := h.seats.Overview(c.Request.Context(), groupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, overview)
}
