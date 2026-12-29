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
// Secrets with: kelos.Client.ApplySecret, data being what manager owns.
type SecretAPI interface {
	ApplySecret(ctx context.Context, name, manager string, data map[string][]byte) error
}

// ErrNoTokenSecrets is a Task reading an MCP token Secret submitted by an
// executor that cannot apply one (no MCP key, or no Secret client).
var ErrNoTokenSecrets = errors.New("the Task reads an MCP token Secret, which this worker cannot apply")

// applyTokenSecrets applies the MCP token Secret of every task whose
// Secret the run's Task reads (dispatch.MCPTokenSecretTasks: its own
// task's, the only one the builder grants; a plan run's with its planning
// token too, tokenSecretParts), before the Task is created:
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
		parts, err := e.tokenSecretParts(r, task)
		if err != nil {
			return outcome.Permanent(fmt.Errorf("%s: %w", r.Name, err))
		}
		for _, p := range parts {
			if err := e.applySecretPart(ctx, r, dispatch.MCPTokenSecret(task), p); err != nil {
				return err
			}
		}
	}
	return nil
}

// applySecretPart applies one field manager's keys of Secret name for run
// r: a refused apply fails for good, any other failure is retried.
func (e *Executor) applySecretPart(ctx context.Context, r store.SubmitRun, name string, p secretPart) error {
	switch err := e.Secrets.ApplySecret(ctx, name, p.manager, p.data); {
	case kelos.IsRefused(err):
		e.count(ResultRefused)
		return outcome.Permanent(err)
	case err != nil:
		e.count(ResultError)
		return err
	}
	e.Log.Info("mcp token secret applied", "task", r.Name, "secret", name, "manager", p.manager)
	return nil
}

// secretPart is the keys of a Secret one field manager applies.
type secretPart struct {
	manager string
	data    map[string][]byte
}

// tokenSecretParts is what run r applies to the MCP token Secret of task:
// the task's token under dispatch.MCPTokenSecretKey, as
// kelos.SecretManager, and, for r a plan run of task, its planning token
// under dispatch.MCPPlanTokenSecretKey, as kelos.PlanSecretManager. The
// two keys have their own managers because a forced apply drops the keys
// its manager applied before and omits now: the task's next run, which
// applies the task token alone, leaves a live plan run's planning token
// in place, and the plan run's apply never takes the task token from the
// task's other runs.
func (e *Executor) tokenSecretParts(r store.SubmitRun, task int64) ([]secretPart, error) {
	parts := []secretPart{{kelos.SecretManager,
		map[string][]byte{dispatch.MCPTokenSecretKey: []byte(e.MCPTokens.Mint(task))}}}
	if r.Family != run.TaskPlan || r.TaskID != task || r.PlanRequest == "" {
		return parts, nil
	}
	token, err := e.MCPTokens.MintPlan(task, r.Variant, r.PlanRequest)
	if err != nil {
		return nil, fmt.Errorf("planning token: %w", err)
	}
	return append(parts, secretPart{kelos.PlanSecretManager,
		map[string][]byte{dispatch.MCPPlanTokenSecretKey: []byte(token)}}), nil
}
