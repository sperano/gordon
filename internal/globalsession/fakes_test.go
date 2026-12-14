package globalsession

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

const ns = "kelos-agents"

var ctx = context.Background()

// fakeStore is the global Session's row and queue in memory.
type fakeStore struct {
	mu      sync.Mutex
	state   store.GlobalSession
	queued  []action.Action
	open    bool
	locked  []string
	records int
}

func (f *fakeStore) GlobalSessionState(context.Context) (store.GlobalSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, nil
}

func (f *fakeStore) RecordGlobalSession(_ context.Context, template string, revision int64, uid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records++
	f.state.Running, f.state.RunningTemplate, f.state.RunningRevision, f.state.RunningUID = true, template, revision, uid
	return nil
}

func (f *fakeStore) WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error {
	f.mu.Lock()
	f.locked = append(f.locked, target)
	f.mu.Unlock()
	return fn(ctx)
}

func (f *fakeStore) GlobalSessionActionOpen(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.open, nil
}

func (f *fakeStore) QueueGlobalSessionAction(_ context.Context, a action.Action) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queued = append(f.queued, a)
	return nil
}

func claude() profile.SessionTemplate {
	return profile.SessionTemplate{Name: "claude", Variant: "claude-opus", Labels: map[string]string{"app": "chat"},
		Annotations: map[string]string{"note": "x"}, Spec: json.RawMessage(`{"worker": {"type": "claude-code"}}`),
		RefreshCommand: []string{"refresh"}}
}

func codex() profile.SessionTemplate {
	return profile.SessionTemplate{Name: "codex", Variant: "gpt-sol", Spec: json.RawMessage(`{"worker":{"type":"codex"}}`)}
}

func global() profile.GlobalSession {
	return profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat"},
		Templates: []profile.SessionTemplate{claude(), codex()}}
}

func server(t *testing.T) (*kelostest.Server, *kelos.Client) {
	t.Helper()
	srv := kelostest.New(ns)
	t.Cleanup(srv.Close)
	return srv, &kelos.Client{BaseURL: srv.URL, Namespace: ns, HTTP: srv.Client()}
}

// kelosServer is the fake API, with its test helpers.
type kelosServer struct{ *kelostest.Server }

func storeState(template string, revision int64) store.GlobalSession {
	return store.GlobalSession{Template: template, Revision: revision}
}
