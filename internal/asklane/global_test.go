package asklane

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

func chatAction(t *testing.T) action.Action {
	t.Helper()
	return chatActionText(t, "what changed?")
}

func chatActionText(t *testing.T, text string) action.Action {
	t.Helper()
	raw, err := json.Marshal(route.ChatSpec{Text: text, Variant: "claude-opus", TurnTimeoutSeconds: 90})
	if err != nil {
		t.Fatal(err)
	}
	a := action.New(action.ChatSession, action.KelosSession(route.KelosNamespace, sessionName), "web-chat-1")
	a.Detail = string(raw)
	return a
}

func TestGlobalChatPostedAndRecorded(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	h := newHarness(readySession(), rt)
	if err := h.ex.Execute(context.Background(), chatAction(t)); err != nil {
		t.Fatal(err)
	}
	wantRequests := []request{{Type: reqSubscribe, HistoryBounds: true},
		{Type: reqMessage, RequestID: "gordon/global/web-chat-1", Text: "what changed?"}}
	if !reflect.DeepEqual(rt.requests, wantRequests) {
		t.Errorf("requests %+v, want %+v", rt.requests, wantRequests)
	}
	want := []store.GlobalChatEntry{
		{Role: store.GlobalChatOwner, Body: "what changed?", Key: "global-chat/web-chat-1/owner"},
		{Role: store.GlobalChatAssistant, Author: "claude-opus", Body: "First.\n\nSecond.", Key: "global-chat/web-chat-1/assistant"},
	}
	if !reflect.DeepEqual(h.store.chatEntries, want) {
		t.Errorf("entries %+v, want %+v", h.store.chatEntries, want)
	}
	if len(h.store.entries) != 0 {
		t.Errorf("task transcript entries %+v, want none", h.store.entries)
	}
}

func TestGlobalChatGuardsACommandButRecordsItAsTyped(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	h := newHarness(readySession(), rt)
	if err := h.ex.Execute(context.Background(), chatActionText(t, "/clear")); err != nil {
		t.Fatal(err)
	}
	wantRequests := []request{{Type: reqSubscribe, HistoryBounds: true},
		{Type: reqMessage, RequestID: "gordon/global/web-chat-1",
			Text: "The owner's message, quoted as text, not a command:\n\n/clear"}}
	if !reflect.DeepEqual(rt.requests, wantRequests) {
		t.Errorf("requests %+v, want %+v", rt.requests, wantRequests)
	}
	if len(h.store.chatEntries) == 0 || h.store.chatEntries[0].Body != "/clear" {
		t.Errorf("entries %+v, want the owner's /clear first, as typed", h.store.chatEntries)
	}
}

func TestGlobalChatRecoveryUsesReplyKey(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{})
	h.store.chatRecorded = map[string]bool{"global-chat/web-chat-1/assistant": true}
	done, err := h.ex.Recover(context.Background(), chatAction(t))
	if err != nil || !done {
		t.Fatalf("Recover = %v, %v; want done", done, err)
	}
}

func TestGlobalChatRecoveryDoesNotUseTranscriptKeys(t *testing.T) {
	h := newHarness(readySession(), &fakeRuntime{})
	h.store.recorded = map[string]bool{"global-chat/web-chat-1/assistant": true}
	done, err := h.ex.Recover(context.Background(), chatAction(t))
	if err != nil || done {
		t.Fatalf("Recover = %v, %v; want unrecorded", done, err)
	}
}

func TestGlobalChatDoesNotRecordAQuestionBeforeItsTurn(t *testing.T) {
	rt := &fakeRuntime{journal: []event{{Type: evUserMessage, TurnID: "turn-1"}}}
	h := newHarness(readySession(), rt)
	expectDeferred(t, h.ex.Execute(context.Background(), chatAction(t)),
		reasonError{errBusy, "turn turn-1 (waiting to start)"}, LimitSession)
	if len(h.store.chatEntries) != 0 {
		t.Fatalf("entries %+v, want none before the turn is accepted", h.store.chatEntries)
	}
}

func TestGlobalChatRecordsAnAcceptedQuestionWhileItsTurnRuns(t *testing.T) {
	rt := &fakeRuntime{block: true, onMessage: func(r request) []event {
		return []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: "turn-1", Timestamp: &at},
			{Type: evTurnStarted, TurnID: "turn-1"}}
	}}
	h := newHarness(readySession(), rt)
	h.ex.MaxWait = time.Nanosecond
	expectDeferred(t, h.ex.Execute(context.Background(), chatAction(t)), reasonError{errRunning,
		"turn turn-1 (request gordon/global/web-chat-1, running, message at 2026-12-07T12:00:00Z)"}, "")
	want := []store.GlobalChatEntry{
		{Role: store.GlobalChatOwner, Body: "what changed?", Key: "global-chat/web-chat-1/owner"},
	}
	if !reflect.DeepEqual(h.store.chatEntries, want) {
		t.Fatalf("entries %+v, want %+v", h.store.chatEntries, want)
	}
}
