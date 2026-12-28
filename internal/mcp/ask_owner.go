package mcp

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// askOwnerTool is an ask-only tool that sends one of the owner's
// commands (event.AskOwnerCommands) through sendForOwner: listed and run
// for an ask token only, never a task or identity token, but the
// lifecycle tools, which a workstation agent's identity also runs
// (workstationOwnerRunners).
// Its runner is wrapped as the ask's other writes are (withCommands,
// askWrite), unless direct: a tool that writes the task row itself, as
// the web app does (edit_description), needs no inbox and takes no
// request_id.
type askOwnerTool struct {
	def    tool
	run    func(s *Server) runner
	direct bool
}

// askOwnerTools are the ask-only tools, after askToolNames' in the ask
// token's tools/list: the lifecycle tools (start, cancel, close,
// complete, delete), then the field tools (agent, fix-suggestions,
// resources, description), then the thread tools (note, retract), then
// the relay tool (the owner's do message), then the pull
// request tools (re-review, merge when green, run steps), then
// the proposal tools (the owner's go and no-go), then the plan tool
// (propose_plan).
var askOwnerTools = slices.Concat(lifecycleTools, fieldTools, messageTools, relayTools, pullTools,
	proposalTools, planTools)

// askOwnerToolDefs are askOwnerTools' definitions.
func askOwnerToolDefs() []tool {
	out := make([]tool, len(askOwnerTools))
	for i, t := range askOwnerTools {
		out[i] = t.def
	}
	return out
}

// askerKey is the context key of the agent an ask token names, or of a
// workstation agent's identity sending a lifecycle command.
type askerKey struct{}

// withAsker is ctx for a call of an ask token naming agent ("" names
// none: the token sends no owner's command).
func withAsker(ctx context.Context, agent string) context.Context {
	if agent == "" {
		return ctx
	}
	return context.WithValue(ctx, askerKey{}, agent)
}

// askerOf is the agent of the ask token ctx's call carries (or the
// workstation identity of its lifecycle call), "" for any other token.
func askerOf(ctx context.Context) string {
	agent, _ := ctx.Value(askerKey{}).(string)
	return agent
}

// errNotAsk refuses an owner's command from a call whose token is no
// ask token naming its agent.
const errNotAsk = "only an ask, for the owner, sends the owner's commands"

// errArchived refuses an owner's command on an archived task, as the
// worker would (route.ReasonTaskArchived).
const errArchived = "task %d is archived (read-only): Gordon refuses every command on it but a cancel of a " +
	"run still live and a go or no-go on its agent's subtasks that starts nothing (task-archived)"

// refuseArchived refuses command c on task t when t is archived. A
// cancel is left to the worker, which still stops a run live on an
// archived task and refuses the rest; the owner's go and no-go on an
// archived task's proposals (event.OwnerSubtaskCommands) are decided,
// but a go with start would start the archived task's chain: refused,
// as the worker refuses it.
func (s *Server) refuseArchived(ctx context.Context, t scoped, c event.Command) *toolError {
	if c.Name == event.CommandCancel || (slices.Contains(event.OwnerSubtaskCommands, c.Name) && !c.Start) {
		return nil
	}
	archived, err := s.reads.Store.TaskArchivedByID(ctx, t.ID)
	if err != nil {
		return s.unavailable("task row", err)
	}
	if archived {
		return fail(ResultRefused, errArchived, t.ID)
	}
	return nil
}

// sendForOwner stores the owner's command c of tool on Gordon task
// taskID (0: the asked task; else any task, as the reads' scope; an
// archived one refused, refuseArchived), sent by the ask
// of the call's token for the owner: keyed
// by event.AskKeyPrefix, the tool and the call's request id (a fresh one
// when it has none), recorded as the ask's agent's. Any token but an ask
// token naming its agent (or a workstation identity's lifecycle call) is
// refused.
func (s *Server) sendForOwner(ctx context.Context, tool string, task, taskID int64, w writeArgs,
	c event.Command) (any, *toolError) {
	if askerOf(ctx) == "" {
		return nil, fail(ResultRefused, errNotAsk)
	}
	t, terr := s.target(ctx, task, taskID)
	if terr != nil {
		return nil, terr
	}
	return s.sendForOwnerTo(ctx, tool, t, w, c)
}

// sendForOwnerTo is sendForOwner on task t, in the ask's scope already.
func (s *Server) sendForOwnerTo(ctx context.Context, tool string, t scoped, w writeArgs,
	c event.Command) (any, *toolError) {
	agent := askerOf(ctx)
	if agent == "" {
		return nil, fail(ResultRefused, errNotAsk)
	}
	if terr := s.refuseArchived(ctx, t, c); terr != nil {
		return nil, terr
	}
	id := w.RequestID
	if id == "" {
		id = s.newRequestID()
	}
	c.Key, c.Task = event.AskKeyPrefix+tool+"-"+id, t.Row.ID
	if err := c.Validate(); err != nil {
		return nil, invalid("%s", strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": "))
	}
	_, dup, err := s.reads.Commands.AcceptAskOwnerCommand(ctx, c, agent, budgetOf(ctx))
	switch {
	case errors.Is(err, store.ErrAgentCommandLimit):
		return nil, limitRefusal(err)
	case errors.Is(err, event.ErrMalformed):
		return nil, invalid("%s", strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": "))
	case err != nil:
		return nil, s.unavailable("inbox", err)
	}
	return structured(Accepted{TaskID: t.ID, RequestID: id, Duplicate: dup, Note: acceptedNote}), nil
}
