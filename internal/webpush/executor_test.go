package webpush

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// fakeStore keeps the web push's bookkeeping as store.Store does.
type fakeStore struct {
	note    store.PushNote
	noteErr error
	subs    []store.PushSubscription
	sends   []store.WebPushSend
	// outcomeFails fails that many outcome writes, then succeeds.
	outcomeFails int
	readErr      error
	reserveErr   error
	// dropFails fails that many drops, then succeeds.
	dropFails int
	dropped   []int64
}

func (f *fakeStore) PushNote(_ context.Context, id int64) (store.PushNote, error) {
	if f.noteErr != nil {
		return store.PushNote{}, f.noteErr
	}
	if id != f.note.ID {
		return store.PushNote{}, store.ErrNoNotification
	}
	return f.note, nil
}

func (f *fakeStore) PushSubscriptions(context.Context) ([]store.PushSubscription, error) {
	return slices.Clone(f.subs), f.readErr
}

func (f *fakeStore) DropPushSubscription(_ context.Context, id int64) error {
	if f.dropFails > 0 {
		f.dropFails--
		return errors.New("database down")
	}
	f.dropped = append(f.dropped, id)
	f.subs = slices.DeleteFunc(f.subs, func(s store.PushSubscription) bool { return s.ID == id })
	f.sends = slices.DeleteFunc(f.sends, func(s store.WebPushSend) bool { return s.Subscription == id })
	return nil
}

func (f *fakeStore) WebPushSends(_ context.Context, note int64) ([]store.WebPushSend, error) {
	return slices.Clone(f.sends), nil
}

func (f *fakeStore) ReserveWebPushSend(_ context.Context, note, sub int64, attempt int) error {
	if f.reserveErr != nil {
		return f.reserveErr
	}
	for _, s := range f.sends {
		if s.Subscription == sub && s.Attempt == attempt {
			return errors.New("duplicate reservation")
		}
	}
	f.sends = append(f.sends, store.WebPushSend{Subscription: sub, Attempt: attempt, Outcome: store.WebPushPending})
	return nil
}

func (f *fakeStore) SetWebPushOutcome(_ context.Context, note, sub int64, attempt int, o store.WebPushOutcome) error {
	if f.outcomeFails > 0 {
		f.outcomeFails--
		return errors.New("database down")
	}
	for i, s := range f.sends {
		if s.Subscription == sub && s.Attempt == attempt {
			f.sends[i].Outcome = o
			return nil
		}
	}
	return store.ErrNoWebPushSend
}

// fakePusher answers each endpoint with its result or error, recording
// what it was sent.
type fakePusher struct {
	results map[string]Result
	errs    map[string]error
	sent    []string
	msgs    []Message
}

func (p *fakePusher) Send(_ context.Context, sub Subscription, m Message) (Result, error) {
	p.sent, p.msgs = append(p.sent, sub.Endpoint), append(p.msgs, m)
	if err := p.errs[sub.Endpoint]; err != nil {
		return 0, err
	}
	if r, ok := p.results[sub.Endpoint]; ok {
		return r, nil
	}
	return Delivered, nil
}

const (
	noteID = int64(42)
	phone  = "https://push.example/phone"
	laptop = "https://push.example/laptop"
)

func twoSubs() *fakeStore {
	return &fakeStore{
		note: store.PushNote{ID: noteID, Task: 7, Title: "Fix it", Project: "gordon", Kind: store.StatusWaitingOnYou},
		subs: []store.PushSubscription{{ID: 1, Endpoint: phone, P256dh: "p", Auth: "a"},
			{ID: 2, Endpoint: laptop, P256dh: "p", Auth: "a"}},
	}
}

var pushAction = action.WebPushNotification(noteID)

// sent is a send of a subscription's attempt with its outcome.
func sent(sub int64, attempt int, o store.WebPushOutcome) store.WebPushSend {
	return store.WebPushSend{Subscription: sub, Attempt: attempt, Outcome: o}
}

