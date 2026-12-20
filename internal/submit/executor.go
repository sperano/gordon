// Package submit performs Gordon's Kelos writes and follows their
// results: the submit-task executor of the outbox, the observer that
// keeps each run's state current from Kelos, and the run cancellations
// and review supersedes.
package submit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/tasklabel"
	"github.com/sperano/gordon/internal/worker"
)

// TaskAPI is the part of the Kelos Task API Gordon uses (kelos.Client).
type TaskAPI interface {
	Create(ctx context.Context, t kelos.Task) (kelos.Task, error)
	Get(ctx context.Context, name string) (kelos.Task, json.RawMessage, error)
	List(ctx context.Context, selector string) ([]kelos.Task, error)
}

// Runs is the part of the store the executor uses.
type Runs interface {
	RunToSubmit(ctx context.Context, name string) (store.SubmitRun, error)
	RunSubmitted(ctx context.Context, name string, inboxID int64, uid, phase string) error
	ObserveRun(ctx context.Context, name string, inboxID int64, exists bool, phase string) error
	WithAdmission(ctx context.Context, fn func(context.Context) error) error
	TaskResponders(ctx context.Context, task int64, except string) ([]store.Responder, error)
}

// Submission results, the kelos_submissions_total result label.
const (
	ResultCreated   = "created"
	ResultRecovered = "recovered"
	ResultCollision = "collision"
	ResultLimit     = "deferred-limit"
	ResultBranch    = "deferred-branch"
	ResultTask      = "deferred-task"
	ResultAdmission = "deferred-admission"
	ResultRefused   = "refused"
	ResultAmbiguous = "ambiguous"
	ResultError     = "error"
)

// Results lists every submission result.
var Results = []string{ResultCreated, ResultRecovered, ResultCollision, ResultLimit, ResultBranch,
	ResultTask, ResultAdmission, ResultRefused, ResultAmbiguous, ResultError}

// Deferral limit labels (deferred_total{queue="actions"}).
const (
	LimitVariant   = "variant"
	LimitBranch    = "branch"
	LimitTask      = "task"
	LimitAdmission = "admission"
)

// ErrNoTask is a submit action whose run has no built Task.
var ErrNoTask = errors.New("run has no built Task")

// Executor submits runs' Tasks (action.SubmitTask). The Task is the one
// built when the decision was recorded (runs.task), so a retry or a
// recovery submits exactly what was decided. Before creating it, a Task
// of that name is looked for: this generation's (its inbox annotation)
// means the create already landed (a lost response, a crash), another
// submitter's (a legacy spawner during the migration) means the run is
// taken; neither is created twice. The MCP token Secrets the Task reads
// are applied first, so its pod never waits for one. A run past its variant's concurrency
// limit, whose branch another unfinished Task holds in the same
// Workspace (Kelos's branch lock), or whose task another run
// answers first (responders), stays queued instead of waiting in Kelos,
// where a waiting Task would hold a limit slot.
type Executor struct {
	Runs   Runs
	Kelos  TaskAPI
	Limits dispatch.Limits
	// BusyDelay is how long a deferred submission waits.
	BusyDelay time.Duration
	// Now is the clock the unstarted Tasks are aged by (nil: time.Now).
	Now func() time.Time
	// Secrets and MCPTokens apply the MCP token Secrets a Task reads
	// (tokensecret.go); nil, a Task reading one is never submitted.
	Secrets   SecretAPI
	MCPTokens dispatch.TokenMinter
	// Holds is told of each deferred submission (nil: none): the
	// lifecycle labels and explains a held run on its task.
	Holds   Holds
	Metrics *metrics.Metrics
	Log     *slog.Logger
}

// Holds is told of a submission held back from Kelos, on every deferral
// (it writes once per hold). It runs outside the admission lock.
type Holds interface {
	Held(ctx context.Context, r store.SubmitRun, h notice.Hold) error
}

