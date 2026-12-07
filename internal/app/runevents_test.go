package app

import (
	"net/http"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/runstream"
	"github.com/sperano/gordon/internal/store"
)

// TestRunEventsFollowsLucarneWhenConfigured: no follower without
// Lucarne's API URL; with it, one on the run links' cluster and
// namespace, bounded by the configuration, whose HTTP client waits for
// headers no longer than an upstream read and never times a stream out.
func TestRunEventsFollowsLucarneWhenConfigured(t *testing.T) {
	s, m := &store.Store{}, metrics.New()
	cfg := config.Worker{ID: "w1", LeaseTTL: 2 * time.Minute, UpstreamTimeout: 10 * time.Second,
		Lifecycle: config.Lifecycle{LucarneCluster: "hollingsworth"},
		RunEvents: config.RunEvents{Followers: 3, Retention: time.Hour}}
	if re := runEvents(cfg, s, m, discardLog()); re != nil {
		t.Fatalf("run events %+v without Lucarne's API URL", re)
	}
	cfg.RunEvents.LucarneAPIURL = "http://lucarne:8080"
	re := runEvents(cfg, s, m, discardLog())
	if re == nil || re.Store != s || re.Owner != "w1" || re.Max != 3 || re.Retention != time.Hour ||
		re.RetryWait != runstream.DefaultRetryWait || re.Metrics != m {
		t.Fatalf("run events %+v", re)
	}
	f := re.Follower
	c, ok := f.Lucarne.(*runstream.Client)
	if !ok || c.BaseURL != "http://lucarne:8080" || c.Cluster != "hollingsworth" || c.Namespace != route.KelosNamespace ||
		f.Store != s || f.TTL != 2*time.Minute || f.Caps != runstream.DefaultCaps || f.Idle != runstream.DefaultIdle {
		t.Fatalf("follower %+v, client %+v", f, c)
	}
	tr, ok := c.HTTP.Transport.(*http.Transport)
	if c.HTTP.Timeout != 0 || !ok || tr.ResponseHeaderTimeout != 10*time.Second {
		t.Fatalf("HTTP client %+v", c.HTTP)
	}
}
