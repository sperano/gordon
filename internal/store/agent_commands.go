package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
)

// agentCommandHeaderValue is the agent command header's value: the
// header's presence is what the worker's insert policy checks.
const agentCommandHeaderValue = "mcp"

// AgentCommand is the inbox delivery of an agent's command c, which the
// worker routes like any command: it fails on a command Validate
// refuses.
func AgentCommand(c event.Command) (Delivery, error) {
	if !slices.Contains(event.AgentCommands, c.Name) {
		return Delivery{}, fmt.Errorf("%w: %s is no agent command", event.ErrMalformed, c.Name)
	}
	if err := c.Validate(); err != nil {
		return Delivery{}, err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return Delivery{}, fmt.Errorf("agent command: %w", err)
	}
	return Delivery{Source: event.SourceCommand, DeliveryKey: c.DeliveryKey(), RequestKey: c.DeliveryKey(),
		Kind: event.CommandTask, Headers: map[string]string{event.AgentCommandHeader: agentCommandHeaderValue},
		Body: raw}, nil
}

// MaxAgentCommandsPerTask bounds the agent commands one task stores
// within AgentCommandWindow: an agent in a loop, or steered by injected
// text, cannot flood its task with comments, subtasks or label writes.
const MaxAgentCommandsPerTask = 60

// AgentCommandWindow is the sliding window MaxAgentCommandsPerTask counts
// in, by the rows' received_at.
const AgentCommandWindow = time.Hour

// ErrAgentCommandLimit refuses an agent command past
// MaxAgentCommandsPerTask.
var ErrAgentCommandLimit = errors.New("agent command limit reached")

// AcceptAgentCommand stores the agent command c, unless a command with
// its key is stored already (dup), with the worker's inbox columns; it
// returns the delivery key. A new command past MaxAgentCommandsPerTask
// is refused with ErrAgentCommandLimit (a duplicate still answers dup).
func (s *Store) AcceptAgentCommand(ctx context.Context, c event.Command) (string, bool, error) {
	return s.acceptAgentCommand(ctx, c, MaxAgentCommandsPerTask)
}

func (s *Store) acceptAgentCommand(ctx context.Context, c event.Command, limit int) (string, bool, error) {
	d, err := AgentCommand(c)
	if err != nil {
		return "", false, err
	}
	inserted := false
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := agentCommandLock(ctx, tx, c.Task); err != nil {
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
			event.AgentCommandHeader, agentCommandsOf(c.Task), AgentCommandWindow.Seconds(), limit).Scan(&id)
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

// agentCommandLockPrefix prefixes the per-task advisory lock key that
// serializes the limit count and the insert of a task's agent commands.
const agentCommandLockPrefix = "gordon-agent-commands:"

// agentCommandLock takes task's agent command lock for tx, so concurrent
// calls of one task count each other's rows and cannot overshoot the
// limit together.
func agentCommandLock(ctx context.Context, tx pgx.Tx, task int64) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
		fmt.Sprintf("%s%d", agentCommandLockPrefix, task)); err != nil {
		return fmt.Errorf("agent command lock: %w", err)
	}
	return nil
}

// agentCommandsOf is the LIKE pattern of task's agent command delivery
// keys (a task id and the prefix hold no LIKE wildcard).
func agentCommandsOf(task int64) string {
	return event.Command{Task: task, Key: event.AgentKeyPrefix}.DeliveryKey() + "%"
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
