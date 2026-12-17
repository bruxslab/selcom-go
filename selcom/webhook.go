package selcom

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Webhook verification errors.
var (
	ErrWebhookSignature = errors.New("selcom: webhook signature is invalid")
	ErrWebhookHeaders   = errors.New("selcom: webhook is missing signature headers")
)

// WebhookEvent is the payment result Selcom posts to the order's webhook URL.
// Selcom only sends it for successful payments.
type WebhookEvent struct {
	TransID       string     `json:"transid"`
	OrderID       string     `json:"order_id"`
	Reference     string     `json:"reference"`
	Result        string     `json:"result"`
	ResultCode    string     `json:"resultcode"`
	PaymentStatus string     `json:"payment_status"` // e.g. COMPLETED
	Channel       string     `json:"channel"`        // e.g. TIGOPESATZ
	Amount        FlexString `json:"amount"`
	Phone         string     `json:"phone"`

	// Verified is true when the Digest header was checked and matched.
	Verified bool `json:"-"`
	// Raw is the request body as received.
	Raw []byte `json:"-"`
}

// WebhookOption configures webhook parsing.
type WebhookOption func(*webhookConfig)

type webhookConfig struct {
	skipVerify     bool
	requiredSigned []string
}

// SkipSignatureCheck accepts webhooks without checking the Digest header.
//
// Selcom documents the webhook headers but not exactly how its digest is
// computed. Verification here assumes the same HS256 scheme as API requests
// (timestamp=...&field=value with your API secret). If real Selcom callbacks
// fail that check, use this option and confirm every payment with
// Checkout.OrderStatus before fulfilling the order.
func SkipSignatureCheck() WebhookOption {
	return func(c *webhookConfig) { c.skipVerify = true }
}

// ParseWebhook reads and, by default, verifies a Selcom webhook request.
func ParseWebhook(r *http.Request, apiSecret string, opts ...WebhookOption) (*WebhookEvent, error) {
	cfg := webhookConfig{requiredSigned: []string{"transid", "order_id", "payment_status"}}
	for _, o := range opts {
		o(&cfg)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("selcom: read webhook: %w", err)
	}

	ev := &WebhookEvent{Raw: body}
	if err := json.Unmarshal(body, ev); err != nil {
		return nil, fmt.Errorf("selcom: decode webhook: %w", err)
	}
	if cfg.skipVerify {
		return ev, nil
	}
	if err := verifyWebhook(r.Header, body, apiSecret, cfg.requiredSigned); err != nil {
		return nil, err
	}
	ev.Verified = true
	return ev, nil
}

func verifyWebhook(h http.Header, body []byte, secret string, required []string) error {
	ts, digest, signed := h.Get("Timestamp"), h.Get("Digest"), h.Get("Signed-Fields")
	if ts == "" || digest == "" || signed == "" {
		return ErrWebhookHeaders
	}
	if m := h.Get("Digest-Method"); m != "" && !strings.EqualFold(m, "HS256") {
		return fmt.Errorf("selcom: unsupported webhook Digest-Method %q", m)
	}
	keys := strings.Split(signed, ",")
	inSigned := make(map[string]bool, len(keys))
	for i := range keys {
		keys[i] = strings.TrimSpace(keys[i])
		inSigned[keys[i]] = true
	}
	// The digest only protects signed fields; insist that the ones we act on are among them.
	for _, k := range required {
		if !inSigned[k] {
			return fmt.Errorf("%w: field %q is not signed", ErrWebhookSignature, k)
		}
	}

	// Decode with UseNumber so numbers keep their exact text (8000 stays "8000").
	var payload map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return fmt.Errorf("selcom: decode webhook: %w", err)
	}
	fields := make(Fields, 0, len(keys))
	for _, k := range keys {
		fields = fields.Add(k, payload[k])
	}
	data, err := SigningString(ts, fields)
	if err != nil {
		return err
	}
	want, _ := HMACSigner{Secret: secret}.Sign(data)
	if !hmac.Equal([]byte(want), []byte(digest)) {
		return ErrWebhookSignature
	}
	return nil
}

// WebhookHandler returns an http.Handler for the webhook URL. It verifies the
// request, calls fn, and answers 200 on success. A signature failure gets 401;
// an error from fn gets 500 so Selcom can retry.
//
// fn may be called more than once for the same payment: make it idempotent,
// for example by ignoring order IDs you have already fulfilled.
func WebhookHandler(apiSecret string, fn func(context.Context, *WebhookEvent) error, opts ...WebhookOption) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		ev, err := ParseWebhook(r, apiSecret, opts...)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, ErrWebhookSignature) || errors.Is(err, ErrWebhookHeaders) {
				status = http.StatusUnauthorized
			}
			writeJSON(w, status, "FAIL", err.Error())
			return
		}
		if err := fn(r.Context(), ev); err != nil {
			writeJSON(w, http.StatusInternalServerError, "FAIL", "processing error")
			return
		}
		writeJSON(w, http.StatusOK, "SUCCESS", "received")
	})
}

func writeJSON(w http.ResponseWriter, status int, result, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"result": result, "message": msg})
}
