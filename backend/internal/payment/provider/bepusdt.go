package provider

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
)

const (
	bepusdtStatusWaiting    = 1
	bepusdtStatusSuccess    = 2
	bepusdtStatusExpired    = 3
	bepusdtStatusCanceled   = 4
	bepusdtStatusConfirming = 5
	bepusdtStatusFailed     = 6

	bepusdtAmountTolerance = 0.01
	bepusdtMaxNameRunes    = 64
	bepusdtMaxResponseSize = 1 << 20
)

var (
	_ payment.Provider                 = (*BEpusdt)(nil)
	_ payment.CancelableProvider       = (*BEpusdt)(nil)
	_ payment.MerchantIdentityProvider = (*BEpusdt)(nil)
	_ payment.NotificationConfirmer    = (*BEpusdt)(nil)
)

// BEpusdt implements native integration with the self-hosted BEpusdt gateway (v1.24.4).
type BEpusdt struct {
	apiBase             string
	apiToken            string
	notifyURL           string
	returnURL           string
	currency            string
	defaultTradeType    string
	allowedTradeTypes   []string
	allowedTradeTypeSet map[string]struct{}
	client              *http.Client
}

// NewBEpusdt validates configuration and constructs a BEpusdt payment provider.
func NewBEpusdt(_ string, cfg map[string]string) (*BEpusdt, error) {
	base, err := bepusdtOriginURL(cfg["apiBase"])
	if err != nil {
		return nil, fmt.Errorf("bepusdt apiBase must be a valid http or https origin")
	}
	apiToken := strings.TrimSpace(cfg["apiToken"])
	if apiToken == "" {
		return nil, fmt.Errorf("bepusdt apiToken is required")
	}
	notify, err := bepusdtHTTPURL(cfg["notifyUrl"])
	if err != nil {
		return nil, fmt.Errorf("bepusdt notifyUrl must be a valid http or https URL")
	}
	ret, err := bepusdtHTTPURL(cfg["returnUrl"])
	if err != nil {
		return nil, fmt.Errorf("bepusdt returnUrl must be a valid http or https URL")
	}
	currency, err := payment.NormalizeBEpusdtCurrency(cfg["currency"])
	if err != nil {
		return nil, err
	}
	defaultTradeType, allowedTradeTypes, err := payment.ParseBEpusdtTradeTypes(cfg)
	if err != nil {
		return nil, err
	}
	allowedSet := make(map[string]struct{}, len(allowedTradeTypes))
	for _, tt := range allowedTradeTypes {
		allowedSet[tt] = struct{}{}
	}

	return &BEpusdt{
		apiBase:             strings.TrimRight(base.String(), "/"),
		apiToken:            apiToken,
		notifyURL:           notify.String(),
		returnURL:           ret.String(),
		currency:            currency,
		defaultTradeType:    defaultTradeType,
		allowedTradeTypes:   allowedTradeTypes,
		allowedTradeTypeSet: allowedSet,
		client: &http.Client{
			Timeout: 20 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func bepusdtHTTPURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, fmt.Errorf("invalid HTTP/HTTPS URL")
	}
	return u, nil
}

func bepusdtOriginURL(raw string) (*url.URL, error) {
	u, err := bepusdtHTTPURL(raw)
	if err != nil {
		return nil, err
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return nil, fmt.Errorf("invalid origin URL")
	}
	return u, nil
}

func (p *BEpusdt) Name() string        { return "BEpusdt" }
func (p *BEpusdt) ProviderKey() string { return payment.TypeBEpusdt }

func (p *BEpusdt) SupportedTypes() []payment.PaymentType {
	return []payment.PaymentType{payment.TypeUSDT}
}

func (p *BEpusdt) MerchantIdentityMetadata() map[string]string {
	return map[string]string{
		"bepusdt_origin": p.apiBase,
		"currency":       p.currency,
	}
}

// bepusdtSign mirrors BEpusdt's utils.EpusdtSign:
// skip "signature", nil, and empty string (keeping 0 and false), sort keys in
// ASCII order, join as k=v with "&", append token directly, and return 32-char lowercase MD5.
func bepusdtSign(params map[string]any, token string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "signature" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sb strings.Builder
	for _, k := range keys {
		v := params[k]
		if v == nil || v == "" {
			continue
		}
		sb.WriteString(k)
		sb.WriteString("=")
		sb.WriteString(fmt.Sprintf("%v", v))
		sb.WriteString("&")
	}
	signStr := strings.TrimRight(sb.String(), "&")
	sum := md5.Sum([]byte(signStr + token))
	return hex.EncodeToString(sum[:])
}

func (p *BEpusdt) signPayload(payload map[string]any) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	normalized := make(map[string]any, len(payload))
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return nil, err
	}
	payload["signature"] = bepusdtSign(normalized, p.apiToken)
	return json.Marshal(payload)
}

