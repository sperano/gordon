package store

import (
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
)

// webTables are the tables the web role reads whole (the web app's API,
// internal/store's web reads, the imported attachments' list and
// content); it reads only webRunColumns of runs.
var webTables = []string{
	"agent_subtasks",
	"ask_drafts",
	"builder_probes",
	"github_rate_limits",
	"global_chat_entries",
	"global_session",
	"global_settings",
	"image_builds",
	"plan_revisions",
	"project_settings",
	"pull_request_files",
	"pull_request_merges",
	"run_attempts",
	"run_events",
	"run_streams",
	"subtask_wakes",
	"task_attachment_chunks",
	"task_attachments",
	"task_planning",
	"task_plans",
	"task_pull_requests",
	"task_relations",
	"tasks",
	"transcript_entries",
}

// webOwnTables are the tables only the web role uses: no other role may
// touch them (each role's REVOKE covers them, and no other GRANT names
// them).
var webOwnTables = []string{
	"api_tokens",
	"chat_reads",
	"project_marks",
}

// tagTables are the owner's tags: the web role reads and writes them
// (webTagInsert, webTagUpdate, webTaskTagInsert); the worker only reads
// tagColumns and taskTagColumns of them, as its MCP server's task search
// reads a task's tags (taskViewColumns); the receiver never touches them.
var tagTables = []string{
	"tags",
	"task_tags",
}

// webDescriptionColumns are the task columns the description editor
// writes (store.EditTaskDescription); the transcript entry of the edit is
// the trigger's, which runs as its owner.
const webDescriptionColumns = "description, description_format, description_edited_at, description_edited_by, updated_at"

// webTitleColumns are the task columns the title editor writes
// (store.EditTaskTitle); the transcript entry of the edit is the
// trigger's, which runs as its owner.
const webTitleColumns = "title, title_edited_at, title_edited_by, updated_at"

// API token rights of the web role (store.MintAPIToken and the others):
// it inserts a token's owner, name, digest and expiry (never its id or
// creation time), reads every column (no column holds a token: only its
// digest is stored), and updates only the revocation and the last use.
// No DELETE: a revoked token stays listed.
const (
	webTokenInsert = "owner, name, token_hash, expires_at"
	webTokenUpdate = "last_used_at, revoked_at"
)

// Project mark rights of the web role (store.MarkProject): it inserts a
// project's first mark and updates the marks and who set them, never
// the project; no DELETE.
const (
	webMarkInsert = "project, favorite, archived, updated_by"
	webMarkUpdate = "favorite, archived, updated_at, updated_by"
)

// Chat read rights of the web role (store.MarkChatRead): it inserts a
// chat's first mark and moves its mark forward, never its task; no
// DELETE.
const (
	webChatReadInsert = "task_id, read_through"
	webChatReadUpdate = "read_through, read_at"
)

// Attachment rights of the web role (store.CopyUploadsUnarchived): it
// inserts the columns an upload's copy writes, never an id, and the
// copy's chunks.
const (
	webAttachmentInsert = "upload_id, task_id, file_name, content_type, size, created_at, author, bytes, sha256"
	webChunkInsert      = "attachment_id, n, data"
)

// webPriorityColumns are the tasks columns the web role updates for the
// owner's priority (store.SetTaskPriority).
const webPriorityColumns = "priority, updated_at"

// Tag rights of the web role (store.SetTaskTags, store.UpdateTag,
// store.DeleteTag): it creates a tag by name and color (never its
// creation time), renames and recolors one, deletes one; it puts a tag
// on a task and takes it off. Only setTags marks the task changed
// (webPriorityColumns' updated_at). The web role and the worker read the
// columns tagColumns and taskTagColumns name, never a creation time.
const (
	webTagInsert     = "name, color"
	webTagUpdate     = "name, color"
	webTaskTagInsert = "task_id, tag"
	tagColumns       = "name, color"
	taskTagColumns   = "task_id, tag"
)

// webGlobalSessionColumns are the global_session columns the web role
// updates: the owner's choice of template (store.SetGlobalSessionTemplate),
// never what the worker saw running.
const webGlobalSessionColumns = "template, revision, updated_at, updated_by"

