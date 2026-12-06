package route_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// mergeSHA is the merge commit of the steps these tests bind.
const mergeSHA = "0123456789abcdef0123456789abcdef01234567"

// stepsRouter allowlists onboard-apply (two arguments) for sillage and
// vigie, run as the steps-onboard profile.
func stepsRouter() route.Router {
	r := router()
	r.Config.Profiles["steps-onboard"] = profile.Profile{ServiceAccount: "steps-onboard",
		Capabilities: []profile.Capability{profile.PostMergeStep, profile.GitHubWrite}}
	r.Config.PostMergeSteps = profile.PostMergeSteps{
		Runner:  profile.StepRunner{Type: "opencode", Image: "steps:1", CredentialType: "none"},
		Recipes: []profile.Recipe{{Name: "onboard-apply", Profile: "steps-onboard", Projects: []string{"sillage", "vigie"}, MaxArgs: 2}},
	}
	return r
}

// bound is a merge of task 5's steps on sillage's repository: plan, then
// apply after ArgoCD synced gordon.
func bound(runs ...route.StepRun) *route.Steps {
	m := &route.StepsMerge{SHA: mergeSHA, Repository: "sperano/sillage", PR: 7, Steps: []route.BoundStep{
		{Step: profile.Step{Recipe: "onboard-apply", Args: []string{"plan"}}, Position: 1},
		{Step: profile.Step{Recipe: "onboard-apply", Args: []string{"apply"}, AfterApp: "gordon"}, Position: 2},
	}}
	for i, r := range runs {
		m.Steps[i].Run = r
	}
	return &route.Steps{Merge: m}
}

func succeeded(name string) route.StepRun {
	return route.StepRun{Name: name, Attempt: 1, Finished: true, Phase: kelos.PhaseSucceeded}
}

func ptr[T any](v T) *T { return &v }

// stepsFamily is the decision's post-merge-steps family of task 5's
// update in state st.
func stepsFamily(t *testing.T, r route.Router, st route.State, led replay.Ledger) (route.FamilyDecision, bool) {
	t.Helper()
	d := r.Decide(updated(t, task(5, 136, nil)), st, led)
	return familyOf(d, run.PostMergeSteps)
}