func (p *BEpusdt) postJSON(ctx context.Context, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.apiBase+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("bepusdt request %s failed: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, bepusdtMaxResponseSize))
	if err != nil {
		return nil, fmt.Errorf("bepusdt read response %s failed: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bepusdt request %s returned HTTP %d", path, resp.StatusCode)
	}
	return raw, nil
}

type bepusdtEnvelope[T any] struct {
	StatusCode int    `json:"status_code"`
	Message    string `json:"message"`
	Data       *T     `json:"data"`
	RequestID  string `json:"request_id"`
}

type bepusdtCreateTransactionData struct {
	Fiat           string `json:"fiat"`
	TradeType      string `json:"trade_type"`
	TradeID        string `json:"trade_id"`
	OrderID        string `json:"order_id"`
	Status         int    `json:"status"`
	Amount         string `json:"amount"`
	ActualAmount   string `json:"actual_amount"`
	Token          string `json:"token"`
	ExpirationTime int64  `json:"expiration_time"`
	PaymentURL     string `json:"payment_url"`
}

type bepusdtPayInfoData struct {
	TradeID      string `json:"trade_id"`
	OrderID      string `json:"order_id"`
	TradeType    string `json:"trade_type"`
	Status       int    `json:"status"`
	Money        string `json:"money"`
	ActualAmount string `json:"actual_amount"`
	Token        string `json:"token"`
	Fiat         string `json:"fiat"`
	Name         string `json:"name"`
	ExpiredAt    int64  `json:"expired_at"`
	CreatedAt    int64  `json:"created_at"`
	TradeURL     string `json:"trade_url"`
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func (p *BEpusdt) CreatePayment(ctx context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	if payment.GetBasePaymentType(req.PaymentType) != payment.TypeUSDT {
		return nil, fmt.Errorf("bepusdt only supports usdt payment type")
	}
	orderID := strings.TrimSpace(req.OrderID)
	if orderID == "" {
		return nil, fmt.Errorf("bepusdt order_id is required")
	}
	minor, err := payment.AmountToMinorUnit(req.Amount, p.currency)
	if err != nil || minor <= 0 {
		return nil, fmt.Errorf("bepusdt invalid amount: %s", req.Amount)
	}
	amount := payment.MinorUnitToAmount(minor, p.currency)
	if amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil, fmt.Errorf("bepusdt invalid amount: %s", req.Amount)
	}

	tradeType := strings.ToLower(strings.TrimSpace(req.TradeType))
	if tradeType == "" {
		tradeType = p.defaultTradeType
	} else if _, ok := p.allowedTradeTypeSet[tradeType]; !ok {
		return nil, fmt.Errorf("bepusdt trade_type %q is not enabled for this instance", tradeType)
	}

	redirectURL := p.returnURL
	// Preserve Sub2API's signed return_url parameters when the host and scheme match the configured returnUrl.
	if candidate, parseErr := bepusdtHTTPURL(req.ReturnURL); parseErr == nil {
		configured, _ := url.Parse(p.returnURL)
		if configured != nil && candidate.Scheme == configured.Scheme && strings.EqualFold(candidate.Host, configured.Host) {
			redirectURL = candidate.String()
		}
	}

	name := strings.TrimSpace(req.Subject)
	if name == "" {
		name = orderID
	}
	name = truncateRunes(name, bepusdtMaxNameRunes)

	payload := map[string]any{
		"order_id":     orderID,
		"amount":       amount,
		"fiat":         p.currency,
		"trade_type":   tradeType,
		"name":         name,
		"notify_url":   p.notifyURL,
		"redirect_url": redirectURL,
	}
	body, err := p.signPayload(payload)
	if err != nil {
		return nil, fmt.Errorf("bepusdt sign create-transaction payload: %w", err)
	}

	raw, err := p.postJSON(ctx, "/api/v1/order/create-transaction", body)
	if err != nil {
		return nil, err
	}
	var env bepusdtEnvelope[bepusdtCreateTransactionData]
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("bepusdt invalid create-transaction response: %w", err)
	}
	if env.StatusCode != http.StatusOK || env.Data == nil {
		return nil, fmt.Errorf("bepusdt create-transaction failed (code=%d): %s", env.StatusCode, env.Message)
	}
	d := env.Data
	if d.TradeID == "" || d.PaymentURL == "" {
		return nil, fmt.Errorf("bepusdt create-transaction missing trade_id or payment_url")
	}
	if d.OrderID != orderID {
		return nil, fmt.Errorf("bepusdt create-transaction order_id mismatch: got %q, want %q", d.OrderID, orderID)
	}
	if d.Fiat != "" && !strings.EqualFold(d.Fiat, p.currency) {
		return nil, fmt.Errorf("bepusdt create-transaction currency mismatch: got %q, want %q", d.Fiat, p.currency)
	}
	if _, err := bepusdtHTTPURL(d.PaymentURL); err != nil {
		return nil, fmt.Errorf("bepusdt create-transaction returned invalid payment_url")
	}

	var expiresAt time.Time
	if d.ExpirationTime > 0 {
		expiresAt = time.Now().Add(time.Duration(d.ExpirationTime) * time.Second)
	}

	return &payment.CreatePaymentResponse{
		TradeNo:   d.TradeID,
		PayURL:    d.PaymentURL,
		Currency:  p.currency,
		ExpiresAt: expiresAt,
	}, nil
}

