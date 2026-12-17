package selcom

import (
	"errors"
	"fmt"
)

// APIError is returned when Selcom answers with a failure: an HTTP error
// status, or a resultcode other than "000" (success) or "111" (in progress).
type APIError struct {
	HTTPStatus int
	ResultCode string
	Result     string
	Message    string
	Reference  string
	// Response is the full parsed response, when there was one.
	Response *Response
}

func (e *APIError) Error() string {
	if e.ResultCode != "" {
		return fmt.Sprintf("selcom: %s (resultcode %s, http %d)", e.Message, e.ResultCode, e.HTTPStatus)
	}
	return fmt.Sprintf("selcom: http %d", e.HTTPStatus)
}

// ErrInvalidResponse wraps a response body that is not valid JSON.
var ErrInvalidResponse = errors.New("selcom: invalid (non-JSON) response")

// IsResultCode reports whether err is an APIError with the given resultcode.
func IsResultCode(err error, code string) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.ResultCode == code
}
