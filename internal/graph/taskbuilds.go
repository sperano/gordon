package graph

import (
	"context"
	"strings"

	"github.com/sperano/gordon/internal/fonderie"
	"github.com/sperano/gordon/internal/store"
)

// shortSHALen is how many hex digits of the commit fonderie's push and
// reconcile build ids carry (push-<12 of the SHA>-<6 hex>, fonderie's
// DEPLOYMENT.md, "Push webhook" and "Reconcile").
const shortSHALen = 12

// headBuildIDPrefixes start the ids of fonderie's branch-head builds,
// the SHA's first shortSHALen digits following.
var headBuildIDPrefixes = []string{"push-", "reconcile-"}

// taskBuilds answers Task.builds: the builds of the relay's latest
// snapshot of the merge commits of the Vikunja task's pull requests.
func (r *Resolver) taskBuilds(ctx context.Context, vikunjaID int64) ([]Build, error) {
	out := []Build{}
	if r.Fonderie == nil || vikunjaID == store.NoVikunjaID {
		return out, nil
	}
	links, err := r.Store.TaskPullRequests(ctx, vikunjaID)
	if err != nil {
		return nil, err
	}
	shas := map[string]bool{}
	for _, l := range links {
		if l.MergeSHA != "" {
			shas[l.MergeSHA] = true
		}
	}
	if len(shas) == 0 {
		return out, nil
	}
	snap := r.Fonderie.State(ctx).Snapshot
	if snap == nil {
		return out, nil
	}
	for _, b := range snapshotBuilds(*snap) {
		if buildOfCommits(b, shas) {
			out = append(out, *buildOf(b))
		}
	}
	return out, nil
}

// snapshotBuilds lists every build of s: each queue's running, pending
// and finished ones, in the snapshot's order.
func snapshotBuilds(s fonderie.Snapshot) []fonderie.Build {
	var out []fonderie.Build
	for _, q := range s.Queues {
		if q.Running != nil {
			out = append(out, *q.Running)
		}
		out = append(append(out, q.Pending...), q.Finished...)
	}
	return out
}

// buildOfCommits reports whether b builds one of the commits shas: its
// own SHA, or a branch-head build of one merged into it.
func buildOfCommits(b fonderie.Build, shas map[string]bool) bool {
	if shas[b.SHA] {
		return true
	}
	for _, id := range b.MergedIDs {
		for sha := range shas {
			if headBuildOf(id, sha) {
				return true
			}
		}
	}
	return false
}

// headBuildOf reports whether id is a push or reconcile build id of
// commit sha.
func headBuildOf(id, sha string) bool {
	for _, p := range headBuildIDPrefixes {
		if rest, ok := strings.CutPrefix(id, p); ok && strings.HasPrefix(rest, sha[:shortSHALen]+"-") {
			return true
		}
	}
	return false
}
