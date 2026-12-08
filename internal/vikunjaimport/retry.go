package vikunjaimport

import (
	"context"
	"errors"
	"time"

	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// DefaultAttempts are the tries of one Vikunja read before its task is
// reported failed (a later run tries it again).
const DefaultAttempts = 5

// Retry is the import's policy for a Vikunja read that failed for a
// transient reason (unavailable, rate limited): the worker's backoff, at
// most Attempts tries. Sleep waits (a timer but in tests).
type Retry struct {
	Attempts int
	Backoff  worker.Backoff
	Sleep    func(ctx context.Context, d time.Duration) error
}

// transient reports a Vikunja read failure worth trying again; an error
// that is not a read's (the store's, behind a stream) is not.
func transient(err error) bool {
	var e *upstream.Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Class == upstream.Unavailable || e.Class == upstream.RateLimited
}

// do runs read until it succeeds, fails for good, or the tries run out.
func (r Retry) do(ctx context.Context, read func() error) error {
	attempts := max(r.Attempts, 1)
	var err error
	for n := 1; ; n++ {
		if err = read(); err == nil || !transient(err) || n >= attempts {
			return err
		}
		if err := r.sleep(ctx, r.Backoff.Delay(n)); err != nil {
			return err
		}
	}
}

func (r Retry) sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.Sleep != nil {
		return r.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
