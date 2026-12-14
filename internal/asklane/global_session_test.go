package asklane

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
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
	// failure is the newest replace when failed; failErr fails its read.
	failure store.GlobalSessionFailure
	failed  bool
	failErr error
}

func (f *fakeGlobal) GlobalSessionState(context.Context) (store.GlobalSession, error) {
	return f.state, f.err
}
func (f *fakeGlobal) GlobalSessionActionOpen(context.Context) (bool, error) { return f.open, f.err }
func (f *fakeGlobal) LastGlobalSessionFailure(context.Context) (store.GlobalSessionFailure, bool, error) {
	return f.failure, f.failed, f.failErr
}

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
		"replace open": {state: runningCodex(), open: true, failed: true, failure: codexFailure()},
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

// codexFailure is a replace to template codex, as configured, that
// failed for good.
func codexFailure() store.GlobalSessionFailure {
	detail, err := json.Marshal(globalsession.Spec{Template: "codex", Hash: globalsession.Hash(templates().Templates[1]),
		Revision: 1})
	if err != nil {
		panic(err)
	}
	return store.GlobalSessionFailure{Detail: string(detail), LastError: "creating session ask-gordon: refused"}
}

// TestChatHeldByAFailedReplace: a replace to the chosen template that
// failed for good holds the chat with its error, not as under way; one
// that failed for another template, or for this one's older content,
// still reads as under way.
func TestChatHeldByAFailedReplace(t *testing.T) {
	none := store.GlobalSession{Template: "codex", Revision: 1}
	h := managedHarness(codexSession(), &fakeRuntime{}, &fakeGlobal{state: none, failed: true, failure: codexFailure()})
	expectDeferred(t, h.ex.Execute(context.Background(), untaskedChat(t)), errReplacing, LimitSession)
	expectNotices(t, h.store, replaceHold("The ask is held: Gordon could not replace Session ask-gordon with "+
		"template codex, chosen in Settings (creating session ask-gordon: refused): choose another template, "+
		"or fix this one in the routing configuration."))

	other := codexFailure()
	other.Detail = `{"template":"claude","hash":"x","revision":1}`
	stale := codexFailure()
	stale.Detail = `{"template":"codex","hash":"old","revision":1}`
	for name, f := range map[string]store.GlobalSessionFailure{"other template": other, "older content": stale,
		"bad detail": {Detail: "{", LastError: "x"}} {
		t.Run(name, func(t *testing.T) {
			h := managedHarness(codexSession(), &fakeRuntime{}, &fakeGlobal{state: none, failed: true, failure: f})
			expectDeferred(t, h.ex.Execute(context.Background(), untaskedChat(t)), errReplacing, LimitSession)
			expectNotices(t, h.store, replaceHold(
				"The ask is held: Session ask-gordon is being replaced with template codex, chosen in Settings."))
		})
	}
}

// TestChatFailedReplaceReadFailure: a failed read of the last replace
// is an error, not a hold.
func TestChatFailedReplaceReadFailure(t *testing.T) {
	g := &fakeGlobal{state: store.GlobalSession{Template: "codex", Revision: 1}, failErr: errDown}
	h := managedHarness(codexSession(), &fakeRuntime{}, g)
	err := h.ex.Execute(context.Background(), untaskedChat(t))
	if !errors.Is(err, errDown) || !strings.Contains(err.Error(), "global session's last replace") {
		t.Fatalf("err %v, want the read failure", err)
	}
	expectNotices(t, h.store)
}

// TestChatRepickedTemplateIsNotHeld: a Session recorded for an older
// revision of the chosen template (a choice changed and changed back
// before its replace ran) runs the choice: the chat goes through.
func TestChatRepickedTemplateIsNotHeld(t *testing.T) {
	rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
	state := runningCodex()
	state.Revision = 3
	h := managedHarness(codexSession(), rt, &fakeGlobal{state: state})
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err != nil {
		t.Fatal(err)
	}
	if len(h.store.entries) != 1 {
		t.Fatalf("entries %+v, want the reply", h.store.entries)
	}
}

