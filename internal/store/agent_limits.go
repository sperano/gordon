package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
)

// AgentCommandWindow is the sliding window every agent command limit
// counts in, by the rows' received_at.
const AgentCommandWindow = time.Hour

// The run budget: the limits of a task's runs (implementation, review,
// follow-up), the cluster triage and the workstation agents, all acting
// without the owner watching each write. They stay low enough that an
// agent in a loop, or a triage run steered by injected log text, cannot
// flood the board, and high enough for a run's own split and follow-ups.
const (
	// MaxAgentCommandsPerTask bounds the agent commands one task stores
	// within AgentCommandWindow: comments, subtasks, flags, relations.
	MaxAgentCommandsPerTask = 120
	// MaxAgentProjectCommands bounds the agent commands on projects of
	// one MCP tool (the cluster triage identity's filed tasks; every task
	// agent's standalone tasks), all projects together, within
	// AgentCommandWindow: neither tool uses up the other's room.
	MaxAgentProjectCommands = 60
	// MaxAgentFiledTasksPerTask bounds, within MaxAgentProjectCommands,
	// the tasks the agents of one task file (create_task) within
	// AgentCommandWindow: one agent in a loop cannot use up the room of
	// every other task's agents.
	MaxAgentFiledTasksPerTask = 15
)

// The ask budget: the limits of the ask tokens' writes, counted apart
// from the run budget's. An ask writes only on the owner's explicit
// request, often a batch (a new project's plan, a split, follow-ups), so
// its limits only stop a runaway Session.
const (
	// MaxAskCommandsPerTask is MaxAgentCommandsPerTask for the asks'
	// writes on one task.
	MaxAskCommandsPerTask = 300
	// MaxAskProjectCommands is MaxAgentProjectCommands for the ask
	// budget, every ask together. No ask tool counts toward it: an ask's
	// create_task is a create-subtasks on the asked task (a standalone
	// proposal), counted by MaxAskCommandsPerTask and the subtask cap.
	MaxAskProjectCommands = 200
	// MaxAskFiledTasksPerTask is MaxAgentFiledTasksPerTask for the ask
	// budget; like MaxAskProjectCommands, no ask tool counts toward it.
	MaxAskFiledTasksPerTask = 50
)

// AgentBudget is the set of limits an agent command counts toward: its
// rows are counted only with the rows of the same budget.
type AgentBudget int

const (
	// RunBudget is a task token's (a run's), the cluster triage's and a
	// workstation agent's.
	RunBudget AgentBudget = iota
	// AskBudget is an ask token's; its rows carry AskTokenHeader.
	AskBudget
)

// AskTokenHeader marks the inbox row of every command an ask token
// stored (AskBudget), so the ask budget counts its rows apart from the
// run budget's. It grants nothing: only the limits read it.
const AskTokenHeader = "X-Gordon-Ask-Token"

// askTokenHeaderValue is AskTokenHeader's value: its presence is what
// the limits count by.
const askTokenHeaderValue = "ask"

// AgentLimit names one agent command limit.
type AgentLimit string

const (
	// LimitCommandsPerTask is a task's agent commands
	// (MaxAgentCommandsPerTask, MaxAskCommandsPerTask).
	LimitCommandsPerTask AgentLimit = "writes per task"
	// LimitProjectCommands is one MCP tool's commands on projects
	// (MaxAgentProjectCommands, MaxAskProjectCommands).
	LimitProjectCommands AgentLimit = "filed tasks in total"
	// LimitFiledTasksPerTask is the tasks the agents of one task file
	// (MaxAgentFiledTasksPerTask, MaxAskFiledTasksPerTask).
	LimitFiledTasksPerTask AgentLimit = "filed tasks per task"
)

// max is the budget's maximum for limit l.
func (b AgentBudget) max(l AgentLimit) int {
	ask := b == AskBudget
	switch {
	case l == LimitProjectCommands && ask:
		return MaxAskProjectCommands
	case l == LimitProjectCommands:
		return MaxAgentProjectCommands
	case l == LimitFiledTasksPerTask && ask:
		return MaxAskFiledTasksPerTask
	case l == LimitFiledTasksPerTask:
		return MaxAgentFiledTasksPerTask
	case ask:
		return MaxAskCommandsPerTask
	}
	return MaxAgentCommandsPerTask
}

// String is the budget's name in a refusal.
func (b AgentBudget) String() string {
	if b == AskBudget {
		return "ask"
	}
	return "agent"
}

// ErrAgentCommandLimit refuses an agent command past one of its limits;
// the refusal is an *AgentLimitError naming it.
var ErrAgentCommandLimit = errors.New("agent command limit reached")

// AgentLimitError is the refusal of an agent command past Limit of
// Budget, at most Max commands within AgentCommandWindow: one more is
// stored once FreesAt has passed, when the oldest command counted has
// left the window. It is ErrAgentCommandLimit.
type AgentLimitError struct {
	Budget  AgentBudget
	Limit   AgentLimit
	Max     int
	FreesAt time.Time
}

func (e *AgentLimitError) Error() string {
	return fmt.Sprintf("%s: %s limit of %d %s within %s, room at %s", ErrAgentCommandLimit, e.Budget, e.Max,
		e.Limit, AgentCommandWindow, e.FreesAt.UTC().Format(time.RFC3339))
}

func (e *AgentLimitError) Unwrap() error { return ErrAgentCommandLimit }

// agentLimit is one limit an agent command counts toward: at most max
// agent commands of its budget whose delivery keys match the LIKE
// pattern within AgentCommandWindow.
type agentLimit struct {
	limit   AgentLimit
	pattern string
	max     int
}

// limitOf is limit l of budget b over the keys matching pattern.
func limitOf(b AgentBudget, l AgentLimit, pattern string) agentLimit {
	return agentLimit{limit: l, pattern: pattern, max: b.max(l)}
}

// exceededLimit is the first of limits budget b's rows reached in tx,
// as an *AgentLimitError, or nil when there is room in each.
func exceededLimit(ctx context.Context, tx pgx.Tx, b AgentBudget, limits []agentLimit) error {
	for _, l := range limits {
		// Room for one more frees when the max-th newest row counted
		// leaves the window: the newer ones are one fewer than max.
		var n int
		var freesAt *time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*),
			    (array_agg(received_at ORDER BY received_at DESC))[$6] + make_interval(secs => $5)
			FROM inbox WHERE source = $1 AND headers ? $2 AND (headers ? $3) = $4 AND delivery_key LIKE $7
			  AND received_at > now() - make_interval(secs => $5)`,
			string(event.SourceCommand), event.AgentCommandHeader, AskTokenHeader, b == AskBudget,
			AgentCommandWindow.Seconds(), l.max, l.pattern).Scan(&n, &freesAt); err != nil {
			return fmt.Errorf("agent command limit: %w", err)
		}
		if n >= l.max && freesAt != nil {
			return &AgentLimitError{Budget: b, Limit: l.limit, Max: l.max, FreesAt: *freesAt}
		}
	}
	return nil
}
