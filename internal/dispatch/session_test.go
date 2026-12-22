package dispatch_test

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// taskSessionID is session.ID(taskID), computed independently (UUIDv5
// of "gordon/session/v1/task/2051" in Gordon's namespace).
const taskSessionID = "87f09959-56be-5aea-a563-1cc58afb4f6f"

// sessionConfig is the fixture with each named family's prompt ending in
// its run's session id.
func sessionConfig(t *testing.T, families ...run.Family) dispatch.Config {
	t.Helper()
	cfg := fixture(t)
	for _, family := range families {
		f := cfg.Families[family]
		f.Prompt += "\nsession={{.session_id}}"
		cfg.Families[family] = f
	}
	return cfg
}

func TestTaskRunsGetTheTaskSessionID(t *testing.T) {
	b := dispatch.Builder{Routing: profiletest.Defaults(), Config: sessionConfig(t, run.TaskImplement)}
	rn, _ := preparedBy(t, b, taskUpdated(blockedTask(gordonID), "claude-opus"), run.TaskImplement)
	if !strings.HasSuffix(rn.Task.Spec.Prompt, "\nsession="+taskSessionID) {
		t.Fatalf("prompt %q", rn.Task.Spec.Prompt)
	}
}

func TestSessionIDIsUnsetForRunsOfNoTask(t *testing.T) {
	b := dispatch.Builder{Routing: profiletest.Defaults(), Config: sessionConfig(t, run.PRReview)}
	fd := decided(t, b, prOpened(), run.PRReview)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeTemplate {
		t.Fatalf("%s %s", fd.Outcome, fd.Reason)
	}
}

func TestPostMergeStepTaskGetsNoSessionID(t *testing.T) {
	b := dispatch.Builder{Routing: stepsRouting(), Config: stepsFixture(t, "{{.session_id}}")}
	fd := decided(t, b, stepsSample(), run.PostMergeSteps)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeTemplate {
		t.Fatalf("step Task naming session_id: %s %q", fd.Outcome, fd.Reason)
	}
}
