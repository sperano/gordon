package notice

import (
	"fmt"
	"strings"
)

// Kinds of the post-merge steps notices: the steps waiting for the
// owner's go, a step that failed, and every step done.
const (
	StepsWaiting = "steps-waiting"
	StepsFailed  = "steps-failed"
	StepsDone    = "steps-done"
)

// StepLine is one post-merge step as a notice lists it.
type StepLine struct {
	Recipe string
	Args   []string
	// AfterApp is the ArgoCD Application it waits for, "" for none.
	AfterApp string
}

// Command is the step's command line, `just <recipe> <args>`.
func (s StepLine) Command() string {
	return strings.Join(append([]string{"just", s.Recipe}, s.Args...), " ")
}

// StepsMerge is the merge a notice's steps run on.
type StepsMerge struct {
	// PR is the merged pull request, owner/repo#number.
	PR  string
	SHA string
}

// prLink is the merged pull request's link, its reference alone when it
// is not one.
func (m StepsMerge) prLink() string {
	url, err := PRURL(m.PR)
	if err != nil {
		return escape(m.PR)
	}
	return fmt.Sprintf(`<a href="%s">%s</a>`, escape(url), escape(m.PR))
}

// commit is the merge commit, shortened.
func (m StepsMerge) commit() string {
	const shortSHA = 8
	if len(m.SHA) > shortSHA {
		return code(m.SHA[:shortSHA])
	}
	return code(m.SHA)
}

// stepItem is one step as a list item.
func stepItem(s StepLine) string {
	item := code(s.Command())
	if s.AfterApp != "" {
		item += " (after ArgoCD synced " + code(s.AfterApp) + ")"
	}
	return "<li>" + item + "</li>"
}

// StepsWaitingText is the notice that the pull request merged and its
// post-merge steps wait for the owner's go, the command that gives it
// (trigger and word).
func StepsWaitingText(m StepsMerge, steps []StepLine, goCommand string) string {
	var items strings.Builder
	for _, s := range steps {
		items.WriteString(stepItem(s))
	}
	return fmt.Sprintf("<p>%s IS MERGED. ITS POST-MERGE STEPS WAIT FOR YOUR GO, ON %s:</p><ol>%s</ol>"+
		"<p>SEND %s AND I'LL RUN THEM IN ORDER, STOPPING AT THE FIRST FAILURE.</p>",
		m.prLink(), m.commit(), items.String(), code(goCommand)) + Marker(StepsWaiting, "")
}

// StepsFailedText is the notice that step n of total failed: the steps
// after it do not run, and its log is on the task's transcript.
func StepsFailedText(m StepsMerge, n, total int, s StepLine, goCommand string) string {
	return fmt.Sprintf("<p>POST-MERGE STEP %d OF %d FAILED: %s ON %s OF %s. THE STEPS AFTER IT DO NOT RUN, "+
		"AND I DO NOT RETRY IT: ITS LOG IS ON THE TASK'S TRANSCRIPT. ONCE YOU HAVE LOOKED, SEND %s TO RUN "+
		"IT AGAIN.</p>", n, total, code(s.Command()), m.commit(), m.prLink(), code(goCommand)) +
		Marker(StepsFailed, "")
}

// StepsDoneText is the notice that every post-merge step succeeded.
func StepsDoneText(m StepsMerge, total int) string {
	return fmt.Sprintf("<p>POST-MERGE STEPS OF %s DONE: %d OF %d SUCCEEDED ON %s. CASE CLOSED.</p>", m.prLink(),
		total, total, m.commit()) + Marker(StepsDone, "")
}