func TestExecuteSendsToEverySubscription(t *testing.T) {
	s, p := twoSubs(), &fakePusher{}
	if err := (&Executor{Store: s, Pusher: p}).Execute(context.Background(), pushAction); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.sent, []string{phone, laptop}) {
		t.Fatalf("sent to %v, want both", p.sent)
	}
	want := []store.WebPushSend{sent(1, 1, store.WebPushDelivered), sent(2, 1, store.WebPushDelivered)}
	if !slices.Equal(s.sends, want) {
		t.Fatalf("sends = %+v, want %+v", s.sends, want)
	}
	var got Payload
	if err := json.Unmarshal(p.msgs[0].Payload, &got); err != nil {
		t.Fatal(err)
	}
	wantPayload := Payload{Title: "Waiting on you: Fix it", Body: "gordon", URL: "/tasks/7", Tag: "gordon-task-7"}
	if got != wantPayload || p.msgs[0].Topic != "task-7" {
		t.Fatalf("message = %+v topic %q, want %+v topic task-7", got, p.msgs[0].Topic, wantPayload)
	}
}

// TestExecuteSkipsTheDeliveredAndTheUnconfirmed: a subscription with a
// delivered send, or a send whose outcome is unknown, gets none; one
// whose sends failed gets the next attempt.
func TestExecuteSkipsTheDeliveredAndTheUnconfirmed(t *testing.T) {
	s, p := twoSubs(), &fakePusher{}
	s.subs = append(s.subs, store.PushSubscription{ID: 3, Endpoint: "https://push.example/tablet"})
	s.sends = []store.WebPushSend{sent(1, 1, store.WebPushFailed), sent(1, 2, store.WebPushDelivered),
		sent(2, 1, store.WebPushPending), sent(3, 1, store.WebPushFailed), sent(3, 2, store.WebPushFailed)}
	if err := (&Executor{Store: s, Pusher: p}).Execute(context.Background(), pushAction); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.sent, []string{"https://push.example/tablet"}) {
		t.Fatalf("sent to %v, want the tablet alone", p.sent)
	}
	if last := s.sends[len(s.sends)-1]; last != sent(3, 3, store.WebPushDelivered) {
		t.Fatalf("last send = %+v, want attempt 3 delivered", last)
	}
}

func TestExecuteSendsNothingForANotificationNotWorthIt(t *testing.T) {
	for name, edit := range map[string]func(*fakeStore){
		"read":         func(s *fakeStore) { s.note.Read = true },
		"task deleted": func(s *fakeStore) { s.note.Deleted = true },
		"gone":         func(s *fakeStore) { s.note.ID = noteID + 1 },
	} {
		s, p := twoSubs(), &fakePusher{}
		edit(s)
		ex := &Executor{Store: s, Pusher: p}
		if err := ex.Execute(context.Background(), pushAction); err != nil || len(p.sent) != 0 {
			t.Errorf("%s: Execute = %v after sending to %v, want nil and nothing sent", name, err, p.sent)
		}
		if applied, err := ex.Recover(context.Background(), pushAction); err != nil || !applied {
			t.Errorf("%s: Recover = %v, %v; want applied", name, applied, err)
		}
	}
}

// TestExecuteDropsAGoneSubscription: the push service no longer knows
// it; the others are still sent to.
func TestExecuteDropsAGoneSubscription(t *testing.T) {
	s, p := twoSubs(), &fakePusher{results: map[string]Result{phone: Gone}}
	if err := (&Executor{Store: s, Pusher: p}).Execute(context.Background(), pushAction); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.dropped, []int64{1}) || len(s.subs) != 1 || s.subs[0].ID != 2 {
		t.Fatalf("dropped %v, left %+v; want 1 dropped", s.dropped, s.subs)
	}
	if want := []store.WebPushSend{sent(2, 1, store.WebPushDelivered)}; !slices.Equal(s.sends, want) {
		t.Fatalf("sends = %+v, want %+v", s.sends, want)
	}
}

