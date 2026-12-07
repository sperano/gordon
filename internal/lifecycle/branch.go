package lifecycle

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
	"github.com/sperano/gordon/internal/worker"
)

// Branches records a task branched from a message in its parent's
// thread once it is created (store.Store.RecordKeyedEntry), and finds
// the record again (store.Store.TranscriptKeyRecorded).
type Branches interface {
	RecordKeyedEntry(ctx context.Context, e store.TranscriptEntry) error
	TranscriptKeyRecorded(ctx context.Context, key string) (bool, error)
}

// errNoBranches is a branch's create-task with no thread writer.
var errNoBranches = errors.New("no branch recorder")

// errNoBranchRow is a branch whose task row is not written yet: the
// record names the row, so it waits for it.
var errNoBranchRow = errors.New("the created task has no row yet")

// branchCommand is the request key of the create-task action a created.
func branchCommand(a action.Action, spec route.NewTaskSpec) string {
	return event.ProjectCommandKey(spec.Project, a.Value)
}

// branchRecorded reports the created task recorded in its parent's
// thread, or no thread to record it in (a task branched from nothing).
func (e *Executor) branchRecorded(ctx context.Context, a action.Action, spec route.NewTaskSpec) (bool, error) {
	if spec.Branch == 0 {
		return true, nil
	}
	if e.Branches == nil {
		return false, worker.Permanent(errNoBranches)
	}
	recorded, err := e.Branches.TranscriptKeyRecorded(ctx, branchCommand(a, spec)+transcript.BranchCreatedSuffix)
	if err != nil {
		return false, fmt.Errorf("reading the branch's record: %w", err)
	}
	return recorded, nil
}

// recordBranch records the created Vikunja task id in the thread of the
// parent it was branched from, by its row's Gordon id (the stamp wrote
// the row), unless it is recorded already.
func (e *Executor) recordBranch(ctx context.Context, a action.Action, id int64, spec route.NewTaskSpec) error {
	if recorded, err := e.branchRecorded(ctx, a, spec); err != nil || recorded {
		return err
	}
	if e.Tasks == nil {
		return worker.Permanent(errNoNewTaskRows)
	}
	gordon, _, err := e.Tasks.TaskByVikunjaID(ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return errNoBranchRow
	case err != nil:
		return fmt.Errorf("reading the task row: %w", err)
	}
	return e.Branches.RecordKeyedEntry(ctx, transcript.CreatedBranch(spec.Branch, branchCommand(a, spec), gordon, spec.Title))
}
