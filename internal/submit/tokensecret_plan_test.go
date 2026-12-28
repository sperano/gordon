package submit

import (
	"bytes"
	"log/slog"

	"context"
	"encoding/json"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

const planSecretTask = int64(5)

// secretLog records the Secrets applied.
type secretLog struct{ calls []applied }

func (s *secretLog) ApplySecret(_ context.Context, name string, data map[string][]byte) error {
	s.calls = append(s.calls, applied{name: name, data: data})
	return nil
}

// tokenReader is a Task reading task's MCP token Secret.
func tokenReader(task int64) *kelos.Task {
	env := json.RawMessage(`{"name":"GORDON_MCP_TOKEN","valueFrom":{"secretKeyRef":{"name":"` +
		dispatch.MCPTokenSecret(task) + `","key":"` + dispatch.MCPTokenSecretKey + `"}}}`)
	return &kelos.Task{Spec: kelos.Spec{Worker: &kelos.Worker{PodOverrides: &kelos.PodOverrides{Env: []json.RawMessage{env}}}}}
}

func planSubmit(family run.Family, request string) store.SubmitRun {
	return store.SubmitRun{Name: "grdn-5-gordon-plan-abcd1234", Family: family, TaskID: planSecretTask,
		Variant: "claude-opus", PlanRequest: request, Task: tokenReader(planSecretTask)}
}

func tokenExecutor() (*Executor, *secretLog) {
	s := &secretLog{}
	return &Executor{Secrets: s, MCPTokens: minter{}, Metrics: metrics.New(), Log: logging.New(&bytes.Buffer{}, slog.LevelDebug)}, s
}

// TestAPlanRunAppliesItsPlanningToken: the task's Secret holds the task's
// token and the run's planning token, nothing else.
func TestAPlanRunAppliesItsPlanningToken(t *testing.T) {
	e, s := tokenExecutor()
	if err := e.applyTokenSecrets(context.Background(), planSubmit(run.TaskPlan, "web-x")); err != nil {
		t.Fatal(err)
	}
	want := []applied{{name: dispatch.MCPTokenSecret(planSecretTask), data: map[string][]byte{
		dispatch.MCPTokenSecretKey:     []byte("tok-5"),
		dispatch.MCPPlanTokenSecretKey: []byte("plan-5-claude-opus-web-x"),
	}}}
	if !reflect.DeepEqual(s.calls, want) {
		t.Fatalf("applied %+v, want %+v", s.calls, want)
	}
}

// TestANonPlanRunAppliesOnlyTheTaskToken: no planning key for any other
// family.
func TestANonPlanRunAppliesOnlyTheTaskToken(t *testing.T) {
	e, s := tokenExecutor()
	if err := e.applyTokenSecrets(context.Background(), planSubmit(run.TaskImplement, "web-x")); err != nil {
		t.Fatal(err)
	}
	want := []applied{{name: dispatch.MCPTokenSecret(planSecretTask),
		data: map[string][]byte{dispatch.MCPTokenSecretKey: []byte("tok-5")}}}
	if !reflect.DeepEqual(s.calls, want) {
		t.Fatalf("applied %+v, want %+v", s.calls, want)
	}
}

// TestAPlanRunWithoutAPlanningRequestAppliesOnlyTheTaskToken: no request,
// no planning token.
func TestAPlanRunWithoutAPlanningRequestAppliesOnlyTheTaskToken(t *testing.T) {
	e, s := tokenExecutor()
	if err := e.applyTokenSecrets(context.Background(), planSubmit(run.TaskPlan, "")); err != nil {
		t.Fatal(err)
	}
	if len(s.calls) != 1 || len(s.calls[0].data) != 1 {
		t.Fatalf("applied %+v, want the task token alone", s.calls)
	}
}

// TestAPlanRunWhoseTokenCannotBeMintedFailsForGood: nothing is applied.
func TestAPlanRunWhoseTokenCannotBeMintedFailsForGood(t *testing.T) {
	e, s := tokenExecutor()
	err := e.applyTokenSecrets(context.Background(), planSubmit(run.TaskPlan, refusedPlanRequest))
	want := "grdn-5-gordon-plan-abcd1234: planning token: no planning token"
	if !outcome.IsPermanent(err) || err == nil || err.Error() != "permanent: "+want {
		t.Fatalf("error %v, want permanent %q", err, want)
	}
	if len(s.calls) != 0 {
		t.Fatalf("applied %+v, want none", s.calls)
	}
}
