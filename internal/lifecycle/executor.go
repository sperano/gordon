package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// Runs reads the runs a notice names.
type Runs interface {
	RunInfo(ctx context.Context, name string) (store.RunInfo, error)
}

// Locker serialises the check and the post of notices on one target, so
// two decisions of one task never post the same notice twice.
type Locker interface {
	WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error
}

// noticeLockTimeout bounds the check and the write held under a target
// lock, so a slow Vikunja or store cannot keep the lock's session held
// for longer. A write cut short is ambiguous and
// recovered by its check.
const noticeLockTimeout = time.Minute

// TaskMessages reads a Kelos Task's status message ("" when it is gone);
// an error is a read that failed and is retried.
type TaskMessages func(ctx context.Context, name string) (string, error)

// TaskLimits reads the limit that stopped a Kelos Task ("" when it is
// gone or tells none); an error is a read that failed and is retried.
type TaskLimits func(ctx context.Context, name string) (string, error)

// Executor performs the task lifecycle's actions (the outbox's Executor).
type Executor struct {
	Policy profile.Policy
	// Agents are the agent variants' users.
	Agents []string
	Runs   Runs
	Lock   Locker
	// Notices reads the records of the notices posted on Vikunja before
	// Thread kept them.
	Notices NoticeLog
	// Thread is where the notices and the agents' replies are recorded,
	// and the messages they are checked against are read.
	Thread Thread
	// Sends keeps the ntfy sends' bookkeeping.
	Sends NtfySends
	// Tasks reads the task row whose status a notice checks.
	Tasks TaskRows
	Links Links
	// VerboseStart posts the full start notice (opener, model, effort,
	// Task, links, closer); false posts only the Task's name, linked to
	// the task's page when the web app's URL is configured.
	VerboseStart bool
	Messages     TaskMessages
	// Limits reads a stopped Task's limit for its restart notices;
	// MaxRestarts is the restarts a chain may take, which they name.
	Limits      TaskLimits
	MaxRestarts int
	// Namespace is the Kelos namespace a failure notice's retry names.
	Namespace string
	// Ntfy sends ready heads (nil: a notify action fails).
	Ntfy *Ntfy
	// PushTasks are the push-trigger rules a create-push-task action
	// names; PushRows finds the tasks a rule created (nil: the action
	// fails).
	PushTasks []profile.PushTask
	PushRows  PushTaskRows
	// Starts queues a push task's start command and a created task's
	// first message (nil: a create-push-task action, or a create-task
	// sent at once, fails once its task is set up).
	Starts Starts
	// Branches records a created task branched from a message in its
	// parent's thread (nil: such a create-task fails once its task is
	// set up).
	Branches Branches
	// MajorTasks are the repositories a create-major-task action may
	// name; PRs reads the pull request its task describes and MajorRows
	// finds the task of its update (nil: the action fails).
	MajorTasks []profile.MajorTask
	PRs        PullRequests
	MajorRows  MajorTaskRows
	// ParallelProjects are the Vikunja ids of the projects whose chains
	// run their subtasks in parallel (profile.Project.ParallelSubtasks):
	// a chain-started notice on a parent of one says so.
	ParallelProjects map[int64]bool
	// Proposals reads and links the agent subtasks a create-task creates
	// (nil: such a create-task fails).
	Proposals Proposals
	// TaskAgents writes the agent of a set-agent's task row (nil: a
	// set-agent fails).
	TaskAgents TaskAgents
	// TaskMoves writes the project of a move-task's task row (nil: a
	// move-task fails).
	TaskMoves TaskMoves
	// Gordon reads and writes the Gordon-only tasks: every task Gordon
	// creates is one, and every write on one goes there instead of
	// Vikunja (nil: tasks are read from Vikunja alone, and a create
	// fails). Projects are the configured projects, whose Vikunja ids a
	// Gordon-only task's read shows.
	Gordon   GordonOnlyTasks
	Projects []ProjectRef
	// Uploads reads the files a create-task attaches and copies them into
	// the task's attachments (nil: a create-task with attachments fails
	// once its task is set up).
	Uploads Uploads
}

// Starts queues Gordon's own start commands in the inbox
// (store.Store.Enqueue), each unless its key is stored already, and finds
// one queued by its delivery key (store.Store.Queued).
type Starts interface {
	Enqueue(ctx context.Context, ds []store.Delivery) (int, error)
	Queued(ctx context.Context, key string) (bool, error)
}

// ErrNotVikunja is an action this executor does not write: its target
// names no task (vikunja/task/<task key>, the targets' legacy form).
var ErrNotVikunja = errors.New("not a task action")

// target parses vikunja/task/<id> or vikunja/comment/<id>.
func target(a action.Action) (kind string, id int64, err error) {
	parts := strings.Split(string(a.Target), "/")
	if len(parts) != 3 || parts[0] != "vikunja" {
		return "", 0, worker.Permanent(fmt.Errorf("%w: %s", ErrNotVikunja, a.Target))
	}
	id, err = strconv.ParseInt(parts[2], 10, 64)
	if err != nil || id <= 0 {
		return "", 0, worker.Permanent(fmt.Errorf("%w: %s", ErrNotVikunja, a.Target))
	}
	return parts[1], id, nil
}

func taskTarget(a action.Action) (int64, error) {
	kind, id, err := target(a)
	if err == nil && kind != "task" {
		err = worker.Permanent(fmt.Errorf("%s needs a task target: %s", a.Kind, a.Target))
	}
	return id, err
}

// handler is one kind: applied checks whether the write is already
// there (nothing left to do), write makes it.
type handler struct {
	applied func(ctx context.Context, a action.Action) (bool, error)
	write   func(ctx context.Context, a action.Action) error
}

