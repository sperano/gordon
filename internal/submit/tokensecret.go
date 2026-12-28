package submit

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// SecretAPI is the part of the Kubernetes client the executor applies
// Secrets with.
type SecretAPI interface {
	ApplySecret(ctx context.Context, name string, data map[string][]byte) error
}

// ErrNoTokenSecrets is a Task reading an MCP token Secret submitted by an
// executor that cannot apply one (no MCP key, or no Secret client).
var ErrNoTokenSecrets = errors.New("the Task reads an MCP token Secret, which this worker cannot apply")

// applyTokenSecrets applies the MCP token Secret of every task whose
// Secret the run's Task reads (dispatch.MCPTokenSecretTasks: its own
// task's, the only one the builder grants; a plan run's with its planning
// token too, tokenSecretData), before the Task is created:
// the pod reads the token through a secretKeyRef, and the token is in no
// Task or pod spec. Every submission applies it again, so a Secret written
// before the key was rotated holds the new key's token by the next run.
// A refused apply (RBAC, the admission policy) fails the submission for
// good, as a refused Task does; any other failure is retried.
func (e *Executor) applyTokenSecrets(ctx context.Context, r store.SubmitRun) error {
	tasks, err := dispatch.MCPTokenSecretTasks(*r.Task)
	if err != nil {
		return outcome.Permanent(fmt.Errorf("%s: %w", r.Name, err))
	}
	if len(tasks) == 0 {
		return nil
	}
	if e.Secrets == nil || e.MCPTokens == nil {
		return outcome.Permanent(fmt.Errorf("%s: %w", r.Name, ErrNoTokenSecrets))
	}
	for _, task := range tasks {
		name := dispatch.MCPTokenSecret(task)
		data, err := e.tokenSecretData(r, task)
		if err != nil {
			return outcome.Permanent(fmt.Errorf("%s: %w", r.Name, err))
		}
		switch err := e.Secrets.ApplySecret(ctx, name, data); {
		case kelos.IsRefused(err):
			e.count(ResultRefused)
			return outcome.Permanent(err)
		case err != nil:
			e.count(ResultError)
			return err
		}
		e.Log.Info("mcp token secret applied", "task", r.Name, "secret", name)
	}
	return nil
}

// tokenSecretData is what the MCP token Secret of task holds for run r:
// the task's token under dispatch.MCPTokenSecretKey and, for r a plan
// run of task, its planning token under dispatch.MCPPlanTokenSecretKey.
// Every apply writes the task's token too, so the plan run's apply never
// takes it from the task's other runs.
func (e *Executor) tokenSecretData(r store.SubmitRun, task int64) (map[string][]byte, error) {
	data := map[string][]byte{dispatch.MCPTokenSecretKey: []byte(e.MCPTokens.Mint(task))}
	if r.Family != run.TaskPlan || r.TaskID != task || r.PlanRequest == "" {
		return data, nil
	}
	token, err := e.MCPTokens.MintPlan(task, r.Variant, r.PlanRequest)
	if err != nil {
		return nil, fmt.Errorf("planning token: %w", err)
	}
	data[dispatch.MCPPlanTokenSecretKey] = []byte(token)
	return data, nil
}
