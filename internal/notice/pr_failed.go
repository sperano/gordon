package notice

import (
	"fmt"
	"strings"
)

// PRFailedInfo is what a pull request's failure notice shows.
type PRFailedInfo struct {
	// Task is the failed run, Message its Task's status message.
	Task, Message string
	// Trigger is the owner's request prefix a follow-up retry starts with.
	Trigger string
	// Conflict is a conflict run: the next scan retries it, not a comment.
	Conflict bool
	// Namespace is the Kelos namespace the retry's delete names.
	Namespace string
	// TaskURL is the task's page in Gordon's web app, set only on a
	// private repository.
	TaskURL string
	// Restartable is a run of a Gordon task (its identity's or its
	// agent branch's): the restart command reruns it.
	Restartable bool
	// Drafted is a follow-up's pull request Gordon drafted and leaves a
	// draft (its draft record): the next follow-up that succeeds marks it
	// ready.
	Drafted bool
}

// leftDraft tells the owner a failed follow-up left its pull request a
// draft (PRFailedInfo.Drafted).
const leftDraft = "THE PULL REQUEST IS LEFT A DRAFT: THE NEXT FOLLOW-UP THAT SUCCEEDS MARKS IT READY, OR YOU DO."

// PRFailedText is a failed PR follow-up's or conflict run's notice on its
// pull request, in Markdown. Legacy reported neither (report_failures.py
// reports Tasks of a task only); the wording follows the task
// failure notice's.
func PRFailedText(f PRFailedInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "KELOS TASK %s FAILED.", mdCode(f.Task))
	if msg := truncate(f.Message, maxFailureChars); msg != "" {
		fmt.Fprintf(&b, "\n\nTHE LAST WORD: %s", mdCode(msg))
	}
	fmt.Fprintf(&b, "\n\n%s. TO RETRY: %s.", agentVerdict, prRetry(f))
	if f.Drafted && !f.Conflict {
		b.WriteString(" " + leftDraft)
	}
	if f.TaskURL != "" {
		fmt.Fprintf(&b, "\n\n%s [%s](%s). %s", taskOn, taskPlace, f.TaskURL, signIn)
	}
	b.WriteString("\n\n" + setbackCloser)
	return b.String()
}

// prRetry are a failed PR run's ways to retry: a restart first when the
// run has a task (PRFailedInfo.Restartable), then by hand.
func prRetry(f PRFailedInfo) string {
	if f.Restartable {
		return prRestart + "; OR " + prManualRetry(f)
	}
	return prManualRetry(f)
}

// prRestart offers the restart command on a run of a Gordon task.
var prRestart = fmt.Sprintf("RESTART IT (THE WEB APP'S RESTART, OR %s FROM AN ASK): IT DELETES THE FAILED TASK "+
	"AND STARTS THE SAME RUN AGAIN", mdCode("restart_task"))

func prManualRetry(f PRFailedInfo) string {
	if f.Conflict {
		return fmt.Sprintf("DELETE THE FAILED TASK (%s, OR WAIT FOR ITS TTL); THE NEXT CONFLICT SCAN STARTS A NEW ONE "+
			"WHILE THE CONFLICT LASTS", mdCode(fmt.Sprintf("kubectl -n %s delete task %s", f.Namespace, f.Task)))
	}
	return fmt.Sprintf("COMMENT AGAIN WITH A REQUEST STARTING WITH %s: A NEW COMMENT STARTS A NEW FOLLOW-UP",
		mdCode(f.Trigger))
}
