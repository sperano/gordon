package dispatch

import (
	"strconv"
	"strings"
)

// CodeNoBatch refuses an alert triage run whose delivery carries no
// batch, or another batch than its identity's.
const CodeNoBatch = "no-alert-batch"

// alertData are an alert triage run's fields, from its batch.
func alertData(d Data, in Input) error {
	id := in.Run.Identity
	if in.Event.Alerts == nil || in.Event.Alerts.Batch == nil || in.Event.Alerts.Batch.ID != id.Batch {
		return refuse(CodeNoBatch, "batch %d of task %d", id.Batch, id.TaskID)
	}
	b := in.Event.Alerts.Batch
	d["task"], d["batch"] = strconv.FormatInt(id.TaskID, 10), strconv.FormatInt(b.ID, 10)
	d["alerts"], d["causes"] = AlertLines(b.Causes), append([]string(nil), b.Causes...)
	return nil
}

// AlertLines is a batch's causes as its prompt lists them: one Markdown
// list item per cause key, in backticks.
func AlertLines(causes []string) string {
	var b strings.Builder
	for i, c := range causes {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("- `" + c + "`")
	}
	return b.String()
}