func TestPostMergeStepsFamily(t *testing.T) {
	r := stepsRouter()
	step1 := "vik-5-sillage-step1-01234567"
	failed := route.StepRun{Name: step1, Attempt: 1, Finished: true, Phase: kelos.PhaseFailed}
	stopped := route.StepRun{Name: step1, Attempt: 1, Finished: true}
	running := route.StepRun{Name: step1, Attempt: 1}
	cases := []struct {
		name    string
		task    *event.Task
		steps   *route.Steps
		synced  *bool
		decided bool
		outcome route.Outcome
		reason  string
		actions []string
		runs    []string
	}{
		{name: "no steps read", task: fresh(5, 136, nil)},
		{name: "declared only", task: fresh(5, 136, nil), steps: &route.Steps{Declared: []profile.Step{{Recipe: "onboard-apply"}}}},
		{name: "done task", task: &event.Task{ID: 5, ProjectID: 136, Done: true}, steps: bound()},
		{name: "first waits for the go", task: fresh(5, 136, nil), steps: bound(), decided: true, outcome: route.Act,
			actions: []string{"add-label:vikunja/task/5:action-needed", "post-notice:vikunja/task/5:steps-waiting:" + mergeSHA}},
		{name: "go already asked", task: fresh(5, 136, []string{"action-needed"}), steps: bound(), decided: true,
			outcome: route.Act, actions: []string{"post-notice:vikunja/task/5:steps-waiting:" + mergeSHA}},
		{name: "step running", task: fresh(5, 136, nil), steps: bound(running)},
		{name: "step failed", task: fresh(5, 136, nil), steps: bound(failed), decided: true, outcome: route.Act,
			actions: []string{"add-label:vikunja/task/5:action-needed", "post-notice:vikunja/task/5:steps-failed:" + step1}},
		{name: "step stopped is a failure", task: fresh(5, 136, nil), steps: bound(stopped), decided: true,
			outcome: route.Act, actions: []string{"add-label:vikunja/task/5:action-needed",
				"post-notice:vikunja/task/5:steps-failed:" + step1}},
		{name: "next waits for an unread sync", task: fresh(5, 136, nil), steps: bound(succeeded(step1))},
		{name: "next waits for ArgoCD", task: fresh(5, 136, nil), steps: bound(succeeded(step1)), synced: ptr(false)},
		{name: "next runs once synced", task: fresh(5, 136, nil), steps: bound(succeeded(step1)), synced: ptr(true),
			decided: true, outcome: route.Dispatch, runs: []string{"vik-5-sillage-step2-01234567"}},
		{name: "all done", task: fresh(5, 136, []string{"in progress", "action-needed", "pr open"}),
			steps: bound(succeeded(step1), succeeded("vik-5-sillage-step2-01234567")), decided: true, outcome: route.Act,
			actions: []string{"post-notice:vikunja/task/5:steps-done:" + mergeSHA, "remove-label:vikunja/task/5:in progress",
				"remove-label:vikunja/task/5:pr open", "remove-label:vikunja/task/5:action-needed", "mark-done:vikunja/task/5"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fd, ok := stepsFamily(t, r, route.State{Task: c.task, Steps: c.steps, Synced: c.synced}, replay.Ledger{})
			if ok != c.decided {
				t.Fatalf("decided %v %+v, want %v", ok, fd, c.decided)
			}
			if !ok {
				return
			}
			if fd.Outcome != c.outcome || fd.Reason != c.reason || !slices.Equal(keys(fd.Actions), nonNil(c.actions)) {
				t.Errorf("%s %q %v, want %s %q %v", fd.Outcome, fd.Reason, keys(fd.Actions), c.outcome, c.reason, c.actions)
			}
			var names []string
			for _, rn := range fd.Runs {
				names = append(names, rn.Name)
			}
			if !slices.Equal(names, c.runs) {
				t.Errorf("runs %v, want %v", names, c.runs)
			}
		})
	}
}

func TestPostMergeStepsNotices(t *testing.T) {
	r := stepsRouter()
	m := notice.StepsMerge{PR: "sperano/sillage#7", SHA: mergeSHA}
	plan := notice.StepLine{Recipe: "onboard-apply", Args: []string{"plan"}}
	apply := notice.StepLine{Recipe: "onboard-apply", Args: []string{"apply"}, AfterApp: "gordon"}
	fd, _ := stepsFamily(t, r, route.State{Task: fresh(5, 136, nil), Steps: bound()}, replay.Ledger{})
	if got, want := fd.Actions[1].Detail, notice.StepsWaitingText(m, []notice.StepLine{plan, apply}, "/gordon run-steps"); got != want {
		t.Errorf("waiting notice\n got %s\nwant %s", got, want)
	}
	if fd.Actions[1].Value != notice.StepsWaiting {
		t.Errorf("waiting notice kind %q", fd.Actions[1].Value)
	}
	failed := route.StepRun{Name: "vik-5-sillage-step2-01234567", Attempt: 1, Finished: true, Phase: kelos.PhaseFailed}
	st := route.State{Task: fresh(5, 136, nil), Steps: bound(succeeded("s1"), failed)}
	fd, _ = stepsFamily(t, r, st, replay.Ledger{})
	if got, want := fd.Actions[1].Detail, notice.StepsFailedText(m, 2, 2, apply, "/gordon run-steps"); got != want {
		t.Errorf("failed notice\n got %s\nwant %s", got, want)
	}
	st.Steps = bound(succeeded("s1"), succeeded("s2"))
	fd, _ = stepsFamily(t, r, st, replay.Ledger{})
	if got, want := fd.Actions[0].Detail, notice.StepsDoneText(m, 2); got != want {
		t.Errorf("done notice\n got %s\nwant %s", got, want)
	}
	for _, a := range fd.Actions[1:] {
		if a.After != fd.Actions[0].Key {
			t.Errorf("%s waits for %q, want the done notice", a.Key, a.After)
		}
	}
}

