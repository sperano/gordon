package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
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

func TestResolveAutoAssignUsers(t *testing.T) {
	requestErrors := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/3/projectusers" || r.URL.Query().Get("s") != "claude-opus" ||
			r.Header.Get("Authorization") != "Bearer write-token" {
			requestErrors <- "request " + r.URL.Path + "?" + r.URL.RawQuery + " auth " + r.Header.Get("Authorization")
		}
		_, _ = w.Write([]byte(`[{"id":7,"username":"claude-opus"}]`))
	}))
	defer srv.Close()
	cfg := config.Worker{VikunjaURL: srv.URL, UpstreamTimeout: time.Second,
		Lifecycle: config.Lifecycle{WriteTokenFile: writeFile(t, t.TempDir(), "w", "write-token")},
		Routing: profile.Config{Projects: []profile.Project{{Name: "hollingsworth", VikunjaID: 3,
			AutoAssignVariant: "claude-opus"}}}}
	got, err := resolveAutoAssignUsers(context.Background(), cfg)
	if err != nil || got[3] != 7 || len(got) != 1 {
		t.Fatalf("users %v, err %v", got, err)
	}
	select {
	case requestError := <-requestErrors:
		t.Fatal(requestError)
	default:
	}
}

func TestResolveAutoAssignUsersRefusesUnknownUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	cfg := config.Worker{VikunjaURL: srv.URL, UpstreamTimeout: time.Second,
		Lifecycle: config.Lifecycle{WriteTokenFile: writeFile(t, t.TempDir(), "w", "write-token")},
		Routing: profile.Config{Projects: []profile.Project{{Name: "hollingsworth", VikunjaID: 3,
			AutoAssignVariant: "missing"}}}}
	_, err := resolveAutoAssignUsers(context.Background(), cfg)
	if err == nil || !strings.Contains(err.Error(), `auto-assign user "missing" has no access to project hollingsworth`) {
		t.Fatalf("error %v", err)
	}
}

func TestResolveAutoAssignUsersReturnsUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	cfg := config.Worker{VikunjaURL: srv.URL, UpstreamTimeout: time.Second,
		Lifecycle: config.Lifecycle{WriteTokenFile: writeFile(t, t.TempDir(), "w", "write-token")},
		Routing: profile.Config{Projects: []profile.Project{{Name: "hollingsworth", VikunjaID: 3,
			AutoAssignVariant: "claude-opus"}}}}
	_, err := resolveAutoAssignUsers(context.Background(), cfg)
	if err == nil || !strings.Contains(err.Error(), "resolve auto-assign user for project hollingsworth") {
		t.Fatalf("error %v", err)
	}
}

func TestResolveAutoAssignUsersWithoutWriteTokenSkipsReads(t *testing.T) {
	cfg := config.Worker{Routing: profile.Config{Projects: []profile.Project{{Name: "hollingsworth", VikunjaID: 3,
		AutoAssignVariant: "claude-opus"}}}}
	got, err := resolveAutoAssignUsers(context.Background(), cfg)
	if err != nil || len(got) != 0 {
		t.Fatalf("users %v, err %v, want no users and no error", got, err)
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

// TestTaskSyncerFollowsItsInterval: the task sync is off with its
// interval and otherwise writes the store with the routing configuration,
// and the dispatch file's cores and memory choices when there is one.
func TestTaskSyncerFollowsItsInterval(t *testing.T) {
	cfg := config.Worker{Routing: profile.Defaults()}
	s := &store.Store{}
	if ts := taskSyncer(cfg, s, upstream.Vikunja{}, nil, discardLog()); ts != nil {
		t.Fatalf("task syncer %+v with its interval off", ts)
	}
	cfg.Lifecycle.TaskSyncInterval = time.Minute
	ts := taskSyncer(cfg, s, upstream.Vikunja{}, nil, discardLog())
	if ts == nil || ts.Store != s || ts.Config.Version != cfg.Routing.Version || len(ts.Config.Projects) != len(cfg.Routing.Projects) {
		t.Fatalf("task syncer %+v, want the store and the routing configuration", ts)
	}
	if ts.Choices.Cores != nil || ts.Choices.Memory != nil {
		t.Fatalf("task syncer choices %+v without a dispatch file, want none", ts.Choices)
	}
	cores, memory := map[string]int{"cores:8": 8}, map[string]string{"memory:16": "16Gi"}
	cfg.Kelos = &config.Kelos{Dispatch: dispatch.Config{CoreLabels: cores, MemoryLabels: memory}}
	ts = taskSyncer(cfg, s, upstream.Vikunja{}, nil, discardLog())
	if !reflect.DeepEqual(ts.Choices.Cores, cores) || !reflect.DeepEqual(ts.Choices.Memory, memory) {
		t.Fatalf("task syncer choices %+v, want the dispatch file's cores:8 and memory:16", ts.Choices)
	}
}

// TestVikunjaExecutorTakesTheStatusProjection: the Vikunja writer
// performs project-status, the only executor registered for it.
func TestVikunjaExecutorTakesTheStatusProjection(t *testing.T) {
	cfg := config.Worker{Routing: profile.Defaults(), Lifecycle: config.Lifecycle{WriteTokenFile: "/token"}}
	out := map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, nil, nil, nil, nil, nil)
	byProvider, ok := out[action.ProjectStatus].(worker.ByProvider)
	if !ok || len(byProvider.Executors) != 1 {
		t.Fatalf("project-status executors %+v, want the Vikunja writer alone", out[action.ProjectStatus])
	}
	if _, ok := byProvider.Executors[upstream.ProviderVikunja].(*lifecycle.Executor); !ok {
		t.Fatalf("project-status executors %+v, want the Vikunja writer", byProvider.Executors)
	}
}
