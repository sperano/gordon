// Package restart restarts Gordon's runs that a subscription limit
// stopped (limit_reaper.py), once the limit reset: a Kelos Task the limit
// stopped has failed for good, and nothing fires when the limit resets.
//
// Each pass takes the failed runs of the configured projects that it has
// not decided about yet, reads the
// namespace's Tasks once, and for each group of runs that must not run at
// the same time (one task, one reviewer on one pull request, one
// pull request's follow-ups) with no Task still pending or running,
// restarts the newest limit stop as <name>-retry<n> (at most MaxRestarts
// in a chain), supersedes the older ones, and gives up after the last
// restart. The restart is an ordinary run of the stopped run's
// generation: the outbox submits it (its limits, its held branch), the
// observer follows it, a cancel command stops it. Every decision is
// recorded on the stopped run in the transaction that queues its writes,
// so no restart is made twice.
package restart

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/tasklabel"
)

// Defaults: limit_reaper.py's MAX_RESTARTS, RESET_GRACE_SECONDS and
// FALLBACK_DELAY_SECONDS, and the failed runs one pass decides about.
const (
	DefaultMaxRestarts = 3
	DefaultGrace       = 2 * time.Minute
	DefaultFallback    = time.Hour
	DefaultBatch       = 200
)

// reviewRole is the role of a review Task, grouped by reviewer and pull
// request (limit_reaper.group_key).
const reviewRole = "pr-review"

// modelFreeRoles are limit_reaper.MODEL_FREE_ROLES: Tasks that run no
// model never stop at a limit and hold no group.
var modelFreeRoles = []string{"conflict-reconcile", "merge-close", "pr-open", "pr-readiness"}

// followUpSuffix is limit_reaper.FOLLOW_UP_SUFFIX: a follow-up's request
// kind and id, the legacy letter or a run.FollowUpKindCode, or a CI or
// thread fix's run.CIKind or run.ThreadKind and short head.
var followUpSuffix = regexp.MustCompile(`-(?:(?:[clpr]|` +
	run.FollowUpKindCode("c") + `|` + run.FollowUpKindCode("l") + `|` + run.FollowUpKindCode("r") + `)\d+|` +
	`(?:` + run.CIKind + `|` + run.ThreadKind + `)[0-9a-f]+)$`)

// taskLedFollowUp is a PR follow-up's name without its request kind and
// id: task-led <lead>-<workspace>-followup-<pr> (grdn-<id>,
// run.TaskLeadPattern; the workspace maybe shortened to its
// run.WorkspaceCode), or notask-<workspace>-followup-<pr>
// or the older pr-<workspace>-followup-<pr> for a pull request with no
// task. followUpGroupName rewrites it to the older
// pr-followup-<workspace>-<pr>, so every form of one pull request's
// follow-ups shares a group.
var taskLedFollowUp = regexp.MustCompile(`^(?:` + run.TaskLeadPattern + `|notask|pr)-(.+)-followup-(\d+)$`)

// followUpGroupPrefix starts the name a follow-up groups on.
const followUpGroupPrefix = "pr-followup-"

// Store is the part of the store the pass uses.
type Store interface {
	FailedUndecided(ctx context.Context, projects []string, limit int) ([]store.FailedRun, error)
	DecideFailed(ctx context.Context, f store.FailedRun, mark string, restart *route.Run, fd route.FamilyDecision) (bool, error)
}

// TaskLister lists the namespace's Kelos Tasks.
type TaskLister interface {
	List(ctx context.Context, selector string) ([]kelos.Task, error)
}

// AccountSettingsReader reads the subscription accounts' settings
// (store.Store.AccountSettings).
type AccountSettingsReader interface {
	AccountSettings(ctx context.Context) (route.AccountSettings, error)
}

// Reaper is the limit restart pass (a worker.Pass).
type Reaper struct {
	Store Store
	Kelos TaskLister
	// Config is the routing a restart's copy is re-pinned to: its
	// variant's current model and image (dispatch.Repinned).
	Config profile.Config
	// Accounts reads the accounts' settings, so a restart leaves an
	// account the owner turned off (dispatch.OffAccountMoved); without
	// it every account is offered.
	Accounts AccountSettingsReader
	// MaxRestarts bounds a chain; Grace is waited after the reset,
	// Fallback after the completion when no reset time is known.
	MaxRestarts     int
	Grace, Fallback time.Duration
	Batch           int
	Now             func() time.Time
	Metrics         *metrics.Metrics
	Log             *slog.Logger
}

