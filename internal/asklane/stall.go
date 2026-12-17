package asklane

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// Stall notice bounds.
const (
	// DefaultStallAfter is how long an ask goes without a reply before
	// its task gets a notice saying so.
	DefaultStallAfter = 15 * time.Minute
	// StallLookback is how far back the pass looks: an ask queued longer
	// ago gets no notice, so the asks dead-lettered before the notice
	// existed do not each get one at once.
	StallLookback = 24 * time.Hour
	// MaxStallNoticesPerPass bounds the notices one pass records.
	MaxStallNoticesPerPass = 50
)

// StallDetail is a stall notice's transcript detail.
const StallDetail = "ask-stalled"

// StallStore reads the asks without a reply and records their notices.
type StallStore interface {
	StalledAsks(ctx context.Context, olderThan, lookback time.Duration, limit int) ([]store.StalledAsk, error)
	OldestOpenAsks(ctx context.Context) (map[string]time.Duration, error)
	// AddKeyedEntry records e unless its key is recorded already, and
	// reports whether it did.
	AddKeyedEntry(ctx context.Context, e store.TranscriptEntry) (bool, error)
}

// StallWatch is the reconcile pass that makes a stuck ask visible: it
// sets the gauge of the oldest ask still being tried, and records one
// notice on the task of each ask with no reply after After (still tried
// or dead-lettered), naming the reason of its last deferral or failure.
type StallWatch struct {
	Store StallStore
	// Author is the notice's author, Gordon's service user
	// (policy vikunja_service_user).
	Author string
	// After is the stall threshold (DefaultStallAfter when zero).
	After   time.Duration
	Now     func() time.Time
	Metrics *metrics.Metrics
	Log     *slog.Logger
}

// Once sets the gauge and records the notices due; one failing does not
// skip the other.
func (w *StallWatch) Once(ctx context.Context) error {
	ages, err := w.Store.OldestOpenAsks(ctx)
	if err == nil {
		w.Metrics.SetOldestAsks(ages)
	}
	return errors.Join(err, w.notify(ctx))
}

func (w *StallWatch) notify(ctx context.Context) error {
	asks, err := w.Store.StalledAsks(ctx, w.after(), StallLookback, MaxStallNoticesPerPass)
	if err != nil {
		return err
	}
	var errs []error
	for _, a := range asks {
		task, ok := askTask(a.Value)
		if !ok {
			errs = append(errs, fmt.Errorf("ask %q on session %s: no task in its value", a.Value, a.Session))
			continue
		}
		e := store.TranscriptEntry{TaskID: task, Source: store.SourceGordon, Kind: store.KindNotice,
			Author: w.Author, Detail: StallDetail, Key: store.AskStallKey(a.Session, a.Value),
			Body: StallNotice(a, w.now())}
		added, err := w.Store.AddKeyedEntry(ctx, e)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !added {
			// Another replica's pass recorded it meanwhile.
			continue
		}
		w.Metrics.AsksStalled.Inc()
		w.Log.Warn("ask without a reply", "task", task, "session", a.Session, "state", a.State,
			"attempts", a.Attempts, "queued", a.CreatedAt.UTC().Format(time.RFC3339), "reason", a.LastError)
	}
	return errors.Join(errs...)
}

// askTask is the task of an ask-session action value
// (<Gordon id>/<key>).
func askTask(value string) (int64, bool) {
	id, _, ok := strings.Cut(value, "/")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(id, 10, 64)
	return n, err == nil && n > 0
}

// StallNotice is the notice of ask a, at now: when it was sent, how
// long it has waited, whether Gordon still tries it, and why it waits.
func StallNotice(a store.StalledAsk, now time.Time) string {
	sent := a.CreatedAt.UTC().Format("2006-01-02 15:04 UTC")
	waited := int(now.Sub(a.CreatedAt) / time.Minute)
	var b strings.Builder
	if a.State == store.ActionFailed {
		fmt.Fprintf(&b, "No reply to the ask sent at %s: Gordon gave up on Session %s after %d failed attempts.",
			sent, a.Session, a.Attempts)
	} else {
		fmt.Fprintf(&b, "No reply yet to the ask sent at %s, after %d min: Gordon is still trying Session %s "+
			"(%d failed attempts so far).", sent, waited, a.Session, a.Attempts)
	}
	if a.LastError != "" {
		fmt.Fprintf(&b, " Last reason: %s.", strings.TrimSuffix(a.LastError, "."))
	}
	return notice.PlainText(b.String())
}

func (w *StallWatch) after() time.Duration {
	if w.After <= 0 {
		return DefaultStallAfter
	}
	return w.After
}

func (w *StallWatch) now() time.Time {
	if w.Now == nil {
		return time.Now()
	}
	return w.Now()
}
