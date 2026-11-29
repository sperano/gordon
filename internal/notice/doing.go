package notice

import "fmt"

// DoingUnassigned is the kind of the notice on a task whose card entered
// the Doing bucket with no agent user among its assignees: no agent
// starts on it, and nothing else would say so.
const DoingUnassigned = "doing-unassigned"

// Unassigned is what the doing-unassigned notice names.
type Unassigned struct {
	DoingBucket, NoAgentLabel string
	AgentUsers                []string
}

// Text is the doing-unassigned notice: why no agent starts, and the two
// ways out (an agent user, or the no-agent label for the owner's own
// work).
func (u Unassigned) Text() string {
	return fmt.Sprintf("<p>THIS CARD IS IN %s, BUT NO AGENT USER IS ASSIGNED TO IT, SO NO AGENT WILL START. "+
		"ASSIGN EXACTLY ONE OF %s AND THE AGENT STARTS ON THAT EDIT. IF THIS ONE IS YOURS, ADD %s AND I'LL "+
		"STAY OUT OF IT.</p>", code(u.DoingBucket), codes(u.AgentUsers), code(u.NoAgentLabel)) +
		Marker(DoingUnassigned, "")
}
