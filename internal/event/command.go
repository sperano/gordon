package event

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
)

// SourceCommand is the model-free command source: a command the /v2/ API
// or an agent's write tool on Gordon's MCP server sent, stored in the
// inbox like a webhook and routed by the worker.
const SourceCommand Source = "command"

// CommandTask is the kind of a command on one task.
const CommandTask Kind = "command/task"

// CommandGlobal is a command on no task or project: a cancel-build.
const CommandGlobal Kind = "command/global"

// CommandName is one model-free command.
type CommandName string

// The commands. Status is no command: it is a read (GET /v2/tasks/{id}).
const (
	CommandStart  CommandName = "start"
	CommandCancel CommandName = "cancel"
	// CommandRestart restarts the task's latest run, which failed: its
	// failed Kelos Task deleted and the same run submitted again, under a
	// new name, from the failed run's stored Task (route's cmdRestart).
	CommandRestart CommandName = "restart"
	CommandClose   CommandName = "close"
	// CommandComplete closes the task as done, as a task whose work is
	// finished (a merged pull request, a chain's last subtask): its live
	// runs cancelled, the task marked done without the Won't Do label.
	CommandComplete       CommandName = "complete"
	CommandReReview       CommandName = "re-review"
	CommandMergeWhenGreen CommandName = "merge-when-green"
	// CommandCancelMergeWhenGreen turns the task's auto merge off: the
	// trusted auto-merge label a merge-when-green put on is taken off.
	CommandCancelMergeWhenGreen CommandName = "cancel-merge-when-green"
	CommandSetRelation          CommandName = "set-relation"
	// CommandRunSteps is the owner's go for the task's post-merge steps:
	// the next one runs (the first, or a failed one again).
	CommandRunSteps CommandName = "run-steps"
	// CommandRetract takes back the task's queued messages (one, by its
	// Gordon message id, or all) before their follow-up starts.
	CommandRetract CommandName = "retract"
	// CommandComment posts an agent's reply on its task (Gordon MCP
	// server's post_comment).
	CommandComment CommandName = "comment"
	// CommandCreateSubtask creates a subtask of the task
	// (create_subtask).
	CommandCreateSubtask CommandName = "create-subtask"
	// CommandSetFlag sets or clears one of the task's flags (set_flag).
	CommandSetFlag CommandName = "set-flag"
	// CommandAsk posts the owner's message to the task's project's warm
	// Session (the ask lane); its reply joins the transcript.
	CommandAsk CommandName = "ask"
	// CommandFanOut posts the owner's message to every ask Session of the
	// task's project side by side (its ask session and fan-out sessions);
	// each reply joins the transcript under its agent.
	CommandFanOut CommandName = "fan-out"
	// CommandSetFixSuggestions sets the task's fix-suggestions flag, the
	// owner's preference: whether review bots' suggestions start
	// follow-ups on its pull requests. Only the owner sends it.
	CommandSetFixSuggestions CommandName = "set-fix-suggestions"
	// CommandSetAgent makes its agent the task's one agent, the variant
	// (model) its next runs take: its agent assignee and its row's
	// agent. Only the owner sends it.
	CommandSetAgent CommandName = "set-agent"
	// CommandSetResources sets the task row's cores and memory choices,
	// which its next runs take before the configured defaults. Only the
	// owner sends it.
	CommandSetResources CommandName = "set-resources"
	// CommandSetAccount sets the task row's subscription account choice,
	// which its next runs take before their runner's default account.
	// Only the owner sends it.
	CommandSetAccount CommandName = "set-account"
	// CommandDo is the owner's message sent through Gordon (the web app's
	// reply box in do mode, the /v2/ API) rather than as a comment:
	// a Gordon-owned message, answered by the follow-up run a `/gordon`
	// comment would start. Its inbox row is the message, and that row's id
	// the message id its run is named after.
	CommandDo CommandName = "do"
	// CommandNote is the owner's note on the task, for the record: its
	// text joins the transcript as the owner's message and nothing else
	// happens. No model reads it: no run, no ask, and run prompts and the
	// MCP server's read_transcript leave it out.
	CommandNote CommandName = "note"
	// CommandMove moves the task to another configured project, its
	// Project: its project and its row's. The owner sends
	// it, and an agent on its own task or one it created
	// (AgentSharedCommands).
	CommandMove CommandName = "move"
	// CommandDelete deletes a task filed by mistake: its live runs
	// cancelled, its open agent pull request closed, an open task closed
	// as won't do, and its row marked deleted, which leaves it out of the
	// board, the list and the inbox. Nothing is erased: its page and
	// transcript stay. The owner sends it, and an ask for the owner
	// (AskOwnerCommands).
	CommandDelete CommandName = "delete"
)

