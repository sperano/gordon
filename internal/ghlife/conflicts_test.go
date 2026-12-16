package ghlife

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

type conflictGitHub struct {
	open  map[string][]upstream.ListedPR
	fresh map[string]event.PullRequest
	// seq, when it holds reads of a PR, serves them in order, one per
	// read, before fresh.
	seq     map[string][]event.PullRequest
	listErr map[string]error
	readErr map[string]error
	reads   []string
	// onRead, when set, runs after each read is recorded.
	onRead func(key string)
}

func prKey(repo string, n int) string { return fmt.Sprintf("%s#%d", repo, n) }

func (g *conflictGitHub) OpenPullRequests(_ context.Context, repo string) ([]upstream.ListedPR, error) {
	return g.open[repo], g.listErr[repo]
}

func (g *conflictGitHub) PullRequest(_ context.Context, repo string, number int, withFiles bool) (event.PullRequest, error) {
	if withFiles {
		return event.PullRequest{}, errors.New("files read for a conflict")
	}
	k := prKey(repo, number)
	g.reads = append(g.reads, k)
	if g.onRead != nil {
		g.onRead(k)
	}
	if err := g.readErr[k]; err != nil {
		return event.PullRequest{}, err
	}
	if q := g.seq[k]; len(q) > 0 {
		g.seq[k] = q[1:]
		return q[0], nil
	}
	return g.fresh[k], nil
}

type conflictInbox struct {
	queued   []store.Delivery
	taken    map[string]bool
	asked    []string
	takenErr error
	// agents are the task rows' agents, projects their projects,
	// defaults the projects' default agents; linked records each linked
	// task read (task@project).
	agents    map[int64]string
	projects  map[int64]string
	defaults  map[string]string
	linked    []string
	linkedErr error
	// gordonIDs map the Gordon ids of kelos/task-<id> branches to the
	// tasks' Vikunja ids.
	gordonIDs  map[int64]int64
	resolveErr error
	// rows map the Vikunja ids of the tasks with a row to their Gordon
	// ids.
	rows map[int64]int64
	// inFlight answers RunsInFlight, which records its arguments in
	// inFlightAsked; limits and limitsErr answer GitHubRateLimits.
	inFlight      int
	inFlightErr   error
	inFlightAsked []string
	limits        []store.GitHubRateLimit
	limitsErr     error
	// stored are the delivery keys in the inbox: Enqueue adds to them
	// and, as the store's ON CONFLICT, skips those already there.
	stored    map[string]bool
	storedErr error
	// replaying are the "<number>@<head>" heads with an unsettled
	// speculative resolution; replayErr fails their read.
	replaying map[string]bool
	replayErr error
}

func (s *conflictInbox) ResolutionPending(_ context.Context, _ string, number int, head string) (bool, error) {
	return s.replaying[fmt.Sprintf("%d@%s", number, head)], s.replayErr
}

func (s *conflictInbox) DeliveriesStored(_ context.Context, keys []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, k := range keys {
		if s.stored[k] {
			out[k] = true
		}
	}
	return out, s.storedErr
}

func (s *conflictInbox) RunsInFlight(_ context.Context, family, prefix string) (int, error) {
	s.inFlightAsked = append(s.inFlightAsked, family+" "+prefix)
	return s.inFlight, s.inFlightErr
}

func (s *conflictInbox) GitHubRateLimits(context.Context) ([]store.GitHubRateLimit, error) {
	return s.limits, s.limitsErr
}

func (s *conflictInbox) LinkedTask(_ context.Context, id int64, project string) (store.LinkedTask, error) {
	s.linked = append(s.linked, fmt.Sprintf("%d@%s", id, project))
	return store.LinkedTask{Project: s.projects[id], Agent: s.agents[id], DefaultAgent: s.defaults[project],
		GordonID: s.rows[id]}, s.linkedErr
}

// ResolveTask resolves a Gordon ref through gordonIDs (Gordon id to
// Vikunja id), as the store does through the task rows.
func (s *conflictInbox) ResolveTask(_ context.Context, ref run.TaskRef) (int64, error) {
	if !ref.Gordon {
		return ref.ID, nil
	}
	return s.gordonIDs[ref.ID], s.resolveErr
}

