package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// BEpusdtNotify handles BEpusdt USDT payment webhook callbacks.
// POST /api/v1/payment/webhook/bepusdt
func (h *PaymentWebhookHandler) BEpusdtNotify(c *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxWebhookBodySize+1))
	if err != nil || len(body) > maxWebhookBodySize {
		c.Status(http.StatusBadRequest)
		return
	}

	var hint struct {
		OrderID string `json:"order_id"`
	}
	if json.Unmarshal(body, &hint) != nil || strings.TrimSpace(hint.OrderID) == "" {
		c.Status(http.StatusBadRequest)
		return
	}
	orderID := strings.TrimSpace(hint.OrderID)

	ctx := c.Request.Context()
	providers, err := h.paymentService.GetWebhookProviders(ctx, payment.TypeBEpusdt, orderID)
	if err != nil {
		slog.Warn("[Payment Webhook] bepusdt provider lookup failed", "outTradeNo", orderID, "error", err)
		c.Status(http.StatusServiceUnavailable)
		return
	}
	if len(providers) == 0 {
		slog.Warn("[Payment Webhook] bepusdt provider list is empty", "outTradeNo", orderID)
		c.Status(http.StatusBadRequest)
		return
	}

	headers := make(map[string]string, len(c.Request.Header))
	for k := range c.Request.Header {
		headers[strings.ToLower(k)] = c.GetHeader(k)
	}

	verifiedProvider, notification, err := verifyNotificationWithProviders(ctx, providers, string(body), headers)
	if err != nil || verifiedProvider == nil || verifiedProvider.ProviderKey() != payment.TypeBEpusdt {
		slog.Warn("[Payment Webhook] bepusdt verify failed", "outTradeNo", orderID, "error", err)
		c.Status(http.StatusBadRequest)
		return
	}
	if notification == nil {
		c.String(http.StatusOK, "ok")
		return
	}

	if notification.Status == payment.NotificationStatusSuccess {
		if err := h.paymentService.ConfirmNotificationUpstream(ctx, verifiedProvider, notification); err != nil {
			slog.Error("[Payment Webhook] bepusdt upstream confirmation failed",
				"outTradeNo", notification.OrderID,
				"tradeNo", notification.TradeNo,
				"error", err,
			)
			c.Status(http.StatusServiceUnavailable)
			return
		}
	}

	if err := h.paymentService.HandlePaymentNotification(ctx, notification, payment.TypeBEpusdt); err != nil {
		if errors.Is(err, service.ErrOrderNotFound) {
			slog.Warn("[Payment Webhook] bepusdt unknown order, acking to stop retries",
				"outTradeNo", notification.OrderID,
				"tradeNo", notification.TradeNo,
			)
			c.String(http.StatusOK, "ok")
			return
		}
		slog.Error("[Payment Webhook] bepusdt handle notification failed",
			"outTradeNo", notification.OrderID,
			"tradeNo", notification.TradeNo,
			"error", err,
		)
		c.Status(http.StatusServiceUnavailable)
		return
	}

	c.String(http.StatusOK, "ok")
}