// CommandNames are every command, in documentation order.
var CommandNames = []CommandName{CommandStart, CommandCancel, CommandRestart, CommandClose, CommandComplete, CommandReReview,
	CommandMergeWhenGreen, CommandCancelMergeWhenGreen, CommandSetRelation, CommandRunSteps, CommandRetract, CommandAsk, CommandFanOut, CommandDo,
	CommandNote, CommandSetFixSuggestions, CommandSetAgent, CommandSetResources, CommandSetAccount, CommandComment,
	CommandCreateSubtask,
	CommandSetFlag, CommandCreateTask, CommandCreateSubtasks, CommandWaitSubtasks, CommandApproveSubtasks, CommandRejectSubtasks, CommandWake,
	CommandMove, CommandDelete, CommandCancelBuild, CommandSetMode}

// SubtaskCommands are the agent-created subtask commands: each takes
// only its own argument (validSubtaskCommand).
var SubtaskCommands = []CommandName{CommandCreateSubtasks, CommandWaitSubtasks, CommandApproveSubtasks,
	CommandRejectSubtasks, CommandWake}

// OwnerSubtaskCommands are the owner's go and no-go on an agent's
// proposals: never an agent's (an agent must not approve its own
// proposals) nor Gordon's own, but an ask's for the owner
// (AskOwnerCommands). Parse refuses them on a synthetic row and an
// agent's row that is no ask's, and the router on Gordon's key and an
// agent's key that is no ask's.
var OwnerSubtaskCommands = []CommandName{CommandApproveSubtasks, CommandRejectSubtasks}

// MessageCommands are the commands that post the owner's text to ask
// Sessions: they take a text and nothing else. A do takes a text and
// nothing else too, but starts a follow-up run, not an ask; a note only
// records its text (OwnerMessageCommands).
var MessageCommands = []CommandName{CommandAsk, CommandFanOut}

// OwnerMessageCommands are the commands whose text is the owner's
// message: each takes a text and nothing else, and its transcript entry
// is an owner_message.
var OwnerMessageCommands = []CommandName{CommandAsk, CommandFanOut, CommandDo, CommandNote}

// AgentCommands are the commands only an agent sends, through Gordon's
// MCP server: the /v2/ API refuses them (an agent reply sent by anyone
// else would be posted as the agent's).
var AgentCommands = []CommandName{CommandComment, CommandCreateSubtask, CommandSetFlag, CommandCreateSubtasks,
	CommandWaitSubtasks}

// AgentSharedCommands are the commands an agent sends through Gordon's
// MCP server that the owner sends too (the /v2/ API and the web app take
// them): unlike AgentCommands, nothing in them is posted as the agent's.
var AgentSharedCommands = []CommandName{CommandMove, CommandSetRelation}

// AgentKeyPrefix starts the idempotency key of every command an agent's
// write tool sends; the /v2/ API refuses keys with it, so an API client's
// command never takes an agent's key on the same task.
const AgentKeyPrefix = "mcp-"

// AgentCommandHeader marks an inbox row of an agent command, which the
// worker's MCP server stores: the worker role may insert no other
// command (store.Grant's row policy).
const AgentCommandHeader = "X-Gordon-Agent-Command"

