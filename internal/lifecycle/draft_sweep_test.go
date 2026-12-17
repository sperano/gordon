package lifecycle

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

type sweepStore struct {
	stale    []store.StaleDraft
	err      error
	queueErr error
	projects []store.RepositoryProject
	grace    time.Duration
	listed   bool
	queued   []string
}

func (s *sweepStore) StaleDrafts(_ context.Context, projects []store.RepositoryProject, grace time.Duration) ([]store.StaleDraft, error) {
	s.listed, s.projects, s.grace = true, projects, grace
	return s.stale, s.err
}

func (s *sweepStore) QueueRunActions(_ context.Context, inboxID int64, family run.Family, project string, actions []action.Action) error {
	if s.queueErr != nil {
		return s.queueErr
	}
	for _, a := range actions {
		s.queued = append(s.queued, string(family)+"|"+project+"|"+a.Key+"|"+a.Detail+"|"+strconv.FormatInt(inboxID, 10))
	}
	return nil
}

func sweepLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// TestDraftSweep: each stale draft gets a mark-ready on its latest
// run's generation, keyed by the run and the record's time, the store
// asked with every project that has a repository and the grace.
func TestDraftSweep(t *testing.T) {
	at := time.UnixMicro(1765254211000001)
	st := &sweepStore{stale: []store.StaleDraft{
		{Repository: "sperano/gordon", Number: 110, DraftedAt: at, Run: "vik-2297-gordon-followup-110-rev6254092397",
			InboxID: 7, Project: "gordon"}}}
	projects := []profile.Project{{Name: "gordon", Repository: "sperano/gordon"}, {Name: "no-repository"},
		{Name: "vigie", Repository: "sperano/vigie"}}
	d := &DraftSweep{Store: st, Projects: projects, Log: sweepLog()}
	if err := d.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantProjects := []store.RepositoryProject{{Repository: "sperano/gordon", Project: "gordon"},
		{Repository: "sperano/vigie", Project: "vigie"}}
	if !slices.Equal(st.projects, wantProjects) || st.grace != DraftSweepGrace {
		t.Errorf("listed with %v %v, want %v %v", st.projects, st.grace, wantProjects, DraftSweepGrace)
	}
	want := []string{"pr-followup|gordon|mark-ready:github/sperano/gordon/pull/110:vik-2297-gordon-followup-110-rev6254092397:" +
		"1765254211000001|vik-2297-gordon-followup-110-rev6254092397|7"}
	if !slices.Equal(st.queued, want) {
		t.Errorf("queued %v, want %v", st.queued, want)
	}
}

// TestDraftSweepNothing: no project with a repository asks nothing; no
// stale draft queues nothing; a failed list or queue is returned.
func TestDraftSweepNothing(t *testing.T) {
	st := &sweepStore{}
	if err := (&DraftSweep{Store: st, Projects: []profile.Project{{Name: "no-repository"}}, Log: sweepLog()}).Once(context.Background()); err != nil || st.listed {
		t.Errorf("without repositories: %v, listed %v", err, st.listed)
	}
	projects := []profile.Project{{Name: "gordon", Repository: "sperano/gordon"}}
	if err := (&DraftSweep{Store: st, Projects: projects, Log: sweepLog()}).Once(context.Background()); err != nil || len(st.queued) != 0 {
		t.Errorf("no stale draft: %v, queued %v", err, st.queued)
	}
	boom := errors.New("boom")
	st.err = boom
	if err := (&DraftSweep{Store: st, Projects: projects, Log: sweepLog()}).Once(context.Background()); !errors.Is(err, boom) {
		t.Errorf("failed list: %v, want %v", err, boom)
	}
	st.err, st.queueErr = nil, boom
	st.stale = []store.StaleDraft{{Repository: "sperano/gordon", Number: 1, Run: "r", InboxID: 1, Project: "gordon"}}
	if err := (&DraftSweep{Store: st, Projects: projects, Log: sweepLog()}).Once(context.Background()); !errors.Is(err, boom) {
		t.Errorf("failed queue: %v, want %v", err, boom)
	}
}
