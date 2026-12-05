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
// mergeability is unknown or the scan failed. The periodic pass takes
// over after the last.
const ConflictKickScans = 6

// conflictKickBuffer is how many pushes wait for the loop at most; a push
// beyond it is dropped (the periodic pass still finds its conflicts).
const conflictKickBuffer = 16

// Kick asks Run to scan repo soon when branch is the ref of one of its
// Workspaces: a push to it may have put the agent PRs based on it in
// conflict. A push to any other branch, or to a repository with no
// Workspace, is ignored. It never blocks.
func (c *ConflictReconciler) Kick(repo, branch string) {
	if !c.isBase(repo, branch) {
		return
	}
	select {
	case c.kickChan() <- repo:
		c.Log.Debug("conflict scan kicked", "repository", repo, "branch", branch)
	default:
		c.Log.Warn("conflict scan kick dropped; the periodic pass will scan", "repository", repo)
	}
}

// isBase reports whether branch is a scanned Workspace's ref of repo.
func (c *ConflictReconciler) isBase(repo, branch string) bool {
	return slices.ContainsFunc(c.scopes(), func(s workspaceScope) bool { return s.repo == repo && s.base == branch })
}

func (c *ConflictReconciler) kickChan() chan string {
	c.kicksOnce.Do(func() { c.kicks = make(chan string, conflictKickBuffer) })
	return c.kicks
}

func (c *ConflictReconciler) after(d time.Duration) <-chan time.Time {
	if c.After != nil {
		return c.After(d)
	}
	return time.After(d)
}

// Run runs a pass now and every interval until ctx ends (nothing when it
// already has), and scans a kicked repository after ConflictKickDelay,
// again while its scan leaves a candidate's mergeability unknown or
// fails, up to ConflictKickScans times. Kicks of a repository already
// waiting restart its budget and share its scan.
func (c *ConflictReconciler) Run(ctx context.Context, interval time.Duration) {
	if ctx.Err() != nil {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	left := map[string]int{}
	var wait <-chan time.Time
	c.Once(ctx) //nolint:errcheck // logged and counted
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.Once(ctx) //nolint:errcheck // logged and counted
		case repo := <-c.kickChan():
			left[repo] = ConflictKickScans
			if wait == nil {
				wait = c.after(ConflictKickDelay)
			}
		case <-wait:
			wait = nil
			c.kicked(ctx, left)
			if len(left) > 0 {
				wait = c.after(ConflictKickDelay)
			}
		}
	}
}

// kicked scans each waiting repository once, in name order, and keeps
// those whose scan should run again with one scan less.
func (c *ConflictReconciler) kicked(ctx context.Context, left map[string]int) {
	for _, repo := range slices.Sorted(maps.Keys(left)) {
		unknown, err := c.once(ctx, repo)
		if (err == nil && unknown == 0) || left[repo] <= 1 {
			delete(left, repo)
			continue
		}
		left[repo]--
	}
}
