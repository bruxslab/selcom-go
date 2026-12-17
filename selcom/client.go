// Package selcom is a Go client for the Selcom API Gateway.
//
// It signs every request (HS256 or RS256), wraps the gateway's services in
// typed methods, reports failures as errors and verifies inbound callbacks.
package selcom

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Version of this library, sent in the User-Agent header.
const Version = "0.1.0"

// Client talks to the Selcom API Gateway.
type Client struct {
	baseURL    string
	apiKey     string
	signer     Signer
	httpClient *http.Client
	now        func() time.Time
	retries    int
	backoff    time.Duration
	userAgent  string

	// Checkout is the Checkout (payment gateway) API.
	Checkout *CheckoutService
	// C2B is the customer-to-business collection API.
	C2B *C2BService
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient sets the http.Client to use. The default has a 60s timeout.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.httpClient = h } }

// WithSigner replaces the default HS256 signer, e.g. with RSASigner for RS256.
func WithSigner(s Signer) Option { return func(c *Client) { c.signer = s } }

// WithRetries sets how many times a GET request is retried after a network
// error or an HTTP 502/503/504. Default 2. POST and DELETE are never retried,
// because repeating a payment request could charge twice.
func WithRetries(n int) Option { return func(c *Client) { c.retries = n } }

// WithBackoff sets the wait before the first retry; it doubles each time.
func WithBackoff(d time.Duration) Option { return func(c *Client) { c.backoff = d } }

// WithUserAgent sets the User-Agent header.
func WithUserAgent(ua string) Option { return func(c *Client) { c.userAgent = ua } }

// WithClock overrides the time source (useful in tests).
func WithClock(now func() time.Time) Option { return func(c *Client) { c.now = now } }

// New creates a client. baseURL is the gateway base, e.g.
// "https://apigw.selcommobile.com" (paths such as "/v1/checkout/..." are
// appended to it). apiSecret is used for HS256 signing unless WithSigner is given.
func New(baseURL, apiKey, apiSecret string, opts ...Option) (*Client, error) {
	if baseURL == "" || apiKey == "" {
		return nil, errors.New("selcom: baseURL and apiKey are required")
	}
	c := &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		apiKey:     apiKey,
		signer:     HMACSigner{Secret: apiSecret},
		httpClient: &http.Client{Timeout: 60 * time.Second},
		now:        time.Now,
		retries:    2,
		backoff:    500 * time.Millisecond,
		userAgent:  "selcom-go/" + Version,
	}
	for _, o := range opts {
		o(c)
	}
	if hs, ok := c.signer.(HMACSigner); ok && hs.Secret == "" {
		return nil, errors.New("selcom: apiSecret is required for HS256 signing")
	}
	c.Checkout = &CheckoutService{c: c}
	c.C2B = &C2BService{c: c}
	return c, nil
}

// Post sends a signed POST with the fields as a JSON body.
func (c *Client) Post(ctx context.Context, path string, fields Fields) (*Response, error) {
	return c.Do(ctx, http.MethodPost, path, fields)
}

// Get sends a signed GET with the fields in the query string.
func (c *Client) Get(ctx context.Context, path string, fields Fields) (*Response, error) {
	return c.Do(ctx, http.MethodGet, path, fields)
}

// Delete sends a signed DELETE with the fields in the query string.
func (c *Client) Delete(ctx context.Context, path string, fields Fields) (*Response, error) {
	return c.Do(ctx, http.MethodDelete, path, fields)
}

// Do sends a signed request. It returns an *APIError when Selcom reports a
// failure; the response is still available in APIError.Response.
func (c *Client) Do(ctx context.Context, method, path string, fields Fields) (*Response, error) {
	if err := fields.validate(); err != nil {
		return nil, err
	}
	attempts := 1
	if method == http.MethodGet {
		attempts += c.retries
	}
	wait := c.backoff
	var (
		resp  *Response
		err   error
		retry bool
	)
	for i := 0; i < attempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
			wait *= 2
		}
		resp, err, retry = c.once(ctx, method, path, fields)
		if !retry {
			break
		}
	}
	return resp, err
}

func (c *Client) once(ctx context.Context, method, path string, fields Fields) (*Response, error, bool) {
	u := c.baseURL + "/" + strings.TrimLeft(path, "/")
	var body io.Reader
	if method == http.MethodPost || method == http.MethodPut {
		b, err := fields.jsonBody()
		if err != nil {
			return nil, err, false
		}
		body = bytes.NewReader(b)
	} else if len(fields) > 0 {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		u += sep + fields.query()
	}

	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err, false
	}
	// Sign per attempt so retries carry a fresh timestamp.
	h, err := ComputeHeaders(c.apiKey, c.signer, FormatTimestamp(c.now()), fields)
	if err != nil {
		return nil, err, false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Authorization", h.Authorization)
	req.Header.Set("Digest-Method", h.DigestMethod)
	req.Header.Set("Digest", h.Digest)
	req.Header.Set("Timestamp", h.Timestamp)
	req.Header.Set("Signed-Fields", h.SignedFields)

	res, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err(), false
		}
		return nil, fmt.Errorf("selcom: %s %s: %w", method, path, err), true
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 10<<20))
	if err != nil {
		return nil, fmt.Errorf("selcom: read response: %w", err), true
	}
	retryable := res.StatusCode == http.StatusBadGateway ||
		res.StatusCode == http.StatusServiceUnavailable ||
		res.StatusCode == http.StatusGatewayTimeout

	out := &Response{HTTPStatus: res.StatusCode, Raw: raw}
	if err := json.Unmarshal(raw, out); err != nil {
		snippet := string(raw)
		if len(snippet) > 200 {
			snippet = snippet[:200] + "..."
		}
		return nil, fmt.Errorf("%w (http %d): %s", ErrInvalidResponse, res.StatusCode, snippet), retryable
	}
	if res.StatusCode >= 400 || (!out.IsSuccess() && !out.IsPending()) {
		return out, &APIError{
			HTTPStatus: res.StatusCode,
			ResultCode: out.ResultCode,
			Result:     out.Result,
			Message:    out.Message,
			Reference:  out.Reference,
			Response:   out,
		}, retryable
	}
	return out, nil, false
}
