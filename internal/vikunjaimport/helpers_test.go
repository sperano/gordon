package vikunjaimport

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/worker"
)

var ctx = context.Background()

const (
	testAPI   = "https://vikunja.example/api/v1"
	alphaID   = 10
	betaID    = 11
	oldID     = 20
	testOwner = "eric"
)

// testConfig routes alpha and beta.
func testConfig() profile.Config {
	cfg := profile.Defaults()
	tmpl := cfg.Projects[0]
	alpha, beta := tmpl, tmpl
	alpha.Name, alpha.VikunjaID = "alpha", alphaID
	beta.Name, beta.VikunjaID = "beta", betaID
	cfg.Projects = []profile.Project{alpha, beta}
	return cfg
}

// testImporter imports fake into s, retrying without waiting.
func testImporter(t *testing.T, s *store.Store, fake *fakeVikunja) *Importer {
	t.Helper()
	rw, err := NewRewriter(testAPI, "https://vikunja.example")
	if err != nil {
		t.Fatal(err)
	}
	lock, err := s.TaskSyncPassLock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Close(ctx) })
	return &Importer{Vikunja: fake, Store: s, Lock: lock, Config: testConfig(), Rewriter: rw,
		Now: func() time.Time { return fakeBase },
		Retry: Retry{Attempts: DefaultAttempts, Backoff: worker.Backoff{Base: 1, Max: 1},
			Sleep: func(context.Context, time.Duration) error { return nil }}}
}

func run(t *testing.T, im *Importer, opts Options) Report {
	t.Helper()
	rep, err := im.Run(ctx, opts)
	if err != nil {
		t.Fatalf("Run(%+v): %v", opts, err)
	}
	return rep
}

func projectOf(t *testing.T, rep Report, name string) *ProjectReport {
	t.Helper()
	for _, p := range rep.Projects {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("no project %s in the report", name)
	return nil
}

// verifyClean fails unless a verify finds no difference.
func verifyClean(t *testing.T, im *Importer, opts Options) Report {
	t.Helper()
	opts.Write = false
	rep := run(t, im, opts)
	if n := rep.Differences(); n != 0 {
		var b strings.Builder
		rep.Print(&b)
		t.Fatalf("verify found %d differences:\n%s", n, b.String())
	}
	return rep
}

func count(t *testing.T, dbURL, sql string, args ...any) int {
	t.Helper()
	var n int
	storetest.QueryRow(t, dbURL, sql, args, &n)
	return n
}

// attachmentURL is a Vikunja attachment link as its editor embeds it.
func attachmentURL(task, id int64) string {
	return fmt.Sprintf("%s/tasks/%d/attachments/%d", testAPI, task, id)
}

// Tasks and Task make the fake the task sync's Vikunja too.
func (f *fakeVikunja) Tasks(c context.Context, filter string) ([]event.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []event.Task
	for _, it := range f.tasks {
		if !it.Task.Done && strings.Contains(filter, fmt.Sprint(it.Task.ProjectID)) {
			out = append(out, it.Task)
		}
	}
	return out, nil
}

func (f *fakeVikunja) Task(c context.Context, id int64) (event.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tasks[id].Task, nil
}

func contextWithCancel() (context.Context, context.CancelFunc) { return context.WithCancel(ctx) }
