package notice

import (
	"fmt"
	"strings"
)

// ReviewUnfinished is the kind of the notice of a review run that ended
// without completing its review check, which Gordon completed as failed.
const ReviewUnfinished = "review-unfinished"

// ReviewUnfinishedInfo is what that notice shows.
type ReviewUnfinishedInfo struct {
	// Task is the ended review run, Check the check it left unfinished.
	Task, Check string
	// Trigger is the owner's request prefix of a re-review comment.
	Trigger string
	// Namespace is the Kelos namespace the ended Task's delete names.
	Namespace string
	// TaskURL is the task's page in Gordon's web app, set only on a
	// private repository.
	TaskURL string
}

// ReviewUnfinishedText is the notice, in Markdown, on the pull request
// of a review run that ended without posting its review. A re-review of
// the same head is a duplicate while the ended Task exists, so it says to
// delete the Task (or wait for its cleanup) first.
func ReviewUnfinishedText(r ReviewUnfinishedInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "KELOS TASK %s ENDED WITHOUT POSTING ITS REVIEW. ITS %s CHECK WAS LEFT UNFINISHED, "+
		"SO GORDON MARKED IT FAILED. THE PULL REQUEST IS NOT READY UNTIL ITS HEAD IS REVIEWED AGAIN.", mdCode(r.Task), mdCode(r.Check))
	fmt.Fprintf(&b, "\n\nTO REVIEW THIS HEAD AGAIN: DELETE THE ENDED TASK (%s, OR WAIT FOR ITS CLEANUP), "+
		"THEN RE-REVIEW: THE RE-REVIEW BUTTON ON THE TASK IN GORDON, OR A %s COMMENT ON THE TASK. A NEW PUSH IS REVIEWED ANYWAY.",
		mdCode(fmt.Sprintf("kubectl -n %s delete task %s", r.Namespace, r.Task)), mdCode(r.Trigger+" re-review"))
	if r.TaskURL != "" {
		fmt.Fprintf(&b, "\n\n%s [%s](%s). %s", taskOn, taskPlace, r.TaskURL, signIn)
	}
	b.WriteString("\n\n" + setbackCloser)
	return b.String()
}