// retired is the handler of a kind that wrote Vikunja's card alone (a
// bucket move, a reaction on a comment, a status label projected on the
// card): with Vikunja gone, an action of it queued before is applied.
var retired = handler{
	applied: func(context.Context, action.Action) (bool, error) { return true, nil },
	write:   func(context.Context, action.Action) error { return nil },
}

func (e *Executor) handler(k action.Kind) (handler, bool) {
	switch k {
	case action.AddLabel:
		return handler{e.labelApplied, e.addLabel}, true
	case action.RemoveLabel:
		return handler{e.unlabelApplied, e.removeLabel}, true
	case action.MoveBucket, action.React, action.ProjectStatus:
		return retired, true
	case action.Assign:
		return handler{e.assignApplied, e.assign}, true
	case action.AssignIfUnassigned:
		return handler{e.assignIfUnassignedApplied, e.assignIfUnassigned}, true
	case action.SyncLabel:
		return handler{e.syncApplied, e.sync}, true
	case action.MarkDone:
		return handler{e.doneApplied, e.markDone}, true
	case action.PostNotice:
		return handler{e.noticeApplied, e.postNotice}, true // checks again under the target lock
	case action.Notify:
		return handler{e.notifyApplied, e.notify}, true // checks again under the target lock
	case action.CreatePushTask:
		return handler{e.pushTaskApplied, e.createPushTask}, true // checks again under the target lock
	case action.CreateMajorTask:
		return handler{e.majorTaskApplied, e.createMajorTask}, true // checks again under the target lock
	case action.SetRelation:
		return handler{e.relationApplied, e.setRelation}, true
	case action.CreateSubtask:
		return handler{e.subtaskApplied, e.createSubtask}, true // checks again under the target lock
	case action.CreateTask:
		return handler{e.newTaskApplied, e.createNewTask}, true // checks again under the target lock
	case action.SetAgent:
		return handler{e.setAgentApplied, e.setAgent}, true
	case action.MoveTask:
		return handler{e.moveTaskApplied, e.moveTask}, true
	}
	return handler{}, false
}

// Execute makes the write unless it is already there.
func (e *Executor) Execute(ctx context.Context, a action.Action) error {
	h, ok := e.handler(a.Kind)
	if !ok {
		return worker.Permanent(fmt.Errorf("no task writer for %s", a.Kind))
	}
	return e.once(ctx, h, a)
}

// once makes the write unless it is there, then queues the update of
// each Gordon-only task it changed (announce), which a retry after a
// write that landed queues too.
func (e *Executor) once(ctx context.Context, h handler, a action.Action) error {
	done, err := h.applied(ctx, a)
	if err != nil {
		return err
	}
	if !done {
		if err := h.write(ctx, a); err != nil {
			return err
		}
	}
	return e.announce(ctx, a)
}

// Recover reports whether the write is there, with the updates of the
// Gordon-only tasks it changed queued.
func (e *Executor) Recover(ctx context.Context, a action.Action) (bool, error) {
	h, ok := e.handler(a.Kind)
	if !ok {
		return false, nil
	}
	done, err := h.applied(ctx, a)
	if err != nil || !done {
		return false, err
	}
	return e.announced(ctx, a)
}

func hasLabel(t Task, title string) bool {
	return slices.ContainsFunc(t.Labels, func(l Label) bool { return l.Title == title })
}

func (e *Executor) labelApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return false, err
	}
	has := hasLabel(t, a.Value)
	if a.Detail == route.DetailTrusted {
		if err := e.trustedCreator(a.Value); err != nil {
			return false, err
		}
		has = hasLabelBy(t, a.Value, e.Policy.AutoMergeLabelCreator)
	}
	if !has {
		return false, nil
	}
	return e.autoMergeSynced(ctx, id, a.Value)
}

// held reports a run still waiting for its Task: a held run's notice is
// not posted once it started or stopped.
func (e *Executor) held(ctx context.Context, name string) (bool, error) {
	r, err := e.Runs.RunInfo(ctx, name)
	if errors.Is(err, store.ErrUnknownRun) {
		return false, nil
	}
	return err == nil && r.State == store.RunSubmitting, err
}

func (e *Executor) addLabel(ctx context.Context, a action.Action) error {
	return e.putActionLabel(ctx, a)
}

func (e *Executor) unlabelApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return false, err
	}
	if hasLabel(t, a.Value) {
		return false, nil
	}
	return e.autoMergeSynced(ctx, id, a.Value)
}

// removeLabel takes the label of that title off the task.
func (e *Executor) removeLabel(ctx context.Context, a action.Action) error {
	return e.putActionLabel(ctx, a)
}

func (e *Executor) doneApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	t, err := e.task(ctx, id)
	return err == nil && t.Done, err
}

func (e *Executor) markDone(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	return e.Gordon.CloseGordonTask(ctx, id)
}

// putActionLabel puts an add-label's label on its task, or takes a
// remove-label's off: as its trusted creator made it for a trusted add
// (route.DetailTrusted).
func (e *Executor) putActionLabel(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	creator := ""
	if a.Detail == route.DetailTrusted {
		if err := e.trustedCreator(a.Value); err != nil {
			return err
		}
		creator = e.Policy.AutoMergeLabelCreator
	}
	return e.putLabel(ctx, id, a.Value, creator, a.Kind == action.AddLabel)
}

// trustedCreator fails a trusted label write for good when no trusted
// creator is configured: the label could never count as trusted.
func (e *Executor) trustedCreator(title string) error {
	if e.Policy.AutoMergeLabelCreator == "" {
		return worker.Permanent(fmt.Errorf("no trusted creator configured for label %q", title))
	}
	return nil
}