// WebCommands are the commands the web app sends through GraphQL:
// every command the owner sends through the /v2/ API, and
// create-task, cancel-build and the WebOnlyCommands. Its database role may store no other (store.Grant's row
// policy): never an agent's.
var WebCommands = []CommandName{CommandStart, CommandCancel, CommandRestart, CommandClose, CommandComplete, CommandReReview, CommandMergeWhenGreen,
	CommandCancelMergeWhenGreen, CommandSetRelation, CommandRunSteps, CommandRetract, CommandAsk, CommandFanOut, CommandDo,
	CommandNote, CommandSetFixSuggestions, CommandSetAgent, CommandSetResources, CommandSetAccount, CommandCreateTask,
	CommandApproveSubtasks,
	CommandRejectSubtasks, CommandMove, CommandDelete, CommandCancelBuild, CommandSetMode}

// WebCommandHeader marks an inbox row of a command the web app stored.
const WebCommandHeader = "X-Gordon-Web-Command"

// WebTokenHeader is, on an inbox row of a web command sent with an API
// token (the token listener), the token's id in decimal: which token
// acted, never the token or its digest. A command of the web app itself
// (forward auth) has none.
const WebTokenHeader = "X-Gordon-Web-Token"

// WebKeyPrefix starts the idempotency key of every command the web app
// stores: the client's key follows it.
const WebKeyPrefix = "web-"

// WordCommands are the commands a one-word `/gordon <command>` comment
// sends: those that take no argument.
var WordCommands = []CommandName{CommandStart, CommandCancel, CommandClose, CommandComplete, CommandReReview, CommandMergeWhenGreen,
	CommandCancelMergeWhenGreen, CommandRunSteps, CommandRetract, CommandApproveSubtasks, CommandRejectSubtasks}

// RelationKind is how a set-relation command relates its task to the
// other task.
type RelationKind string

// Relation kinds a set-relation command takes: the task's parent or
// subtask, the task blocked by or blocking the other, or related.
const (
	RelationParent    RelationKind = "parent"
	RelationSubtask   RelationKind = "subtask"
	RelationBlockedBy RelationKind = "blocked_by"
	RelationBlocking  RelationKind = "blocking"
	RelationRelated   RelationKind = "related"
)

// RelationKinds are the kinds a set-relation command takes.
var RelationKinds = []RelationKind{RelationParent, RelationSubtask, RelationBlockedBy, RelationBlocking, RelationRelated}

// actionRelationKinds are the relation_kind a set-relation action names
// each kind by (store.RelationActionParentTask, ...), the form Vikunja
// named it in: stored actions carry it.
var actionRelationKinds = map[RelationKind]string{RelationParent: "parenttask", RelationSubtask: "subtask",
	RelationBlockedBy: "blocked", RelationBlocking: "blocking", RelationRelated: "related"}

// ActionKind is the set-relation action's relation_kind for k, "" for an unknown kind.
func (k RelationKind) ActionKind() string { return actionRelationKinds[k] }

// inverseRelationKinds are the kind the other task stands to the task in
// of each kind.
var inverseRelationKinds = map[RelationKind]RelationKind{RelationParent: RelationSubtask,
	RelationSubtask: RelationParent, RelationBlockedBy: RelationBlocking, RelationBlocking: RelationBlockedBy,
	RelationRelated: RelationRelated}

// Inverse is how the other task stands to a task that stands to it as k
// (a parent's subtask, a blocker's blocked task), "" for an unknown kind.
func (k RelationKind) Inverse() RelationKind { return inverseRelationKinds[k] }

// MaxCommandKeyLength bounds a command's idempotency key.
const MaxCommandKeyLength = 128

// commandKey is what an idempotency key may hold: A-Z a-z 0-9 . _ : ~ -,
// no space or slash, so it reads unambiguously in the delivery key.
var commandKey = regexp.MustCompile(`^[A-Za-z0-9._:~-]+$`)

// MaxAgentLength bounds a start's agent name.
const MaxAgentLength = 64

