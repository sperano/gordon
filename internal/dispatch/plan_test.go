package dispatch_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

const (
	// planRequest is the planning request the samples hand to a plan run.
	planRequest = "web-plan-1"
	// planRunName is the sample task's plan run of planRequest:
	// grdn-2051-gordon-plan- and the first 8 hex digits of its SHA-256.
	planRunName = "grdn-2051-gordon-plan-76efd5bc"
	// planOwnerText is the owner's plan-now text the samples carry.
	planOwnerText = "Keep the CLI in English."
	// planToken is the minter's planning token of planRequest.
	planToken = "plan-2051-claude-opus-" + planRequest
	// refusedPlanReason is the reject of a plan run without its request.
	refusedPlanReason = "task-spec-no-plan-request"
)

// planRouting is the routing fixture with the gordon project running its
// plans in their own Kelos Task: an ask Session and the read-only plan
// profile.
func planRouting() profile.Config {
	c := profiletest.Defaults()
	c.Profiles["plan"] = profile.Profile{ReadOnly: true, Capabilities: []profile.Capability{"github-readonly"}}
	for i := range c.Projects {
		if c.Projects[i].ID == gordonID {
			c.Projects[i].Profiles[profile.ModePlan] = "plan"
			c.Projects[i].AskSession = &profile.AskSession{Name: "ask-gordon", Variant: "claude-sonnet"}
		}
	}
	return c
}

// handedOff is Gordon's own plan-run of request (with the owner's text)
// on the sample task, whose planning holds request, waiting and handed
// off.
func handedOff(t *testing.T, request, text string) sample {
	t.Helper()
	raw, err := json.Marshal(event.PlanRunCommand(taskID, request, text))
	if err != nil {
		t.Fatal(err)
	}
	d := event.Delivery{Source: event.SourceCommand, Body: raw, Headers: map[string]string{event.SyntheticHeader: "plan-run"}}
	task := blockedTask(gordonID)
	return sample{delivery: d, state: route.State{Task: &task,
		Planning: &route.PlanningState{Request: request, State: route.PlanningWaiting, Handed: true}}}
}