// stopped is a failed run with its Task.
type stopped struct {
	run  store.FailedRun
	task kelos.Task
}

// Once runs one pass. A decision that fails does not stop the others.
func (r *Reaper) Once(ctx context.Context) error {
	projects := r.projects()
	if len(projects) == 0 {
		return nil
	}
	failed, err := r.Store.FailedUndecided(ctx, projects, cmp.Or(r.Batch, DefaultBatch))
	if err != nil || len(failed) == 0 {
		return err
	}
	tasks, err := r.Kelos.List(ctx, "")
	if err != nil {
		return err
	}
	groups, busy, errs := r.sort(ctx, failed, tasks)
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if busy[k] {
			r.Log.Debug("limit stop waits for a running Task of its group", "task", groups[k][0].run.Name)
			continue
		}
		errs = append(errs, r.group(ctx, groups[k]))
	}
	return errors.Join(errs...)
}

// projects are the configured projects, each once: Gordon restarts their
// limit stops.
func (r *Reaper) projects() []string {
	var out []string
	for _, p := range r.Config.Projects {
		if !slices.Contains(out, p.Name) {
			out = append(out, p.Name)
		}
	}
	return out
}

// sort groups the failed runs whose Task the limit stopped, decides the
// others (none: a plan run's stop included, whose end failed its
// planning request, submit.PlanRuns), and reports the groups with a Task
// still unfinished. A
// run whose Task is not listed is left for the observer (it is gone); one
// whose listed Task is another generation's or submitter's is none of
// this run's business.
func (r *Reaper) sort(ctx context.Context, failed []store.FailedRun, tasks []kelos.Task) (map[string][]stopped, map[string]bool, []error) {
	byName := map[string]kelos.Task{}
	busy := map[string]bool{}
	for _, t := range tasks {
		byName[t.Metadata.Name] = t
		if !slices.Contains(modelFreeRoles, tasklabel.Get(t.Metadata.Labels, tasklabel.Role)) && !t.Finished() {
			busy[groupKey(t)] = true
		}
	}
	groups := map[string][]stopped{}
	var errs []error
	for _, f := range failed {
		t, ok := byName[f.Name]
		switch {
		case !ok:
		case t.Metadata.Annotations[inboxAnnotation] != fmt.Sprint(f.InboxID) || !t.LimitStop() ||
			f.Identity.Family == run.TaskPlan:
			errs = append(errs, r.decide(ctx, f, store.LimitNone, nil, nil))
		default:
			groups[groupKey(t)] = append(groups[groupKey(t)], stopped{f, t})
		}
	}
	return groups, busy, errs
}

// groupKey is limit_reaper.group_key: one task, one reviewer on
// one pull request (any head), or one pull request's follow-ups (the
// name without its comment or review id, the task-led and pr-followup-
// forms alike).
func groupKey(t kelos.Task) string {
	l := t.Metadata.Labels
	get := func(key string) string { return tasklabel.Get(l, key) }
	if id, ok := tasklabel.Lookup(l, tasklabel.Task); ok {
		return strings.Join([]string{"task", get(tasklabel.Project), id}, "\x00")
	}
	if get(tasklabel.Role) == reviewRole {
		return strings.Join([]string{reviewRole, get(tasklabel.Workspace), get(tasklabel.Reviewer), get(tasklabel.PR)}, "\x00")
	}
	name := followUpSuffix.ReplaceAllString(run.StripRetry(t.Metadata.Name), "")
	return "name\x00" + followUpGroupName(name, get(tasklabel.Workspace))
}

// followUpGroupName is the pull request a follow-up's name groups on,
// pr-followup-<workspace>-<pr>; a name carrying its workspace label's
// run.WorkspaceCode groups with the ones carrying the workspace. Any
// other name is its own group.
func followUpGroupName(name, workspace string) string {
	m := taskLedFollowUp.FindStringSubmatch(name)
	if m == nil {
		return name
	}
	ws := m[1]
	if workspace != "" && ws == run.WorkspaceCode(workspace) {
		ws = workspace
	}
	return followUpGroupPrefix + ws + "-" + m[2]
}