func (p *BEpusdt) QueryOrder(ctx context.Context, tradeID string) (*payment.QueryOrderResponse, error) {
	tradeID = strings.TrimSpace(tradeID)
	if tradeID == "" {
		return nil, fmt.Errorf("bepusdt trade_id is required")
	}
	body, err := json.Marshal(map[string]string{"trade_id": tradeID})
	if err != nil {
		return nil, err
	}
	raw, err := p.postJSON(ctx, "/api/v1/pay/info", body)
	if err != nil {
		return nil, err
	}
	var env bepusdtEnvelope[bepusdtPayInfoData]
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("bepusdt invalid pay info response: %w", err)
	}
	if env.StatusCode != http.StatusOK || env.Data == nil {
		return nil, fmt.Errorf("bepusdt query order failed (code=%d): %s", env.StatusCode, env.Message)
	}
	d := env.Data
	if d.TradeID != "" && d.TradeID != tradeID {
		return nil, fmt.Errorf("bepusdt query order trade_id mismatch: got %q, want %q", d.TradeID, tradeID)
	}

	var status string
	switch d.Status {
	case bepusdtStatusSuccess:
		status = payment.ProviderStatusPaid
	case bepusdtStatusWaiting, bepusdtStatusConfirming:
		status = payment.ProviderStatusPending
	case bepusdtStatusExpired, bepusdtStatusCanceled, bepusdtStatusFailed:
		status = payment.ProviderStatusFailed
	default:
		return nil, fmt.Errorf("bepusdt unknown order status: %d", d.Status)
	}

	amount, err := strconv.ParseFloat(strings.TrimSpace(d.Money), 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil, fmt.Errorf("bepusdt invalid money value: %q", d.Money)
	}

	currency := strings.ToUpper(strings.TrimSpace(d.Fiat))
	if currency == "" {
		currency = p.currency
	}

	resolvedTradeID := d.TradeID
	if resolvedTradeID == "" {
		resolvedTradeID = tradeID
	}

	metadata := p.MerchantIdentityMetadata()
	metadata["currency"] = currency
	metadata["order_id"] = d.OrderID
	metadata["trade_id"] = resolvedTradeID
	metadata["trade_type"] = d.TradeType
	metadata["actual_amount"] = d.ActualAmount
	metadata["token"] = d.Token

	return &payment.QueryOrderResponse{
		TradeNo:  resolvedTradeID,
		Status:   status,
		Amount:   amount,
		Metadata: metadata,
	}, nil
}

func (p *BEpusdt) CancelPayment(ctx context.Context, tradeID string) error {
	tradeID = strings.TrimSpace(tradeID)
	if tradeID == "" {
		return nil
	}
	body, err := p.signPayload(map[string]any{"trade_id": tradeID})
	if err != nil {
		return fmt.Errorf("bepusdt sign cancel-transaction payload: %w", err)
	}
	raw, err := p.postJSON(ctx, "/api/v1/order/cancel-transaction", body)
	if err != nil {
		return err
	}
	var env bepusdtEnvelope[json.RawMessage]
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("bepusdt invalid cancel-transaction response: %w", err)
	}
	if env.StatusCode == http.StatusOK {
		return nil
	}
	if env.StatusCode == http.StatusBadRequest &&
		(strings.Contains(env.Message, "不存在") || strings.Contains(env.Message, "不允许取消")) {
		return nil
	}
	return fmt.Errorf("bepusdt cancel-transaction failed (code=%d): %s", env.StatusCode, env.Message)
}

