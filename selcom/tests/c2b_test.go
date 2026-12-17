package tests

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/bruxslab/selcom-go/selcom"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPushUSSD(t *testing.T) {
	var got captured
	srv := fakeServer(t, 200, `{"reference":"0289999288","transid":"T1","resultcode":"111","result":"PENDING","message":"Request in progress","data":[]}`, &got)
	c := newTestClient(t, srv.URL)

	resp, err := c.C2B.PushUSSD(context.Background(), selcom.PushUSSDRequest{
		TransID: "T1", UtilityRef: "AB12345", Amount: 1000, Vendor: "VENDORTILL", MSISDN: "255700000000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.method != "POST" || got.path != "/v1/wallet/pushussd" {
		t.Errorf("%s %s", got.method, got.path)
	}
	if s := got.header.Get("Signed-Fields"); s != "transid,utilityref,amount,vendor,msisdn" {
		t.Errorf("signed = %s", s)
	}
	if got.body != `{"transid":"T1","utilityref":"AB12345","amount":1000,"vendor":"VENDORTILL","msisdn":"255700000000"}` {
		t.Errorf("body = %s", got.body)
	}
	if !resp.IsPending() || resp.TransID != "T1" {
		t.Errorf("resp = %+v", resp)
	}
}

func TestQueryStatus(t *testing.T) {
	var got captured
	srv := fakeServer(t, 200, `{"reference":"6927759116","transid":"10001","resultcode":"000","result":"SUCCESS","message":"Payment successful","data":[]}`, &got)
	c := newTestClient(t, srv.URL)

	resp, err := c.C2B.QueryStatus(context.Background(), "10001", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.method != "GET" || got.path != "/v1/c2b/query-status" || got.rawQuery != "transid=10001" {
		t.Errorf("%s %s ?%s", got.method, got.path, got.rawQuery)
	}
	if !resp.IsSuccess() || resp.Reference != "6927759116" || resp.TransID != "10001" {
		t.Errorf("resp = %+v", resp)
	}

	if _, err := c.C2B.QueryStatus(context.Background(), "", ""); err == nil {
		t.Error("expected an error without transid or reference")
	}
}

func TestQueryStatusQueuedAndAmbiguous(t *testing.T) {
	var got captured
	srv := fakeServer(t, 200, `{"resultcode":"927","result":"PENDING","message":"queued"}`, &got)
	resp, err := newTestClient(t, srv.URL).C2B.QueryStatus(context.Background(), "", "R1")
	if err != nil || !resp.IsPending() {
		t.Fatalf("927: resp=%+v err=%v", resp, err)
	}

	srv = fakeServer(t, 200, `{"resultcode":"999","result":"AMBIGOUS","message":"unknown"}`, &got)
	_, err = newTestClient(t, srv.URL).C2B.QueryStatus(context.Background(), "", "R1")
	if !selcom.IsAmbiguous(err) {
		t.Fatalf("999: err = %v", err)
	}
	if selcom.IsAmbiguous(errors.New("other")) {
		t.Error("IsAmbiguous matched a plain error")
	}
}

const c2bToken = "lfksa823wera342o23"

// c2bReply is the JSON body C2BHandler answers with.
type c2bReply struct {
	Reference  string `json:"reference"`
	ResultCode string `json:"resultcode"`
	Result     string `json:"result"`
	Message    string `json:"message"`
	Name       string `json:"name,omitempty"`
	Amount     int64  `json:"amount,omitempty"`
}

func c2bCall(t *testing.T, h http.Handler, path, token, body string) (int, c2bReply) {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var reply c2bReply
	if w.Code != http.StatusNotFound {
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatalf("%s: reply %q: %v", path, w.Body, err)
		}
	}
	return w.Code, reply
}

const c2bPayment = `{"operator":"AIRTELMONEY","transid":"XYZ123444","reference":"033XX12211","utilityref":"AB12345","amount":"1000","msisdn":"255653456789"}`

