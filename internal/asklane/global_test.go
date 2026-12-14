package asklane

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

const (
	// globalID and globalKey are the global chat task's Gordon id and
	// task key.
	globalID  = 1000004
	globalKey = 1000004
	// chatValue is a chat's value on no task, taskedValue on the global
	// chat task.
	chatValue   = "web-chat-1"
	taskedValue = "1000004/web-chat-1"
	owner       = "eric"
)

// chatAction is a chat of text on the global chat task keyed task (0:
// on no task), valued value.
func chatAction(t *testing.T, task int64, text, value string) action.Action {
	t.Helper()
	raw, err := json.Marshal(route.ChatSpec{Task: task, Text: text, Variant: "claude-opus", TurnTimeoutSeconds: 90})
	if err != nil {
		t.Fatal(err)
	}
	a := action.New(action.ChatSession, action.KelosSession(route.KelosNamespace, sessionName), value)
	a.Detail = string(raw)
	return a
}

func untaskedChat(t *testing.T) action.Action { return chatAction(t, 0, "what changed?", chatValue) }

func globalHarness(s kelos.Session, rt *fakeRuntime) *harness {
	h := newHarness(s, rt)
	h.store.global.id, h.store.global.key = globalID, globalKey
	h.store.gordonIDs[globalKey] = globalID
	h.ex.Owner = owner
	return h
}

// globalHeader starts each message the global Session receives.
const globalHeader = "Message from the owner in Gordon's global chat, the thread of Gordon task 1000004: read its " +
	"earlier turns with the gordon MCP tool read_transcript (task_id 1000004).\n\n"

func globalReply(key string) store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: globalKey, Key: key, Source: store.SourceGordon, Kind: store.KindAgentReply,
		Author: "claude-opus", Detail: ReplyDetail, Ref: sessionName, Body: "First.\n\nSecond."}
}

// TestUntaskedChatRecordsInTheGlobalChatThread: a chat sent on no task
// (the old /v2/chat, or an action queued before the global chat task)
// names the task, and its owner message and reply land in the task's
// transcript under the keys global_chat_entries gave them.
func TestUntaskedChatRecordsInTheGlobalChatThread(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	h := globalHarness(readySession(), rt)
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err != nil {
		t.Fatal(err)
	}
	wantRequests := []request{{Type: reqSubscribe, HistoryBounds: true},
		{Type: reqMessage, RequestID: "gordon/global/web-chat-1", Text: globalHeader + "what changed?"}}
	if !reflect.DeepEqual(rt.requests, wantRequests) {
		t.Errorf("requests %+v, want %+v", rt.requests, wantRequests)
	}
	expectNotices(t, h.store, store.TranscriptEntry{TaskID: globalKey, Key: "global-chat/web-chat-1/owner",
		Source: store.SourceGordon, Kind: store.KindOwnerMessage, Author: owner, Detail: ReplyDetail,
		Body: "what changed?"})
	expectEntries(t, h.store, globalReply("global-chat/web-chat-1/assistant"))
}

// TestTaskedChatRecordsOnlyItsReply: a chat sent on the global chat
// task has its owner message recorded by its command, so the executor
// records only the reply, under the ask's reply key.
func TestTaskedChatRecordsOnlyItsReply(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	h := globalHarness(readySession(), rt)
	h.store.global.id = 0 // the task is named: its row is read by key
	if err := h.ex.Execute(context.Background(), chatAction(t, globalKey, "/clear", taskedValue)); err != nil {
		t.Fatal(err)
	}
	wantRequests := []request{{Type: reqSubscribe, HistoryBounds: true},
		{Type: reqMessage, RequestID: "gordon/global/" + taskedValue, Text: globalHeader + "/clear"}}
	if !reflect.DeepEqual(rt.requests, wantRequests) {
		t.Errorf("requests %+v, want %+v (the header keeps /clear from being a command)", rt.requests, wantRequests)
	}
	expectNotices(t, h.store)
	expectEntries(t, h.store, globalReply("ask/"+sessionName+"/"+taskedValue))
}

// TestUntaskedChatWithoutTheGlobalChatTask: a database without the
// task's row fails the attempt, retried, before anything is posted.
func TestUntaskedChatWithoutTheGlobalChatTask(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	h := newHarness(readySession(), rt)
	err := h.ex.Execute(context.Background(), untaskedChat(t))
	if !errors.Is(err, store.ErrNoGlobalChat) || err.Error() != "reading the global chat task: "+store.ErrNoGlobalChat.Error() {
		t.Fatalf("err %v, want the global chat task's read failed", err)
	}
	if len(h.dialed) != 0 || len(rt.requests) != 0 {
		t.Errorf("dialed %v, requests %+v; want nothing posted", h.dialed, rt.requests)
	}
}

