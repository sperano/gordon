package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/apiv2"
	"github.com/sperano/gordon/internal/auth"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const (
	rolePassword = "role-password"
	waitFor      = 30 * time.Second
	pollEvery    = 20 * time.Millisecond
	testGrace    = 5 * time.Second
	// testGitHubDelivery is the id of the GitHub pull_request delivery the
	// tests post.
	testGitHubDelivery = "e2e-delivery"
	// testTaskKey is the key of the Hollingsworth task the tests start.
	testTaskKey = 4101
	// pullRequestBody is a pull_request delivery of a repository no project
	// routes.
	pullRequestBody = `{"action":"opened","repository":{"full_name":"sperano/unrouted"},` +
		`"pull_request":{"number":3,"head":{"sha":"abc"}}}`
)

// methods records the upstream requests a fake provider receives.
type methods struct {
	mu   sync.Mutex
	seen []string
}

func (m *methods) add(r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seen = append(m.seen, r.Method+" "+r.URL.Path)
}

func (m *methods) list() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.seen...)
}

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// roles migrates a new database as its owner, granting two new login
// roles, and returns their connection URLs.
func roles(t *testing.T) (receiverURL, workerURL, ownerURL string) {
	t.Helper()
	ownerURL = storetest.Database(t)
	suffix := storetest.Random(t)
	recv, work := "gordon_receiver_"+suffix, "gordon_worker_"+suffix
	for _, r := range []string{recv, work} {
		storetest.Exec(t, ownerURL, "CREATE ROLE "+r+" LOGIN PASSWORD '"+rolePassword+"'")
		t.Cleanup(func() {
			storetest.Exec(t, ownerURL, "DROP OWNED BY "+r)
			storetest.Exec(t, storetest.AdminURL(t), "DROP ROLE IF EXISTS "+r)
		})
	}
	var logs bytes.Buffer
	if err := Migrate(context.Background(), config.Migrate{Common: config.Common{DatabaseURL: ownerURL},
		ReceiverRole: recv, WorkerRole: work}, logging.New(&logs, slog.LevelInfo)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	latest := store.LatestVersions()
	if want := fmt.Sprintf(`"applied":%d,"version":%d,"version_v2":%d`, latest.V1+latest.V2, latest.V1, latest.V2); !strings.Contains(logs.String(), want) {
		t.Fatalf("migrate log %s", logs.String())
	}
	if strings.Contains(logs.String(), searchUnindexed) {
		t.Fatalf("migrate log %s, want the search indexed", logs.String())
	}
	return storetest.WithUser(t, ownerURL, recv, rolePassword), storetest.WithUser(t, ownerURL, work, rolePassword), ownerURL
}

// addrs collects the servers' bound addresses.
type addrs struct {
	mu sync.Mutex
	m  map[string]string
	ch chan struct{}
}

func newAddrs(want int) *addrs { return &addrs{m: map[string]string{}, ch: make(chan struct{}, want)} }

func (a *addrs) on(name string, addr net.Addr) {
	a.mu.Lock()
	a.m[name] = addr.String()
	a.mu.Unlock()
	a.ch <- struct{}{}
}

func (a *addrs) wait(t *testing.T, n int) map[string]string {
	t.Helper()
	for range n {
		select {
		case <-a.ch:
		case <-time.After(waitFor):
			t.Fatal("servers did not start")
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.m
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(pollEvery)
	}
}

// service is a receiver and a worker on their own database roles, with
// fake GitHub behind the worker; without an edit the worker
// has no Kelos API and no writer, so its actions stay queued.
type service struct {
	ownerURL string
	key      []byte
	upstream *methods
	receiver map[string]string
	worker   map[string]string
	logs     *syncBuffer
	cancel   context.CancelFunc
	done     chan error
}

// startService starts both modes; each edit adjusts the worker's
// configuration first.
func startService(t *testing.T, edits ...func(*config.Worker)) *service {
	t.Helper()
	receiverURL, workerURL, ownerURL := roles(t)
	dir := t.TempDir()
	svc := &service{ownerURL: ownerURL, key: []byte("e2e-github-key"), upstream: &methods{}, logs: &syncBuffer{},
		done: make(chan error, 2)}
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		svc.upstream.add(r)
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(github.Close)
	rcfg := config.Receiver{Common: config.Common{DatabaseURL: receiverURL, AdminAddr: "127.0.0.1:0"},
		ListenAddr: "127.0.0.1:0", KeyFiles: map[event.Source]string{event.SourceGitHub: writeFile(t, dir, "gk", string(svc.key))},
		MaxInFlight: config.DefaultMaxInFlight, MaxInFlightBytes: config.DefaultMaxInFlightBytes,
		RequestDeadline: config.DefaultRequestDeadline, ShutdownGrace: testGrace,
		V2ListenAddr: "127.0.0.1:0", V2Owner: testV2Owner, Routing: profiletest.Defaults()}
	wcfg := config.Worker{Common: config.Common{DatabaseURL: workerURL, AdminAddr: "127.0.0.1:0"}, ID: "e2e",
		GitHubAPIURL:  github.URL,
		UpstreamLimit: map[string]int{"task": 1, "github": 1}, Concurrency: 2, LeaseTTL: time.Minute,
		PollInterval: pollEvery, MaxAttempts: 3, ProjectLimit: 1, DeferDelay: time.Second,
		ReconcileInterval: pollEvery, BodyRetention: time.Hour, UpstreamTimeout: 5 * time.Second, ShutdownGrace: testGrace,
		Routing: profiletest.Defaults(), Backoff: outcome.Backoff{Base: time.Second, Max: time.Minute}}
	for _, edit := range edits {
		edit(&wcfg)
	}
	ctx, cancel := context.WithCancel(context.Background())
	svc.cancel = cancel
	t.Cleanup(cancel)
	log := logging.New(svc.logs, slog.LevelDebug)
	ra, wa := newAddrs(3), newAddrs(1)
	go func() { svc.done <- Receiver(ctx, rcfg, log.With("mode", "receiver"), ra.on) }()
	go func() { svc.done <- Worker(ctx, wcfg, log.With("mode", "worker"), wa.on) }()
	svc.receiver, svc.worker = ra.wait(t, 3), wa.wait(t, 1)
	return svc
}

// post sends the GitHub delivery of a pull request to the receiver's
// unversioned route.
func (svc *service) post(t *testing.T) int {
	t.Helper()
	return svc.postPath(t, "/webhook/github", event.SourceGitHub, pullRequestBody)
}

// postPath sends body to path, signed as source's delivery.
func (svc *service) postPath(t *testing.T, path string, source event.Source, body string) int {
	t.Helper()
	sig, value, _ := auth.Sign(source, svc.key, []byte(body))
	req, _ := http.NewRequest(http.MethodPost, "http://"+svc.receiver[ServerPublic]+path, strings.NewReader(body))
	req.Header.Set(sig, value)
	req.Header.Set(event.GitHubEventHeader, event.GitHubEventPullRequest)
	req.Header.Set(event.GitHubDeliveryHeader, testGitHubDelivery)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// startTask seeds the Hollingsworth task testTaskKey in the store and
// queues the start command Gordon's own web app sends for it; it returns
// the task's Gordon id.
func (svc *service) startTask(t *testing.T) int64 {
	t.Helper()
	gordon := int64(testTaskKey)
	storetest.Task(t, svc.ownerURL, gordon, "hollingsworth")
	storetest.Exec(t, svc.ownerURL, `UPDATE tasks SET title = 'Ship it', description = '<p>now</p>' WHERE id = $1`, gordon)
	s, err := store.Open(context.Background(), svc.ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	d, err := store.StartCommand(event.Command{Key: store.StartKey("e2e"), Task: testTaskKey, Name: event.CommandStart,
		Agent: "claude-opus"})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.Enqueue(context.Background(), []store.Delivery{d}); err != nil || n != 1 {
		t.Fatalf("Enqueue = %d, %v; want the start command stored", n, err)
	}
	return gordon
}

func (svc *service) count(t *testing.T, sql string) int {
	t.Helper()
	var n int
	storetest.QueryRow(t, svc.ownerURL, sql, nil, &n)
	return n
}

func TestServiceEndToEnd(t *testing.T) {
	svc := startService(t)
	if code := svc.post(t); code != http.StatusAccepted {
		t.Fatalf("receiver answered %d, want 202", code)
	}
	eventually(t, "the GitHub decision", func() bool { return svc.count(t, `SELECT count(*) FROM decisions`) == 1 })
	svc.startTask(t)
	eventually(t, "the start decision", func() bool {
		return svc.count(t, `SELECT count(*) FROM decisions WHERE outcome = 'dispatch' AND executed`) == 1
	})
	if n := svc.count(t, `SELECT count(*) FROM runs`); n != 1 {
		t.Fatalf("%d runs recorded, want the implementation run", n)
	}
	// The outbox claims the submission (running) and defers it back to
	// pending, having no Kelos API to submit to: wait for it pending.
	eventually(t, "the pending submission", func() bool {
		return svc.count(t, `SELECT count(*) FROM actions WHERE kind = 'submit-task' AND state = 'pending'`) == 1
	})
	if n := svc.count(t, `SELECT count(*) FROM actions WHERE kind = 'submit-task'`); n != 1 {
		t.Fatalf("%d submissions, want 1", n)
	}
	if calls := svc.upstream.list(); len(calls) != 0 {
		t.Fatalf("upstream calls %v, want none: the task is read from the store", calls)
	}
	for _, addr := range []string{svc.receiver[ServerAdmin], svc.worker[ServerAdmin]} {
		if code, _ := httpGet(t, "http://"+addr+"/readyz"); code != http.StatusOK {
			t.Fatalf("readyz on %s = %d", addr, code)
		}
	}
	_, rm := httpGet(t, "http://"+svc.receiver[ServerAdmin]+"/metrics")
	if !strings.Contains(rm, `gordon_intake_requests_total{reason="",result="accepted",source="github"} 1`) {
		t.Fatal("receiver metrics lack the accepted delivery")
	}
	eventually(t, "worker metrics", func() bool {
		_, wm := httpGet(t, "http://"+svc.worker[ServerAdmin]+"/metrics")
		return strings.Contains(wm, `gordon_decisions_total{executed="true",family="task-command",outcome="dispatch",source="command"} 1`) &&
			strings.Contains(wm, `gordon_reconcile_runs_total{result="ok"}`)
	})
	svc.cancel()
	for range 2 {
		if err := <-svc.done; err != nil {
			t.Fatalf("mode exited with %v, want a clean shutdown", err)
		}
	}
	if strings.Contains(svc.logs.String(), "Bearer") || strings.Contains(svc.logs.String(), rolePassword) {
		t.Fatal("a credential reached the log")
	}
}

// TestServiceWebhookVersionedPath checks that the receiver accepts a
// delivery on the versioned route (intake.PathV1), not only the unversioned
// one (intake.Path) that existing senders are still configured with.
func TestServiceWebhookVersionedPath(t *testing.T) {
	svc := startService(t)
	if code := svc.postPath(t, "/v1/webhook/github", event.SourceGitHub, pullRequestBody); code != http.StatusAccepted {
		t.Fatalf("receiver answered %d, want 202", code)
	}
	eventually(t, "the decision", func() bool { return svc.count(t, `SELECT count(*) FROM decisions`) == 1 })
	svc.cancel()
	for range 2 {
		if err := <-svc.done; err != nil {
			t.Fatalf("mode exited with %v, want a clean shutdown", err)
		}
	}
}

// TestServiceRefusesVikunjaWebhooks: the receiver answers a Vikunja
// delivery on either route with 404 and stores nothing.
func TestServiceRefusesVikunjaWebhooks(t *testing.T) {
	svc := startService(t)
	for _, path := range []string{"/webhook/vikunja", "/v1/webhook/vikunja"} {
		if code := svc.postPath(t, path, event.SourceGitHub, pullRequestBody); code != http.StatusNotFound {
			t.Fatalf("%s answered %d, want 404", path, code)
		}
	}
	if n := svc.count(t, `SELECT count(*) FROM inbox WHERE delivery_key NOT IN ('gordon/image-builds', 'gordon/global-session', 'gordon/web-push')`); n != 0 {
		t.Fatalf("%d inbox rows stored for refused deliveries", n)
	}
}

// testV2Owner is the receiver's configured /v2/ owner.
const testV2Owner = "eric"

// TestServiceV2Health: the receiver's v2 listener, and it alone, serves
// the /v2/ tree on the receiver role, healthy once both tracks are
// migrated, without an identity.
func TestServiceV2Health(t *testing.T) {
	svc := startService(t)
	code, body := httpGet(t, "http://"+svc.receiver[ServerV2]+apiv2.PathHealth)
	var h apiv2.Health
	if err := json.Unmarshal([]byte(body), &h); err != nil {
		t.Fatalf("health body %q: %v", body, err)
	}
	latest := store.LatestVersions()
	if code != http.StatusOK || h.Status != apiv2.StatusOK || h.Schema == nil || *h.Schema != latest || h.Required != latest {
		t.Fatalf("GET %s = %d %s, want 200 ok at %+v", apiv2.PathHealth, code, body, latest)
	}
	for _, server := range []string{ServerPublic, ServerAdmin} {
		if code, _ := httpGet(t, "http://"+svc.receiver[server]+apiv2.PathHealth); code != http.StatusNotFound {
			t.Fatalf("%s GET %s = %d, want 404: the tree is on the v2 listener only", server, apiv2.PathHealth, code)
		}
	}
	svc.stop(t)
}

// TestServiceV2SettingsRecordsTheEditor: through the v2 listener, the
// owner's edit of a seeded project is stored with the owner as its
// editor, and a request without an identity is refused; the global
// settings route writes through the receiver's grant too.
func TestServiceV2SettingsRecordsTheEditor(t *testing.T) {
	svc := startService(t)
	url := "http://" + svc.receiver[ServerV2] + "/v2/projects/" + profiletest.Defaults().Projects[0].Name + "/settings"
	if code, body := v2Do(t, http.MethodGet, url, "", ""); code != http.StatusUnauthorized {
		t.Fatalf("GET without identity = %d %s, want 401", code, body)
	}
	var seeded apiv2.ProjectSettings
	eventually(t, "the worker's seed", func() bool {
		code, body := v2Do(t, http.MethodGet, url, testV2Owner, "")
		return code == http.StatusOK && json.Unmarshal([]byte(body), &seeded) == nil
	})
	if seeded.UpdatedBy != "" {
		t.Fatalf("seeded row's editor %q, want none", seeded.UpdatedBy)
	}
	// The edit flips the default mode to the other one settings.Modes admits.
	mode := string(store.ModeAsk)
	if seeded.DefaultMode == mode {
		mode = string(store.ModeDo)
	}
	edit, _ := json.Marshal(map[string]any{"default_agent": seeded.DefaultAgent, "default_mode": mode,
		"default_effort": seeded.DefaultEffort, "reviewers": seeded.Reviewers, "concurrency_slots": seeded.ConcurrencySlots,
		"fix_suggestions": seeded.FixSuggestions, "auto_merge": false})
	if code, body := v2Do(t, http.MethodPut, url, testV2Owner, string(edit)); code != http.StatusOK {
		t.Fatalf("PUT = %d %s, want 200", code, body)
	}
	var got apiv2.ProjectSettings
	if code, body := v2Do(t, http.MethodGet, url, testV2Owner, ""); code != http.StatusOK ||
		json.Unmarshal([]byte(body), &got) != nil || got.UpdatedBy != testV2Owner || got.DefaultMode != mode {
		t.Fatalf("read back = %d %s, want mode %s edited by %s", code, body, mode, testV2Owner)
	}
	if got.AutoMerge == nil || *got.AutoMerge {
		t.Fatalf("read back auto_merge %v, want off", got.AutoMerge)
	}
	global := "http://" + svc.receiver[ServerV2] + "/v2/settings"
	var g apiv2.GlobalSettings
	if code, body := v2Do(t, http.MethodPut, global, testV2Owner, `{"auto_merge":false}`); code != http.StatusOK ||
		json.Unmarshal([]byte(body), &g) != nil || g.AutoMerge || g.UpdatedBy != testV2Owner {
		t.Fatalf("PUT global = %d %s, want auto merge off edited by %s", code, body, testV2Owner)
	}
	svc.stop(t)
}

// stop shuts both modes down and requires a clean exit.
func (svc *service) stop(t *testing.T) {
	t.Helper()
	svc.cancel()
	for range 2 {
		if err := <-svc.done; err != nil {
			t.Fatalf("mode exited with %v, want a clean shutdown", err)
		}
	}
}

// v2Do sends method to url as user (no identity header when "") and
// returns the status and body.
func v2Do(t *testing.T, method, url, user, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if user != "" {
		req.Header.Set(apiv2.HeaderUsername, user)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func httpGet(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// syncBuffer is a bytes.Buffer safe for concurrent loggers.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}
