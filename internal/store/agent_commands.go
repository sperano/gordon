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
	// that sends or branches) is never stored.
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

// MaxAgentProjectCommands bounds the agent commands on projects of one
// MCP tool (the cluster triage identity's filed tasks; every task
// agent's standalone tasks), all projects together, within
// AgentCommandWindow: a triage run steered by injected log text, or an
// agent in a loop, cannot flood the board, nor use up the other tool's
// room.
const MaxAgentProjectCommands = 20

// ErrAgentCommandLimit refuses an agent command past its limit:
// MaxAgentCommandsPerTask on its task, MaxAgentProjectCommands for a
// command on a project.
var ErrAgentCommandLimit = errors.New("agent command limit reached")

// AcceptAgentCommand stores the agent command c, unless a command with
// its key is stored already (dup), with the worker's inbox columns; it
// returns the delivery key. A new command past its limit
// (MaxAgentCommandsPerTask on its task, MaxAgentProjectCommands for a
// command on a project) is refused with ErrAgentCommandLimit (a
// duplicate still answers dup).
func (s *Store) AcceptAgentCommand(ctx context.Context, c event.Command) (string, bool, error) {
	limit := MaxAgentCommandsPerTask
	if c.Kind() == event.CommandProject {
		limit = MaxAgentProjectCommands
	}
	return s.acceptAgentCommand(ctx, c, limit)
}

func (s *Store) acceptAgentCommand(ctx context.Context, c event.Command, limit int) (string, bool, error) {
	d, err := AgentCommand(c)
	if err != nil {
		return "", false, err
	}
	scope, pattern := agentCommandScope(c)
	inserted := false
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := agentCommandLock(ctx, tx, scope); err != nil {
			return err
		}
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
			SELECT $1, $2, $3, $4, $5, $6, $7
			WHERE NOT EXISTS (SELECT 1 FROM inbox WHERE delivery_key = $2)
			  AND (SELECT count(*) FROM inbox WHERE source = $1 AND headers ? $8 AND delivery_key LIKE $9
			       AND received_at > now() - make_interval(secs => $10)) < $11
			ON CONFLICT DO NOTHING RETURNING id`,
			string(d.Source), d.DeliveryKey, d.RequestKey, string(d.Kind), d.Scope, d.Headers, d.Body,
			event.AgentCommandHeader, pattern, AgentCommandWindow.Seconds(), limit).Scan(&id)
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
