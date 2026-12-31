package asklane

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

const (
	sessionName = "ask-gordon"
	podName     = "ask-gordon-0"
	askValue    = "2077/k1"
	requestID   = "gordon/" + askValue
	replyKey    = "ask/" + sessionName + "/" + askValue
	busyDelay   = 7 * time.Second
)

var spec = route.AskSpec{Task: 2077, Project: "gordon", Title: "Fix it", Text: "/clear why?", Variant: "claude-opus",
	TurnTimeoutSeconds: 600}

func askAction(t *testing.T) action.Action {
	t.Helper()
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	a := action.New(action.AskSession, action.KelosSession(route.KelosNamespace, sessionName), askValue)
	a.Detail = string(raw)
	return a
}

func readySession() kelos.Session {
	var s kelos.Session
	s.Metadata.Name, s.Metadata.ResourceVersion = sessionName, "1"
	s.Status.Phase, s.Status.PodName = kelos.SessionReady, podName
	return s
}

func idleSession() kelos.Session {
	var s kelos.Session
	s.Metadata.Name = sessionName
	s.Status.Phase = kelos.SessionSuspended
	s.Status.Conditions = []kelos.Condition{{Type: "Ready", Status: "False", Reason: "IdlePolicyTriggered"}}
	return s
}

type harness struct {
	ex     *Executor
	kelos  *fakeKelos
	store  *fakeStore
	rt     *fakeRuntime
	dialed []string
}

func newHarness(s kelos.Session, rt *fakeRuntime) *harness {
	h := &harness{kelos: &fakeKelos{session: s}, store: &fakeStore{rows: map[int64]bool{2077: true}}, rt: rt}
	h.ex = &Executor{Kelos: h.kelos, Store: h.store, BusyDelay: busyDelay, Author: noticeAuthor,
		Now: func() time.Time { return at }, NewID: func() string { return "resume-1" },
		Dial: func(ctx context.Context, pod string) (Stream, error) {
			h.dialed = append(h.dialed, pod)
			rt.ctx = ctx
			return rt, nil
		}}
	return h
}

// answer is a turn that runs and completes with two text blocks.
func answer(turn string, status string) func(request) []event {
	return func(r request) []event {
		return []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: turn, Text: r.Text, Timestamp: &at},
			{Type: evTurnStarted, TurnID: turn}, {Type: evAssistant, TurnID: turn, Text: "First."},
			{Type: "tool.started", TurnID: turn}, {Type: evAssistant, TurnID: turn, Text: "Second."},
			{Type: evTurnCompleted, TurnID: turn, Status: status}}
	}
}

func reply(detail, body string) store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: 2077, Key: replyKey, Source: store.SourceGordon, Kind: store.KindAgentReply,
		Author: "claude-opus", Detail: detail, Ref: sessionName, Body: body}
}

func expectEntries(t *testing.T, s *fakeStore, want ...store.TranscriptEntry) {
	t.Helper()
	if !reflect.DeepEqual(s.entries, want) {
		t.Errorf("entries %+v\nwant %+v", s.entries, want)
	}
}

// expectDeferred checks err holds the ask back as reason, under limit,
// for BusyDelay.
func expectDeferred(t *testing.T, err error, reason error, limit string) {
	t.Helper()
	if err != outcome.Deferred(reason, limit, busyDelay) {
		t.Fatalf("err %#v, want deferred %v under %q for %s", err, reason, limit, busyDelay)
	}
}

// TestAskPostedAndAnswered: on an idle Session the message is posted
// as its own turn, under the Session's lock, and the turn's text blocks
// are recorded as the reply.
func TestAskPostedAndAnswered(t *testing.T) {
	rt := &fakeRuntime{journal: []event{
		{Type: evUserMessage, TurnID: "turn-1", RequestID: "other"}, {Type: evTurnCompleted, TurnID: "turn-1", Status: "completed"},
	}, onMessage: answer("turn-2", StatusCompleted)}
	h := newHarness(readySession(), rt)
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	wantText := "Ask from the owner on Gordon task 2077 \"Fix it\" (project gordon, ask k1):" +
		"\n\n/clear why?"
	wantReqs := []request{{Type: reqSubscribe, HistoryBounds: true}, {Type: reqMessage, RequestID: requestID, Text: wantText}}
	if !reflect.DeepEqual(rt.requests, wantReqs) {
		t.Errorf("requests %+v\nwant %+v", rt.requests, wantReqs)
	}
	expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
	if want := []string{"kelos-session/kelos-agents/ask-gordon"}; !reflect.DeepEqual(h.store.locks, want) ||
		!reflect.DeepEqual(h.store.lockDeadlines, []bool{true}) {
		t.Errorf("locks %v, bounded %v; want %v, bounded", h.store.locks, h.store.lockDeadlines, want)
	}
	if !reflect.DeepEqual(h.dialed, []string{podName}) || !rt.closed {
		t.Errorf("dialed %v, closed %v", h.dialed, rt.closed)
	}
	if len(h.kelos.resumes) != 0 || h.kelos.acks != 0 {
		t.Errorf("resumes %v, acks %d, want none", h.kelos.resumes, h.kelos.acks)
	}
}

