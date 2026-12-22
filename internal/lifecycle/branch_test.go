package lifecycle

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// branchCmdKey is the request key of the create-task actions here
// (specAction's key, in typedSpec's project).
const branchCmdKey = "command/project/hollingsworth/" + newTaskCmdKey

// fakeBranches are the branches recorded, by key; fail fails every call.
type fakeBranches struct {
	recorded []store.TranscriptEntry
	fail     error
}

func (b *fakeBranches) RecordKeyedEntry(_ context.Context, e store.TranscriptEntry) error {
	if b.fail != nil {
		return b.fail
	}
	if found, _ := b.TranscriptKeyRecorded(context.Background(), e.Key); !found {
		b.recorded = append(b.recorded, e)
	}
	return nil
}

func (b *fakeBranches) TranscriptKeyRecorded(_ context.Context, key string) (bool, error) {
	if b.fail != nil {
		return false, b.fail
	}
	for _, e := range b.recorded {
		if e.Key == key {
			return true, nil
		}
	}
	return false, nil
}

// branchSpec is typedSpec branched from a message of its parent, task 40.
func branchSpec() route.NewTaskSpec {
	spec := typedSpec()
	spec.Branch = 40
	return spec
}

// branched is the record of Gordon task id branched from task 40.
func branched(id int64) []store.TranscriptEntry {
	return []store.TranscriptEntry{{TaskID: 40, Key: branchCmdKey + "/created", Source: store.SourceGordon,
		Kind: store.KindSubtaskEvent, Detail: "branched", Ref: "task/" + strconv.FormatInt(id, 10), Body: "Fix the parser"}}
}

// TestCreateTaskRecordsItsBranch: once the task is created, its parent's
// thread gets the branch, by the new task's Gordon id; a second run
// records nothing more.
func TestCreateTaskRecordsItsBranch(t *testing.T) {
	_, ex, g, _ := typedWorld(t)
	branches := &fakeBranches{}
	ex.Branches = branches
	a := specAction(t, branchSpec())
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if want := branched(onlyCreated(t, g)); !reflect.DeepEqual(branches.recorded, want) {
		t.Fatalf("recorded %+v, want %+v", branches.recorded, want)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
	if err := ex.createNewTask(ctx, a); err != nil || len(branches.recorded) != 1 {
		t.Fatalf("second run: %v, recorded %+v; want nothing more", err, branches.recorded)
	}
}

// TestCreateTaskIsNotAppliedBeforeItsBranchIsRecorded: a task set up
// whose branch is not in its parent's thread yet is not applied, and the
// retry records it.
func TestCreateTaskIsNotAppliedBeforeItsBranchIsRecorded(t *testing.T) {
	_, ex, _, _ := typedWorld(t)
	down := errors.New("database down")
	branches := &fakeBranches{fail: down}
	ex.Branches = branches
	a := specAction(t, branchSpec())
	if err := ex.Execute(ctx, a); !errors.Is(err, down) || outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want the retryable failure", err)
	}
	branches.fail = nil
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v, want not applied: the branch is not recorded", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(branches.recorded) != 1 {
		t.Fatalf("retry: %v, recorded %+v; want the branch", err, branches.recorded)
	}
}

// TestCreateTaskBranchNeedsItsRecorder: without a recorder a branch
// fails for good once its task is created; a task that is no branch
// needs none.
func TestCreateTaskBranchNeedsItsRecorder(t *testing.T) {
	_, ex, _, _ := typedWorld(t)
	if err := ex.Execute(ctx, specAction(t, branchSpec())); !errors.Is(err, errNoBranches) || !outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want a permanent %v", err, errNoBranches)
	}
	_, ex, _, _ = typedWorld(t)
	if err := ex.Execute(ctx, specAction(t, typedSpec())); err != nil {
		t.Fatalf("no branch: %v", err)
	}
}
