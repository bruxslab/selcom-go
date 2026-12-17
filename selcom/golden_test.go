package selcom

import (
	"encoding/json"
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

// loadGolden reads signatures produced by the original PHP client
// (see tools/gen_golden.php).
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

// The same payloads as tools/gen_golden.php, in the same order and with the
// same value types.
var goldenCases = map[string]Fields{
	"readme_order": {
		{"vendor", "VENDORTILL"}, {"order_id", "1218d5Qb"}, {"buyer_email", "john@example.com"},
		{"buyer_name", "John Joh"}, {"buyer_phone", "255682555555"}, {"amount", 8000}, {"currency", "TZS"},
		{"buyer_remarks", "None"}, {"merchant_remarks", "None"}, {"no_of_items", 1},
	},
	"types": {
		{"s", "hello world"}, {"i", -42}, {"f", 8000.5}, {"fint", 8000.0}, {"t", true}, {"fa", false},
		{"n", nil}, {"u", "Malipo ya bidhaa – Dar"}, {"amp", "a&b=c"},
	},
	"dotted": {
		{"billing.firstname", "Asha"}, {"billing.city", "Dar es Salaam"}, {"expiry", 60},
	},
	"single": {{"order_id", "XYZ123444"}},
	"empty":  {},
	"webhook": {
		{"transid", "7945454515"}, {"order_id", "602021152"}, {"reference", "856266164161"},
		{"result", "SUCCESS"}, {"resultcode", "000"}, {"payment_status", "COMPLETED"},
	},
}

func TestSignaturesMatchPHP(t *testing.T) {
	g := loadGolden(t)
	for name, fields := range goldenCases {
		want, ok := g[name]
		if !ok {
			t.Fatalf("no golden case %q", name)
		}
		got, err := ComputeHeaders(testKey, HMACSigner{Secret: testSecret}, want.Timestamp, fields)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Digest != want.Digest {
			t.Errorf("%s: digest = %s, PHP = %s", name, got.Digest, want.Digest)
		}
		if got.SignedFields != want.SignedFields {
			t.Errorf("%s: signed fields = %q, PHP = %q", name, got.SignedFields, want.SignedFields)
		}
		if got.Authorization != want.Auth {
			t.Errorf("%s: authorization = %q, PHP = %q", name, got.Authorization, want.Auth)
		}
		if got.DigestMethod != "HS256" {
			t.Errorf("%s: digest method = %q", name, got.DigestMethod)
		}
	}
}

func TestTimestampFormatMatchesPHP(t *testing.T) {
	g := loadGolden(t)
	ts := g["single"].Timestamp // e.g. 2026-12-17T13:50:24+03:00
	parsed, err := parseRFC3339(ts)
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatTimestamp(parsed); got != ts {
		t.Errorf("FormatTimestamp = %q, PHP date('c') = %q", got, ts)
	}
}
