package asklane

import (
	"context"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// DefaultDraftInterval is the shortest time between two writes of an
// ask's draft while a text block streams: the web's event stream reads
// it every two seconds (webapi.PollInterval), so a write a delta makes
// sooner would only be overwritten unread.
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
// interval. A failed write is
// dropped: the draft is only shown while the turn runs, the reply is
// what is recorded, and the next block or delta writes it again.
func (d *drafter) save(ctx context.Context, force bool, at *time.Time) {
	body := d.t.draft()
	if body == "" || body == d.sent {
		return
	}
	now := d.e.now()
	if at != nil {
		now = *at
	}
	if !force && !d.saved.IsZero() && now.Sub(d.saved) < d.interval() {
		return
	}
	err := d.e.Store.SaveAskDraft(ctx, store.AskDraft{TaskID: d.q.spec.Task, Key: d.q.key,
		Author: d.q.spec.Variant, Body: body})
	if err != nil {
		return
	}
	d.sent, d.saved = body, now
}

func (d *drafter) interval() time.Duration {
	if d.e.DraftInterval <= 0 {
		return DefaultDraftInterval
	}
	return d.e.DraftInterval
}
