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
	// Prefix is the words its command line starts with (the routing
	// file's post_merge_steps command).
	Prefix []string
	Recipe string
	Args   []string
	// AfterApp is the ArgoCD Application it waits for, "" for none.
	AfterApp string
}

// Command is the step's command line, `<prefix> <recipe> <args>`.
func (s StepLine) Command() string {
	words := append(append(append([]string{}, s.Prefix...), s.Recipe), s.Args...)
	return strings.Join(words, " ")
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
		return mdText(m.PR)
	}
	return mdLink(m.PR, url)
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
	return item
}

// StepsWaitingText is the notice that the pull request merged and its
// post-merge steps from steps[from] on wait for the owner's go, the
// command that gives it (trigger and word); the steps before from (those
// that needed no go) succeeded.
func StepsWaitingText(m StepsMerge, steps []StepLine, from int, goCommand string) string {
	items := make([]string, 0, len(steps)-from)
	for i := from; i < len(steps); i++ {
		items = append(items, fmt.Sprintf("%d. %s", i+1, stepItem(steps[i])))
	}
	head := fmt.Sprintf("%s IS MERGED. ITS POST-MERGE STEPS WAIT FOR YOUR GO, ON %s:", m.prLink(), m.commit())
	if from > 0 {
		head = fmt.Sprintf("%s IS MERGED. %s SUCCEEDED ON %s; THESE WAIT FOR YOUR GO:", m.prLink(),
			stepsBefore(from), m.commit())
	}
	return paragraphs(head, strings.Join(items, "\n"),
		fmt.Sprintf("SEND %s AND I'LL RUN THEM IN ORDER, STOPPING AT THE FIRST FAILURE.", code(goCommand)))
}

// stepsBefore names the first n steps.
func stepsBefore(n int) string {
	if n == 1 {
		return "ITS POST-MERGE STEP 1"
	}
	return fmt.Sprintf("ITS POST-MERGE STEPS 1 TO %d", n)
}

// StepsFailedText is the notice that step n of total failed: the steps
// after it do not run, and its log is on the task's transcript.
func StepsFailedText(m StepsMerge, n, total int, s StepLine, goCommand string) string {
	return fmt.Sprintf("POST-MERGE STEP %d OF %d FAILED: %s ON %s OF %s. THE STEPS AFTER IT DO NOT RUN, "+
		"AND I DO NOT RETRY IT: ITS LOG IS ON THE TASK'S TRANSCRIPT. ONCE YOU HAVE LOOKED, SEND %s TO RUN "+
		"IT AGAIN.", n, total, code(s.Command()), m.commit(), m.prLink(), code(goCommand))
}

// StepsDoneText is the notice that every post-merge step succeeded.
func StepsDoneText(m StepsMerge, total int) string {
	return fmt.Sprintf("POST-MERGE STEPS OF %s DONE: %d OF %d SUCCEEDED ON %s. CASE CLOSED.", m.prLink(),
		total, total, m.commit())
}
