package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// The ask-only tools that set the task's fields for the owner: its agent,
// its fix-suggestions flag, its resources and its account, as the web
// app's setAgent, setFixSuggestions, setResources and setAccount send
// them, and its description, as the web app's editDescription writes it.
const (
	ToolSetAgent          = "set_agent"
	ToolSetFixSuggestions = "set_fix_suggestions"
	ToolSetResources      = "set_resources"
	ToolSetAccount        = "set_account"
	ToolEditDescription   = "edit_description"
)

// DescriptionEditor writes a task's description as the owner's editor
// does, for an ask's agent (store.Store.EditAskDescription): Markdown,
// recorded in the task's transcript with its editor, refused on an
// archived task and past the agent's edit limit (ErrAgentCommandLimit).
type DescriptionEditor interface {
	EditAskDescription(ctx context.Context, id int64, text, agent string) (bool, error)
}

// fieldTool is the ask-only tool name sending the command decode makes
// of its call's arguments on the task task_id names.
func fieldTool(name, title, description string, props map[string]any, required []string,
	decode func(raw json.RawMessage) (lifecycleArgs, event.Command, *toolError)) askOwnerTool {
	all := map[string]any{"task_id": ownerTaskIDProperty}
	for k, v := range props {
		all[k] = v
	}
	return askOwnerTool{def: writeTool(name, title, description, all, required...), run: func(s *Server) runner {
		return func(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
			a, c, err := decode(raw)
			if err != nil {
				return nil, err
			}
			if err := a.writeArgs.check(); err != nil {
				return nil, err
			}
			return s.sendForOwner(ctx, name, task, a.TaskID, a.writeArgs, c)
		}
	}}
}

// setAgentArgs are set_agent's arguments.
type setAgentArgs struct {
	lifecycleArgs
	Agent string `json:"agent"`
}

// setFixSuggestionsArgs are set_fix_suggestions'; On is nil when the
// call leaves it out.
type setFixSuggestionsArgs struct {
	lifecycleArgs
	On *bool `json:"on"`
}

// setResourcesArgs are set_resources'; each choice is nil when the call
// leaves it out.
type setResourcesArgs struct {
	lifecycleArgs
	Cores  *string `json:"cores"`
	Memory *string `json:"memory"`
}

// setAccountArgs are set_account's; Account is nil when the call leaves
// it out.
type setAccountArgs struct {
	lifecycleArgs
	Account *string `json:"account"`
}

// errAccountRequired refuses a set_account without its account: a
// missing one would clear the task's choice.
const errAccountRequired = "account is required (\"\" for none)"

// errResourcesBoth refuses a set_resources without both choices: the
// command sets them together, so a missing one would clear it.
const errResourcesBoth = "cores and memory are both required (\"\" for none)"

func decodeSetAgent(raw json.RawMessage) (lifecycleArgs, event.Command, *toolError) {
	var a setAgentArgs
	if err := decodeArgs(raw, &a); err != nil {
		return lifecycleArgs{}, event.Command{}, err
	}
	if a.Agent == "" {
		return lifecycleArgs{}, event.Command{}, invalid("agent is required")
	}
	return a.lifecycleArgs, event.Command{Name: event.CommandSetAgent, Agent: a.Agent}, nil
}

func decodeSetFixSuggestions(raw json.RawMessage) (lifecycleArgs, event.Command, *toolError) {
	var a setFixSuggestionsArgs
	if err := decodeArgs(raw, &a); err != nil {
		return lifecycleArgs{}, event.Command{}, err
	}
	if a.On == nil {
		return lifecycleArgs{}, event.Command{}, invalid("on is required")
	}
	return a.lifecycleArgs, event.Command{Name: event.CommandSetFixSuggestions, FixSuggestions: a.On}, nil
}

func decodeSetResources(raw json.RawMessage) (lifecycleArgs, event.Command, *toolError) {
	var a setResourcesArgs
	if err := decodeArgs(raw, &a); err != nil {
		return lifecycleArgs{}, event.Command{}, err
	}
	if a.Cores == nil || a.Memory == nil {
		return lifecycleArgs{}, event.Command{}, invalid(errResourcesBoth)
	}
	return a.lifecycleArgs, event.Command{Name: event.CommandSetResources,
		Resources: &event.CommandResources{Cores: *a.Cores, Memory: *a.Memory}}, nil
}

func decodeSetAccount(raw json.RawMessage) (lifecycleArgs, event.Command, *toolError) {
	var a setAccountArgs
	if err := decodeArgs(raw, &a); err != nil {
		return lifecycleArgs{}, event.Command{}, err
	}
	if a.Account == nil {
		return lifecycleArgs{}, event.Command{}, invalid(errAccountRequired)
	}
	return a.lifecycleArgs, event.Command{Name: event.CommandSetAccount, Account: a.Account}, nil
}

// choiceProperty is a choice of kind (cores or memory), as set_resources
// and create_subtasks take it.
func choiceProperty(kind string) map[string]any {
	return map[string]any{"type": "string", "maxLength": event.MaxChoiceLength,
		"description": "Name of a configured " + kind + " choice; \"\": none, the runs take the default choice."}
}