func (s *conflictInbox) Enqueue(_ context.Context, ds []store.Delivery) (int, error) {
	if s.stored == nil {
		s.stored = map[string]bool{}
	}
	n := 0
	for _, d := range ds {
		if !s.stored[d.DeliveryKey] {
			s.stored[d.DeliveryKey] = true
			s.queued = append(s.queued, d)
			n++
		}
	}
	return n, nil
}

func (s *conflictInbox) RunsTaken(_ context.Context, names []string) (map[string]bool, error) {
	s.asked = append(s.asked, names...)
	return s.taken, s.takenErr
}

const (
	cocovm = "sperano/cocovm"
	vigie  = "sperano/vigie"
	baseA  = "aaaaaaaa11111111"
	headA  = "bbbbbbbb22222222"
)

// conflictConfig has the default projects named: vigie, or cocovm and
// cocovm-3d, its feature Workspace on the same repository.
func conflictConfig(projects ...string) profile.Config {
	c := profile.Defaults()
	var keep []profile.Project
	for _, p := range c.Projects {
		if slices.Contains(projects, p.Name) {
			keep = append(keep, p)
		}
	}
	c.Projects = keep
	return c
}

// conflictPR is an open agent PR of repo from head onto base.
func conflictPR(repo string, n int, head, base string, labels ...string) event.PullRequest {
	return event.PullRequest{Repository: repo, Number: n, State: event.PullRequestOpen, Author: "gordon-cole-ai[bot]",
		HeadRef: head, HeadSHA: headA, HeadRepo: repo, BaseRef: base, BaseSHA: baseA, Labels: labels,
		URL: fmt.Sprintf("https://github.com/%s/pull/%d", repo, n), Title: "t"}
}

func dirty(pr event.PullRequest) event.PullRequest {
	no := false
	pr.Mergeable, pr.MergeableState = &no, event.MergeableDirty
	return pr
}

func openListing(prs ...event.PullRequest) []upstream.ListedPR {
	out := make([]upstream.ListedPR, len(prs))
	for i, p := range prs {
		p.BaseSHA = "" // listings carry no base SHA and no mergeability
		out[i] = upstream.ListedPR{PullRequest: p}
	}
	return out
}

// conflictReconciler scans the Workspaces of the default projects named.
func conflictReconciler(g *conflictGitHub, s *conflictInbox, projects ...string) *ConflictReconciler {
	return &ConflictReconciler{GitHub: g, Store: s, Config: conflictConfig(projects...),
		Now: func() time.Time { return time.Unix(7200*5+30, 0) }, Metrics: metrics.New(),
		Log: logging.New(&bytes.Buffer{}, slog.LevelDebug)}
}

func TestConflictQueuedOnce(t *testing.T) {
	// The PR's label names another variant: its linked task's agent wins.
	pr := conflictPR(vigie, 4, "kelos/vikunja-5", "main", "kelos:deepseek")
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr)},
		fresh: map[string]event.PullRequest{prKey(vigie, 4): dirty(pr)}}
	s := &conflictInbox{agents: map[int64]string{5: "gpt-sol"}, defaults: map[string]string{"vigie": "claude-sonnet"},
		rows: map[int64]int64{5: 7}}
	c := conflictReconciler(g, s, "vigie")
	if err := c.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.queued) != 1 {
		t.Fatalf("queued %+v", s.queued)
	}
	episode := route.Episode(vigie, "vigie", "gpt-sol", 4, baseA, headA)
	if want := []string{"5@vigie"}; !slices.Equal(s.linked, want) {
		t.Errorf("linked task reads %v, want %v", s.linked, want)
	}
	// Its run leads with the task's Gordon id; one started under the
	// legacy vik- lead takes the episode too.
	if want := []string{"grdn-7-vigie-conflict-4-aaaaaaaa-bbbbbbbb", "vik-5-vigie-conflict-4-aaaaaaaa-bbbbbbbb"}; !slices.Equal(s.asked, want) {
		t.Errorf("asked about runs %v, want %v", s.asked, want)
	}
	d := s.queued[0]
	if d.DeliveryKey != "github/delivery/gordon-conflict/sperano/vigie/vigie/"+episode+"/10" {
		t.Errorf("delivery key %q: the episode in its hour", d.DeliveryKey)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
	if err != nil {
		t.Fatal(err)
	}
	gh := ev.GitHub
	if ev.Action != event.ActionConflict || !gh.Synthetic || gh.ConflictWorkspace != "vigie" ||
		gh.PullRequest.BaseSHA != baseA || gh.PullRequest.HeadSHA != headA || gh.PullRequest.BaseRef != "main" {
		t.Errorf("queued event %+v %+v", ev, gh.PullRequest)
	}
	if n := testutil.ToFloat64(c.Metrics.ConflictReconcileQueued); n != 1 {
		t.Errorf("queued counted %v", n)
	}
	// The episode's run is taken, under either name: nothing is queued.
	for _, name := range []string{"grdn-7-vigie-conflict-4-aaaaaaaa-bbbbbbbb", "vik-5-vigie-conflict-4-aaaaaaaa-bbbbbbbb"} {
		s = &conflictInbox{agents: map[int64]string{5: "gpt-sol"}, rows: map[int64]int64{5: 7}, taken: map[string]bool{name: true}}
		c = conflictReconciler(g, s, "vigie")
		if err := c.Once(context.Background()); err != nil || len(s.queued) != 0 {
			t.Errorf("taken run %s: %v, queued %+v", name, err, s.queued)
		}
	}
}

