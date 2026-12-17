package tests

import (
	"context"
	"errors"
	"github.com/bruxslab/selcom-go/selcom"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// webhookRequest builds a callback signed with the test secret.
func webhookRequest(t *testing.T, mutate func(r *http.Request, body *string)) *http.Request {
	g := loadGolden(t)["webhook"]
	body := g.Body
	r := httptest.NewRequest("POST", "/selcom/webhook", nil)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", g.Auth)
	r.Header.Set("Digest-Method", "HS256")
	r.Header.Set("Digest", g.Digest)
	r.Header.Set("Timestamp", g.Timestamp)
	r.Header.Set("Signed-Fields", g.SignedFields)
	if mutate != nil {
		mutate(r, &body)
	}
	r.Body = httpBody(body)
	return r
}

func httpBody(s string) *bodyReader { return &bodyReader{strings.NewReader(s)} }

type bodyReader struct{ *strings.Reader }

func (bodyReader) Close() error { return nil }

func TestWebhookValidSignatureVerifies(t *testing.T) {
	ev, err := selcom.ParseWebhook(webhookRequest(t, nil), testSecret)
	if err != nil {
		t.Fatal(err)
	}
	if !ev.Verified || ev.OrderID != "602021152" || ev.PaymentStatus != "COMPLETED" || ev.Amount != "10000" || ev.Channel != "TIGOPESATZ" {
		t.Errorf("%+v", ev)
	}
}

func TestWebhookTamperedIsRejected(t *testing.T) {
	r := webhookRequest(t, func(_ *http.Request, body *string) {
		*body = strings.Replace(*body, "602021152", "999999999", 1)
	})
	if _, err := selcom.ParseWebhook(r, testSecret); !errors.Is(err, selcom.ErrWebhookSignature) {
		t.Fatalf("err = %v", err)
	}
}

func TestWebhookWrongSecret(t *testing.T) {
	if _, err := selcom.ParseWebhook(webhookRequest(t, nil), "other"); !errors.Is(err, selcom.ErrWebhookSignature) {
		t.Fatalf("err = %v", err)
	}
}

func TestWebhookMustSignKeyFields(t *testing.T) {
	r := webhookRequest(t, func(r *http.Request, _ *string) {
		r.Header.Set("Signed-Fields", "transid,order_id")
	})
	if _, err := selcom.ParseWebhook(r, testSecret); !errors.Is(err, selcom.ErrWebhookSignature) {
		t.Fatalf("err = %v", err)
	}
}

func TestWebhookSkipVerify(t *testing.T) {
	r := webhookRequest(t, func(r *http.Request, _ *string) { r.Header.Del("Digest") })
	ev, err := selcom.ParseWebhook(r, testSecret, selcom.SkipSignatureCheck())
	if err != nil || ev.Verified {
		t.Fatalf("ev=%+v err=%v", ev, err)
	}
}

func TestWebhookHandler(t *testing.T) {
	var seen string
	h := selcom.WebhookHandler(testSecret, func(_ context.Context, ev *selcom.WebhookEvent) error {
		seen = ev.OrderID
		return nil
	})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, webhookRequest(t, nil))
	if w.Code != 200 || seen != "602021152" {
		t.Fatalf("code=%d seen=%q body=%s", w.Code, seen, w.Body)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, webhookRequest(t, func(r *http.Request, _ *string) { r.Header.Set("Digest", "bad") }))
	if w.Code != 401 {
		t.Fatalf("bad signature code = %d", w.Code)
	}
}