func TestPostMergeStepRun(t *testing.T) {
	r := stepsRouter()
	st := route.State{Task: fresh(5, 136, nil), Steps: bound(succeeded("s1")), Synced: ptr(true)}
	fd, _ := stepsFamily(t, r, st, replay.Ledger{})
	if len(fd.Runs) != 1 {
		t.Fatalf("runs %+v", fd.Runs)
	}
	got := fd.Runs[0]
	want := run.Identity{Family: run.PostMergeSteps, Project: "sillage", Workspace: "sillage", TaskID: 5, Step: 2,
		Attempt: 1, HeadSHA: mergeSHA}
	if got.Identity != want || got.Branch != "" {
		t.Errorf("identity %+v branch %q, want %+v", got.Identity, got.Branch, want)
	}
	if p := got.Profile; p.Mode != profile.ModeModelFree || p.Profile != "steps-onboard" || p.ServiceAccount != "steps-onboard" ||
		p.Agent != "opencode" || p.Image != "steps:1" || p.Workspace != "sillage" || p.Variant != "" {
		t.Errorf("profile %+v", p)
	}
	led := replay.Ledger{Runs: []route.RunRecord{{Name: "vik-5-sillage-step2-01234567", Active: true, Exists: true}}}
	fd, _ = stepsFamily(t, r, st, led)
	expectFamily(t, fd, run.PostMergeSteps, route.Duplicate, route.ReasonRunActive)
	off := router() // the recipe is no longer allowlisted
	fd, _ = stepsFamily(t, off, st, replay.Ledger{})
	expectFamily(t, fd, run.PostMergeSteps, route.Reject, profile.CodeUnknownRecipe)
	long := stepsRouter()
	long.Config.Projects[slices.IndexFunc(long.Config.Projects, func(p profile.Project) bool { return p.Name == "sillage" })].Name =
		strings.Repeat("s", 50)
	long.Config.PostMergeSteps.Recipes[0].Projects = []string{strings.Repeat("s", 50)}
	fd, _ = stepsFamily(t, long, st, replay.Ledger{})
	expectFamily(t, fd, run.PostMergeSteps, route.Reject, route.ReasonNameTooLong)
}

func TestMergeCloseBindsDeclaredSteps(t *testing.T) {
	r := stepsRouter()
	closed := prOpts{action: "closed", author: "sperano", head: "kelos/vikunja-5"}
	merged := &event.PullRequest{Repository: repo, Number: 4, State: "closed", Merged: true, MergeSHA: mergeSHA}
	labelled := &event.Task{ID: 5, ProjectID: 103, Labels: []string{"in progress", "pr open", "action-needed"}}
	declared := &route.Steps{Declared: []profile.Step{{Recipe: "onboard-apply"}}}
	d := r.Decide(prEvent(t, closed), route.State{PullRequest: merged, Task: labelled, Steps: declared}, replay.Ledger{})
	fd := family(t, d)
	want := []string{"remove-label:vikunja/task/5:pr open", "remove-label:vikunja/task/5:action-needed",
		"post-notice:vikunja/task/5:merged:sperano/vigie#4", "post-notice:vikunja/task/5:merge-steps:sperano/vigie#4"}
	if fd.Outcome != route.Act || !slices.Equal(keys(fd.Actions), want) {
		t.Errorf("merge with steps %s %v, want act %v", fd.Outcome, keys(fd.Actions), want)
	}
	wantBind := route.StepBinding{TaskID: 5, SHA: mergeSHA, Repository: repo, PR: 4}
	if d.BindSteps == nil || *d.BindSteps != wantBind {
		t.Errorf("binding %+v, want %+v", d.BindSteps, wantBind)
	}
	if !slices.Equal(d.Requeue, []route.Requeue{{TaskID: 5, ProjectID: 103, Depth: 1}}) {
		t.Errorf("requeue %+v, want task 5's decision", d.Requeue)
	}
	noSHA := *merged
	noSHA.MergeSHA = ""
	d = r.Decide(prEvent(t, closed), route.State{PullRequest: &noSHA, Task: labelled, Steps: declared}, replay.Ledger{})
	expectFamily(t, family(t, d), run.MergeClose, route.Retry, route.ReasonStateUnavailable)
	if d.BindSteps != nil {
		t.Errorf("binding %+v without a merge commit", d.BindSteps)
	}
	none := r.Decide(prEvent(t, closed), route.State{PullRequest: merged, Task: labelled, Steps: &route.Steps{}}, replay.Ledger{})
	if got := keys(family(t, none).Actions); got[0] != "mark-done:vikunja/task/5" || none.BindSteps != nil || none.Requeue != nil {
		t.Errorf("merge without declared steps %v %+v, want the task finished", got, none.BindSteps)
	}
	unmerged := &event.PullRequest{Repository: repo, Number: 4, State: "closed"}
	d = r.Decide(prEvent(t, closed), route.State{PullRequest: unmerged, Task: labelled, Steps: declared}, replay.Ledger{})
	if d.BindSteps != nil {
		t.Errorf("an unmerged close binds %+v", d.BindSteps)
	}
}