func TestConflictVariantOfLinkedTask(t *testing.T) {
	cases := map[string]struct {
		agent, project, want string
		// lead is the run's notask- lead, its hash the route's (the
		// variant's).
		lead string
	}{
		// The row of a project of this repository names the agent.
		"own project": {agent: "gpt-sol", project: "vigie", want: "gpt-sol", lead: "notask-4e54f622"},
		// A row naming no agent takes the project's default agent.
		"no agent": {project: "vigie", want: "claude-sonnet", lead: "notask-f0a1f590"},
		// A row of another repository's project is ignored, as the
		// worker's linked-task read ignores it.
		"foreign project": {agent: "gpt-sol", project: "cocovm", want: "claude-sonnet", lead: "notask-f0a1f590"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			pr := conflictPR(vigie, 4, "kelos/vikunja-5", "main")
			g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr)},
				fresh: map[string]event.PullRequest{prKey(vigie, 4): dirty(pr)}}
			s := &conflictInbox{agents: map[int64]string{5: tc.agent}, projects: map[int64]string{5: tc.project},
				defaults: map[string]string{"vigie": "claude-sonnet"}}
			c := conflictReconciler(g, s, "vigie")
			if err := c.Once(context.Background()); err != nil {
				t.Fatal(err)
			}
			episode := route.Episode(vigie, "vigie", tc.want, 4, baseA, headA)
			want := "github/delivery/gordon-conflict/sperano/vigie/vigie/" + episode + "/10"
			if len(s.queued) != 1 || s.queued[0].DeliveryKey != want {
				t.Errorf("queued %+v, want one delivery keyed %q (variant %s)", s.queued, want, tc.want)
			}
			// The Vikunja task has no row: its run leads with notask-,
			// and its former vik- name is still looked for.
			names := []string{tc.lead + "-conflict-4-aaaaaaaa-bbbbbbbb", "vik-5-vigie-conflict-4-aaaaaaaa-bbbbbbbb"}
			if !slices.Equal(s.asked, names) {
				t.Errorf("asked about runs %v, want %v", s.asked, names)
			}
		})
	}
}

