package lifecycle

import (
	"context"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// taskAgents are the task rows' agents by Vikunja id; a task missing
// from it has no row.
type taskAgents map[int64]string

func (a taskAgents) TaskAgent(_ context.Context, id int64) (string, error) {
	agent, ok := a[id]
	if !ok {
		return "", store.ErrNoTaskRow
	}
	return agent, nil
}

// WithSetAgent runs swap and then writes the row, as the store does
// under the lock; a task without a row is only swapped.
func (a taskAgents) WithSetAgent(ctx context.Context, _, _ string, id int64, agent string,
	swap func(context.Context) error) (bool, error) {
	if err := swap(ctx); err != nil {
		return false, err
	}
	if _, ok := a[id]; ok {
		a[id] = agent
	}
	return false, nil
}

// setAgentFake is the board with gpt-sol a project user too, and task 5
// assigned to the owner and claude-opus.
func setAgentFake(t *testing.T) *fakeVikunja {
	f := newFake(t)
	f.board()
	f.users[3] = append(f.users[3], User{ID: 9, Username: "gpt-sol"})
	f.put(Task{ID: 5, ProjectID: 3, Assignees: []User{{ID: 8, Username: "eric"}, {ID: 7, Username: "claude-opus"}}})
	return f
}

func usernames(t Task) []string {
	var out []string
	for _, u := range t.Assignees {
		out = append(out, u.Username)
	}
	return out
}

// TestSetAgent: the other agent is unassigned, the new one assigned and
// the row written; the owner stays assigned, and once done the action
// is recovered as applied and writes nothing again.
func TestSetAgent(t *testing.T) {
	f := setAgentFake(t)
	ex := executor(f, nil)
	rows := taskAgents{5: "claude-opus"}
	ex.TaskAgents = rows
	a := action.New(action.SetAgent, action.VikunjaTask(5), "gpt-sol")
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := usernames(f.get(5)); !slices.Equal(got, []string{"eric", "gpt-sol"}) {
		t.Errorf("assignees %v, want [eric gpt-sol]", got)
	}
	if rows[5] != "gpt-sol" {
		t.Errorf("row agent %q, want gpt-sol", rows[5])
	}
	wantWrites := []string{"DELETE /tasks/5/assignees/7", "PUT /tasks/5/assignees"}
	if !slices.Equal(f.writes, wantWrites) {
		t.Errorf("writes %v, want %v", f.writes, wantWrites)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(f.writes) != len(wantWrites) {
		t.Errorf("Execute again = %v, writes %v, want none added", err, f.writes)
	}
}

// TestSetAgentRowOnly: a task Vikunja already assigns to the agent but
// whose row still names the old one (a write interrupted between the
// two) is not applied; executing it writes only the row.
func TestSetAgentRowOnly(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3, Assignees: []User{{ID: 7, Username: "claude-opus"}}})
	ex := executor(f, nil)
	rows := taskAgents{5: "gpt-sol"}
	ex.TaskAgents = rows
	a := action.New(action.SetAgent, action.VikunjaTask(5), "claude-opus")
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || rows[5] != "claude-opus" || len(f.writes) != 0 {
		t.Errorf("Execute = %v, row %q, writes %v; want the row only", err, rows[5], f.writes)
	}
}

// TestSetAgentWithoutRow: a task without a row yet is reassigned in
// Vikunja, which the task sync reads its row's agent from, and is then
// applied.
func TestSetAgentWithoutRow(t *testing.T) {
	f := setAgentFake(t)
	ex := executor(f, nil)
	ex.TaskAgents = taskAgents{}
	a := action.New(action.SetAgent, action.VikunjaTask(5), "gpt-sol")
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatalf("Execute = %v, want nil", err)
	}
	if got := usernames(f.get(5)); !slices.Equal(got, []string{"eric", "gpt-sol"}) {
		t.Errorf("assignees %v, want [eric gpt-sol]", got)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Errorf("Recover = %v, %v, want applied", applied, err)
	}
}

// TestSetAgentFailsPermanently: on a target that is no task, without
// the task rows, or for an agent that is no user of the task's project,
// the action fails for good and the task keeps its agent.
func TestSetAgentFailsPermanently(t *testing.T) {
	f := setAgentFake(t)
	ex := executor(f, nil)
	project := action.New(action.SetAgent, action.VikunjaProject(3), "gpt-sol")
	if applied, err := ex.Recover(ctx, project); !worker.IsPermanent(err) || applied {
		t.Errorf("Recover on a project = %v, %v; want permanent, not applied", applied, err)
	}
	ex.TaskAgents = taskAgents{5: "claude-opus"}
	if err := ex.Execute(ctx, project); !worker.IsPermanent(err) || len(f.writes) != 0 {
		t.Errorf("Execute on a project: %v, writes %v; want permanent, none", err, f.writes)
	}
	ex.TaskAgents = nil
	a := action.New(action.SetAgent, action.VikunjaTask(5), "gpt-sol")
	if err := ex.Execute(ctx, a); !worker.IsPermanent(err) || len(f.writes) != 0 {
		t.Errorf("no task rows: %v, writes %v; want permanent, none", err, f.writes)
	}
	ex.TaskAgents = taskAgents{5: "claude-opus"}
	f.users[3] = f.users[3][:2]
	if err := ex.Execute(ctx, a); !worker.IsPermanent(err) || len(f.writes) != 0 {
		t.Errorf("agent no project user: %v, writes %v; want permanent, none", err, f.writes)
	}
	if got := usernames(f.get(5)); !slices.Equal(got, []string{"eric", "claude-opus"}) {
		t.Errorf("assignees %v, want [eric claude-opus] kept", got)
	}
}