// routedPlan is the router's decision of s, before any Task is built.
func routedPlan(t *testing.T, b dispatch.Builder, s sample) (route.Decision, event.Event) {
	t.Helper()
	dec := route.Router{Config: b.Routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	return dec, ev
}

// preparePlan routes s and prepares its decision with p.
func preparePlan(t *testing.T, p dispatch.Preparer, s sample) route.Decision {
	t.Helper()
	dec, ev := routedPlan(t, p.Builder, s)
	p.Prepare(context.Background(), inboxID, ev, s.state, &dec)
	return dec
}

// planBuilder builds with planRouting, cfg and the test minter.
func planBuilder(cfg dispatch.Config) dispatch.Builder {
	var minted []int64
	return dispatch.Builder{Routing: planRouting(), Config: cfg, MCPTokens: minter{&minted}}
}

// planPreparer prepares with b, reading the sample transcript.
func planPreparer(b dispatch.Builder) dispatch.Preparer {
	return dispatch.Preparer{Builder: b, Transcripts: &fakeTranscripts{t: sampleTranscript()}}
}

// builtPlan is the one run of dec's plan family, which must dispatch.
func builtPlan(t *testing.T, dec route.Decision) route.Run {
	t.Helper()
	fd := familyOf(t, dec, run.TaskPlan)
	if fd.Outcome != route.Dispatch || len(fd.Runs) != 1 || fd.Runs[0].Task == nil {
		t.Fatalf("plan %s/%s %+v", fd.Outcome, fd.Reason, fd.Runs)
	}
	return fd.Runs[0]
}

// TestPlanRunMatchesGolden: a plan run's Task quotes the task, its
// transcript and its planning instructions, in the read-only Workspace,
// and reads its planning token from the task's token Secret, holding no
// token itself; its request becomes planning under the run.
func TestPlanRunMatchesGolden(t *testing.T) {
	dec := preparePlan(t, planPreparer(planBuilder(fixture(t))), handedOff(t, planRequest, planOwnerText))
	rn := builtPlan(t, dec)
	matchGolden(t, rn.Task, "task-plan")
	if rn.Name != planRunName || rn.Task.Metadata.Labels[dispatch.ModeLabel] != "plan" {
		t.Errorf("run %s mode %q, want %s plan", rn.Name, rn.Task.Metadata.Labels[dispatch.ModeLabel], planRunName)
	}
	spec, err := json.Marshal(rn.Task)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{planToken, "tok-2051"} {
		if strings.Contains(string(spec), token) {
			t.Errorf("the Task holds the token %s", token)
		}
	}
	want := &route.PlanningChange{Task: taskID, Request: planRequest, Run: planRunName}
	if !reflect.DeepEqual(dec.Planning, want) || dec.Outcome != route.Dispatch {
		t.Errorf("planning %+v, outcome %s; want %+v, dispatch", dec.Planning, dec.Outcome, want)
	}
}

// planDataSuffix ends the plan prompt of planDataConfig.
const planDataSuffix = "\ntoken={{.mcp_token}} key={{.mcp_token_key}} secret={{.mcp_token_secret}}\nbody={{.Body}}"

// planDataConfig is the fixture with the plan prompt ending in its run's
// token fields and Body, and the implement prompt in its token's key.
func planDataConfig(t *testing.T) dispatch.Config {
	t.Helper()
	cfg := fixture(t)
	f := cfg.Families[run.TaskPlan]
	f.Prompt += planDataSuffix
	cfg.Families[run.TaskPlan] = f
	f = cfg.Families[run.TaskImplement]
	f.Prompt += "\nkey={{.mcp_token_key}} secret={{.mcp_token_secret}}"
	cfg.Families[run.TaskImplement] = f
	return cfg
}

// TestPlanRunData: a plan run's plan and Body are the planning
// instructions, then the owner's text when there is one; its mcp_token
// is the planning token, under the plan-token key of the task's Secret.
func TestPlanRunData(t *testing.T) {
	head := route.PlanNowPrompt
	for name, c := range map[string]struct{ text, plan string }{
		"with the owner's text": {planOwnerText, head + "\n\n" + planOwnerText},
		"without":               {"", head},
	} {
		t.Run(name, func(t *testing.T) {
			dec := preparePlan(t, planPreparer(planBuilder(planDataConfig(t))), handedOff(t, planRequest, c.text))
			prompt := builtPlan(t, dec).Task.Spec.Prompt
			want := c.plan + "\n\ntoken=" + planToken + " key=plan-token secret=gordon-mcp-task-2051\nbody=" + c.plan
			if !strings.HasSuffix(prompt, want) {
				t.Errorf("prompt ends %q, want %q", tail(prompt, len(want)), want)
			}
		})
	}
}

// TestOtherTaskRunsReadTheTaskToken: a task's other runs read its own
// token, under the token key.
func TestOtherTaskRunsReadTheTaskToken(t *testing.T) {
	rn, _ := preparedBy(t, planBuilder(planDataConfig(t)), taskUpdated(blockedTask(gordonID), "claude-opus"),
		run.TaskImplement)
	if want := "\nkey=token secret=gordon-mcp-task-2051"; !strings.HasSuffix(rn.Task.Spec.Prompt, want) {
		t.Errorf("prompt ends %q, want %q", tail(rn.Task.Spec.Prompt, len(want)), want)
	}
}

// expectPlanRefused checks dec's plan family is a reject for reason with
// no run, and its request failed as refused.
func expectPlanRefused(t *testing.T, dec route.Decision, reason, request string) {
	t.Helper()
	fd := familyOf(t, dec, run.TaskPlan)
	if fd.Outcome != route.Reject || fd.Reason != reason || len(fd.Runs) != 0 || len(fd.Actions) != 0 {
		t.Errorf("plan %s/%s runs %+v actions %+v, want a %s reject with none", fd.Outcome, fd.Reason, fd.Runs,
			fd.Actions, reason)
	}
	want := &route.PlanningChange{Task: taskID, Request: request, Failed: true, Reason: "run-refused"}
	if !reflect.DeepEqual(dec.Planning, want) || dec.Outcome != route.Reject {
		t.Errorf("planning %+v, outcome %s; want %+v, reject", dec.Planning, dec.Outcome, want)
	}
}

// preparedWithEvent routes s, sets each plan run's request to request
// when not "", and prepares the decision as the delivery other's (s's
// own when nil).
func preparedWithEvent(t *testing.T, b dispatch.Builder, s sample, request string, other *event.Delivery) route.Decision {
	t.Helper()
	dec, ev := routedPlan(t, b, s)
	for i := range dec.Families {
		for j := range dec.Families[i].Runs {
			if dec.Families[i].Family == run.TaskPlan && request != "" {
				dec.Families[i].Runs[j].Identity.PlanRequest = request
			}
		}
	}
	if other != nil {
		var err error
		if ev, err = event.Parse(*other); err != nil {
			t.Fatal(err)
		}
	}
	planPreparer(b).Prepare(context.Background(), inboxID, ev, s.state, &dec)
	return dec
}

// TestPlanRunWithoutItsRequestIsRefused: a plan run built from anything
// but its own request's plan-run (another request's, another command, a
// task update), or whose planning token cannot be minted, is refused and
// fails its request; never rendered without it.
func TestPlanRunWithoutItsRequestIsRefused(t *testing.T) {
	b := planBuilder(fixture(t))
	s := handedOff(t, planRequest, planOwnerText)
	wake := woken(t, blockedTask(gordonID), firedWake()).delivery
	update := taskUpdated(blockedTask(gordonID), "claude-opus").delivery
	for name, c := range map[string]struct {
		s       sample
		request string
		other   *event.Delivery
		failed  string
	}{
		"another request": {s, "web-plan-2", nil, planRequest},
		"a wake":          {s, "", &wake, planRequest},
		"a task update":   {s, "", &update, planRequest},
		"no token":        {handedOff(t, errPlanRequest, ""), "", nil, errPlanRequest},
	} {
		t.Run(name, func(t *testing.T) {
			expectPlanRefused(t, preparedWithEvent(t, b, c.s, c.request, c.other), refusedPlanReason, c.failed)
		})
	}
}

// TestPlanRunWithoutTemplateFailsItsRequest: a dispatch configuration
// with no task-plan template refuses the run and fails its request.
func TestPlanRunWithoutTemplateFailsItsRequest(t *testing.T) {
	cfg := fixture(t)
	delete(cfg.Families, run.TaskPlan)
	dec := preparePlan(t, planPreparer(planBuilder(cfg)), handedOff(t, planRequest, ""))
	expectPlanRefused(t, dec, "task-spec-no-task-template", planRequest)
}

// TestPlanRunReadsTheTranscriptAndBrief: a plan run's prompt quotes its
// task's transcript and its row's title, each read once.
func TestPlanRunReadsTheTranscriptAndBrief(t *testing.T) {
	tr := &fakeTranscripts{t: sampleTranscript()}
	br := &fakeBriefs{b: store.TaskBrief{Title: "Plan from the row",
		Description: store.TaskDescription{Text: "Row *text*.", Format: store.FormatMarkdown, Set: true}}}
	p := dispatch.Preparer{Builder: planBuilder(fixture(t)), Transcripts: tr, Briefs: br}
	s := handedOff(t, planRequest, "")
	prompt := builtPlan(t, preparePlan(t, p, s)).Task.Spec.Prompt
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	want := []transcriptRead{{taskID, []string{ev.DeliveryKey, ev.RequestKey}, dispatch.TranscriptEntryLimit}}
	if !reflect.DeepEqual(tr.reads, want) {
		t.Errorf("transcript reads %+v, want %+v", tr.reads, want)
	}
	if !reflect.DeepEqual(br.reads, []int64{taskID}) {
		t.Errorf("brief reads %v, want [%d]", br.reads, taskID)
	}
	for _, want := range []string{": Plan from the row\n", "Task description (Markdown):\n\nRow *text*.\n",
		transcriptBlock(sampleRendered)} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt %q lacks %q", prompt, want)
		}
	}
}