// TestConflictOnAGordonBranch: an agent PR on a kelos/task-<id> branch
// takes the agent of the task row its Gordon id resolves to, and its run
// leads with grdn-<id> (task-<id> read as its former name); a failed resolution fails the pass's PR, a
// Gordon id with no row takes the project's default agent.
func TestConflictOnAGordonBranch(t *testing.T) {
	pr := conflictPR(vigie, 4, "kelos/task-900", "main")
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr)},
		fresh: map[string]event.PullRequest{prKey(vigie, 4): dirty(pr)}}
	s := &conflictInbox{agents: map[int64]string{5: "gpt-sol"}, defaults: map[string]string{"vigie": "claude-sonnet"},
		gordonIDs: map[int64]int64{900: 5}}
	if err := conflictReconciler(g, s, "vigie").Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"5@vigie"}; !slices.Equal(s.linked, want) {
		t.Errorf("linked task reads %v, want %v", s.linked, want)
	}
	if want := []string{"grdn-900-vigie-conflict-4-aaaaaaaa-bbbbbbbb", "task-900-vigie-conflict-4-aaaaaaaa-bbbbbbbb"}; !slices.Equal(s.asked, want) {
		t.Errorf("asked about runs %v, want %v", s.asked, want)
	}
	episode := route.Episode(vigie, "vigie", "gpt-sol", 4, baseA, headA)
	if len(s.queued) != 1 || s.queued[0].DeliveryKey != "github/delivery/gordon-conflict/sperano/vigie/vigie/"+episode+"/10" {
		t.Errorf("queued %+v, want the task agent's episode", s.queued)
	}
	unknown := &conflictInbox{agents: map[int64]string{5: "gpt-sol"}, defaults: map[string]string{"vigie": "claude-sonnet"}}
	if err := conflictReconciler(g, unknown, "vigie").Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"0@vigie"}; !slices.Equal(unknown.linked, want) {
		t.Errorf("unknown Gordon id: linked task reads %v, want %v", unknown.linked, want)
	}
	// The branch names the Gordon id itself: its run leads with it, row
	// or not.
	if want := []string{"grdn-900-vigie-conflict-4-aaaaaaaa-bbbbbbbb", "task-900-vigie-conflict-4-aaaaaaaa-bbbbbbbb"}; !slices.Equal(unknown.asked, want) {
		t.Errorf("unknown Gordon id: asked about runs %v, want %v", unknown.asked, want)
	}
	episode = route.Episode(vigie, "vigie", "claude-sonnet", 4, baseA, headA)
	if len(unknown.queued) != 1 || unknown.queued[0].DeliveryKey != "github/delivery/gordon-conflict/sperano/vigie/vigie/"+episode+"/10" {
		t.Errorf("unknown Gordon id: queued %+v, want the project default's episode", unknown.queued)
	}
	down := &conflictInbox{resolveErr: errors.New("rows down")}
	err := conflictReconciler(g, down, "vigie").Once(context.Background())
	if err == nil || !strings.Contains(err.Error(), "pull request 4: linked task: rows down") || len(down.queued) != 0 ||
		len(down.linked) != 0 {
		t.Errorf("failed resolution: %v, queued %d, linked reads %v", err, len(down.queued), down.linked)
	}
}

func TestConflictCandidates(t *testing.T) {
	onMain := conflictPR(vigie, 1, "kelos/vikunja-1", "main", "kelos:follow-up")
	stacked := conflictPR(vigie, 2, "kelos/vikunja-2", "kelos/vikunja-1", "kelos:follow-up")
	stackedTwice := conflictPR(vigie, 3, "kelos/vikunja-3", "kelos/vikunja-2", "kelos:follow-up")
	elsewhere := conflictPR(vigie, 4, "kelos/vikunja-4", "release", "kelos:follow-up")
	drafted := conflictPR(vigie, 5, "kelos/vikunja-5", "main", "kelos:follow-up")
	drafted.Draft = true
	stranger := conflictPR(vigie, 6, "kelos/vikunja-6", "main", "kelos:follow-up")
	stranger.Author = "mallory"
	fork := conflictPR(vigie, 7, "kelos/vikunja-7", "main", "kelos:follow-up")
	fork.HeadRepo = "fork/vigie"
	// Labels no longer matter: a task's PR without a `kelos:` label, or
	// with two variant labels, is a candidate; a PR linked to no task,
	// whatever its labels, is not.
	unlabelled := conflictPR(vigie, 8, "kelos/vikunja-8", "main", "bug")
	twoVariants := conflictPR(vigie, 9, "kelos/vikunja-9", "main", "kelos:gpt-sol", "kelos:deepseek")
	byHand := conflictPR(vigie, 11, "fix-typo", "main", "kelos:gpt-sol")
	// A stranger's PR is no stack base: a PR on it is not scanned.
	onStranger := conflictPR(vigie, 10, "kelos/vikunja-10", "kelos/vikunja-6", "kelos:follow-up")
	all := []event.PullRequest{onMain, stacked, stackedTwice, elsewhere, drafted, stranger, fork, unlabelled, twoVariants,
		onStranger, byHand}
	fresh := map[string]event.PullRequest{}
	for _, pr := range all {
		fresh[prKey(vigie, pr.Number)] = dirty(pr)
	}
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(all...)}, fresh: fresh}
	s := &conflictInbox{}
	if err := conflictReconciler(g, s, "vigie").Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []string{prKey(vigie, 1), prKey(vigie, 2), prKey(vigie, 3), prKey(vigie, 8), prKey(vigie, 9)}; !slices.Equal(g.reads, want) {
		t.Errorf("read %v, want the task PRs on main and stacked on it, only", g.reads)
	}
	if len(s.queued) != 5 {
		t.Errorf("queued %d", len(s.queued))
	}
}

