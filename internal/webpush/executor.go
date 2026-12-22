package webpush

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// MaxUnconfirmedSends bounds the sends of a notification to one
// subscription whose outcome could not be recorded, as ntfy's
// (lifecycle.MaxUnconfirmedSends): a reservation without an outcome may
// be a send that arrived, and the owner must not be alerted twice.
const MaxUnconfirmedSends = 1

// OutcomeWriteAttempts bounds the tries at recording a send's outcome;
// the send itself is never repeated for it.
const OutcomeWriteAttempts = 3

// maxTitleRunes bounds the task title a message carries, far below
// MaxPayload.
const maxTitleRunes = 200

// Store is the web push's bookkeeping (store.Store's).
type Store interface {
	PushNote(ctx context.Context, id int64) (store.PushNote, error)
	PushSubscriptions(ctx context.Context) ([]store.PushSubscription, error)
	DropPushSubscription(ctx context.Context, id int64) error
	WebPushSends(ctx context.Context, note int64) ([]store.WebPushSend, error)
	ReserveWebPushSend(ctx context.Context, note, sub int64, attempt int) error
	SetWebPushOutcome(ctx context.Context, note, sub int64, attempt int, o store.WebPushOutcome) error
}

// Pusher sends one message to one subscription (Sender).
type Pusher interface {
	Send(ctx context.Context, sub Subscription, m Message) (Result, error)
}

// Executor performs web-push actions: it sends the target notification
// to each subscribed browser not sent it yet, unless the owner read it
// first or its task was deleted.
type Executor struct {
	Store Store
	// Pusher is nil while the worker has no VAPID key: every action then
	// fails, as a browser subscribed (the web app has the public key)
	// but the worker cannot send.
	Pusher Pusher
}

// errNotConfigured fails a web-push action on a worker without its key.
var errNotConfigured = errors.New("web push: the worker has no VAPID key (GORDON_WEB_PUSH_KEY_FILE)")

// sendState is one subscription's sends of a notification.
type sendState struct {
	delivered   bool
	unconfirmed int
	next        int
}

// done reports that nothing more is sent to the subscription.
func (s sendState) done() bool { return s.delivered || s.unconfirmed >= MaxUnconfirmedSends }

// Payload is what the service worker reads (web/public/sw.js): the
// notification's title and body, the page a click opens, and the tag
// under which a task's later notification replaces it.
type Payload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
}

// kindLabels are the notification kinds as the bell names them
// (web/src/lib/notifications.ts's KIND_LABELS).
var kindLabels = map[store.TaskStatus]string{
	store.StatusWaitingOnYou: "Waiting on you",
	store.StatusReadyToMerge: "Ready to merge",
}

// message is n's message: the kind and title as the desktop alert's
// (alertTitle), the project as its body, the task's page, and the task
// as tag and topic.
func message(n store.PushNote) (Message, error) {
	label, ok := kindLabels[n.Kind]
	if !ok {
		return Message{}, fmt.Errorf("notification %d: unknown kind %q", n.ID, n.Kind)
	}
	title := []rune(n.Title)
	if len(title) > maxTitleRunes {
		title = append(title[:maxTitleRunes-1], '…')
	}
	task := strconv.FormatInt(n.Task, 10)
	b, err := json.Marshal(Payload{Title: label + ": " + string(title), Body: n.Project, URL: "/tasks/" + task,
		Tag: "gordon-task-" + task})
	return Message{Payload: b, Topic: "task-" + task}, err
}

