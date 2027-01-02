package graph

import (
	"context"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Store is what the resolvers read (internal/store's web reads) and the
// web app's commands they store.
type Store interface {
	TaskView(ctx context.Context, id int64) (store.TaskView, error)
	// GlobalChatTask is the global chat task's Gordon id, twice
	// (store.ErrNoGlobalChat without one).
	GlobalChatTask(ctx context.Context) (int64, error)
	// ProjectChatTask is the Gordon id of project's chat task, created
	// on its first read.
	ProjectChatTask(ctx context.Context, project string) (int64, error)
	// GlobalSessionState is the owner's choice of the global chat's
	// Session template and the Session last seen running;
	// SetGlobalSessionTemplate records a choice.
	GlobalSessionState(ctx context.Context) (store.GlobalSession, error)
	SetGlobalSessionTemplate(ctx context.Context, template, by string) (store.GlobalSession, error)
	Tasks(ctx context.Context, q store.TaskQuery) ([]store.TaskView, map[store.TaskLane]int, error)
	// SearchTasks are the tasks a search finds (store.Store.SearchTasks).
	SearchTasks(ctx context.Context, q store.TaskSearch) ([]store.TaskView, error)
	RelatedViews(ctx context.Context, id int64) ([]store.RelatedView, error)
	BlockedByAmong(ctx context.Context, ids []int64) ([]store.BlockedByEdge, error)
	FirstParents(ctx context.Context, ids []int64) ([]store.ParentView, error)
	// FirstOpenBlockers are the open blocker of each of ids that has one:
	// the board's Queued column's exact wait reason.
	FirstOpenBlockers(ctx context.Context, ids []int64) ([]store.BlockerView, error)
	LastMessages(ctx context.Context, ids []int64) ([]store.TaskMessage, error)
	TaskRuns(ctx context.Context, key int64) ([]store.RunView, error)
	TaskPullRequests(ctx context.Context, key int64) ([]store.PRLink, error)
	// PullRequestsOf are the pull requests linked to the tasks of Gordon
	// ids ids, by Gordon id, then each task's highest number first.
	PullRequestsOf(ctx context.Context, ids []int64) ([]store.PRLink, error)
	TaskTranscript(ctx context.Context, id, after int64, limit int) ([]store.TranscriptRecord, error)
	// AskDrafts are the reply drafts of the asks of the task whose task
	// key is task, in key order: each until its reply is recorded or its
	// ask dead-letters (store.Store.AskDrafts).
	AskDrafts(ctx context.Context, task int64) ([]store.AskDraft, error)
	TaskProjects(ctx context.Context) ([]string, error)
	TaskRunStreams(ctx context.Context, key int64, limit int) ([]store.RunStreamView, error)
	// BuildRunStream is the stream of a build Task, by name;
	// store.ErrNoRunStream when there is none.
	BuildRunStream(ctx context.Context, name string) (store.RunStreamView, error)
	RunEvents(ctx context.Context, uid string, after int64, limit int) ([]store.StoredRunEvent, error)
	// BuildsView is the image build queues and builders now, each key's
	// perKey latest finished builds (store.Store.BuildsView).
	BuildsView(ctx context.Context, perKey int) (store.BuildsView, error)
	// ImageBuild is the build a request id names; store.ErrBuildNotFound
	// when none does.
	ImageBuild(ctx context.Context, id string) (store.ImageBuild, error)
	// BuildsOfCommits are the builds of commits shas
	// (store.Store.BuildsOfCommits).
	BuildsOfCommits(ctx context.Context, shas []string) ([]store.ImageBuild, error)
	TaskUsage(ctx context.Context, taskID int64, limit int) (store.TaskUsageView, error)
	RunSlotUse(ctx context.Context, project string) (store.SlotUse, error)
	// AccountActivitySince is each account's limit stops and latest
	// success among the runs completed since a time.
	AccountActivitySince(ctx context.Context, since time.Time) ([]store.AccountActivity, error)
	// GitHubRateLimits are the App installation's rate limits the
	// worker last read, by resource.
	GitHubRateLimits(ctx context.Context) ([]store.GitHubRateLimit, error)
	OpenPullRequestFiles(ctx context.Context, taskIDs []int64) (map[int64][]string, error)
	// EntryTask is the task whose transcript holds an entry;
	// store.ErrNoEntry when there is none.
	EntryTask(ctx context.Context, id int64) (int64, error)
	// MissingUploads are the ids among ids with no stored upload (a new
	// task's attachments), in ids' order.
	MissingUploads(ctx context.Context, ids []int64) ([]int64, error)
	// EntriesByKey are the transcript entries recorded under keys.
	EntriesByKey(ctx context.Context, keys []string) ([]store.TranscriptRecord, error)
	// CommandStatus is how far the command stored under a delivery key
	// got (its inbox row); ok is false when none is stored.
	CommandStatus(ctx context.Context, deliveryKey string) (st store.CommandStatus, ok bool, err error)
	// GordonTaskByCreateKey is the Gordon id of the task a create key
	// made; ok is false while there is none.
	GordonTaskByCreateKey(ctx context.Context, createKey string) (id int64, ok bool, err error)
	// ProjectSettings are a project's defaults, which a new task takes;
	// store.ErrNoProjectSettings for a project without a row.
	ProjectSettings(ctx context.Context, project string) (store.ProjectSettings, error)
	// UpdateProjectSettings replaces a project's settings, and
	// UpdateProjectSettingsIf only those unchanged since unchanged
	// (store.ErrSettingsChanged otherwise): the settings page's write.
	UpdateProjectSettings(ctx context.Context, p store.ProjectSettings) (store.ProjectSettings, error)
	UpdateProjectSettingsPreservingColor(ctx context.Context, p store.ProjectSettings) (store.ProjectSettings, error)
	UpdateProjectSettingsIf(ctx context.Context, p store.ProjectSettings, unchanged time.Time) (store.ProjectSettings, error)
	UpdateProjectSettingsPreservingColorIf(ctx context.Context, p store.ProjectSettings, unchanged time.Time) (store.ProjectSettings, error)
	// AutoMergeDefault is a new task's auto-merge default in a project:
	// its setting, else the global one (store.Store.AutoMergeDefault).
	AutoMergeDefault(ctx context.Context, project string) (bool, error)
	// GlobalSettings reads, and UpdateGlobalSettings replaces, the
	// settings that are no project's: the settings page's.
	GlobalSettings(ctx context.Context) (store.GlobalSettings, error)
	UpdateGlobalSettings(ctx context.Context, g store.GlobalSettings) (store.GlobalSettings, error)
	// ResourceDefaults are a project's cores and memory defaults at each
	// level: its settings' and the global ones
	// (store.Store.ResourceDefaults).
	ResourceDefaults(ctx context.Context, project string) (store.ResourceDefaultLevels, error)
	// AgentDefaults are a project's default agents at each level: its
	// settings', then the global ones (store.Store.AgentDefaults).
	AgentDefaults(ctx context.Context, project string) (store.AgentDefaultLevels, error)
	// AskActivity is what the transcripts hold of a project's ask lane.
	AskActivity(ctx context.Context, project, session string) (store.AskActivity, error)
	// EditTaskDescription is the description editor's write
	// (store.Store.EditTaskDescription).
	EditTaskDescription(ctx context.Context, id int64, text, by string) (bool, error)
	// EditTaskTitle is the title editor's write
	// (store.Store.EditTaskTitle).
	EditTaskTitle(ctx context.Context, id int64, title, by string) (bool, error)
	// AcceptWebCommand is the other write: the web app's commands.
	AcceptWebCommand(ctx context.Context, c event.Command, tokenID int64) (string, bool, error)
	// TokenStore is the API tokens' (the token settings section).
	TokenStore
	// ProjectMarkStore is the project marks' (favorite, archived).
	ProjectMarkStore
	// SetTaskPriority sets a task's priority (store.Store.SetTaskPriority).
	SetTaskPriority(ctx context.Context, id int64, p store.TaskPriority) (bool, error)
	// Tags, SetTaskTags, UpdateTag and DeleteTag are the owner's tags'
	// (store.Store.Tags and the others).
	Tags(ctx context.Context) ([]store.Tag, error)
	SetTaskTags(ctx context.Context, id int64, names []string) (bool, error)
	UpdateTag(ctx context.Context, name string, e store.TagEdit) (store.Tag, error)
	DeleteTag(ctx context.Context, name string) (bool, error)
	// SnoozeTask sets a task's snooze (store.Store.SnoozeTask).
	SnoozeTask(ctx context.Context, id int64, s store.Snooze) (store.Snooze, error)
	// AgentSubtasksOf are the subtasks the agent of task (its Gordon id)
	// created, and its pending wake.
	AgentSubtasksOf(ctx context.Context, task int64) (route.AgentSubtasks, error)
	// ProposalOf is the proposal task (its Gordon id) was created for,
	// ID 0 when it is no agent's subtask.
	ProposalOf(ctx context.Context, task int64) (store.OwnProposal, error)
	// PlanOf is the plan of task (its Gordon id): its revisions, oldest
	// first, and its approval.
	PlanOf(ctx context.Context, task int64) (store.TaskPlan, error)
	// PlanningOf is the planning activity of each of ids that has one:
	// the board's planning badge, in one read for many tasks.
	PlanningOf(ctx context.Context, ids []int64) ([]store.TaskPlanning, error)
	// TaskAttachments are a task's attachments.
	TaskAttachments(ctx context.Context, id int64) ([]store.StoredAttachment, error)
	// UploadStore attaches uploads to an existing task.
	UploadStore
	notificationStore
	webPushStore
	pageViewStore
	chatReadStore
}
