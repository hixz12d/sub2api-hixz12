package service

import (
	"bytes"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	upstreamResponseModelObserverContextKey = "upstream_response_model_observer"
	upstreamResponseModelMaxLength          = 200
)

// upstreamResponseModelObserver tracks one forwarding attempt (or one WS turn).
// A terminal declaration wins over an earlier declaration; otherwise the first
// declaration is retained. Observation never affects the forwarding path.
//
// Billing normally ignores the observed model as well; the only exception is a
// channel explicitly configured with billing_model_source = response_model,
// where a conflict flag makes billing fall back to the baseline model
// (see responseModelBillingDeclaration).
//
// The same observer also records the service tier the upstream reports having
// used (OpenAI service_tier, Anthropic usage.speed). The observed tier stays
// separate from the final outbound request tier until usage recording resolves
// the billable tier for the selected credential protocol.
type upstreamResponseModelObserver struct {
	first    string
	terminal string
	conflict bool

	// firstTier holds the first non-terminal tier declaration; it is discarded
	// when later non-terminal declarations disagree. terminalTier comes from a
	// terminal event and always wins.
	firstTier         string
	firstTierConflict bool
	terminalTier      string

	// refusalKind records an upstream Claude refusal seen during this attempt:
	// stop_reason=refusal in a 200 response, or a 400 citing the usage policy.
	refusalKind string
}

const (
	// UpstreamRefusalKindStopReason marks a 200 response whose stop_reason is
	// "refusal" (message_delta in streams, the top-level body otherwise).
	UpstreamRefusalKindStopReason = "stop_reason_refusal"
	// UpstreamRefusalKindUsagePolicy400 marks a 400 whose error.message cites
	// the usage policy.
	UpstreamRefusalKindUsagePolicy400 = "http_400_usage_policy"
)

var (
	anthropicRefusalStopReasonMarker = []byte(`"refusal"`)
	upstreamUsagePolicyPattern       = regexp.MustCompile(`(?i)usage polic`)
)

func (o *upstreamResponseModelObserver) Observe(model string, terminal bool) {
	model = normalizeObservedUpstreamResponseModel(model)
	if model == "" {
		return
	}
	current := o.Model()
	if current != "" && !strings.EqualFold(current, model) {
		o.conflict = true
	}
	if terminal {
		o.terminal = model
		return
	}
	if o.first == "" {
		o.first = model
	}
}

func normalizeObservedUpstreamResponseModel(model string) string {
	model = strings.TrimSpace(model)
	if model == "" {
		return ""
	}
	runes := []rune(model)
	if len(runes) > upstreamResponseModelMaxLength {
		model = string(runes[:upstreamResponseModelMaxLength])
	}
	return model
}

func (o *upstreamResponseModelObserver) ObserveOpenAI(payload []byte, eventType string) {
	model := firstValidTrimmedGJSONString(payload, "response.model", "model")
	terminal := isUpstreamResponseModelTerminalEvent(eventType)
	o.Observe(model, terminal)
	// Every payload that declares a service tier also declares a model, so
	// model-free delta frames skip the extra lookups entirely.
	if model == "" {
		return
	}
	// Non-terminal Responses API events echo the requested tier rather than the
	// tier actually used. Only terminal events and untyped payloads (chat
	// completions chunks, non-streaming bodies) report the processing tier.
	if !terminal && strings.TrimSpace(eventType) != "" {
		return
	}
	tier := normalizeObservedOpenAIServiceTier(firstValidTrimmedGJSONString(payload, "response.service_tier", "service_tier"))
	o.ObserveServiceTier(tier, terminal)
}

func (o *upstreamResponseModelObserver) ObserveAnthropic(payload []byte) {
	// message_delta carries stop_reason but no model, so this must run before
	// the model-free early return below.
	o.observeAnthropicStopReason(payload)
	model := firstValidTrimmedGJSONString(payload, "message.model", "model")
	o.Observe(model, false)
	// usage.speed travels with the message object (message_start in streams,
	// the top-level body otherwise), i.e. only in payloads that declare a model.
	if model == "" {
		return
	}
	tier := normalizeObservedAnthropicSpeed(firstValidTrimmedGJSONString(payload, "message.usage.speed", "usage.speed"))
	o.ObserveServiceTier(tier, false)
}