// agentName is what a start's agent may hold, as an agent user's name
// does: A-Z a-z 0-9 . _ -. The router still checks it is an agent.
var agentName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// Command is a command as the inbox stores it and the router reads it.
type Command struct {
	// Key is the client's idempotency key: the same key on the same task
	// is the same command.
	Key string `json:"key"`
	// Task is the task the command is on; 0 for a create-task,
	// which names its Project instead.
	Task int64       `json:"task"`
	Name CommandName `json:"command"`
	// Project is a create-task's project (the routing configuration's
	// name), or the one a move moves its task to; "" for any other
	// command.
	Project string `json:"project,omitempty"`
	// NewTask is a create-task's task: its title, its description's
	// Markdown and its typed fields; nil for any other command.
	NewTask *CommandNewTask `json:"new_task,omitempty"`
	// Agent is the agent user a start assigns when the task has none
	// ("" takes the project's default agent), or the one a set-agent
	// makes the task's.
	Agent string `json:"agent,omitempty"`
	// Relation is a set-relation's relation; nil for any other command.
	Relation *CommandRelation `json:"relation,omitempty"`
	// Text is a comment's, an ask's or a do's Markdown; "" for any other
	// command.
	Text string `json:"text,omitempty"`
	// Subtask is a create-subtask's subtask; nil for any other command.
	Subtask *CommandSubtask `json:"subtask,omitempty"`
	// Flag is a set-flag's flag; nil for any other command.
	Flag *CommandFlag `json:"flag,omitempty"`
	// FixSuggestions is the value a set-fix-suggestions gives the task's
	// fix-suggestions flag; nil for any other command.
	FixSuggestions *bool `json:"fix_suggestions,omitempty"`
	// Message is the Gordon message (a do command's inbox row id) whose
	// queued follow-up a retract takes back; 0 takes back every queued
	// one, and any other command has none.
	Message int64 `json:"message,omitempty"`
	// Chain is the chain parent whose chain starts the task with this
	// start (its Agent then only fills a task with no agent); 0 for any
	// other command. Only a synthetic command (Gordon's own,
	// SyntheticHeader) carries it: Parse refuses it on any other.
	Chain int64 `json:"chain,omitempty"`
	// Subtasks are a create-subtasks' subtasks; nil for any other
	// command.
	Subtasks *CommandSubtasks `json:"subtasks,omitempty"`
	// WaitFor are the Gordon ids of the subtasks a wait-for-subtasks
	// waits for: empty waits for every agent subtask of the task no wake
	// reported yet.
	WaitFor []int64 `json:"wait_for,omitempty"`
	// Proposals are the proposal ids an approve or a reject decides:
	// empty only on the owner's one-word comment, which decides every
	// proposal still waiting (a command body naming none is refused).
	Proposals []int64 `json:"proposals,omitempty"`
	// Wake is the wake a wake command runs; 0 for any other command.
	Wake int64 `json:"wake,omitempty"`
	// Author is the agent a comment's reply is attributed to (a
	// workstation agent's or the global chat's identity, which has no
	// task of its own); ""
	// takes the task's agent, and any other command has none. Only an
	// agent's row (AgentCommandHeader) carries it.
	Author string `json:"author,omitempty"`
	// Resources are a set-resources' cores and memory choices; nil for
	// any other command.
	Resources *CommandResources `json:"resources,omitempty"`
	// Account is a set-account's account choice ("" for none); nil for
	// any other command.
	Account *string `json:"account,omitempty"`
	// Build is the image build a cancel-build cancels (its request id);
	// "" for any other command.
	Build string `json:"build,omitempty"`
	// Mode is the mode a set-mode gives the task (SetModes), and
	// OpsTarget its ops target (profile.OpsTargets) when Mode is ops;
	// "" for any other command.
	Mode      string `json:"mode,omitempty"`
	OpsTarget string `json:"ops_target,omitempty"`
}

// SyntheticKeyPrefix starts the idempotency key of every start command
// Gordon queues itself (a chain step, a push task's start); the /v2/ API
// refuses keys with it, so an API client's command never takes one.
const SyntheticKeyPrefix = "gordon-"

