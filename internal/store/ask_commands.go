package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
)

// AskOwnerCommand is the inbox delivery of c, an owner's command the ask
// Session of agent sends on the owner's behalf (event.AskOwnerCommands):
// an agent's row (event.AgentCommandHeader) marked as the ask's
// (event.AskCommandHeader, its value the agent) under a key starting
// event.AskKeyPrefix. It fails on any other command, any other key, an
// agent that is no agent name and a command Validate refuses.
func AskOwnerCommand(c event.Command, agent string) (Delivery, error) {
	switch {
	case !slices.Contains(event.AskOwnerCommands, c.Name):
		return Delivery{}, fmt.Errorf("%w: %s is no owner's command an ask sends", event.ErrMalformed, c.Name)
	case !strings.HasPrefix(c.Key, event.AskKeyPrefix):
		return Delivery{}, fmt.Errorf("%w: an ask's command key starts %s", event.ErrMalformed, event.AskKeyPrefix)
	case !event.ValidAgent(agent):
		return Delivery{}, fmt.Errorf("%w: ask agent %q is no agent name", event.ErrMalformed, agent)
	}
	if err := c.Validate(); err != nil {
		return Delivery{}, err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return Delivery{}, fmt.Errorf("ask command: %w", err)
	}
	d := Delivery{Source: event.SourceCommand, DeliveryKey: c.DeliveryKey(), RequestKey: c.DeliveryKey(),
		Kind: c.Kind(), Headers: map[string]string{event.AgentCommandHeader: agentCommandHeaderValue,
			event.AskCommandHeader: agent}, Body: raw}
	// What the router would refuse on an ask's row is never stored.
	if _, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body}); err != nil {
		return Delivery{}, err
	}
	return d, nil
}

// AcceptAskOwnerCommand stores c, the owner's command the ask Session of
// agent sends (AskOwnerCommand), unless a command with its key is stored
// already (dup); it returns the delivery key. It counts toward its
// task's LimitCommandsPerTask of budget b (AskBudget for an ask token,
// RunBudget for a workstation agent's lifecycle command; refused with an
// *AgentLimitError), as that token's other writes do.
func (s *Store) AcceptAskOwnerCommand(ctx context.Context, c event.Command, agent string, b AgentBudget) (string, bool, error) {
	d, err := AskOwnerCommand(c, agent)
	if err != nil {
		return "", false, err
	}
	_, pattern := agentCommandScope(c)
	return s.acceptAgentDelivery(ctx, c, d, b, limitOf(b, LimitCommandsPerTask, pattern))
}

// TaskArchivedByID reports whether Gordon task id is archived (the
// retired import archived it: read-only, every command on it but a cancel
// of a run still live and the owner's go or no-go on its agent's subtasks
// refused); ErrNoTask when there is none. The MCP
// server reads it, as the worker, to refuse an ask's owner's command at
// once rather than through the worker's refusal notice.
func (s *Store) TaskArchivedByID(ctx context.Context, id int64) (bool, error) {
	var archived bool
	err := s.pool.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM tasks WHERE id = $1`, id).Scan(&archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNoTask
	}
	return archived, err
}
