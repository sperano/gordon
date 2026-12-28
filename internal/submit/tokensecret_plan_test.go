package submit

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

const planSecretTask = int64(5)

// secretLog records the Secrets applied and keeps what each holds as a
// forced server-side apply does: an apply replaces every key its field
// manager applied before, and leaves the keys of other managers.
type secretLog struct {
	calls []applied
	owned map[string]map[string]map[string][]byte // Secret, manager, its keys
}

func (s *secretLog) ApplySecret(_ context.Context, name, manager string, data map[string][]byte) error {
	s.calls = append(s.calls, applied{name: name, manager: manager, data: data})
	if s.owned == nil {
		s.owned = map[string]map[string]map[string][]byte{}
	}
	if s.owned[name] == nil {
		s.owned[name] = map[string]map[string][]byte{}
	}
	s.owned[name][manager] = maps.Clone(data)
	return nil
}

// held is what Secret name holds, every manager's keys together.
func (s *secretLog) held(name string) map[string][]byte {
	out := map[string][]byte{}
	for _, keys := range s.owned[name] {
		maps.Copy(out, keys)
	}
	return out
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

// TestAPlanRunAppliesItsPlanningToken: the task's token as Gordon's
// field manager, then the run's planning token as the planning manager.
func TestAPlanRunAppliesItsPlanningToken(t *testing.T) {
	e, s := tokenExecutor()
	if err := e.applyTokenSecrets(context.Background(), planSubmit(run.TaskPlan, "web-x")); err != nil {
		t.Fatal(err)
	}
	secret := dispatch.MCPTokenSecret(planSecretTask)
	want := []applied{
		{name: secret, manager: kelos.SecretManager,
			data: map[string][]byte{dispatch.MCPTokenSecretKey: []byte("tok-5")}},
		{name: secret, manager: kelos.PlanSecretManager,
			data: map[string][]byte{dispatch.MCPPlanTokenSecretKey: []byte("plan-5-claude-opus-web-x")}},
	}
	if !reflect.DeepEqual(s.calls, want) {
		t.Fatalf("applied %+v, want %+v", s.calls, want)
	}
}

// TestAnotherRunKeepsALivePlanRunsPlanningToken: the task's next run,
// applying its token alone, leaves the plan run's planning token in the
// Secret, which the plan run's pod may not have read yet.
func TestAnotherRunKeepsALivePlanRunsPlanningToken(t *testing.T) {
	e, s := tokenExecutor()
	ctx := context.Background()
	if err := e.applyTokenSecrets(ctx, planSubmit(run.TaskPlan, "web-x")); err != nil {
		t.Fatal(err)
	}
	if err := e.applyTokenSecrets(ctx, planSubmit(run.TaskImplement, "")); err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{
		dispatch.MCPTokenSecretKey:     []byte("tok-5"),
		dispatch.MCPPlanTokenSecretKey: []byte("plan-5-claude-opus-web-x"),
	}
	if got := s.held(dispatch.MCPTokenSecret(planSecretTask)); !reflect.DeepEqual(got, want) {
		t.Fatalf("the Secret holds %q, want %q", got, want)
	}
}

// TestANonPlanRunAppliesOnlyTheTaskToken: no planning key for any other
// family.
func TestANonPlanRunAppliesOnlyTheTaskToken(t *testing.T) {
	e, s := tokenExecutor()
	if err := e.applyTokenSecrets(context.Background(), planSubmit(run.TaskImplement, "web-x")); err != nil {
		t.Fatal(err)
	}
	want := []applied{{name: dispatch.MCPTokenSecret(planSecretTask), manager: kelos.SecretManager,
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
	want := []applied{{name: dispatch.MCPTokenSecret(planSecretTask), manager: kelos.SecretManager,
		data: map[string][]byte{dispatch.MCPTokenSecretKey: []byte("tok-5")}}}
	if !reflect.DeepEqual(s.calls, want) {
		t.Fatalf("applied %+v, want the task token alone %+v", s.calls, want)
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