func TestConflictFreshState(t *testing.T) {
	computing := conflictPR(vigie, 1, "kelos/vikunja-1", "main", "kelos:follow-up")
	clean := conflictPR(vigie, 2, "kelos/vikunja-2", "main", "kelos:follow-up")
	draftedSince := conflictPR(vigie, 3, "kelos/vikunja-3", "main", "kelos:follow-up")
	conflicted := conflictPR(vigie, 4, "kelos/vikunja-4", "main", "kelos:follow-up")
	failing := conflictPR(vigie, 5, "kelos/vikunja-5", "main", "kelos:follow-up")
	yes := true
	cleanFresh := clean
	cleanFresh.Mergeable, cleanFresh.MergeableState = &yes, "clean"
	draftFresh := dirty(draftedSince)
	draftFresh.Draft = true
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(computing, clean, draftedSince, conflicted, failing)},
		fresh: map[string]event.PullRequest{prKey(vigie, 1): computing, prKey(vigie, 2): cleanFresh,
			prKey(vigie, 3): draftFresh, prKey(vigie, 4): dirty(conflicted)},
		readErr: map[string]error{prKey(vigie, 5): errors.New("github down")}}
	s := &conflictInbox{}
	c := conflictReconciler(g, s, "vigie")
	err := c.Once(context.Background())
	if err == nil || !strings.Contains(err.Error(), "sperano/vigie/vigie: pull request 5: github down") {
		t.Errorf("Once = %v, want the failed read", err)
	}
	if len(s.queued) != 1 || !strings.Contains(s.queued[0].DeliveryKey, "-4-") {
		t.Errorf("queued %+v, want PR 4 alone (and still queued despite PR 5)", s.queued)
	}
	if n := testutil.ToFloat64(c.Metrics.ConflictReconciles.WithLabelValues("error")); n != 1 {
		t.Errorf("errors counted %v", n)
	}
}

// TestConflictScopes: only the configured Workspaces are scanned, one
// listing per repository, and a Workspace sharing its
// repository never scans the other's ref as a stack head.
func TestConflictScopes(t *testing.T) {
	mainPR := conflictPR(cocovm, 1, "kelos/vikunja-1", "main", "kelos:follow-up")
	feature := conflictPR(cocovm, 2, "feature/3d", "main", "kelos:follow-up")
	onFeature := conflictPR(cocovm, 3, "kelos/vikunja-3", "feature/3d", "kelos:follow-up")
	vigiePR := conflictPR(vigie, 4, "kelos/vikunja-4", "main", "kelos:follow-up")
	fresh := map[string]event.PullRequest{}
	for _, pr := range []event.PullRequest{mainPR, feature, onFeature, vigiePR} {
		fresh[prKey(pr.Repository, pr.Number)] = dirty(pr)
	}
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{cocovm: openListing(mainPR, feature, onFeature), vigie: openListing(vigiePR)},
		fresh: fresh}
	s := &conflictInbox{}
	if err := conflictReconciler(g, s, "cocovm", "cocovm-3d").Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	// cocovm scans main's task PRs (the feature branch's own PR, linked
	// to no task, is neither scanned nor a stack head); cocovm-3d scans
	// the PR on feature/3d.
	if want := []string{prKey(cocovm, 1), prKey(cocovm, 3)}; !slices.Equal(g.reads, want) {
		t.Errorf("read %v, want %v (vigie is not configured)", g.reads, want)
	}
	var workspaces []string
	for _, d := range s.queued {
		ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
		if err != nil {
			t.Fatal(err)
		}
		workspaces = append(workspaces, fmt.Sprintf("%d@%s", ev.GitHub.PullRequest.Number, ev.GitHub.ConflictWorkspace))
	}
	slices.Sort(workspaces)
	if want := []string{"1@cocovm", "3@cocovm-3d"}; !slices.Equal(workspaces, want) {
		t.Errorf("queued %v, want %v", workspaces, want)
	}
}

