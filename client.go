// package kallisti provides a concurrent go client for the kallisti agent api.
package kallisti

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	base  string
	token string
	http  http.Client
}

// option configures a client at construction time.
type Option func(*Client)

func WithToken(token string) Option {
	return func(c *Client) { c.token = token }
}

// withhttpclient copies the supplied client. redirects and cookies are disabled.
// its timeout covers the entire lifetime of an event stream.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) {
		if h != nil {
			c.http = *h
		}
	}
}

// new accepts an https origin, or http on loopback for local development.
func New(origin string, options ...Option) (*Client, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.EscapedPath() != "" && u.EscapedPath() != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("kallisti: expected a server origin without credentials, path, query or fragment")
	}
	local := net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost"
	if u.Scheme != "https" && (!local || u.Scheme != "http") {
		return nil, errors.New("kallisti: HTTPS required outside loopback")
	}
	c := &Client{base: u.Scheme + "://" + u.Host + "/api/agent/"}
	for _, opt := range options {
		if opt != nil {
			opt(c)
		}
	}
	if c.token == "" || strings.IndexFunc(c.token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, errors.New("kallisti: invalid or missing token")
	}
	c.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.http.Jar = nil
	return c, nil
}

func (c *Client) String() string   { return "kallisti.Client(" + c.base + ")" }
func (c *Client) GoString() string { return c.String() }

var (
	ErrUnauthorized     = errors.New("kallisti: unauthorized")
	ErrForbidden        = errors.New("kallisti: forbidden")
	ErrRateLimited      = errors.New("kallisti: rate limited")
	ErrNotFound         = errors.New("kallisti: not found")
	ErrResponseTooLarge = errors.New("kallisti: response exceeds 16 MiB")
)

// apierror includes a bounded server message. error omits this untrusted text.
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("kallisti: HTTP %d %s", e.StatusCode, http.StatusText(e.StatusCode))
}
func (e *APIError) Unwrap() error {
	switch e.StatusCode {
	case 401:
		return ErrUnauthorized
	case 403:
		return ErrForbidden
	case 404:
		return ErrNotFound
	case 429:
		return ErrRateLimited
	}
	return nil
}

func (c *Client) open(ctx context.Context, method, path string, body any, status int) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if path == "events" {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == status {
		return resp, nil
	}
	defer func() { _ = resp.Body.Close() }()
	apiErr := &APIError{StatusCode: resp.StatusCode}
	var wire struct{ Error string }
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&wire) == nil {
		apiErr.Message = strings.Join(strings.Fields(strings.ReplaceAll(wire.Error, c.token, "[redacted]")), " ")
	}
	return nil, apiErr
}

func (c *Client) do(ctx context.Context, method, path string, body any, status int, dst any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := c.open(ctx, method, path, body, status)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if dst == nil {
		return nil
	}
	const limit = 16 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if len(data) > limit {
		return ErrResponseTooLarge
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("kallisti: decode response: %w", err)
	}
	return nil
}