// fieldTools are the field tools, in askToolList's order.
var fieldTools = []askOwnerTool{
	fieldTool(ToolSetAgent, "Set agent", "For the owner: make agent the task's one agent, the variant (model) "+
		"its next runs take. Gordon refuses it on a done task, one no agent may take, and while an agent run of "+
		"the task is live (it keeps the agent it started with); an agent that is none of the configured ones "+
		"is rejected."+archivedNote+ownerCommandNote,
		map[string]any{"agent": map[string]any{"type": "string", "maxLength": event.MaxAgentLength,
			"description": "Agent variant, as start_task's."}}, []string{"agent"}, decodeSetAgent),
	fieldTool(ToolSetFixSuggestions, "Set fix suggestions", "For the owner: set the task's fix-suggestions "+
		"flag. On, review bots' suggestions, not only their blocking findings, start follow-ups on its pull "+
		"requests."+archivedNote+ownerCommandNote,
		map[string]any{"on": map[string]any{"type": "boolean"}}, []string{"on"}, decodeSetFixSuggestions),
	fieldTool(ToolSetResources, "Set resources", "For the owner: set the task's cores and memory choices, "+
		"which its runs take from the next run on (a live run keeps what it started with). "+
		"Both are set together: send both, \"\" for none. Gordon refuses it on a done task; a name that is "+
		"none of the configured choices is rejected."+archivedNote+ownerCommandNote,
		map[string]any{"cores": choiceProperty("cores"), "memory": choiceProperty("memory")},
		[]string{"cores", "memory"}, decodeSetResources),
	fieldTool(ToolSetAccount, "Set account", "For the owner: set the task's subscription account, the "+
		"credential its runs take from the next run on (a live run keeps the account it started with). "+
		"Gordon refuses it on a done task; an account the runner of the task's agent does not list is "+
		"rejected, and so is one the owner turned off in the settings."+archivedNote+ownerCommandNote,
		map[string]any{"account": map[string]any{"type": "string", "maxLength": profile.MaxAccountLength,
			"description": "Name of an account the task's agent's runner lists; \"\": none, the runs take " +
				"the runner's default account."}},
		[]string{"account"}, decodeSetAccount),
	editDescriptionTool(),
}

// DescriptionEdit answers edit_description: the task and whether its
// description changed (false: it already was exactly that text).
type DescriptionEdit struct {
	TaskID  int64 `json:"task_id"`
	Changed bool  `json:"changed"`
}

// editDescriptionArgs are edit_description's; Description is nil when
// the call leaves it out.
type editDescriptionArgs struct {
	TaskID      int64   `json:"task_id"`
	Description *string `json:"description"`
}

// errDescriptionArchived refuses an edit of an archived task, as the web
// app's editor does.
const errDescriptionArchived = "task %d is archived (read-only): its description is not edited"

// errDescriptionLimit refuses a change past the ask agent's edit limit
// (store.MaxAskDescriptionEditsPerTask).
const errDescriptionLimit = "task %d reached its limit of %d description edits of yours per %s, retry later"

// editDescriptionTool is edit_description: written at once, as the web
// app's editor writes it (no command, no request_id), its editor the
// ask's agent.
func editDescriptionTool() askOwnerTool {
	def := tool{Name: ToolEditDescription, Title: "Edit description", Description: "For the owner: replace " +
		"the task's description with description, Markdown (GitHub flavour), as the owner's editor in the web " +
		"app does. Written at once, not queued: the task's transcript records the edit as yours, the task " +
		"sync never overwrites it, and changed is false when the description already was exactly that text. " +
		"Send it only when the owner's message asks for it. An archived task is refused, and so is a change past " +
		fmt.Sprintf("%d edits of yours per task within %s.", store.MaxAskDescriptionEditsPerTask, store.AgentCommandWindow),
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"description"},
			"properties": map[string]any{"task_id": ownerTaskIDProperty, "description": map[string]any{
				"type": "string", "maxLength": event.MaxSubtaskDescText, "description": "The whole new " +
					"description, Markdown; \"\" empties it."}}},
		Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true,
			"openWorldHint": false}}
	return askOwnerTool{def: def, direct: true, run: func(s *Server) runner { return s.editDescription }}
}

// editDescription is edit_description's runner.
func (s *Server) editDescription(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	agent := askerOf(ctx)
	if agent == "" {
		return nil, fail(ResultRefused, errNotAsk)
	}
	if s.reads.Descriptions == nil {
		return nil, fail(ResultUnavailable, "description edits unavailable here")
	}
	var a editDescriptionArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	if a.Description == nil {
		return nil, invalid("description is required")
	}
	if err := event.CheckDescription(*a.Description); err != nil {
		return nil, invalid("%s", strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": "))
	}
	t, terr := s.target(ctx, task, a.TaskID)
	if terr != nil {
		return nil, terr
	}
	changed, err := s.reads.Descriptions.EditAskDescription(ctx, t.ID, *a.Description, agent)
	switch {
	case errors.Is(err, store.ErrTaskArchived):
		return nil, fail(ResultRefused, errDescriptionArchived, t.ID)
	case errors.Is(err, store.ErrAgentCommandLimit):
		return nil, fail(ResultRefused, errDescriptionLimit, t.ID, store.MaxAskDescriptionEditsPerTask,
			store.AgentCommandWindow)
	case errors.Is(err, store.ErrNoTask):
		return nil, fail(ResultNotFound, "task %d not found", t.ID)
	case err != nil:
		return nil, s.unavailable("task description", err)
	}
	return structured(DescriptionEdit{TaskID: t.ID, Changed: changed}), nil
}
