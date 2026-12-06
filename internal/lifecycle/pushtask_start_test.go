package lifecycle

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// startQueuedWrite is the write fakeStarts records when it queues the
// start command of a task: "QUEUE <delivery key>".
const startQueuedWrite = "QUEUE "

// fakeStarts is the inbox the start commands go to: it records each new
// one, and its queueing among the fake Vikunja's writes, in order.
type fakeStarts struct {
	f      *fakeVikunja
	queued []store.Delivery
	// fail fails every Enqueue and Queued.
	fail error
}

func (s *fakeStarts) Enqueue(_ context.Context, ds []store.Delivery) (int, error) {
	if s.fail != nil {
		return 0, s.fail
	}
	n := 0
	for _, d := range ds {
		if found, _ := s.Queued(ctx, d.DeliveryKey); !found {
			s.queued = append(s.queued, d)
			s.f.mu.Lock()
			s.f.writes = append(s.f.writes, startQueuedWrite+d.DeliveryKey)
			s.f.mu.Unlock()
			n++
		}
	}
	return n, nil
}

func (s *fakeStarts) Queued(_ context.Context, key string) (bool, error) {
	if s.fail != nil {
		return false, s.fail
	}
	return slices.ContainsFunc(s.queued, func(d store.Delivery) bool { return d.DeliveryKey == key }), nil
}

// queueStart is the write of task 1001's start command.
const queueStart = startQueuedWrite + "command/task/1001/gordon-push-task"

// TestCreatePushTaskStartsAnUnstartedTask: a labelled, assigned task
// whose run has not started and whose start command is not queued (its
// setup stopped before it; an old in-progress label is not read) is not
// applied, and Execute queues its start; then it is applied. Its card is
// not read: one already in Doing is started all the same.
func TestCreatePushTaskStartsAnUnstartedTask(t *testing.T) {
	for _, bucket := range []string{"To-Do", "Doing"} {
		t.Run(bucket, func(t *testing.T) {
			f := pushFake(t)
			f.put(setUp(70, bucket, Label{ID: 1, Title: "in progress"}))
			ex := pushExecutor(f, pushRule())
			ex.Tasks.(*fakeRows).status[70] = store.StatusBacklog
			a := action.PushTask(3, "agentshared", pushSHA)
			if applied, err := ex.Recover(ctx, a); err != nil || applied {
				t.Fatalf("Recover = %v, %v, want not applied", applied, err)
			}
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			want := []string{startQueuedWrite + "command/task/70/gordon-push-task"}
			if !slices.Equal(f.writes, want) {
				t.Fatalf("writes %v, want %v", f.writes, want)
			}
			if applied, err := ex.Recover(ctx, a); err != nil || !applied {
				t.Fatalf("Recover after = %v, %v, want applied", applied, err)
			}
		})
	}
}

// TestCreatePushTaskWithoutAStartQueue: an executor with no start queue,
// or a queue that fails, refuses the start (the former for good) and
// cannot tell it applied.
func TestCreatePushTaskWithoutAStartQueue(t *testing.T) {
	f := pushFake(t)
	f.put(setUp(70, "To-Do"))
	ex := pushExecutor(f, pushRule())
	ex.Starts = nil
	a := action.PushTask(3, "agentshared", pushSHA)
	if err := ex.Execute(ctx, a); !worker.IsPermanent(err) || !errors.Is(err, errNoStarts) {
		t.Fatalf("Execute = %v, want permanent %v", err, errNoStarts)
	}
	if _, err := ex.Recover(ctx, a); !worker.IsPermanent(err) || !errors.Is(err, errNoStarts) {
		t.Fatalf("Recover = %v, want permanent %v", err, errNoStarts)
	}
	down := errors.New("inbox down")
	ex.Starts = &fakeStarts{f: f, fail: down}
	if err := ex.Execute(ctx, a); !errors.Is(err, down) || worker.IsPermanent(err) {
		t.Fatalf("Execute = %v, want the retried %v", err, down)
	}
	if _, err := ex.Recover(ctx, a); !errors.Is(err, down) {
		t.Fatalf("Recover = %v, want %v", err, down)
	}
}
