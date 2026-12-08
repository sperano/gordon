// Package upstream reads the fresh state Gordon decides on: Vikunja tasks
// and GitHub pull requests. It only reads (every request is a GET), so a
// worker holding these clients cannot change GitHub or Vikunja; writes
// belong to the outbox executors.
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/githubapp"
)

// MaxResponseBytes caps one response body.
const MaxResponseBytes = 8 << 20

// Providers.
const (
	ProviderVikunja = "vikunja"
	ProviderGitHub  = "github"
)

// Class is why a read failed.
type Class string

const (
	NotFound     Class = "not_found"
	Unauthorized Class = "unauthorized"
	RateLimited  Class = "rate_limited"
	Unavailable  Class = "unavailable"
	Invalid      Class = "invalid"
)

// Result labels the observer gets: a Class, or ResultOK.
const ResultOK = "ok"

// Error is a failed read.
type Error struct {
	Provider string
	Class    Class
	Status   int
	// Path is the route's path relative to BaseURL, without its query. Every
	// failure of a single GET carries it, including a limiter wait or request
	// build that fails before anything is sent. It is "" for errors raised
	// outside a GET: an invalid id before the route is chosen, or a list
	// over its page limit. It names the route a token was refused on, so the
	// missing permission can be told apart.
	Path string
	Err  error
}

func (e *Error) Error() string {
	msg := fmt.Sprintf("%s: %s", e.Provider, e.Class)
	if e.Status != 0 {
		msg += fmt.Sprintf(" (HTTP %d)", e.Status)
	}
	if e.Path != "" {
		msg += " on GET " + e.Path
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *Error) Unwrap() error { return e.Err }

// ClassOf is err's Class, Unavailable for an error from elsewhere.
func ClassOf(err error) Class {
	var e *Error
	if errors.As(err, &e) {
		return e.Class
	}
	return Unavailable
}

// Observer records one request: its provider, result and duration.
type Observer func(provider, result string, d time.Duration)

// Client is a bounded, authenticated JSON reader for one provider.
type Client struct {
	Provider string
	BaseURL  string
	// Authorization is the full header value ("Bearer <token>"); "" sends
	// none. Set this directly only for a token that never rotates
	// (tests); a production client sets TokenFile instead, which takes
	// precedence.
	Authorization string
	// TokenFile, when set, is read fresh for every request (a rotated
	// Secret applies without a restart) and sent as "Bearer <contents>".
	TokenFile string
	// Auth, when set, gives each request's Authorization header from its
	// path (a token minted for the path's repository) and takes precedence
	// over TokenFile.
	Auth    Authorizer
	Headers map[string]string
	HTTP    *http.Client
	// Limit bounds the requests in flight to this provider; nil is unbounded.
	Limit   chan struct{}
	Observe Observer
}

// Authorizer gives the Authorization header value of a GET of path. Its
// error is an *Error when it knows the failure's Class (a refused or rate
// limited credential), else the read is Unavailable.
type Authorizer interface {
	Authorization(ctx context.Context, path string) (string, error)
}

// authorization is the request's Authorization header value: Auth's when
// set, else TokenFile's current contents when set, else the static
// Authorization.
func (c *Client) authorization(ctx context.Context, path string) (string, error) {
	if c.Auth != nil {
		return c.Auth.Authorization(ctx, path)
	}
	if c.TokenFile == "" {
		return c.Authorization, nil
	}
	b, err := os.ReadFile(c.TokenFile)
	if err != nil {
		return "", fmt.Errorf("token: %w", err)
	}
	token := strings.TrimSpace(string(b))
	if token == "" {
		return "", fmt.Errorf("token: %s is empty", c.TokenFile)
	}
	return "Bearer " + token, nil
}

// NewLimit returns a limit of n requests in flight; nil when n <= 0.
func NewLimit(n int) chan struct{} {
	if n <= 0 {
		return nil
	}
	return make(chan struct{}, n)
}

// get reads path (relative to BaseURL, already escaped) with query into
// out. valid, when set, checks the decoded response (that it is the object
// asked for); its error is an invalid read, observed as such.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any, valid func() error) error {
	return c.getCapped(ctx, path, query, out, valid, MaxResponseBytes)
}