// TestUnplannedKeepsOtherPlanning: a decision's planning write is left
// as it is unless it puts its request under a plan run whose family is
// rejected.
func TestUnplannedKeepsOtherPlanning(t *testing.T) {
	closed := &route.PlanningChange{Task: taskID, Reason: route.PlanningReasonClosed}
	underRun := &route.PlanningChange{Task: taskID, Request: planRequest, Run: planRunName}
	for name, c := range map[string]struct {
		planning *route.PlanningChange
		families []route.FamilyDecision
	}{
		"no run": {closed, []route.FamilyDecision{{Family: run.TaskPlan, Outcome: route.Reject, Reason: "x"}}},
		"another family rejected": {underRun, []route.FamilyDecision{
			{Family: run.TaskPlan, Outcome: route.Act}, {Family: run.TaskCommand, Outcome: route.Reject, Reason: "x"}}},
	} {
		t.Run(name, func(t *testing.T) {
			want := *c.planning
			dec := route.Decision{Families: c.families, Planning: c.planning}
			b := planBuilder(fixture(t))
			_, ev := routedPlan(t, b, handedOff(t, planRequest, ""))
			dispatch.Preparer{Builder: b}.Prepare(context.Background(), inboxID, ev, route.State{}, &dec)
			if !reflect.DeepEqual(dec.Planning, &want) {
				t.Errorf("planning %+v, want %+v", dec.Planning, want)
			}
		})
	}
}