// observeAnthropicStopReason flags stop_reason=refusal. The byte scan keeps the
// common delta path free of JSON lookups.
func (o *upstreamResponseModelObserver) observeAnthropicStopReason(payload []byte) {
	if o == nil || len(payload) == 0 || !bytes.Contains(payload, anthropicRefusalStopReasonMarker) {
		return
	}
	for _, path := range []string{"delta.stop_reason", "stop_reason"} {
		value := gjson.GetBytes(payload, path)
		if value.Type == gjson.String && value.String() == "refusal" {
			o.refusalKind = UpstreamRefusalKindStopReason
			return
		}
	}
}

// observeAnthropicStopReasonString is observeAnthropicStopReason for SSE data
// held as a string (the Chat Completions / Responses compat paths); it skips
// the byte copy for the common non-refusal event.
func (o *upstreamResponseModelObserver) observeAnthropicStopReasonString(payload string) {
	if o == nil || !strings.Contains(payload, `"refusal"`) {
		return
	}
	o.observeAnthropicStopReason([]byte(payload))
}

// RefusalKind returns the refusal recorded for this attempt, or "".
func (o *upstreamResponseModelObserver) RefusalKind() string {
	if o == nil {
		return ""
	}
	return o.refusalKind
}

// markUpstreamUsagePolicyRefusal flags a 400 whose error message cites the
// usage policy on the current attempt's observer.
func markUpstreamUsagePolicyRefusal(c *gin.Context, statusCode int, message string) {
	if c == nil || statusCode != http.StatusBadRequest || !upstreamUsagePolicyPattern.MatchString(message) {
		return
	}
	observer := upstreamResponseModelObserverFromContext(c)
	if observer == nil {
		observer = beginUpstreamResponseModelObservation(c)
	}
	observer.refusalKind = UpstreamRefusalKindUsagePolicy400
}

// ObservedUpstreamRefusalKind reports whether the last forwarding attempt of
// this request ended in an upstream refusal (UpstreamRefusalKind* or "").
func ObservedUpstreamRefusalKind(c *gin.Context) string {
	return upstreamResponseModelObserverFromContext(c).RefusalKind()
}

// ObserveServiceTier records a tier declared by the upstream response. A
// terminal declaration always wins; non-terminal declarations are only trusted
// when they agree with each other.
func (o *upstreamResponseModelObserver) ObserveServiceTier(tier string, terminal bool) {
	if o == nil || tier == "" {
		return
	}
	if terminal {
		o.terminalTier = tier
		return
	}
	if o.firstTier == "" {
		o.firstTier = tier
		return
	}
	if o.firstTier != tier {
		o.firstTierConflict = true
	}
}

// ServiceTier returns the tier the upstream reports having used, or "" when the
// response never declared one unambiguously.
func (o *upstreamResponseModelObserver) ServiceTier() string {
	if o == nil {
		return ""
	}
	if o.terminalTier != "" {
		return o.terminalTier
	}
	if o.firstTierConflict {
		return ""
	}
	return o.firstTier
}

// normalizeObservedOpenAIServiceTier maps a tier reported by an OpenAI response
// onto the billing vocabulary. "auto" never describes a processing tier and
// unknown values are ignored rather than guessed at.
func normalizeObservedOpenAIServiceTier(raw string) string {
	switch value := strings.ToLower(strings.TrimSpace(raw)); value {
	case "priority", "fast":
		return OpenAIFastTierPriority
	case "default", "flex", "scale":
		return value
	default:
		return ""
	}
}

// normalizeObservedAnthropicSpeed maps Anthropic usage.speed onto the billing
// vocabulary: "fast" is the billable fast-mode tier, "standard" the base rate.
func normalizeObservedAnthropicSpeed(raw string) string {
	switch value := strings.ToLower(strings.TrimSpace(raw)); value {
	case "fast", "standard":
		return value
	default:
		return ""
	}
}

func (o *upstreamResponseModelObserver) ObserveGemini(payload []byte) {
	model := firstValidTrimmedGJSONString(
		payload,
		"modelVersion",
		"response.modelVersion",
		"response.response.modelVersion",
	)
	// Gemini streaming has no universal terminal event carrying modelVersion;
	// treating each declaration as terminal retains the latest chunk.
	o.Observe(model, true)
}

