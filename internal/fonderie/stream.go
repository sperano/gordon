package fonderie

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"
)

const (
	// MinBackoff is the wait before the first reconnection, and after a
	// connection that delivered a snapshot.
	MinBackoff = time.Second
	// MaxBackoff caps the wait, which doubles after each failed connection.
	MaxBackoff = 30 * time.Second
	// DefaultIdleTimeout ends a connection silent for that long: fonderie
	// sends a keepalive every 15 s, so a silent one is dead.
	DefaultIdleTimeout = 45 * time.Second
	snapshotEvent      = "snapshot"
	contentEventStream = "text/event-stream"
)

var (
	errStreamEnded = errors.New("fonderie: the event stream ended")
	errStreamIdle  = errors.New("fonderie: the event stream went silent")
	errEventLarge  = errors.New("fonderie: an event's data is over the size cap")
)

// Stream delivers every snapshot fonderie's event stream sends, reconnecting
// with backoff (MinBackoff doubling to MaxBackoff) until ctx ends, when the
// channel closes. onError, when not nil, is called with the cause of every
// failed or ended connection. An unusable BaseURL is the only error.
func (c *Client) Stream(ctx context.Context, onError func(error)) (<-chan Snapshot, error) {
	u, err := url.Parse(c.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("fonderie URL: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("fonderie URL %q: want http(s)://host", c.BaseURL)
	}
	out := make(chan Snapshot)
	go c.reconnect(ctx, out, onError)
	return out, nil
}

// reconnect runs connections one after the other until ctx ends.
func (c *Client) reconnect(ctx context.Context, out chan<- Snapshot, onError func(error)) {
	defer close(out)
	backoff := MinBackoff
	for {
		delivered, err := c.connect(ctx, out)
		if ctx.Err() != nil {
			return
		}
		if onError != nil {
			onError(err)
		}
		if delivered {
			backoff = MinBackoff
		}
		if c.sleep(ctx, backoff) != nil {
			return
		}
		backoff = min(2*backoff, MaxBackoff)
	}
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// connect reads one connection until it fails, reporting whether it
// delivered a snapshot; the error is never nil. The idle timeout covers the
// wait for the answer's headers too, so a fonderie that never answers is
// dropped like a silent one.
func (c *Client) connect(ctx context.Context, out chan<- Snapshot) (bool, error) {
	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := c.request(connCtx, http.MethodGet, eventsPath)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", contentEventStream)
	idle := newIdleTimer(c.afterFunc, c.idleTimeout(), cancel)
	defer idle.stop()
	delivered, err := c.exchange(ctx, req, idle.reset, out)
	if idle.fired() {
		return delivered, errStreamIdle
	}
	return delivered, err
}

// exchange sends the stream request and reads its events.
func (c *Client) exchange(ctx context.Context, req *http.Request, heard func(), out chan<- Snapshot) (bool, error) {
	client := c.StreamHTTP
	if client == nil {
		client = &http.Client{}
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("fonderie: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		return false, newError(resp.StatusCode, body)
	}
	heard()
	return readEvents(ctx, resp.Body, maxBody, heard, out)
}

func (c *Client) idleTimeout() time.Duration {
	if c.IdleTimeout > 0 {
		return c.IdleTimeout
	}
	return DefaultIdleTimeout
}

func (c *Client) afterFunc(d time.Duration, f func()) Timer {
	if c.AfterFunc != nil {
		return c.AfterFunc(d, f)
	}
	return time.AfterFunc(d, f)
}

// idleTimer cancels a connection that stays silent for its timeout.
type idleTimer struct {
	t       Timer
	d       time.Duration
	expired atomic.Bool
}

func newIdleTimer(after func(time.Duration, func()) Timer, d time.Duration, cancel context.CancelFunc) *idleTimer {
	it := &idleTimer{d: d}
	it.t = after(d, func() {
		it.expired.Store(true)
		cancel()
	})
	return it
}

func (it *idleTimer) reset()      { it.t.Reset(it.d) }
func (it *idleTimer) stop()       { it.t.Stop() }
func (it *idleTimer) fired() bool { return it.expired.Load() }

// readEvents parses server-sent events from r and sends each snapshot event
// on out, calling heard after every line. One line, and the data lines of
// one event together, are capped at limit bytes: past it the stream ends
// with an error, so a fonderie that never ends an event cannot grow it
// without bound. It returns whether it sent one, and why it stopped.
func readEvents(ctx context.Context, r io.Reader, limit int, heard func(), out chan<- Snapshot) (bool, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, limit)
	var event string
	var data [][]byte
	size := 0
	delivered := false
	for sc.Scan() {
		heard()
		line := sc.Bytes()
		if len(line) > 0 {
			n := len(data)
			event, data = parseField(line, event, data)
			if len(data) > n {
				size += len(data[n]) + min(n, 1) // the newline joining it
			}
			if size > limit {
				return delivered, errEventLarge
			}
			continue
		}
		if event == snapshotEvent && len(data) > 0 {
			snap, err := DecodeSnapshot(bytes.Join(data, []byte("\n")))
			if err != nil {
				return delivered, fmt.Errorf("fonderie event: %w", err)
			}
			select {
			case out <- snap:
				delivered = true
			case <-ctx.Done():
				return delivered, ctx.Err()
			}
		}
		event, data, size = "", nil, 0
	}
	if err := sc.Err(); err != nil {
		return delivered, fmt.Errorf("fonderie: reading the event stream: %w", err)
	}
	return delivered, errStreamEnded
}

// parseField applies one non-empty line of an event; comments and other
// fields change nothing.
func parseField(line []byte, event string, data [][]byte) (string, [][]byte) {
	name, value, _ := bytes.Cut(line, []byte(":"))
	value = bytes.TrimPrefix(value, []byte(" "))
	switch string(name) {
	case "event":
		return string(value), data
	case "data":
		return event, append(data, bytes.Clone(value))
	}
	return event, data
}