// webSnoozeColumns are the tasks columns the web role updates for the
// owner's snooze (store.SnoozeTask); webDescriptionColumns are the
// description editor's, and it updates no other field.
const webSnoozeColumns = "snoozed_until, snoozed_for_blockers"

// webRunColumns are the runs columns the web role reads: a task's runs
// (identity holds the task id and the variant) and a project's (its slot
// use), never the built Task or the profile; its inbox_id, the
// generation its completion is recorded under (a run's end); and its
// account, generated from the profile (a run's account).
const webRunColumns = "name, family, project, identity, state, phase, generation, created_at, updated_at, inbox_id, account"

// webCompletionColumns are the run_completions columns the web role
// reads: each account's limit stops and successes (AccountActivitySince),
// (recorded_at standing in for a missing completion time), and how a
// task's run ended (its name and generation, the Task's UID, message,
// final answer, start and head), shown on its task page.
const webCompletionColumns = "credential, phase, completed_at, recorded_at, results, name, inbox_id, task_uid, " +
	"message, response, started_at, head_sha"

// webInboxColumns are the inbox columns the web role reads: a stored
// command's id (RETURNING) and, by its delivery key, how far it got
// (CommandStatus), never its body or its headers; of its own rows only
// (webReadCondition).
const webInboxColumns = "id, delivery_key, state, last_error"

// webInsertPolicy names the web role's insert check on the inbox.
const webInsertPolicy = "gordon_web_commands_only"

// webReadPolicy names the web role's read filter on the inbox.
const webReadPolicy = "gordon_web_reads_own_commands"

// webReadCondition is the rows of the inbox the web role reads: the
// commands it stored (the web command header, neither a synthetic nor an
// agent's), never a webhook's, the worker's or an agent's row.
var webReadCondition = "source = '" + string(event.SourceCommand) + "' AND headers ? '" + event.WebCommandHeader +
	"' AND NOT headers ? '" + SyntheticHeader + "' AND NOT headers ? '" + event.AgentCommandHeader + "'"

// webInsertCondition is the web role's insert check on the inbox
// (AcceptWebCommand), which a column grant cannot express: only a command
// row with the web command header and neither the synthetic nor the
// agent command header, without a chain, under a key starting with
// event.WebKeyPrefix, and either a task command of event.WebCommands
// (kind event.CommandTask), a create-task (kind event.CommandProject),
// or a cancel-build command (kind event.CommandGlobal):
// never an agent's command.
var webInsertCondition = "source = '" + string(event.SourceCommand) + "' AND headers ? '" + event.WebCommandHeader +
	"' AND NOT headers ? '" + SyntheticHeader + "' AND NOT headers ? '" + event.AgentCommandHeader +
	"' AND NOT " + webBody + " ? 'chain' AND ((kind = '" + string(event.CommandTask) +
	"' AND delivery_key LIKE 'command/task/%/" + event.WebKeyPrefix + "%' AND " + webBody + " ->> 'command' IN (" +
	sqlList(webTaskCommands()) + ")) OR (kind = '" + string(event.CommandProject) +
	"' AND delivery_key LIKE 'command/project/%/" + event.WebKeyPrefix + "%' AND " + webBody + " ->> 'command' = '" +
	string(event.CommandCreateTask) + "') OR (kind = '" + string(event.CommandGlobal) +
	"' AND delivery_key LIKE 'command/global/" + event.WebKeyPrefix + "%' AND " + webBody + " ->> 'command' IN (" +
	sqlList(webGlobalCommands) + ")))"

// webGlobalCommands are the web commands on no task or project.
var webGlobalCommands = []string{string(event.CommandCancelBuild)}

// webBody is an inbox row's body as JSON, in webInsertCondition.
const webBody = "convert_from(body, 'UTF8')::jsonb"

// webTaskCommands are the web commands on a task: every one but
// create-task, which is on a project, and the global ones.
func webTaskCommands() []string {
	var out []string
	for _, c := range event.WebCommands {
		if c != event.CommandCreateTask && !slices.Contains(webGlobalCommands, string(c)) {
			out = append(out, string(c))
		}
	}
	return out
}

