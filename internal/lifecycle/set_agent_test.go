package lifecycle

import (
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// setAgentFake has task 5, imported from Vikunja, with the agent
// claude-opus.
func setAgentFake(t *testing.T) *fake {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Assignees: []User{{Username: "claude-opus"}}})
	return f
}

// TestSetAgent: the row's agent is written under the task's lock, keyed
// by the action's target and key, and once done the action is recovered
// as applied and writes nothing again.
func TestSetAgent(t *testing.T) {
	f := setAgentFake(t)
	ex := executor(f, nil)
	a := action.New(action.SetAgent, action.VikunjaTask(5), "gpt-sol")
	a.Key += ":cmd-1"
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := f.g.get(5).row.Agent; got != "gpt-sol" {
		t.Errorf("row agent %q, want gpt-sol", got)
	}
	if f.g.target != "vikunja/task/5" || f.g.key != "set-agent:vikunja/task/5:gpt-sol:cmd-1" {
		t.Errorf("locked %q for %q, want vikunja/task/5 for the action's key", f.g.target, f.g.key)
	}
	wantWrites := []string{"agent 5 gpt-sol"}
	if !slices.Equal(f.g.writes, wantWrites) {
		t.Errorf("writes %v, want %v", f.g.writes, wantWrites)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || !slices.Equal(f.g.writes, wantWrites) {
		t.Errorf("Execute again = %v, writes %v, want none added", err, f.g.writes)
	}
}

// TestSetAgentFailsPermanently: on a target that is no task, a task key
// naming no task, or without the task rows, the action fails for good
// and the task keeps its agent.
func TestSetAgentFailsPermanently(t *testing.T) {
	f := setAgentFake(t)
	ex := executor(f, nil)
	project := action.New(action.SetAgent, action.VikunjaProject(3), "gpt-sol")
	if applied, err := ex.Recover(ctx, project); !worker.IsPermanent(err) || applied {
		t.Errorf("Recover on a project = %v, %v; want permanent, not applied", applied, err)
	}
	if err := ex.Execute(ctx, project); !worker.IsPermanent(err) {
		t.Errorf("Execute on a project: %v, want permanent", err)
	}
	missing := action.New(action.SetAgent, action.VikunjaTask(404), "gpt-sol")
	if err := ex.Execute(ctx, missing); !worker.IsPermanent(err) || !errors.Is(err, store.ErrNoTask) {
		t.Errorf("Execute on no task: %v, want permanent ErrNoTask", err)
	}
	ex.TaskAgents = nil
	a := action.New(action.SetAgent, action.VikunjaTask(5), "gpt-sol")
	if err := ex.Execute(ctx, a); !worker.IsPermanent(err) || !errors.Is(err, errNoTaskAgents) {
		t.Errorf("no task rows: %v, want permanent %v", err, errNoTaskAgents)
	}
	if len(f.g.writes) != 0 || f.g.get(5).row.Agent != "claude-opus" {
		t.Errorf("writes %v, agent %q; want none, claude-opus kept", f.g.writes, f.g.get(5).row.Agent)
	}
}

// TestSetAgentSuperseded: a set-agent a later one of the task
// supersedes succeeds without touching the row, so the earlier command
// never overwrites the later one.
func TestSetAgentSuperseded(t *testing.T) {
	f := setAgentFake(t)
	f.g.superseded = true
	ex := executor(f, nil)
	if err := ex.Execute(ctx, action.New(action.SetAgent, action.VikunjaTask(5), "gpt-sol")); err != nil {
		t.Fatalf("Execute = %v, want nil", err)
	}
	if len(f.g.writes) != 0 || f.g.get(5).row.Agent != "claude-opus" {
		t.Errorf("writes %v, agent %q; want none, claude-opus kept", f.g.writes, f.g.get(5).row.Agent)
	}
}