func (o *upstreamResponseModelObserver) Model() string {
	if o == nil {
		return ""
	}
	if o.terminal != "" {
		return o.terminal
	}
	return o.first
}

func (o *upstreamResponseModelObserver) Conflict() bool {
	return o != nil && o.conflict
}

func beginUpstreamResponseModelObservation(c *gin.Context) *upstreamResponseModelObserver {
	observer := &upstreamResponseModelObserver{}
	if c != nil {
		c.Set(upstreamResponseModelObserverContextKey, observer)
	}
	return observer
}

func upstreamResponseModelObserverFromContext(c *gin.Context) *upstreamResponseModelObserver {
	if c == nil {
		return nil
	}
	value, ok := c.Get(upstreamResponseModelObserverContextKey)
	if !ok {
		return nil
	}
	observer, _ := value.(*upstreamResponseModelObserver)
	return observer
}

func observedUpstreamResponseModel(c *gin.Context) string {
	return upstreamResponseModelObserverFromContext(c).Model()
}

func observedUpstreamResponseModelConflict(c *gin.Context) bool {
	return upstreamResponseModelObserverFromContext(c).Conflict()
}

func observedUpstreamResponseServiceTier(c *gin.Context) string {
	return upstreamResponseModelObserverFromContext(c).ServiceTier()
}

// resolvedOpenAIUpstreamServiceTierFromObserver preserves the final outbound
// request tier. The observed response tier remains separate on
// OpenAIForwardResult.UpstreamResponseServiceTier and is reconciled once, at
// usage time, where the account protocol is available. In particular, the
// private ChatGPT Codex backend commonly reports default even for effective
// Fast turns, while public API response tiers remain authoritative.
func resolvedOpenAIUpstreamServiceTierFromObserver(_ *upstreamResponseModelObserver, outboundBodyTier *string) *string {
	return outboundBodyTier
}

func resolvedOpenAIUpstreamServiceTier(c *gin.Context, outboundBodyTier *string) *string {
	return resolvedOpenAIUpstreamServiceTierFromObserver(upstreamResponseModelObserverFromContext(c), outboundBodyTier)
}

func observeOpenAISSEBody(observer *upstreamResponseModelObserver, body string) {
	if observer == nil || strings.TrimSpace(body) == "" {
		return
	}
	forEachOpenAISSEFrame(body, func(eventType string, payload []byte) {
		observer.ObserveOpenAI(payload, eventType)
	})
}

func firstValidTrimmedGJSONString(payload []byte, paths ...string) string {
	if len(payload) == 0 {
		return ""
	}
	for _, path := range paths {
		value := gjson.GetBytes(payload, path)
		if !value.Exists() || value.Type != gjson.String {
			continue
		}
		if text := strings.TrimSpace(value.String()); text != "" {
			// Validate only after finding a candidate. This avoids a full validation
			// pass on the common model-free delta path while still rejecting malformed
			// payloads that appear to declare a value.
			if !gjson.ValidBytes(payload) {
				return ""
			}
			return text
		}
	}
	return ""
}

func isUpstreamResponseModelTerminalEvent(eventType string) bool {
	switch strings.TrimSpace(eventType) {
	case "response.completed", "response.done", "response.failed", "response.incomplete", "response.cancelled", "response.canceled":
		return true
	default:
		return false
	}
}

func upstreamModelMismatch(sentModel, responseModel string) *bool {
	responseModel = strings.TrimSpace(responseModel)
	if responseModel == "" {
		return nil
	}
	sentModel = strings.TrimSpace(sentModel)
	mismatch := sentModel == "" || !upstreamModelsMatchForAudit(sentModel, responseModel)
	return &mismatch
}

