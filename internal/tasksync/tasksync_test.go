package tasksync

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

var ctx = context.Background()

// vigieID is a configured project the ops mode does not cover; otherID
// one Gordon does not configure.
const (
	vigieID = 103
	otherID = 999
)

type fakeVikunja struct {
	listed  []event.Task
	listErr error
	tasks   map[int64]event.Task
	errs    map[int64]error
	filters []string
	reads   []int64
}

func (f *fakeVikunja) Tasks(_ context.Context, filter string, comments bool) ([]upstream.ListedTask, error) {
	if comments {
		return nil, errors.New("comments asked for")
	}
	f.filters = append(f.filters, filter)
	out := make([]upstream.ListedTask, len(f.listed))
	for i, t := range f.listed {
		out[i] = upstream.ListedTask{Task: t}
	}
	return out, f.listErr
}

func (f *fakeVikunja) Task(_ context.Context, id int64) (event.Task, error) {
	f.reads = append(f.reads, id)
	if err := f.errs[id]; err != nil {
		return event.Task{}, err
	}
	return f.tasks[id], nil
}

type closeCall struct {
	ids    []int64
	status store.TaskStatus
}

type fakeStore struct {
	open                       []int64
	openErr, syncErr, closeErr error
	rows                       []store.TaskRow
	rels                       []store.TaskRelation
	closes                     []closeCall
	changed, closed            int
}

func (f *fakeStore) SyncTasks(_ context.Context, rows []store.TaskRow, rels []store.TaskRelation) (int, error) {
	f.rows, f.rels = rows, rels
	return f.changed, f.syncErr
}

func (f *fakeStore) CloseTasks(_ context.Context, ids []int64, status store.TaskStatus) (int, error) {
	f.closes = append(f.closes, closeCall{ids, status})
	return f.closed, f.closeErr
}

func (f *fakeStore) OpenTasks(context.Context) ([]int64, error) { return f.open, f.openErr }

func syncer(v *fakeVikunja, s *fakeStore, cfg profile.Config) (*Syncer, *bytes.Buffer) {
	var log bytes.Buffer
	return &Syncer{Vikunja: v, Store: s, Config: cfg, Metrics: metrics.New(),
		Log: slog.New(slog.NewTextHandler(&log, nil))}, &log
}

func runs(s *Syncer, result string) float64 {
	return testutil.ToFloat64(s.Metrics.TaskSyncs.WithLabelValues(result))
}

// TestPassWritesListedAndLeftTasks: the open listing's tasks and the
// open rows it lacks, read one by one, become rows; a row whose task is
// gone or moved out of the configured projects is closed as won't do;
// a failed read is skipped and logged.
func TestPassWritesListedAndLeftTasks(t *testing.T) {
	cfg := profile.Defaults()
	cfg.Projects = []profile.Project{{Name: "hollingsworth", VikunjaID: hollingsworthID}, {Name: "vigie", VikunjaID: vigieID}}
	v := &fakeVikunja{
		listed: []event.Task{
			{ID: 1, ProjectID: hollingsworthID, Title: "open", Labels: []string{"in progress"},
				Relations: event.Relations{BlockedBy: []event.Related{{ID: 2, Done: true}}}},
		},
		tasks: map[int64]event.Task{
			2: {ID: 2, ProjectID: vigieID, Title: "finished", Done: true},
			4: {ID: 4, ProjectID: otherID, Title: "moved"},
		},
		errs: map[int64]error{
			3: &upstream.Error{Provider: upstream.ProviderVikunja, Class: upstream.NotFound},
			5: &upstream.Error{Provider: upstream.ProviderVikunja, Class: upstream.Unavailable},
		},
	}
	st := &fakeStore{open: []int64{1, 2, 3, 4, 5}, changed: 2, closed: 1}
	s, log := syncer(v, st, cfg)
	if err := s.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if want := []string{"done = false && project in 3, 103"}; !reflect.DeepEqual(v.filters, want) {
		t.Fatalf("filters %q, want %q", v.filters, want)
	}
	if want := []int64{2, 3, 4, 5}; !reflect.DeepEqual(v.reads, want) {
		t.Fatalf("reads %v, want %v (the open rows the listing lacks)", v.reads, want)
	}
	wantRows := []store.TaskRow{
		{VikunjaID: 1, Project: "hollingsworth", Title: "open", Status: store.StatusRunning, Mode: store.ModeDo},
		{VikunjaID: 2, Project: "vigie", Title: "finished", Status: store.StatusDone, Mode: store.ModeDo},
	}
	if !reflect.DeepEqual(st.rows, wantRows) {
		t.Fatalf("rows %+v, want %+v", st.rows, wantRows)
	}
	if want := []store.TaskRelation{{Task: 1, Kind: store.RelationBlockedBy, Other: 2}}; !reflect.DeepEqual(st.rels, want) {
		t.Fatalf("relations %+v, want %+v", st.rels, want)
	}
	if want := []closeCall{{[]int64{3, 4}, store.StatusWontDo}}; !reflect.DeepEqual(st.closes, want) {
		t.Fatalf("closes %+v, want %+v", st.closes, want)
	}
	if !strings.Contains(log.String(), `msg="task sync could not read a task" task=5`) {
		t.Fatalf("log %q lacks the failed read", log.String())
	}
	if got := testutil.ToFloat64(s.Metrics.TaskSyncChanged); got != 3 {
		t.Fatalf("changed = %v, want the 2 synced plus the 1 closed", got)
	}
	if runs(s, ResultOK) != 1 || runs(s, ResultError) != 0 {
		t.Fatal("pass not counted as ok")
	}
}

