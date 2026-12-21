package mcp

import (
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// testFreesAt is when the tests' limit refusals free room, an hour east
// of UTC: the refusal names it in UTC, 2026-12-20T15:04:05Z.
var testFreesAt = time.Date(2026, 12, 20, 16, 4, 5, 0, time.FixedZone("UTC+1", 3600))

// callAll calls each of calls (tool, arguments) on f, failing t on an
// error result.
func callAll(t *testing.T, f *fixture, calls [][2]string) {
	t.Helper()
	for _, c := range calls {
		if r := f.call(c[0], c[1]); r.IsError {
			t.Fatalf("%s %s: %+v", c[0], c[1], r)
		}
	}
}

// TestWriteBudgets: an ask token's writes (a task write, a filed task,
// an owner's command) count toward the ask budget; a task token's, the
// cluster triage's and a workstation agent's (its lifecycle command
// included) toward the run budget.
func TestWriteBudgets(t *testing.T) {
	writes := [][2]string{{ToolSetFlag, `{"flag":"local","value":true}`}, {ToolCreateTask, `{"title":"T"}`}}
	run, runCmds := withCreateTask(t, false)
	callAll(t, run, writes)
	if want := []store.AgentBudget{store.RunBudget, store.RunBudget}; !reflect.DeepEqual(runCmds.budgets, want) {
		t.Errorf("task token's budgets %v, want %v", runCmds.budgets, want)
	}

	registerOwnerTool(t)
	ask, askCmds := withCreateTask(t, false)
	ask.token = askAsToken(t)
	callAll(t, ask, append(writes, [2]string{testOwnerTool, `{"text":"n"}`}))
	if want := []store.AgentBudget{store.AskBudget, store.AskBudget, store.AskBudget}; !reflect.DeepEqual(askCmds.budgets, want) {
		t.Errorf("ask token's budgets %v, want %v", askCmds.budgets, want)
	}

	ws, wsCmds := workstationFixture(t)
	callAll(t, ws, [][2]string{{ToolSetFlag, `{"task_id":9,"flag":"local","value":true}`}, {ToolCompleteTask, `{"task_id":9}`}})
	if want := []store.AgentBudget{store.RunBudget, store.RunBudget}; !reflect.DeepEqual(wsCmds.budgets, want) {
		t.Errorf("workstation's budgets %v, want %v", wsCmds.budgets, want)
	}

	triage, triageCmds := triageFixture(t)
	callAll(t, triage, [][2]string{{ToolFileTriageTask, `{"project":"gordon","title":"T","fingerprint":"a/B/c/D"}`}})
	if want := []store.AgentBudget{store.RunBudget}; !reflect.DeepEqual(triageCmds.budgets, want) {
		t.Errorf("triage's budgets %v, want %v", triageCmds.budgets, want)
	}
}
