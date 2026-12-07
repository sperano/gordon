package asklane

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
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
	h := &harness{kelos: &fakeKelos{session: s}, store: &fakeStore{}, rt: rt}
	h.ex = &Executor{Kelos: h.kelos, Store: h.store, BusyDelay: busyDelay,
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

// expectDeferred checks err holds the ask back as reason, for BusyDelay.
func expectDeferred(t *testing.T, err error, reason error) {
	t.Helper()
	if !errors.Is(err, reason) || worker.IsPermanent(err) || err.Error() != "deferred: "+reason.Error() {
		t.Fatalf("err %v, want deferred %v", err, reason)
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
	wantText := "/queue Ask from the owner on task 2077 \"Fix it\" (project gordon):\n\n/clear why?"
	wantReqs := []request{{Type: reqSubscribe, HistoryBounds: true}, {Type: reqMessage, RequestID: requestID, Text: wantText}}
	if !reflect.DeepEqual(rt.requests, wantReqs) {
		t.Errorf("requests %+v\nwant %+v", rt.requests, wantReqs)
	}
	expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
	if want := []string{"kelos-session/kelos-agents/ask-gordon"}; !reflect.DeepEqual(h.store.locks, want) {
		t.Errorf("locks %v, want %v", h.store.locks, want)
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
	for name, journal := range map[string][]event{
		"turn running": {{Type: evUserMessage, TurnID: "turn-1"}, {Type: evTurnStarted, TurnID: "turn-1"}},
		"turn pending": {{Type: evUserMessage, TurnID: "turn-1"}},
		"started only": {{Type: evTurnStarted, TurnID: "turn-1"}},
	} {
		t.Run(name, func(t *testing.T) {
			rt := &fakeRuntime{journal: journal, onMessage: func(request) []event { panic("posted") }}
			h := newHarness(readySession(), rt)
			expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errBusy)
			expectEntries(t, h.store)
		})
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
	expectDeferred(t, err, errRunning)
	expectEntries(t, h.store)
}

// TestAskStreamEnds: a stream that ends mid-turn is retried.
func TestAskStreamEnds(t *testing.T) {
	rt := &fakeRuntime{onMessage: func(r request) []event {
		return []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: "turn-2"}}
	}}
	h := newHarness(readySession(), rt)
	err := h.ex.Execute(context.Background(), askAction(t))
	if !errors.Is(err, errEnded) || worker.IsPermanent(err) || worker.IsAmbiguous(err) {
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
		worker.IsPermanent(err) {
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
		"removed":          {removed, reply("ask removed", "(no reply: the session's turn ended removed)")},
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

// TestAskNotOverdue: a turn within its timeout, or not started, is left
// running.
func TestAskNotOverdue(t *testing.T) {
	for name, c := range map[string]struct {
		started bool
		after   time.Duration
	}{"within its timeout": {true, 600 * time.Second}, "not started": {false, time.Hour}} {
		t.Run(name, func(t *testing.T) {
			journal := []event{{Type: evUserMessage, RequestID: requestID, TurnID: "turn-2", Timestamp: &at}}
			if c.started {
				journal = append(journal, event{Type: evTurnStarted, TurnID: "turn-2"})
			}
			rt := &fakeRuntime{journal: journal, block: true}
			h := newHarness(readySession(), rt)
			h.ex.MaxWait = time.Nanosecond
			h.ex.Now = func() time.Time { return at.Add(c.after) }
			expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errRunning)
			if len(rt.requests) != 1 {
				t.Errorf("requests %+v, want no interrupt", rt.requests)
			}
		})
	}
}
