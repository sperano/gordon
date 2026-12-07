// Package runstream follows Lucarne's per-run stream (its snapshot, then
// its server-sent events; Lucarne's contract/README.md, "HTTP API" and
// "SSE stream and replay") and writes it to the store as it flows, so a
// finished run stays readable after Kelos deletes its Task.
package runstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Lucarne's API (contract v1).
const (
	runsPath = "/api/v1/runs/"
	// codeRunNotFound is the error code of a run Lucarne does not know
	// (none, or its Task is gone).
	codeRunNotFound = "run_not_found"
	// maxSnapshotBytes bounds a snapshot read: Lucarne retains at most
	// maxRunBytes (32 MiB) of events, plus the run and its attempts.
	maxSnapshotBytes = 48 << 20
	// maxErrorBytes bounds an error answer read for its code.
	maxErrorBytes = 4 << 10
)

// ErrRunNotFound is a run Lucarne does not know (its Task is gone, or it
// never was), ErrStreamClosed a cursor Lucarne answered 204: at or after
// the run's end.
var (
	ErrRunNotFound  = errors.New("lucarne: run not found")
	ErrStreamClosed = errors.New("lucarne: stream closed")
)

// Client reads one cluster and namespace's runs from Lucarne's API.
type Client struct {
	// BaseURL is Lucarne's in-cluster address, without a trailing slash.
	BaseURL string
	// Cluster and Namespace are the run keys' first two parts.
	Cluster, Namespace string
	// HTTP sends the requests; it must not time a whole stream out.
	HTTP *http.Client
}

// Snapshot is a run's state and retained events, each kept as sent.
type Snapshot struct {
	Run      json.RawMessage   `json:"run"`
	Attempts []json.RawMessage `json:"attempts"`
	Events   []json.RawMessage `json:"events"`
	Stream   struct {
		Epoch         string `json:"epoch"`
		LastSeq       int64  `json:"lastSeq"`
		DroppedEvents int64  `json:"droppedEvents"`
	} `json:"stream"`
}

func (c *Client) runURL(uid string) string {
	return c.BaseURL + runsPath + url.PathEscape(c.Cluster) + "/" + url.PathEscape(c.Namespace) + "/" +
		url.PathEscape(uid)
}

// Snapshot reads a run's snapshot.
func (c *Client) Snapshot(ctx context.Context, uid string) (Snapshot, error) {
	resp, err := c.get(ctx, c.runURL(uid), nil)
	if err != nil {
		return Snapshot{}, err
	}
	defer resp.Body.Close()
	if err := answerError(resp); err != nil {
		return Snapshot{}, err
	}
	var s Snapshot
	body := io.LimitReader(resp.Body, maxSnapshotBytes+1)
	b, err := io.ReadAll(body)
	if err != nil {
		return Snapshot{}, fmt.Errorf("lucarne snapshot: %w", err)
	}
	if len(b) > maxSnapshotBytes {
		return Snapshot{}, fmt.Errorf("lucarne snapshot: larger than %d bytes", maxSnapshotBytes)
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return Snapshot{}, fmt.Errorf("lucarne snapshot: %w", err)
	}
	if s.Stream.Epoch == "" || len(s.Run) == 0 || string(s.Run) == "null" {
		return Snapshot{}, errors.New("lucarne snapshot: no epoch or run")
	}
	return s, nil
}

// Events opens a run's stream after the cursor (epoch and seq); the
// caller closes it.
func (c *Client) Events(ctx context.Context, uid, epoch string, seq int64) (io.ReadCloser, error) {
	cursor := epoch + ":" + strconv.FormatInt(seq, 10)
	resp, err := c.get(ctx, c.runURL(uid)+"/events?after="+url.QueryEscape(cursor),
		http.Header{"Accept": {"text/event-stream"}, "Last-Event-ID": {cursor}})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNoContent {
		resp.Body.Close()
		return nil, ErrStreamClosed
	}
	if err := answerError(resp); err != nil {
		resp.Body.Close()
		return nil, err
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		resp.Body.Close()
		return nil, fmt.Errorf("lucarne events: content type %q", ct)
	}
	return resp.Body, nil
}

func (c *Client) get(ctx context.Context, u string, h http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range h {
		req.Header[k] = v
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lucarne: %w", err)
	}
	return resp, nil
}

// answerError is nil for a 200, ErrRunNotFound for Lucarne's 404
// run_not_found, and an error naming the status and code otherwise.
func answerError(resp *http.Response) error {
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes))
	_ = json.Unmarshal(b, &e) // a body that is not Lucarne's error has no code
	if resp.StatusCode == http.StatusNotFound && e.Error.Code == codeRunNotFound {
		return ErrRunNotFound
	}
	return fmt.Errorf("lucarne: status %d %q", resp.StatusCode, e.Error.Code)
}
