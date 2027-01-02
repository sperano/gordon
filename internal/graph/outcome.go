package graph

import (
	"context"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

// commandOutcome is what the transcript of task id says of the command a
// mutation stored on it under key: its refusal notice (keyed by the
// command and transcript.RefusalKeySuffix, its detail the verdict and
// the reason), else its entry, else what its stored row says (a command
// with no entry: on a task no configured project holds, or
// dead-lettered), else nothing yet.
func (r *Resolver) commandOutcome(ctx context.Context, id ID, key string) (*CommandOutcome, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	task, err := r.existingTaskID(ctx, id, ErrNoTask)
	if err != nil {
		return nil, err
	}
	command := event.Command{Key: event.WebKeyPrefix + key, Task: task}.DeliveryKey()
	refused := command + transcript.RefusalKeySuffix
	entries, err := r.Store.EntriesByKey(ctx, []string{command, refused})
	if err != nil {
		return nil, err
	}
	recorded := false
	for _, e := range entries {
		if e.Key == refused {
			return refusedOutcome(e.Detail), nil
		}
		recorded = true
	}
	if recorded {
		return &CommandOutcome{State: CommandStateRecorded}, nil
	}
	return r.storedOutcome(ctx, command, CommandStateRecorded)
}

// createTaskOutcome is what the row of the createTask stored in project
// under key says of it: RECORDED once its task is created (the note its
// action leaves), with the created task's Gordon id, WAITING before.
func (r *Resolver) createTaskOutcome(ctx context.Context, project, key string) (*CommandOutcome, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	proj, ok := r.Routing.ProjectNamed(project)
	if !ok {
		return nil, ErrUnknownProject
	}
	o, err := r.storedOutcome(ctx, event.ProjectCommandKey(project, event.WebKeyPrefix+key), CommandStateWaiting)
	if err != nil || o.State != CommandStateRecorded {
		return o, err
	}
	return r.withCreatedTask(ctx, o, lifecycle.NewTaskCreateKey(proj.ID, event.WebKeyPrefix+key))
}

// withCreatedTask is o with the Gordon id of the task createKey made;
// o unchanged while the store holds none under it.
func (r *Resolver) withCreatedTask(ctx context.Context, o *CommandOutcome, createKey string) (*CommandOutcome, error) {
	id, ok, err := r.Store.GordonTaskByCreateKey(ctx, createKey)
	if err != nil || !ok {
		return o, err
	}
	task := ID(id)
	o.Task = &task
	return o, nil
}

// storedOutcome is what the inbox row stored under the delivery key says
// of its command: WAITING while it is pending (or none is stored),
// FAILED once dead-lettered, and once done its note's outcome: a
// verdict (REFUSED), a create-task's action's (RECORDED once created,
// FAILED), or decided, which is done (a command decided whose entry is
// missing) or not yet (a create-task whose task is being created).
func (r *Resolver) storedOutcome(ctx context.Context, deliveryKey string, decided CommandState) (*CommandOutcome, error) {
	st, ok, err := r.Store.CommandStatus(ctx, deliveryKey)
	switch {
	case err != nil:
		return nil, err
	case !ok || st.State == store.InboxPending:
		return &CommandOutcome{State: CommandStateWaiting}, nil
	case st.State == store.InboxFailed:
		return failedOutcome(st.Note), nil
	}
	verdict, why, _ := strings.Cut(st.Note, " ")
	switch verdict {
	case transcript.VerdictRefused, transcript.VerdictUnchanged:
		return refusedOutcome(st.Note), nil
	case store.NoteFailed:
		return failedOutcome(why), nil
	case store.NoteCreated:
		return &CommandOutcome{State: CommandStateRecorded}, nil
	}
	return &CommandOutcome{State: decided}, nil
}

// refusedOutcome reads a verdict, "refused <reason>" or "unchanged
// <reason>" (a bare word is its own reason).
func refusedOutcome(detail string) *CommandOutcome {
	verdict, reason, _ := strings.Cut(detail, " ")
	if reason == "" {
		reason = verdict
	}
	return &CommandOutcome{State: CommandStateRefused, Unchanged: verdict == transcript.VerdictUnchanged, Reason: &reason}
}

// deadLettered is a failure's reason when its row says none.
const deadLettered = "dead-lettered"

// failedOutcome is a command Gordon gave up on, for reason.
func failedOutcome(reason string) *CommandOutcome {
	if strings.TrimSpace(reason) == "" {
		reason = deadLettered
	}
	return &CommandOutcome{State: CommandStateFailed, Reason: &reason}
}
