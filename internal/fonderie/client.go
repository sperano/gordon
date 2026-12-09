package fonderie

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// RequestTimeout bounds every call but the event stream.
	RequestTimeout = 10 * time.Second
	// ActorHeader names who cancels a build; fonderie records it as
	// cancelledBy.
	ActorHeader = "X-Fonderie-Actor"
	// maxBody caps an answer, or one event, read into memory.
	maxBody     = 8 << 20
	queuesPath  = "/api/v1/queues"
	eventsPath  = "/api/v1/events"
	buildsPath  = "/api/v1/builds/"
	contentJSON = "application/json"
)

// ErrUnavailable is every failure to get an answer of fonderie's API
// that a caller may act on: unreachable, the token refused (401) or
// unreadable, a 5xx, an unexpected status, a malformed answer. Errors
// wrap it with their cause, which names fonderie's URL or the token
// file: log them, show only ErrUnavailable.
var ErrUnavailable = errors.New("fonderie unavailable")

// Client calls fonderie's API with its bearer token.
type Client struct {
	BaseURL string // fonderie's root, without /api/v1
	// Token returns the bearer token; it is read on every call, so that a
	// rotated token file is picked up.
	Token func() (string, error)
	// HTTP serves the calls but the stream; nil uses a client with a
	// RequestTimeout timeout.
	HTTP *http.Client
	// StreamHTTP serves the event stream, which must have no overall
	// timeout; nil uses a client without one.
	StreamHTTP *http.Client
	// Sleep waits d or until ctx ends, between stream reconnections; nil
	// uses a timer. Tests drive the backoff through it.
	Sleep func(ctx context.Context, d time.Duration) error
	// AfterFunc starts a stream connection's idle timer; nil uses
	// time.AfterFunc. Tests fire it themselves.
	AfterFunc func(d time.Duration, f func()) Timer
	// IdleTimeout ends a stream connection silent for that long; zero means
	// DefaultIdleTimeout.
	IdleTimeout time.Duration
}

// Timer is the part of *time.Timer an idle timer uses.
type Timer interface {
	Reset(d time.Duration) bool
	Stop() bool
}

// Error is an answer of fonderie other than 2xx: its status, its error
// field (empty when the body has none) and its body as sent.
type Error struct {
	Status  int
	Message string
	Body    []byte
}

func (e *Error) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("fonderie: %d %s", e.Status, http.StatusText(e.Status))
	}
	return fmt.Sprintf("fonderie: %d %s", e.Status, e.Message)
}

// errEmptyToken refuses an empty token file rather than sending no token.
var errEmptyToken = errors.New("fonderie token file is empty")

// TokenFile returns a Token that reads path, trimmed, on every call.
func TokenFile(path string) func() (string, error) {
	return func() (string, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("fonderie token: %w", err)
		}
		token := strings.TrimSpace(string(data))
		if token == "" {
			return "", errEmptyToken
		}
		return token, nil
	}
}

// Snapshot reads every queue and builder. Its errors wrap ErrUnavailable.
func (c *Client) Snapshot(ctx context.Context) (Snapshot, error) {
	status, body, err := c.call(ctx, http.MethodGet, queuesPath, nil)
	if err != nil {
		return Snapshot{}, unavailable(err)
	}
	if status != http.StatusOK {
		return Snapshot{}, unavailable(newError(status, body))
	}
	snap, err := DecodeSnapshot(body)
	if err != nil {
		return Snapshot{}, unavailable(fmt.Errorf("fonderie snapshot: %w", err))
	}
	return snap, nil
}

// unavailable wraps err in ErrUnavailable.
func unavailable(err error) error {
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}

// call sends one request and returns the answer's status and body; err
// only when there is no answer.
func (c *Client) call(ctx context.Context, method, path string, header http.Header) (int, []byte, error) {
	req, err := c.request(ctx, method, path)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: RequestTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("fonderie: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return 0, nil, fmt.Errorf("fonderie: reading the answer: %w", err)
	}
	return resp.StatusCode, body, nil
}

// request builds an authenticated request to path.
func (c *Client) request(ctx context.Context, method, path string) (*http.Request, error) {
	token, err := c.Token()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.BaseURL, "/")+path, nil)
	if err != nil {
		return nil, fmt.Errorf("fonderie: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", contentJSON)
	return req, nil
}

// newError reads fonderie's error field from a refusal's body.
func newError(status int, body []byte) *Error {
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &e) // a body without one leaves the message empty
	return &Error{Status: status, Message: e.Error, Body: body}
}
