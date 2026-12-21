package dispatch

import (
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/kelos"
)

// A task's MCP token Secret, in the Tasks' namespace: named
// MCPTokenSecretPrefix followed by the Gordon id, the token under
// MCPTokenSecretKey. A template reads the token through a secretKeyRef on
// it (the mcp_token_secret variable), so the token is in no Task or pod
// spec; the submitter applies it before it creates the run's Task. The
// deployment grants both under these names (Hollingsworth's helm/gordon
// worker.mcp.tokenSecretPrefix and helm/kelos
// executionProfiles.taskTokenSecretPrefix).
const (
	MCPTokenSecretPrefix = "gordon-mcp-task-"
	MCPTokenSecretKey    = "token"
)

// MCPTokenSecret is the name of the MCP token Secret of task.
func MCPTokenSecret(task int64) string {
	return MCPTokenSecretPrefix + strconv.FormatInt(task, 10)
}

// mcpTokenSecretTask is the task whose token Secret name is, when it is
// one: the prefix and a positive Gordon id in its canonical form.
func mcpTokenSecretTask(name string) (int64, bool) {
	key, ok := strings.CutPrefix(name, MCPTokenSecretPrefix)
	if !ok {
		return 0, false
	}
	task, err := strconv.ParseInt(key, 10, 64)
	return task, err == nil && task > 0 && MCPTokenSecret(task) == name
}

// MCPTokenSecretTasks lists, once each and in ascending order, the tasks
// whose MCP token Secret t references.
func MCPTokenSecretTasks(t kelos.Task) ([]int64, error) {
	referenced, err := referencedSecrets(t)
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, name := range referenced {
		if task, ok := mcpTokenSecretTask(name); ok && !slices.Contains(out, task) {
			out = append(out, task)
		}
	}
	slices.Sort(out)
	return out, nil
}
