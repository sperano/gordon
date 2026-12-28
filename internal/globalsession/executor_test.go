package globalsession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile"
)

const busyDelay = 7 * time.Second

func executor(t *testing.T, st *fakeStore) (*Executor, *kelosServer) {
	t.Helper()
	srv, c := server(t)
	return &Executor{Kelos: c, Store: st, Global: global(), BusyDelay: busyDelay}, &kelosServer{srv}
}

func expectWait(t *testing.T, err, reason error) {
	t.Helper()
	if err != outcome.Deferred(reason, LimitSession, busyDelay) { //nolint:errorlint // the exact deferral
		t.Fatalf("err = %v, want deferred %v", err, reason)
	}
}

func replaceOf(st *fakeStore, previous string) action.Action {
	return Action(ns, global(), Desired(global(), st.state), previous)
}

// TestReplaceCreatesAMissingSession: with no Session and no claim, the
// chosen template's Session is created, labelled and annotated, and
// recorded as running.
func TestReplaceCreatesAMissingSession(t *testing.T) {
	st := &fakeStore{state: storeState("codex", 3)}
	ex, srv := executor(t, st)
	a := replaceOf(st, "")
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	s, obj, ok := srv.Session("global-chat")
	if !ok {
		t.Fatal("no Session created")
	}
	want := map[string]any{"name": "global-chat", "namespace": ns, "uid": s.Metadata.UID,
		"labels":      map[string]any{ManagedLabel: "true"},
		"annotations": map[string]any{TemplateAnnotation: "codex", HashAnnotation: Hash(codex()), RevisionAnnotation: "3"}}
	if !reflect.DeepEqual(obj["metadata"], want) || !reflect.DeepEqual(obj["spec"],
		map[string]any{"worker": map[string]any{"type": "codex"}}) {
		t.Fatalf("created %v", obj)
	}
	if !st.state.Running || st.state.RunningTemplate != "codex" || st.state.RunningRevision != 3 ||
		st.state.RunningUID != s.Metadata.UID {
		t.Fatalf("recorded %+v", st.state)
	}
	if !reflect.DeepEqual(st.locked, []string{"kelos-session/kelos-agents/global-chat"}) {
		t.Fatalf("locked %v", st.locked)
	}
}

// TestReplaceSwapsTheSession: another template's Session is deleted by
// its UID and the replace waits until it and its claim are gone, then
// creates the chosen one.
func TestReplaceSwapsTheSession(t *testing.T) {
	st := &fakeStore{state: storeState("codex", 1)}
	ex, srv := executor(t, st)
	srv.HoldSessionDeletes()
	old, _ := Render(global(), claude(), 0)
	srv.PutSession(old)
	srv.PutClaim("workspace-global-chat-0")
	a := replaceOf(st, "session-uid-1")
	expectWait(t, ex.Execute(ctx, a), errReplacing)
	if d, uids := srv.SessionDeletes(), srv.SessionDeleteUIDs(); len(d) != 1 || !reflect.DeepEqual(uids, []string{"session-uid-1"}) {
		t.Fatalf("deletes %v with UIDs %v, want one with the UID read", d, uids)
	}
	if runs, want := srv.SessionDryRuns(), withNamespace(Render(global(), codex(), 1)); len(runs) != 1 ||
		!reflect.DeepEqual(runs[0], want) {
		t.Fatalf("dry runs %v, want one of %v", runs, want)
	}
	expectWait(t, ex.Execute(ctx, a), errTerminating)
	srv.ReapSession("global-chat")
	expectWait(t, ex.Execute(ctx, a), errClaim)
	srv.RemoveClaim("workspace-global-chat-0")
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	s, _, _ := srv.Session("global-chat")
	if s.Metadata.Annotations[TemplateAnnotation] != "codex" || st.state.RunningUID != s.Metadata.UID ||
		len(srv.SessionDeletes()) != 1 {
		t.Fatalf("after the swap: %+v, %+v", s.Metadata, st.state)
	}
}

// TestReplaceKeepsAMatchingSession: a Session already created from the
// template (a create whose answer was lost) is recorded, not replaced.
func TestReplaceKeepsAMatchingSession(t *testing.T) {
	st := &fakeStore{state: storeState("claude", 2)}
	ex, srv := executor(t, st)
	obj, _ := Render(global(), claude(), 1)
	srv.PutSession(obj)
	if err := ex.Execute(ctx, replaceOf(st, "")); err != nil {
		t.Fatal(err)
	}
	if len(srv.SessionDeletes()) != 0 || len(srv.SessionCreates()) != 0 {
		t.Fatalf("writes: deletes %v, creates %d", srv.SessionDeletes(), len(srv.SessionCreates()))
	}
	if st.state.RunningTemplate != "claude" || st.state.RunningRevision != 2 || st.state.RunningUID != "session-uid-1" {
		t.Fatalf("recorded %+v", st.state)
	}
}