// taskName is the Task name of a submit action's target,
// kelos/<namespace>/<name>.
func taskName(a action.Action) (string, error) {
	prefix := string(action.KelosTask(route.KelosNamespace, ""))
	name, ok := strings.CutPrefix(string(a.Target), prefix)
	if a.Kind != action.SubmitTask || !ok || name == "" || strings.Contains(name, "/") {
		return "", fmt.Errorf("not a submission in %s: %s %s", route.KelosNamespace, a.Kind, a.Target)
	}
	return name, nil
}

// Execute submits the run's Task.
func (e *Executor) Execute(ctx context.Context, a action.Action) error {
	r, err := e.run(ctx, a)
	if err != nil || r.Submitted() {
		return err
	}
	if found, err := e.existing(ctx, r); found || err != nil {
		return err
	}
	if err := e.applyTokenSecrets(ctx, r); err != nil {
		return err
	}
	if !e.locked(r) {
		created, err := e.Kelos.Create(ctx, *r.Task)
		return e.created(ctx, r, created, err)
	}
	return e.createLocked(ctx, r)
}

// createLocked creates the run's Task holding the database-wide admission
// lock: the limit and branch check and the create that follows hold it
// together, so no two submissions, in any replica, both pass a check one
// of them fills; and a cancel stops runs under it, so the
// run is read again and one cancelled since the first read is never
// created.
func (e *Executor) createLocked(ctx context.Context, r store.SubmitRun) error {
	var created kelos.Task
	var createErr error
	var now store.SubmitRun
	var hold *notice.Hold
	locked := false
	if err := e.Runs.WithAdmission(ctx, func(ctx context.Context) error {
		locked = true
		var err error
		if now, err = e.Runs.RunToSubmit(ctx, r.Name); err != nil || now.Submitted() {
			return err
		}
		if e.checked(r) {
			if hold, err = e.admit(ctx, r); err != nil || hold != nil {
				return err
			}
		}
		created, createErr = e.Kelos.Create(ctx, *r.Task)
		return nil
	}); err != nil {
		if !locked && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
			// Queued behind other submissions, nothing sent: a deferral,
			// not an ambiguous, counted attempt.
			e.count(ResultAdmission)
			return worker.Deferred(fmt.Errorf("waiting: %w", err), LimitAdmission, e.BusyDelay)
		}
		return err
	}
	switch {
	case hold != nil:
		return e.held(ctx, r, *hold)
	case now.Stopped():
		e.Log.Info("run stopped before its Task was created", "task", r.Name)
		return worker.Cancelled(store.RunStopped)
	case now.Submitted():
		e.Log.Info("run already submitted by another submitter", "task", r.Name)
		return nil
	}
	return e.created(ctx, r, created, createErr)
}

// checked reports a submission admission checks: its variant has a limit,
// its Task a branch, or it answers a task.
func (e *Executor) checked(r store.SubmitRun) bool {
	return e.variantLimit(r) > 0 || r.Task.Spec.Branch != "" || responder(r)
}

// variantLimit is the limit of the run's variant; a model-free run (a
// post-merge step) has no variant and counts against no limit.
func (e *Executor) variantLimit(r store.SubmitRun) int {
	if r.Variant == "" {
		return 0
	}
	return e.Limits.For(r.Variant)
}

// locked reports a submission created under the admission lock: a checked
// one, or a run a cancel can stop (run.AgentFamilies). Any other is
// created without the lock.
func (e *Executor) locked(r store.SubmitRun) bool {
	return e.checked(r) || slices.Contains(run.AgentFamilies, r.Family)
}

