package asklane

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

const (
	noticeAuthor = "gordon-bot"
	holdPrefix   = "ask-held/" + sessionName + "/" + askValue + "/"
)

func holdNotice(n, body string) store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: 2077, Source: store.SourceGordon, Kind: store.KindNotice,
		Author: noticeAuthor, Detail: HoldDetail, Ref: sessionName, Key: holdPrefix + n, Body: body}
}

func deliveredNotice() store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: 2077, Source: store.SourceGordon, Kind: store.KindNotice,
		Author: noticeAuthor, Detail: DeliveredDetail, Ref: sessionName, Key: holdPrefix + "delivered",
		Body: "The ask reached Session ask-gordon: it is no longer held."}
}

func expectNotices(t *testing.T, s *fakeStore, want ...store.TranscriptEntry) {
	t.Helper()
	if !reflect.DeepEqual(s.notices, want) {
		t.Errorf("notices %+v\nwant %+v", s.notices, want)
	}
}

// TestHoldNoticeOfASessionNotReady: an ask held back by its Session's
// state records the reason on its task, the Session's phase, pod and
// status message (Markdown-escaped) included, while the action's error
// stays what it was.
func TestHoldNoticeOfASessionNotReady(t *testing.T) {
	yes := true
	cases := map[string]struct {
		edit func(*kelos.Session)
		body string
	}{
		"pending with a message": {func(s *kelos.Session) {
			s.Status.Phase, s.Status.PodName = kelos.SessionPending, ""
			s.Status.Message = "pods \"ask-gordon-0\" is forbidden: cannot set *blockOwnerDeletion*."
		}, `The ask is held: Session ask-gordon is not ready (phase Pending, no pod). Session message: pods "ask-gordon-0" ` +
			`is forbidden: cannot set \*blockOwnerDeletion\*.`},
		"no phase": {func(s *kelos.Session) { s.Status.Phase = "" },
			"The ask is held: Session ask-gordon is not ready (phase none yet)."},
		"resuming": {func(s *kelos.Session) { *s = idleSession() },
			"The ask is held: Session ask-gordon is resuming after its idle suspension."},
		"suspended by spec": {func(s *kelos.Session) { *s = idleSession(); s.Spec.Suspend = &yes },
			"The ask is held: Session ask-gordon is suspended by its spec (the owner's switch; Gordon does not resume it)."},
		"failed": {func(s *kelos.Session) { s.Status.Phase, s.Status.Message = kelos.SessionFailed, "image pull failed" },
			"The ask is held: Session ask-gordon failed. Session message: image pull failed."},
		"failed without a message": {func(s *kelos.Session) { s.Status.Phase = kelos.SessionFailed },
			"The ask is held: Session ask-gordon failed."},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := readySession()
			c.edit(&s)
			h := newHarness(s, &fakeRuntime{})
			plain := newHarness(s, &fakeRuntime{})
			plain.ex.Store = &fakeStore{gordonIDs: plain.store.gordonIDs}
			err := h.ex.Execute(context.Background(), askAction(t))
			if want := plain.ex.Execute(context.Background(), askAction(t)); err == nil || err.Error() != want.Error() {
				t.Errorf("err %v, want %v", err, want)
			}
			expectNotices(t, h.store, holdNotice("1", c.body))
		})
	}
}

// TestHoldNoticeOfAMissingSession: a Session that does not exist is
// named, and the attempt still fails as before.
func TestHoldNoticeOfAMissingSession(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{})
	h.kelos.getErr = &kelos.Error{Op: "get-session", Status: http.StatusNotFound}
	err := h.ex.Execute(context.Background(), askAction(t))
	if err == nil || err.Error() != "session ask-gordon not found" || worker.IsPermanent(err) {
		t.Fatalf("err %v, want the Session not found, retried", err)
	}
	expectNotices(t, h.store, holdNotice("1", "The ask is held: Session ask-gordon does not exist."))
}

// TestHoldNoticeCutsALongSessionMessage: a status message longer than
// MaxSessionMessage runes is cut, with an ellipsis; one of exactly
// MaxSessionMessage runes is quoted whole.
func TestHoldNoticeCutsALongSessionMessage(t *testing.T) {
	for _, c := range []struct {
		name, message, quoted string
	}{
		{"over", strings.Repeat("é", MaxSessionMessage+1), strings.Repeat("é", MaxSessionMessage) + "…"},
		{"at", strings.Repeat("é", MaxSessionMessage), strings.Repeat("é", MaxSessionMessage)},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := readySession()
			s.Status.Phase, s.Status.Message = kelos.SessionPending, c.message
			h := newHarness(s, &fakeRuntime{})
			expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errNotReady, LimitSession)
			expectNotices(t, h.store, holdNotice("1", "The ask is held: Session ask-gordon is not ready (phase Pending). "+
				"Session message: "+c.quoted+"."))
		})
	}
}

// TestHoldNoticeOfABusySession: a Session busy with another turn holds
// the ask, without naming that turn (another task's request).
func TestHoldNoticeOfABusySession(t *testing.T) {
	rt := &fakeRuntime{journal: []event{{Type: evUserMessage, TurnID: "turn-1", RequestID: "gordon/9/x"}}}
	h := newHarness(readySession(), rt)
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)),
		reasonError{errBusy, "turn turn-1 (request gordon/9/x, waiting to start)"}, LimitSession)
	expectNotices(t, h.store, holdNotice("1", "The ask is held: Session ask-gordon is busy with another turn."))
}

