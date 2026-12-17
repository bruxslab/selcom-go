package selcom

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Result codes documented by Selcom.
const (
	CodeSuccess    = "000"
	CodeInProgress = "111" // accepted, still being processed
	CodeQueued     = "927" // also in progress
	CodeAmbiguous  = "999" // outcome unknown until Selcom reconciles it
)

// Response is Selcom's common response envelope.
type Response struct {
	Reference  string          `json:"reference"`
	TransID    string          `json:"transid"`
	ResultCode string          `json:"resultcode"`
	Result     string          `json:"result"`
	Message    string          `json:"message"`
	Data       json.RawMessage `json:"data"`

	// HTTPStatus is the HTTP status code of the response.
	HTTPStatus int `json:"-"`
	// Raw is the full response body.
	Raw []byte `json:"-"`
}

// IsSuccess reports resultcode "000".
func (r *Response) IsSuccess() bool { return r.ResultCode == CodeSuccess }

// IsPending reports resultcode "111" or "927": accepted, still being
// processed. Query the status again after a few minutes.
func (r *Response) IsPending() bool {
	return r.ResultCode == CodeInProgress || r.ResultCode == CodeQueued
}

// DecodeData unmarshals the data field into v. Selcom usually returns data as
// an array; pass a pointer to a slice.
func (r *Response) DecodeData(v any) error {
	d := bytes.TrimSpace(r.Data)
	if len(d) == 0 || bytes.Equal(d, []byte("null")) {
		return nil
	}
	if err := json.Unmarshal(d, v); err != nil {
		return fmt.Errorf("selcom: decode data: %w", err)
	}
	return nil
}

// Map returns the whole response as a generic map.
func (r *Response) Map() (map[string]any, error) {
	var m map[string]any
	err := json.Unmarshal(r.Raw, &m)
	return m, err
}

// FlexString accepts a JSON string, number or null and keeps it as a string.
// Selcom returns some fields (amount, ids) as strings in some places and as
// numbers in others.
type FlexString string

func (s *FlexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if bytes.Equal(b, []byte("null")) {
		*s = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		*s = FlexString(str)
		return nil
	}
	*s = FlexString(strings.TrimSpace(string(b)))
	return nil
}

func (s FlexString) String() string { return string(s) }

// Int64 parses the value as a whole number. "1000" and "1000.00" both give
// 1000; an empty value, a fraction or a non-number is an error.
func (s FlexString) Int64() (int64, error) {
	str := strings.TrimSpace(string(s))
	if n, err := strconv.ParseInt(str, 10, 64); err == nil {
		return n, nil
	}
	f, err := strconv.ParseFloat(str, 64)
	if err != nil || f != math.Trunc(f) || math.Abs(f) >= 1<<53 {
		return 0, fmt.Errorf("selcom: %q is not a whole number", str)
	}
	return int64(f), nil
}
