package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
)

// agentCommandHeaderValue is the agent command header's value: the
// header's presence is what the worker's insert policy checks.
const agentCommandHeaderValue = "mcp"

// AgentCommand is the inbox delivery of an agent's command c, which the
// worker routes like any command: it fails on a command Validate
// refuses or an agent's row may not carry, and on any command but
// event.AgentCommands and event.AgentSharedCommands on a task and
// event.AgentProjectCommands on a project.
func AgentCommand(c event.Command) (Delivery, error) {
	allowed := agentTaskCommands()
	if c.Kind() == event.CommandProject {
		allowed = event.AgentProjectCommands
	}
	if !slices.Contains(allowed, c.Name) {
		return Delivery{}, fmt.Errorf("%w: %s is no agent command", event.ErrMalformed, c.Name)
	}
	if err := c.Validate(); err != nil {
		return Delivery{}, err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return Delivery{}, fmt.Errorf("agent command: %w", err)
	}
	d := Delivery{Source: event.SourceCommand, DeliveryKey: c.DeliveryKey(), RequestKey: c.DeliveryKey(),
		Kind: c.Kind(), Headers: map[string]string{event.AgentCommandHeader: agentCommandHeaderValue},
		Body: raw}
	// What the router would refuse on an agent's row (a create-task
	// that sends or branches) is never stored.
	if _, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body}); err != nil {
		return Delivery{}, err
	}
	return d, nil
}

// AcceptAgentCommand stores the agent command c of budget b, unless a
// command with its key is stored already (dup), with the worker's inbox
// columns; it returns the delivery key. A new command past its limit
// (LimitCommandsPerTask on its task, LimitProjectCommands for a command
// on a project) is refused with an *AgentLimitError (a duplicate still
// answers dup).
func (s *Store) AcceptAgentCommand(ctx context.Context, c event.Command, b AgentBudget) (string, bool, error) {
	limit := LimitCommandsPerTask
	if c.Kind() == event.CommandProject {
		limit = LimitProjectCommands
	}
	_, pattern := agentCommandScope(c)
	return s.acceptAgentCommand(ctx, c, b, limitOf(b, limit, pattern))
}

// AgentFiledTaskKey is the key of the create-task the agents of task
// filer store through tool under request id id: the filer in the key
// keeps its own count (LimitFiledTasksPerTask), and one task's request
// id never answers dup for another's.
func AgentFiledTaskKey(tool string, filer int64, id string) string {
	return agentFilerPrefix(tool, filer) + id
}

func agentFilerPrefix(tool string, filer int64) string {
	return event.AgentKeyPrefix + tool + "-" + strconv.FormatInt(filer, 10) + "-"
}

// AcceptAgentFiledTask is AcceptAgentCommand for a create-task the
// agents of task filer file, keyed by AgentFiledTaskKey: it also counts
// toward filer's LimitFiledTasksPerTask of budget b.
func (s *Store) AcceptAgentFiledTask(ctx context.Context, c event.Command, filer int64, b AgentBudget) (string, bool, error) {
	return s.acceptAgentFiledTask(ctx, c, filer, b, b.max(LimitProjectCommands), b.max(LimitFiledTasksPerTask))
}

func (s *Store) acceptAgentFiledTask(ctx context.Context, c event.Command, filer int64, b AgentBudget,
	toolMax, filerMax int) (string, bool, error) {
	prefix := agentFilerPrefix(agentKeyTool(c.Key), filer)
	if c.Name != event.CommandCreateTask || !strings.HasPrefix(c.Key, prefix) {
		return "", false, fmt.Errorf("%w: %q is no create-task key of task %d", event.ErrMalformed, c.Key, filer)
	}
	_, pattern := agentCommandScope(c)
	return s.acceptAgentCommand(ctx, c, b, agentLimit{LimitProjectCommands, pattern, toolMax},
		agentLimit{LimitFiledTasksPerTask, event.ProjectCommandKey("%", escapeLike(prefix)) + "%", filerMax})
}

// acceptAgentCommand stores c of budget b unless it is a duplicate or
// any of limits is reached.
func (s *Store) acceptAgentCommand(ctx context.Context, c event.Command, b AgentBudget,
	limits ...agentLimit) (string, bool, error) {
	d, err := AgentCommand(c)
	if err != nil {
		return "", false, err
	}
	return s.acceptAgentDelivery(ctx, c, d, b, limits...)
}

// acceptAgentDelivery stores d, the delivery of the agent's command c of
// budget b (an ask's marked with AskTokenHeader), unless it is a
// duplicate (dup) or any of limits is reached (an *AgentLimitError, the
// first reached).
func (s *Store) acceptAgentDelivery(ctx context.Context, c event.Command, d Delivery, b AgentBudget,
	limits ...agentLimit) (string, bool, error) {
	if b == AskBudget {
		d.Headers[AskTokenHeader] = askTokenHeaderValue
	}
	scope, _ := agentCommandScope(c)
	dup := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := agentCommandLock(ctx, tx, scope); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inbox WHERE delivery_key = $1)`,
			d.DeliveryKey).Scan(&dup); err != nil || dup {
			return err
		}
		if err := exceededLimit(ctx, tx, b, limits); err != nil {
			return err
		}
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING RETURNING id`,
			string(d.Source), d.DeliveryKey, d.RequestKey, string(d.Kind), d.Scope, d.Headers, d.Body).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			// Stored meanwhile under another lock scope's call.
			dup = true
			return nil
		}
		return err
	})
	return d.DeliveryKey, dup && err == nil, err
}

// agentCommandLockPrefix prefixes the advisory lock key that serializes
// the limit count and the insert of one limit's agent commands.
const agentCommandLockPrefix = "gordon-agent-commands:"

// agentProjectScope prefixes the lock scope of the agent commands on
// projects of one tool, counted together: no task id starts "project".
const agentProjectScope = "project:"

// agentCommandScope is c's limit: its lock scope (its task id, or
// agentProjectScope and the tool of its key) and the LIKE pattern of the
// delivery keys it counts (a task id and the prefixes hold no LIKE
// wildcard; a tool name's underscores are escaped).
func agentCommandScope(c event.Command) (scope, pattern string) {
	if c.Kind() == event.CommandProject {
		tool := agentKeyTool(c.Key)
		return agentProjectScope + tool,
			event.ProjectCommandKey("%", escapeLike(event.AgentKeyPrefix+tool+"-")) + "%"
	}
	return strconv.FormatInt(c.Task, 10), event.Command{Task: c.Task, Key: event.AgentKeyPrefix}.DeliveryKey() + "%"
}

// agentKeyTool is the MCP tool of an agent command's key,
// <event.AgentKeyPrefix><tool>-<request id>: a tool name holds no dash.
func agentKeyTool(key string) string {
	tool, _, _ := strings.Cut(strings.TrimPrefix(key, event.AgentKeyPrefix), "-")
	return tool
}

// likeEscaper escapes LIKE's wildcards and its escape character.
var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// escapeLike is s matched literally by a LIKE pattern.
func escapeLike(s string) string { return likeEscaper.Replace(s) }

// agentCommandLock takes scope's agent command lock for tx, so
// concurrent calls of one scope count each other's rows and cannot
// overshoot the limit together.
func agentCommandLock(ctx context.Context, tx pgx.Tx, scope string) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
		agentCommandLockPrefix+scope); err != nil {
		return fmt.Errorf("agent command lock: %w", err)
	}
	return nil
}
