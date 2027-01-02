package event

import (
	"fmt"
	"slices"
	"strings"
)

// AskOwnerCommands are the owner's commands an ask Session sends on the
// owner's behalf through Gordon's MCP server, with an ask token naming
// its agent: only on an ask's row (AskCommandHeader), never a run's
// other writes, a reviewer's or the triage's. A workstation agent's
// identity sends the lifecycle ones (start, cancel, restart, close,
// complete, delete) on an ask's row too, its agent the identity, and a
// run's task token the start alone (start_task, at the owner's request),
// its agent the task's. The owner's go
// and no-go on proposals (OwnerSubtaskCommands) are among them: an ask
// sends them only at the owner's explicit request, and no other agent's
// row carries them. The owner's do message is too: its text is the
// owner's instruction in the ask's words, recorded and quoted as the
// ask's relay, never as text the owner typed. The messages that
// start an ask (ask, fan-out), and the commands on a project or on no
// task are none of them.
var AskOwnerCommands = []CommandName{CommandStart, CommandCancel, CommandRestart, CommandClose, CommandComplete, CommandDelete,
	CommandReReview, CommandMergeWhenGreen, CommandCancelMergeWhenGreen, CommandRunSteps, CommandRetract,
	CommandNote, CommandSetFixSuggestions, CommandSetAgent, CommandSetResources, CommandSetAccount,
	CommandApproveSubtasks, CommandRejectSubtasks, CommandDo}

// AskCommandHeader marks the inbox row of an owner's command an ask
// Session sent (AskOwnerCommands); its value is the ask's agent. The row
// is an agent's too (AgentCommandHeader) and its key starts with
// AskKeyPrefix: the worker role's row policy admits it on no other row.
const AskCommandHeader = "X-Gordon-Ask-Command"

// AskKeyPrefix starts the idempotency key of every owner's command an
// ask sends: an agent's key (AgentKeyPrefix) followed by "ask-", which
// no MCP tool's name is.
const AskKeyPrefix = AgentKeyPrefix + "ask-"

// ValidAgent reports whether name is an agent name: 1 to MaxAgentLength
// characters of A-Z a-z 0-9 . _ -.
func ValidAgent(name string) bool {
	return name != "" && len(name) <= MaxAgentLength && agentName.MatchString(name)
}

// AgentTaskCommands are the commands an agent's row on a task carries
// (AgentCommands and AgentSharedCommands), an ask's owner's commands
// aside.
func AgentTaskCommands() []CommandName { return slices.Concat(AgentCommands, AgentSharedCommands) }

// askAgent is the agent of the ask that sent the command of row d, ""
// for a row no ask sent. It refuses an ask's row that is not an agent's
// or is Gordon's own, has no agent name or an owner's command's key, or
// carries no AskOwnerCommands on a task; and an agent's row on a task
// carrying a command no agent's row may (the owner's, without an ask).
func askAgent(d Delivery, c Command) (string, error) {
	synthetic, agent := d.Header(SyntheticHeader) != "", d.Header(AgentCommandHeader) != ""
	asker := d.Header(AskCommandHeader)
	askKey := strings.HasPrefix(c.Key, AskKeyPrefix)
	switch {
	case asker == "" && !askKey:
		if agent && c.Kind() == CommandTask && !slices.Contains(AgentTaskCommands(), c.Name) {
			return "", fmt.Errorf("%w: %s is no agent command", ErrMalformed, c.Name)
		}
		return "", nil
	case !agent || synthetic:
		return "", fmt.Errorf("%w: only an ask's agent row sends the owner's commands for it", ErrMalformed)
	case asker == "" || !askKey:
		return "", fmt.Errorf("%w: an ask's command needs its agent and a key starting %s", ErrMalformed, AskKeyPrefix)
	case !ValidAgent(asker):
		return "", fmt.Errorf("%w: ask agent must be 1 to %d characters of A-Z a-z 0-9 . _ -", ErrMalformed,
			MaxAgentLength)
	case c.Kind() != CommandTask || !slices.Contains(AskOwnerCommands, c.Name):
		return "", fmt.Errorf("%w: %s is no owner's command an ask sends", ErrMalformed, c.Name)
	}
	return asker, nil
}