// TestExecuteRetriesTheDropOfAGoneSubscription: a drop that fails
// leaves the send recorded failed, not pending, so the retry sends
// again, hears gone again and drops it.
func TestExecuteRetriesTheDropOfAGoneSubscription(t *testing.T) {
	s, p := twoSubs(), &fakePusher{results: map[string]Result{phone: Gone}}
	s.subs = s.subs[:1]
	s.dropFails = 1
	ex := &Executor{Store: s, Pusher: p}
	if err := ex.Execute(context.Background(), pushAction); err == nil || err.Error() != "database down" {
		t.Fatalf("Execute = %v, want the drop's error", err)
	}
	if want := []store.WebPushSend{sent(1, 1, store.WebPushFailed)}; !slices.Equal(s.sends, want) {
		t.Fatalf("sends = %+v, want %+v", s.sends, want)
	}
	if err := ex.Execute(context.Background(), pushAction); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.sent, []string{phone, phone}) || !slices.Equal(s.dropped, []int64{1}) || len(s.subs) != 0 {
		t.Fatalf("sent %v, dropped %v, left %+v; want two sends and 1 dropped", p.sent, s.dropped, s.subs)
	}
}

// TestExecuteDropsAGoneSubscriptionWhoseFailureIsNotRecorded: the
// outcome writes all fail, yet the subscription is still dropped, and
// the action reports the unrecorded outcome.
func TestExecuteDropsAGoneSubscriptionWhoseFailureIsNotRecorded(t *testing.T) {
	s, p := twoSubs(), &fakePusher{results: map[string]Result{phone: Gone}}
	s.subs = s.subs[:1]
	s.outcomeFails = OutcomeWriteAttempts
	err := (&Executor{Store: s, Pusher: p}).Execute(context.Background(), pushAction)
	if want := "web push subscription gone, not recorded: database down"; err == nil || err.Error() != want {
		t.Fatalf("Execute = %v, want %q", err, want)
	}
	if !slices.Equal(s.dropped, []int64{1}) || len(s.subs) != 0 || len(s.sends) != 0 {
		t.Fatalf("dropped %v, left %+v and sends %+v; want 1 dropped", s.dropped, s.subs, s.sends)
	}
}

// TestExecuteReportsBothErrorsOfAGoneSubscription: neither the record
// nor the drop is written, and both errors are returned.
func TestExecuteReportsBothErrorsOfAGoneSubscription(t *testing.T) {
	s, p := twoSubs(), &fakePusher{results: map[string]Result{phone: Gone}}
	s.subs = s.subs[:1]
	s.outcomeFails = OutcomeWriteAttempts
	s.dropFails = 1
	err := (&Executor{Store: s, Pusher: p}).Execute(context.Background(), pushAction)
	if want := "web push subscription gone, not recorded: database down\ndatabase down"; err == nil || err.Error() != want {
		t.Fatalf("Execute = %v, want %q", err, want)
	}
	if len(s.dropped) != 0 || !slices.Equal(s.sends, []store.WebPushSend{sent(1, 1, store.WebPushPending)}) {
		t.Fatalf("dropped %v, sends %+v; want none dropped and the send pending", s.dropped, s.sends)
	}
}

// TestExecuteNeverResendsAnUnconfirmedSend: a request that got no answer
// once sent may have been delivered: it stays pending, the action is
// ambiguous, and recovery finds nothing left to send.
func TestExecuteNeverResendsAnUnconfirmedSend(t *testing.T) {
	s, p := twoSubs(), &fakePusher{errs: map[string]error{phone: ErrUnconfirmed}}
	ex := &Executor{Store: s, Pusher: p}
	err := ex.Execute(context.Background(), pushAction)
	if !outcome.IsAmbiguous(err) || !errors.Is(err, ErrUnconfirmed) || outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want ambiguous ErrUnconfirmed", err)
	}
	want := []store.WebPushSend{sent(1, 1, store.WebPushPending), sent(2, 1, store.WebPushDelivered)}
	if !slices.Equal(s.sends, want) {
		t.Fatalf("sends = %+v, want %+v", s.sends, want)
	}
	if applied, err := ex.Recover(context.Background(), pushAction); err != nil || !applied {
		t.Fatalf("Recover = %v, %v; want applied", applied, err)
	}
}

