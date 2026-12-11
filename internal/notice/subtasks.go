package notice

import (
	"fmt"
	"strings"
)

// Kinds of the agent-created subtask notices on the parent (no legacy
// marker kinds): both are rendered by their decision (the action's
// detail).
const (
	// SubtasksProposed lists the subtasks an agent proposed that wait
	// for the owner's go, once per create-subtasks.
	SubtasksProposed = "subtasks-proposed"
	// SubtasksSettled reports what happened to each subtask an agent
	// waited for, once per wake, as its next run starts.
	SubtasksSettled = "subtasks-settled"
)

// Proposed is one proposal a subtasks-proposed notice lists.
type Proposed struct {
	Title string
	Mode  string
}

// ProposedText is the parent's notice that agent proposes subtasks
// waiting for the owner's go: each by title and mode, and the commands
// that approve or reject them all (trigger is the `/gordon` trigger).
func ProposedText(agent, trigger string, items []Proposed) string {
	var b strings.Builder
	verb := "WAIT"
	if len(items) == 1 {
		verb = "WAITS"
	}
	fmt.Fprintf(&b, "SUBTASKS PROPOSED: AGENT %s PROPOSES %d SUBTASK%s THAT %s FOR YOUR GO.\n\n",
		code(agent), len(items), plural(len(items), "S"), verb)
	for i, it := range items {
		fmt.Fprintf(&b, "%d. %s (%s)\n", i+1, mdText(it.Title), code(it.Mode))
	}
	fmt.Fprintf(&b, "\nAPPROVE OR REJECT THEM ONE BY ONE ON THE TASK'S PAGE, OR ALL AT ONCE WITH %s OR %s. "+
		"NOTHING STARTS BEFORE YOUR GO.", code(trigger+" approve-subtasks"), code(trigger+" reject-subtasks"))
	return b.String()
}

// Settled is one subtask a subtasks-settled notice reports: its Gordon
// id (0 for a proposal never created), title, mode and outcome.
type Settled struct {
	TaskID  int64
	Title   string
	Mode    string
	Outcome string
}

// SettledText is the parent's notice that every subtask its agent waited
// for is settled, each with its outcome (the wake's run, when the task
// takes one, starts with its own notice).
func SettledText(agent string, items []Settled) string {
	var b strings.Builder
	fmt.Fprintf(&b, "SUBTASKS SETTLED: EVERY SUBTASK AGENT %s WAITED FOR IS SETTLED.\n", code(agent))
	for _, it := range items {
		id := "PROPOSAL"
		if it.TaskID > 0 {
			id = fmt.Sprintf("TASK %d", it.TaskID)
		}
		fmt.Fprintf(&b, "\n- %s %s (%s): %s", id, mdText(it.Title), code(it.Mode), code(it.Outcome))
	}
	return b.String()
}

// plural is s unless n is 1.
func plural(n int, s string) string {
	if n == 1 {
		return ""
	}
	return s
}
