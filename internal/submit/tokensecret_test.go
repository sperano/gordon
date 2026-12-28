package submit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

const tokenPrefix = "tok-"

// minter mints "tok-<task>".
type minter struct{}

func (minter) Mint(task int64) string { return tokenPrefix + strconv.FormatInt(task, 10) }

// MintPlan mints "plan-<task>-<agent>-<request>", and fails for
// refusedPlanRequest.
func (minter) MintPlan(task int64, agent, request string) (string, error) {
	if request == refusedPlanRequest {
		return "", errors.New("no planning token")
	}
	return "plan-" + strconv.FormatInt(task, 10) + "-" + agent + "-" + request, nil
}

// refusedPlanRequest is the planning request minter refuses a token for.
const refusedPlanRequest = "refused-request"

// applied is one ApplySecret call, and how many Tasks existed by then.
type applied struct {
	name    string
	manager string
	data    map[string][]byte
	creates int
}

// secrets records the Secrets applied and fails each apply with err.
type secrets struct {
	env   *env
	err   error
	calls []applied
}

func (s *secrets) ApplySecret(_ context.Context, name, manager string, data map[string][]byte) error {
	s.calls = append(s.calls, applied{name, manager, data, len(s.env.kelos.Creates())})
	return s.err
}

// tokenEnv is newEnv whose implementation Tasks read their task's MCP
// token from its Secret, with an executor that applies it.
func tokenEnv(t *testing.T) (*env, *secrets) {
	t.Helper()
	e := newEnv(t, dispatch.Limits{})
	cfg := fixture(t)
	f := cfg.Families[run.TaskImplement]
	f.Pod.Env = append(f.Pod.Env, json.RawMessage(`{"name":"GORDON_MCP_TOKEN","valueFrom":{"secretKeyRef":{"name":"{{.mcp_token_secret}}","key":"`+
		dispatch.MCPTokenSecretKey+`"}}}`))
	cfg.Families[run.TaskImplement] = f
	e.proc.Tasks = dispatch.Preparer{Builder: dispatch.Builder{Routing: profiletest.Defaults(), Config: cfg, MCPTokens: minter{}}}
	s := &secrets{env: e}
	e.exec.Secrets, e.exec.MCPTokens = s, minter{}
	return e, s
}

// TestTheTokenSecretIsAppliedBeforeTheTask: the Task Gordon creates names
// the Secret and holds no token; the Secret, holding it, is there first.
func TestTheTokenSecretIsAppliedBeforeTheTask(t *testing.T) {
	e, s := tokenEnv(t)
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	if st, _, msg := e.action(t, name); st != store.ActionDone {
		t.Fatalf("submission %s (%s), want done", st, msg)
	}
	token := minter{}.Mint(implementID)
	want := []applied{{dispatch.MCPTokenSecret(implementID), kelos.SecretManager,
		map[string][]byte{dispatch.MCPTokenSecretKey: []byte(token)}, 0}}
	if !reflect.DeepEqual(s.calls, want) {
		t.Fatalf("applied %+v, want %+v", s.calls, want)
	}
	creates := e.kelos.Creates()
	if len(creates) != 1 {
		t.Fatalf("%d creates, want 1", len(creates))
	}
	sent, err := json.Marshal(creates[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sent), token) || !strings.Contains(string(sent), dispatch.MCPTokenSecret(implementID)) {
		t.Fatalf("the created Task must name the Secret and hold no token: %s", sent)
	}
}

// TestATaskReadingNoTokenSecretAppliesNone: the fixture's Tasks, as every
// Task before the Secret.
func TestATaskReadingNoTokenSecretAppliesNone(t *testing.T) {
	e := newEnv(t, dispatch.Limits{})
	s := &secrets{env: e}
	e.exec.Secrets, e.exec.MCPTokens = s, minter{}
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	if st, _, _ := e.action(t, name); st != store.ActionDone || len(s.calls) != 0 {
		t.Fatalf("state %s with %d applies, want done with none", st, len(s.calls))
	}
}

// TestARefusedTokenSecretFailsTheSubmission: RBAC or the admission policy
// refusing the Secret is final, and no Task is created to wait for it.
func TestARefusedTokenSecretFailsTheSubmission(t *testing.T) {
	e, s := tokenEnv(t)
	s.err = &kelos.Error{Op: "apply-secret", Status: http.StatusForbidden, Sent: true}
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	if st, _, msg := e.action(t, name); st != store.ActionFailed || e.submissions(ResultRefused) != 1 ||
		len(e.kelos.Creates()) != 0 {
		t.Fatalf("state %s (%s) with %d creates, want failed with none", st, msg, len(e.kelos.Creates()))
	}
}

// TestAFailedTokenSecretIsRetried: the next attempt applies it again and
// creates the Task.
func TestAFailedTokenSecretIsRetried(t *testing.T) {
	e, s := tokenEnv(t)
	s.err = errors.New("api server away")
	name := e.implement(t, implementID, "claude-opus")
	e.perform(t)
	if st, attempts, _ := e.action(t, name); st != store.ActionPending || attempts != 1 ||
		e.submissions(ResultError) != 1 || len(e.kelos.Creates()) != 0 {
		t.Fatalf("after a failed apply: %s, %d attempts, %d creates", st, attempts, len(e.kelos.Creates()))
	}
	s.err = nil
	e.due(t)
	e.perform(t)
	if st, _, _ := e.action(t, name); st != store.ActionDone || len(s.calls) != 2 || len(e.kelos.Creates()) != 1 {
		t.Fatalf("state %s after %d applies and %d creates; want done on the second", st, len(s.calls), len(e.kelos.Creates()))
	}
}

// TestAWorkerThatCannotApplyTokenSecretsSubmitsNoTaskReadingOne: without
// the MCP key or a Secret client the pod would wait for a Secret forever.
func TestAWorkerThatCannotApplyTokenSecretsSubmitsNoTaskReadingOne(t *testing.T) {
	for what, strip := range map[string]func(*Executor){
		"no minter":        func(x *Executor) { x.MCPTokens = nil },
		"no secret client": func(x *Executor) { x.Secrets = nil },
	} {
		e, _ := tokenEnv(t)
		strip(e.exec)
		name := e.implement(t, implementID, "claude-opus")
		e.perform(t)
		want := "permanent: " + name + ": " + ErrNoTokenSecrets.Error()
		if st, _, msg := e.action(t, name); st != store.ActionFailed || msg != want || len(e.kelos.Creates()) != 0 {
			t.Errorf("%s: state %s (%s) with %d creates; want failed (%s) with none", what, st, msg,
				len(e.kelos.Creates()), want)
		}
	}
}