// TestExecuteSendsNothingUnreserved: a reservation that fails stops its
// send; the error makes the action retry.
func TestExecuteSendsNothingUnreserved(t *testing.T) {
	s, p := twoSubs(), &fakePusher{}
	s.reserveErr = errors.New("database down")
	err := (&Executor{Store: s, Pusher: p}).Execute(context.Background(), pushAction)
	if err == nil || err.Error() != "database down\ndatabase down" || outcome.IsPermanent(err) {
		t.Fatalf("Execute = %q, want the retryable reservation errors", err)
	}
	if len(p.sent) != 0 || len(s.sends) != 0 {
		t.Fatalf("sent to %v with sends %+v, want nothing", p.sent, s.sends)
	}
}

// TestExecuteFailsPermanentlyWhenEverySendIsRefused: refusals a retry
// repeats fail the action for good; one transient failure among them
// keeps it retried.
func TestExecuteFailsPermanentlyWhenEverySendIsRefused(t *testing.T) {
	refusals := map[string]error{phone: ErrSubscription, laptop: ErrPayloadTooLarge}
	err := (&Executor{Store: twoSubs(), Pusher: &fakePusher{errs: refusals}}).Execute(context.Background(), pushAction)
	if !outcome.IsPermanent(err) || !errors.Is(err, ErrSubscription) || !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("Execute = %v, want permanent", err)
	}
	err = (&Executor{Store: twoSubs(), Pusher: &fakePusher{errs: map[string]error{phone: ErrConfig}}}).
		Execute(context.Background(), pushAction)
	if !outcome.IsPermanent(err) || !errors.Is(err, ErrConfig) {
		t.Fatalf("Execute = %v, want permanent ErrConfig", err)
	}
	mixed := map[string]error{phone: ErrSubscription, laptop: errors.New("web push: HTTP 503")}
	err = (&Executor{Store: twoSubs(), Pusher: &fakePusher{errs: mixed}}).Execute(context.Background(), pushAction)
	if err == nil || outcome.IsPermanent(err) || err.Error() != ErrSubscription.Error()+"\nweb push: HTTP 503" {
		t.Fatalf("Execute = %v, want the retryable pair", err)
	}
}

// TestExecuteRetriesAFailedSendAlone: the failure is recorded and
// returned (a retry), and the retry sends only to the one that failed.
func TestExecuteRetriesAFailedSendAlone(t *testing.T) {
	s, p := twoSubs(), &fakePusher{errs: map[string]error{laptop: errors.New("web push: HTTP 503")}}
	ex := &Executor{Store: s, Pusher: p}
	err := ex.Execute(context.Background(), pushAction)
	if err == nil || err.Error() != "web push: HTTP 503" || outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want the retryable HTTP 503", err)
	}
	want := []store.WebPushSend{sent(1, 1, store.WebPushDelivered), sent(2, 1, store.WebPushFailed)}
	if !slices.Equal(s.sends, want) {
		t.Fatalf("sends = %+v, want %+v", s.sends, want)
	}
	if applied, err := ex.Recover(context.Background(), pushAction); err != nil || applied {
		t.Fatalf("Recover = %v, %v; want not applied", applied, err)
	}
	p.errs, p.sent = nil, nil
	if err := ex.Execute(context.Background(), pushAction); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.sent, []string{laptop}) {
		t.Fatalf("retry sent to %v, want the laptop alone", p.sent)
	}
	if applied, err := ex.Recover(context.Background(), pushAction); err != nil || !applied {
		t.Fatalf("Recover after the retry = %v, %v; want applied", applied, err)
	}
}

// TestExecuteLeavesAnUnrecordedDeliveryPending: the outcome writes all
// fail, so the reservation stays pending and no later attempt sends to
// that subscription again.
func TestExecuteLeavesAnUnrecordedDeliveryPending(t *testing.T) {
	s, p := twoSubs(), &fakePusher{}
	s.subs = s.subs[:1]
	s.outcomeFails = OutcomeWriteAttempts
	ex := &Executor{Store: s, Pusher: p}
	err := ex.Execute(context.Background(), pushAction)
	if err == nil || !strings.HasPrefix(err.Error(), "web push sent, delivery not recorded: ") {
		t.Fatalf("Execute = %v", err)
	}
	if want := []store.WebPushSend{sent(1, 1, store.WebPushPending)}; !slices.Equal(s.sends, want) {
		t.Fatalf("sends = %+v, want %+v", s.sends, want)
	}
	if err := ex.Execute(context.Background(), pushAction); err != nil || len(p.sent) != 1 {
		t.Fatalf("second Execute = %v after %d sends, want nil after 1", err, len(p.sent))
	}
}

