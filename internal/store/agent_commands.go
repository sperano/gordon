package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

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

// AcceptAgentCommand stores the agent command c, unless a command with
// its key is stored already (dup), with the worker's inbox columns; it
// returns the delivery key.
func (s *Store) AcceptAgentCommand(ctx context.Context, c event.Command) (string, bool, error) {
	d, err := AgentCommand(c)
	if err != nil {
		return "", false, err
	}
	var id int64
	err = s.pool.QueryRow(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING RETURNING id`,
		string(d.Source), d.DeliveryKey, d.RequestKey, string(d.Kind), d.Scope, d.Headers, d.Body).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return d.DeliveryKey, true, nil
	}
	return d.DeliveryKey, false, err
}
