package asklane

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// converse posts the message unless the runtime has it already, waits
// for its turn's end and records the reply. The lock covers the journal
// check and the send (a check-then-act), both bounded by the attempt's
// wait, which also bounds the wait for the lock: a wait that runs out
// before the lock is taken has posted nothing.
func (e *Executor) converse(ctx context.Context, target string, q ask, s kelos.Session) error {
	waitCtx, cancel := context.WithDeadline(ctx, e.waitUntil(ctx))
	defer cancel()
	stream, err := e.Dial(waitCtx, s.Status.PodName)
	if err != nil {
		return e.waitErr(waitCtx, fmt.Errorf("connecting to session %s: %w", q.session, err),
			held(errNoTime, "Gordon could not reach Session %s in time.", q.session))
	}
	defer stream.Close() //nolint:errcheck // the turn's outcome is read already
	rt := newRuntime(stream)
	locked := false
	var t *turn
	err = e.Store.WithTargetLock(waitCtx, target, func(context.Context) error {
		locked = true
		if err := e.stillCurrent(ctx, q, s); err != nil {
			return err
		}
		var err error
		if t, err = e.post(ctx, waitCtx, rt, q, s.Status.PodName); err != nil {
			return err
		}
		if err := e.noteDelivered(ctx, q); err != nil {
			return err
		}
		if err := e.recordOwner(ctx, q); err != nil {
			return err
		}
		if err := e.await(waitCtx, rt, t, q); err != nil {
			return err
		}
		return e.record(ctx, q, t)
	})
	if err != nil && !locked {
		err = e.waitErr(waitCtx, fmt.Errorf("locking session %s: %w", q.session, err),
			held(errNoTime, "Gordon could not lock Session %s in time: another ask holds it.", q.session))
		if waitCtx.Err() != nil {
			// Another ask held the Session for the whole wait: it is busy.
			return e.handOff(ctx, q, err)
		}
		return err
	}
	if t == nil {
		if errors.Is(err, errBusy) || errors.Is(err, errPlanHanded) {
			// The journal was read: another turn holds the ask back, or
			// its planning request went to a plan run instead.
			return err
		}
		// Out of time before the journal told where the ask stands.
		return e.waitErr(waitCtx, err,
			held(errNoReplay, "Gordon could not read Session %s's journal in time.", q.session))
	}
	return e.waitErr(waitCtx, err, rt.conv.waiting(t))
}

// post finds the message in the runtime's journal, or posts it when the
// Session (its pod pod) has no other turn under way or waiting, after
// its refresh command when it has one; a planning request only while it
// is pending and not handed off (planPostable), marked planning just
// before it is posted, or when found; an ask (not a chat) is marked
// delivered at the same points, so its token is accepted (markDelivered); one the Session is too busy for
// goes to a plan run when its project runs plans so (handOff). The pending
// check is a read before the post, not a lock across it: a request
// superseded in between is still sent, and its reply archived as
// superseded (store.Store.RecordPlanReply).
func (e *Executor) post(ctx, waitCtx context.Context, rt *runtime, q ask, pod string) (*turn, error) {
	if err := rt.replay(); err != nil {
		return nil, err
	}
	if t := rt.conv.byRequest(q.id); t != nil {
		if err := e.markDelivered(ctx, q); err != nil {
			return nil, err
		}
		return t, e.markPlanning(ctx, q)
	}
	if b := rt.conv.blocker(); b != nil {
		return nil, e.handOff(ctx, q, held(outcome.Deferred(reasonError{errBusy, b.describe()}, LimitSession,
			e.BusyDelay), "Session %s is busy with another turn.", q.session))
	}
	if err := e.refresh(ctx, waitCtx, q, pod); err != nil {
		return nil, err
	}
	if q.global {
		return rt.send(q.id, GlobalMessage(q.spec.Task, q.spec.Text))
	}
	if err := e.planPostable(ctx, q); err != nil {
		return nil, err
	}
	withToken := e.hasTurnToken(q)
	// Marked before the send: a request marked planning may be in the
	// journal, and is never handed to a plan run (handOff); an ask marked
	// delivered has its token accepted from the moment the Session may
	// read the message.
	if err := e.markPlanning(ctx, q); err != nil {
		return nil, err
	}
	if err := e.markDelivered(ctx, q); err != nil {
		return nil, err
	}
	return rt.send(q.id, Message(q.spec, q.spec.Task, q.request, withToken))
}

// await reads until t ends, interrupting it once it runs past its
// timeout, and saves the reply's draft as its text comes.
func (e *Executor) await(ctx context.Context, rt *runtime, t *turn, q ask) error {
	d := &drafter{e: e, q: q, t: t}
	d.save(ctx, true, nil)
	interrupted := false
	for !t.completed {
		if !interrupted && t.started && e.overdue(t, q.spec.TurnTimeoutSeconds) {
			if err := rt.interrupt(q.id + "/interrupt"); err != nil {
				return err
			}
			interrupted = true
		}
		ev, err := rt.next()
		if err != nil {
			return err
		}
		if ev.TurnID == t.id && !t.completed && (ev.Type == evDelta || ev.Type == evAssistant) {
			d.save(ctx, ev.Type == evAssistant, ev.Timestamp)
		}
	}
	return nil
}

// overdue reports a turn running past the ask's timeout.
func (e *Executor) overdue(t *turn, timeoutSeconds int) bool {
	return t.at != nil && timeoutSeconds > 0 &&
		e.now().Sub(*t.at) > time.Duration(timeoutSeconds)*time.Second
}

// waitErr defers an ask whose wait ran out, as reason (its turn still
// going, or no time left to connect; a held reason holds the deferral);
// any other error is returned as is.
func (e *Executor) waitErr(waitCtx context.Context, err, reason error) error {
	if waitCtx.Err() == nil {
		return err
	}
	if h, ok := reason.(heldError); ok {
		return heldError{err: outcome.Deferred(h.err, "", e.BusyDelay), notice: h.notice}
	}
	return outcome.Deferred(reason, "", e.BusyDelay)
}

// record appends the turn's reply to the task's transcript; a turn that
// said nothing gets a note with its end. A planning request's reply
// settles its request (store.Store.RecordPlanReply).
func (e *Executor) record(ctx context.Context, q ask, t *turn) error {
	detail, body := ReplyDetail, t.reply()
	if t.status != StatusCompleted {
		detail += " " + t.status
	}
	if body == "" {
		body = fmt.Sprintf("(no reply: the session's turn ended %s)", t.status)
	}
	entry := store.TranscriptEntry{TaskID: q.spec.Task, Key: q.key, Source: store.SourceGordon,
		Kind: store.KindAgentReply, Author: q.spec.Variant, Detail: detail, Ref: q.session, Body: body}
	if q.plan != "" {
		return e.Store.RecordPlanReply(ctx, entry, q.plan, t.status == StatusCompleted)
	}
	return e.Store.RecordAskReply(ctx, entry, answered(q))
}
