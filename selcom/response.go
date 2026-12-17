package selcom

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Result codes documented by Selcom.
const (
	CodeSuccess    = "000"
	CodeInProgress = "111"
)

// Response is Selcom's common response envelope.
type Response struct {
	Reference  string          `json:"reference"`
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

// IsPending reports resultcode "111" (accepted, still being processed).
func (r *Response) IsPending() bool { return r.ResultCode == CodeInProgress }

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

// Map returns the whole response as a generic map, like the PHP client.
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
