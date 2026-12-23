package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// unattended is the recipe of stepsRouter's that needs no go.
const unattended = "dns"

// goRouter is stepsRouter with the dns recipe, which runs without the
// owner's go, also allowlisted for sillage.
func goRouter() route.Router {
	r := stepsRouter()
	r.Config.PostMergeSteps.Recipes = append(r.Config.PostMergeSteps.Recipes,
		profile.Recipe{Name: unattended, Profile: "steps-onboard", Projects: []string{"sillage"}, RequiresGo: ptr(false)})
	return r
}

// merge is a merge of task 5's steps on sillage's repository naming
// recipes in order, none waiting for ArgoCD, the first len(runs) with
// those runs.
func merge(recipes []string, runs ...route.StepRun) *route.Steps {
	m := &route.StepsMerge{SHA: mergeSHA, Repository: "sperano/sillage", PR: 7}
	for i, rec := range recipes {
		m.Steps = append(m.Steps, route.BoundStep{Step: profile.Step{Recipe: rec}, Position: i + 1})
	}
	for i, r := range runs {
		m.Steps[i].Run = r
	}
	return &route.Steps{Merge: m}
}

func stepName(n string) string { return "grdn-5-sillage-step" + n + "-01234567" }

func TestPostMergeStepsGoPerRecipe(t *testing.T) {
	r := goRouter()
	waiting := []string{"post-notice:task/5:steps-waiting:" + mergeSHA}
	cases := []struct {
		name    string
		steps   *route.Steps
		outcome route.Outcome
		actions []string
		runs    []string
	}{
		{"a first step without go runs at once", merge([]string{unattended, "onboard-apply"}),
			route.Dispatch, nil, []string{stepName("1")}},
		{"the first step that requires the go waits for it",
			merge([]string{unattended, "onboard-apply"}, succeeded(stepName("1"))), route.Act, waiting, nil},
		{"steps without go run one after the other",
			merge([]string{unattended, unattended}, succeeded(stepName("1"))), route.Dispatch, nil, []string{stepName("2")}},
		{"the go holds for the steps after the first that requires it",
			merge([]string{"onboard-apply", unattended, "onboard-apply"}, succeeded(stepName("1")), succeeded(stepName("2"))),
			route.Dispatch, nil, []string{stepName("3")}},
		{"a first step that requires the go waits for it", merge([]string{"onboard-apply", unattended}),
			route.Act, waiting, nil},
		{"a recipe no longer allowlisted waits for the go", merge([]string{"gone"}), route.Act, waiting, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fd, ok := stepsFamily(t, r, route.State{Task: fresh(5, 136, nil), Steps: c.steps}, replay.Ledger{})
			if !ok || fd.Outcome != c.outcome || !slices.Equal(keys(fd.Actions), nonNil(c.actions)) {
				t.Fatalf("decided %v %s %v, want %s %v", ok, fd.Outcome, keys(fd.Actions), c.outcome, c.actions)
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

// TestPostMergeStepsWaitNoticeAfterUnattendedSteps: a wait after steps
// that needed no go lists only the steps left, with the command line the
// routing file's command starts.
func TestPostMergeStepsWaitNoticeAfterUnattendedSteps(t *testing.T) {
	r := goRouter()
	r.Config.PostMergeSteps.Command = []string{"make", "-C", "ops"}
	st := route.State{Task: fresh(5, 136, nil),
		Steps: merge([]string{unattended, "onboard-apply"}, succeeded(stepName("1")))}
	fd, _ := stepsFamily(t, r, st, replay.Ledger{})
	want := "[sperano/sillage\\#7](https://github.com/sperano/sillage/pull/7) IS MERGED. ITS POST-MERGE STEP 1 " +
		"SUCCEEDED ON `01234567`; THESE WAIT FOR YOUR GO:\n\n2. `make -C ops onboard-apply`\n\n" +
		"SEND `/gordon run-steps` AND I'LL RUN THEM IN ORDER, STOPPING AT THE FIRST FAILURE."
	if len(fd.Actions) != 1 || fd.Actions[0].Detail != want || fd.Actions[0].Value != notice.StepsWaiting {
		t.Errorf("waiting notice %+v\nwant %s", fd.Actions, want)
	}
}

// TestCommandRunStepsAtALaterStep: the go runs the first step that
// requires it, after the steps that did not.
func TestCommandRunStepsAtALaterStep(t *testing.T) {
	r := goRouter()
	st := route.State{Task: fresh(5, 136, nil),
		Steps: merge([]string{unattended, "onboard-apply"}, succeeded(stepName("1")))}
	d := r.DecideAuthenticated(cmd(t, event.Command{Name: event.CommandRunSteps}), st, replay.Ledger{})
	expectFamily(t, d.Families[0], run.TaskCommand, route.Act, "")
	steps, ok := familyOf(d, run.PostMergeSteps)
	if !ok || steps.Outcome != route.Dispatch || len(steps.Runs) != 1 || steps.Runs[0].Name != stepName("2") {
		t.Fatalf("steps %v %+v, want step 2 dispatched", ok, steps)
	}
}

// TestPostMergeStepRefusesArgumentsTheRulesRefuseNow: a bound step whose
// arguments the recipe's rules no longer admit is refused at dispatch.
func TestPostMergeStepRefusesArgumentsTheRulesRefuseNow(t *testing.T) {
	r := stepsRouter()
	r.Config.PostMergeSteps.Recipes[0].Args = []profile.ArgRule{{Enum: []string{"plan"}}}
	st := route.State{Task: fresh(5, 136, nil), Steps: bound(succeeded("s1")), Synced: ptr(true)}
	fd, _ := stepsFamily(t, r, st, replay.Ledger{})
	expectFamily(t, fd, run.PostMergeSteps, route.Reject, profile.CodeStepArgs)
	r.Config.PostMergeSteps.Recipes[0].Args = []profile.ArgRule{{Enum: []string{"plan", "apply"}}}
	fd, _ = stepsFamily(t, r, st, replay.Ledger{})
	if fd.Outcome != route.Dispatch {
		t.Errorf("admitted arguments: %s %q, want dispatch", fd.Outcome, fd.Reason)
	}
}
