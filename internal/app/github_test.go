package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/ghlife"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/submit"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

const testKeyBits = 2048

func appDir(t *testing.T) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, testKeyBits)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, text := range map[string]string{githubapp.AppIDFile: "1", githubapp.InstallationIDFile: "2",
		githubapp.PrivateKeyFile: string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestNewGitHubApp(t *testing.T) {
	cfg := config.Worker{GitHubAPIURL: "https://api.example"}
	if a, err := newGitHubApp(cfg); a != nil || err != nil {
		t.Fatalf("no App dir: %v, %v, want none", a, err)
	}
	cfg.GitHub.AppDir = appDir(t)
	a, err := newGitHubApp(cfg)
	if err != nil || a.AppID != "1" || a.InstallationID != "2" || a.BaseURL != "https://api.example" {
		t.Fatalf("App %+v, %v", a, err)
	}
	cfg.GitHub.AppDir = filepath.Join(t.TempDir(), "missing")
	if _, err := newGitHubApp(cfg); err == nil || !strings.Contains(err.Error(), "github app appID") {
		t.Fatalf("missing dir: %v", err)
	}
}

// providers are the providers a kind's executor writes to.
func providers(t *testing.T, ex worker.Executor) []string {
	t.Helper()
	bp, ok := ex.(worker.ByProvider)
	if !ok {
		t.Fatalf("executor %T is not routed by provider", ex)
	}
	return slices.Sorted(maps.Keys(bp.Executors))
}

func TestExecutorsRouteGitHubKindsToTheApp(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), GitHubAPIURL: "https://api.example"}
	app, err := githubapp.Load(appDir(t), cfg.GitHubAPIURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, &kelos.Client{}, app, nil)
	both := []string{upstream.ProviderGitHub, upstream.ProviderTask}
	for kind, want := range map[action.Kind][]string{
		action.React: {upstream.ProviderGitHub}, action.AddLabel: {upstream.ProviderTask}, action.RemoveLabel: both, action.PostNotice: both,
		action.ConvertDraft: {upstream.ProviderGitHub}, action.SkippedChecks: {upstream.ProviderGitHub},
		action.ClosePullRequest: {upstream.ProviderGitHub},
		action.SiblingResolve:   {upstream.ProviderGitHub}, action.SiblingReplay: {upstream.ProviderGitHub},
		action.SiblingDiscard: {upstream.ProviderGitHub},
	} {
		if got := providers(t, out[kind]); !slices.Equal(got, want) {
			t.Errorf("%s writes to %v, want %v", kind, got, want)
		}
	}
	if _, ok := out[action.SupersedeReviews].(*submit.Superseder); !ok {
		t.Errorf("supersede executor %T", out[action.SupersedeReviews])
	}
	if _, ok := out[action.DeleteRunTask].(*submit.RunTaskDeleter); !ok {
		t.Errorf("run Task deletion executor %T", out[action.DeleteRunTask])
	}
	// Without the App the GitHub kinds stay queued; without Kelos there is
	// no supersede and no run Task deletion.
	out = map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, nil, nil, nil)
	if _, ok := out[action.ConvertDraft]; ok {
		t.Error("a draft executor without the App")
	}
	if _, ok := out[action.SupersedeReviews]; ok {
		t.Error("a supersede executor without Kelos")
	}
	if _, ok := out[action.DeleteRunTask]; ok {
		t.Error("a run Task deletion executor without Kelos")
	}
	if _, ok := out[action.React]; ok {
		t.Error("a react executor without the App: only GitHub reacts")
	}
}

func TestGitHubReconcilerIsOptIn(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults()}
	if r := githubReconciler(cfg, nil, upstream.GitHub{}, nil, discardLog()); r != nil {
		t.Fatalf("reconciler %+v with no interval", r)
	}
	cfg.GitHub = config.GitHub{ReconcileInterval: time.Minute, Lookback: time.Hour, Grace: time.Second}
	r := githubReconciler(cfg, nil, upstream.GitHub{}, nil, discardLog())
	if r == nil || r.Lookback != time.Hour || r.Grace != time.Second || len(r.Config.Projects) == 0 {
		t.Fatalf("reconciler %+v", r)
	}
}

func discardLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

func TestConflictReconcilerIsOptIn(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults()}
	if r := conflictReconciler(cfg, nil, upstream.GitHub{}, nil, discardLog()); r != nil {
		t.Fatalf("conflict reconciler %+v with no interval", r)
	}
	cfg.GitHub.ConflictInterval = time.Minute
	cfg.GitHub.ConflictMaxRuns, cfg.GitHub.ConflictRateFloor = 3, 7
	r := conflictReconciler(cfg, nil, upstream.GitHub{}, nil, discardLog())
	if r == nil || len(r.Config.Projects) == 0 || r.MaxRuns != 3 || r.RateFloor != 7 {
		t.Fatalf("conflict reconciler %+v, want MaxRuns 3 and RateFloor 7", r)
	}
}