// TestChatRechecksUnderTheLock: a replace queued, or a Session replaced
// or deleted, while the chat waited for the Session's lock holds it
// without posting; a failed read is an error.
func TestChatRechecksUnderTheLock(t *testing.T) {
	replaced := codexSession()
	replaced.Metadata.UID = "u2"
	deleting := codexSession()
	deleting.Metadata.DeletionTimestamp = "2026-12-14T18:00:00Z"
	const gone = "The ask is held: Session ask-gordon was replaced while this ask waited for it."
	for name, tc := range map[string]struct {
		change func(*harness, *fakeGlobal)
		hold   string
	}{
		"replace queued": {func(_ *harness, g *fakeGlobal) { g.open = true },
			"The ask is held: Session ask-gordon is being replaced with template codex, chosen in Settings."},
		"new uid":  {func(h *harness, _ *fakeGlobal) { h.kelos.session = replaced }, gone},
		"deleting": {func(h *harness, _ *fakeGlobal) { h.kelos.session = deleting }, gone},
		"deleted": {func(h *harness, _ *fakeGlobal) {
			h.kelos.getErr = &kelos.Error{Op: "get-session", Status: http.StatusNotFound}
		}, gone},
	} {
		t.Run(name, func(t *testing.T) {
			rt := &fakeRuntime{onMessage: answer("turn-1", StatusCompleted)}
			g := &fakeGlobal{state: runningCodex()}
			h := managedHarness(codexSession(), rt, g)
			h.store.onLock = func() { tc.change(h, g) }
			expectDeferred(t, h.ex.Execute(context.Background(), untaskedChat(t)), errReplacing, LimitSession)
			expectNotices(t, h.store, replaceHold(tc.hold))
			for _, r := range rt.requests {
				if r.Type == reqMessage {
					t.Fatal("the message was posted")
				}
			}
		})
	}

	h := managedHarness(codexSession(), &fakeRuntime{}, &fakeGlobal{state: runningCodex()})
	h.store.onLock = func() { h.kelos.getErr = errDown }
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); !errors.Is(err, errDown) ||
		!strings.Contains(err.Error(), "reading session ask-gordon again") {
		t.Fatalf("err %v, want the read failure", err)
	}
}

// TestChatHeldWhileTheRecordedSessionIsGone: the Session recorded as
// running the choice is gone (a replace to another template deleted it,
// then failed, and the owner chose its template again) while no replace
// is queued yet: the chat is held as being replaced (no attempt
// counted), or with the error of the replace to that template that
// failed for good; a failed read of the row is an error.
func TestChatHeldWhileTheRecordedSessionIsGone(t *testing.T) {
	notFound := &kelos.Error{Op: "get-session", Status: http.StatusNotFound}
	state := runningCodex()
	state.Revision = 3
	for name, tc := range map[string]struct {
		g    *fakeGlobal
		hold string
	}{
		"no failure": {&fakeGlobal{state: state},
			"The ask is held: Session ask-gordon is being replaced with template codex, chosen in Settings."},
		"failed for good": {&fakeGlobal{state: state, failed: true, failure: codexFailure()},
			"The ask is held: Gordon could not replace Session ask-gordon with template codex, chosen in " +
				"Settings (creating session ask-gordon: refused): choose another template, or fix this one in " +
				"the routing configuration."},
	} {
		t.Run(name, func(t *testing.T) {
			h := managedHarness(codexSession(), &fakeRuntime{}, tc.g)
			h.kelos.getErr = notFound
			expectDeferred(t, h.ex.Execute(context.Background(), untaskedChat(t)), errReplacing, LimitSession)
			expectNotices(t, h.store, replaceHold(tc.hold))
		})
	}

	g := &fakeGlobal{state: state}
	h := managedHarness(codexSession(), &fakeRuntime{}, g)
	h.kelos.getErr = notFound
	readErr := errors.New("row down")
	h.ex.Global.Store = &failingState{fakeGlobal: g, err: readErr}
	err := h.ex.Execute(context.Background(), untaskedChat(t))
	if !errors.Is(err, readErr) || !strings.Contains(err.Error(), "global session's choice") {
		t.Fatalf("err %v, want the read failure", err)
	}
}

// TestChatSessionReadFailureIsNotAHold: a managed chat whose Session
// read fails for another reason than not found returns that error as it
// is, without a hold notice or a read of the choice past replacing's.
func TestChatSessionReadFailureIsNotAHold(t *testing.T) {
	g := &failingState{fakeGlobal: &fakeGlobal{state: runningCodex()}, err: errors.New("row read")}
	h := managedHarness(codexSession(), &fakeRuntime{}, g.fakeGlobal)
	h.ex.Global.Store = g
	h.kelos.getErr = errDown
	if err := h.ex.Execute(context.Background(), untaskedChat(t)); err != errDown {
		t.Fatalf("err %v, want %v itself", err, errDown)
	}
	expectNotices(t, h.store)
	if g.calls != 1 {
		t.Errorf("choice read %d times, want 1 (replacing's only)", g.calls)
	}
}

// failingState fails the row's read from its second call: the first is
// replacing's, which lets the chat reach the Session.
type failingState struct {
	*fakeGlobal
	err   error
	calls int
}

func (f *failingState) GlobalSessionState(ctx context.Context) (store.GlobalSession, error) {
	f.calls++
	if f.calls > 1 {
		return store.GlobalSession{}, f.err
	}
	return f.fakeGlobal.GlobalSessionState(ctx)
}
