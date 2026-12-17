package tests

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/bruxslab/selcom-go/selcom"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func parseRFC3339(s string) (time.Time, error) { return time.Parse(time.RFC3339, s) }

var fixedNow = func() time.Time { return time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC) }

// captured is what the fake Selcom server saw.
type captured struct {
	method, path, rawQuery, body string
	header                       http.Header
}

func fakeServer(t *testing.T, status int, reply string, got *captured) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*got = captured{r.Method, r.URL.Path, r.URL.RawQuery, string(b), r.Header.Clone()}
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newTestClient(t *testing.T, url string, opts ...selcom.Option) *selcom.Client {
	t.Helper()
	opts = append([]selcom.Option{selcom.WithClock(fixedNow), selcom.WithBackoff(time.Millisecond)}, opts...)
	c, err := selcom.New(url, testKey, testSecret, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const okReply = `{"reference":"0289999288","resultcode":"000","result":"SUCCESS","message":"Order creation successful","data":[{"gateway_buyer_uuid":"12344321","payment_token":"80008000","qr":"QR","payment_gateway_url":"aHR0cHM6Ly9leGFtcGxlLmNvbS9wYXk="}]}`

func TestPostSendsSignedJSONInOrder(t *testing.T) {
	var got captured
	srv := fakeServer(t, 200, okReply, &got)
	c := newTestClient(t, srv.URL)

	f := selcom.Fields{}.Add("vendor", "V1").Add("amount", 8000).Add("buyer_name", "A & B <x>")
	if _, err := c.Post(context.Background(), "/v1/checkout/x", f); err != nil {
		t.Fatal(err)
	}
	if got.method != "POST" || got.path != "/v1/checkout/x" {
		t.Fatalf("got %s %s", got.method, got.path)
	}
	if want := `{"vendor":"V1","amount":8000,"buyer_name":"A & B <x>"}`; got.body != want {
		t.Errorf("body = %s, want %s", got.body, want)
	}
	if got.header.Get("Timestamp") != "2026-12-17T13:00:00+03:00" {
		t.Errorf("timestamp = %q", got.header.Get("Timestamp"))
	}
	if got.header.Get("Signed-Fields") != "vendor,amount,buyer_name" {
		t.Errorf("signed fields = %q", got.header.Get("Signed-Fields"))
	}
	// Recompute independently of ComputeHeaders.
	want, _ := selcom.HMACSigner{Secret: testSecret}.Sign("timestamp=2026-12-17T13:00:00+03:00&vendor=V1&amount=8000&buyer_name=A & B <x>")
	if got.header.Get("Digest") != want {
		t.Errorf("digest mismatch")
	}
}

func TestGetPutsFieldsInQuery(t *testing.T) {
	var got captured
	srv := fakeServer(t, 200, `{"resultcode":"000","data":[]}`, &got)
	c := newTestClient(t, srv.URL)
	_, err := c.Get(context.Background(), "v1/x", selcom.Fields{}.Add("order_id", "A B").Add("n", 5))
	if err != nil {
		t.Fatal(err)
	}
	if got.method != "GET" || got.rawQuery != "order_id=A+B&n=5" || got.body != "" {
		t.Errorf("got %s ?%s body=%q", got.method, got.rawQuery, got.body)
	}
}

func TestResultCodeErrors(t *testing.T) {
	var got captured
	srv := fakeServer(t, 200, `{"reference":"r1","resultcode":"403","result":"FAIL","message":"Invalid signature","data":[]}`, &got)
	c := newTestClient(t, srv.URL)
	resp, err := c.Post(context.Background(), "/x", selcom.Fields{}.Add("a", 1))
	var ae *selcom.APIError
	if !errors.As(err, &ae) || ae.ResultCode != "403" || ae.Message != "Invalid signature" {
		t.Fatalf("err = %v", err)
	}
	if resp == nil || resp.Reference != "r1" {
		t.Errorf("response should still be returned")
	}
	if !selcom.IsResultCode(err, "403") {
		t.Errorf("IsResultCode false")
	}
}

func TestPendingIsNotAnError(t *testing.T) {
	var got captured
	srv := fakeServer(t, 200, `{"resultcode":"111","result":"PENDING","data":[]}`, &got)
	c := newTestClient(t, srv.URL)
	resp, err := c.Post(context.Background(), "/x", nil)
	if err != nil || !resp.IsPending() {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

func TestNonJSONResponse(t *testing.T) {
	var got captured
	srv := fakeServer(t, 500, `<html>oops</html>`, &got)
	c := newTestClient(t, srv.URL)
	_, err := c.Post(context.Background(), "/x", nil)
	if !errors.Is(err, selcom.ErrInvalidResponse) || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err = %v", err)
	}
}

func TestRetriesGetButNeverPost(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n < 3 {
			w.WriteHeader(503)
			io.WriteString(w, `{"resultcode":"999","message":"busy"}`)
			return
		}
		io.WriteString(w, `{"resultcode":"000","data":[]}`)
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL, selcom.WithRetries(2))

	if _, err := c.Get(context.Background(), "/x", nil); err != nil {
		t.Fatalf("GET should succeed on 3rd attempt: %v", err)
	}
	if calls != 3 {
		t.Fatalf("GET calls = %d, want 3", calls)
	}

	atomic.StoreInt32(&calls, 0)
	_, err := c.Post(context.Background(), "/x", nil)
	if err == nil || calls != 1 {
		t.Fatalf("POST must not retry: calls=%d err=%v", calls, err)
	}
	var ae *selcom.APIError
	if !errors.As(err, &ae) || ae.HTTPStatus != 503 {
		t.Fatalf("err = %v", err)
	}
}

func TestContextCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := c.Get(ctx, "/x", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestRejectsNestedAndDuplicateFields(t *testing.T) {
	c := newTestClient(t, "http://unused")
	if _, err := c.Post(context.Background(), "/x", selcom.Fields{}.Add("items", []string{"a"})); !errors.Is(err, selcom.ErrNestedValue) {
		t.Errorf("nested: %v", err)
	}
	if _, err := c.Post(context.Background(), "/x", selcom.Fields{}.Add("a", 1).Add("a", 2)); err == nil {
		t.Errorf("duplicate key accepted")
	}
}

func TestRS256(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	var got captured
	srv := fakeServer(t, 200, `{"resultcode":"000"}`, &got)
	c := newTestClient(t, srv.URL, selcom.WithSigner(selcom.RSASigner{Key: key}))
	if _, err := c.Post(context.Background(), "/x", selcom.Fields{}.Add("a", "1")); err != nil {
		t.Fatal(err)
	}
	if got.header.Get("Digest-Method") != "RS256" {
		t.Fatalf("method = %s", got.header.Get("Digest-Method"))
	}
	sig, _ := base64.StdEncoding.DecodeString(got.header.Get("Digest"))
	sum := sha256.Sum256([]byte("timestamp=2026-12-17T13:00:00+03:00&a=1"))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
		t.Fatalf("RS256 signature does not verify: %v", err)
	}
}

func TestNewValidates(t *testing.T) {
	if _, err := selcom.New("", "k", "s"); err == nil {
		t.Error("empty baseURL accepted")
	}
	if _, err := selcom.New("http://x", "k", ""); err == nil {
		t.Error("empty secret accepted for HS256")
	}
}

func TestFlexString(t *testing.T) {
	var v struct{ A, B, C selcom.FlexString }
	if err := json.Unmarshal([]byte(`{"A":"1000","B":2000,"C":null}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A != "1000" || v.B != "2000" || v.C != "" {
		t.Errorf("%+v", v)
	}
}
