package asklane

import (
	"bytes"
	"context"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// streamed is a turn whose two text blocks stream as deltas, each
// block ended by its whole text, with a delta of another turn between;
// the runtime journals its events step apart.
func streamed(turn string, step time.Duration) func(request) []event {
	return func(r request) []event {
		events := []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: turn, Text: r.Text},
			{Type: evTurnStarted, TurnID: turn},
			{Type: evDelta, TurnID: turn, Text: "Fir"}, {Type: evDelta, TurnID: turn, Text: "st"},
			{Type: evDelta, TurnID: "other", Text: "not ours"},
			{Type: evDelta, TurnID: turn, Text: "."}, {Type: evAssistant, TurnID: turn, Text: "First."},
			{Type: "tool.started", TurnID: turn},
			{Type: evDelta, TurnID: turn, Text: "Sec"}, {Type: evDelta, TurnID: turn, Text: "ond."},
			{Type: evAssistant, TurnID: turn, Text: "Second."},
			{Type: evTurnCompleted, TurnID: turn, Status: StatusCompleted}}
		for i := range events {
			stamp := at.Add(time.Duration(i) * step)
			events[i].Timestamp = &stamp
		}
		return events
	}
}

func draft(body string) store.AskDraft {
	return store.AskDraft{TaskID: 2077, Key: replyKey, Author: "claude-opus", Body: body}
}

func draftBodies(ds []store.AskDraft) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.Body
	}
	return out
}

// TestDraftFollowsTheStream: each delta past the interval writes the
// text so far (finished blocks, then the one streaming), every finished
// block writes at once, an unchanged text and another turn's delta write
// nothing, and the reply is recorded as before.
func TestDraftFollowsTheStream(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{onMessage: streamed("turn-2", 2*time.Second)})
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	if got := h.store.drafts[0]; got != draft("Fir") {
		t.Errorf("first draft %+v, want %+v", got, draft("Fir"))
	}
	want := []string{"Fir", "First", "First.", "First.\n\nSec", "First.\n\nSecond."}
	if got := draftBodies(h.store.drafts); !reflect.DeepEqual(got, want) {
		t.Errorf("drafts %q, want %q", got, want)
	}
	expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
}

// TestDraftWriteFailureWithoutLog: an executor with no Log drops a
// failed draft write all the same.
func TestDraftWriteFailureWithoutLog(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{onMessage: streamed("turn-2", time.Second)})
	h.store.draftFail = []string{"Fir"}
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	if len(h.store.draftFail) != 0 {
		t.Fatal("the write of \"Fir\" did not fail")
	}
	expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
}

// TestDraftWritesRunUnderTheWait: every draft write gets the ask's
// bounded wait as its context (a deadline, cancelled once the wait
// ended), not the action's, so a blocked write cannot outlast the wait.
func TestDraftWritesRunUnderTheWait(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{onMessage: streamed("turn-2", time.Second)})
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	if len(h.store.draftCtxs) == 0 {
		t.Fatal("no draft written")
	}
	for i, c := range h.store.draftCtxs {
		if _, ok := c.Deadline(); !ok || c.Err() != context.Canceled {
			t.Errorf("write %d: deadline %v, err %v; want the wait's, cancelled once it ended", i, ok, c.Err())
		}
	}
}

// TestDraftIntervalSkipsDeltas: within DraftInterval a delta writes
// nothing, but the block's end does.
func TestDraftIntervalSkipsDeltas(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{onMessage: streamed("turn-2", time.Second)})
	h.ex.DraftInterval = 3 * time.Second
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	// Events 1 s apart: Fir (the first write, at 2 s), st (3 s: skipped),
	// . (5 s: 3 s since), the block's end (unchanged), Sec (8 s: 3 s
	// since), ond. (9 s: skipped), the block's end (forced, 2 s since).
	want := []string{"Fir", "First.", "First.\n\nSec", "First.\n\nSecond."}
	if got := draftBodies(h.store.drafts); !reflect.DeepEqual(got, want) {
		t.Errorf("drafts %q, want %q", got, want)
	}
}

// TestDraftDefaultInterval: without DraftInterval, deltas closer than
// DefaultDraftInterval write nothing.
func TestDraftDefaultInterval(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{onMessage: streamed("turn-2", DefaultDraftInterval/2)})
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	// Events half the interval apart: Fir (the first write), st (half an
	// interval since: skipped), . (one and a half since), the block's end
	// (unchanged), Sec (one and a half since), ond. (skipped), the
	// block's end (forced).
	want := []string{"Fir", "First.", "First.\n\nSec", "First.\n\nSecond."}
	if got := draftBodies(h.store.drafts); !reflect.DeepEqual(got, want) {
		t.Errorf("drafts %q, want %q", got, want)
	}
}

// TestDraftReplayed: an attempt that finds its turn under way writes the
// text the journal streamed so far before it waits, then defers.
func TestDraftReplayed(t *testing.T) {
	rt := &fakeRuntime{journal: []event{
		{Type: evUserMessage, RequestID: requestID, TurnID: "turn-2", Timestamp: &at},
		{Type: evTurnStarted, TurnID: "turn-2"}, {Type: evAssistant, TurnID: "turn-2", Text: "Looking."},
		{Type: evDelta, TurnID: "turn-2", Text: "Found"}}, block: true}
	h := newHarness(readySession(), rt)
	h.ex.MaxWait = time.Millisecond
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), reasonError{errRunning,
		"turn turn-2 (request gordon/2077/k1, running, message at 2026-12-07T12:00:00Z)"}, "")
	if want := []store.AskDraft{draft("Looking.\n\nFound")}; !reflect.DeepEqual(h.store.drafts, want) {
		t.Errorf("drafts %+v, want %+v", h.store.drafts, want)
	}
}