// created records the outcome of the run's create.
func (e *Executor) created(ctx context.Context, r store.SubmitRun, created kelos.Task, err error) error {
	switch {
	case err == nil:
		e.count(ResultCreated)
		e.Log.Info("task created", "task", r.Name, "uid", created.Metadata.UID)
		return e.Runs.RunSubmitted(ctx, r.Name, r.InboxID, created.Metadata.UID, created.Phase())
	case kelos.IsAlreadyExists(err):
		// Created meanwhile, by this run's earlier attempt or by another
		// submitter: classify the Task now there.
		if found, gerr := e.existing(ctx, r); found || gerr != nil {
			return gerr
		}
		return err
	case kelos.IsAmbiguous(err):
		e.count(ResultAmbiguous)
		return worker.Ambiguous(err)
	case kelos.IsRefused(err):
		e.count(ResultRefused)
		return worker.Permanent(err)
	default:
		e.count(ResultError)
		return err
	}
}

// Recover reports whether the run's Task already exists: created by an
// earlier attempt of this generation, or taken by another submitter. A
// run that can never be submitted (none, or no built Task) is not
// applied: Execute then fails it at once instead of the outbox retrying
// it as ambiguous until it dead-letters.
func (e *Executor) Recover(ctx context.Context, a action.Action) (bool, error) {
	r, err := e.run(ctx, a)
	switch {
	case worker.IsPermanent(err):
		return false, nil
	case err != nil || r.Submitted():
		return err == nil, err
	}
	return e.existing(ctx, r)
}

// run reads the action's run; a run without a built Task cannot be
// submitted, ever.
func (e *Executor) run(ctx context.Context, a action.Action) (store.SubmitRun, error) {
	name, err := taskName(a)
	if err != nil {
		return store.SubmitRun{}, worker.Permanent(err)
	}
	r, err := e.Runs.RunToSubmit(ctx, name)
	switch {
	case errors.Is(err, store.ErrNoRun):
		return r, worker.Permanent(fmt.Errorf("%s: %w", name, err))
	case err != nil:
		return r, err
	case r.Task == nil:
		return r, worker.Permanent(fmt.Errorf("%s: %w", name, ErrNoTask))
	}
	return r, nil
}

// existing looks for a Task of the run's name and records it: found is
// true when there is one, whoever created it.
func (e *Executor) existing(ctx context.Context, r store.SubmitRun) (bool, error) {
	t, _, err := e.Kelos.Get(ctx, r.Name)
	switch {
	case kelos.IsNotFound(err):
		return false, nil
	case kelos.IsRefused(err):
		// The read itself is forbidden (RBAC, a bad token): retrying the
		// submission cannot help.
		e.count(ResultRefused)
		return false, worker.Permanent(err)
	case err != nil:
		return false, err
	}
	if t.Metadata.Annotations[dispatch.InboxAnnotation] == strconv.FormatInt(r.InboxID, 10) {
		e.count(ResultRecovered)
		e.Log.Info("task already created by this run", "task", r.Name, "uid", t.Metadata.UID)
		return true, e.Runs.RunSubmitted(ctx, r.Name, r.InboxID, t.Metadata.UID, t.Phase())
	}
	// Another submitter's Task holds the name: the run is taken, as the
	// legacy name deduplication made it; the observer follows that Task.
	e.count(ResultCollision)
	e.Log.Warn("task name taken by another submitter; not submitting", "task", r.Name,
		"uid", t.Metadata.UID, "phase", t.Phase())
	return true, e.Runs.ObserveRun(ctx, r.Name, r.InboxID, true, t.Phase())
}

// held defers a submission admit held back, once the admission lock is
// released: the hook's store write needs a pool connection of its own. A
// hook that failed leaves the deferral standing; the next one tries again.
func (e *Executor) held(ctx context.Context, r store.SubmitRun, h notice.Hold) error {
	limit, result := LimitVariant, ResultLimit
	switch h.Reason {
	case notice.HoldBranch:
		limit, result = LimitBranch, ResultBranch
	case notice.HoldTask:
		limit, result = LimitTask, ResultTask
	}
	e.count(result)
	if e.Holds != nil {
		if err := e.Holds.Held(ctx, r, h); err != nil {
			e.Log.Warn("held run not reported on its task", "task", r.Name, "error", err)
		}
	}
	return worker.Deferred(errors.New(h.Message()), limit, e.BusyDelay)
}

