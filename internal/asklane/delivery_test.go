package asklane

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// delivery is the delivery an ask of spec on sessionName is marked
// with: its reply key, task, request key, Session and variant.
var delivery = store.AskDelivery{Key: replyKey, TaskID: 2077, Request: "k1", Session: sessionName,
	Variant: "claude-opus"}

// TestAskMarkedDeliveredBeforeItsMessage: the ask is marked delivered
// before its message reaches the runtime, so the token the Session reads
// from it is accepted from its first tool call.
func TestAskMarkedDeliveredBeforeItsMessage(t *testing.T) {
	var h *harness
	var atSend []store.AskDelivery
	rt := &fakeRuntime{onMessage: func(r request) []event {
		atSend = slices.Clone(h.store.delivered)
		return answer("turn-1", StatusCompleted)(r)
	}}
	h = newHarness(readySession(), rt)
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	want := []store.AskDelivery{delivery}
	if !reflect.DeepEqual(atSend, want) || !reflect.DeepEqual(h.store.delivered, want) {
		t.Errorf("delivered %+v at the send, %+v after; want %+v at both", atSend, h.store.delivered, want)
	}
}

// TestAskFoundInTheJournalMarkedDelivered: a message an earlier attempt
// posted is marked delivered again (a mark recorded already is kept).
func TestAskFoundInTheJournalMarkedDelivered(t *testing.T) {
	rt := &fakeRuntime{journal: answer("turn-3", StatusCompleted)(request{RequestID: requestID}),
		onMessage: func(request) []event { panic("posted twice") }}
	h := newHarness(readySession(), rt)
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	if want := []store.AskDelivery{delivery}; !reflect.DeepEqual(h.store.delivered, want) {
		t.Errorf("delivered %+v, want %+v", h.store.delivered, want)
	}
}

// TestPlanRequestMarkedDelivered: a planning request's delivery says so,
// so the ask-token route answers its planning token.
func TestPlanRequestMarkedDelivered(t *testing.T) {
	h, _ := planHarness(&fakeRuntime{onMessage: answer("turn-1", StatusCompleted)})
	if err := h.ex.Execute(context.Background(), planAction(t, "")); err != nil {
		t.Fatal(err)
	}
	want := delivery
	want.Planning = true
	if !reflect.DeepEqual(h.store.delivered, []store.AskDelivery{want}) {
		t.Errorf("delivered %+v, want [%+v]", h.store.delivered, want)
	}
}

// TestGlobalChatNotMarkedDelivered: a chat to the global Session carries
// no token, and no delivery is recorded for it, posted or found in the
// journal.
func TestGlobalChatNotMarkedDelivered(t *testing.T) {
	for name, rt := range map[string]*fakeRuntime{
		"posted": {onMessage: answer("turn-1", StatusCompleted)},
		"found": {journal: answer("turn-3", StatusCompleted)(request{RequestID: "gordon/global/" + taskedValue}),
			onMessage: func(request) []event { panic("posted twice") }},
	} {
		t.Run(name, func(t *testing.T) {
			h := globalHarness(readySession(), rt)
			h.store.global = 0
			if err := h.ex.Execute(context.Background(), chatAction(t, globalID, "hello", taskedValue)); err != nil {
				t.Fatal(err)
			}
			if len(h.store.delivered) != 0 {
				t.Errorf("delivered %+v, want none", h.store.delivered)
			}
		})
	}
}

// TestAskNotPostedWhenItsDeliveryIsNotRecorded: a failed mark fails the
// attempt (retried) before the message is posted: a message whose token
// Gordon refuses is never sent.
func TestAskNotPostedWhenItsDeliveryIsNotRecorded(t *testing.T) {
	rt := &fakeRuntime{onMessage: func(request) []event { panic("posted without its delivery") }}
	h := newHarness(readySession(), rt)
	h.store.deliverErr = errDown
	err := h.ex.Execute(context.Background(), askAction(t))
	if !errors.Is(err, errDown) || !strings.HasPrefix(err.Error(), "recording ask delivery: ") {
		t.Fatalf("err %v, want the failed delivery mark", err)
	}
	if want := []request{{Type: reqSubscribe, HistoryBounds: true}}; !reflect.DeepEqual(rt.requests, want) {
		t.Errorf("requests %+v, want the subscription alone", rt.requests)
	}
}

// TestAskFoundInTheJournalNotAwaitedWhenItsDeliveryIsNotRecorded: an ask
// found in the journal whose delivery cannot be recorded fails with the
// mark's error before its reply is read: nothing is sent past the
// subscription.
func TestAskFoundInTheJournalNotAwaitedWhenItsDeliveryIsNotRecorded(t *testing.T) {
	rt := &fakeRuntime{journal: answer("turn-3", StatusCompleted)(request{RequestID: requestID}),
		onMessage: func(request) []event { panic("posted twice") }}
	h := newHarness(readySession(), rt)
	h.store.deliverErr = errDown
	err := h.ex.Execute(context.Background(), askAction(t))
	if !errors.Is(err, errDown) || !strings.HasPrefix(err.Error(), "recording ask delivery: ") {
		t.Fatalf("err %v, want the failed delivery mark", err)
	}
	if want := []request{{Type: reqSubscribe, HistoryBounds: true}}; !reflect.DeepEqual(rt.requests, want) {
		t.Errorf("requests %+v, want the subscription alone", rt.requests)
	}
	if len(h.store.entries) != 0 {
		t.Errorf("recorded %+v, want no reply", h.store.entries)
	}
}

// headerAsk reads the project and the request key off a header's first
// line, past its Go-quoted title, as the Session's hook can.
var headerAsk = regexp.MustCompile(`^Ask from the owner on Gordon task (\d+) ("(?:[^"\\]|\\.)*") ` +
	`\(project ([A-Za-z0-9._-]+), ask ([A-Za-z0-9._:~-]+)\)`)

// TestHeaderNamesTheRequestKey: the first line names the ask's request
// key after the project, past a title that quotes the same words, in a
// task's ask and a project chat's alike; the second line stays the one
// the deployed hook reads whole.
func TestHeaderNamesTheRequestKey(t *testing.T) {
	const token = "gmcp1_ask-2077_abc-DEF_9"
	for _, chat := range []bool{false, true} {
		s := spec
		if chat {
			chatSpec(&s)
		}
		s.Title = `say "(project x, ask y)"`
		lines := strings.SplitN(Message(s, 2077, "mcp-ask-start_task-r1:2", token), "\n", 3)
		m := headerAsk.FindStringSubmatch(lines[0])
		if m == nil {
			t.Fatalf("chat %v: header %q names no request key", chat, lines[0])
		}
		title, err := strconv.Unquote(m[2])
		if m[1] != "2077" || err != nil || title != s.Title || m[3] != "gordon" || m[4] != "mcp-ask-start_task-r1:2" {
			t.Errorf("chat %v: header reads task %s, title %s, project %s, ask %s", chat, m[1], m[2], m[3], m[4])
		}
		if tok := hookTokenLine.FindStringSubmatch(lines[1]); tok == nil || tok[2] != token {
			t.Errorf("chat %v: the hook does not read line %q", chat, lines[1])
		}
	}
}
