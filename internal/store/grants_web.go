package store

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
)

// webTables are the tables the web role reads whole (the web app's API,
// internal/store's web reads, the imported attachments' list and
// content); it reads only webRunColumns of runs.
var webTables = []string{"tasks", "task_relations", "task_pull_requests", "transcript_entries",
	"run_streams", "run_attempts", "run_events", "pull_request_files", "task_attachments", "task_attachment_chunks"}

// webRunColumns are the runs columns the web role reads: a task's runs
// (identity holds the task id and the variant) and a project's (its slot
// use), never the built Task or the profile.
const webRunColumns = "name, family, project, identity, state, phase, generation, created_at, updated_at"

// webSettingsColumns are the project_settings columns the web role
// reads: a project's concurrency slots (RunSlotUse).
const webSettingsColumns = "project, concurrency_slots"

// webInsertPolicy names the web role's insert check on the inbox.
const webInsertPolicy = "gordon_web_commands_only"

// webInsertCondition is the web role's insert check on the inbox
// (AcceptWebCommand), which a column grant cannot express: only a command
// row with the web command header and neither the synthetic nor the
// agent command header, without a chain, under a key starting with
// event.WebKeyPrefix, and either a task command of event.WebCommands
// (kind event.CommandTask) or a create-task (kind event.CommandProject):
// never an agent's command.
var webInsertCondition = "source = '" + string(event.SourceCommand) + "' AND headers ? '" + event.WebCommandHeader +
	"' AND NOT headers ? '" + SyntheticHeader + "' AND NOT headers ? '" + event.AgentCommandHeader +
	"' AND NOT " + webBody + " ? 'chain' AND ((kind = '" + string(event.CommandTask) +
	"' AND delivery_key LIKE 'command/task/%/" + event.WebKeyPrefix + "%' AND " + webBody + " ->> 'command' IN (" +
	sqlList(webTaskCommands()) + ")) OR (kind = '" + string(event.CommandProject) +
	"' AND delivery_key LIKE 'command/project/%/" + event.WebKeyPrefix + "%' AND " + webBody + " ->> 'command' = '" +
	string(event.CommandCreateTask) + "'))"

// webBody is an inbox row's body as JSON, in webInsertCondition.
const webBody = "convert_from(body, 'UTF8')::jsonb"

// webTaskCommands are the web commands on a task: every one but
// create-task, which is on a project.
func webTaskCommands() []string {
	var out []string
	for _, c := range event.WebCommands {
		if c != event.CommandCreateTask {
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
// role's rights, after revoking every other: the reads, and the insert
// of a web command (its row's id for RETURNING), never a stored body.
func webGrants(name, revoke, usage string) []string {
	if name == "" {
		return nil
	}
	role := pgx.Identifier{name}.Sanitize()
	return []string{revoke + role, usage + role,
		"GRANT SELECT ON " + strings.Join(versionTables, ", ") + " TO " + role,
		"GRANT SELECT ON " + strings.Join(webTables, ", ") + " TO " + role,
		"GRANT SELECT (" + webRunColumns + ") ON runs TO " + role,
		"GRANT SELECT (" + webSettingsColumns + ") ON project_settings TO " + role,
		"GRANT INSERT (" + workerInboxInsert + ") ON inbox TO " + role,
		"GRANT SELECT (id) ON inbox TO " + role,
	}
}
