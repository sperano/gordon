package asklane

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/globalsession"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// fakeGlobal is the global Session's row and whether a replace is open.
type fakeGlobal struct {
	state   store.GlobalSession
	open    bool
	err     error
	refresh []string
	// refreshErr fails the refresh; pods are the pods it ran in and
	// refresh its last command.
	refreshErr error
	pods       []string
}

func (f *fakeGlobal) GlobalSessionState(context.Context) (store.GlobalSession, error) {
	return f.state, f.err
}
func (f *fakeGlobal) GlobalSessionActionOpen(context.Context) (bool, error) { return f.open, f.err }

func templates() profile.GlobalSession {
	return profile.GlobalSession{AskSession: profile.AskSession{Name: sessionName}, Templates: []profile.SessionTemplate{
		{Name: "claude", Variant: "claude-opus", Spec: json.RawMessage(`{"worker":{"type":"claude-code"}}`)},
		{Name: "codex", Variant: "gpt-sol", Spec: json.RawMessage(`{"worker":{"type":"codex"}}`),
			RefreshCommand: []string{"python3", "/opt/refresh.py"}}}}
}

// codexSession is a ready Session Gordon created from template codex.
func codexSession() kelos.Session {
	s := readySession()
	s.Metadata.Annotations = map[string]string{globalsession.TemplateAnnotation: "codex"}
	return s
}

// runningCodex is the row once the codex Session runs the choice.
func runningCodex() store.GlobalSession {
	return store.GlobalSession{Template: "codex", Revision: 1, Running: true, RunningTemplate: "codex",
		RunningRevision: 1, RunningUID: "u1"}
}

// managedHarness is a global chat harness whose Session Gordon owns;
// the refresh records the pods it ran in and whether the message was
// posted yet.
func managedHarness(s kelos.Session, rt *fakeRuntime, g *fakeGlobal) *harness {
	h := globalHarness(s, rt)
	h.ex.Global = &GlobalLifecycle{Config: templates(), Store: g,
		Refresh: func(_ context.Context, pod string, command []string) error {
			for _, r := range rt.requests {
				if r.Type == reqMessage {
					return errors.New("refresh after the message")
				}
			}
			g.pods, g.refresh = append(g.pods, pod), command
			return g.refreshErr
		}}
	return h
}

func replaceHold(body string) store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: globalKey, Key: store.AskHoldKey(sessionName, chatValue) + "1",
		Source: store.SourceGordon, Kind: store.KindNotice, Author: noticeAuthor, Detail: HoldDetail, Ref: sessionName,
		Body: body}
}

// TestChatHeldWhileTheSessionIsReplaced: a replace under way, or a
// choice no Session runs yet, holds the chat (no attempt counted) with a
// notice naming the template, without reaching the Session.
func TestChatHeldWhileTheSessionIsReplaced(t *testing.T) {
	for name, g := range map[string]*fakeGlobal{
		"replace open": {state: runningCodex(), open: true},
		"new choice":   {state: store.GlobalSession{Template: "codex", Revision: 2, Running: true, RunningTemplate: "claude"}},
		"none running": {state: store.GlobalSession{Template: "codex", Revision: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			h := managedHarness(codexSession(), &fakeRuntime{}, g)
			expectDeferred(t, h.ex.Execute(context.Background(), untaskedChat(t)), errReplacing, LimitSession)
			expectNotices(t, h.store, replaceHold(
				"The ask is held: Session ask-gordon is being replaced with template codex, chosen in Settings."))
			if len(h.dialed) != 0 {
				t.Fatalf("dialed %v during a replace", h.dialed)
			}
		})
	}
}

// TestChatReplaceReadFailure: a failed read of the row is an error, not
// a hold.
func TestChatReplaceReadFailure(t *testing.T) {
	h := managedHarness(codexSession(), &fakeRuntime{}, &fakeGlobal{err: errDown})
	err := h.ex.Execute(context.Background(), untaskedChat(t))
	if err == nil || !errors.Is(err, errDown) || !strings.Contains(err.Error(), "global session's replace") {
		t.Fatalf("err %v, want the read failure", err)
	}
	expectNotices(t, h.store)
}