// getCapped is get with the body capped at limit bytes (at most
// MaxResponseBytes): a longer body is Invalid, read no further than the cap.
func (c *Client) getCapped(ctx context.Context, path string, query url.Values, out any, valid func() error, limit int) error {
	body, status, start, err := c.fetchWith(ctx, path, query, "application/json", limit, nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return c.fail(path, Invalid, status, err, time.Since(start))
	}
	if raw, ok := out.(*json.RawMessage); ok {
		// json.Unmarshal strips surrounding whitespace from RawMessage;
		// Kelos quotes the HTTP body byte-for-byte in task prompts.
		*raw = body
	}
	if valid != nil {
		if err := valid(); err != nil {
			return c.fail(path, Invalid, status, err, time.Since(start))
		}
	}
	c.observe(ResultOK, time.Since(start))
	return nil
}

// getHeader is get (no validation) that also returns the response's
// header name, "" when absent.
func (c *Client) getHeader(ctx context.Context, path string, query url.Values, out any, name string) (string, error) {
	var value string
	body, status, start, err := c.fetchWith(ctx, path, query, "application/json", MaxResponseBytes,
		func(resp *http.Response) { value = resp.Header.Get(name) })
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return "", c.fail(path, Invalid, status, err, time.Since(start))
	}
	c.observe(ResultOK, time.Since(start))
	return value, nil
}

// getRaw reads path's body as it is, capped at limit bytes (at most
// MaxResponseBytes), with the response's Content-Type.
func (c *Client) getRaw(ctx context.Context, path string, limit int) ([]byte, string, error) {
	var contentType string
	body, _, start, err := c.fetchWith(ctx, path, nil, "*/*", limit, func(resp *http.Response) {
		contentType = resp.Header.Get("Content-Type")
	})
	if err != nil {
		return nil, "", err
	}
	c.observe(ResultOK, time.Since(start))
	return body, contentType, nil
}

// fetchWith sends the GET and reads its 2xx body, capped at limit
// bytes, calling onOK (when set) with the response before the body is
// read; every failure is observed and returned as an *Error. It returns
// the status and when the request started, for the caller's own checks
// and observation.
func (c *Client) fetchWith(ctx context.Context, path string, query url.Values, accept string, limit int,
	onOK func(*http.Response)) ([]byte, int, time.Time, error) {
	limit = min(limit, MaxResponseBytes)
	resp, start, release, err := c.open(ctx, path, query, accept)
	if err != nil {
		return nil, 0, start, err
	}
	defer release()
	if onOK != nil {
		onOK(resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, resp.StatusCode, start, c.fail(path, Unavailable, resp.StatusCode, err, time.Since(start))
	}
	if len(body) > limit {
		return nil, resp.StatusCode, start, c.fail(path, Invalid, resp.StatusCode,
			overCap(limit), time.Since(start))
	}
	return body, resp.StatusCode, start, nil
}

// open sends the GET and returns its 2xx response, whose body the caller
// reads, and release, which closes it and frees the request's slot; every
// failure is observed and returned as an *Error (nothing to release).
func (c *Client) open(ctx context.Context, path string, query url.Values, accept string) (
	*http.Response, time.Time, func(), error) {
	start := time.Now()
	// Authorized before taking a slot: a read waiting on a token mint
	// holds no slot the reads of other repositories need.
	auth, err := c.authorization(ctx, path)
	if err != nil {
		return nil, start, nil, c.authFail(path, err, time.Since(start))
	}
	free := func() {}
	if c.Limit != nil {
		select {
		case c.Limit <- struct{}{}:
			free = func() { <-c.Limit }
		case <-ctx.Done():
			return nil, start, nil, c.fail(path, Unavailable, 0, ctx.Err(), 0)
		}
	}
	start = time.Now()
	resp, err := c.send(ctx, path, query, accept, auth)
	if err != nil {
		free()
		return nil, start, nil, c.fail(path, ClassOf(err), 0, errors.Unwrap(err), time.Since(start))
	}
	if class, failed := classify(resp); failed {
		io.Copy(io.Discard, io.LimitReader(resp.Body, MaxResponseBytes)) //nolint:errcheck // drained for reuse
		resp.Body.Close()
		free()
		return nil, start, nil, c.fail(path, class, resp.StatusCode, nil, time.Since(start))
	}
	return resp, start, func() { resp.Body.Close(); free() }, nil
}

// stream sends the GET and hands its 2xx body, unbuffered, and its
// Content-Type to read, which bounds what it reads itself. A failure to
// read the body is the read's (Unavailable); any other error of read is
// returned as it is, unobserved: it is the caller's, not the provider's.
func (c *Client) stream(ctx context.Context, path string, read func(body io.Reader, contentType string) error) error {
	resp, start, release, err := c.open(ctx, path, nil, "*/*")
	if err != nil {
		return err
	}
	defer release()
	body := &readErr{r: resp.Body}
	if err := read(body, resp.Header.Get("Content-Type")); err != nil {
		if body.err != nil {
			return c.fail(path, Unavailable, resp.StatusCode, body.err, time.Since(start))
		}
		return err
	}
	c.observe(ResultOK, time.Since(start))
	return nil
}

// readErr is a reader that keeps its first read error other than EOF.
type readErr struct {
	r   io.Reader
	err error
}

func (r *readErr) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && err != io.EOF && r.err == nil {
		r.err = err
	}
	return n, err
}