// NewTaskStartKey is the idempotency key of a created task's first
// message (its start or its ask): one per task (the command's delivery
// key names the task). A start under it is the create-task's, so the
// owner's when the owner's web command created the task.
const NewTaskStartKey = SyntheticKeyPrefix + "new-task"

// WakeCommand is the wake command Gordon queues on parent when its wake
// fires: one per wake (its key).
func WakeCommand(parent, wake int64) Command {
	return Command{Key: fmt.Sprintf("%swake-%d", SyntheticKeyPrefix, wake), Task: parent, Name: CommandWake, Wake: wake}
}

// DeliveryKey names the command: the same key on the same task (or, for
// a create-task, in the same project; for a cancel-build,
// anywhere) is one command, however often it is sent.
func (c Command) DeliveryKey() string {
	if c.globalCommand() {
		return "command/global/" + c.Key
	}
	if c.Name == CommandCreateTask {
		return c.projectDeliveryKey()
	}
	return fmt.Sprintf("command/task/%d/%s", c.Task, c.Key)
}

// validKey reports a key of 1 to MaxCommandKeyLength of commandKey's
// characters.
func validKey(key string) bool {
	return key != "" && len(key) <= MaxCommandKeyLength && commandKey.MatchString(key)
}

// errBadKey refuses a key validKey refuses.
func errBadKey() error {
	return fmt.Errorf("%w: idempotency key must be 1 to %d characters of A-Z a-z 0-9 . _ : ~ -",
		ErrMalformed, MaxCommandKeyLength)
}

// Validate reports why c is not a command the router can route, nil when
// it is one. The router still checks it against the fresh state.
func (c Command) Validate() error {
	if err := c.validAuthor(); err != nil {
		return err
	}
	if c.Name == CommandSetResources || c.Resources != nil {
		if err := c.validResources(); err != nil {
			return err
		}
	}
	if c.Name == CommandSetAccount || c.Account != nil {
		if err := c.validAccount(); err != nil {
			return err
		}
	}
	if c.Name == CommandCreateTask {
		return c.validCreateTask()
	}
	if c.Build != "" && c.Name != CommandCancelBuild {
		return fmt.Errorf("%w: only cancel-build takes a build", ErrMalformed)
	}
	if c.Name == CommandCancelBuild {
		return c.validCancelBuild()
	}
	if c.Name == CommandMove {
		return c.validMove()
	}
	if c.Name == CommandSetMode {
		if !validKey(c.Key) {
			return errBadKey()
		}
		if c.Task <= 0 {
			return fmt.Errorf("%w: task must be a positive task id", ErrMalformed)
		}
		return c.validSetMode()
	}
	if c.Mode != "" || c.OpsTarget != "" {
		return fmt.Errorf("%w: only set-mode takes a mode and an ops_target", ErrMalformed)
	}
	if err := c.validTaskCommand(); err != nil {
		return err
	}
	if c.subtaskArgsSet() && !slices.Contains(SubtaskCommands, c.Name) {
		return fmt.Errorf("%w: only the subtask commands take subtasks, proposals or a wake", ErrMalformed)
	}
	switch {
	case !validKey(c.Key):
		return errBadKey()
	case c.Task <= 0:
		return fmt.Errorf("%w: task must be a positive task id", ErrMalformed)
	case !slices.Contains(CommandNames, c.Name):
		return fmt.Errorf("%w: unknown command %q", ErrMalformed, c.Name)
	case c.Chain != 0 && (c.Name != CommandStart || c.Chain < 0 || c.Chain == c.Task):
		return fmt.Errorf("%w: only start takes a chain, another positive task id", ErrMalformed)
	case c.Message != 0 && c.Name != CommandRetract:
		return fmt.Errorf("%w: only retract takes a message", ErrMalformed)
	case c.Message < 0:
		return fmt.Errorf("%w: message must be a positive Gordon message id", ErrMalformed)
	case c.Name == CommandSetFixSuggestions:
		return c.validFixSuggestions()
	case c.FixSuggestions != nil:
		return fmt.Errorf("%w: only set-fix-suggestions takes fix_suggestions", ErrMalformed)
	case slices.Contains(SubtaskCommands, c.Name):
		return c.validSubtaskCommand()
	case c.Name == CommandSetRelation:
		return c.validRelation()
	case c.Relation != nil:
		return fmt.Errorf("%w: only set-relation takes a relation", ErrMalformed)
	case slices.Contains(AgentCommands, c.Name):
		return c.validAgentCommand()
	case slices.Contains(OwnerMessageCommands, c.Name):
		return c.validMessage()
	case c.Text != "" || c.Subtask != nil || c.Flag != nil:
		return fmt.Errorf("%w: only ask, do, comment, create-subtask and set-flag take a text, a subtask or a flag",
			ErrMalformed)
	case c.Name == CommandSetAgent && c.Agent == "":
		return fmt.Errorf("%w: set-agent needs an agent", ErrMalformed)
	case c.Agent != "" && c.Name != CommandStart && c.Name != CommandSetAgent:
		return fmt.Errorf("%w: only start and set-agent take an agent", ErrMalformed)
	case c.Agent != "" && (len(c.Agent) > MaxAgentLength || !agentName.MatchString(c.Agent)):
		return fmt.Errorf("%w: agent must be 1 to %d characters of A-Z a-z 0-9 . _ -", ErrMalformed, MaxAgentLength)
	}
	return nil
}