// TestChatRunsTheTemplate: the reply is authored by the running
// template's variant, and its refresh command runs in the Session's pod
// before the message is posted.
func TestChatRunsTheTemplate(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	g := &fakeGlobal{state: runningCodex()}
	h := managedHarness(codexSession(), rt, g)
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g.pods, []string{podName}) || !reflect.DeepEqual(g.refresh, []string{"python3", "/opt/refresh.py"}) {
		t.Fatalf("refresh ran in %v: %v", g.pods, g.refresh)
	}
	want := globalReply("global-chat/web-chat-1/assistant")
	want.Author = "gpt-sol"
	expectEntries(t, h.store, want)
}

// TestChatRefreshFailureGoesAhead: a failed refresh records a notice
// once and the turn goes ahead.
func TestChatRefreshFailureGoesAhead(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	g := &fakeGlobal{state: runningCodex(), refreshErr: &kelos.ExecError{Message: "exit status 1"}}
	h := managedHarness(codexSession(), rt, g)
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err != nil {
		t.Fatal(err)
	}
	refresh := store.TranscriptEntry{TaskID: globalKey, Key: "ask-refresh/" + sessionName + "/" + chatValue,
		Source: store.SourceGordon, Kind: store.KindNotice, Author: noticeAuthor, Detail: RefreshFailedDetail,
		Ref: sessionName, Body: "Gordon could not refresh Session ask-gordon's clones before this turn " +
			"(exec: exit status 1): the turn went ahead with them as they were."}
	owner := store.TranscriptEntry{TaskID: globalKey, Key: "global-chat/web-chat-1/owner", Source: store.SourceGordon,
		Kind: store.KindOwnerMessage, Author: owner, Detail: ReplyDetail, Body: "what changed?"}
	expectNotices(t, h.store, refresh, owner)
	if len(h.store.entries) != 1 {
		t.Fatalf("entries %+v, want the reply", h.store.entries)
	}
}

// TestChatRefreshNoticeWriteFailure: a refresh notice that cannot be
// written fails the attempt before the message is posted.
func TestChatRefreshNoticeWriteFailure(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	g := &fakeGlobal{state: runningCodex(), refreshErr: errors.New("boom")}
	h := managedHarness(codexSession(), rt, g)
	h.store.noticeErr = errDown
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err == nil || !errors.Is(err, errDown) {
		t.Fatalf("err %v, want the notice write's", err)
	}
	for _, r := range rt.requests {
		if r.Type == reqMessage {
			t.Fatal("the message was posted")
		}
	}
}

// TestChatPostedAlreadySkipsTheRefresh: a message the journal has is
// not refreshed for again.
func TestChatPostedAlreadySkipsTheRefresh(t *testing.T) {
	rt := &fakeRuntime{journal: answer("turn-1", StatusCompleted)(request{RequestID: "gordon/global/" + chatValue,
		Text: "x"})}
	g := &fakeGlobal{state: runningCodex()}
	h := managedHarness(codexSession(), rt, g)
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err != nil {
		t.Fatal(err)
	}
	if len(g.pods) != 0 {
		t.Fatalf("refreshed in %v for a message already posted", g.pods)
	}
}

// TestChatUnknownTemplateKeepsTheSpec: a Session Gordon did not create
// (no template annotation) is answered with the action's variant and no
// refresh; an unmanaged configuration neither holds nor reads the row.
func TestChatUnknownTemplateKeepsTheSpec(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	g := &fakeGlobal{state: store.GlobalSession{Running: true, RunningTemplate: "claude"}}
	h := managedHarness(readySession(), rt, g)
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err != nil {
		t.Fatal(err)
	}
	expectEntries(t, h.store, globalReply("global-chat/web-chat-1/assistant"))
	if len(g.pods) != 0 {
		t.Fatalf("refreshed in %v", g.pods)
	}

	rt = &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	unmanaged := &fakeGlobal{err: errDown}
	h = managedHarness(codexSession(), rt, unmanaged)
	h.ex.Global.Config.Templates = nil
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err != nil {
		t.Fatalf("unmanaged: %v", err)
	}
	expectEntries(t, h.store, globalReply("global-chat/web-chat-1/assistant"))
}

// TestTaskAskIgnoresTheGlobalLifecycle: an ask on a project task is
// never held by the global Session's replace.
func TestTaskAskIgnoresTheGlobalLifecycle(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	h := newHarness(codexSession(), rt)
	h.ex.Global = &GlobalLifecycle{Config: templates(), Store: &fakeGlobal{open: true}}
	if err := h.ex.Execute(context.Background(), askAction(t)); err != nil {
		t.Fatal(err)
	}
	expectEntries(t, h.store, reply(ReplyDetail, "First.\n\nSecond."))
}
