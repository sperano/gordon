package graph

import (
	"context"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/event"
)

// setModes are the schema's modes setMode takes, in the order a refusal
// names them.
var setModes = []TaskMode{TaskModeDo, TaskModeOps}

// opsTargetEnum is a stored ops target's enum, nil for none.
func opsTargetEnum(stored string) *OpsTarget {
	if stored == "" {
		return nil
	}
	t := OpsTarget(strings.ToUpper(stored))
	return &t
}

// opsTargetName is an ops target enum's stored name, "" for nil.
func opsTargetName(t *OpsTarget) string {
	if t == nil {
		return ""
	}
	return strings.ToLower(string(*t))
}

// opsTargetsOf are the targets covering project, as the schema's enums;
// empty for a project no target covers.
func (r *Resolver) opsTargetsOf(project string) []OpsTarget {
	out := []OpsTarget{}
	for _, t := range r.Routing.OpsTargetsOf(project) {
		out = append(out, *opsTargetEnum(string(t)))
	}
	return out
}

// taskOpsTargets are the targets setMode takes for a task of project:
// none in a project the configuration does not name (the worker decides
// no command on its tasks).
func (r *Resolver) taskOpsTargets(project string) []OpsTarget {
	if _, ok := r.Routing.ProjectNamed(project); !ok {
		return []OpsTarget{}
	}
	return r.opsTargetsOf(project)
}

// setMode stores a set-mode giving the task mode (DO, or OPS with
// target); any other mode is refused before anything is stored.
func (r *Resolver) setMode(ctx context.Context, id ID, key string, mode TaskMode, target *OpsTarget) (*CommandReceipt, error) {
	if mode != TaskModeDo && mode != TaskModeOps {
		return nil, fmt.Errorf("%w: mode %s: setMode takes one of %v", ErrBadCommand, mode, setModes)
	}
	return r.command(ctx, id, key, event.Command{Name: event.CommandSetMode, Mode: modeName(mode),
		OpsTarget: opsTargetName(target)})
}

// opsRefusal is why the router refuses an ops task in project, as the
// caller reads it.
func opsRefusal(project string, target string) string {
	return fmt.Sprintf("ops target %q does not cover project %s", target, project)
}