func TestExecuteRecordsAnOutcomeAfterAFailedWrite(t *testing.T) {
	s, p := twoSubs(), &fakePusher{}
	s.subs = s.subs[:1]
	s.outcomeFails = OutcomeWriteAttempts - 1
	if err := (&Executor{Store: s, Pusher: p}).Execute(context.Background(), pushAction); err != nil {
		t.Fatal(err)
	}
	if want := []store.WebPushSend{sent(1, 1, store.WebPushDelivered)}; !slices.Equal(s.sends, want) {
		t.Fatalf("sends = %+v, want %+v", s.sends, want)
	}
}

func TestExecuteReportsAnUnrecordedFailure(t *testing.T) {
	s := twoSubs()
	s.subs = s.subs[:1]
	s.outcomeFails = OutcomeWriteAttempts
	p := &fakePusher{errs: map[string]error{phone: errors.New("web push: HTTP 500")}}
	err := (&Executor{Store: s, Pusher: p}).Execute(context.Background(), pushAction)
	if err == nil || !strings.Contains(err.Error(), "web push: HTTP 500") ||
		!strings.Contains(err.Error(), "web push failed, failure not recorded: database down") {
		t.Fatalf("Execute = %v", err)
	}
}

func TestExecuteFailsPermanently(t *testing.T) {
	unknown := twoSubs()
	unknown.note.Kind = store.StatusRunning
	for name, tc := range map[string]struct {
		ex   *Executor
		a    action.Action
		want string
	}{
		"no key":       {&Executor{Store: twoSubs()}, pushAction, errNotConfigured.Error()},
		"bad target":   {&Executor{Store: twoSubs(), Pusher: &fakePusher{}}, action.New(action.WebPush, "gordon/notification/x", ""), `web push: target "gordon/notification/x" is no notification`},
		"unknown kind": {&Executor{Store: unknown, Pusher: &fakePusher{}}, pushAction, `notification 42: unknown kind "running"`},
	} {
		err := tc.ex.Execute(context.Background(), tc.a)
		if !outcome.IsPermanent(err) || !strings.HasSuffix(err.Error(), tc.want) {
			t.Errorf("%s: Execute = %v, want permanent %q", name, err, tc.want)
		}
	}
}

func TestExecuteReturnsAReadError(t *testing.T) {
	s := twoSubs()
	s.noteErr = errors.New("database down")
	err := (&Executor{Store: s, Pusher: &fakePusher{}}).Execute(context.Background(), pushAction)
	if err == nil || err.Error() != "database down" || outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want the retryable read error", err)
	}
	s = twoSubs()
	s.readErr = errors.New("database down")
	if applied, err := (&Executor{Store: s}).Recover(context.Background(), pushAction); err == nil || applied {
		t.Fatalf("Recover = %v, %v; want the read error", applied, err)
	}
}

func TestMessageTruncatesALongTitle(t *testing.T) {
	n := twoSubs().note
	n.Kind = store.StatusReadyToMerge
	n.Title = strings.Repeat("é", maxTitleRunes+1)
	m, err := message(n)
	if err != nil {
		t.Fatal(err)
	}
	var got Payload
	if err := json.Unmarshal(m.Payload, &got); err != nil {
		t.Fatal(err)
	}
	if want := "Ready to merge: " + strings.Repeat("é", maxTitleRunes-1) + "…"; got.Title != want {
		t.Fatalf("title = %q, want %q", got.Title, want)
	}
	n.Title = strings.Repeat("é", maxTitleRunes)
	if m, _ = message(n); !strings.Contains(string(m.Payload), strings.Repeat("é", maxTitleRunes)+`"`) {
		t.Fatalf("a title of maxTitleRunes was cut: %s", m.Payload)
	}
}