// TestHoldNoticesOfAWaitRunOut: an attempt out of time before it could
// connect, lock the Session or read its journal names which.
func TestHoldNoticesOfAWaitRunOut(t *testing.T) {
	t.Run("connect", func(t *testing.T) {
		h := newHarness(readySession(), &fakeRuntime{})
		h.ex.Margin = time.Hour
		h.ex.Dial = func(ctx context.Context, _ string) (Stream, error) { return nil, ctx.Err() }
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		expectDeferred(t, h.ex.Execute(ctx, askAction(t)), errNoTime, "")
		expectNotices(t, h.store, holdNotice("1", "The ask is held: Gordon could not reach Session ask-gordon in time."))
	})
	t.Run("lock", func(t *testing.T) {
		h := newHarness(readySession(), &fakeRuntime{})
		h.store.lockWaits = true
		h.ex.MaxWait = time.Nanosecond
		expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errNoTime, "")
		expectNotices(t, h.store, holdNotice("1",
			"The ask is held: Gordon could not lock Session ask-gordon in time: another ask holds it."))
	})
	t.Run("journal", func(t *testing.T) {
		rt := &fakeRuntime{block: true, subscribeHoldsHistoryEnd: true}
		h := newHarness(readySession(), rt)
		h.ex.MaxWait = time.Nanosecond
		expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errNoReplay, "")
		expectNotices(t, h.store, holdNotice("1",
			"The ask is held: Gordon could not read Session ask-gordon's journal in time."))
	})
}

// TestHoldNoticeOncePerReasonChange: a retry held for the same reason
// records nothing more; a new reason, and an earlier one coming back,
// each record a notice.
func TestHoldNoticeOncePerReasonChange(t *testing.T) {
	h := newHarness(idleSession(), &fakeRuntime{})
	resuming := "The ask is held: Session ask-gordon is resuming after its idle suspension."
	pending := "The ask is held: Session ask-gordon is not ready (phase Pending, no pod)."
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errResuming, LimitSession)
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errResuming, LimitSession)
	h.kelos.session.Status.Phase = kelos.SessionPending
	h.kelos.session.Status.Conditions = nil
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errNotReady, LimitSession)
	h.kelos.session = idleSession()
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errResuming, LimitSession)
	expectNotices(t, h.store, holdNotice("1", resuming), holdNotice("2", pending), holdNotice("3", resuming))
}

// TestDeliveredNoticeEndsAHold: an ask that was held records, once it
// reaches its Session, that the hold is over; later holds of it (its
// Session lost while the turn runs) record nothing.
func TestDeliveredNoticeEndsAHold(t *testing.T) {
	notReady := readySession()
	notReady.Status.Phase = kelos.SessionPending
	rt := &fakeRuntime{block: true, onMessage: func(r request) []event {
		return []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: "turn-1", Timestamp: &at},
			{Type: evTurnStarted, TurnID: "turn-1"}}
	}}
	h := newHarness(notReady, rt)
	h.ex.MaxWait = time.Nanosecond
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errNotReady, LimitSession)
	h.kelos.session = readySession()
	if err := h.ex.Execute(context.Background(), askAction(t)); !errors.Is(err, errRunning) {
		t.Fatalf("err %v, want the turn still running", err)
	}
	h.kelos.session = notReady
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errNotReady, LimitSession)
	expectNotices(t, h.store, holdNotice("1", "The ask is held: Session ask-gordon is not ready (phase Pending)."),
		deliveredNotice())
}

// TestNoNoticesForAnAskNeverHeld: an ask delivered at once records its
// reply only.
func TestNoNoticesForAnAskNeverHeld(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	expectNotices(t, h.store)
}

// TestNoHoldNoticeForAGlobalChat: a chat has no task to tell; its error
// is unchanged.
func TestNoHoldNoticeForAGlobalChat(t *testing.T) {
	s := readySession()
	s.Status.Phase = kelos.SessionPending
	h := newHarness(s, &fakeRuntime{})
	expectDeferred(t, h.ex.Execute(context.Background(), chatAction(t)), errNotReady, LimitSession)
	expectNotices(t, h.store)
}

// TestHoldNoticeStoreFailures: a failed read or write of the notices
// keeps the ask deferred (no attempt counted) and adds what failed.
func TestHoldNoticeStoreFailures(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*fakeStore)
		want string
	}{
		"read":  {func(f *fakeStore) { f.lastErr = errDown }, "reading ask hold notices: down"},
		"write": {func(f *fakeStore) { f.noticeErr = errDown }, "recording ask hold notice: down"},
	} {
		t.Run(name, func(t *testing.T) {
			s := readySession()
			s.Status.Phase = kelos.SessionPending
			h := newHarness(s, &fakeRuntime{})
			c.edit(h.store)
			err := h.ex.Execute(context.Background(), askAction(t))
			if !errors.Is(err, errNotReady) || !errors.Is(err, errDown) || err.Error() != "deferred: session not ready\n"+c.want {
				t.Fatalf("err %q, want the deferral joined with %q", err, c.want)
			}
		})
	}
}

// TestDeliveredNoticeFailures: a failed read or write of the delivered
// notice fails the attempt (retried: the message is in the journal).
func TestDeliveredNoticeFailures(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*fakeStore)
		want string
	}{
		"read":  {func(f *fakeStore) { f.lastErr = errDown }, "reading ask hold notices: down"},
		"write": {func(f *fakeStore) { f.noticeErr = errDown }, "recording ask delivered notice: down"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(readySession(), &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
			h.store.notices = []store.TranscriptEntry{holdNotice("1", "held")}
			c.edit(h.store)
			err := h.ex.Execute(context.Background(), askAction(t))
			if err == nil || err.Error() != c.want || worker.IsPermanent(err) {
				t.Fatalf("err %v, want %q, retried", err, c.want)
			}
			expectEntries(t, h.store)
		})
	}
}
