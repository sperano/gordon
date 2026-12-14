package globalsession

import (
	"testing"

	"github.com/sperano/gordon/internal/profile"
)

func pass(t *testing.T, st *fakeStore) (*Pass, *kelosServer) {
	t.Helper()
	srv, c := server(t)
	g := global()
	return &Pass{Store: st, Kelos: c, Global: &g, Namespace: ns}, &kelosServer{srv}
}

// TestPassQueuesAMissingSession: with no Session (the worker's start
// after the handover), a replace of the chosen template is queued,
// keyed by the choice, the template and no Session.
func TestPassQueuesAMissingSession(t *testing.T) {
	st := &fakeStore{state: storeState("", 0)}
	p, _ := pass(t, st)
	if err := p.Once(ctx); err != nil {
		t.Fatal(err)
	}
	want := "replace-global-session:kelos-session/kelos-agents/global-chat:0/claude/" + Hash(claude()) + "/none"
	if len(st.queued) != 1 || st.queued[0].Key != want ||
		st.queued[0].Detail != `{"template":"claude","hash":"`+Hash(claude())+`","revision":0}` {
		t.Fatalf("queued %+v, want key %s", st.queued, want)
	}
}

// TestPassRecordsAMatchingSession: the chosen template's Session is
// recorded as running; nothing is queued.
func TestPassRecordsAMatchingSession(t *testing.T) {
	st := &fakeStore{state: storeState("codex", 4)}
	p, srv := pass(t, st)
	obj, _ := Render(global(), codex(), 3)
	srv.PutSession(obj)
	if err := p.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if len(st.queued) != 0 || st.state.RunningTemplate != "codex" || st.state.RunningRevision != 4 ||
		st.state.RunningUID != "session-uid-1" {
		t.Fatalf("queued %v, state %+v", st.queued, st.state)
	}
}

// TestPassQueuesASwap: a new choice queues a replace keyed by the
// Session last seen running.
func TestPassQueuesASwap(t *testing.T) {
	st := &fakeStore{state: storeState("codex", 1)}
	st.state.Running, st.state.RunningTemplate, st.state.RunningUID = true, "claude", "session-uid-1"
	p, srv := pass(t, st)
	obj, _ := Render(global(), claude(), 0)
	srv.PutSession(obj)
	if err := p.Once(ctx); err != nil {
		t.Fatal(err)
	}
	want := "replace-global-session:kelos-session/kelos-agents/global-chat:1/codex/" + Hash(codex()) + "/session-uid-1"
	if len(st.queued) != 1 || st.queued[0].Key != want {
		t.Fatalf("queued %+v, want %s", st.queued, want)
	}
}

// TestPassQueuesForATerminatingSession: a matching Session being
// deleted (by someone else) is replaced.
func TestPassQueuesForATerminatingSession(t *testing.T) {
	st := &fakeStore{state: storeState("claude", 0)}
	p, srv := pass(t, st)
	srv.HoldSessionDeletes()
	obj, _ := Render(global(), claude(), 0)
	srv.PutSession(obj)
	s, _, _ := srv.Session("global-chat")
	if err := p.Kelos.(Kelos).DeleteSession(ctx, "global-chat", s.Metadata.UID); err != nil {
		t.Fatal(err)
	}
	if err := p.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if len(st.queued) != 1 || st.records != 0 {
		t.Fatalf("queued %v, records %d", st.queued, st.records)
	}
}

// TestPassIdles: the pass waits for an open replace, and does nothing
// without templates.
func TestPassIdles(t *testing.T) {
	st := &fakeStore{state: storeState("", 0), open: true}
	p, _ := pass(t, st)
	if err := p.Once(ctx); err != nil || len(st.queued) != 0 {
		t.Fatalf("with an open replace: %v, queued %v", err, st.queued)
	}
	st.open = false
	p.Global = &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat", Variant: "claude-opus"}}
	if err := p.Once(ctx); err != nil || len(st.queued) != 0 {
		t.Fatalf("unmanaged: %v, queued %v", err, st.queued)
	}
	p.Global = nil
	if err := p.Once(ctx); err != nil || len(st.queued) != 0 {
		t.Fatalf("no global session: %v, queued %v", err, st.queued)
	}
}
