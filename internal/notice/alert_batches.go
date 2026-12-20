package notice

import (
	"strconv"
	"strings"
)

// Kinds of the notices on an alert batch's task (internal/alerttriage).
const (
	AlertSummary   = "alert-summary"
	AlertBatchDone = "alert-batch-done"
)

// AlertBatchTask is a task an alert batch's summary names.
type AlertBatchTask struct {
	// ID is its Gordon id, which links its page.
	ID             int64
	Project, Title string
}

// AlertCauseOutcome is what a batch's run left for one cause: the
// triage tasks filed for it, else the open ones that held it already.
type AlertCauseOutcome struct {
	Cause       string
	Filed, Open []AlertBatchTask
}

// The summary's openers and per-cause outcomes.
const (
	alertSummaryEnded   = "ALERT TRIAGE RUN ENDED. WHAT IT LEFT, BY CAUSE:"
	alertSummaryFailed  = "ALERT TRIAGE RUN FAILED, SO THIS BATCH STAYS OPEN. WHAT IT LEFT, BY CAUSE:"
	alertOutcomeFiled   = "FILED"
	alertOutcomeOpen    = "ALREADY OPEN"
	alertOutcomeNothing = "NOTHING FILED"
)

// AlertSummaryText is the notice of a batch's ended run: one line per
// cause, its key then the tasks filed for it, else the open tasks that
// held it already, else nothing filed. web is the web app's base URL,
// "" for no links.
func AlertSummaryText(web string, failed bool, outcomes []AlertCauseOutcome) string {
	opener := alertSummaryEnded
	if failed {
		opener = alertSummaryFailed
	}
	lines := make([]string, len(outcomes))
	for i, o := range outcomes {
		what := alertOutcomeNothing
		switch {
		case len(o.Filed) > 0:
			what = alertOutcomeFiled + " " + alertTaskLinks(web, o.Filed)
		case len(o.Open) > 0:
			what = alertOutcomeOpen + " " + alertTaskLinks(web, o.Open)
		}
		lines[i] = "- " + code(o.Cause) + ": " + what
	}
	return paragraphs(opener, strings.Join(lines, "\n"))
}

// alertTaskLinks are tasks, comma-separated: each its Gordon id and
// title, linked to its page, then its project.
func alertTaskLinks(web string, tasks []AlertBatchTask) string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		label := "#" + strconv.FormatInt(t.ID, 10) + " " + t.Title
		link := mdText(label)
		if web != "" {
			link = mdLink(label, strings.TrimRight(web, "/")+taskPages+strconv.FormatInt(t.ID, 10))
		}
		out[i] = link + " (" + mdText(t.Project) + ")"
	}
	return strings.Join(out, ", ")
}

// AlertBatchDoneText is the notice of a batch Gordon closes: its run
// filed nothing and found no open task (nothingFiled), or every task
// linked to it is closed.
func AlertBatchDoneText(nothingFiled bool) string {
	if nothingFiled {
		return "ALERT TRIAGE BATCH DONE: ITS RUN FILED NOTHING AND FOUND NO OPEN TASK, SO NOTHING IS LEFT TO WAIT FOR. " +
			"GORDON CLOSES IT."
	}
	return "ALERT TRIAGE BATCH DONE: EVERY TASK LINKED TO IT IS CLOSED. GORDON CLOSES IT."
}