// TestReplaceReplacesAChangedTemplate: a Session of the chosen template
// as it was before a configuration change is replaced.
func TestReplaceReplacesAChangedTemplate(t *testing.T) {
	st := &fakeStore{state: storeState("claude", 0)}
	ex, srv := executor(t, st)
	before := claude()
	before.RefreshCommand = nil
	obj, _ := Render(global(), before, 0)
	srv.PutSession(obj)
	expectWait(t, ex.Execute(ctx, replaceOf(st, "")), errReplacing)
	if d := srv.SessionDeletes(); len(d) != 1 {
		t.Fatalf("deletes %v", d)
	}
}

// TestReplaceSuperseded: an action for a choice the owner changed since
// is done with no write.
func TestReplaceSuperseded(t *testing.T) {
	st := &fakeStore{state: storeState("claude", 1)}
	ex, srv := executor(t, st)
	a := replaceOf(st, "")
	st.state = storeState("codex", 2)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if len(srv.SessionCreates()) != 0 || st.records != 0 {
		t.Fatalf("superseded replace wrote: creates %d, records %d", len(srv.SessionCreates()), st.records)
	}
}

// TestReplaceAfterARevertedChoice: a choice changed and changed back
// keeps its action: the template and hash are the same. The other
// template's action, queued in between, is superseded.
func TestReplaceAfterARevertedChoice(t *testing.T) {
	st := &fakeStore{state: storeState("claude", 1)}
	ex, srv := executor(t, st)
	a := replaceOf(st, "")
	st.state = storeState("codex", 2)
	between := replaceOf(st, "")
	st.state = storeState("claude", 3)
	if err := ex.Execute(ctx, between); err != nil || len(srv.SessionCreates()) != 0 {
		t.Fatalf("the reverted choice's action = %v, creates %d; want done with no write", err,
			len(srv.SessionCreates()))
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if len(srv.SessionCreates()) != 1 || st.state.RunningRevision != 3 {
		t.Fatalf("creates %d, state %+v", len(srv.SessionCreates()), st.state)
	}
}

// TestReplaceCreateFailures: no create failure is permanent: a refused
// one (the guard not admitting the template yet) is retried like an
// unavailable API, and a name taken waits.
func TestReplaceCreateFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		taken  bool
	}{
		{"refused", http.StatusForbidden, false},
		{"invalid", http.StatusUnprocessableEntity, false},
		{"unavailable", http.StatusServiceUnavailable, false},
		{"taken", http.StatusConflict, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeStore{state: storeState("claude", 0)}
			ex, srv := executor(t, st)
			srv.FailSessionCreates(tc.status)
			err := ex.Execute(ctx, replaceOf(st, ""))
			switch {
			case tc.taken:
				expectWait(t, err, errTaken)
			case err == nil || outcome.IsPermanent(err) || isDeferred(err) ||
				!strings.HasPrefix(err.Error(), "creating session global-chat: kelos create-session: HTTP "):
				t.Fatalf("err = %v, want a retried create failure", err)
			}
			if st.records != 0 {
				t.Fatalf("a failed create was recorded: %+v", st.state)
			}
		})
	}
}

