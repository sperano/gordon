package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/runstream"
	"github.com/sperano/gordon/internal/store"
)

func runEventsConfig(t *testing.T) config.Worker {
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("fabricated"), 0o600); err != nil {
		t.Fatal(err)
	}
	return config.Worker{ID: "w1", LeaseTTL: 2 * time.Minute,
		Kelos:     &config.Kelos{APIURL: "https://kubernetes.example", TokenFile: token},
		Lifecycle: config.Lifecycle{LucarneCluster: "hollingsworth"},
		RunEvents: config.RunEvents{On: true, Followers: 3, Retention: time.Hour}}
}

// TestRunEventsReadThePodsWhenOn: no follower while the run events are
// off; on, one reading the run links' cluster and namespace through a
// hub, bounded by the configuration.
func TestRunEventsReadThePodsWhenOn(t *testing.T) {
	s, m := &store.Store{}, metrics.New()
	cfg := runEventsConfig(t)
	cfg.RunEvents.On = false
	if re, hub, err := runEvents(cfg, s, m, discardLog()); re != nil || hub != nil || err != nil {
		t.Fatalf("runEvents = %+v, %v, %v while off", re, hub, err)
	}
	cfg.RunEvents.On = true
	re, hub, err := runEvents(cfg, s, m, discardLog())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Close)
	if re.Store != s || re.Owner != "w1" || re.Max != 3 || re.Retention != time.Hour ||
		re.RetryWait != runstream.DefaultRetryWait || re.Metrics != m {
		t.Fatalf("run events %+v", re)
	}
	f := re.Follower
	pods, ok := f.Source.(*runstream.Pods)
	if !ok || pods.Hub != hub || pods.Cluster != "hollingsworth" || pods.Namespace != route.KelosNamespace ||
		f.Store != s || f.TTL != 2*time.Minute || f.Caps != runstream.DefaultCaps {
		t.Fatalf("follower %+v, source %+v", f, f.Source)
	}
}

func TestRunEventsRefusals(t *testing.T) {
	cfg := runEventsConfig(t)
	cfg.Kelos = nil
	if _, _, err := runEvents(cfg, &store.Store{}, metrics.New(), discardLog()); err == nil ||
		err.Error() != "run events: no Kelos API configuration" {
		t.Fatalf("runEvents = %v, want the missing Kelos configuration", err)
	}
	cfg = runEventsConfig(t)
	cfg.Kelos.CAFile = "/nonexistent/ca.crt"
	if _, _, err := runEvents(cfg, &store.Store{}, metrics.New(), discardLog()); err == nil ||
		!strings.HasPrefix(err.Error(), "run events: kube: dynamic client: ") {
		t.Fatalf("runEvents = %v, want the CA file refused", err)
	}
	cfg = runEventsConfig(t)
	cfg.Lifecycle.LucarneCluster = "Not A Label"
	if _, _, err := runEvents(cfg, &store.Store{}, metrics.New(), discardLog()); err == nil ||
		!strings.HasPrefix(err.Error(), "run events: kube: config: ") {
		t.Fatalf("runEvents = %v, want the cluster refused", err)
	}
}