// TestAskFoundInTheJournal: a message the runtime has already (an earlier
// attempt posted it) is not posted again; its finished turn is recorded.
func TestAskFoundInTheJournal(t *testing.T) {
	rt := &fakeRuntime{journal: answer("turn-3", StatusCompleted)(request{RequestID: requestID}),
		onMessage: func(request) []event { panic("posted twice") }}
	h := newHarness(readySession(), rt)
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	if len(rt.requests) != 1 {
		t.Errorf("requests %+v, want the subscription alone", rt.requests)
	}
	expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
}

// TestAskRecordedAlready: a recorded reply is the end: nothing is read.
func TestAskRecordedAlready(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{})
	h.store.recorded = map[string]bool{replyKey: true}
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	if len(h.dialed) != 0 {
		t.Errorf("dialed %v, want nothing", h.dialed)
	}
	if ok, err := h.ex.Recover(context.Background(), askAction(t)); !ok || err != nil {
		t.Errorf("Recover = %v, %v; want applied", ok, err)
	}
}

// TestRecoverUnrecorded: an ask without a reply is executed again.
func TestRecoverUnrecorded(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{})
	if ok, err := h.ex.Recover(context.Background(), askAction(t)); ok || err != nil {
		t.Errorf("Recover = %v, %v; want not applied", ok, err)
	}
}

// TestAskWaitsForABusySession: another turn under way or pending holds
// the ask back, posting nothing (the runtime would merge it).
func TestAskWaitsForABusySession(t *testing.T) {
	for name, c := range map[string]struct {
		journal []event
		detail  string
	}{
		"turn running": {[]event{{Type: evUserMessage, RequestID: "gordon/9/k", TurnID: "turn-1", Timestamp: &at},
			{Type: evTurnStarted, TurnID: "turn-1"}},
			"turn turn-1 (request gordon/9/k, running, message at 2026-12-07T12:00:00Z)"},
		"turn pending": {[]event{{Type: evUserMessage, TurnID: "turn-1"}}, "turn turn-1 (waiting to start)"},
		"started only": {[]event{{Type: evTurnStarted, TurnID: "turn-1"}}, "turn turn-1 (running)"},
		"first open turn named": {[]event{{Type: evUserMessage, TurnID: "turn-1"},
			{Type: evTurnCompleted, TurnID: "turn-1", Status: StatusCompleted}, {Type: evTurnStarted, TurnID: "turn-2"},
			{Type: evUserMessage, TurnID: "turn-3"}}, "turn turn-2 (running)"},
	} {
		t.Run(name, func(t *testing.T) {
			rt := &fakeRuntime{journal: c.journal, onMessage: func(request) []event { panic("posted") }}
			h := newHarness(readySession(), rt)
			expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), reasonError{errBusy, c.detail},
				LimitSession)
			expectEntries(t, h.store)
		})
	}
}

// TestAskBusyWhenTheWaitRunsOut: a busy Session found in the journal
// keeps its reason when the wait has run out by the time the attempt
// returns; it is not reported as a journal not read in time.
func TestAskBusyWhenTheWaitRunsOut(t *testing.T) {
	rt := &fakeRuntime{journal: []event{{Type: evTurnStarted, TurnID: "turn-1"}},
		onMessage: func(request) []event { panic("posted") }}
	h := newHarness(readySession(), rt)
	h.ex.MaxWait = time.Nanosecond
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), reasonError{errBusy, "turn turn-1 (running)"},
		LimitSession)
	expectEntries(t, h.store)
}

