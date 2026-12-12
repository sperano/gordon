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

// reactionEmoji maps the router's reaction names to the emoji Vikunja
// stores (webhook_enricher.FOLLOWUP_REACTION, a discuss follow-up's 💬).
// The router no longer queues the ⏳ of a held request; its name stays
// for the reactions queued before.
var reactionEmoji = map[string]string{"eyes": "👀", "hourglass": "⏳", "speech_balloon": "💬"}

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

// Executor performs the Vikunja actions (the outbox's Executor).
type Executor struct {
	W      *Writer
	Policy profile.Policy
	// Agents are the agent variants' Vikunja users.
	Agents []string
	// AutoAssignUsers caches each opted-in project's configured user's id.
	AutoAssignUsers map[int64]int64
	Runs            Runs
	Lock            Locker
	// Notices reads the records of the notices posted on Vikunja before
	// Thread kept them.
	Notices NoticeLog
	// Thread is where the notices and the agents' replies are recorded,
	// and the messages they are checked against are read.
	Thread Thread
	// Sends keeps the ntfy sends' bookkeeping.
	Sends NtfySends
	// Tasks reads the task row whose status a projection writes.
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

// ErrNotVikunja is an action this executor does not write.
var ErrNotVikunja = errors.New("not a Vikunja action")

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

func (e *Executor) handler(k action.Kind) (handler, bool) {
	switch k {
	case action.AddLabel:
		return handler{e.labelApplied, e.addLabel}, true
	case action.RemoveLabel:
		return handler{e.unlabelApplied, e.removeLabel}, true
	case action.MoveBucket:
		return handler{e.moveApplied, e.move}, true
	case action.Assign:
		return handler{e.assignApplied, e.assign}, true
	case action.AssignIfUnassigned:
		return handler{e.assignIfUnassignedApplied, e.assignIfUnassigned}, true
	case action.SyncLabel:
		return handler{e.syncApplied, e.sync}, true
	case action.React:
		return handler{e.reactApplied, e.react}, true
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
	case action.ProjectStatus:
		return handler{e.projectApplied, e.project}, true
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
		return worker.Permanent(fmt.Errorf("no Vikunja writer for %s", a.Kind))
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

// labelID is the id of the label titled title.
func (e *Executor) labelID(ctx context.Context, title string) (int64, error) {
	label, ok, err := e.W.LabelID(ctx, title)
	switch {
	case err != nil:
		return 0, err
	case !ok:
		return 0, worker.Permanent(fmt.Errorf("no label titled %q visible to Gordon", title))
	}
	return label, nil
}

func (e *Executor) addLabel(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	if only, err := e.gordonOnly(ctx, id); err != nil || only {
		return e.putGordonLabel(ctx, a, id, only, err)
	}
	find := e.labelID
	if a.Detail == route.DetailTrusted {
		find = e.trustedLabelID
	}
	label, err := find(ctx, a.Value)
	if err != nil {
		return err
	}
	return e.W.AddLabel(ctx, id, label)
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

// removeLabel removes every label of that title, by the ids on the task
// (Gordon may not see a label by title it did not create).
func (e *Executor) removeLabel(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	if only, err := e.gordonOnly(ctx, id); err != nil || only {
		return e.putGordonLabel(ctx, a, id, only, err)
	}
	t, err := e.task(ctx, id)
	if err != nil {
		return err
	}
	for _, l := range t.Labels {
		if l.Title == a.Value {
			if err := e.W.RemoveLabel(ctx, id, l.ID); err != nil {
				return err
			}
		}
	}
	return nil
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
	if only, err := e.gordonOnly(ctx, id); err != nil || only {
		if err != nil {
			return err
		}
		return e.Gordon.CloseGordonTask(ctx, id)
	}
	return e.W.MarkDone(ctx, id)
}

// putGordonLabel puts an add-label's label on the Gordon-only task id, or
// takes a remove-label's off: as its trusted creator made it for a
// trusted add (route.DetailTrusted). err is the Gordon-only check's.
func (e *Executor) putGordonLabel(ctx context.Context, a action.Action, id int64, only bool, err error) error {
	if err != nil || !only {
		return err
	}
	creator := ""
	if a.Detail == route.DetailTrusted {
		creator = e.Policy.AutoMergeLabelCreator
	}
	return e.putLabel(ctx, id, a.Value, creator, a.Kind == action.AddLabel)
}