// group restarts the newest stop of a group and supersedes the others.
func (r *Reaper) group(ctx context.Context, g []stopped) error {
	slices.SortFunc(g, func(a, b stopped) int {
		return cmp.Or(cmp.Compare(a.task.Metadata.CreationTimestamp, b.task.Metadata.CreationTimestamp),
			cmp.Compare(a.run.Name, b.run.Name))
	})
	newest := g[len(g)-1]
	var errs []error
	for _, s := range g[:len(g)-1] {
		r.Log.Info("limit stop superseded", "task", s.run.Name, "by", newest.run.Name)
		errs = append(errs, r.decide(ctx, s.run, store.LimitSuperseded, nil, nil))
	}
	return errors.Join(append(errs, r.newest(ctx, newest))...)
}

func (r *Reaper) maxRestarts() int { return cmp.Or(r.MaxRestarts, DefaultMaxRestarts) }

func (r *Reaper) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// newest restarts the group's newest stop once its limit reset, or gives
// up after the last restart (limit_reaper.Reaper.handle_newest). A stop
// whose Task tells no completion time restarts at once: nothing else
// tells when the limit resets.
func (r *Reaper) newest(ctx context.Context, s stopped) error {
	attempt := s.run.Identity.Retry + 1
	if attempt > r.maxRestarts() {
		r.Log.Info("limit stop gave up", "task", s.run.Name, "restarts", r.maxRestarts())
		return r.decide(ctx, s.run, store.LimitGaveUp, nil, r.gaveUp(s))
	}
	if reset, ok := s.task.LimitReset(cmp.Or(r.Fallback, DefaultFallback)); ok {
		if due := reset.Add(cmp.Or(r.Grace, DefaultGrace)); r.now().Before(due) {
			r.Log.Debug("limit stop waits for its reset", "task", s.run.Name, "due", due.UTC().Format(time.RFC3339))
			return nil
		}
	}
	id := s.run.Identity
	id.Retry = attempt
	if name := id.Name(); len(name) > run.MaxNameLength {
		r.Log.Warn("limit restart name too long", "task", s.run.Name, "restart", name)
		return r.decide(ctx, s.run, store.LimitNameTooLong, nil, r.unfinishedReview(s))
	}
	off, err := r.offAccounts(ctx)
	if err != nil {
		return fmt.Errorf("limit stop %s: account settings: %w", s.run.Name, err)
	}
	rn := route.Run{Name: id.Name(), Branch: id.Branch(), Identity: id}
	task, prof := dispatch.Repinned(Task(s.task, rn.Name, attempt), s.run.Profile, r.Config)
	task, prof = dispatch.OffAccountMoved(task, prof, r.Config, off)
	rn.Task, rn.Profile = &task, prof
	r.Log.Info("limit stop restarted", "task", s.run.Name, "restart", rn.Name)
	return r.decide(ctx, s.run, store.LimitRestarted, &rn, r.restartWrites(s.run, rn))
}

// offAccounts are the accounts the global settings do not offer at the
// pass's clock (route.AccountSettings.OffAt); none without a reader.
func (r *Reaper) offAccounts(ctx context.Context) ([]string, error) {
	if r.Accounts == nil {
		return nil, nil
	}
	a, err := r.Accounts.AccountSettings(ctx)
	if err != nil {
		return nil, err
	}
	return a.OffAt(r.now()), nil
}

// decide records one decision, counted.
func (r *Reaper) decide(ctx context.Context, f store.FailedRun, mark string, rn *route.Run, actions []action.Action) error {
	fd := route.FamilyDecision{Family: run.LimitRestart, Project: f.Project,
		Outcome: route.Act, Actions: actions}
	if rn != nil {
		fd.Outcome, fd.Runs = route.Dispatch, []route.Run{*rn}
	}
	done, err := r.Store.DecideFailed(ctx, f, mark, rn, fd)
	if err != nil {
		return fmt.Errorf("limit stop %s: %w", f.Name, err)
	}
	if done {
		r.Metrics.LimitRestarts.WithLabelValues(mark).Inc()
	}
	return nil
}
