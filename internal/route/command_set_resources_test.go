package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// choicesRouter is the test router with two cores and two memory
// choices configured.
func choicesRouter() route.Router {
	r := router()
	r.Choices = route.ResourceChoices{Cores: []string{"cores-2", "cores-8"}, Memory: []string{"16Gi", "8Gi"}}
	return r
}

// setResources is the owner's set-resources command naming cores and
// memory.
func setResources(cores, memory string) event.Command {
	return event.Command{Name: event.CommandSetResources, Resources: &event.CommandResources{Cores: cores, Memory: memory}}
}

// resourcesAction is the set-resources action of task 5 keyed by the
// command key key, carrying detail.
func resourcesAction(key, detail string) []action.Action {
	return []action.Action{{Key: "set-resources:vikunja/task/5:" + key, Kind: action.SetResources,
		Target: "vikunja/task/5", Detail: detail}}
}

// TestCommandSetResources: the owner's command sets the task row's
// choices through one set-resources action per command, a named choice
// or none (""), on an open task, a live run's included (the change
// applies from its next run); it changes no status.
func TestCommandSetResources(t *testing.T) {
	live := replay.Ledger{Runs: []route.RunRecord{liveRun}}
	for _, c := range []struct {
		name          string
		cores, memory string
		led           replay.Ledger
		detail        string
	}{
		{"both", "cores-8", "16Gi", replay.Ledger{}, `{"cores":"cores-8","memory":"16Gi"}`},
		{"cores only", "cores-2", "", replay.Ledger{}, `{"cores":"cores-2","memory":""}`},
		{"none", "", "", replay.Ledger{}, `{"cores":"","memory":""}`},
		{"live run", "cores-8", "8Gi", live, `{"cores":"cores-8","memory":"8Gi"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, choicesRouter(), setResources(c.cores, c.memory),
				route.State{Task: inBucket("Doing", nil, "claude-opus")}, c.led)
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if want := resourcesAction(cmdKey, c.detail); !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
			if d.StatusChange != nil || len(d.Requeue) != 0 {
				t.Errorf("status change %+v, requeue %+v, want none", d.StatusChange, d.Requeue)
			}
		})
	}
}

// TestCommandSetResourcesRefusals: a choice the configuration does not
// list is rejected (a worker without choices lists none), a done task
// refused and an archived one too; none writes.
func TestCommandSetResourcesRefusals(t *testing.T) {
	done := &event.Task{ID: 5, ProjectID: 136, Done: true}
	for _, c := range []struct {
		name    string
		r       route.Router
		cmd     event.Command
		task    *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"unknown cores", choicesRouter(), setResources("cores-64", "8Gi"), inBucket("To-Do", nil), replay.Ledger{},
			route.Reject, route.ReasonUnknownCores},
		{"unknown memory", choicesRouter(), setResources("cores-2", "1Ti"), inBucket("To-Do", nil), replay.Ledger{},
			route.Reject, route.ReasonUnknownMemory},
		{"no choices configured", router(), setResources("cores-2", ""), inBucket("To-Do", nil), replay.Ledger{},
			route.Reject, route.ReasonUnknownCores},
		{"a cores name as memory", choicesRouter(), setResources("", "cores-2"), inBucket("To-Do", nil), replay.Ledger{},
			route.Reject, route.ReasonUnknownMemory},
		{"done", choicesRouter(), setResources("cores-2", "8Gi"), done, replay.Ledger{}, route.Ignore, route.ReasonTaskDone},
		{"archived", choicesRouter(), setResources("cores-2", "8Gi"), inBucket("To-Do", nil), archived("backlog"),
			route.Ignore, route.ReasonTaskArchived},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, c.r, c.cmd, route.State{Task: c.task}, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("decision %+v writes", d)
			}
		})
	}
}

func TestCommentCommand(t *testing.T) {
	resources := func(id, cores, memory string) event.Command {
		c := setResources(cores, memory)
		c.Key = "gordon-comment-" + id
		return c
	}
	for _, c := range []struct {
		body string
		want event.Command
		ok   bool
	}{
		{"<p>/gordon start</p>", event.Command{Name: event.CommandStart}, true},
		{"<p>/gordon set-resources cores-8 16Gi</p>", resources("9", "cores-8", "16Gi"), true},
		{"/gordon set-resources default default", resources("9", "", ""), true},
		{"<p> /gordon  set-resources  default  8Gi </p>", resources("9", "", "8Gi"), true},
		{"<p>/gordon set-resources a&amp;b 8Gi</p>", resources("9", "a&b", "8Gi"), true},
		{"<p>/gordon set-resources cores-8</p>", event.Command{}, false},
		{"<p>/gordon set-resources cores-8 16Gi now</p>", event.Command{}, false},
		{"<p>/gordonx set-resources cores-8 16Gi</p>", event.Command{}, false},
		{"<p>/gordon resources cores-8 16Gi</p>", event.Command{}, false},
	} {
		got, ok := route.CommentCommand(c.body, "/gordon", 9)
		if ok != c.ok || !equalCommand(got, c.want) {
			t.Errorf("CommentCommand(%q) = %+v, %v; want %+v, %v", c.body, got, ok, c.want, c.ok)
		}
	}
}

// equalCommand compares two commands, their resources by value.
func equalCommand(a, b event.Command) bool {
	ra, rb := a.Resources, b.Resources
	a.Resources, b.Resources = nil, nil
	if (ra == nil) != (rb == nil) || ra != nil && *ra != *rb {
		return false
	}
	return a.Key == b.Key && a.Name == b.Name && a.Task == b.Task
}

// TestResourcesCommentSendsTheCommand: the owner's `/gordon
// set-resources` comment is the command, keyed by its comment: 👀, then
// the action. Refused, it is answered with the unanswered notice; a
// comment of anyone else is rejected.
func TestResourcesCommentSendsTheCommand(t *testing.T) {
	r := choicesRouter()
	sent := task(5, 136, nil, "claude-opus")
	st := route.State{Task: inBucket("To-Do", nil, "claude-opus")}
	d := r.Decide(comment(t, sent, 9, "<p>/gordon set-resources cores-8 default</p>", "eric"), st, replay.Ledger{})
	fd := family(t, d)
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := append([]action.Action{action.New(action.React, action.VikunjaComment(9), "eyes")},
		resourcesAction("gordon-comment-9", `{"cores":"cores-8","memory":""}`)...)
	if !slices.Equal(fd.Actions, want) {
		t.Errorf("actions %+v, want %+v", fd.Actions, want)
	}
	d = r.Decide(comment(t, sent, 9, "<p>/gordon set-resources cores-64 default</p>", "eric"), st, replay.Ledger{})
	fd = family(t, d)
	expectFamily(t, fd, run.TaskCommand, route.Reject, route.ReasonUnknownCores)
	wantKeys := []string{"react:vikunja/comment/9:eyes", "post-notice:vikunja/task/5:unanswered:9:" + route.ReasonUnknownCores}
	if got := keys(fd.Actions); !slices.Equal(got, wantKeys) {
		t.Errorf("refused: actions %v, want %v", got, wantKeys)
	}
	d = r.Decide(comment(t, sent, 9, "<p>/gordon set-resources cores-8 default</p>", "mallory"), st, replay.Ledger{})
	expect(t, d, route.Reject, route.ReasonNotOwner)
}