// TestBusyReasonText: the deferral reason recorded as the action's last
// error names the turn after the sentence.
func TestBusyReasonText(t *testing.T) {
	err := outcome.Deferred(reasonError{errBusy, "turn turn-1 (running)"}, LimitSession, busyDelay)
	if got, want := err.Error(), "deferred: session busy with another turn: turn turn-1 (running)"; got != want {
		t.Errorf("error %q, want %q", got, want)
	}
	if !errors.Is(err, errBusy) {
		t.Errorf("error %v does not wrap errBusy", err)
	}
}

// TestAskNotBusyAfterARemovedMessage: a pending message removed is no
// turn waiting.
func TestAskNotBusyAfterARemovedMessage(t *testing.T) {
	rt := &fakeRuntime{journal: []event{{Type: evUserMessage, TurnID: "turn-1"}, {Type: evMessageRemoved, TurnID: "turn-1"}},
		onMessage: answer("turn-2", StatusCompleted)}
	h := newHarness(readySession(), rt)
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
}

// TestAskTurnNotDone: a turn still running when the wait runs out
// defers the ask, which looks again later; nothing is recorded.
func TestAskTurnNotDone(t *testing.T) {
	rt := &fakeRuntime{block: true, onMessage: func(r request) []event {
		return []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: "turn-2", Timestamp: &at},
			{Type: evTurnStarted, TurnID: "turn-2"}}
	}}
	h := newHarness(readySession(), rt)
	h.ex.MaxWait = time.Nanosecond
	err := h.ex.Execute(context.Background(), askAction(t))
	expectDeferred(t, err, reasonError{errRunning,
		"turn turn-2 (request gordon/2077/k1, running, message at 2026-12-07T12:00:00Z)"}, "")
	expectEntries(t, h.store)
}

// TestAskWaitsBehindAnotherTurn: an ask posted while nothing ran, whose
// turn has not started when the wait runs out, names the turn it waits
// behind.
func TestAskWaitsBehindAnotherTurn(t *testing.T) {
	journal := []event{{Type: evTurnStarted, TurnID: "turn-1"},
		{Type: evUserMessage, RequestID: requestID, TurnID: "turn-2", Timestamp: &at}}
	rt := &fakeRuntime{journal: journal, block: true}
	h := newHarness(readySession(), rt)
	h.ex.MaxWait = time.Nanosecond
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), reasonError{errRunning,
		"turn turn-2 (request gordon/2077/k1, waiting to start, message at 2026-12-07T12:00:00Z) behind turn turn-1 (running)"},
		"")
}

// TestAskJournalNotReadInTime: a wait that runs out while the journal
// replays (before it tells where the ask stands) defers the ask as such,
// not as a running turn; nothing is posted.
func TestAskJournalNotReadInTime(t *testing.T) {
	rt := &fakeRuntime{block: true, onMessage: func(request) []event { panic("posted") }}
	rt.subscribeHoldsHistoryEnd = true
	h := newHarness(readySession(), rt)
	h.ex.MaxWait = time.Nanosecond
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errNoReplay, "")
	expectEntries(t, h.store)
}

// TestAskStreamEnds: a stream that ends mid-turn is retried.
func TestAskStreamEnds(t *testing.T) {
	rt := &fakeRuntime{onMessage: func(r request) []event {
		return []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: "turn-2"}}
	}}
	h := newHarness(readySession(), rt)
	err := h.ex.Execute(context.Background(), askAction(t))
	if !errors.Is(err, errEnded) || outcome.IsPermanent(err) || outcome.IsAmbiguous(err) {
		t.Fatalf("err %v, want the stream's end, retried", err)
	}
	expectEntries(t, h.store)
}

// TestAskRejected: a message the runtime refuses is retried, with its
// reason.
func TestAskRejected(t *testing.T) {
	rt := &fakeRuntime{onMessage: func(r request) []event {
		return []event{{Type: evError, RequestID: r.RequestID, Status: "rejected", Text: "Session already has a pending message"}}
	}}
	h := newHarness(readySession(), rt)
	err := h.ex.Execute(context.Background(), askAction(t))
	if !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "Session already has a pending message") ||
		outcome.IsPermanent(err) {
		t.Fatalf("err %v, want a rejection, retried", err)
	}
}

