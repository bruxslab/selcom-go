package tests

import (
	"encoding/json"
	"github.com/bruxslab/selcom-go/selcom"
	"os"
	"testing"
)

const (
	testKey    = "202cb962ac59075b964b07152d234b70"
	testSecret = "81dc9bdb52d04dc20036dbd8313ed055"
)

type golden struct {
	Auth         string `json:"auth"`
	Timestamp    string `json:"timestamp"`
	Digest       string `json:"digest"`
	SignedFields string `json:"signed_fields"`
	Body         string `json:"body"`
}

// loadGolden reads known-good signatures for the cases below, computed with
// the test key and secret at a fixed timestamp.
func loadGolden(t *testing.T) map[string]golden {
	t.Helper()
	b, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g map[string]golden
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

// Payloads for testdata/golden.json, in signing order.
var goldenCases = map[string]selcom.Fields{
	"readme_order": {
		{Key: "vendor", Value: "VENDORTILL"}, {Key: "order_id", Value: "1218d5Qb"}, {Key: "buyer_email", Value: "john@example.com"},
		{Key: "buyer_name", Value: "John Joh"}, {Key: "buyer_phone", Value: "255682555555"}, {Key: "amount", Value: 8000}, {Key: "currency", Value: "TZS"},
		{Key: "buyer_remarks", Value: "None"}, {Key: "merchant_remarks", Value: "None"}, {Key: "no_of_items", Value: 1},
	},
	"types": {
		{Key: "s", Value: "hello world"}, {Key: "i", Value: -42}, {Key: "f", Value: 8000.5}, {Key: "fint", Value: 8000.0}, {Key: "t", Value: true}, {Key: "fa", Value: false},
		{Key: "n", Value: nil}, {Key: "u", Value: "Malipo ya bidhaa – Dar"}, {Key: "amp", Value: "a&b=c"},
	},
	"dotted": {
		{Key: "billing.firstname", Value: "Asha"}, {Key: "billing.city", Value: "Dar es Salaam"}, {Key: "expiry", Value: 60},
	},
	"single": {{Key: "order_id", Value: "XYZ123444"}},
	"empty":  {},
	"webhook": {
		{Key: "transid", Value: "7945454515"}, {Key: "order_id", Value: "602021152"}, {Key: "reference", Value: "856266164161"},
		{Key: "result", Value: "SUCCESS"}, {Key: "resultcode", Value: "000"}, {Key: "payment_status", Value: "COMPLETED"},
	},
}

func TestSignaturesMatchGolden(t *testing.T) {
	g := loadGolden(t)
	for name, fields := range goldenCases {
		want, ok := g[name]
		if !ok {
			t.Fatalf("no golden case %q", name)
		}
		got, err := selcom.ComputeHeaders(testKey, selcom.HMACSigner{Secret: testSecret}, want.Timestamp, fields)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Digest != want.Digest {
			t.Errorf("%s: digest = %s, want %s", name, got.Digest, want.Digest)
		}
		if got.SignedFields != want.SignedFields {
			t.Errorf("%s: signed fields = %q, want %q", name, got.SignedFields, want.SignedFields)
		}
		if got.Authorization != want.Auth {
			t.Errorf("%s: authorization = %q, want %q", name, got.Authorization, want.Auth)
		}
		if got.DigestMethod != "HS256" {
			t.Errorf("%s: digest method = %q", name, got.DigestMethod)
		}
	}
}

func TestTimestampFormat(t *testing.T) {
	g := loadGolden(t)
	ts := g["single"].Timestamp // e.g. 2026-12-17T13:50:24+03:00
	parsed, err := parseRFC3339(ts)
	if err != nil {
		t.Fatal(err)
	}
	if got := selcom.FormatTimestamp(parsed); got != ts {
		t.Errorf("FormatTimestamp = %q, want %q", got, ts)
	}
}
