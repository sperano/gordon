// Package notice holds Gordon's Vikunja notices: their texts, and the
// readers of the hidden markers notices carried before Gordon recorded
// their posts: the legacy kind markers notice_kind.py defined
// (`<!-- kelos:<kind> -->`, `<!-- kelos:<kind> task=<name> -->`) and the
// action markers. New notices carry neither.
//
// A notice is recognised only on a comment its author could not fake:
// one posted by Gordon's own Vikunja user. A marker pasted into anyone
// else's comment proves nothing, so it never suppresses a notice.
package notice

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/sperano/gordon/internal/event"
)

// Kinds of the notices Gordon posts, notice_kind.py's names: the action
// keys' and the legacy markers'.
const (
	Start        = "start"
	Stop         = "stop"
	Discuss      = "discuss"
	Unanswered   = "unanswered"
	Failed       = "failed"
	ChainStarted = "chain-started"
	ChainWaiting = "chain-waiting"
	ChainStopped = "chain-stopped"
	ChainNoAgent = "chain-no-agent"
	ChainDone    = "chain-done"
	// ChainCycle is no legacy marker kind: a chain's subtasks on a
	// blocked-by cycle, which none of them can start until the owner
	// breaks it.
	ChainCycle  = "chain-cycle"
	PROpen      = "pr-open"
	Merged      = "merged"
	BlockerWait = "blocker-wait"
	// CancelStop is no legacy marker kind: it renders a cancel command's
	// stop notice.
	CancelStop   = "cancel-stop"
	actionMarker = "<!-- gordon:action="
)

// markerPattern is notice_kind.MARKER, the legacy kind marker.
var markerPattern = regexp.MustCompile(`<!-- kelos:([a-z][a-z-]*)(?: task=([A-Za-z0-9][A-Za-z0-9._-]*))? -->`)

// safeKey keeps an action key inside an HTML comment: no "--" and no ">".
var unsafeKey = regexp.MustCompile(`[^A-Za-z0-9:/._@=+-]`)

// ActionMarker is the marker of the action that posted a notice, which
// notices carried before Gordon recorded their posts (notice_posts): a
// notice posted with it still counts as posted. New notices carry none.
func ActionMarker(key string) string {
	k := strings.ReplaceAll(unsafeKey.ReplaceAllString(key, "_"), "--", "-_")
	return actionMarker + k + " -->"
}

// Kinds returns the (kind, task) pairs of the legacy markers in text.
func Kinds(text string) [][2]string {
	var out [][2]string
	for _, m := range markerPattern.FindAllStringSubmatch(text, -1) {
		out = append(out, [2]string{m[1], m[2]})
	}
	return out
}

// HasKind reports whether text carries a marker of kind (and of task,
// when task is set).
func HasKind(text, kind, task string) bool {
	for _, k := range Kinds(text) {
		if k[0] == kind && (task == "" || k[1] == task) {
			return true
		}
	}
	return false
}

// Trusted are the comments by Gordon's own Vikunja user, but for the
// agent replies it posts: an agent wrote their text, so they are never
// one of Gordon's notices, whatever they say.
func Trusted(comments []event.TaskComment, service string) []event.TaskComment {
	var out []event.TaskComment
	for _, c := range ByService(comments, service) {
		if _, agent := AgentReplyBy(c.Author, service, c.Body); !agent {
			out = append(out, c)
		}
	}
	return out
}

// ByService are every comment by Gordon's own Vikunja user, its agent
// replies included.
func ByService(comments []event.TaskComment, service string) []event.TaskComment {
	var out []event.TaskComment
	for _, c := range comments {
		if service != "" && c.Author == service {
			out = append(out, c)
		}
	}
	return out
}

// Find returns the first trusted comment for which match holds.
func Find(comments []event.TaskComment, service string, match func(string) bool) (event.TaskComment, bool) {
	for _, c := range Trusted(comments, service) {
		if match(c.Body) {
			return c, true
		}
	}
	return event.TaskComment{}, false
}

// taskURL is a task's page under web, /tasks/<id> (subtask_chain.task_href).
func taskURL(web string, id int64) string {
	return fmt.Sprintf("%s/tasks/%d", strings.TrimRight(web, "/"), id)
}

// AboutTask reports whether text is a kind notice linking the task:
// subtask_chain.carries for a per-subtask chain notice. Any link ending
// in /tasks/<id> counts, so the notices that linked Vikunja's page match
// as well as those linking Gordon's /vikunja/tasks/<id>.
func AboutTask(text, kind string, id int64) bool {
	return IsChain(text, kind) && taskHref(id).MatchString(text)
}

// taskHref matches a link whose URL ends in /tasks/<id>.
func taskHref(id int64) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf(`<a href="[^"]*/tasks/%d"`, id))
}

// ChainStartedFor reports whether a trusted comment announces that the
// chain started the subtask: the chain then never moves it again.
func ChainStartedFor(comments []event.TaskComment, service string, subtask int64) bool {
	_, ok := Find(comments, service, func(b string) bool { return AboutTask(b, ChainStarted, subtask) })
	return ok
}
