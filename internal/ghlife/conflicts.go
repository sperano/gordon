package ghlife

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// ConflictRequeue is how long one queued observation of a conflict
// stands: within it the same episode is queued once; after it, an
// episode whose run is gone (its Task's TTL, or deleted) and that is
// still in conflict is queued again, as the legacy Task name's TTL
// re-armed it.
const ConflictRequeue = time.Hour

// ConflictLister lists a repository's open pull requests and reads one
// fresh, with its mergeability, with the App's read-only
// installation tokens.
type ConflictLister interface {
	OpenPullRequests(ctx context.Context, repo string) ([]upstream.ListedPR, error)
	PullRequest(ctx context.Context, repo string, number int, withFiles bool) (event.PullRequest, error)
}

// ConflictStore queues the conflicts found, tells the runs of their
// episodes that are taken (still running, or their Task still present)
// and reads what picks a conflict's variant: the pull request's linked
// task row and its project's default agent.
type ConflictStore interface {
	Enqueue(ctx context.Context, ds []store.Delivery) (int, error)
	RunsTaken(ctx context.Context, names []string) (map[string]bool, error)
	LinkedTask(ctx context.Context, taskID int64, project string) (store.LinkedTask, error)
	// DeliveriesStored are the keys among keys the inbox holds already,
	// whatever their state (store.Store.DeliveriesStored).
	DeliveriesStored(ctx context.Context, keys []string) (map[string]bool, error)
	// RunsInFlight counts a family's unfinished runs and the pending
	// deliveries of a key prefix (store.Store.RunsInFlight).
	RunsInFlight(ctx context.Context, family, deliveryPrefix string) (int, error)
	// GitHubRateLimits are the installation's latest stored budgets.
	GitHubRateLimits(ctx context.Context) ([]store.GitHubRateLimit, error)
	// ResolutionPending reports an unsettled speculative resolution of
	// a pull request's head (store.Store.ResolutionPending).
	ResolutionPending(ctx context.Context, repo string, number int, head string) (bool, error)
}

// ConflictReconciler is reconcile_conflicts.py, a pass: for each
// Workspace of a project where the pr-conflict family is not legacy's, it
// lists the repository's open pull requests, picks the agent PRs based
// on the Workspace's ref or stacked on another such PR, reads each fresh
// and, for each GitHub confirms in conflict (mergeable false, dirty)
// whose episode has no run taken (not running and its Task gone),
// queues a synthetic delivery the router
// decides from the fresh state. A PR whose mergeability GitHub has not
// computed yet is left to the next pass (the read asks GitHub for it).
// Besides the periodic pass, a push to a Workspace's ref starts a scan of
// its repository (Kick, Run), as legacy also scanned on events.
type ConflictReconciler struct {
	GitHub ConflictLister
	Store  ConflictStore
	Config profile.Config
	// MaxRuns bounds the conflict runs in flight (running, or queued
	// and not decided yet); a pass queues only as many as are free, the
	// rest wait for a later pass. <= 0 is unbounded.
	MaxRuns int
	// RateFloor holds every conflict back while the stored core budget
	// of the App installation (internal/ghrate) has fewer requests left,
	// until its reset; <= 0 is off.
	RateFloor int
	Now       func() time.Time
	// After waits before a kicked scan; time.After when nil.
	After func(time.Duration) <-chan time.Time
	// Tick paces Run's periodic pass and returns its stop; a
	// time.Ticker when nil.
	Tick func(time.Duration) (<-chan time.Time, func())
	// Serialize runs each pass holding a lock every worker replica's
	// passes share (store.Store.WithConflictPass), so two never count the
	// same free room under MaxRuns; nil runs it unlocked.
	Serialize func(ctx context.Context, fn func(context.Context) error) error
	Metrics   *metrics.Metrics
	Log       *slog.Logger

	kicksOnce sync.Once
	kicks     chan conflictKick
}

// workspaceScope is one Workspace's conflict scan.
type workspaceScope struct {
	// project is the Workspace's first project: whose default agent a
	// conflict takes when its task's row names none.
	project               string
	repo, workspace, base string
	// others are the refs of the repository's other Workspaces: never a
	// stack head here (reconcile_conflicts.Config.other_base_refs).
	others []string
}

// Once runs one pass, counted and logged. A Workspace that fails does
// not stop the others.
func (c *ConflictReconciler) Once(ctx context.Context) error {
	_, err := c.once(ctx, "")
	return err
}

// once runs one pass over repo's Workspaces (every Workspace when repo
// is ""), counted and logged, and reports whether a kicked scan should
// run again: a candidate PR had no computed mergeability, or the pass
// held conflicts back.
func (c *ConflictReconciler) once(ctx context.Context, repo string) (bool, error) {
	r, err := c.serialized(ctx, repo)
	c.Metrics.ConflictReconcileQueued.Add(float64(r.queued))
	if err != nil {
		c.Metrics.ConflictReconciles.WithLabelValues(ReconcileError).Inc()
		c.Log.Warn("conflict reconciliation failed", "repository", repo, "error", err)
		return r.again(), err
	}
	c.Metrics.ConflictReconciles.WithLabelValues(ReconcileOK).Inc()
	if r.queued > 0 {
		c.Log.Info("conflict reconciliation queued", "repository", repo, "conflicts", r.queued)
	}
	return r.again(), nil
}

