package notice

import (
	"crypto/sha256"
	"fmt"
	"math/big"
	"strings"
)

// Gordon Cole's voice: the legacy scripts' exact lines
// (wait_for_blockers.py, drag_cancel.py, unanswered_notice.py,
// subtask_chain.py, report_failures.py, pr_open.py, merge_close.py), so the owner, vigie and sillage
// read the same notices whoever posts them.
var (
	TaskStartedLines = []string{
		"THIS ONE HAS THE STUFF!",
		"I'VE GOT MY BEST PEOPLE ON THIS.",
		"SENDING IN THE BIG GUNS!",
		"THIS IS A JOB FOR A REAL AGENT.",
	}
	FollowUpStartedLines = []string{
		"HEARD YOU LOUD AND CLEAR!",
		"GOT IT! HEARING AIDS ARE CRANKED UP TO THE MAX!",
		"MESSAGE RECEIVED! NO NEED TO SHOUT!",
		"I HEARD THAT ONE!",
	}
)

const (
	startCloser   = "COFFEE TIME! REPORT TO FOLLOW."
	discussLine   = "DISCUSS MODE. I'M OLD SCHOOL. YOU KNOW THAT. THE AGENT WILL ANSWER HERE; NO CODE CHANGES."
	setbackCloser = "WE'VE ALL HAD OUR SOCKS TOSSED AROUND."
	unansweredMk  = "NO AGENT WILL ANSWER"
	agentVerdict  = "THAT'S NO BACKEND HICCUP. READ THE LOGS BEFORE YOU RETRY"
	// maxFailureChars is report_failures.MAX_ERROR_CHARS.
	maxFailureChars = 300
)

// escape is Python's html.escape(text, quote=True): the legacy HTML
// notices' escaping, which their readers match.
func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;").Replace(s)
}

// htmlCode is s as a legacy HTML notice showed it.
func htmlCode(s string) string { return "<code>" + escape(s) + "</code>" }

// PickLine is wait_for_blockers.pick_line: the line of lines for the Task
// name, the same for every retry of it.
func PickLine(lines []string, name string) string {
	sum := sha256.Sum256([]byte(stripRetry(name)))
	n := new(big.Int).SetBytes(sum[:])
	return lines[new(big.Int).Mod(n, big.NewInt(int64(len(lines)))).Int64()]
}