// TestAskTurnEndedOtherwise: a turn that did not complete is recorded
// with its status, and a note when it said nothing.
func TestAskTurnEndedOtherwise(t *testing.T) {
	silent := func(r request) []event {
		return []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: "turn-2"},
			{Type: evTurnCompleted, TurnID: "turn-2", Status: "failed"}}
	}
	removed := func(r request) []event {
		return []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: "turn-2"},
			{Type: evMessageRemoved, TurnID: "turn-2"}}
	}
	cases := map[string]struct {
		on   func(request) []event
		want store.TranscriptEntry
	}{
		"failed with text": {answer("turn-2", "failed"), reply("ask failed", "First.\n\nSecond.")},
		"failed silently":  {silent, reply("ask failed", "(no reply: the session's turn ended failed)")},
		"completed silently": {func(r request) []event {
			return []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: "turn-2"}, {Type: evTurnStarted, TurnID: "turn-2"},
				{Type: "tool.started", TurnID: "turn-2"}, {Type: evTurnCompleted, TurnID: "turn-2", Status: StatusCompleted}}
		}, reply("ask", "(no reply: the session's turn ended completed)")},
		"removed": {removed, reply("ask removed", "(no reply: the session's turn ended removed)")},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(readySession(), &fakeRuntime{onMessage: c.on})
			if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
				t.Fatal(err)
			}
			expectEntries(t, h.store, c.want)
		})
	}
}

// TestAskOverdueTurnInterrupted: a started turn past the ask's timeout
// is interrupted once, and its end recorded.
func TestAskOverdueTurnInterrupted(t *testing.T) {
	journal := []event{{Type: evUserMessage, RequestID: requestID, TurnID: "turn-2", Timestamp: &at},
		{Type: evTurnStarted, TurnID: "turn-2"}, {Type: evAssistant, TurnID: "turn-2", Text: "Looking."}}
	rt := &fakeRuntime{journal: journal, onInterrupt: func(request) []event {
		return []event{{Type: "turn.interrupting", TurnID: "turn-2"},
			{Type: evTurnCompleted, TurnID: "turn-2", Status: StatusInterrupted}}
	}}
	h := newHarness(readySession(), rt)
	h.ex.Now = func() time.Time { return at.Add(601 * time.Second) }
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	want := []request{{Type: reqSubscribe, HistoryBounds: true}, {Type: reqInterrupt, RequestID: requestID + "/interrupt"}}
	if !reflect.DeepEqual(rt.requests, want) {
		t.Errorf("requests %+v, want %+v", rt.requests, want)
	}
	expectEntries(t, h.store, reply("ask interrupted", "Looking."))
}

// TestAskNotOverdue: a turn within its timeout, not started, without a
// start time, or with no timeout, is left running.
func TestAskNotOverdue(t *testing.T) {
	for name, c := range map[string]struct {
		started, stamped bool
		timeout          int
		after            time.Duration
		detail           string
	}{
		"within its timeout": {true, true, 600, 600 * time.Second, "turn turn-2 (request gordon/2077/k1, running, " +
			"message at 2026-12-07T12:00:00Z)"},
		"not started": {false, true, 600, time.Hour, "turn turn-2 (request gordon/2077/k1, waiting to start, " +
			"message at 2026-12-07T12:00:00Z)"},
		"no start time": {true, false, 600, time.Hour, "turn turn-2 (request gordon/2077/k1, running)"},
		"no timeout": {true, true, 0, time.Hour, "turn turn-2 (request gordon/2077/k1, running, " +
			"message at 2026-12-07T12:00:00Z)"},
	} {
		t.Run(name, func(t *testing.T) {
			msg := event{Type: evUserMessage, RequestID: requestID, TurnID: "turn-2"}
			if c.stamped {
				msg.Timestamp = &at
			}
			journal := []event{msg}
			if c.started {
				journal = append(journal, event{Type: evTurnStarted, TurnID: "turn-2"})
			}
			rt := &fakeRuntime{journal: journal, block: true}
			h := newHarness(readySession(), rt)
			h.ex.MaxWait = time.Nanosecond
			h.ex.Now = func() time.Time { return at.Add(c.after) }
			a := askAction(t)
			if c.timeout != spec.TurnTimeoutSeconds {
				a = askActionWith(t, func(s *route.AskSpec) { s.TurnTimeoutSeconds = c.timeout })
			}
			expectDeferred(t, h.ex.Execute(context.Background(), a), reasonError{errRunning, c.detail}, "")
			if len(rt.requests) != 1 {
				t.Errorf("requests %+v, want no interrupt", rt.requests)
			}
		})
	}
}

