package tasksync

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// MaxReads bounds the tasks one pass reads one by one: the rows still
// open that the open listing no longer has (done, deleted or moved since).
const MaxReads = 25

// Pass results, the task_sync_runs_total result label.
const (
	ResultOK    = "ok"
	ResultError = "error"
	// ResultSkipped is a pass another replica's running pass held off.
	ResultSkipped = "skipped"
)

// Vikunja reads the tasks a pass derives rows from.
type Vikunja interface {
	Tasks(ctx context.Context, filter string) ([]event.Task, error)
	Task(ctx context.Context, id int64) (event.Task, error)
}

// Store keeps the task rows.
type Store interface {
	SyncTasks(ctx context.Context, rows []store.TaskRow, rels []store.TaskRelation) (int, error)
	CloseTasks(ctx context.Context, vikunjaIDs []int64, status store.TaskStatus) (int, error)
	OpenTasks(ctx context.Context) ([]int64, error)
	// WithTaskSyncPass runs fn under the pass lock and reports true, or
	// reports false when another replica's pass holds it.
	WithTaskSyncPass(ctx context.Context, fn func(context.Context) error) (bool, error)
}

// Syncer derives the configured projects' task rows from Vikunja.
type Syncer struct {
	Vikunja Vikunja
	Store   Store
	Config  profile.Config
	// Choices are the cores and memory choices a task row is filled
	// from while it has none (none: no row is filled).
	Choices Choices
	Metrics *metrics.Metrics
	Log     *slog.Logger

	// readAfter is the last Vikunja id the previous pass read one by
	// one: the next pass's reads start after it, so rows that keep
	// failing cannot hold the others past MaxReads.
	readAfter int64
}

// Once runs one pass under the task sync pass lock, counted and logged;
// it skips the pass while another replica's holds the lock, so a stale
// Vikunja snapshot never overwrites a newer one.
func (s *Syncer) Once(ctx context.Context) error {
	var n int
	ran, err := s.Store.WithTaskSyncPass(ctx, func(ctx context.Context) error {
		var err error
		n, err = s.pass(ctx)
		return err
	})
	s.Metrics.TaskSyncChanged.Add(float64(n))
	if err == nil && !ran {
		s.Metrics.TaskSyncs.WithLabelValues(ResultSkipped).Inc()
		return nil
	}
	if err != nil {
		s.Metrics.TaskSyncs.WithLabelValues(ResultError).Inc()
		s.Log.Warn("task sync failed", "error", err)
		return err
	}
	s.Metrics.TaskSyncs.WithLabelValues(ResultOK).Inc()
	if n > 0 {
		s.Log.Info("task sync changed task rows", "tasks", n)
	}
	return nil
}

// pass lists the configured projects' open tasks, reads the open rows
// the listing lacks, and writes their rows; it returns the rows changed.
func (s *Syncer) pass(ctx context.Context) (int, error) {
	projects := s.projectIDs()
	if projects == "" {
		return 0, nil
	}
	tasks, err := s.Vikunja.Tasks(ctx, "done = false && project in "+projects)
	if err != nil {
		return 0, fmt.Errorf("listing open tasks: %w", err)
	}
	left, gone, err := s.left(ctx, tasks)
	if err != nil {
		return 0, err
	}
	var rows []store.TaskRow
	var rels []store.TaskRelation
	var done []int64
	for _, t := range append(tasks, left...) {
		proj, ok := s.Config.Project(t.ProjectID)
		if !ok {
			gone = append(gone, t.ID)
			continue
		}
		switch {
		case t.Done && t.HasLabel(route.WontDoLabel):
			gone = append(gone, t.ID)
		case t.Done:
			done = append(done, t.ID)
		}
		row, r := Derive(s.Config, proj, t)
		s.Choices.fill(&row, t)
		rows, rels = append(rows, row), append(rels, r...)
	}
	changed, err := s.Store.SyncTasks(ctx, rows, rels)
	if err != nil {
		return 0, fmt.Errorf("writing task rows: %w", err)
	}
	closed, err := s.close(ctx, done, gone)
	return changed + closed, err
}

// close closes the open rows of the tasks Vikunja has done (done: the
// decision of the task's close, which reads its labels, missed it) and
// of wontDo: the tasks done with the Won't Do label, as the decision
// would have, and those Vikunja no longer has or moved out.
func (s *Syncer) close(ctx context.Context, done, wontDo []int64) (int, error) {
	finished, err := s.Store.CloseTasks(ctx, done, store.StatusDone)
	if err != nil {
		return 0, fmt.Errorf("closing done task rows: %w", err)
	}
	dropped, err := s.Store.CloseTasks(ctx, wontDo, store.StatusWontDo)
	if err != nil {
		return finished, fmt.Errorf("closing task rows: %w", err)
	}
	return finished + dropped, nil
}

// left reads the open rows' tasks that listed lacks (MaxReads of them, by
// id, starting after the last one the previous pass read and wrapping
// around): the tasks read, and the ids of those Vikunja no longer has
// (their rows become won't do, as do the rows of tasks moved out of the
// configured projects).
// A failed read is logged; the cursor still moves past it, so it is read
// again next pass only while at most MaxReads rows are left, and otherwise
// once the cursor wraps around (a row whose read keeps failing cannot hold
// the others back).
func (s *Syncer) left(ctx context.Context, listed []event.Task) (tasks []event.Task, gone []int64, err error) {
	open, err := s.Store.OpenTasks(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("open task rows: %w", err)
	}
	seen := make(map[int64]bool, len(listed))
	for _, t := range listed {
		seen[t.ID] = true
	}
	open = slices.DeleteFunc(open, func(id int64) bool { return seen[id] })
	batch := readWindow(open, s.readAfter)
	if len(batch) > 0 {
		s.readAfter = batch[len(batch)-1]
	}
	for _, id := range batch {
		t, err := s.Vikunja.Task(ctx, id)
		switch {
		case upstream.ClassOf(err) == upstream.NotFound:
			gone = append(gone, id)
		case err != nil:
			s.Log.Warn("task sync could not read a task", "task", id, "error", err)
		default:
			tasks = append(tasks, t)
		}
	}
	return tasks, gone, nil
}

// readWindow is the MaxReads ids of open (ascending) that follow after,
// wrapping around to the lowest.
func readWindow(open []int64, after int64) []int64 {
	if len(open) <= MaxReads {
		return open
	}
	i, _ := slices.BinarySearch(open, after+1)
	return append(slices.Clone(open[i:]), open[:i]...)[:MaxReads]
}

func (s *Syncer) projectIDs() string {
	ids := make([]string, 0, len(s.Config.Projects))
	for _, p := range s.Config.Projects {
		ids = append(ids, fmt.Sprint(p.VikunjaID))
	}
	return strings.Join(ids, ", ")
}
