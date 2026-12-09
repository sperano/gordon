// Package inject delivers an owner's queued messages into the run
// answering their task (nextgen Gordon M6.4): instead of waiting for the
// run to end and starting as the next turn, a follow-up queued behind a
// live run is handed to that run when its pod asks, through the agent
// listener, and the queued run is finished so it never starts.
package inject

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// Store is what a delivery reads and writes (internal/store).
type Store interface {
	TaskInbound(ctx context.Context, task int64, name string, inboxID int64) (store.LiveRun, []store.Waiting, error)
	DeliverMessages(ctx context.Context, live store.LiveRun, msgs []store.Waiting) error
	Deliveries(ctx context.Context, name string, inboxID, after int64) ([]store.InjectedMessage, error)
	WithAdmission(ctx context.Context, fn func(context.Context) error) error
}

// Tasks reads Kelos Tasks (kelos.Client).
type Tasks interface {
	Get(ctx context.Context, name string) (kelos.Task, json.RawMessage, error)
}

// Deliverer hands a live run the messages queued behind it.
type Deliverer struct {
	Store Store
	Kelos Tasks
}

// Messages delivers into run name's generation inboxID of Vikunja task
// task the follow-ups queued behind it that it can take, then answers
// every message delivered into it after delivery id after.
// store.ErrNotLiveRun when that run is not live.
//
// The cheap read comes first, without a lock: a run asking with nothing
// to take, which is most asks, never waits for the admission lock.
func (d *Deliverer) Messages(ctx context.Context, task int64, name string, inboxID, after int64) (
	[]store.InjectedMessage, error) {
	live, waiting, err := d.Store.TaskInbound(ctx, task, name, inboxID)
	if err != nil {
		return nil, err
	}
	if len(deliverable(live, waiting)) > 0 {
		err := d.Store.WithAdmission(ctx, func(ctx context.Context) error {
			return d.deliver(ctx, task, name, inboxID)
		})
		if err != nil {
			return nil, err
		}
	}
	return d.Store.Deliveries(ctx, name, inboxID, after)
}

// deliver reads again under the admission lock, so no submission is
// between its checks and its write, and delivers what is still
// deliverable: nothing when Kelos no longer runs the live run's Task
// (it would never read them), and of the queued runs, those before the
// first whose Task Kelos has (it started: so do the ones after it).
func (d *Deliverer) deliver(ctx context.Context, task int64, name string, inboxID int64) error {
	live, waiting, err := d.Store.TaskInbound(ctx, task, name, inboxID)
	if err != nil {
		return err
	}
	running, err := d.running(ctx, live.Name)
	if err != nil || !running {
		return err
	}
	var msgs []store.Waiting
	for _, w := range deliverable(live, waiting) {
		_, _, err := d.Kelos.Get(ctx, w.Name)
		if err == nil {
			break
		}
		if !kelos.IsNotFound(err) {
			return err
		}
		msgs = append(msgs, w)
	}
	return d.Store.DeliverMessages(ctx, live, msgs)
}

// running reports Kelos running Task name, not finished.
func (d *Deliverer) running(ctx context.Context, name string) (bool, error) {
	t, _, err := d.Kelos.Get(ctx, name)
	switch {
	case kelos.IsNotFound(err):
		return false, nil
	case err != nil:
		return false, err
	}
	return !t.Finished(), nil
}

// deliverable is the follow-ups queued behind live, in order, that live
// can take: each an owner's message the transcript holds, run with
// live's execution. It stops at the first run that is not one (a wake,
// a held implementation run, a follow-up for another profile or agent,
// a run already under way): taking messages past it would answer them
// before it. A submitting run whose submission dead-lettered never
// starts and is passed over, as it holds nothing back.
func deliverable(live store.LiveRun, waiting []store.Waiting) []store.Waiting {
	var out []store.Waiting
	for _, w := range waiting {
		if w.State == store.RunSubmitting && !w.Queued {
			continue
		}
		if w.State != store.RunSubmitting || !w.FollowUp || !w.Found || !sameExecution(live.Profile, w.Profile) {
			break
		}
		out = append(out, w)
	}
	return out
}

// sameExecution reports two runs' profiles running alike: the same
// agent, model, effort, image, credentials, ServiceAccount, Workspace,
// permissions and capabilities. Only the mode (an implementation's and
// its follow-up's differ) and the configuration version may differ.
func sameExecution(a, b profile.Resolved) bool {
	return reflect.DeepEqual(execution(a), execution(b))
}

// execution is p without what sameExecution ignores, empty collections
// as nil.
func execution(p profile.Resolved) profile.Resolved {
	p.Mode, p.ConfigVersion = "", ""
	if len(p.Capabilities) == 0 {
		p.Capabilities = nil
	}
	if len(p.ArchImages) == 0 {
		p.ArchImages = nil
	} else {
		p.ArchImages = maps.Clone(p.ArchImages)
	}
	return p
}
