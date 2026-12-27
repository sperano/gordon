// Package session is the agent session store's HTTP side: the routes
// through which a run uploads its Claude Code session file (the
// conversation's JSONL) and reads it back, and the session id Gordon
// picks for a task. A run's pod uploads its file at exit and resumes the
// task's latest; an ask Session's turn on a task does the same with the
// task's ask token, so the task's asks and runs continue one
// conversation. The files live in Postgres, never on a branch: they hold
// everything the model saw. An agent authenticates with its task's MCP
// token (or ask token) and reaches its own task's sessions only.
package session

import (
	"strconv"

	"github.com/google/uuid"
)

// namespace is the UUID namespace of Gordon's session ids: fixed, so a
// task's id never changes.
var namespace = uuid.MustParse("6cd5a652-3cba-43c4-a25f-f06cfbbaa0a3")

// idPrefix is what an id's name holds before the task id, so a later
// scheme can pick other ids.
const idPrefix = "gordon/session/v1/task/"

// ID is the Claude Code session id Gordon chooses for task task's
// conversation: a name-based UUID (version 5) of the task id. Every run
// of the task gets the same id, so a resumed run continues one session
// and a rebuilt Task renders the same spec.
func ID(task int64) string {
	return uuid.NewSHA1(namespace, []byte(idPrefix+strconv.FormatInt(task, 10))).String()
}