func TestConflictPassErrors(t *testing.T) {
	vigiePR := conflictPR(vigie, 4, "kelos/vikunja-4", "main", "kelos:follow-up")
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(vigiePR)},
		fresh:   map[string]event.PullRequest{prKey(vigie, 4): dirty(vigiePR)},
		listErr: map[string]error{cocovm: errors.New("list down")}}
	s := &conflictInbox{}
	err := conflictReconciler(g, s, "cocovm", "vigie").Once(context.Background())
	if err == nil || !strings.Contains(err.Error(), "sperano/cocovm: open pull requests: list down") || len(s.queued) != 1 {
		t.Errorf("list failure: %v, queued %d (vigie's still queued)", err, len(s.queued))
	}
	s = &conflictInbox{takenErr: errors.New("store down")}
	err = conflictReconciler(g, s, "vigie").Once(context.Background())
	if err == nil || !strings.Contains(err.Error(), "conflict runs: store down") || len(s.queued) != 0 {
		t.Errorf("runs failure: %v, queued %d", err, len(s.queued))
	}
	// A linked task that cannot be read queues nothing for its PR: its
	// episode names the variant.
	s = &conflictInbox{linkedErr: errors.New("rows down")}
	err = conflictReconciler(g, s, "vigie").Once(context.Background())
	if err == nil || !strings.Contains(err.Error(), "pull request 4: linked task: rows down") || len(s.queued) != 0 {
		t.Errorf("linked task failure: %v, queued %d", err, len(s.queued))
	}
	// Nothing in conflict reads no runs and queues nothing.
	s = &conflictInbox{takenErr: errors.New("must not be asked")}
	g = &conflictGitHub{}
	if err := conflictReconciler(g, s, "vigie").Once(context.Background()); err != nil {
		t.Errorf("empty pass: %v", err)
	}
}

// TestConflictLeftToItsReplay: a conflict whose head has an unsettled
// speculative resolution is not queued (its replay, or its fallback,
// takes it) and makes a kicked scan look again; a failed read of it is
// the pass's error, the conflict not queued either.
func TestConflictLeftToItsReplay(t *testing.T) {
	pr := conflictPR(vigie, 4, "kelos/vikunja-5", "main")
	g := &conflictGitHub{open: map[string][]upstream.ListedPR{vigie: openListing(pr)},
		fresh: map[string]event.PullRequest{prKey(vigie, 4): dirty(pr)}}
	s := &conflictInbox{rows: map[int64]int64{5: 7}, replaying: map[string]bool{"4@" + headA: true}}
	again, err := conflictReconciler(g, s, "vigie").once(context.Background(), vigie)
	if err != nil || len(s.queued) != 0 || !again {
		t.Errorf("err %v queued %+v again %v, want nothing queued and another scan", err, s.queued, again)
	}
	s = &conflictInbox{rows: map[int64]int64{5: 7}, replayErr: errors.New("db down")}
	if _, err := conflictReconciler(g, s, "vigie").once(context.Background(), vigie); err == nil || len(s.queued) != 0 {
		t.Errorf("err %v queued %+v, want the read's error and nothing queued", err, s.queued)
	}
	s = &conflictInbox{rows: map[int64]int64{5: 7}, replaying: map[string]bool{"4@other": true}}
	if err := conflictReconciler(g, s, "vigie").Once(context.Background()); err != nil || len(s.queued) != 1 {
		t.Errorf("err %v queued %+v, want another head's resolution to hold nothing", err, s.queued)
	}
}
