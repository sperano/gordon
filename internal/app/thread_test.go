package app

import (
	"log/slog"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

func TestProcessorTakesResourceChoicesFromDispatch(t *testing.T) {
	cfg := config.Worker{Routing: profile.Defaults()}
	p := processor(cfg, nil, metrics.New(), slog.New(slog.DiscardHandler), &worker.Limiter{}, upstream.Vikunja{},
		upstream.GitHub{}, nil)
	if p.Router.Cores != nil || p.Router.Memory != nil {
		t.Fatalf("router choices = %v, %v without Kelos config; want nil", p.Router.Cores, p.Router.Memory)
	}

	cores := map[string]int{"cores:8": 8}
	memory := map[string]string{"memory:16": "16Gi"}
	cfg.Kelos = &config.Kelos{Dispatch: dispatch.Config{CoreLabels: cores, MemoryLabels: memory}}
	p = processor(cfg, nil, metrics.New(), slog.New(slog.DiscardHandler), &worker.Limiter{}, upstream.Vikunja{},
		upstream.GitHub{}, nil)
	if !reflect.DeepEqual(p.Router.Cores, cores) || !reflect.DeepEqual(p.Router.Memory, memory) {
		t.Fatalf("router choices = %v, %v; want %v, %v", p.Router.Cores, p.Router.Memory, cores, memory)
	}
}

// TestThreadsAreReadFromGordon: the router's state reader and the
// Vikunja writer read a task's messages from Gordon's transcript, as
// Gordon's configured user's, and the writer records its notices and
// keeps its ntfy sends in Gordon's store.
func TestThreadsAreReadFromGordon(t *testing.T) {
	cfg := config.Worker{Routing: profile.Defaults()}
	cfg.Routing.Policy.VikunjaServiceUser = "gordon-cole"
	cfg.Lifecycle.WriteTokenFile = "w"
	s := &store.Store{}
	want := transcript.Thread{Store: s, Service: "gordon-cole"}
	p := processor(cfg, s, metrics.New(), slog.New(slog.DiscardHandler), &worker.Limiter{}, upstream.Vikunja{},
		upstream.GitHub{}, nil)
	if got := p.State.Thread; got != worker.ThreadReader(want) {
		t.Errorf("state reader's thread %#v, want %#v", got, want)
	}
	vk := vikunjaExecutor(cfg, s, nil, nil, nil, nil)
	if got := vk.Thread; got != lifecycle.Thread(thread{want, s}) {
		t.Errorf("writer's thread %#v, want the transcript's over the store", got)
	}
	if got := vk.Sends; got != lifecycle.NtfySends(s) {
		t.Errorf("writer's ntfy sends %#v, want the store", got)
	}
}