// TestRateLimitPollerNeedsAnIntervalAndTheApp: the rate limit reads run
// as the App installation, only with an interval, through the GitHub
// reader's client: its API, headers and limit, the reader itself left
// reading as repositories.
func TestRateLimitPollerNeedsAnIntervalAndTheApp(t *testing.T) {
	app, err := githubapp.Load(appDir(t), "https://api.github.test", nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Worker{GitHubAPIURL: "https://api.github.test", UpstreamTimeout: time.Second,
		UpstreamLimit: map[string]int{upstream.ProviderGitHub: 2}}
	reader := githubReader(cfg, nil, app)
	if p := rateLimitPoller(cfg, nil, app, reader, discardLog()); p != nil {
		t.Fatalf("poller %+v with no interval", p)
	}
	cfg.GitHub.RateLimitInterval = time.Minute
	if p := rateLimitPoller(cfg, nil, nil, reader, discardLog()); p != nil {
		t.Fatalf("poller %+v with no App", p)
	}
	p := rateLimitPoller(cfg, nil, app, reader, discardLog())
	if p == nil {
		t.Fatal("no poller with an interval and the App")
	}
	got, ok := p.GitHub.(upstream.GitHub)
	if !ok {
		t.Fatalf("poller reads through %T, want upstream.GitHub", p.GitHub)
	}
	c := got.Client
	if c == reader.Client || c.Auth != (upstream.GitHubInstallationAuth{App: app}) ||
		c.BaseURL != "https://api.github.test" || c.Limit != reader.Client.Limit ||
		!reflect.DeepEqual(c.Headers, upstream.GitHubHeaders) || c.HTTP != reader.Client.HTTP {
		t.Fatalf("poller client %+v, want the reader's %+v as the installation", c, reader.Client)
	}
	if reader.Client.Auth != (upstream.GitHubAppAuth{App: app}) {
		t.Fatalf("reader auth became %+v", reader.Client.Auth)
	}
}

// TestConflictReconcileHearsPushesWhenOn: the processor kicks the
// conflict reconciliation only when it runs.
func TestConflictReconcileHearsPushesWhenOn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Run returns at once: these tests make no pass
	cfg := config.Worker{Routing: profiletest.Defaults()}
	for _, tc := range []struct {
		name     string
		interval time.Duration
		heard    bool
	}{{"off", 0, false}, {"on", time.Minute, true}} {
		t.Run(tc.name, func(t *testing.T) {
			cfg.GitHub.ConflictInterval = tc.interval
			proc := &worker.Processor{}
			g := newGroup(ctx)
			startConflictReconcile(g, cfg, nil, upstream.GitHub{}, metrics.New(), discardLog(), proc)
			if err := g.Wait(); err != nil {
				t.Fatal(err)
			}
			if (proc.Pushed != nil) != tc.heard {
				t.Fatalf("processor hears pushes: %v, want %v", proc.Pushed != nil, tc.heard)
			}
		})
	}
}

// TestWritersGetTheirReaders: with Kelos, both writers read a failed
// Task's message and a stopped Task's limit from it and name the
// configured restarts; without Kelos, the GitHub writer reads neither.
func TestWritersGetTheirReaders(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), GitHubAPIURL: "https://api.example", Restart: config.Restart{Max: 5}}
	app, err := githubapp.Load(appDir(t), cfg.GitHubAPIURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := kelostest.New(route.KelosNamespace)
	defer srv.Close()
	srv.Put(kelos.Task{Metadata: kelos.Metadata{Name: "stopped"}, Status: &kelos.Status{Phase: kelos.PhaseFailed,
		Message: "backoff limit", Results: map[string]string{kelos.ResultLimitType: "weekly"}}})
	k := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	gh := githubExecutor(cfg, nil, k, app)
	checkReaders(t, "GitHub writer", gh.Messages, gh.Limits, gh.MaxRestarts)
	vk := taskExecutor(cfg, nil, k, nil)
	checkReaders(t, "task lifecycle writer", vk.Messages, vk.Limits, vk.MaxRestarts)
	if ex := githubExecutor(cfg, nil, nil, app); ex.Messages != nil || ex.Limits != nil {
		t.Error("GitHub writer reads Tasks without Kelos")
	}
}

// checkReaders reads the "stopped" Task through a writer's readers.
func checkReaders(t *testing.T, writer string, messages lifecycle.TaskMessages, limits lifecycle.TaskLimits, restarts int) {
	t.Helper()
	if messages == nil || limits == nil {
		t.Fatalf("%s: messages %v limits %v", writer, messages != nil, limits != nil)
	}
	ctx := context.Background()
	if msg, err := messages(ctx, "stopped"); err != nil || msg != "backoff limit" {
		t.Errorf("%s message %q, %v", writer, msg, err)
	}
	if lt, err := limits(ctx, "stopped"); err != nil || lt != "weekly" {
		t.Errorf("%s limit %q, %v", writer, lt, err)
	}
	if restarts != 5 {
		t.Errorf("%s restarts %d, want 5", writer, restarts)
	}
}

// TestResolutionKickReachesTheConflictScan: the GitHub writer's kick of
// a fallen-back speculative resolution goes through the processor's
// push kick, set after the writer was built, and does nothing while the
// conflict reconciliation is off.
func TestResolutionKickReachesTheConflictScan(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), GitHubAPIURL: "https://api.example"}
	app, err := githubapp.Load(appDir(t), cfg.GitHubAPIURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, nil, app, nil)
	proc := &worker.Processor{}
	wireResolutionKick(out, proc)
	gex, ok := out[action.SiblingReplay].(worker.ByProvider).Executors[upstream.ProviderGitHub].(*ghlife.Executor)
	if !ok || gex.Kick == nil {
		t.Fatalf("GitHub writer %T without a kick", out[action.SiblingReplay])
	}
	gex.Kick("sperano/vigie", "main") // the reconciliation off: nothing to kick
	var kicked []string
	proc.Pushed = func(repo, branch string) { kicked = append(kicked, repo+" "+branch) }
	gex.Kick("sperano/vigie", "main")
	if !slices.Equal(kicked, []string{"sperano/vigie main"}) {
		t.Errorf("kicked %v, want the push kick", kicked)
	}
	wireResolutionKick(map[action.Kind]worker.Executor{}, proc) // no GitHub writer: nothing to wire
}