// TestChatRecoveryUsesItsTranscriptKey: an untasked chat's reply is found
// under its global-chat key, which the migration copied.
func TestChatRecoveryUsesItsTranscriptKey(t *testing.T) {
	for name, c := range map[string]struct {
		a   action.Action
		key string
	}{
		"untasked": {untaskedChat(t), "global-chat/web-chat-1/assistant"},
		"tasked":   {chatAction(t, globalKey, "hi", taskedValue), "ask/" + sessionName + "/" + taskedValue},
	} {
		t.Run(name, func(t *testing.T) {
			h := globalHarness(readySession(), &fakeRuntime{})
			if done, err := h.ex.Recover(context.Background(), c.a); err != nil || done {
				t.Fatalf("Recover unrecorded = %v, %v; want not done", done, err)
			}
			h.store.recorded = map[string]bool{c.key: true}
			if done, err := h.ex.Recover(context.Background(), c.a); err != nil || !done {
				t.Fatalf("Recover = %v, %v; want done", done, err)
			}
		})
	}
}

// TestChatHoldNoticeInTheGlobalChatThread: a chat held back by its
// Session says so in the global chat task's thread, as a task ask does.
func TestChatHoldNoticeInTheGlobalChatThread(t *testing.T) {
	h := globalHarness(readySession(), &fakeRuntime{})
	h.kelos.getErr = &kelos.Error{Op: "get-session", Status: http.StatusNotFound}
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err == nil ||
		err.Error() != "session ask-gordon not found" {
		t.Fatalf("err %v, want the Session not found", err)
	}
	expectNotices(t, h.store, store.TranscriptEntry{TaskID: globalKey, Key: store.AskHoldKey(sessionName, chatValue) + "1",
		Source: store.SourceGordon, Kind: store.KindNotice, Author: noticeAuthor, Detail: HoldDetail, Ref: sessionName,
		Body: "The ask is held: Session ask-gordon does not exist."})
}

func TestChatDoesNotRecordAQuestionBeforeItsTurn(t *testing.T) {
	rt := &fakeRuntime{journal: []event{{Type: evUserMessage, TurnID: "turn-1"}}}
	h := globalHarness(readySession(), rt)
	expectDeferred(t, h.ex.Execute(context.Background(), untaskedChat(t)),
		reasonError{errBusy, "turn turn-1 (waiting to start)"}, LimitSession)
	if len(h.store.notices) != 1 || h.store.notices[0].Detail != HoldDetail {
		t.Fatalf("keyed entries %+v, want the busy hold notice alone, no owner message", h.store.notices)
	}
}

func TestChatRecordsAnAcceptedQuestionWhileItsTurnRuns(t *testing.T) {
	rt := &fakeRuntime{block: true, onMessage: func(r request) []event {
		return []event{{Type: evUserMessage, RequestID: r.RequestID, TurnID: "turn-1", Timestamp: &at},
			{Type: evTurnStarted, TurnID: "turn-1"}}
	}}
	h := globalHarness(readySession(), rt)
	h.ex.MaxWait = time.Nanosecond
	expectDeferred(t, h.ex.Execute(context.Background(), untaskedChat(t)), reasonError{errRunning,
		"turn turn-1 (request gordon/global/web-chat-1, running, message at 2026-12-07T12:00:00Z)"}, "")
	if len(h.store.notices) != 1 || h.store.notices[0].Key != "global-chat/web-chat-1/owner" {
		t.Fatalf("keyed entries %+v, want the owner message alone", h.store.notices)
	}
	expectEntries(t, h.store)
}

// TestChatDeliveredNoticeInTheGlobalChatThread: a chat on no task held
// back by a Session not ready, then delivered, records the hold and its
// end in the global chat task's thread, before the owner message.
func TestChatDeliveredNoticeInTheGlobalChatThread(t *testing.T) {
	notReady := readySession()
	notReady.Status.Phase = kelos.SessionPending
	h := globalHarness(notReady, &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
	expectDeferred(t, h.ex.Execute(context.Background(), untaskedChat(t)), errNotReady, LimitSession)
	h.kelos.session = readySession()
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err != nil {
		t.Fatal(err)
	}
	prefix := store.AskHoldKey(sessionName, chatValue)
	expectNotices(t, h.store,
		store.TranscriptEntry{TaskID: globalKey, Key: prefix + "1", Source: store.SourceGordon, Kind: store.KindNotice,
			Author: noticeAuthor, Detail: HoldDetail, Ref: sessionName,
			Body: "The ask is held: Session ask-gordon is not ready (phase Pending)."},
		store.TranscriptEntry{TaskID: globalKey, Key: prefix + "delivered", Source: store.SourceGordon,
			Kind: store.KindNotice, Author: noticeAuthor, Detail: DeliveredDetail, Ref: sessionName,
			Body: "The ask reached Session ask-gordon: it is no longer held."},
		store.TranscriptEntry{TaskID: globalKey, Key: "global-chat/web-chat-1/owner", Source: store.SourceGordon,
			Kind: store.KindOwnerMessage, Author: owner, Detail: ReplyDetail, Body: "what changed?"})
}