// TestSetAgentAlreadyAssigned: a task assigned to both the action's
// agent and another one loses the other only; nothing is assigned.
func TestSetAgentAlreadyAssigned(t *testing.T) {
	f := setAgentFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Assignees: []User{{ID: 7, Username: "claude-opus"}, {ID: 9, Username: "gpt-sol"}}})
	ex := executor(f, nil)
	rows := taskAgents{5: "claude-opus"}
	ex.TaskAgents = rows
	if err := ex.Execute(ctx, action.New(action.SetAgent, action.VikunjaTask(5), "gpt-sol")); err != nil {
		t.Fatal(err)
	}
	if want := []string{"DELETE /tasks/5/assignees/7"}; !slices.Equal(f.writes, want) {
		t.Errorf("writes %v, want %v", f.writes, want)
	}
	if got := usernames(f.get(5)); !slices.Equal(got, []string{"gpt-sol"}) {
		t.Errorf("assignees %v, want [gpt-sol]", got)
	}
	if rows[5] != "gpt-sol" {
		t.Errorf("row agent %q, want gpt-sol", rows[5])
	}
}

// lockedAgents are taskAgents behind a lock that records the target
// and key it was taken for, and either reports the action superseded or
// assigns gpt-sol to task 5 (another set-agent winning the race) before
// running swap.
type lockedAgents struct {
	taskAgents
	f           *fakeVikunja
	superseded  bool
	target, key string
}

func (l *lockedAgents) WithSetAgent(ctx context.Context, target, key string, id int64, agent string,
	swap func(context.Context) error) (bool, error) {
	l.target, l.key = target, key
	if l.superseded {
		return true, nil
	}
	l.f.put(Task{ID: 5, ProjectID: 3, Assignees: []User{{ID: 8, Username: "eric"}, {ID: 9, Username: "gpt-sol"}}})
	return l.taskAgents.WithSetAgent(ctx, target, key, id, agent, swap)
}

// TestSetAgentReadsUnderTheLock: set-agent holds the task's lock, keyed
// by its target and its own action key, and reads the assignees inside
// it, so the agent another set-agent assigned meanwhile is unassigned
// and the task keeps one agent.
func TestSetAgentReadsUnderTheLock(t *testing.T) {
	f := setAgentFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Assignees: []User{{ID: 8, Username: "eric"}}})
	ex := executor(f, nil)
	rows := &lockedAgents{taskAgents: taskAgents{5: ""}, f: f}
	ex.TaskAgents = rows
	a := action.New(action.SetAgent, action.VikunjaTask(5), "claude-opus")
	a.Key += ":cmd-1"
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if rows.target != "vikunja/task/5" || rows.key != "set-agent:vikunja/task/5:claude-opus:cmd-1" {
		t.Errorf("locked %q for %q, want vikunja/task/5 for the action's key", rows.target, rows.key)
	}
	if want := []string{"DELETE /tasks/5/assignees/9", "PUT /tasks/5/assignees"}; !slices.Equal(f.writes, want) {
		t.Errorf("writes %v, want %v", f.writes, want)
	}
	if got := usernames(f.get(5)); !slices.Equal(got, []string{"eric", "claude-opus"}) {
		t.Errorf("assignees %v, want [eric claude-opus]", got)
	}
	if rows.taskAgents[5] != "claude-opus" {
		t.Errorf("row agent %q, want claude-opus", rows.taskAgents[5])
	}
}

// TestSetAgentSuperseded: a set-agent a later one of the task
// supersedes succeeds without touching Vikunja or the row, so the
// earlier command never overwrites the later one.
func TestSetAgentSuperseded(t *testing.T) {
	f := setAgentFake(t)
	ex := executor(f, nil)
	rows := &lockedAgents{taskAgents: taskAgents{5: "claude-opus"}, f: f, superseded: true}
	ex.TaskAgents = rows
	if err := ex.Execute(ctx, action.New(action.SetAgent, action.VikunjaTask(5), "gpt-sol")); err != nil {
		t.Fatalf("Execute = %v, want nil", err)
	}
	if len(f.writes) != 0 || rows.taskAgents[5] != "claude-opus" {
		t.Errorf("writes %v, row %q; want none, claude-opus kept", f.writes, rows.taskAgents[5])
	}
	if got := usernames(f.get(5)); !slices.Equal(got, []string{"eric", "claude-opus"}) {
		t.Errorf("assignees %v, want [eric claude-opus] kept", got)
	}
}
