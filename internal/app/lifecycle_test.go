package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

func TestTaskMessages(t *testing.T) {
	srv := kelostest.New(route.KelosNamespace)
	defer srv.Close()
	k := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	srv.Put(kelos.Task{Metadata: kelos.Metadata{Name: "failed"}, Status: &kelos.Status{Phase: kelos.PhaseFailed, Message: "backoff limit"}})
	srv.Put(kelos.Task{Metadata: kelos.Metadata{Name: "fresh"}})
	read := taskMessages(k)
	for name, want := range map[string]string{"failed": "backoff limit", "fresh": "", "gone": ""} {
		if got, err := read(context.Background(), name); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, want)
		}
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer down.Close()
	k.BaseURL = down.URL
	var kerr *kelos.Error
	if got, err := read(context.Background(), "failed"); !errors.As(err, &kerr) || kerr.Status != http.StatusServiceUnavailable || got != "" {
		t.Errorf("Kelos unavailable: %q, %v, want the HTTP 503 error", got, err)
	}
}

func TestTaskLimits(t *testing.T) {
	srv := kelostest.New(route.KelosNamespace)
	defer srv.Close()
	k := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	srv.Put(kelos.Task{Metadata: kelos.Metadata{Name: "stopped"}, Status: &kelos.Status{Phase: kelos.PhaseFailed,
		Results: map[string]string{kelos.ResultLimitType: "weekly"}}})
	srv.Put(kelos.Task{Metadata: kelos.Metadata{Name: "fresh"}})
	read := taskLimits(k)
	for name, want := range map[string]string{"stopped": "weekly", "fresh": "", "gone": ""} {
		if got, err := read(context.Background(), name); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, want)
		}
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer down.Close()
	k.BaseURL = down.URL
	var kerr *kelos.Error
	if got, err := read(context.Background(), "stopped"); !errors.As(err, &kerr) || kerr.Status != http.StatusServiceUnavailable || got != "" {
		t.Errorf("Kelos unavailable: %q, %v, want the HTTP 503 error", got, err)
	}
}

// TestTaskExecutorIsAlwaysRegistered: the task lifecycle executor performs
// each of its kinds, the retired project-status among them, with no Vikunja
// token or URL configured, and is the only executor of project-status.
func TestTaskExecutorIsAlwaysRegistered(t *testing.T) {
	cfg := config.Worker{Routing: profile.Defaults()}
	out := map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, nil, nil, nil)
	for _, kind := range taskKinds {
		byProvider, ok := out[kind].(worker.ByProvider)
		if !ok {
			t.Fatalf("%s executor %T, want one routed by provider", kind, out[kind])
		}
		if _, ok := byProvider.Executors[upstream.ProviderVikunja].(*lifecycle.Executor); !ok {
			t.Errorf("%s executors %+v, want the task lifecycle executor", kind, byProvider.Executors)
		}
	}
	if byProvider := out[action.ProjectStatus].(worker.ByProvider); len(byProvider.Executors) != 1 {
		t.Fatalf("project-status executors %+v, want the lifecycle executor alone", byProvider.Executors)
	}
}
