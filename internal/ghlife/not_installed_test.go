package ghlife

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/upstream"
)

// testKeyBits sizes the App key the not-installed mint signs with.
const testKeyBits = 2048

// notInstalledAnswer is GitHub's 422 answer to a token mint for a
// repository the installation cannot see.
const notInstalledAnswer = "There is at least one repository that does not exist or is not accessible to the parent installation."

// notInstalledErr is the error a read of repo returns while the App's
// installation cannot see it: a real githubapp mint refused with GitHub's
// 422, wrapped as upstream wraps a refused mint.
func notInstalledErr(t *testing.T, repo string) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": notInstalledAnswer})
	}))
	t.Cleanup(srv.Close)
	key, err := rsa.GenerateKey(rand.Reader, testKeyBits)
	if err != nil {
		t.Fatal(err)
	}
	app := &githubapp.App{AppID: "1", InstallationID: "2", Key: key, BaseURL: srv.URL, HTTP: srv.Client()}
	_, err = app.Token(context.Background(), repo[strings.Index(repo, "/")+1:], githubapp.Read)
	if err == nil {
		t.Fatal("the mint was not refused")
	}
	return fmt.Errorf("github: unauthorized on GET /repos/%s/pulls: %w",
		repo, &upstream.Error{Provider: upstream.ProviderGitHub, Class: upstream.Unauthorized, Err: err})
}

// notInstalledGauge is the RepositoryNotInstalled value for repo.
func notInstalledGauge(m *metrics.Metrics, repo string) float64 {
	return testutil.ToFloat64(m.RepositoryNotInstalled.WithLabelValues(repo))
}

// skipLine is the INFO line a scan logs for the repositories it skipped.
func skipLine(scan string) string {
	return scan + " reconciliation skipped repositories the GitHub App cannot see"
}

func TestReconcileSkipsARepositoryNotInstalled(t *testing.T) {
	l := &fakeLister{fail: "sperano/gordon", failErr: notInstalledErr(t, "sperano/gordon"),
		closed: map[string][]upstream.ListedPR{}, reviews: map[int][]upstream.ListedReview{},
		open:     map[string][]upstream.ListedPR{"sperano/vigie": {agentPR(4, "sperano", "kelos/task-5")}},
		comments: map[bool][]upstream.ListedComment{false: {{ID: 70, Author: "sperano", Body: "/gordon please", PR: 4, Created: ago(time.Hour)}}}}
	in := &fakeInbox{}
	r, m := reconciler(l, in)
	var logs bytes.Buffer
	r.Log = logging.New(&logs, slog.LevelInfo)
	if err := r.Once(context.Background()); err != nil {
		t.Fatalf("pass failed: %v", err)
	}
	if got := keysOf(in.stored); !slices.Equal(got, []string{"github/delivery/gordon-reconcile/sperano/vigie/c/70"}) {
		t.Errorf("the installed repository's recovery: %v", got)
	}
	if ok, bad := testutil.ToFloat64(m.GitHubReconciles.WithLabelValues(ReconcileOK)),
		testutil.ToFloat64(m.GitHubReconciles.WithLabelValues(ReconcileError)); ok != 1 || bad != 0 {
		t.Errorf("ok, error passes %v, %v; want 1, 0", ok, bad)
	}
	if g, v := notInstalledGauge(m, "sperano/gordon"), notInstalledGauge(m, "sperano/vigie"); g != 1 || v != 0 {
		t.Errorf("not installed gordon, vigie = %v, %v; want 1, 0", g, v)
	}
	if n := strings.Count(logs.String(), skipLine("github")); n != 1 || !strings.Contains(logs.String(), `"level":"INFO"`) ||
		!strings.Contains(logs.String(), `"repositories":["sperano/gordon"]`) {
		t.Errorf("logged %d skip lines, want one at INFO naming sperano/gordon:\n%s", n, logs.String())
	}
	// Once the repository exists, a list clears its gauge.
	l.fail = ""
	logs.Reset()
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if g := notInstalledGauge(m, "sperano/gordon"); g != 0 {
		t.Errorf("installed gordon's gauge %v, want 0", g)
	}
	if strings.Contains(logs.String(), skipLine("github")) {
		t.Errorf("a pass that skipped nothing logged a skip:\n%s", logs.String())
	}
}

