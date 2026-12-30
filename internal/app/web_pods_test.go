package app

import (
	"log/slog"
	"testing"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/pods"
	"github.com/sperano/gordon/internal/profile"
)

// TestPodReaderOffWithoutPodsConfig: no namespace, no reader (the page off).
func TestPodReaderOffWithoutPodsConfig(t *testing.T) {
	pr, err := podReader(config.Web{}, nil, nil)
	if err != nil || pr != nil {
		t.Fatalf("podReader() = %v, %v; want nil, nil", pr, err)
	}
}

// TestPodReaderReadsTheConfiguredNamespace: the reader reads the
// configured namespace and knows the routing's ask Sessions.
func TestPodReaderReadsTheConfiguredNamespace(t *testing.T) {
	cfg := config.Web{Pods: &config.Pods{Namespace: "agents", APIURL: "https://api.example:6443"},
		Routing: profile.Config{Projects: []profile.Project{{Name: "example",
			AskSession: &profile.AskSession{Name: "session-example", Variant: "claude-opus"}}},
			GlobalSession: &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat"}}}}
	pr, err := podReader(cfg, nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := pr.(*pods.Reader)
	if !ok {
		t.Fatalf("podReader() = %T; want *pods.Reader", pr)
	}
	want := pods.Session{Project: "example", Variant: "claude-opus"}
	if r.Namespace != "agents" || len(r.Sessions) != 2 ||
		r.Sessions["session-example"] != want || r.Sessions["global-chat"] != (pods.Session{Global: true}) {
		t.Fatalf("reader of %q with sessions %+v; want agents and %+v", r.Namespace, r.Sessions, want)
	}
}

// TestPodsWithBuilds: a pods reader describes image builds from the
// store; without the API or a reader nothing changes.
func TestPodsWithBuilds(t *testing.T) {
	s := &graphtest.Store{}
	r := &pods.Reader{}
	podsWithBuilds(r, nil)
	if r.Builds != nil {
		t.Fatalf("Builds without the API = %v; want nil", r.Builds)
	}
	podsWithBuilds(r, s)
	if r.Builds != pods.Builds(s) {
		t.Fatalf("Builds = %v; want the store", r.Builds)
	}
	podsWithBuilds(nil, s) // no reader: no panic
}