// serialized runs one pass under Serialize, when set.
func (c *ConflictReconciler) serialized(ctx context.Context, repo string) (passResult, error) {
	if c.Serialize == nil {
		return c.pass(ctx, repo)
	}
	var r passResult
	err := c.Serialize(ctx, func(ctx context.Context) error {
		var err error
		r, err = c.pass(ctx, repo)
		return err
	})
	return r, err
}

// scopes are the Workspaces scanned, once each, in project order.
func (c *ConflictReconciler) scopes() []workspaceScope {
	var out []workspaceScope
	seen := map[[2]string]bool{}
	for _, p := range c.Config.Projects {
		key := [2]string{p.Repository, p.Workspace}
		if p.Repository == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, workspaceScope{project: p.Name, repo: p.Repository, workspace: p.Workspace, base: p.Base()})
	}
	for i := range out {
		for _, p := range c.Config.Projects {
			if p.Repository == out[i].repo && p.Workspace != out[i].workspace && !slices.Contains(out[i].others, p.Base()) {
				out[i].others = append(out[i].others, p.Base())
			}
		}
	}
	return out
}

// passResult is what one pass queued, how many candidate PRs it left
// for GitHub to compute their mergeability, and whether it held
// conflicts back (or read none, its room being 0).
type passResult struct {
	queued, unknown int
	held            bool
}

// again is whether a kicked scan should run again: a held-back conflict,
// an unknown mergeability or a conflict left to a speculative
// resolution's replay (counted unknown: it may fall back) is only found
// by a later scan.
func (r passResult) again() bool {
	return r.unknown > 0 || r.held
}

func (c *ConflictReconciler) pass(ctx context.Context, repo string) (passResult, error) {
	var r passResult
	room, err := c.room(ctx, repo)
	if err != nil || room == 0 {
		r.held = err == nil
		return r, err
	}
	listed := map[string][]upstream.ListedPR{}
	var found []conflict
	var errs []error
	var skipped []string
	for _, s := range c.scopes() {
		if repo != "" && s.repo != repo {
			continue
		}
		if slices.Contains(skipped, s.repo) {
			continue
		}
		prs, ok := listed[s.repo]
		if !ok {
			var err error
			var skip bool
			if prs, skip, err = openPullRequests(ctx, c.GitHub, c.Metrics, s.repo); err != nil {
				errs = append(errs, fmt.Errorf("%s: open pull requests: %w", s.repo, err))
				continue
			}
			if skip {
				skipped = append(skipped, s.repo)
				continue
			}
			listed[s.repo] = prs
		}
		cs, unknown, err := c.scope(ctx, s, prs)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s/%s: %w", s.repo, s.workspace, err))
		}
		found = append(found, cs...)
		r.unknown += unknown
	}
	logNotInstalled(c.Log, "conflict", skipped)
	ds, err := c.untaken(ctx, found)
	if err == nil {
		ds, err = c.unstored(ctx, ds)
	}
	if err != nil {
		return r, errors.Join(append(errs, err)...)
	}
	admitted := c.admit(ds, room, repo)
	r.held = len(admitted) < len(ds)
	r.queued, err = c.Store.Enqueue(ctx, admitted)
	return r, errors.Join(append(errs, err)...)
}

// conflict is one confirmed conflict and the run its episode names.
type conflict struct {
	delivery store.Delivery
	// run is its run's name: a run taken under it takes the conflict.
	run string
}

// scope finds one Workspace's confirmed conflicts and counts its
// candidates whose mergeability GitHub has not computed yet; what it
// found before a read failed is kept. A conflict whose head has an
// unsettled speculative resolution is left to it (its replay, or its
// fallback's kick) and counted as unknown.
func (c *ConflictReconciler) scope(ctx context.Context, s workspaceScope, prs []upstream.ListedPR) ([]conflict, int, error) {
	bases := c.bases(s, prs)
	var out []conflict
	var errs []error
	unknown := 0
	for _, listed := range prs {
		if !c.eligible(listed.PullRequest, s, bases) {
			continue
		}
		fresh, err := c.GitHub.PullRequest(ctx, s.repo, listed.Number, false)
		if err != nil {
			errs = append(errs, fmt.Errorf("pull request %d: %w", listed.Number, err))
			continue
		}
		if fresh.Mergeable == nil {
			c.Log.Debug("conflict mergeability not computed yet", "repository", s.repo, "pr", fresh.Number)
			unknown++
			continue
		}
		if !c.eligible(fresh, s, bases) || !fresh.Conflicting() {
			continue
		}
		replaying, err := c.Store.ResolutionPending(ctx, s.repo, fresh.Number, fresh.HeadSHA)
		if err != nil || replaying {
			errs = append(errs, err)
			unknown += countReplay(replaying)
			continue
		}
		cf, err := c.conflict(ctx, s, fresh)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, cf)
	}
	return out, unknown, errors.Join(errs...)
}

