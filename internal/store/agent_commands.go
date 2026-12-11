package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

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
	// without an origin) is never stored.
	if _, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body}); err != nil {
		return Delivery{}, err
	}
	return d, nil
}

// MaxAgentCommandsPerTask bounds the agent commands one task stores
// within AgentCommandWindow: an agent in a loop, or steered by injected
// text, cannot flood its task with comments, subtasks or label writes.
const MaxAgentCommandsPerTask = 60

// AgentCommandWindow is the sliding window MaxAgentCommandsPerTask counts
// in, by the rows' received_at.
const AgentCommandWindow = time.Hour

// MaxAgentProjectCommands bounds the agent commands on projects (the
// cluster triage identity's filed tasks), all projects together, within
// AgentCommandWindow: a triage run steered by injected log text cannot
// flood the board.
const MaxAgentProjectCommands = 20

// MaxWorkstationCommands bounds the workstation identity's commands (keys
// starting with event.WorkstationKeyPrefix), all tasks together, within
// AgentCommandWindow, on top of each task's MaxAgentCommandsPerTask: the
// one token reaches every task, so a local agent steered by injected text
// cannot flood the board one task at a time.
const MaxWorkstationCommands = 120

// ErrAgentCommandLimit refuses an agent command past its limit:
// MaxAgentCommandsPerTask on its task, MaxAgentProjectCommands for a
// command on a project, MaxWorkstationCommands for a workstation command.
var ErrAgentCommandLimit = errors.New("agent command limit reached")

// AcceptAgentCommand stores the agent command c, unless a command with
// its key is stored already (dup), with the worker's inbox columns; it
// returns the delivery key. A new command past its limit
// (MaxAgentCommandsPerTask on its task, MaxAgentProjectCommands for a
// command on a project, and MaxWorkstationCommands besides for a
// workstation command) is refused with ErrAgentCommandLimit (a
// duplicate still answers dup).
func (s *Store) AcceptAgentCommand(ctx context.Context, c event.Command) (string, bool, error) {
	limit := MaxAgentCommandsPerTask
	if c.Kind() == event.CommandProject {
		limit = MaxAgentProjectCommands
	}
	return s.acceptAgentCommand(ctx, c, limit, MaxWorkstationCommands)
}

func (s *Store) acceptAgentCommand(ctx context.Context, c event.Command, limit, workstationLimit int) (string, bool, error) {
	d, err := AgentCommand(c)
	if err != nil {
		return "", false, err
	}
	scope, pattern := agentCommandScope(c)
	// wsPattern is empty, and its count skipped, for any command but a
	// workstation one.
	wsPattern := ""
	if isWorkstationCommand(c) {
		wsPattern = workstationPattern
	}
	inserted := false
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The task's lock first, then the workstation's: every caller
		// takes them in this order.
		if err := agentCommandLock(ctx, tx, scope); err != nil {
			return err
		}
		if wsPattern != "" {
			if err := agentCommandLock(ctx, tx, workstationScope); err != nil {
				return err
			}
		}
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
			SELECT $1, $2, $3, $4, $5, $6, $7
			WHERE NOT EXISTS (SELECT 1 FROM inbox WHERE delivery_key = $2)
			  AND (SELECT count(*) FROM inbox WHERE source = $1 AND headers ? $8 AND delivery_key LIKE $9
			       AND received_at > now() - make_interval(secs => $10)) < $11
			  AND ($12 = '' OR (SELECT count(*) FROM inbox WHERE source = $1 AND headers ? $8 AND delivery_key LIKE $12
			       AND received_at > now() - make_interval(secs => $10)) < $13)
			ON CONFLICT DO NOTHING RETURNING id`,
			string(d.Source), d.DeliveryKey, d.RequestKey, string(d.Kind), d.Scope, d.Headers, d.Body,
			event.AgentCommandHeader, pattern, AgentCommandWindow.Seconds(), limit, wsPattern,
			workstationLimit).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		inserted = err == nil
		return err
	})
	if err != nil || inserted {
		return d.DeliveryKey, false, err
	}
	return s.notInserted(ctx, d.DeliveryKey)
}

// agentCommandLockPrefix prefixes the advisory lock key that serializes
// the limit count and the insert of one limit's agent commands.
const agentCommandLockPrefix = "gordon-agent-commands:"

// agentProjectScope is the lock scope of the agent commands on projects,
// counted together: no task id is ever "project".
const agentProjectScope = "project"

// workstationScope is the lock scope of the workstation identity's
// commands, counted together: no task id is ever "workstation".
const workstationScope = "workstation"

// workstationPattern is the LIKE pattern of the workstation identity's
// delivery keys on any task (event.WorkstationKeyPrefix holds no other
// LIKE wildcard, and no other agent key starts with it).
const workstationPattern = "command/task/%/" + event.WorkstationKeyPrefix + "%"

// isWorkstationCommand reports a task command of the workstation
// identity.
func isWorkstationCommand(c event.Command) bool {
	return c.Kind() == event.CommandTask && strings.HasPrefix(c.Key, event.WorkstationKeyPrefix)
}

// agentCommandScope is c's limit: its lock scope (its task id, or
// agentProjectScope) and the LIKE pattern of the delivery keys it counts
// (a task id, the prefixes and the % hold no other LIKE wildcard).
func agentCommandScope(c event.Command) (scope, pattern string) {
	if c.Kind() == event.CommandProject {
		return agentProjectScope, event.ProjectCommandKey("%", event.AgentKeyPrefix) + "%"
	}
	return strconv.FormatInt(c.Task, 10), event.Command{Task: c.Task, Key: event.AgentKeyPrefix}.DeliveryKey() + "%"
}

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

// notInserted tells why an agent command's row was not inserted: its key
// was stored already (dup), or the task is at its limit.
func (s *Store) notInserted(ctx context.Context, key string) (string, bool, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inbox WHERE delivery_key = $1)`, key).Scan(&exists); err != nil {
		return key, false, err
	}
	if !exists {
		return key, false, ErrAgentCommandLimit
	}
	return key, true, nil
}