// TestDraftWriteFailureKeepsTheAsk: a failed draft write neither fails
// the ask nor counts as written: it is logged, and the failed "First."
// (the 5 s delta) is written again by its block's end (6 s), though the
// text is unchanged.
func TestDraftWriteFailureKeepsTheAsk(t *testing.T) {
	var logs bytes.Buffer
	h := newHarness(readySession(), &fakeRuntime{onMessage: streamed("turn-2", time.Second)})
	h.ex.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: noLogTime}))
	h.store.draftFail = []string{"First."}
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	if len(h.store.draftFail) != 0 {
		t.Fatal("the write of \"First.\" did not fail")
	}
	want := []string{"Fir", "First", "First.", "First.\n\nSec", "First.\n\nSecond."}
	if got := draftBodies(h.store.drafts); !reflect.DeepEqual(got, want) {
		t.Errorf("drafts %q, want %q", got, want)
	}
	if want := "level=WARN msg=\"ask draft not saved\" key=" + replyKey + " error=" + errDown.Error() + "\n"; logs.String() != want {
		t.Errorf("log %q, want %q", logs.String(), want)
	}
	expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
}

// TestDraftWritesThrottledWhileDown: with every draft write failing, a
// failed write still starts the interval, so the deltas inside it try
// nothing and only the block ends (forced) try again, and the streak is
// logged once; the reply is recorded all the same.
func TestDraftWritesThrottledWhileDown(t *testing.T) {
	var logs bytes.Buffer
	h := newHarness(readySession(), &fakeRuntime{onMessage: streamed("turn-2", draftOutageStep)})
	h.ex.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: noLogTime}))
	h.store.draftDown = true
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Fir", "First.", "First.\n\nSecond."}; !reflect.DeepEqual(h.store.draftTries, want) {
		t.Errorf("draft writes tried %q, want %q", h.store.draftTries, want)
	}
	if len(h.store.drafts) != 0 {
		t.Errorf("drafts %+v, want none", h.store.drafts)
	}
	if want := "level=WARN msg=\"ask draft not saved\" key=" + replyKey + " error=" + errDown.Error() + "\n"; logs.String() != want {
		t.Errorf("log %q, want %q", logs.String(), want)
	}
	expectEntries(t, h.store, reply("ask", "First.\n\nSecond."))
}

// draftOutageStep spaces the streamed events closer than
// DefaultDraftInterval, so several deltas fall inside one interval.
const draftOutageStep = 300 * time.Millisecond

// TestDraftFailureLoggedPerStreak: a written draft ends a failure
// streak, so the next failed write is logged again; the delta past the
// interval after a failed one writes its text.
func TestDraftFailureLoggedPerStreak(t *testing.T) {
	var logs bytes.Buffer
	h := newHarness(readySession(), &fakeRuntime{onMessage: streamed("turn-2", time.Second)})
	h.ex.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: noLogTime}))
	h.store.draftFail = []string{"First.", "First.\n\nSec"}
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	want := []string{"Fir", "First", "First.", "First.\n\nSecond."}
	if got := draftBodies(h.store.drafts); !reflect.DeepEqual(got, want) {
		t.Errorf("drafts %q, want %q", got, want)
	}
	line := "level=WARN msg=\"ask draft not saved\" key=" + replyKey + " error=" + errDown.Error() + "\n"
	if logs.String() != line+line {
		t.Errorf("log %q, want %q", logs.String(), line+line)
	}
}

// TestTurnDraft: a turn's draft is its finished blocks, then the block
// streaming; a block's end replaces its deltas with its text.
func TestTurnDraft(t *testing.T) {
	c := newConversation()
	steps := []struct {
		e    event
		want string
	}{
		{event{Type: evTurnStarted, TurnID: "t"}, ""},
		{event{Type: evDelta, TurnID: "t", Text: "A"}, "A"},
		{event{Type: evDelta, TurnID: "t", Text: "b"}, "Ab"},
		{event{Type: evAssistant, TurnID: "t", Text: "Abc"}, "Abc"},
		{event{Type: evDelta, TurnID: "t", Text: "D"}, "Abc\n\nD"},
		{event{Type: evAssistant, TurnID: "t", Text: ""}, "Abc"},
		{event{Type: evDelta, TurnID: "t", Text: "Cut"}, "Abc\n\nCut"},
		// An interrupted turn ends with a block unfinished: its draft is
		// the reply, which drops it.
		{event{Type: evTurnCompleted, TurnID: "t", Status: "interrupted"}, "Abc"},
	}
	for i, s := range steps {
		c.apply(s.e)
		if got := c.turns["t"].draft(); got != s.want {
			t.Errorf("step %d: draft %q, want %q", i, got, s.want)
		}
	}
	if got := c.turns["t"].reply(); got != "Abc" {
		t.Errorf("reply %q, want %q", got, "Abc")
	}
}

// TestChatDraftOnTheGlobalChatTask: a chat sent on no task drafts its
// reply under the reply's key, on the global chat task.
func TestChatDraftOnTheGlobalChatTask(t *testing.T) {
	h := globalHarness(readySession(), &fakeRuntime{onMessage: streamed("turn-1", time.Second)})
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err != nil {
		t.Fatal(err)
	}
	want := store.AskDraft{TaskID: globalKey, Key: "global-chat/web-chat-1/assistant", Author: "claude-opus",
		Body: "First.\n\nSecond."}
	if got := h.store.drafts[len(h.store.drafts)-1]; got != want {
		t.Errorf("last draft %+v, want %+v", got, want)
	}
}

// noLogTime drops the time attribute, for an exact log assertion.
func noLogTime(_ []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return a
}