// TestReplaceRetriesARefusedCreate: a create the guard refuses once,
// then admits, ends with the Session created and recorded.
func TestReplaceRetriesARefusedCreate(t *testing.T) {
	st := &fakeStore{state: storeState("claude", 4)}
	ex, srv := executor(t, st)
	srv.FailSessionCreates(http.StatusForbidden)
	a := replaceOf(st, "")
	if err := ex.Execute(ctx, a); err == nil || outcome.IsPermanent(err) {
		t.Fatalf("refused create = %v, want a retried failure", err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	s, _, ok := srv.Session("global-chat")
	if !ok || len(srv.SessionCreates()) != 2 || st.state.RunningUID != s.Metadata.UID ||
		st.state.RunningTemplate != "claude" || st.state.RunningRevision != 4 {
		t.Fatalf("after the retry: stored %v, creates %d, state %+v", ok, len(srv.SessionCreates()), st.state)
	}
}

// TestReplaceKeepsTheSessionTheGuardWouldNotReplace: while a dry run
// of the new Session's create fails (refused by the guard, or the API
// unavailable), the running Session is not deleted and the attempt
// fails, to be retried; once admitted, the swap goes ahead.
func TestReplaceKeepsTheSessionTheGuardWouldNotReplace(t *testing.T) {
	for _, tc := range []struct {
		status int
		reason string
	}{{http.StatusForbidden, "Forbidden"}, {http.StatusServiceUnavailable, "ServiceUnavailable"}} {
		t.Run(tc.reason, func(t *testing.T) {
			st := &fakeStore{state: storeState("codex", 1)}
			ex, srv := executor(t, st)
			old, _ := Render(global(), claude(), 0)
			srv.PutSession(old)
			srv.FailSessionDryRuns(tc.status)
			a := replaceOf(st, "")
			err := ex.Execute(ctx, a)
			want := fmt.Sprintf("dry-run creating session global-chat, kept until it is admitted: "+
				"kelos dry-run-create-session: HTTP %d %s: injected dry-run refusal", tc.status, tc.reason)
			if err == nil || outcome.IsPermanent(err) || isDeferred(err) || err.Error() != want {
				t.Fatalf("err = %v, want %q, retried", err, want)
			}
			if _, _, ok := srv.Session("global-chat"); !ok || len(srv.SessionDeletes()) != 0 ||
				len(srv.SessionCreates()) != 0 || st.records != 0 {
				t.Fatalf("refused dry run wrote: stored %v, deletes %v, creates %d, records %d", ok,
					srv.SessionDeletes(), len(srv.SessionCreates()), st.records)
			}
			expectWait(t, ex.Execute(ctx, a), errReplacing)
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if s, _, _ := srv.Session("global-chat"); s.Metadata.Annotations[TemplateAnnotation] != "codex" {
				t.Fatalf("after the admitted swap: %+v", s.Metadata)
			}
		})
	}
}

// TestReplaceKeepsTheSessionItCannotRender: a chosen template whose
// Session cannot be rendered is refused for good before the running
// Session is touched: no dry run, no delete, no create, nothing
// recorded, the old Session still there.
func TestReplaceKeepsTheSessionItCannotRender(t *testing.T) {
	st := &fakeStore{state: storeState("codex", 1)}
	ex, srv := executor(t, st)
	broken := codex()
	broken.Spec = json.RawMessage(`[]`)
	ex.Global.Templates = []profile.SessionTemplate{claude(), broken}
	old, _ := Render(global(), claude(), 0)
	srv.PutSession(old)
	a := Action(ns, ex.Global, Desired(ex.Global, st.state), "")
	err := ex.Execute(ctx, a)
	want := "permanent: template codex spec: json: cannot unmarshal array into Go value of type map[string]interface {}"
	if !outcome.IsPermanent(err) || err.Error() != want {
		t.Fatalf("err = %v, want permanent %q", err, want)
	}
	s, _, ok := srv.Session("global-chat")
	if !ok || s.Metadata.Annotations[TemplateAnnotation] != "claude" || len(srv.SessionDryRuns()) != 0 ||
		len(srv.SessionDeletes()) != 0 || len(srv.SessionCreates()) != 0 || st.records != 0 {
		t.Fatalf("unrenderable replace wrote: stored %v %+v, dry runs %d, deletes %v, creates %d, records %d",
			ok, s.Metadata, len(srv.SessionDryRuns()), srv.SessionDeletes(), len(srv.SessionCreates()), st.records)
	}
}

// withNamespace is a rendered Session as the client posts it, decoded
// from JSON as the fake records it.
func withNamespace(obj map[string]any, _ error) map[string]any {
	obj["apiVersion"], obj["kind"] = kelos.APIVersion, kelos.KindSession
	obj["metadata"].(map[string]any)["namespace"] = ns
	raw, _ := json.Marshal(obj)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func isDeferred(err error) bool {
	_, ok := outcome.AsDeferral(err)
	return ok
}

// TestReplaceDeleteConflictWaits: a Session recreated between the read
// and the delete is read again on the next attempt.
func TestReplaceDeleteConflictWaits(t *testing.T) {
	st := &fakeStore{state: storeState("codex", 1)}
	ex := &Executor{Kelos: conflicting{}, Store: st, Global: global(), BusyDelay: busyDelay}
	expectWait(t, ex.Execute(ctx, replaceOf(st, "")), errReplacing)
}

func TestReplaceRefusesBadActions(t *testing.T) {
	st := &fakeStore{state: storeState("claude", 0)}
	ex, _ := executor(t, st)
	bad := action.New(action.ReplaceGlobalSession, action.KelosSession(ns, "global-chat"), "x")
	bad.Detail = "{"
	if err := ex.Execute(ctx, bad); !outcome.IsPermanent(err) {
		t.Fatalf("bad detail = %v, want permanent", err)
	}
	ex.Global.Templates = nil
	if err := ex.Execute(ctx, replaceOf(st, "")); !outcome.IsPermanent(err) {
		t.Fatalf("no templates = %v, want permanent", err)
	}
	if applied, err := ex.Recover(ctx, bad); applied || err != nil {
		t.Fatalf("Recover = %v, %v", applied, err)
	}
}

// conflicting is a Kelos API whose Session is another template's and
// whose delete always loses the race.
type conflicting struct{}

func (conflicting) GetSession(context.Context, string) (kelos.Session, error) {
	var s kelos.Session
	s.Metadata.UID = "u1"
	return s, nil
}
func (conflicting) CreateSession(context.Context, map[string]any) (kelos.Session, error) {
	return kelos.Session{}, errors.New("unexpected create")
}
func (conflicting) DryRunCreateSession(context.Context, map[string]any) error { return nil }
func (conflicting) DeleteSession(context.Context, string, string) error {
	return &kelos.Error{Op: "delete-session", Status: http.StatusConflict, Reason: "Conflict"}
}
func (conflicting) ClaimExists(context.Context, string) (bool, error) { return false, nil }