func TestStepsReads(t *testing.T) {
	r := stepsRouter()
	ev, err := event.Parse(updated(t, task(5, 136, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Reads(ev); !got.Steps || got.Task != 5 {
		t.Errorf("task update reads %+v, want the steps", got)
	}
	for action, want := range map[string]bool{"closed": true, "opened": false} {
		pev, err := event.Parse(prEvent(t, prOpts{action: action, author: "sperano", head: "kelos/vikunja-5"}))
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Reads(pev); got.Steps != want || got.Task != 5 {
			t.Errorf("%s reads %+v, want steps %v", action, got, want)
		}
	}
	cev, err := event.Parse(cmd(t, event.Command{Name: event.CommandRunSteps}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.Reads(cev), (route.Reads{Task: 5, OwnerRequest: true, Steps: true}); got != want {
		t.Errorf("run-steps reads %+v, want %+v", got, want)
	}
}

func TestNeedsSync(t *testing.T) {
	var none *route.Steps
	cases := map[string]struct {
		steps *route.Steps
		want  string
	}{
		"unread":             {none, ""},
		"no merge":           {&route.Steps{}, ""},
		"first, no app":      {bound(), ""},
		"second waits":       {bound(succeeded("s1")), "gordon"},
		"second runs":        {bound(succeeded("s1"), route.StepRun{Name: "s2", Attempt: 1}), ""},
		"second failed":      {bound(succeeded("s1"), route.StepRun{Name: "s2", Attempt: 1, Finished: true}), "gordon"},
		"every step is done": {bound(succeeded("s1"), succeeded("s2")), ""},
	}
	for name, c := range cases {
		if got := c.steps.NeedsSync(); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestWaitsForSync(t *testing.T) {
	var none *route.Steps
	cases := map[string]struct {
		steps *route.Steps
		want  string
	}{
		"unread":             {none, ""},
		"no merge":           {&route.Steps{}, ""},
		"first, no app":      {bound(), ""},
		"second waits":       {bound(succeeded("s1")), "gordon"},
		"second runs":        {bound(succeeded("s1"), route.StepRun{Name: "s2", Attempt: 1}), ""},
		"second failed":      {bound(succeeded("s1"), route.StepRun{Name: "s2", Attempt: 1, Finished: true}), ""},
		"every step is done": {bound(succeeded("s1"), succeeded("s2")), ""},
	}
	for name, c := range cases {
		if got := c.steps.WaitsForSync(); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestCommandRunSteps(t *testing.T) {
	r := stepsRouter()
	go1 := event.Command{Name: event.CommandRunSteps}
	step1 := "vik-5-sillage-step1-01234567"
	failed := route.StepRun{Name: step1, Attempt: 1, Finished: true, Phase: kelos.PhaseFailed}
	cases := []struct {
		name     string
		r        route.Router
		task     *event.Task
		steps    *route.Steps
		synced   *bool
		led      replay.Ledger
		outcome  route.Outcome
		reason   string
		actions  []string
		stepRuns []string
	}{
		{name: "steps off", r: router(), task: fresh(5, 136, nil), steps: bound(), outcome: route.Ignore,
			reason: route.ReasonStepsOff},
		{name: "no merge", r: r, task: fresh(5, 136, nil), steps: &route.Steps{}, outcome: route.Ignore,
			reason: route.ReasonNoPendingSteps},
		{name: "steps unread", r: r, task: fresh(5, 136, nil), outcome: route.Ignore, reason: route.ReasonNoPendingSteps},
		{name: "done task", r: r, task: &event.Task{ID: 5, ProjectID: 136, Done: true}, steps: bound(),
			outcome: route.Ignore, reason: route.ReasonTaskDone},
		{name: "every step done", r: r, task: fresh(5, 136, nil), steps: bound(succeeded("s1"), succeeded("s2")),
			outcome: route.Ignore, reason: route.ReasonNoPendingSteps},
		{name: "a step runs", r: r, task: fresh(5, 136, nil), steps: bound(route.StepRun{Name: step1, Attempt: 1}),
			outcome: route.Duplicate, reason: route.ReasonRunActive},
		{name: "the go", r: r, task: fresh(5, 136, []string{"action-needed"}), steps: bound(), outcome: route.Act,
			actions: []string{"remove-label:vikunja/task/5:action-needed"}, stepRuns: []string{step1}},
		{name: "a failed step again", r: r, task: fresh(5, 136, nil), steps: bound(failed), outcome: route.Act,
			actions: []string{}, stepRuns: []string{step1 + "-a2"}},
		{name: "sync unread", r: r, task: fresh(5, 136, nil), steps: bound(succeeded("s1")), outcome: route.Retry,
			reason: route.ReasonStateUnavailable},
		{name: "waiting for ArgoCD", r: r, task: fresh(5, 136, nil), steps: bound(succeeded("s1")), synced: ptr(false),
			outcome: route.Ignore, reason: route.ReasonWaitingForArgoCD},
		{name: "run exists", r: r, task: fresh(5, 136, nil), steps: bound(),
			led:     replay.Ledger{Runs: []route.RunRecord{{Name: step1, Exists: true}}},
			outcome: route.Duplicate, reason: route.ReasonRunExists},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.r.DecideAuthenticated(cmd(t, go1), route.State{Task: c.task, Steps: c.steps, Synced: c.synced}, c.led)
			fd := d.Families[0]
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if c.actions != nil && !slices.Equal(keys(fd.Actions), c.actions) {
				t.Errorf("actions %v, want %v", keys(fd.Actions), c.actions)
			}
			steps, ok := familyOf(d, run.PostMergeSteps)
			if ok != (c.stepRuns != nil) {
				t.Fatalf("steps family %+v, want runs %v", steps, c.stepRuns)
			}
			if !ok {
				return
			}
			var names []string
			for _, rn := range steps.Runs {
				names = append(names, rn.Name)
			}
			if steps.Outcome != route.Dispatch || !slices.Equal(names, c.stepRuns) {
				t.Errorf("steps %s %v, want dispatch %v", steps.Outcome, names, c.stepRuns)
			}
		})
	}
}

func TestOneWordRunSteps(t *testing.T) {
	r := stepsRouter()
	st := route.State{Task: fresh(5, 136, nil), Steps: bound()}
	d := r.Decide(comment(t, task(5, 136, nil), 9, "<p>/gordon run-steps</p>", "eric"), st, replay.Ledger{})
	if len(d.Families) != 2 {
		t.Fatalf("families %+v", d.Families)
	}
	if got := keys(d.Families[0].Actions); !slices.Equal(got, []string{"react:vikunja/comment/9:eyes"}) {
		t.Errorf("command actions %v", got)
	}
	if got := d.Families[1].Runs; len(got) != 1 || got[0].Name != "vik-5-sillage-step1-01234567" {
		t.Errorf("step runs %+v", got)
	}
	d = r.Decide(comment(t, task(5, 136, nil), 9, "<p>/gordon run-steps</p>", "eric"),
		route.State{Task: fresh(5, 136, nil), Steps: &route.Steps{}}, replay.Ledger{})
	fd := family(t, d)
	want := []string{"react:vikunja/comment/9:eyes", "post-notice:vikunja/task/5:unanswered:9:" + route.ReasonNoPendingSteps}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Errorf("refused go %v, want %v", got, want)
	}
}