// ErrTooLarge matches (errors.Is) the Invalid error of a response body
// over its read cap, telling it from other Invalid failures.
var ErrTooLarge = errors.New("response over its byte cap")

// overCap is the cause of a body over a cap of that many bytes.
type overCap int

func (n overCap) Error() string { return fmt.Sprintf("response over %d bytes", int(n)) }

func (overCap) Is(target error) bool { return target == ErrTooLarge }

// send builds and sends the GET; its error is an *Error carrying the
// failure's Class and cause (not yet observed).
func (c *Client) send(ctx context.Context, path string, query url.Values, accept, auth string) (*http.Response, error) {
	u := c.BaseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, &Error{Class: Invalid, Err: err}
	}
	req.Header.Set("Accept", accept)
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// The error quotes the request URL, which holds no credential
		// (the token travels in a header).
		return nil, &Error{Class: Unavailable, Err: err}
	}
	return resp, nil
}

// classify maps a status to a failure class; failed is false for 2xx.
func classify(resp *http.Response) (Class, bool) {
	switch s := resp.StatusCode; {
	case s >= http.StatusOK && s < http.StatusMultipleChoices:
		return "", false
	case s == http.StatusNotFound || s == http.StatusGone:
		return NotFound, true
	case githubapp.RateLimited(resp):
		return RateLimited, true
	case s == http.StatusUnauthorized || s == http.StatusForbidden:
		return Unauthorized, true
	case s >= http.StatusInternalServerError:
		return Unavailable, true
	default:
		return Invalid, true
	}
}

// authFail is the failure of a request whose credential could not be
// had: the Authorizer's Class when it names one, else Unavailable.
func (c *Client) authFail(path string, err error, d time.Duration) error {
	var e *Error
	if errors.As(err, &e) {
		return c.fail(path, e.Class, 0, e.Err, d)
	}
	return c.fail(path, Unavailable, 0, err, d)
}

func (c *Client) fail(path string, class Class, status int, err error, d time.Duration) error {
	c.observe(string(class), d)
	return &Error{Provider: c.Provider, Class: class, Status: status, Path: path, Err: err}
}

func (c *Client) observe(result string, d time.Duration) {
	if c.Observe != nil {
		c.Observe(c.Provider, result, d)
	}
}
