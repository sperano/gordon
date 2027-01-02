package graph

import (
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// Complexity weights of the fields that read rows: each costs one, as
// any field, plus its selection and the most rows it can read, so a complexity bound
// bounds the rows a query reads, aliases included, not only its fields.
const (
	// InboxRows is the most rows inbox reads: four lists.
	InboxRows = 4 * InboxLimit
)

// PlanRows weighs a task's plan, plan revisions, plan approval and
// planning: each reads the plan's revisions, its approval and its
// planning.
const PlanRows = store.MaxPlanRevisionsPerTask + 1

// ReadyPullRequestRows weighs the inbox's readyToMergePullRequests: a
// pull request per ready task, as most have one.
const ReadyPullRequestRows = InboxLimit

// AccountLimitRows weighs accountLimits: a row per account and limit
// type, and one per account's success; a handful in practice.
const AccountLimitRows = 20

// GitHubRateLimitRows weighs githubRateLimits: a row per resource the
// worker reads (ghrate.Resources), with room to spare.
const GitHubRateLimitRows = 4

// BoardLanes are the board's lanes besides its status columns:
// needsApproval and blocked.
const BoardLanes = 2

// BoardRows is the most rows board reads: one column per status, its
// lanes, and a parent for each of their tasks.
var BoardRows = 2 * BoardColumnLimit * (len(AllTaskStatus) + BoardLanes)

// BoardPullRequestRows weighs the board's pullRequests: a pull request
// per task of its columns and its lanes, as most tasks that reach review
// have one.
var BoardPullRequestRows = BoardColumnLimit * (len(AllTaskStatus) + BoardLanes)

// BoardQueueBlockerRows weighs the board's queueBlockers: at most one row
// per task of its Queued column, of its Backlog and Waiting on you columns
// (boardPlanningColumns) and of its blocked lane.
var BoardQueueBlockerRows = BoardColumnLimit + len(boardPlanningColumns)*BoardColumnLimit + BoardColumnLimit

// BoardPlanningRows weighs the board's planning: at most one row per task
// of its Backlog and Waiting on you columns (boardPlanningColumns) and of
// its lanes.
var BoardPlanningRows = (len(boardPlanningColumns) + BoardLanes) * BoardColumnLimit

// CostRows is the most rows a task's cost reads, as weighed: its streams
// and a usage row for each (most runs have one attempt).
const CostRows = 2 * MaxTaskRunStreams

// QuickAddRows is the most rows parseQuickAdd reads besides a settings
// row per project (as newTaskOptions): a task for each relation the line
// may set.
const QuickAddRows = event.MaxNewTaskRelations

// CommandCost is a mutation's weight: each stores a command the worker
// acts on or writes a row (a project's settings or marks, an API token), so the
// complexity bound lets a request hold only a few (aliases), not
// thousands.
const CommandCost = 1000

// NewConfig is the executable schema's configuration for r: its
// resolvers, the @forwardAuthOnly directive (caller.go) and the
// complexity weights above. Serve the schema with it,
// so a complexity limit counts rows.
func NewConfig(r *Resolver) Config {
	c := Config{Resolvers: r}
	c.Complexity.Query.Inbox = func(child int) int { return 1 + child + InboxRows }
	c.Complexity.Inbox.ReadyToMergePullRequests = func(child int) int { return 1 + child + ReadyPullRequestRows }
	c.Complexity.Inbox.UnreadChats = func(child int) int { return 1 + child + UnreadChatLimit }
	c.Complexity.Query.AccountLimits = func(child int) int { return 1 + child + AccountLimitRows }
	c.Complexity.Query.GithubRateLimits = func(child int) int { return 1 + child + GitHubRateLimitRows }
	c.Complexity.Query.Board = func(child int, _ *string) int { return 1 + child + BoardRows }
	c.Complexity.Board.PullRequests = func(child int) int { return 1 + child + BoardPullRequestRows }
	c.Complexity.Board.QueueBlockers = func(child int) int { return 1 + child + BoardQueueBlockerRows }
	c.Complexity.Board.Planning = func(child int) int { return 1 + child + BoardPlanningRows }
	c.Complexity.Task.Transcript = func(child int, _ *ID, limit *int) int { return 1 + child + TranscriptRows(limit) }
	c.Complexity.Task.RunStreams = func(child int) int { return 1 + child + MaxTaskRunStreams }
	c.Complexity.Task.Cost = func(child int) int { return 1 + child + CostRows }
	c.Complexity.Task.AgentSubtasks = func(child int) int { return 1 + child + AgentSubtaskRows }
	c.Complexity.Task.OwnProposal = func(child int) int { return 1 + child + OwnProposalRows }
	planRead := func(child int) int { return 1 + child + PlanRows }
	c.Complexity.Task.Plan, c.Complexity.Task.PlanRevisions, c.Complexity.Task.PlanApproval = planRead, planRead, planRead
	c.Complexity.Task.Planning = planRead
	c.Complexity.Query.RunEvents = func(child int, _ string, _ *ID, limit *int) int {
		return 1 + child + RunEventRows(limit)
	}
	projects := len(r.Routing.Projects)
	c.Complexity.Query.NewTaskOptions = func(child int) int { return 1 + child + projects }
	c.Complexity.Query.ParseQuickAdd = func(child int, _ string, _ *string) int {
		return 1 + child + projects + QuickAddRows
	}
	c.Complexity.Query.ProjectSettings = func(child int, _ *string) int { return 1 + child + SettingsRows }
	c.Complexity.Query.APITokens = func(child int) int { return 1 + child + MaxListedEndedTokens }
	c.Complexity.Query.Tags = func(child int) int { return 1 + child + store.MaxListedTags }
	c.Complexity.Query.SearchTasks = func(child int, _ string, limit *int) int { return 1 + child + SearchRows(limit) }
	c.Complexity.Query.Notifications = func(child int) int { return 1 + child + NotificationLimit }
	c.Complexity.Query.Pods = func(child int) int { return 1 + child + PodRows }
	c.Directives.ForwardAuthOnly = forwardAuthOnly
	weighMutations(&c)
	return c
}

// weighMutations gives every mutation of c CommandCost on top of its
// selection: each stores a command, or writes a project's settings, an
// API token, a task's snooze, priority or tags, a tag, or the notifications'
// read mark.
func weighMutations(c *Config) {
	m := &c.Complexity.Mutation
	task := func(child int, _ ID, _ string) int { return child + CommandCost }
	m.StartTask = func(child int, _ ID, _ string, _ *string) int { return child + CommandCost }
	m.CancelTask, m.CloseTask, m.CompleteTask, m.Rereview, m.MergeWhenGreen, m.RunSteps = task, task, task, task, task, task
	m.RestartTask, m.RestartChatSession = task, task
	m.DeleteTask, m.CancelMergeWhenGreen, m.MergePullRequest = task, task, task
	m.SetRelation = func(child int, _ ID, _ string, _ RelationKind, _ ID, _ *bool) int { return child + CommandCost }
	m.Retract = func(child int, _ ID, _ string, _, _ *ID) int { return child + CommandCost }
	m.SendMessage = func(child int, _ ID, _ string, _ MessageMode, _ string) int { return child + CommandCost }
	m.MoveTask = func(child int, _ ID, _, _ string) int { return child + CommandCost }
	m.CreateTask = func(child int, _, _, _ string, _ *string, _ *NewTaskFields) int { return child + CommandCost }
	m.UpdateProjectSettings = func(child int, _ string, _ ProjectSettingsInput, _ *time.Time) int {
		return child + CommandCost
	}
	m.OnboardProject = func(child int, _ string, _ NewProjectInput, _ *bool) int { return child + CommandCost }
	m.MintAPIToken = func(child int, _ string, _ *int) int { return child + CommandCost }
	m.RevokeAPIToken = func(child int, _ ID) int { return child + CommandCost }
	m.CancelBuild = func(child int, _, _ string) int { return child + CommandCost }
	m.ApproveSubtasks = func(child int, _ ID, _ string, _ []ID, _ *bool) int { return child + CommandCost }
	m.ApprovePlan = func(child int, _ ID, _ string, _ int, _, _, _, _ *string) int { return child + CommandCost }
	m.KeepPlan = func(child int, _ ID, _ string, _ int) int { return child + CommandCost }
	m.PlanNow = func(child int, _ ID, _ string, _ *string) int { return child + CommandCost }
	m.CancelPlanning = func(child int, _ ID, _ string) int { return child + CommandCost }
	m.RejectSubtasks = func(child int, _ ID, _ string, _ []ID) int { return child + CommandCost }
	mark := func(child int, _ string, _ bool) int { return child + CommandCost }
	m.SetProjectFavorite, m.SetProjectArchived = mark, mark
	m.SnoozeTask = func(child int, _ ID, _ *int, _ *time.Time, _ *bool) int { return child + CommandCost }
	m.UnsnoozeTask = func(child int, _ ID) int { return child + CommandCost }
	m.SetPriority = func(child int, _ ID, _ TaskPriority) int { return child + CommandCost }
	m.SetTags = func(child int, _ ID, _ []string) int { return child + CommandCost }
	m.UpdateTag = func(child int, _, _ string, _ *string) int { return child + CommandCost }
	m.DeleteTag = func(child int, _ string) int { return child + CommandCost }
	m.MarkNotificationsRead = func(child int, _ ID, _ *ID) int { return child + CommandCost }
	m.MarkChatRead = func(child int, _ ID, _ ID) int { return child + CommandCost }
}

// TranscriptRows is the most rows a transcript page of limit reads: the
// default for nil, capped to 1 to MaxTranscriptLimit (the resolver
// refuses a limit outside, with its own error rather than the bound's).
func TranscriptRows(limit *int) int {
	n := DefaultTranscriptLimit
	if limit != nil {
		n = *limit
	}
	return min(max(n, 1), MaxTranscriptLimit)
}
