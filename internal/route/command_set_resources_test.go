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
	return []action.Action{{Key: "set-resources:task/5:" + key, Kind: action.SetResources,
		Target: "task/5", Detail: detail}}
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
				route.State{Task: openTask(nil, "claude-opus")}, c.led)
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
		{"unknown cores", choicesRouter(), setResources("cores-64", "8Gi"), openTask(nil), replay.Ledger{},
			route.Reject, route.ReasonUnknownCores},
		{"unknown memory", choicesRouter(), setResources("cores-2", "1Ti"), openTask(nil), replay.Ledger{},
			route.Reject, route.ReasonUnknownMemory},
		{"no choices configured", router(), setResources("cores-2", ""), openTask(nil), replay.Ledger{},
			route.Reject, route.ReasonUnknownCores},
		{"a cores name as memory", choicesRouter(), setResources("", "cores-2"), openTask(nil), replay.Ledger{},
			route.Reject, route.ReasonUnknownMemory},
		{"done", choicesRouter(), setResources("cores-2", "8Gi"), done, replay.Ledger{}, route.Ignore, route.ReasonTaskDone},
		{"archived", choicesRouter(), setResources("cores-2", "8Gi"), openTask(nil), archived("backlog"),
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
