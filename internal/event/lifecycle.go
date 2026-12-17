package event

import (
	"slices"
	"time"
)

// Related is one related task as Vikunja embeds it in related_tasks: its
// own labels and relations are not included.
type Related struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id,omitempty"`
	Title     string `json:"title,omitempty"`
	Index     int64  `json:"index,omitempty"`
	Done      bool   `json:"done"`
}

// Relations are the relation kinds the lifecycle and the task sync read.
type Relations struct {
	// BlockedBy are the tasks this one waits for (Vikunja's "blocked").
	BlockedBy []Related `json:"blocked_by,omitempty"`
	// Blocking are the tasks waiting for this one (Vikunja's "blocking").
	Blocking []Related `json:"blocking,omitempty"`
	Subtasks []Related `json:"subtasks,omitempty"`
	Parents  []Related `json:"parents,omitempty"`
	// Related are the tasks plainly linked to this one (Vikunja's
	// "related"): only the task sync reads them.
	Related []Related `json:"related,omitempty"`
}

// OpenBlockers are the tasks blocking t that are not done.
func (t Task) OpenBlockers() []Related {
	var out []Related
	for _, b := range t.Relations.BlockedBy {
		if !b.Done {
			out = append(out, b)
		}
	}
	return out
}

// TaskComment is a message on a task's thread, as the router and the
// lifecycle read it: a Vikunja comment, or a message Gordon recorded
// itself (transcript.Comments).
type TaskComment struct {
	// ID is the Vikunja comment's id, 0 for a message Gordon recorded
	// itself (a notice, an agent's reply, the owner's message sent
	// through Gordon), which Entry names instead.
	ID int64 `json:"id"`
	// Entry is the message's transcript entry, 0 when it was read from
	// Vikunja.
	Entry  int64  `json:"entry,omitempty"`
	Author string `json:"author"`
	// Body is the message's HTML: Vikunja's, or a message Gordon
	// recorded rendered from its Markdown.
	Body string `json:"body"`
	// Markdown is a message Gordon recorded as written, "" for a Vikunja
	// comment.
	Markdown string `json:"markdown,omitempty"`
	// Key is the key of the entry Gordon recorded ("" for none): a
	// notice's is its action's key (action.Notice).
	Key string `json:"key,omitempty"`
	// Notice is set on a notice Gordon recorded on the thread (a
	// transcript entry of source gordon and kind notice): the only
	// messages that count as Gordon's notices, whoever their author.
	Notice  bool      `json:"notice,omitempty"`
	Created time.Time `json:"created,omitzero"`
	// Reactions maps a reaction value to the usernames who left it.
	Reactions map[string][]string `json:"reactions,omitempty"`
}

// ReactedBy reports whether user left the reaction value.
func (c TaskComment) ReactedBy(value, user string) bool {
	return value != "" && slices.Contains(c.Reactions[value], user)
}

// Synthetic marks a task update Gordon queued itself: Requeue names
// the delivery whose decision asked for it (a related task changed),
// Reconcile the reconciler's pass that found the task (the complete
// parents' sweep; the deleted Vikunja reconciliation's, kept so a
// delivery it queued still decodes). Depth
// bounds the requeue fan-out (route.MaxRequeueDepth).
type Synthetic struct {
	Requeue   string `json:"requeue,omitempty"`
	Reconcile string `json:"reconcile,omitempty"`
	Depth     int    `json:"depth"`
}
