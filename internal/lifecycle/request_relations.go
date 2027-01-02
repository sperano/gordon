package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

// LimitFiledBlocker is the deferred_total limit label of a create-task
// waiting for the task an earlier create-task it relates to makes.
const LimitFiledBlocker = "filed-blocker"

// CommandRequests reads how far a stored command got
// (store.Store.CommandProgress).
type CommandRequests interface {
	CommandProgress(ctx context.Context, deliveryKeys []string) (store.CommandProgress, bool, error)
}

// errNoRequests is a create-task relating to an earlier one's task, not
// made yet, with no command reader to tell whether it ever will be.
var errNoRequests = errors.New("no command reader for a create-task's request relations")

// errRequestWaits defers a create-task until the earlier create-task it
// relates to has made its task.
var errRequestWaits = errors.New("waiting for an earlier create-task's task")

// requestCreateKey is the create key of the task r's create-task makes.
func requestCreateKey(r route.NewTaskRequestRelation) string {
	return NewTaskCreateKey(r.Project, r.Key)
}

// madeRequestRelations are the spec's request relations whose tasks
// exist, as plain relations; all is false when one's task does not.
func (e *Executor) madeRequestRelations(ctx context.Context, spec route.NewTaskSpec) (
	rels []route.NewTaskRelation, all bool, err error) {
	all = true
	for _, r := range spec.RequestRelations {
		id, ok, err := e.Gordon.GordonTaskByCreateKey(ctx, requestCreateKey(r))
		switch {
		case err != nil:
			return nil, false, err
		case ok:
			rels = append(rels, route.NewTaskRelation{Kind: r.Kind, Other: id})
		default:
			all = false
		}
	}
	return rels, all, nil
}

// requestRelations are the spec's request relations as plain relations,
// once each earlier create-task has made its task. One still on its way
// defers the action (no failed attempt); one that made no task, and
// never will (refused, failed, or done without one), fails it for good.
func (e *Executor) requestRelations(ctx context.Context, spec route.NewTaskSpec) ([]route.NewTaskRelation, error) {
	if len(spec.RequestRelations) == 0 {
		return nil, nil
	}
	if err := e.requireGordon(); err != nil {
		return nil, err
	}
	rels, all, err := e.madeRequestRelations(ctx, spec)
	if err != nil || all {
		return rels, err
	}
	for _, r := range spec.RequestRelations {
		if err := e.requestSettled(ctx, r); err != nil {
			return nil, err
		}
	}
	// Every missing one settled between the two reads: read again.
	rels, all, err = e.madeRequestRelations(ctx, spec)
	if err == nil && !all {
		err = outcome.Permanent(fmt.Errorf("an earlier create-task this one relates to made no task"))
	}
	return rels, err
}

// requestSettled defers while r's create-task has made no task and is
// not settled yet, and fails for good when it was dropped (requestDropped),
// is not stored, or cannot be read. It is nil when the task exists, and
// also when the command settled without one: requestRelations' re-read
// fails that case.
func (e *Executor) requestSettled(ctx context.Context, r route.NewTaskRequestRelation) error {
	if _, ok, err := e.Gordon.GordonTaskByCreateKey(ctx, requestCreateKey(r)); err != nil || ok {
		return err
	}
	project := e.projectName(r.Project)
	switch {
	case project == "":
		return outcome.Permanent(fmt.Errorf("create-task %s: project %d is not configured", r.Key, r.Project))
	case e.Requests == nil:
		return outcome.Permanent(errNoRequests)
	}
	p, found, err := e.Requests.CommandProgress(ctx, []string{event.ProjectCommandKey(project, r.Key)})
	switch {
	case err != nil:
		return err
	case !found:
		return outcome.Permanent(fmt.Errorf("create-task %s/%s is not stored", project, r.Key))
	case requestDropped(p):
		return outcome.Permanent(fmt.Errorf("create-task %s/%s made no task", project, r.Key))
	case p.State == store.InboxPending || p.OpenActions > 0:
		return outcome.Deferred(fmt.Errorf("%w: %s/%s", errRequestWaits, project, r.Key), LimitFiledBlocker, 0)
	}
	return nil
}

// requestDropped reports a command Gordon decided not to make, or gave
// up making: failed in the inbox, refused or unchanged, or with a
// failed action.
func requestDropped(p store.CommandProgress) bool {
	verdict, _, _ := strings.Cut(p.Note, " ")
	return p.State == store.InboxFailed || verdict == transcript.VerdictRefused ||
		verdict == transcript.VerdictUnchanged || p.FailedActions > 0
}
