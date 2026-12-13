package app

import (
	"log/slog"
	"testing"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/fonderie"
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
			AskSession: &profile.AskSession{Name: "session-example", Variant: "claude-opus"}}}}}
	pr, err := podReader(cfg, nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := pr.(*pods.Reader)
	if !ok {
		t.Fatalf("podReader() = %T; want *pods.Reader", pr)
	}
	want := pods.Session{Project: "example", Variant: "claude-opus"}
	if r.Namespace != "agents" || len(r.Sessions) != 1 || r.Sessions["session-example"] != want {
		t.Fatalf("reader of %q with sessions %+v; want agents and %+v", r.Namespace, r.Sessions, want)
	}
}

// TestPodsWithBuilds: a pods reader describes image builds from the
// relay; without a relay or a reader nothing changes.
func TestPodsWithBuilds(t *testing.T) {
	relay := fonderie.NewRelay(&fonderie.Client{BaseURL: "http://fonderie.example"}, nil, nil)
	r := &pods.Reader{}
	podsWithBuilds(r, nil)
	if r.Builds != nil {
		t.Fatalf("Builds without a relay = %v; want nil", r.Builds)
	}
	podsWithBuilds(r, relay)
	if r.Builds != pods.Builds(relay) {
		t.Fatalf("Builds = %v; want the relay", r.Builds)
	}
	podsWithBuilds(nil, relay) // no reader: no panic
}
