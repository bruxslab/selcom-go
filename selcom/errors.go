package selcom

import (
	"errors"
	"fmt"
)

// APIError is returned when Selcom answers with a failure: an HTTP error
// status, or a resultcode other than success ("000") or in progress ("111",
// "927"). Resultcode "999" also lands here: see IsAmbiguous.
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

// IsAmbiguous reports whether err is an APIError with resultcode "999": the
// outcome is unknown, not failed. Do not retry the payment; query its status
// again later.
func IsAmbiguous(err error) bool { return IsResultCode(err, CodeAmbiguous) }

// IsResultCode reports whether err is an APIError with the given resultcode.
func IsResultCode(err error, code string) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.ResultCode == code
}