func TestC2BHandler(t *testing.T) {
	var notified *selcom.C2BRequest
	h := &selcom.C2BHandler{
		Token: c2bToken,
		Lookup: func(_ context.Context, r *selcom.C2BRequest) (selcom.C2BAnswer, error) {
			if r.UtilityRef != "AB12345" {
				return selcom.C2BReject(selcom.C2BInvalidReference, "unknown account"), nil
			}
			a := selcom.C2BAccept("Asha M")
			a.Amount = 1000
			return a, nil
		},
		Validate: func(_ context.Context, r *selcom.C2BRequest) (selcom.C2BAnswer, error) {
			n, err := r.Amount.Int64()
			if err != nil || n != 1000 {
				return selcom.C2BReject(selcom.C2BInvalidAmount, "amount must be 1000"), nil
			}
			return selcom.C2BAccept("Asha M"), nil
		},
		Notify: func(_ context.Context, r *selcom.C2BRequest) error {
			notified = r
			return nil
		},
	}
	mux := http.NewServeMux()
	mux.Handle("/selcom/c2b/", h)

	code, rep := c2bCall(t, mux, "/selcom/c2b/lookup", c2bToken, `{"operator":"MPESA-TZ","transid":"T","reference":"R1","utilityref":"AB12345","msisdn":"255"}`)
	if code != 200 || rep != (c2bReply{Reference: "R1", ResultCode: "000", Result: "SUCCESS", Message: "Success", Name: "Asha M", Amount: 1000}) {
		t.Errorf("lookup: %d %+v", code, rep)
	}
	code, rep = c2bCall(t, mux, "/selcom/c2b/lookup", c2bToken, `{"reference":"R2","utilityref":"NOPE"}`)
	if code != 200 || rep.ResultCode != selcom.C2BInvalidReference || rep.Result != "FAILED" || rep.Reference != "R2" {
		t.Errorf("lookup reject: %d %+v", code, rep)
	}

	code, rep = c2bCall(t, mux, "/selcom/c2b/validation", c2bToken, c2bPayment)
	if code != 200 || rep.ResultCode != "000" || rep.Name != "Asha M" || rep.Amount != 0 {
		t.Errorf("validation: %d %+v", code, rep)
	}
	code, rep = c2bCall(t, mux, "/selcom/c2b/validation", c2bToken, strings.Replace(c2bPayment, `"1000"`, `999`, 1))
	if code != 200 || rep.ResultCode != selcom.C2BInvalidAmount {
		t.Errorf("validation reject: %d %+v", code, rep)
	}

	code, rep = c2bCall(t, mux, "/selcom/c2b/notification", c2bToken, c2bPayment)
	if code != 200 || rep.ResultCode != "000" || rep.Reference != "033XX12211" {
		t.Errorf("notification: %d %+v", code, rep)
	}
	if notified == nil || notified.TransID != "XYZ123444" || notified.Operator != "AIRTELMONEY" || string(notified.Raw) != c2bPayment {
		t.Errorf("notified = %+v", notified)
	}

	if code, _ := c2bCall(t, mux, "/selcom/c2b/other", c2bToken, c2bPayment); code != 404 {
		t.Errorf("unknown endpoint code = %d", code)
	}
}

func TestC2BHandlerRejects(t *testing.T) {
	h := &selcom.C2BHandler{
		Token: c2bToken,
		Validate: func(context.Context, *selcom.C2BRequest) (selcom.C2BAnswer, error) {
			return selcom.C2BAnswer{}, errors.New("db down")
		},
	}

	if code, rep := c2bCall(t, h, "/validation", "", c2bPayment); code != 401 || rep.ResultCode != selcom.C2BFailed {
		t.Errorf("no token: %d %+v", code, rep)
	}
	if code, _ := c2bCall(t, h, "/validation", "wrong", c2bPayment); code != 401 {
		t.Errorf("wrong token: %d", code)
	}
	if code, rep := c2bCall(t, h, "/validation", c2bToken, "not json"); code != 400 || rep.ResultCode != selcom.C2BFailed {
		t.Errorf("bad body: %d %+v", code, rep)
	}
	if code, rep := c2bCall(t, h, "/validation", c2bToken, c2bPayment); code != 500 || rep.ResultCode != selcom.C2BFailed || rep.Reference != "033XX12211" {
		t.Errorf("handler error: %d %+v", code, rep)
	}
	if code, _ := c2bCall(t, h, "/notification", c2bToken, c2bPayment); code != 404 {
		t.Errorf("nil Notify: %d", code)
	}
	// With no token configured, every call is refused.
	if code, _ := c2bCall(t, &selcom.C2BHandler{Validate: h.Validate}, "/validation", "", c2bPayment); code != 401 {
		t.Errorf("empty Token: %d", code)
	}
}

func TestFlexStringInt64(t *testing.T) {
	for in, want := range map[selcom.FlexString]int64{"1000": 1000, "1000.00": 1000, " 15000 ": 15000, "-5": -5} {
		if n, err := in.Int64(); err != nil || n != want {
			t.Errorf("%q: %d, %v", in, n, err)
		}
	}
	for _, in := range []selcom.FlexString{"", "10.5", "abc"} {
		if _, err := in.Int64(); err == nil {
			t.Errorf("%q: expected error", in)
		}
	}
}
