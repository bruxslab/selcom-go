package selcom

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Signer produces the Digest header value.
type Signer interface {
	// Method is the Digest-Method header value: "HS256" or "RS256".
	Method() string
	// Sign returns the base64 digest of the signing string.
	Sign(signingString string) (string, error)
}

// HMACSigner signs with HMAC-SHA256 and the API secret (HS256).
// This is the only method the PHP client supports.
type HMACSigner struct{ Secret string }

func (HMACSigner) Method() string { return "HS256" }

func (s HMACSigner) Sign(data string) (string, error) {
	mac := hmac.New(sha256.New, []byte(s.Secret))
	mac.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// RSASigner signs with RSA-SHA256 (PKCS#1 v1.5) and a private key (RS256).
type RSASigner struct{ Key *rsa.PrivateKey }

func (RSASigner) Method() string { return "RS256" }

func (s RSASigner) Sign(data string) (string, error) {
	if s.Key == nil {
		return "", errors.New("selcom: RSASigner has no key")
	}
	sum := sha256.Sum256([]byte(data))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.Key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

// ParseRSAPrivateKey reads a PEM private key in PKCS#1 or PKCS#8 form.
func ParseRSAPrivateKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("selcom: no PEM block found")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("selcom: parse private key: %w", err)
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("selcom: private key is not RSA")
	}
	return rk, nil
}

// Tanzania (Africa/Dar_es_Salaam) is UTC+3 all year with no daylight saving,
// so a fixed zone avoids depending on the system's tz database.
var eat = time.FixedZone("EAT", 3*60*60)

// FormatTimestamp formats t like PHP's date('c') in Africa/Dar_es_Salaam,
// e.g. 2026-12-17T13:23:00+03:00.
func FormatTimestamp(t time.Time) string {
	return t.In(eat).Format("2006-01-02T15:04:05-07:00")
}

// SigningString builds "timestamp=<ts>&k1=v1&k2=v2..." from the fields in order.
func SigningString(timestamp string, fields Fields) (string, error) {
	var sb strings.Builder
	sb.WriteString("timestamp=")
	sb.WriteString(timestamp)
	if len(fields) == 0 {
		// The PHP client does explode(',', '') here, which yields one empty
		// key, so an empty payload is signed as "timestamp=...&=". Match it.
		sb.WriteString("&=")
		return sb.String(), nil
	}
	for _, f := range fields {
		s, err := phpString(f.Value)
		if err != nil {
			return "", fmt.Errorf("field %q: %w", f.Key, err)
		}
		sb.WriteByte('&')
		sb.WriteString(f.Key)
		sb.WriteByte('=')
		sb.WriteString(s)
	}
	return sb.String(), nil
}

// AuthHeaders are the five headers that authenticate a request.
type AuthHeaders struct {
	Authorization string
	Timestamp     string
	DigestMethod  string
	Digest        string
	SignedFields  string
}

// ComputeHeaders is the equivalent of the PHP client's computeHeader.
func ComputeHeaders(apiKey string, signer Signer, timestamp string, fields Fields) (AuthHeaders, error) {
	data, err := SigningString(timestamp, fields)
	if err != nil {
		return AuthHeaders{}, err
	}
	digest, err := signer.Sign(data)
	if err != nil {
		return AuthHeaders{}, err
	}
	return AuthHeaders{
		Authorization: "SELCOM " + base64.StdEncoding.EncodeToString([]byte(apiKey)),
		Timestamp:     timestamp,
		DigestMethod:  signer.Method(),
		Digest:        digest,
		SignedFields:  strings.Join(fields.Keys(), ","),
	}, nil
}