// askActionWith is askAction with spec edited.
func askActionWith(t *testing.T, edit func(*route.AskSpec)) action.Action {
	t.Helper()
	s := spec
	edit(&s)
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	a := askAction(t)
	a.Detail = string(raw)
	return a
}

// TestAskKeyLookupFails: a failed reply lookup is retried, before the
// Session is read.
func TestAskKeyLookupFails(t *testing.T) {
	h := newHarness(idleSession(), &fakeRuntime{})
	h.store.keyErr = errDown
	if err := h.ex.Execute(context.Background(), askAction(t)); err != errDown {
		t.Errorf("Execute: %v, want the store's", err)
	}
	if ok, err := h.ex.Recover(context.Background(), askAction(t)); ok || err != errDown {
		t.Errorf("Recover = %v, %v; want the store's", ok, err)
	}
	if len(h.dialed) != 0 || len(h.kelos.resumes) != 0 {
		t.Errorf("dialed %v, resumes %v; want nothing", h.dialed, h.kelos.resumes)
	}
}

// TestAskLockFails: a lock not taken posts nothing and is retried.
func TestAskLockFails(t *testing.T) {
	rt := &fakeRuntime{onMessage: func(request) []event { panic("posted") }}
	h := newHarness(readySession(), rt)
	h.store.lockErr = errDown
	err := h.ex.Execute(context.Background(), askAction(t))
	if want := "locking session ask-gordon: down"; err == nil || err.Error() != want || !errors.Is(err, errDown) {
		t.Fatalf("err %v, want %q wrapping the store's", err, want)
	}
	if len(rt.requests) != 0 {
		t.Errorf("requests %+v, want none", rt.requests)
	}
	expectEntries(t, h.store)
}

// TestAskLockWaitRunsOut: a wait that runs out before the lock is
// taken (another ask holds it) defers the ask as out of time, not as a
// running turn; nothing is posted or recorded.
func TestAskLockWaitRunsOut(t *testing.T) {
	rt := &fakeRuntime{onMessage: func(request) []event { panic("posted") }}
	h := newHarness(readySession(), rt)
	h.store.lockWaits = true
	h.ex.MaxWait = time.Nanosecond
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errNoTime, "")
	if len(rt.requests) != 0 {
		t.Errorf("requests %+v, want none", rt.requests)
	}
	expectEntries(t, h.store)
}

// TestAskNoTimeToConnect: an attempt whose wait ran out before it could
// connect (its deadline within the margin) is deferred, not failed.
func TestAskNoTimeToConnect(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{})
	h.ex.Margin = time.Hour
	h.ex.Dial = func(ctx context.Context, _ string) (Stream, error) { return nil, ctx.Err() }
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	expectDeferred(t, h.ex.Execute(ctx, askAction(t)), errNoTime, "")
}

