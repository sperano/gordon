package notice

import (
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/event"
)

// Blocked is what the blocker-wait notice names: a task in Doing whose
// agent waits for the open tasks blocking it.
type Blocked struct {
	Web, DoingBucket string
	// Blockers are the open tasks the agent waits for.
	Blockers []event.Task
}

// Text is the blocker-wait notice: no agent starts while a blocker is
// open, and the run starts by itself once the last one is done.
func (b Blocked) Text() string {
	c := Chain{Web: b.Web}
	links := make([]string, len(b.Blockers))
	for i, t := range b.Blockers {
		links[i] = c.TaskLink(t)
	}
	return fmt.Sprintf("<p>NOT SO FAST. THIS CARD IS IN %s, BUT IT IS BLOCKED BY %s. NO AGENT STARTS UNTIL "+
		"EVERY ONE OF THEM IS DONE; THEN THE AGENT STARTS BY ITSELF.</p>", code(b.DoingBucket),
		strings.Join(links, ", ")) + Marker(BlockerWait, "")
}