func TestReadinessSkipsARepositoryNotInstalled(t *testing.T) {
	lister := &fakeLister{fail: "sperano/vigie", failErr: notInstalledErr(t, "sperano/vigie"),
		open: map[string][]upstream.ListedPR{"sperano/lucarne": {agentPR(4, "sperano", "kelos/task-5")}}}
	lister.open["sperano/lucarne"][0].Repository, lister.open["sperano/lucarne"][0].HeadRepo = "sperano/lucarne", "sperano/lucarne"
	in := &fakeInbox{}
	m := metrics.New()
	var logs bytes.Buffer
	rr := &ReadinessReconciler{GitHub: lister, Inbox: in, Config: profiletest.Defaults(),
		Interval: time.Minute, Metrics: m, Log: logging.New(&logs, slog.LevelInfo)}
	if err := rr.Once(ctx); err != nil {
		t.Fatalf("pass failed: %v", err)
	}
	if len(in.stored) != 1 || !strings.Contains(in.stored[0].DeliveryKey, "sperano/lucarne/4/") {
		t.Errorf("stored %+v, want lucarne's candidate", in.stored)
	}
	if ok, bad := testutil.ToFloat64(m.ReadinessReconciles.WithLabelValues(ReconcileOK)),
		testutil.ToFloat64(m.ReadinessReconciles.WithLabelValues(ReconcileError)); ok != 1 || bad != 0 {
		t.Errorf("ok, error passes %v, %v; want 1, 0", ok, bad)
	}
	if v, l := notInstalledGauge(m, "sperano/vigie"), notInstalledGauge(m, "sperano/lucarne"); v != 1 || l != 0 {
		t.Errorf("not installed vigie, lucarne = %v, %v; want 1, 0", v, l)
	}
	if n := strings.Count(logs.String(), skipLine("readiness")); n != 1 {
		t.Errorf("logged %d skip lines, want 1:\n%s", n, logs.String())
	}
}

func TestConflictSkipsARepositoryNotInstalled(t *testing.T) {
	vigiePR := conflictPR(vigie, 4, "kelos/task-4", "main", "kelos:follow-up")
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(vigiePR)},
		fresh:   map[string]event.PullRequest{prKey(vigie, 4): dirty(vigiePR)},
		listErr: map[string]error{cocovm: notInstalledErr(t, cocovm)}}
	s := &conflictInbox{}
	// cocovm-3d's feature Workspace shares cocovm's repository: one skip.
	c := conflictReconciler(g, s, "cocovm", "cocovm-3d", "vigie")
	var logs bytes.Buffer
	c.Log = logging.New(&logs, slog.LevelInfo)
	if err := c.Once(context.Background()); err != nil {
		t.Fatalf("pass failed: %v", err)
	}
	if len(s.queued) != 1 {
		t.Errorf("queued %d, want vigie's conflict", len(s.queued))
	}
	m := c.Metrics
	if ok, bad := testutil.ToFloat64(m.ConflictReconciles.WithLabelValues(ReconcileOK)),
		testutil.ToFloat64(m.ConflictReconciles.WithLabelValues(ReconcileError)); ok != 1 || bad != 0 {
		t.Errorf("ok, error passes %v, %v; want 1, 0", ok, bad)
	}
	if c, v := notInstalledGauge(m, cocovm), notInstalledGauge(m, vigie); c != 1 || v != 0 {
		t.Errorf("not installed cocovm, vigie = %v, %v; want 1, 0", c, v)
	}
	if n := strings.Count(logs.String(), skipLine("conflict")); n != 1 ||
		!strings.Contains(logs.String(), `"repositories":["`+cocovm+`"]`) {
		t.Errorf("logged %d skip lines, want one naming %s:\n%s", n, cocovm, logs.String())
	}
}
