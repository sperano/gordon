package submit

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// gordonRepository is the repository of the fixture's gordon project,
// whose Workspace its runs clone.
const gordonRepository = "sperano/gordon"

// repos answers Visible from its fields, recording what it was asked.
type repos struct {
	mu      sync.Mutex
	visible bool
	err     error
	asked   []string
}

func (r *repos) Visible(_ context.Context, repository string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, repository)
	return r.visible, r.err
}

func (r *repos) set(visible bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.visible = visible
}

// withRepositories has the env's executor hold runs on r.
func (e *env) withRepositories(r Repositories) {
	e.exec.Repositories, e.exec.Projects = r, profiletest.Defaults().Projects
	e.exec.Notices, e.exec.Author = e.store, "gordon"
}

// repositoryNotices is the bodies of task id's repository hold notices,
// oldest first.
func (e *env) repositoryNotices(t *testing.T, id int64) []string {
	t.Helper()
	var bodies []string
	storetest.QueryRow(t, e.dbURL, `SELECT coalesce(array_agg(body ORDER BY id), '{}') FROM transcript_entries
		WHERE task_key = $1 AND detail = $2 AND kind = $3 AND author = 'gordon' AND ref = $4`,
		[]any{id, RepositoryHeldDetail, store.KindNotice, gordonRepository}, &bodies)
	return bodies
}

func TestRunOfAnInvisibleRepositoryIsHeldAndToldOnce(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	r := &repos{}
	e.withRepositories(r)
	name := e.implement(t, implementID, "claude-opus")
	for range 2 {
		e.due(t)
		e.perform(t)
	}
	if n := len(e.kelos.Creates()); n != 0 {
		t.Fatalf("%d creates for a repository the App cannot see, want none", n)
	}
	want := "repository sperano/gordon is not created or not installed for the GitHub App yet"
	if st, attempts, msg := e.action(t, name); st != store.ActionPending || attempts != 0 || msg != want {
		t.Fatalf("submission %s after %d attempts (%s), want pending, none counted, %q", st, attempts, msg, want)
	}
	if st, exists := e.run(t, name); st != "submitting" || exists {
		t.Fatalf("run %s exists %v, want submitting without a Task", st, exists)
	}
	body := fmt.Sprintf("Run %s is held: repository sperano/gordon is not created or not installed for the "+
		"GitHub App yet, so its clone would fail. It starts once the repository exists and the App can see it.", name)
	if got := e.repositoryNotices(t, implementID); len(got) != 1 || got[0] != body {
		t.Fatalf("hold notices %q, want one %q", got, body)
	}
	if got := e.submissions(ResultRepository); got != 2 {
		t.Fatalf("%v repository deferrals, want 2", got)
	}
	if got := testutil.ToFloat64(e.metrics.Deferred.WithLabelValues(store.QueueActions, LimitRepository)); got != 2 {
		t.Fatalf("%v deferrals on the %s limit, want 2", got, LimitRepository)
	}
	if len(r.asked) != 2 || r.asked[0] != gordonRepository {
		t.Fatalf("asked %v, want %s twice", r.asked, gordonRepository)
	}

	r.set(true)
	e.due(t)
	e.perform(t)
	if st, _, msg := e.action(t, name); st != store.ActionDone || len(e.kelos.Creates()) != 1 {
		t.Fatalf("submission %s (%s) with %d creates once visible, want done and one", st, msg, len(e.kelos.Creates()))
	}
	if st, exists := e.run(t, name); st != "active" || !exists {
		t.Fatalf("run %s exists %v, want active", st, exists)
	}
}

func TestRunIsSubmittedWhenTheRepositoryCheckFails(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	e.withRepositories(&repos{err: errors.New("github down")})
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	if st, _, msg := e.action(t, name); st != store.ActionDone || len(e.kelos.Creates()) != 1 {
		t.Fatalf("submission %s (%s), want done despite the failed check", st, msg)
	}
	if got := e.repositoryNotices(t, implementID); len(got) != 0 {
		t.Fatalf("hold notices %q, want none", got)
	}
}

func TestRunOfAnUnknownWorkspaceIsNotChecked(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	r := &repos{}
	e.withRepositories(r)
	e.exec.Projects = nil
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	if st, _, msg := e.action(t, name); st != store.ActionDone || len(r.asked) != 0 {
		t.Fatalf("submission %s (%s) asked %v, want done without a check", st, msg, r.asked)
	}
}

// tokens answers Token with err, recording the scope it was asked.
type tokens struct {
	err   error
	repo  string
	perms map[string]string
}

func (f *tokens) Token(_ context.Context, repo string, perms map[string]string) (string, error) {
	f.repo, f.perms = repo, perms
	return "t", f.err
}

func TestAppRepositoriesVisible(t *testing.T) {
	notInstalled := fmt.Errorf("mint: %w", githubapp.ErrRepoNotInstalled)
	for _, c := range []struct {
		name    string
		err     error
		visible bool
		wantErr error
	}{
		{name: "minted", visible: true},
		{name: "not installed", err: notInstalled},
		{name: "refused otherwise", err: githubapp.ErrRefused, wantErr: githubapp.ErrRefused},
		{name: "rate limited", err: githubapp.ErrRateLimited, wantErr: githubapp.ErrRateLimited},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &tokens{err: c.err}
			visible, err := AppRepositories{App: f}.Visible(context.Background(), "sperano/cocovm-book")
			if visible != c.visible || !errors.Is(err, c.wantErr) || (c.wantErr == nil) != (err == nil) {
				t.Fatalf("Visible = %v, %v; want %v, %v", visible, err, c.visible, c.wantErr)
			}
			if f.repo != "cocovm-book" || !maps.Equal(f.perms, githubapp.Read) {
				t.Fatalf("minted for %q %v, want cocovm-book with the read permissions", f.repo, f.perms)
			}
		})
	}
}

func TestAppRepositoriesRefusesANameWithoutOwner(t *testing.T) {
	f := &tokens{}
	_, err := AppRepositories{App: f}.Visible(context.Background(), "cocovm-book")
	if err == nil || err.Error() != `repository "cocovm-book": want owner/name` {
		t.Fatalf("Visible = %v, want the owner/name refusal", err)
	}
	if f.repo != "" {
		t.Fatalf("minted for %q, want no mint", f.repo)
	}
}

// failingNotices refuses every notice.
type failingNotices struct{}

func (failingNotices) RecordKeyedEntry(context.Context, store.TranscriptEntry) error {
	return errors.New("transcript down")
}

func TestHoldStandsWhenItsNoticeIsNotRecorded(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	e.withRepositories(&repos{})
	e.exec.Notices = failingNotices{}
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	if st, attempts, _ := e.action(t, name); st != store.ActionPending || attempts != 0 || len(e.kelos.Creates()) != 0 {
		t.Fatalf("submission %s after %d attempts with %d creates, want held", st, attempts, len(e.kelos.Creates()))
	}
	if !strings.Contains(e.logs.String(), "repository hold notice not recorded") {
		t.Fatalf("logs %s, want the notice failure", e.logs.String())
	}
}
