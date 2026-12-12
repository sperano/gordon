package ghlife

import (
	"context"
	"maps"
	"slices"
	"time"
)

// ConflictKickDelay is how long a push to a Workspace's ref waits before
// its repository is scanned, and between the scans that follow while a
// candidate PR's mergeability is not computed: GitHub computes it in the
// background once the base moved, and the first read asks for it.
const ConflictKickDelay = 10 * time.Second

// ConflictKickScans is how many scans one push starts at most: the first,
// then one more after each ConflictKickDelay while a candidate's
// mergeability is unknown, the scan held conflicts back or it failed.
// The periodic pass takes over after the last.
const ConflictKickScans = 6

// conflictKickBuffer is how many pushes wait for the loop at most; a push
// beyond it is dropped (the periodic pass still finds its conflicts).
const conflictKickBuffer = 16

// conflictKick is one push to a Workspace's ref and when it was heard.
type conflictKick struct {
	repo string
	at   time.Time
}

// kickedScan is a kicked repository's next scan and the scans left.
type kickedScan struct {
	due  time.Time
	left int
}

// Kick asks Run to scan repo ConflictKickDelay from now when branch is
// the ref of one of its Workspaces: a push to it may have put the agent
// PRs based on it in conflict. A push to any other branch, or to a
// repository with no Workspace, is ignored. It never blocks.
func (c *ConflictReconciler) Kick(repo, branch string) {
	if !c.isBase(repo, branch) {
		return
	}
	select {
	case c.kickChan() <- conflictKick{repo: repo, at: c.now()}:
		c.Log.Debug("conflict scan kicked", "repository", repo, "branch", branch)
	default:
		c.Log.Warn("conflict scan kick dropped; the periodic pass will scan", "repository", repo)
	}
}

// isBase reports whether branch is a scanned Workspace's ref of repo.
func (c *ConflictReconciler) isBase(repo, branch string) bool {
	return slices.ContainsFunc(c.scopes(), func(s workspaceScope) bool { return s.repo == repo && s.base == branch })
}

func (c *ConflictReconciler) kickChan() chan conflictKick {
	c.kicksOnce.Do(func() { c.kicks = make(chan conflictKick, conflictKickBuffer) })
	return c.kicks
}

func (c *ConflictReconciler) after(d time.Duration) <-chan time.Time {
	if c.After != nil {
		return c.After(d)
	}
	return time.After(d)
}

func (c *ConflictReconciler) ticker(d time.Duration) (<-chan time.Time, func()) {
	if c.Tick != nil {
		return c.Tick(d)
	}
	t := time.NewTicker(d)
	return t.C, t.Stop
}

// Run runs a pass now and every interval until ctx ends (nothing when it
// already has), and scans a kicked repository ConflictKickDelay after its
// push, again ConflictKickDelay after each scan that leaves a candidate's
// mergeability unknown, holds conflicts back or fails, up to
// ConflictKickScans times. A new
// push to a repository already waiting restarts its delay and budget.
// A kick due before the armed wait (heard during a slow scan that
// rescheduled another repository later) re-arms it.
func (c *ConflictReconciler) Run(ctx context.Context, interval time.Duration) {
	if ctx.Err() != nil {
		return
	}
	tick, stop := c.ticker(interval)
	defer stop()
	waiting := map[string]kickedScan{}
	var wait <-chan time.Time
	var armed time.Time
	c.Once(ctx) //nolint:errcheck // logged and counted
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			c.Once(ctx) //nolint:errcheck // logged and counted
		case k := <-c.kickChan():
			addKick(waiting, k)
			if wait == nil || waiting[k.repo].due.Before(armed) {
				wait, armed = c.nextWait(waiting)
			}
		case <-wait:
			c.drainKicks(waiting)
			c.kicked(ctx, waiting)
			wait, armed = c.nextWait(waiting)
		}
	}
}

// addKick schedules k's repository ConflictKickDelay after its push,
// with a full budget.
func addKick(waiting map[string]kickedScan, k conflictKick) {
	waiting[k.repo] = kickedScan{due: k.at.Add(ConflictKickDelay), left: ConflictKickScans}
}

// drainKicks takes the kicks already buffered, so a push heard before a
// wait fires postpones its repository's scan instead of joining it.
func (c *ConflictReconciler) drainKicks(waiting map[string]kickedScan) {
	for {
		select {
		case k := <-c.kickChan():
			addKick(waiting, k)
		default:
			return
		}
	}
}

// kicked scans each waiting repository that is due, in name order, and
// keeps those whose scan should run again, due ConflictKickDelay later,
// with one scan less.
func (c *ConflictReconciler) kicked(ctx context.Context, waiting map[string]kickedScan) {
	for _, repo := range slices.Sorted(maps.Keys(waiting)) {
		k := waiting[repo]
		if k.due.After(c.now()) {
			continue
		}
		again, err := c.once(ctx, repo)
		if (err == nil && !again) || k.left <= 1 {
			delete(waiting, repo)
			continue
		}
		waiting[repo] = kickedScan{due: c.now().Add(ConflictKickDelay), left: k.left - 1}
	}
}

// nextWait waits until the earliest waiting repository is due, and
// returns that due time; nil when none waits.
func (c *ConflictReconciler) nextWait(waiting map[string]kickedScan) (<-chan time.Time, time.Time) {
	if len(waiting) == 0 {
		return nil, time.Time{}
	}
	next := slices.MinFunc(slices.Collect(maps.Values(waiting)), func(a, b kickedScan) int { return a.due.Compare(b.due) })
	return c.after(max(next.due.Sub(c.now()), 0)), next.due
}