// validAuthor checks a comment's author: an agent name, on a comment
// only.
func (c Command) validAuthor() error {
	switch {
	case c.Author == "":
		return nil
	case c.Name != CommandComment:
		return fmt.Errorf("%w: only comment takes an author", ErrMalformed)
	case len(c.Author) > MaxAgentLength || !agentName.MatchString(c.Author):
		return fmt.Errorf("%w: author must be 1 to %d characters of A-Z a-z 0-9 . _ -", ErrMalformed, MaxAgentLength)
	}
	return nil
}

func (c Command) validRelation() error {
	switch r := c.Relation; {
	case r == nil:
		return fmt.Errorf("%w: set-relation needs a relation", ErrMalformed)
	case c.Agent != "":
		return fmt.Errorf("%w: only start and set-agent take an agent", ErrMalformed)
	case c.Text != "" || c.Subtask != nil || c.Flag != nil:
		return fmt.Errorf("%w: set-relation takes only its relation", ErrMalformed)
	case r.Kind.ActionKind() == "":
		return fmt.Errorf("%w: unknown relation kind %q", ErrMalformed, r.Kind)
	case r.Other <= 0:
		return fmt.Errorf("%w: other_task must be a positive task id", ErrMalformed)
	case r.Other == c.Task:
		return fmt.Errorf("%w: a task cannot relate to itself", ErrMalformed)
	}
	return nil
}

// removedCommandFields are the keys a command stored before their
// removal may carry. A retract stored with a comment id named one
// follow-up; read without it, it would take back every queued one.
type removedCommandFields struct {
	Comment json.RawMessage `json:"comment"`
}

// ParseCommand parses a stored command delivery's body. A body carrying
// a removed comment id is refused rather than read without it.
func ParseCommand(body []byte) (Event, error) {
	var c Command
	if err := json.Unmarshal(body, &c); err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	var removed removedCommandFields
	if err := json.Unmarshal(body, &removed); err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	if removed.Comment != nil {
		return Event{}, fmt.Errorf("%w: retract takes a message, no longer a comment", ErrMalformed)
	}
	if err := c.Validate(); err != nil {
		return Event{}, err
	}
	key := c.DeliveryKey()
	ev := Event{Source: SourceCommand, Kind: c.Kind(), Action: string(c.Name), DeliveryKey: key, RequestKey: key,
		Command: &c}
	if ev.Kind == CommandTask {
		ev.OnTask = &OnTask{Task: Task{ID: c.Task}}
	}
	return ev, nil
}