// Execute sends the target notification to every subscription it was
// not delivered to and that has no unconfirmed send; a failed send is
// recorded and makes the action retry, the others are not sent again.
func (e *Executor) Execute(ctx context.Context, a action.Action) error {
	note, ok := action.NotificationID(a.Target)
	if !ok {
		return outcome.Permanent(fmt.Errorf("web push: target %q is no notification", a.Target))
	}
	if e.Pusher == nil {
		return outcome.Permanent(errNotConfigured)
	}
	n, subs, states, err := e.read(ctx, note)
	if err != nil || n == nil {
		return err
	}
	m, err := message(*n)
	if err != nil {
		return outcome.Permanent(err)
	}
	var errs []error
	for _, sub := range subs {
		if st := states[sub.ID]; !st.done() {
			if err := e.sendOne(ctx, note, sub, st.next, m); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return sendsError(errs)
}

// sendsError is the action's error from its failed sends: Permanent when
// every one failed in a way a retry repeats (a subscription or message
// the sender refuses, a sender without its configuration), so the
// action is not retried for nothing.
func sendsError(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	for _, err := range errs {
		if !refused(err) {
			return errors.Join(errs...)
		}
	}
	return outcome.Permanent(errors.Join(errs...))
}

// refused reports a send the sender refused before making it, which
// fails the same way every time.
func refused(err error) bool {
	return errors.Is(err, ErrSubscription) || errors.Is(err, ErrPayloadTooLarge) || errors.Is(err, ErrConfig)
}

// Recover reports the action applied when nothing is left to send.
func (e *Executor) Recover(ctx context.Context, a action.Action) (bool, error) {
	note, ok := action.NotificationID(a.Target)
	if !ok {
		return false, outcome.Permanent(fmt.Errorf("web push: target %q is no notification", a.Target))
	}
	n, subs, states, err := e.read(ctx, note)
	if err != nil || n == nil {
		return err == nil, err
	}
	for _, sub := range subs {
		if !states[sub.ID].done() {
			return false, nil
		}
	}
	return true, nil
}

// read reads notification note, the subscriptions and their sends of
// it; a nil notification when there is nothing to send: it is gone,
// read, or its task deleted.
func (e *Executor) read(ctx context.Context, note int64) (*store.PushNote, []store.PushSubscription,
	map[int64]sendState, error) {
	n, err := e.Store.PushNote(ctx, note)
	if errors.Is(err, store.ErrNoNotification) || (err == nil && (n.Read || n.Deleted)) {
		return nil, nil, nil, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	subs, err := e.Store.PushSubscriptions(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	sends, err := e.Store.WebPushSends(ctx, note)
	if err != nil {
		return nil, nil, nil, err
	}
	states := map[int64]sendState{}
	for _, s := range sends {
		st := states[s.Subscription]
		st.delivered = st.delivered || s.Outcome == store.WebPushDelivered
		if s.Outcome == store.WebPushPending {
			st.unconfirmed++
		}
		st.next = max(st.next, s.Attempt)
		states[s.Subscription] = st
	}
	for _, sub := range subs {
		st := states[sub.ID]
		st.next++
		states[sub.ID] = st
	}
	return &n, subs, states, nil
}

// sendOne reserves attempt, sends m to sub, then records the outcome: a
// subscription its push service no longer knows is dropped. An outcome
// left unrecorded, or a request that got no answer once sent
// (ErrUnconfirmed, an ambiguous error), keeps the reservation pending,
// which stops every later send of the notification to sub.
func (e *Executor) sendOne(ctx context.Context, note int64, sub store.PushSubscription, attempt int, m Message) error {
	if err := e.Store.ReserveWebPushSend(ctx, note, sub.ID, attempt); err != nil {
		return err
	}
	res, err := e.Pusher.Send(ctx, Subscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}, m)
	switch {
	case errors.Is(err, ErrUnconfirmed):
		return outcome.Ambiguous(err)
	case err != nil:
		return e.failed(ctx, note, sub.ID, attempt, err)
	case res == Gone:
		return e.drop(ctx, note, sub.ID, attempt)
	}
	if err := e.recordOutcome(ctx, note, sub.ID, attempt, store.WebPushDelivered); err != nil {
		return fmt.Errorf("web push sent, delivery not recorded: %w", err)
	}
	return nil
}

// failed records a send that did not reach the push service, which a
// retry makes again; err is why.
func (e *Executor) failed(ctx context.Context, note, sub int64, attempt int, err error) error {
	if rerr := e.recordOutcome(ctx, note, sub, attempt, store.WebPushFailed); rerr != nil {
		return errors.Join(err, fmt.Errorf("web push failed, failure not recorded: %w", rerr))
	}
	return err
}

// drop forgets a subscription its push service answered is gone. The
// send is recorded failed first, so a drop that fails alone leaves no
// pending reservation behind: the retry sends again, hears gone again
// and drops it then. A failed record does not stop the drop: the
// subscription is still forgotten, which its pending reservation cannot
// outlive. When both fail, the reservation stays pending, so no retry
// sends this notification to sub again; the next notification's send
// hears gone and drops it.
func (e *Executor) drop(ctx context.Context, note, sub int64, attempt int) error {
	var errs []error
	if err := e.recordOutcome(ctx, note, sub, attempt, store.WebPushFailed); err != nil {
		errs = append(errs, fmt.Errorf("web push subscription gone, not recorded: %w", err))
	}
	if err := e.Store.DropPushSubscription(ctx, sub); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// recordOutcome records a send's outcome, up to OutcomeWriteAttempts
// times.
func (e *Executor) recordOutcome(ctx context.Context, note, sub int64, attempt int, o store.WebPushOutcome) error {
	var err error
	for range OutcomeWriteAttempts {
		if err = e.Store.SetWebPushOutcome(ctx, note, sub, attempt, o); err == nil {
			return nil
		}
	}
	return err
}
