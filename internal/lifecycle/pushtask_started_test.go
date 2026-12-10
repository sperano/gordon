package lifecycle

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
)

// TestCreatePushTaskLeavesAStartedTask: a commit's task whose run
// started (its row running, in review, ready to merge or waiting on the
// owner) is applied, and a later catch-up of the same head neither moves
// its card nor queues another start.
func TestCreatePushTaskLeavesAStartedTask(t *testing.T) {
	for _, status := range []store.TaskStatus{store.StatusRunning, store.StatusReview, store.StatusReadyToMerge,
		store.StatusWaitingOnYou} {
		t.Run(string(status), func(t *testing.T) {
			f := pushFake(t)
			f.put(setUp(70, "Review"))
			ex := pushExecutor(f, pushRule())
			ex.Tasks.(*fakeRows).status[70] = status
			a := action.PushTask(3, "agentshared", pushSHA)
			if applied, err := ex.Recover(ctx, a); err != nil || !applied {
				t.Fatalf("Recover = %v, %v, want applied", applied, err)
			}
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if len(f.writes) != 0 || f.inBucket(70, 1) != "Review" {
				t.Fatalf("writes %v, bucket %s, want none and Review", f.writes, f.inBucket(70, 1))
			}
		})
	}
}

// TestCreatePushTaskStartedReadFails: a failed row read is the action's
// error, in the recovery and in the write, and nothing is written.
func TestCreatePushTaskStartedReadFails(t *testing.T) {
	f := pushFake(t)
	f.put(setUp(70, "To-Do"))
	ex := pushExecutor(f, pushRule())
	rows := ex.Tasks.(*fakeRows)
	rows.err = errors.New("db down")
	a := action.PushTask(3, "agentshared", pushSHA)
	if _, err := ex.Recover(ctx, a); !errors.Is(err, rows.err) {
		t.Fatalf("Recover = %v, want the row read's error", err)
	}
	if err := ex.Execute(ctx, a); !errors.Is(err, rows.err) || len(f.writes) != 0 {
		t.Fatalf("Execute = %v, writes %v; want the row read's error and none", err, f.writes)
	}
}