func stripRetry(name string) string {
	if i := strings.LastIndex(name, "-retry"); i >= 0 && isDigits(name[i+len("-retry"):]) {
		return name[:i]
	}
	return name
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// StartInfo is what a start notice shows.
type StartInfo struct {
	Task, Model, Effort string
	FollowUp, Discuss   bool
	// TaskURL is the task's page in Gordon's web app, "" for none.
	TaskURL string
}

// StartText is wait_for_blockers.started_comment without its NODE row:
// Gordon announces at submission, before Kelos schedules the pod.
func StartText(s StartInfo) string {
	lines := TaskStartedLines
	if s.FollowUp {
		lines = FollowUpStartedLines
	}
	discuss := ""
	if s.Discuss {
		discuss = discussLine
	}
	rows := []string{"| | |", "|---|---|"}
	for _, row := range [][2]string{{"MODEL", s.Model}, {"EFFORT", s.Effort}, {"KELOS TASK", s.Task}} {
		if row[1] != "" {
			rows = append(rows, "| "+row[0]+" | "+tableCell(code(row[1]))+" |")
		}
	}
	return paragraphs(PickLine(lines, s.Task), discuss, strings.Join(rows, "\n"), taskLink(s.TaskURL), startCloser)
}

// tableCell keeps a cell's pipes from splitting it.
func tableCell(s string) string { return strings.ReplaceAll(s, "|", `\|`) }

// StartLinkText is the terse start notice: only the Task's name, linked
// to the task's page when there is one.
func StartLinkText(s StartInfo) string {
	if s.TaskURL != "" {
		return mdLink(s.Task, s.TaskURL)
	}
	return code(s.Task)
}

// taskLink is the full start notice's link to the task's page, "" for
// none.
func taskLink(page string) string {
	if page == "" {
		return ""
	}
	return mdLink(taskLinkName, page)
}

// stoppedTail is the end every stop notice shares.
const stoppedTail = "ANYTHING THE STOPPED ONE PUSHED STAYS ON THE TASK'S BRANCH. CATCH YOU LATER."

// StopText is drag_cancel.stopped_comment: the card moved out of Doing.
func StopText(backlog, start string, names []string) string {
	return fmt.Sprintf("THE CARD MOVED TO %s. THE AGENT IS OFF THE CASE. KELOS TASKS DELETED: %s. "+
		"MOVE THE CARD BACK TO %s TO START A NEW AGENT. "+stoppedTail, code(backlog), codes(names), code(start))
}

// CancelText is the stop notice of a cancel command, which moves no
// card: a start command starts a new agent wherever the card is. It
// carries the stop notice's closing words.
func CancelText(trigger string, names []string) string {
	return fmt.Sprintf("CANCELLED. THE AGENT IS OFF THE CASE. KELOS TASKS DELETED: %s. "+
		"SEND %s TO START A NEW AGENT. "+stoppedTail, codes(names), code(trigger+" start"))
}

// UnansweredText is unanswered_notice.notice_text with its reasons: the
// request it answers is the task's Vikunja comment.
func UnansweredText(trigger string, comment int64, reasons []string) string {
	items := make([]string, len(reasons))
	for i, r := range reasons {
		items[i] = "- " + r
	}
	t := code(trigger)
	return paragraphs(fmt.Sprintf("%s THIS %s COMMENT (VIKUNJA COMMENT %d):", unansweredMk, t, comment),
		strings.Join(items, "\n"),
		fmt.Sprintf("FIX THAT, THEN SPEAK UP AGAIN: POST THE REQUEST AS A NEW %s COMMENT. EDITING THE OLD "+
			"COMMENT STARTS NOTHING. I DON'T HEAR EDITS. LONG STORY.", t))
}

// FailedInfo is what a failure notice shows.
type FailedInfo struct {
	Task, Message, ErrorLabel, Namespace string
	FollowUp                             bool
	// TaskURL is the task's page in Gordon's web app, "" for none.
	TaskURL string
}

// FailedText is report_failures.failed_comment from what Gordon knows:
// the Task's status message stands for the pod log's last error, which
// the worker cannot read.
func FailedText(f FailedInfo) string {
	head := fmt.Sprintf("KELOS TASK %s FAILED.", code(f.Task))
	if f.ErrorLabel != "" {
		head += fmt.Sprintf(" LABELLED %s UNTIL THE NEXT ATTEMPT STARTS.", code(f.ErrorLabel))
	}
	last := ""
	if msg := truncate(f.Message, maxFailureChars); msg != "" {
		last = "THE LAST WORD: " + code(msg)
	}
	page := ""
	if f.TaskURL != "" {
		page = fmt.Sprintf("%s %s. %s", taskOn, mdLink(taskPlace, f.TaskURL), signIn)
	}
	return paragraphs(head, last, fmt.Sprintf("%s. TO RETRY: %s.", agentVerdict, retrySteps(f)), page, setbackCloser)
}
func retrySteps(f FailedInfo) string {
	if f.FollowUp {
		return "COMMENT AGAIN: A NEW COMMENT STARTS A NEW FOLLOW-UP"
	}
	del := code(fmt.Sprintf("kubectl -n %s delete task %s", f.Namespace, f.Task))
	return fmt.Sprintf("DELETE THE FAILED TASK (%s, OR WAIT FOR ITS TTL), THEN EDIT THIS TASK. MOVING THE CARD "+
		"STARTS NOTHING WHILE THE FAILED TASK IS THERE", del)
}

// truncate is report_failures.truncate: whitespace collapsed, cut with "…".
func truncate(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return text
}
