package dispatch_test

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// taskSessionID is session.ID(taskID), computed independently (UUIDv5
// of "gordon/session/v1/task/1624" in Gordon's namespace).
const taskSessionID = "c4031bdb-7c1b-5f1b-9676-4fa336038511"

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
	b := dispatch.Builder{Routing: profile.Defaults(), Config: sessionConfig(t, run.VikunjaImplement)}
	rn, _ := preparedBy(t, b, taskUpdated(vikunjaTask(gordonID), "claude-opus"), run.VikunjaImplement)
	if !strings.HasSuffix(rn.Task.Spec.Prompt, "\nsession="+taskSessionID) {
		t.Fatalf("prompt %q", rn.Task.Spec.Prompt)
	}
}

func TestSessionIDIsUnsetForRunsOfNoTask(t *testing.T) {
	b := dispatch.Builder{Routing: profile.Defaults(), Config: sessionConfig(t, run.PRReview)}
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