// countReplay is a conflict left to its speculative resolution's replay,
// counted with the unknown ones so a kicked scan looks at it again.
func countReplay(replaying bool) int {
	if replaying {
		return 1
	}
	return 0
}

// bases are the Workspace's ref and the heads of the open agent PRs
// stacked on it (reconcile_conflicts.agent_head_refs): a PR stacked on
// one of them conflicts with that branch as a PR on the ref does.
func (c *ConflictReconciler) bases(s workspaceScope, prs []upstream.ListedPR) []string {
	reachable := []string{s.base}
	for pending := []string{s.base}; len(pending) > 0; {
		base := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, pr := range prs {
			head := pr.HeadRef
			if pr.State != event.PullRequestOpen || !c.agentPR(pr.PullRequest, s) || slices.Contains(s.others, head) ||
				pr.BaseRef != base || slices.Contains(reachable, head) {
				continue
			}
			reachable = append(reachable, head)
			pending = append(pending, head)
		}
	}
	return reachable
}

// agentPR is reconcile_conflicts.origin_problem's none: a pull-request
// author's PR from a branch of the repository itself.
func (c *ConflictReconciler) agentPR(pr event.PullRequest, s workspaceScope) bool {
	return slices.Contains(c.Config.Policy.PullRequestAuthors, pr.Author) && pr.HeadRepo == s.repo
}

// eligible is reconcile_conflicts.candidate_route: an open, non-draft
// agent PR on one of the bases, linked to a task (the router's
// ConflictVariant: one linked to none is no agent's to fix).
func (c *ConflictReconciler) eligible(pr event.PullRequest, s workspaceScope, bases []string) bool {
	if pr.State != event.PullRequestOpen || pr.Draft || !slices.Contains(bases, pr.BaseRef) || !c.agentPR(pr, s) {
		return false
	}
	_, ok := route.LinkedTask(pr)
	return ok
}

// variant is the run's variant, as the router picks it from the pull
// request's linked task. A row of a project another repository serves
// names no agent here, as the worker's linked-task read ignores it: the
// conflict takes the project's default agent.
func (c *ConflictReconciler) variant(ctx context.Context, s workspaceScope, pr event.PullRequest) (string, int64, error) {
	ref, _ := route.LinkedTask(pr)
	lt, err := c.Store.LinkedTask(ctx, ref.ID, s.project)
	if err != nil {
		return "", 0, fmt.Errorf("pull request %d: linked task: %w", pr.Number, err)
	}
	if lt.Project != "" && !c.Config.ServesRepository(lt.Project, pr.Repository) {
		lt.Agent = ""
	}
	t := route.PRTask{Ref: ref, Row: lt.Project != "", Agent: lt.Agent, DefaultAgent: lt.DefaultAgent}
	variant, _ := route.Router{Config: c.Config}.ConflictVariant(pr, t)
	return variant, ref.ID, nil
}

func (c *ConflictReconciler) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// conflict is the confirmed conflict's synthetic delivery and its run:
// the delivery's key names the episode and the requeue window, so one
// window queues it once.
func (c *ConflictReconciler) conflict(ctx context.Context, s workspaceScope, pr event.PullRequest) (conflict, error) {
	variant, gordonID, err := c.variant(ctx, s, pr)
	if err != nil {
		return conflict{}, err
	}
	episode := route.Episode(s.repo, s.workspace, variant, pr.Number, pr.BaseSHA, pr.HeadSHA)
	p := pullOf(upstream.ListedPR{PullRequest: pr})
	p.Base.SHA = pr.BaseSHA
	body := payload{Action: event.ActionConflict, Sender: user{pr.Author}, Repository: repoName{s.repo}, PullRequest: &p,
		Gordon: &gordonJSON{Workspace: s.workspace}}
	guid := fmt.Sprintf("%s%s/%s/%s/%d", conflictGUIDPrefix, s.repo, s.workspace, episode, c.now().Unix()/int64(ConflictRequeue/time.Second))
	d, err := store.GitHubSynthetic(eventPullRequest, guid, body)
	if err != nil {
		return conflict{}, err
	}
	id := run.Identity{Family: run.PRConflict, Workspace: s.workspace, PR: pr.Number, Episode: episode,
		HeadRef: pr.HeadRef, GordonTaskID: gordonID}
	return conflict{delivery: d, run: id.Name()}, nil
}

// untaken are the conflicts' deliveries whose run is not taken: running,
// or its Task still present (the legacy name's deduplication).
func (c *ConflictReconciler) untaken(ctx context.Context, cs []conflict) ([]store.Delivery, error) {
	if len(cs) == 0 {
		return nil, nil
	}
	var names []string
	for _, cf := range cs {
		names = append(names, cf.run)
	}
	taken, err := c.Store.RunsTaken(ctx, names)
	if err != nil {
		return nil, fmt.Errorf("conflict runs: %w", err)
	}
	var out []store.Delivery
	for _, cf := range cs {
		if !taken[cf.run] {
			out = append(out, cf.delivery)
		}
	}
	slices.SortFunc(out, func(a, b store.Delivery) int { return strings.Compare(a.DeliveryKey, b.DeliveryKey) })
	return out, nil
}
