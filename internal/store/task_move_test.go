package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// moveTarget is the task the move-task tests write.
const moveTarget = "vikunja/task/12"

// moveRow is task 12's row, in project vigie.
var moveRow = store.TaskRow{VikunjaID: 12, Project: "vigie", Title: "c", Status: store.StatusBacklog, Mode: store.ModeDo}

// syncMoveRow writes task 12's row in project.
func syncMoveRow(t *testing.T, s *store.Store, project string) {
	t.Helper()
	row := moveRow
	row.Project = project
	if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
}

// moveTask runs WithMoveTask for key with a move that records its call.
func moveTask(t *testing.T, s *store.Store, key string, id int64, project string) (superseded, moved bool) {
	t.Helper()
	superseded, err := s.WithMoveTask(ctx, moveTarget, key, id, project, func(context.Context) error {
		moved = true
		return nil
	})
	if err != nil {
		t.Fatalf("WithMoveTask(%s) = %v", key, err)
	}
	return superseded, moved
}

// TestWithMoveTask: a move writes the row's project, which a sync reading
// the moved Vikunja task keeps; a task without a row is moved and has
// nothing written, and its read is refused (ErrNoTaskRow).
func TestWithMoveTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncMoveRow(t, s, "vigie")
	key := seedAction(t, dbURL, action.MoveTask, moveTarget, "c1", store.ActionRunning, "")
	if superseded, moved := moveTask(t, s, key, 12, "dummy"); superseded || !moved {
		t.Fatalf("superseded %v, moved %v; want moved", superseded, moved)
	}
	if project, err := s.TaskProject(ctx, 12); err != nil || project != "dummy" {
		t.Fatalf("project = %q, %v after the move; want dummy", project, err)
	}
	syncMoveRow(t, s, "dummy")
	if project, err := s.TaskProject(ctx, 12); err != nil || project != "dummy" {
		t.Fatalf("project = %q, %v after a sync; want dummy", project, err)
	}
	if superseded, moved := moveTask(t, s, key, 98, "dummy"); superseded || !moved {
		t.Errorf("without a row: superseded %v, moved %v; want moved", superseded, moved)
	}
	if _, err := s.TaskProject(ctx, 98); !errors.Is(err, store.ErrNoTaskRow) {
		t.Errorf("read without a row = %v, want ErrNoTaskRow", err)
	}
}

// TestWithMoveTaskFails: a failed Vikunja move writes no row and returns
// its error.
func TestWithMoveTaskFails(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncMoveRow(t, s, "vigie")
	key := seedAction(t, dbURL, action.MoveTask, moveTarget, "c1", store.ActionRunning, "")
	boom := errors.New("boom")
	if _, err := s.WithMoveTask(ctx, moveTarget, key, 12, "dummy", func(context.Context) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("WithMoveTask = %v, want boom", err)
	}
	if project, err := s.TaskProject(ctx, 12); err != nil || project != "vigie" {
		t.Errorf("project = %q, %v; want vigie kept", project, err)
	}
}

// TestWithMoveTaskSuperseded: a move-task of the task queued after this
// one and neither dead-lettered nor cancelled supersedes it, still to run
// or already made (no move, no row write); a later set-agent of the task
// does not.
func TestWithMoveTaskSuperseded(t *testing.T) {
	for _, tc := range []struct {
		name      string
		kind      action.Kind
		state     string
		lastError string
		want      bool
	}{
		{"later move pending", action.MoveTask, store.ActionPending, "", true},
		{"later move done", action.MoveTask, store.ActionDone, "", true},
		{"later move cancelled", action.MoveTask, store.ActionDone, "cancelled: run stopped", false},
		{"later move failed", action.MoveTask, store.ActionFailed, "", false},
		{"later set-agent", action.SetAgent, store.ActionPending, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			syncMoveRow(t, s, "vigie")
			key := seedAction(t, dbURL, action.MoveTask, moveTarget, "c1", store.ActionRunning, "")
			seedAction(t, dbURL, tc.kind, moveTarget, "c2", tc.state, tc.lastError)
			superseded, moved := moveTask(t, s, key, 12, "dummy")
			if superseded != tc.want || moved == tc.want {
				t.Errorf("superseded %v, moved %v; want superseded %v", superseded, moved, tc.want)
			}
			want := map[bool]string{true: "vigie", false: "dummy"}[tc.want]
			if project, err := s.TaskProject(ctx, 12); err != nil || project != want {
				t.Errorf("project = %q, %v; want %s", project, err, want)
			}
		})
	}
}

// TestWithMoveTaskWaitsForTheSyncPass: a move made while the import
// holds the task sync's pass lock writes its row once the pass is over,
// so the pass's old project (read before the move) does not stay.
func TestWithMoveTaskWaitsForTheSyncPass(t *testing.T) {
	s, dbURL := storetest.Open(t)
	syncMoveRow(t, s, "vigie")
	key := seedAction(t, dbURL, action.MoveTask, moveTarget, "c1", store.ActionRunning, "")
	moved := make(chan struct{})
	done := make(chan error, 1)
	lock, err := s.TaskSyncPassLock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close(ctx)
	err = lock.Hold(ctx, func(ctx context.Context) error {
		go func() {
			_, err := s.WithMoveTask(ctx, moveTarget, key, 12, "dummy", func(context.Context) error {
				close(moved)
				return nil
			})
			done <- err
		}()
		<-moved
		waitForLockWaiter(t, dbURL)
		syncMoveRow(t, s, "vigie")
		return nil
	})
	if err != nil {
		t.Fatalf("Hold = %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("WithMoveTask = %v", err)
	}
	if project, err := s.TaskProject(ctx, 12); err != nil || project != "dummy" {
		t.Errorf("project = %q, %v; want dummy", project, err)
	}
}