// admit holds back a submission Kelos cannot run yet: another run answers
// its task first, its branch is held in its Workspace, or its
// variant's limit is full. A Task that never started (unstarted) holds
// no slot: it is reported, loudly, not counted.
func (e *Executor) admit(ctx context.Context, r store.SubmitRun) (*notice.Hold, error) {
	tasks, err := e.Kelos.List(ctx, "")
	if kelos.IsRefused(err) {
		// The list is forbidden, as a refused lookup: dead-letter.
		e.count(ResultRefused)
		return nil, worker.Permanent(err)
	}
	if err != nil {
		return nil, err
	}
	if hold, err := e.answeredFirst(ctx, r, tasks); hold != nil || err != nil {
		return hold, err
	}
	return e.admitTasks(r, tasks), nil
}

// admitTasks holds back a submission whose branch an unfinished Task
// holds in its Workspace or whose variant's limit is full. The limit
// counts the variant's Tasks of the run's account alone (sameAccount):
// each account of a runner is a budget of its own, and a run of no
// account shares the one of the variant's Tasks of none.
func (e *Executor) admitTasks(r store.SubmitRun, tasks []kelos.Task) *notice.Hold {
	limit := e.variantLimit(r)
	account := r.Task.Metadata.Labels[dispatch.AccountLabel]
	branch, ws := r.Task.Spec.Branch, r.Task.WorkspaceName()
	now := e.now()
	running, stale, skipped := 0, 0, []string(nil)
	for _, t := range tasks {
		if t.Metadata.Name == r.Name || t.Finished() {
			continue
		}
		if branch != "" && t.Spec.Branch == branch && t.WorkspaceName() == ws {
			return &notice.Hold{Run: r.Name, Reason: notice.HoldBranch, Branch: branch, Holder: t.Metadata.Name}
		}
		never := unstarted(t, now)
		if never {
			stale++
		}
		if tasklabel.Get(t.Metadata.Labels, tasklabel.Variant) != r.Variant || !sameAccount(t, *r.Task, account) ||
			t.Phase() == kelos.PhaseWaiting {
			continue
		}
		if never {
			skipped = append(skipped, t.Metadata.Name)
			continue
		}
		running++
	}
	e.Metrics.UnstartedTasks.Set(float64(stale))
	if len(skipped) > 0 {
		e.Log.Warn("variant limit skips Tasks that never started", "variant", r.Variant, "tasks", skipped,
			"grace", UnstartedGrace.String())
	}
	if limit > 0 && running >= limit {
		return &notice.Hold{Run: r.Name, Reason: notice.HoldLimit, Variant: r.Variant, Account: account, Running: running,
			Limit: limit}
	}
	return nil
}

// sameAccount reports whether Task t counts against the budget of
// account, the account of run Task run: by t's dispatch.AccountLabel,
// and, for a t without the label (one started before its runner listed
// accounts), by the credential Secret it runs on, so it counts against
// the account whose Secret it uses rather than the budget of none. A run
// of no account counts every Task without the label, as before accounts.
func sameAccount(t, run kelos.Task, account string) bool {
	label, labelled := t.Metadata.Labels[dispatch.AccountLabel]
	if labelled || account == "" {
		return label == account
	}
	secret := credentialSecret(t)
	return secret != "" && secret == credentialSecret(run)
}

// credentialSecret is the name of the Secret Task t's agent runs on, ""
// for none.
func credentialSecret(t kelos.Task) string {
	w := t.Spec.Worker
	if w == nil || w.Credentials == nil || w.Credentials.SecretRef == nil {
		return ""
	}
	return w.Credentials.SecretRef.Name
}

func (e *Executor) count(result string) {
	e.Metrics.Submissions.WithLabelValues(result).Inc()
}
