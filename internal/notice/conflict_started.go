package notice

import "fmt"

// ConflictStarted is the kind of the notice a conflict run posts on its
// pull request once it is submitted: the agent is on the conflicts.
const ConflictStarted = "conflict-started"

// ConflictStartedText is the conflict-started notice, in Markdown, of
// the conflict run task.
func ConflictStartedText(task string) string {
	return fmt.Sprintf("THIS PULL REQUEST HAS MERGE CONFLICTS WITH ITS BASE BRANCH. "+
		"A KELOS AGENT IS WORKING ON RESOLVING THEM (KELOS TASK %s).\n\n%s", mdCode(task), startCloser)
}
