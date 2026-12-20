package asklane

import (
	"context"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// DefaultDraftInterval is the shortest time between two writes of an
// ask's draft while a text block streams: half the web event stream's
// read period (webapi.PollInterval, two seconds), so each read finds a
// text at most this old, at twice the writes a read could show.
const DefaultDraftInterval = time.Second

// drafter saves the draft of q's reply while its turn t streams: on
// each finished text block, and on a delta once DraftInterval passed
// since the last write, on the runtime's clock (the time it journaled
// the event; the executor's clock for an event without one). A text
// unchanged since the last write, or empty, is not written.
type drafter struct {
	e     *Executor
	q     ask
	t     *turn
	sent  string
	saved time.Time
}

// save writes the draft at event time at (nil: now); force skips the
// interval, which is checked before the text is joined. A failed write
// is logged and dropped: the draft is only shown while the turn runs,
// the reply is what is recorded, and the next block or delta writes it
// again.
func (d *drafter) save(ctx context.Context, force bool, at *time.Time) {
	now := d.e.now()
	if at != nil {
		now = *at
	}
	if !force && !d.saved.IsZero() && now.Sub(d.saved) < d.interval() {
		return
	}
	body := d.t.draft()
	if body == "" || body == d.sent {
		return
	}
	err := d.e.Store.SaveAskDraft(ctx, store.AskDraft{TaskID: d.q.spec.Task, Key: d.q.key,
		Author: d.q.spec.Variant, Body: body})
	if err != nil {
		d.e.log().Warn("ask draft not saved", "key", d.q.key, "error", err)
		return
	}
	d.sent, d.saved = body, now
}

// log is the executor's Log, or a logger that discards when it has none.
func (e *Executor) log() *slog.Logger {
	if e.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return e.Log
}

func (d *drafter) interval() time.Duration {
	if d.e.DraftInterval <= 0 {
		return DefaultDraftInterval
	}
	return d.e.DraftInterval
}
