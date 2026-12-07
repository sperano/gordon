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
	"run_streams", "run_attempts", "run_events", "task_attachments", "task_attachment_chunks"}

// webRunColumns are the runs columns the web role reads: a task's runs
// (identity holds the task id and the variant), never the built Task or
// the profile.
const webRunColumns = "name, family, identity, state, phase, generation, created_at, updated_at"

// The web role's insert check on the inbox (AcceptWebCommand): only a
// command row with the web command header, a start or a close
// (event.WebCommands) without a chain, under a key starting with
// event.WebKeyPrefix, and neither the synthetic nor the agent command
// header, which a column grant cannot express.
const (
	webInsertPolicy    = "gordon_web_commands_only"
	webInsertCondition = "source = '" + string(event.SourceCommand) + "' AND kind = '" + string(event.CommandTask) +
		"' AND headers ? '" + event.WebCommandHeader + "' AND NOT headers ? '" + SyntheticHeader +
		"' AND NOT headers ? '" + event.AgentCommandHeader + "' AND delivery_key LIKE 'command/task/%/" +
		event.WebKeyPrefix + "%' AND convert_from(body, 'UTF8')::jsonb ->> 'command' IN (" + webCommandList +
		") AND NOT convert_from(body, 'UTF8')::jsonb ? 'chain'"
	webCommandList = "'" + string(event.CommandStart) + "', '" + string(event.CommandClose) + "'"
)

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
		"GRANT INSERT (" + workerInboxInsert + ") ON inbox TO " + role,
		"GRANT SELECT (id) ON inbox TO " + role,
	}
}