// TestPassReadsAtMostMaxReads: only the first MaxReads open rows the
// listing lacks are read in one pass.
func TestPassReadsAtMostMaxReads(t *testing.T) {
	cfg := config()
	v := &fakeVikunja{tasks: map[int64]event.Task{}}
	st := &fakeStore{}
	for id := int64(1); id <= MaxReads+2; id++ {
		st.open = append(st.open, id)
		v.tasks[id] = event.Task{ID: id, ProjectID: hollingsworthID}
	}
	s, _ := syncer(v, st, cfg)
	if err := s.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if len(v.reads) != MaxReads || v.reads[0] != 1 || v.reads[MaxReads-1] != MaxReads {
		t.Fatalf("reads %v, want 1..%d", v.reads, MaxReads)
	}
	if len(st.rows) != MaxReads {
		t.Fatalf("%d rows, want %d", len(st.rows), MaxReads)
	}
}

// TestPassWithoutProjectsDoesNothing: no configured project, no read.
func TestPassWithoutProjectsDoesNothing(t *testing.T) {
	cfg := config()
	cfg.Projects = nil
	v, st := &fakeVikunja{}, &fakeStore{}
	s, _ := syncer(v, st, cfg)
	if err := s.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if len(v.filters) != 0 || st.rows != nil || st.closes != nil {
		t.Fatalf("listed %q, wrote %+v, closed %+v", v.filters, st.rows, st.closes)
	}
}

// TestPassErrors: a failed listing, row read, write or close fails the
// pass, counted and logged.
func TestPassErrors(t *testing.T) {
	boom := errors.New("boom")
	cases := []struct {
		name  string
		v     *fakeVikunja
		st    *fakeStore
		want  string
		wrote bool
	}{
		{"listing", &fakeVikunja{listErr: boom}, &fakeStore{}, "listing open tasks: boom", false},
		{"open rows", &fakeVikunja{}, &fakeStore{openErr: boom}, "open task rows: boom", false},
		{"write", &fakeVikunja{}, &fakeStore{syncErr: boom}, "writing task rows: boom", false},
		{"close", &fakeVikunja{}, &fakeStore{closeErr: boom}, "closing task rows: boom", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.v.listed = []event.Task{{ID: 1, ProjectID: hollingsworthID}}
			s, log := syncer(c.v, c.st, config())
			err := s.Once(ctx)
			if err == nil || err.Error() != c.want {
				t.Fatalf("Once = %v, want %q", err, c.want)
			}
			if got := c.st.closes != nil; got != c.wrote {
				t.Fatalf("closed after the failure: %v, want %v", got, c.wrote)
			}
			if runs(s, ResultError) != 1 || runs(s, ResultOK) != 0 {
				t.Fatal("pass not counted as an error")
			}
			if !strings.Contains(log.String(), `msg="task sync failed" error="`+c.want+`"`) {
				t.Fatalf("log %q lacks the failure", log.String())
			}
		})
	}
}
