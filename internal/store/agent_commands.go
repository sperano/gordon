package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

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

// AcceptAgentCommand stores the agent command c, unless a command with
// its key is stored already (dup), with the worker's inbox columns; it
// returns the delivery key.
func (s *Store) AcceptAgentCommand(ctx context.Context, c event.Command) (string, bool, error) {
	d, err := AgentCommand(c)
	if err != nil {
		return "", false, err
	}
	return s.insertDelivery(ctx, d)
}

// AgentFiledTaskKey is the key of the create-task the agents of task
// filer store through tool under request id id: the filer in the key
// keeps one task's request id from answering dup for another's.
func AgentFiledTaskKey(tool string, filer int64, id string) string {
	return agentFilerPrefix(tool, filer) + id
}

// FiledByAgentsOf reports whether createKey is the create key of a task
// the agents of task filer filed through tool: a create-task action's
// ("task:<project>/<key>") whose command key is AgentFiledTaskKey's.
func FiledByAgentsOf(createKey, tool string, filer int64) bool {
	kind, rest, _ := strings.Cut(createKey, ":")
	_, key, ok := strings.Cut(rest, "/")
	return kind == CreateTask && ok && strings.HasPrefix(key, agentFilerPrefix(tool, filer))
}

func agentFilerPrefix(tool string, filer int64) string {
	return event.AgentKeyPrefix + tool + "-" + strconv.FormatInt(filer, 10) + "-"
}

// AcceptAgentFiledTask is AcceptAgentCommand for a create-task the
// agents of task filer file, keyed by AgentFiledTaskKey; any other
// command or key is malformed.
func (s *Store) AcceptAgentFiledTask(ctx context.Context, c event.Command, filer int64) (string, bool, error) {
	prefix := agentFilerPrefix(agentKeyTool(c.Key), filer)
	if c.Name != event.CommandCreateTask || !strings.HasPrefix(c.Key, prefix) {
		return "", false, fmt.Errorf("%w: %q is no create-task key of task %d", event.ErrMalformed, c.Key, filer)
	}
	return s.AcceptAgentCommand(ctx, c)
}

// insertDelivery stores d (an agent's command, an ask's image build),
// unless a row with its delivery key is stored already (dup).
func (s *Store) insertDelivery(ctx context.Context, d Delivery) (string, bool, error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`,
		string(d.Source), d.DeliveryKey, d.RequestKey, string(d.Kind), d.Scope, d.Headers, d.Body)
	if err != nil {
		return d.DeliveryKey, false, err
	}
	return d.DeliveryKey, tag.RowsAffected() == 0, nil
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