func upstreamModelsMatchForAudit(sentModel, responseModel string) bool {
	if strings.EqualFold(sentModel, responseModel) {
		return true
	}

	// Codex Guardian safety-review sub-agent requests sent to OpenAI GPT chat models
	// are legitimately rewritten upstream to codex-auto-review. Exempt only this
	// exact response model for non-image GPT models while keeping raw response_model
	// preserved for auditing and billing.
	if isOpenAIGuardianReviewModelMatch(sentModel, responseModel) {
		return true
	}

	// Gemini thinking-tier IDs (gemini-4-neon-high, gemini-3.8-flash-low, ...)
	// select the reasoning level by name, but Antigravity reports the base
	// model in modelVersion (gemini-4-neon). Treat that exact base declaration
	// as the same model for auditing only; raw names stay recorded.
	if isGeminiThinkingTierBaseResponse(sentModel, responseModel) {
		return true
	}

	// xAI reports the runtime build ID for these supported public aliases.
	// Canonicalize only for mismatch auditing; keep the raw response model for
	// observability and for the separate response-model billing safeguards.
	sentGrokModel := canonicalGrokBuildRuntimeModel(sentModel)
	if sentGrokModel != "" && sentGrokModel == canonicalGrokBuildRuntimeModel(responseModel) {
		return true
	}

	// Official providers commonly resolve unpinned aliases to dated snapshots
	// (e.g. gpt-4o -> gpt-4o-2024-08-06, claude-sonnet-4-5 -> claude-sonnet-4-5-20250929).
	return isOfficialDateSnapshotMatch(sentModel, responseModel)
}

func isOpenAIGuardianReviewModelMatch(sentModel, responseModel string) bool {
	if !strings.EqualFold(strings.TrimSpace(responseModel), "codex-auto-review") {
		return false
	}
	sent := strings.TrimSpace(sentModel)
	if idx := strings.LastIndex(sent, "/"); idx >= 0 {
		sent = strings.TrimSpace(sent[idx+1:])
	}
	sent = strings.ToLower(sent)
	return strings.HasPrefix(sent, "gpt-") && !strings.HasPrefix(sent, "gpt-image-")
}

func isOfficialDateSnapshotMatch(sentModel, responseModel string) bool {
	sent := strings.ToLower(strings.TrimSpace(sentModel))
	resp := strings.ToLower(strings.TrimSpace(responseModel))
	if sent == "" || len(resp) <= len(sent)+1 {
		return false
	}
	if !strings.HasPrefix(resp, sent) || resp[len(sent)] != '-' {
		return false
	}
	return isValidModelDateSnapshotSuffix(resp[len(sent)+1:])
}

func isValidModelDateSnapshotSuffix(suffix string) bool {
	var yearStr, monthStr, dayStr string
	switch len(suffix) {
	case 8:
		yearStr, monthStr, dayStr = suffix[0:4], suffix[4:6], suffix[6:8]
	case 10:
		if suffix[4] != '-' || suffix[7] != '-' {
			return false
		}
		yearStr, monthStr, dayStr = suffix[0:4], suffix[5:7], suffix[8:10]
	default:
		return false
	}
	if _, ok := parseASCIIDigits(yearStr); !ok {
		return false
	}
	month, ok := parseASCIIDigits(monthStr)
	if !ok || month < 1 || month > 12 {
		return false
	}
	day, ok := parseASCIIDigits(dayStr)
	if !ok || day < 1 || day > 31 {
		return false
	}
	return true
}

func parseASCIIDigits(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// isGeminiThinkingTierBaseResponse reports whether responseModel is exactly
// the base model of the Gemini thinking-tier variant sentModel. Only the
// direction "sent tier variant -> reported base" is accepted: a different
// tier (gemini-4-neon-high -> gemini-4-neon-low), a different family, or a
// suffixed response for a bare request still count as mismatches.
func isGeminiThinkingTierBaseResponse(sentModel, responseModel string) bool {
	sent := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(sentModel)), "models/")
	if !strings.HasPrefix(sent, "gemini-") {
		return false
	}
	base, ok := trimGeminiThinkingTierSuffix(sent)
	if !ok || base == "gemini" {
		return false
	}
	response := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(responseModel)), "models/")
	return response == base
}

func canonicalGrokBuildRuntimeModel(model string) string {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "grok-4.5", "grok-4.5-latest", "grok-4.5-build":
		return "grok-4.5-build"
	case "grok-4.6", "grok-4.6-latest", "grok-4.6-build":
		return "grok-4.6-build"
	case "grok-4.7", "grok-4.7-latest", "grok-4.7-build":
		return "grok-4.7-build"
	default:
		return ""
	}
}

func upstreamSentModel(requestedModel, upstreamModel string) string {
	sentModel := strings.TrimSpace(upstreamModel)
	if sentModel == "" {
		sentModel = strings.TrimSpace(requestedModel)
	}
	return sentModel
}
