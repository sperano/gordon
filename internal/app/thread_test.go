package app

import (
	"log/slog"
	"testing"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// TestThreadsAreReadFromGordon: the router's state reader and the
// task lifecycle executor read a task's messages from Gordon's transcript, as
// Gordon's configured user's, and the writer records its notices and
// keeps its ntfy sends in Gordon's store.
func TestThreadsAreReadFromGordon(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults()}
	cfg.Routing.Policy.ServiceUser = "gordon-cole"
	s := &store.Store{}
	want := transcript.Thread{Store: s, Service: "gordon-cole"}
	p := processor(cfg, s, metrics.New(), slog.New(slog.DiscardHandler), &worker.Limiter{},
		upstream.GitHub{}, nil)
	if got := p.State.Thread; got != worker.ThreadReader(want) {
		t.Errorf("state reader's thread %#v, want %#v", got, want)
	}
	vk := taskExecutor(cfg, s, nil, nil)
	if got := vk.Thread; got != lifecycle.Thread(thread{want, s}) {
		t.Errorf("writer's thread %#v, want the transcript's over the store", got)
	}
	if got := vk.Sends; got != lifecycle.NtfySends(s) {
		t.Errorf("writer's ntfy sends %#v, want the store", got)
	}
}