// TestWaitDeadline: an attempt waits MaxWait, clipped to Margin before
// its deadline; zero values take the defaults.
func TestWaitDeadline(t *testing.T) {
	cases := map[string]struct {
		deadline        time.Time
		hasDeadline     bool
		maxWait, margin time.Duration
		want            time.Time
	}{
		"defaults, no deadline":    {time.Time{}, false, 0, 0, at.Add(DefaultMaxWait)},
		"max wait, no deadline":    {time.Time{}, false, time.Minute, time.Second, at.Add(time.Minute)},
		"clipped to the deadline":  {at.Add(20 * time.Second), true, time.Minute, 10 * time.Second, at.Add(10 * time.Second)},
		"default margin":           {at.Add(20 * time.Second), true, time.Minute, 0, at.Add(20*time.Second - DefaultMargin)},
		"deadline past the wait":   {at.Add(time.Hour), true, time.Minute, 10 * time.Second, at.Add(time.Minute)},
		"deadline within a margin": {at.Add(5 * time.Second), true, time.Minute, 10 * time.Second, at.Add(-5 * time.Second)},
	}
	for name, c := range cases {
		if got := waitDeadline(at, c.deadline, c.hasDeadline, c.maxWait, c.margin); !got.Equal(c.want) {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// TestAskWaitsForTheTaskRow: the message names the task's Gordon id, so
// an ask whose task has no row yet (or whose row read fails) fails the
// attempt, to be retried, before touching the Session.
func TestAskWaitsForTheTaskRow(t *testing.T) {
	for name, c := range map[string]struct {
		rows map[int64]bool
		err  error
		want string
	}{
		"no row":      {rows: map[int64]bool{}, want: "task 2077 has no Gordon row yet"},
		"read failed": {rows: map[int64]bool{2077: true}, err: errDown, want: "reading task 2077: down"},
	} {
		t.Run(name, func(t *testing.T) {
			rt := &fakeRuntime{onMessage: func(request) []event { panic("posted") }}
			h := newHarness(readySession(), rt)
			h.store.rows, h.store.rowErr = c.rows, c.err
			err := h.ex.Execute(context.Background(), askAction(t))
			if err == nil || err.Error() != c.want || outcome.IsPermanent(err) {
				t.Fatalf("err %v, want retryable %q", err, c.want)
			}
			if len(h.dialed) != 0 || len(h.kelos.resumes) != 0 {
				t.Errorf("dialed %v, resumes %v; want the Session untouched", h.dialed, h.kelos.resumes)
			}
		})
	}
}

// fakeTokens mints "gmcp1_ask-<task>_plan-<variant>-<request>" for a
// planning request, recorded as "plan:<task>/<variant>/<request>",
// refusing a variant with a space as MintPlan refuses one that is no agent
// name; "gmcp1_ask-<task>_tok-<variant>-<request>" for any other ask,
// recorded as "<task>/<variant>/<request>", refusing it when fail is set
// (a request key that is no command key). Its tokens open like real ones,
// so a message carrying one is caught (tokenPrefix).
type fakeTokens struct {
	minted []string
	fail   bool
}

func (f *fakeTokens) MintTurn(t mcp.Turn) (string, error) {
	id := strconv.FormatInt(t.Task, 10)
	if t.Planning {
		if strings.Contains(t.Variant, " ") {
			return "", errors.New("no agent name")
		}
		f.minted = append(f.minted, "plan:"+id+"/"+t.Variant+"/"+t.Request)
		return tokenPrefix + id + "_plan-" + t.Variant + "-" + t.Request, nil
	}
	if f.fail {
		return "", errors.New("no command key")
	}
	f.minted = append(f.minted, id+"/"+t.Variant+"/"+t.Request)
	return tokenPrefix + id + "_tok-" + t.Variant + "-" + t.Request, nil
}

// tokenPrefix opens every ask and planning token (mcp.AskTokenPrefix
// after the scheme's): no message the Session receives holds it.
const tokenPrefix = "gmcp1_ask-"

// task2077Session is session.ID(2077), computed outside Go (Python's
// uuid.uuid5 of the id's namespace and name).
const task2077Session = "a0655e7f-1889-55c6-8c78-40740c002fd6"

// TestAskNamesItsTokenWithoutCarryingIt: with Tokens, the token of the
// ask's turn is minted for its Gordon id, the Session's variant and the
// ask's request key, and the message says the Session's hook hands it
// over, naming the Gordon id to pass as task_id, never the token; a token
// that cannot be minted leaves the message without the line.
func TestAskNamesItsTokenWithoutCarryingIt(t *testing.T) {
	for _, c := range []struct {
		name   string
		fail   bool
		want   string
		minted []string
	}{
		{"minted", false, "Ask from the owner on Gordon task 2077 \"Fix it\" (project gordon, ask k1).\n" +
			"Read it with the gordon MCP tools (task_id 2077); the Session's hook hands this ask's token to the gordon server.\n" +
			"This task's conversation is Claude Code session " + task2077Session + ", which its runs resume too." +
			"\n\n/clear why?", []string{"2077/claude-opus/k1"}},
		{"refused", true, "Ask from the owner on Gordon task 2077 \"Fix it\" (project gordon, ask k1):\n\n/clear why?",
			nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
			h := newHarness(readySession(), rt)
			tokens := &fakeTokens{fail: c.fail}
			h.ex.Tokens = tokens
			if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
				t.Fatal(err)
			}
			if len(rt.requests) != 2 || rt.requests[1].Text != c.want {
				t.Fatalf("requests %+v\nwant text %q", rt.requests, c.want)
			}
			if !reflect.DeepEqual(tokens.minted, c.minted) {
				t.Errorf("minted for %v, want %v", tokens.minted, c.minted)
			}
		})
	}
}