func (p *BEpusdt) VerifyNotification(_ context.Context, rawBody string, _ map[string]string) (*payment.PaymentNotification, error) {
	rawMap := make(map[string]any)
	if err := json.Unmarshal([]byte(rawBody), &rawMap); err != nil {
		return nil, fmt.Errorf("bepusdt invalid webhook json: %w", err)
	}
	sigVal, ok := rawMap["signature"]
	if !ok {
		return nil, fmt.Errorf("bepusdt missing webhook signature")
	}
	sigStr, ok := sigVal.(string)
	if !ok {
		return nil, fmt.Errorf("bepusdt invalid webhook signature type")
	}
	providedSig := strings.ToLower(strings.TrimSpace(sigStr))
	if providedSig == "" {
		return nil, fmt.Errorf("bepusdt empty webhook signature")
	}
	expectedSig := bepusdtSign(rawMap, p.apiToken)
	if subtle.ConstantTimeCompare([]byte(expectedSig), []byte(providedSig)) != 1 {
		return nil, fmt.Errorf("bepusdt invalid webhook signature")
	}

	var payload struct {
		TradeID            string  `json:"trade_id"`
		OrderID            string  `json:"order_id"`
		Amount             float64 `json:"amount"`
		ActualAmount       string  `json:"actual_amount"`
		Token              string  `json:"token"`
		BlockTransactionID string  `json:"block_transaction_id"`
		Status             int     `json:"status"`
	}
	if err := json.Unmarshal([]byte(rawBody), &payload); err != nil {
		return nil, fmt.Errorf("bepusdt invalid webhook payload: %w", err)
	}
	if payload.TradeID == "" || payload.OrderID == "" {
		return nil, fmt.Errorf("bepusdt webhook missing trade_id or order_id")
	}
	if math.IsNaN(payload.Amount) || math.IsInf(payload.Amount, 0) || payload.Amount < 0 {
		return nil, fmt.Errorf("bepusdt webhook invalid amount")
	}

	var status string
	switch payload.Status {
	case bepusdtStatusSuccess:
		status = payment.NotificationStatusSuccess
	case bepusdtStatusWaiting:
		status = payment.ProviderStatusPending
	case bepusdtStatusExpired, bepusdtStatusFailed:
		status = payment.ProviderStatusFailed
	default:
		return nil, fmt.Errorf("bepusdt unknown webhook status: %d", payload.Status)
	}

	metadata := p.MerchantIdentityMetadata()
	metadata["order_id"] = payload.OrderID
	metadata["trade_id"] = payload.TradeID
	metadata["actual_amount"] = payload.ActualAmount
	metadata["token"] = payload.Token
	metadata["block_transaction_id"] = payload.BlockTransactionID
	metadata["bepusdt_status"] = strconv.Itoa(payload.Status)

	return &payment.PaymentNotification{
		TradeNo:  payload.TradeID,
		OrderID:  payload.OrderID,
		Amount:   payload.Amount,
		Status:   status,
		RawData:  rawBody,
		Metadata: metadata,
	}, nil
}

func (p *BEpusdt) ConfirmNotification(ctx context.Context, n *payment.PaymentNotification) error {
	if n == nil || n.Status != payment.NotificationStatusSuccess {
		return nil
	}
	q, err := p.QueryOrder(ctx, n.TradeNo)
	if err != nil {
		return fmt.Errorf("bepusdt confirm: %w", err)
	}
	if q.Status != payment.ProviderStatusPaid {
		return fmt.Errorf("bepusdt confirm: upstream reports trade %s as %s", n.TradeNo, q.Status)
	}
	if q.Metadata["order_id"] != n.OrderID {
		return fmt.Errorf("bepusdt confirm: order_id mismatch: notified %q, upstream %q", n.OrderID, q.Metadata["order_id"])
	}
	if math.Abs(q.Amount-n.Amount) > bepusdtAmountTolerance {
		return fmt.Errorf("bepusdt confirm: amount mismatch: notified %v, upstream %v", n.Amount, q.Amount)
	}
	if upstreamCurrency := q.Metadata["currency"]; upstreamCurrency != "" && !strings.EqualFold(upstreamCurrency, p.currency) {
		return fmt.Errorf("bepusdt confirm: currency mismatch: expected %q, upstream %q", p.currency, upstreamCurrency)
	}
	if n.Metadata == nil {
		n.Metadata = map[string]string{}
	}
	if tradeType := q.Metadata["trade_type"]; tradeType != "" {
		n.Metadata["trade_type"] = tradeType
	}
	return nil
}

func (p *BEpusdt) Refund(context.Context, payment.RefundRequest) (*payment.RefundResponse, error) {
	return nil, fmt.Errorf("bepusdt does not support automatic refunds; refund on-chain and reconcile manually")
}
