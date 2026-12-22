package dispatch_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const (
	tokenEnvName    = "GORDON_MCP_TOKEN"
	ownTokenSecret  = "gordon-mcp-task-2051"
	otherTokenTask  = 9
	secretTemplated = "{{.mcp_token_secret}}"
)

// tokenSecretEnv is an env entry reading the token of the Secret name.
func tokenSecretEnv(name string) json.RawMessage {
	return json.RawMessage(`{"name":"` + tokenEnvName + `","valueFrom":{"secretKeyRef":{"name":"` + name +
		`","key":"` + dispatch.MCPTokenSecretKey + `"}}}`)
}

// secretConfig is the fixture with family's pod reading the token of the
// Secret name, in its env and in an init container's.
func secretConfig(t *testing.T, family run.Family, name string) dispatch.Config {
	t.Helper()
	cfg := fixture(t)
	f := cfg.Families[family]
	f.Pod.Env = append(f.Pod.Env, tokenSecretEnv(name))
	f.Pod.ExtraInitContainers = append(f.Pod.ExtraInitContainers,
		json.RawMessage(`{"name":"x-token","env":[`+string(tokenSecretEnv(name))+`]}`))
	cfg.Families[family] = f
	return cfg
}

func TestMCPTokenSecretName(t *testing.T) {
	if got := dispatch.MCPTokenSecret(taskID); got != ownTokenSecret {
		t.Fatalf("MCPTokenSecret(%d) = %q, want %q", taskID, got, ownTokenSecret)
	}
}

// TestTaskRunsReadTheirTokenFromItsSecret: the Task names its task's
// Secret and holds no token, and its profile need not list the Secret.
func TestTaskRunsReadTheirTokenFromItsSecret(t *testing.T) {
	var minted []int64
	b := dispatch.Builder{Routing: profiletest.Defaults(), Config: secretConfig(t, run.TaskImplement, secretTemplated),
		MCPTokens: minter{&minted}}
	rn, _ := preparedBy(t, b, taskUpdated(blockedTask(gordonID), "claude-opus"), run.TaskImplement)
	po := rn.Task.Spec.Worker.PodOverrides
	for where, env := range map[string][]json.RawMessage{"env": po.Env, "init env": initEnv(t, po, "x-token")} {
		e, ok := envEntry(env, tokenEnvName)
		want := map[string]any{"name": tokenEnvName, "valueFrom": map[string]any{
			"secretKeyRef": map[string]any{"name": ownTokenSecret, "key": dispatch.MCPTokenSecretKey}}}
		if !ok || !reflect.DeepEqual(e, want) {
			t.Fatalf("%s %s = %v, want %v", where, tokenEnvName, e, want)
		}
	}
	spec, err := json.Marshal(rn.Task)
	if err != nil {
		t.Fatal(err)
	}
	if token := (minter{&minted}).Mint(taskID); strings.Contains(string(spec), token) {
		t.Fatalf("the Task holds the token %s", token)
	}
	tasks, err := dispatch.MCPTokenSecretTasks(*rn.Task)
	if err != nil || !reflect.DeepEqual(tasks, []int64{taskID}) {
		t.Fatalf("MCPTokenSecretTasks = %v, %v; want [%d]", tasks, err, taskID)
	}
}

func TestMCPTokenSecretIsUnsetWithoutAMinter(t *testing.T) {
	b := dispatch.Builder{Routing: profiletest.Defaults(), Config: secretConfig(t, run.TaskImplement, secretTemplated)}
	fd := decided(t, b, taskUpdated(blockedTask(gordonID), "claude-opus"), run.TaskImplement)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeTemplate || len(fd.Runs) != 0 {
		t.Fatalf("%s %s with %d runs", fd.Outcome, fd.Reason, len(fd.Runs))
	}
}

func TestMCPTokenSecretIsUnsetForRunsOfNoTask(t *testing.T) {
	var minted []int64
	b := dispatch.Builder{Routing: profiletest.Defaults(), Config: secretConfig(t, run.PRReview, secretTemplated),
		MCPTokens: minter{&minted}}
	fd := decided(t, b, prOpened(), run.PRReview)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeTemplate || len(minted) != 0 {
		t.Fatalf("%s %s, minted %v", fd.Outcome, fd.Reason, minted)
	}
}

// TestAnotherTasksTokenSecretIsNotGranted: a Task reads its own task's
// token, never another's, and none at all without a minter.
func TestAnotherTasksTokenSecretIsNotGranted(t *testing.T) {
	var minted []int64
	other := dispatch.MCPTokenSecret(otherTokenTask)
	for name, b := range map[string]dispatch.Builder{
		"another task's": {Routing: profiletest.Defaults(), Config: secretConfig(t, run.TaskImplement, other),
			MCPTokens: minter{&minted}},
		"its own, without a minter": {Routing: profiletest.Defaults(),
			Config: secretConfig(t, run.TaskImplement, ownTokenSecret)},
	} {
		fd := decided(t, b, taskUpdated(blockedTask(gordonID), "claude-opus"), run.TaskImplement)
		if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeSecretNotGranted || len(fd.Runs) != 0 {
			t.Errorf("%s: %s %s with %d runs", name, fd.Outcome, fd.Reason, len(fd.Runs))
		}
	}
}

// TestMCPTokenSecretTasksReadsOnlyTokenSecrets: each task once, in order;
// a name that is not the prefix and a canonical positive Gordon id is no
// token Secret.
func TestMCPTokenSecretTasksReadsOnlyTokenSecrets(t *testing.T) {
	names := []string{dispatch.MCPTokenSecret(otherTokenTask), ownTokenSecret, ownTokenSecret, "claude-oauth",
		dispatch.MCPTokenSecretPrefix, dispatch.MCPTokenSecretPrefix + "0", dispatch.MCPTokenSecretPrefix + "07",
		dispatch.MCPTokenSecretPrefix + "-3", dispatch.MCPTokenSecretPrefix + "x", "x-" + ownTokenSecret}
	var env []json.RawMessage
	for _, name := range names {
		env = append(env, tokenSecretEnv(name))
	}
	task := kelos.Task{Spec: kelos.Spec{Worker: &kelos.Worker{PodOverrides: &kelos.PodOverrides{Env: env}}}}
	tasks, err := dispatch.MCPTokenSecretTasks(task)
	if want := []int64{otherTokenTask, taskID}; err != nil || !reflect.DeepEqual(tasks, want) {
		t.Fatalf("MCPTokenSecretTasks = %v, %v; want %v", tasks, err, want)
	}
	none, err := dispatch.MCPTokenSecretTasks(kelos.Task{Spec: kelos.Spec{Worker: &kelos.Worker{}}})
	if err != nil || len(none) != 0 {
		t.Fatalf("a Task without pod overrides: %v, %v", none, err)
	}
	bad := kelos.Task{Spec: kelos.Spec{Worker: &kelos.Worker{PodOverrides: &kelos.PodOverrides{
		Env: []json.RawMessage{json.RawMessage(`null`)}}}}}
	if _, err := dispatch.MCPTokenSecretTasks(bad); err == nil {
		t.Fatal("an env entry that is no object: no error")
	}
}