// sqlList is values as a list of SQL string literals; each holds only
// a command name's characters, never a quote.
func sqlList(values []string) string {
	return "'" + strings.Join(values, "', '") + "'"
}

// webGrants are the statements granting name (none when "") the web
// role's rights, after revoking every other: the reads, the edit of a
// project's settings (receiverSettingsColumns: never its name, never a
// new row), the insert of a web command and its row's progress
// (webInboxColumns), never a stored body, a task's snooze
// (webSnoozeColumns), title (webTitleColumns) and priority
// (webPriorityColumns), the global chat's
// Session template (webGlobalSessionColumns), the cores and memory
// defaults of the settings (webResourceDefaultColumns), the API tokens
// (webTokenInsert, webTokenUpdate), the tags (webTagInsert,
// webTagUpdate, webTaskTagInsert), the creation of a project's chat task
// (projectChatFunction), and the notifications' read mark
// and the push subscriptions (webPushGrants), and the page views
// (webPageViewGrants).
func webGrants(name, revoke, usage string) []string {
	if name == "" {
		return nil
	}
	role := pgx.Identifier{name}.Sanitize()
	return append([]string{revoke + role, usage + role,
		"GRANT SELECT ON " + strings.Join(versionTables, ", ") + " TO " + role,
		"GRANT SELECT ON " + strings.Join(webTables, ", ") + " TO " + role,
		"GRANT SELECT (" + webRunColumns + ") ON runs TO " + role,
		"GRANT UPDATE (" + webSnoozeColumns + ") ON tasks TO " + role,
		"GRANT SELECT (" + webCompletionColumns + ") ON run_completions TO " + role,
		// The settings page's edit: the columns the /v2/ settings route
		// writes, through the same code (settings.Apply).
		"GRANT UPDATE (" + receiverSettingsColumns + ") ON project_settings TO " + role,
		"GRANT UPDATE (" + globalSettingsUpdate + ") ON global_settings TO " + role,
		// The cores and memory defaults, which only the web app's
		// settings page edits: the receiver keeps them.
		"GRANT UPDATE (" + webResourceDefaultColumns + ") ON project_settings TO " + role,
		"GRANT UPDATE (" + webResourceDefaultColumns + ") ON global_settings TO " + role,
		"GRANT UPDATE (" + webDescriptionColumns + ") ON tasks TO " + role,
		"GRANT UPDATE (" + webTitleColumns + ") ON tasks TO " + role,
		"GRANT UPDATE (" + webPriorityColumns + ") ON tasks TO " + role,
		"GRANT UPDATE (" + webGlobalSessionColumns + ") ON global_session TO " + role,
		"GRANT INSERT (" + workerInboxInsert + ") ON inbox TO " + role,
		"GRANT SELECT (" + webInboxColumns + ") ON inbox TO " + role,
		"GRANT SELECT, INSERT (" + webTokenInsert + "), UPDATE (" + webTokenUpdate + ") ON api_tokens TO " + role,
		"GRANT SELECT, INSERT (" + webMarkInsert + "), UPDATE (" + webMarkUpdate + ") ON project_marks TO " + role,
		"GRANT SELECT, INSERT (" + webChatReadInsert + "), UPDATE (" + webChatReadUpdate + ") ON chat_reads TO " + role,
		"GRANT SELECT (" + tagColumns + "), INSERT (" + webTagInsert + "), UPDATE (" + webTagUpdate +
			"), DELETE ON tags TO " + role,
		"GRANT SELECT (" + taskTagColumns + "), INSERT (" + webTaskTagInsert + "), DELETE ON task_tags TO " + role,
		// The files attached in the web app (store.StoreUpload), copied
		// into an existing task's attachments (store.CopyUploadsUnarchived).
		"GRANT SELECT, INSERT ON " + strings.Join(uploadTables, ", ") + " TO " + role,
		"GRANT INSERT (" + webAttachmentInsert + ") ON task_attachments TO " + role,
		"GRANT INSERT (" + webChunkInsert + ") ON task_attachment_chunks TO " + role,
		// A project's chat task, created on its first read (ProjectChatTask).
		"GRANT EXECUTE ON FUNCTION " + projectChatFunction + " TO " + role,
	}, append(webPushGrants(role), webPageViewGrants(role)...)...)
}
