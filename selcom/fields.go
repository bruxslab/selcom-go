package selcom

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
)

// Field is one request parameter.
type Field struct {
	Key   string
	Value any
}

// Fields is an ordered list of request parameters.
//
// Order matters: it is the order used in the Signed-Fields header and in the
// signing string, so fields are signed exactly as they were added.
type Fields []Field

// ErrNestedValue is returned when a field value is a map, slice or struct.
// Selcom signs flat key=value pairs only, so nested values are refused up
// front instead of producing a signature the gateway would reject.
var ErrNestedValue = errors.New("selcom: nested values cannot be signed; use flat keys such as \"billing.firstname\"")

// Add appends a field and returns the list, for chaining.
func (f Fields) Add(key string, value any) Fields {
	return append(f, Field{Key: key, Value: value})
}

// AddIf appends a field only when value is not empty ("" , 0 or nil).
func (f Fields) AddIf(key string, value any) Fields {
	if isEmpty(value) {
		return f
	}
	return f.Add(key, value)
}

// Keys returns the field names in order, as sent in Signed-Fields.
func (f Fields) Keys() []string {
	keys := make([]string, len(f))
	for i, fl := range f {
		keys[i] = fl.Key
	}
	return keys
}

// validate checks for empty or duplicate keys and nested values.
func (f Fields) validate() error {
	seen := make(map[string]bool, len(f))
	for _, fl := range f {
		if fl.Key == "" {
			return errors.New("selcom: field with empty key")
		}
		if strings.Contains(fl.Key, ",") {
			return fmt.Errorf("selcom: field key %q contains a comma", fl.Key)
		}
		if seen[fl.Key] {
			return fmt.Errorf("selcom: duplicate field %q", fl.Key)
		}
		seen[fl.Key] = true
		if _, err := formatValue(fl.Value); err != nil {
			return fmt.Errorf("field %q: %w", fl.Key, err)
		}
	}
	return nil
}

// jsonBody encodes the fields as a JSON object, keeping their order.
func (f Fields) jsonBody() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, fl := range f {
		if i > 0 {
			buf.WriteByte(',')
		}
		k, err := marshalNoEscape(fl.Key)
		if err != nil {
			return nil, err
		}
		v, err := marshalNoEscape(fl.Value)
		if err != nil {
			return nil, fmt.Errorf("selcom: field %q: %w", fl.Key, err)
		}
		buf.Write(k)
		buf.WriteByte(':')
		buf.Write(v)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// query encodes the fields as a URL query string, keeping their order.
// Spaces become "+".
func (f Fields) query() string {
	parts := make([]string, 0, len(f))
	for _, fl := range f {
		s, _ := formatValue(fl.Value)
		parts = append(parts, url.QueryEscape(fl.Key)+"="+url.QueryEscape(s))
	}
	return strings.Join(parts, "&")
}

func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// formatValue converts a value to the text used in the signing string and the
// query string: booleans become "1" or "", nil becomes "", numbers use their
// shortest exact decimal form.
func formatValue(v any) (string, error) {
	switch t := v.(type) {
	case nil:
		return "", nil
	case string:
		return t, nil
	case bool:
		if t {
			return "1", nil
		}
		return "", nil
	case int:
		return strconv.FormatInt(int64(t), 10), nil
	case int8:
		return strconv.FormatInt(int64(t), 10), nil
	case int16:
		return strconv.FormatInt(int64(t), 10), nil
	case int32:
		return strconv.FormatInt(int64(t), 10), nil
	case int64:
		return strconv.FormatInt(t, 10), nil
	case uint:
		return strconv.FormatUint(uint64(t), 10), nil
	case uint8:
		return strconv.FormatUint(uint64(t), 10), nil
	case uint16:
		return strconv.FormatUint(uint64(t), 10), nil
	case uint32:
		return strconv.FormatUint(uint64(t), 10), nil
	case uint64:
		return strconv.FormatUint(t, 10), nil
	case float32:
		return formatFloat(float64(t))
	case float64:
		return formatFloat(t)
	case json.Number:
		return t.String(), nil
	case fmt.Stringer:
		return t.String(), nil
	default:
		return "", ErrNestedValue
	}
}

func formatFloat(f float64) (string, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "", errors.New("selcom: NaN or Inf cannot be sent")
	}
	if math.Abs(f) >= 1e15 {
		return "", errors.New("selcom: float too large; send it as a string or integer")
	}
	return strconv.FormatFloat(f, 'f', -1, 64), nil
}

func isEmpty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case int:
		return t == 0
	case int64:
		return t == 0
	case float64:
		return t == 0
	}
	return false
}
