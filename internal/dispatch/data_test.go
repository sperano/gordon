package dispatch_test

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// minter mints "tok-<task>" and records the tasks it minted for.
type minter struct{ tasks *[]int64 }

func (m minter) Mint(task int64) string {
	*m.tasks = append(*m.tasks, task)
	return "tok-" + strconv.FormatInt(task, 10)
}

// MintPlan mints "plan-<task>-<agent>-<request>", and fails for the
// request errPlanRequest names.
func (m minter) MintPlan(task int64, agent, request string) (string, error) {
	if request == errPlanRequest {
		return "", errors.New("no planning token")
	}
	return "plan-" + strconv.FormatInt(task, 10) + "-" + agent + "-" + request, nil
}

// errPlanRequest is the planning request minter refuses a token for.
const errPlanRequest = "refused-request"

// tokenConfig is the fixture with each named family's prompt ending in
// its run's MCP token.
func tokenConfig(t *testing.T, families ...run.Family) dispatch.Config {
	t.Helper()
	cfg := fixture(t)
	for _, family := range families {
		f := cfg.Families[family]
		f.Prompt += "\nmcp-token={{.mcp_token}}"
		cfg.Families[family] = f
	}
	return cfg
}

func TestTaskRunsGetTheirMCPToken(t *testing.T) {
	var minted []int64
	b := dispatch.Builder{Routing: profiletest.Defaults(), Config: tokenConfig(t, run.TaskImplement),
		MCPTokens: minter{&minted}}
	rn, _ := preparedBy(t, b, taskUpdated(blockedTask(gordonID), "claude-opus"), run.TaskImplement)
	if !strings.HasSuffix(rn.Task.Spec.Prompt, "\nmcp-token=tok-2051") || len(minted) != 1 || minted[0] != taskID {
		t.Fatalf("prompt %q, minted %v", rn.Task.Spec.Prompt, minted)
	}
}

func TestMCPTokenIsUnsetWithoutAMinter(t *testing.T) {
	b := dispatch.Builder{Routing: profiletest.Defaults(), Config: tokenConfig(t, run.TaskImplement)}
	fd := decided(t, b, taskUpdated(blockedTask(gordonID), "claude-opus"), run.TaskImplement)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeTemplate || len(fd.Runs) != 0 {
		t.Fatalf("%s %s with %d runs", fd.Outcome, fd.Reason, len(fd.Runs))
	}
}

func TestMCPTokenIsUnsetForRunsOfNoTask(t *testing.T) {
	var minted []int64
	b := dispatch.Builder{Routing: profiletest.Defaults(), Config: tokenConfig(t, run.PRReview), MCPTokens: minter{&minted}}
	fd := decided(t, b, prOpened(), run.PRReview)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeTemplate || len(minted) != 0 {
		t.Fatalf("%s %s, minted %v", fd.Outcome, fd.Reason, minted)
	}
}

// TestMCPTokenIsUnsetForPRFollowUps: a pull request follow-up on an
// agent's branch (kelos/task-2051) is no run of the task (its
// identity carries no task id), so it gets no MCP token: it cannot call
// the agent tools, nor take a task run's derived request id.
func TestMCPTokenIsUnsetForPRFollowUps(t *testing.T) {
	var minted []int64
	b := dispatch.Builder{Routing: profiletest.Defaults(), Config: tokenConfig(t, run.PRFollowUp),
		MCPTokens: minter{&minted}}
	fd := decided(t, b, prComment(), run.PRFollowUp)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeTemplate || len(minted) != 0 {
		t.Fatalf("%s %s, minted %v", fd.Outcome, fd.Reason, minted)
	}
}

// TestMCPTokenChangesNoGolden: a minter adds a variable, not a byte of a
// Task whose templates do not name it.
func TestMCPTokenChangesNoGolden(t *testing.T) {
	var minted []int64
	s := taskUpdated(blockedTask(gordonID), "claude-opus")
	with, _ := preparedBy(t, dispatch.Builder{Routing: profiletest.Defaults(), Config: fixture(t), MCPTokens: minter{&minted}},
		s, run.TaskImplement)
	without, _ := prepared(t, fixture(t), s, run.TaskImplement)
	if !reflect.DeepEqual(with.Task, without.Task) || len(minted) != 1 {
		t.Fatalf("Tasks differ or minted %v", minted)
	}
}
