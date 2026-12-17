package notice

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// The chain notices' opening phrases (subtask_chain.py).
const (
	chainStartedMark = "Next up"
	chainWaitingMark = "THE CHAIN WAITS ON YOU"
	chainStoppedMark = "THE CHAIN STOPS HERE"
	chainNoAgentMark = "THIS CHAIN HAS NO AGENT"
	chainDoneMark    = "CHAIN COMPLETE"
	// chainCycleMark is Gordon's own (subtask_chain.py had no cycle
	// notice: its chain waited on a cycle forever).
	chainCycleMark = "THE CHAIN IS STUCK IN A CYCLE"
)

// Chain is what a chain notice names.
type Chain struct {
	// Web is the web app's base URL, "" for no links.
	Web, NoAgentLabel string
	AgentUsers        []string
}

// taskPages is the web app's path of the task pages, /tasks/{Gordon id}.
const taskPages = "/tasks/"

// TaskLink is subtask_chain.task_link: t's number and title, linked to
// its page in the web app, <Web>/tasks/<Gordon id>; the label alone
// without a base or a Gordon id.
func (c Chain) TaskLink(t event.Task) string {
	n := t.Index
	if n == 0 {
		n = t.ID
	}
	label := strings.TrimSpace(fmt.Sprintf("#%d %s", n, t.Title))
	if c.Web == "" || t.GordonID == 0 {
		return mdText(label)
	}
	return mdLink(label, strings.TrimRight(c.Web, "/")+taskPages+strconv.FormatInt(t.GordonID, 10))
}

// StartedText is the notice of the chain starting subtask t: its link
// alone.
func (c Chain) StartedText(t event.Task) string {
	return fmt.Sprintf("%s: %s", chainStartedMark, c.TaskLink(t))
}

// CycleText is the notice of a chain's subtasks blocking each other in a
// cycle: none of them can start until the owner removes one of their
// blocked-by relations.
func (c Chain) CycleText(members []event.Task) string {
	links := make([]string, len(members))
	for i, t := range members {
		links[i] = c.TaskLink(t)
	}
	return fmt.Sprintf("%s: %s. EACH OF THEM WAITS FOR ANOTHER, SO NONE CAN START. REMOVE ONE OF THEIR "+
		"BLOCKED-BY RELATIONS AND THE CHAIN MOVES ON.", chainCycleMark, strings.Join(links, ", "))
}

// WaitingText is subtask_chain.waiting_comment.
func (c Chain) WaitingText(t event.Task) string {
	return fmt.Sprintf("%s: %s. IT CARRIES %s, SO NO AGENT TOUCHES IT. DO IT, MARK IT DONE, AND THE CHAIN "+
		"MOVES ON. I'LL KEEP THE COFFEE WARM.", chainWaitingMark, c.TaskLink(t), code(c.NoAgentLabel))
}

// StoppedText is the notice of a chain whose subtask t the owner stopped
// after the chain started it: the chain does not start it again.
func (c Chain) StoppedText(t event.Task) string {
	return fmt.Sprintf("%s: %s. YOU STOPPED IT, SO I WON'T START IT AGAIN. START IT YOURSELF TO RETRY, OR "+
		"MARK IT DONE TO SKIP IT, AND THE CHAIN MOVES ON.", chainStoppedMark, c.TaskLink(t))
}

// NoAgentText is subtask_chain.no_agent_comment.
func (c Chain) NoAgentText() string {
	return fmt.Sprintf("%s. ASSIGN THIS TASK TO EXACTLY ONE OF %s: ITS SUBTASKS GET THAT AGENT, UNLESS ONE HAS "+
		"ITS OWN. THE FIRST ONE STARTS ON THE NEXT EDIT OF THIS TASK OR THE NEXT RECONCILE.",
		chainNoAgentMark, codes(c.AgentUsers))
}

// ChainClosed is the chain-done detail of a chain Gordon closes itself
// (every chain since 2026-12-17, a nested one before) instead of leaving
// it in review for the owner.
const ChainClosed = "closed"

// chainClosedText is the sentence only a closed chain-done notice says.
const chainClosedText = " THE CARD IS CLOSED. A CHAIN ABOVE, IF ANY, MOVES ON."

// DoneText is subtask_chain.done_comment; closed is that of a chain
// Gordon closes, which a chain above, if any, then counts done.
func (c Chain) DoneText(prs []string, closed bool) string {
	items := []string{"- NONE ON RECORD."}
	if len(prs) > 0 {
		items = make([]string, len(prs))
		for i, pr := range prs {
			items[i] = "- " + mdLink(pr, pr)
		}
	}
	next := " LOOK IT OVER AND CLOSE IT YOURSELF."
	if closed {
		next = chainClosedText
	}
	return paragraphs(fmt.Sprintf("%s. EVERY SUBTASK IS DONE.%s", chainDoneMark, next), "MERGED:",
		strings.Join(items, "\n"))
}

// doneLink is a PR item of a chain-done notice's list, as DoneText
// writes it: its URL.
var doneLink = regexp.MustCompile(`(?m)^- \[(?:[^\]\\]|\\.)*\]\(([^()\s]+)\)$`)

// Thread is a task's thread: its target and its messages.
type Thread struct {
	Target   action.Target
	Comments []event.TaskComment
}

// MergedPRs is subtask_chain.merged_prs over the subtasks' threads, in
// chain order: the pull request each merged notice Gordon recorded names,
// and a nested chain's done list.
func MergedPRs(threads []Thread) []string {
	var out []string
	for _, t := range threads {
		for _, c := range t.Comments {
			for _, u := range recordedPRs(t.Target, c) {
				if !slices.Contains(out, u) {
					out = append(out, u)
				}
			}
		}
	}
	return out
}

// recordedPRs are the pull requests c names when it is a merged or a
// chain-done notice Gordon recorded on target.
func recordedPRs(target action.Target, c event.TaskComment) []string {
	if ref, ok := RecordedDetail(c, target, Merged); ok {
		if u, err := PRURL(ref); err == nil {
			return []string{u}
		}
		return nil
	}
	if _, ok := RecordedDetail(c, target, ChainDone); !ok {
		return nil
	}
	var out []string
	for _, m := range doneLink.FindAllStringSubmatch(c.Markdown, -1) {
		out = append(out, m[1])
	}
	return out
}

// UnansweredReason is one unanswered_notice.reasons item for a router
// reason code; assigned are the agent users on the task.
func UnansweredReason(reason, noAgentLabel string, agents, assigned []string) string {
	switch reason {
	case "project-not-configured":
		return "ITS PROJECT HAS NO KELOS SPAWNER: ADD IT TO " + code("vikunjaSpawners.projects")
	case "task-done":
		return "IT IS DONE: OPEN A NEW TASK FOR MORE WORK"
	case "no-agent-label":
		return fmt.Sprintf("IT CARRIES %s, WHICH KEEPS EVERY AGENT OFF IT", code(noAgentLabel))
	case "no-agent-assignee":
		return "IT IS ASSIGNED TO NO AGENT USER: ASSIGN ONE OF " + codes(agents)
	case "multiple-agent-assignees":
		return fmt.Sprintf("IT IS ASSIGNED TO SEVERAL AGENT USERS (%s): UNASSIGN ALL BUT ONE", codes(assigned))
	}
	return code(reason)
}

// CycleDetail is a chain-cycle notice's detail: its members' ids, sorted,
// joined by "-", so one cycle is noticed once whichever decision sees it.
func CycleDetail(members []int64) string {
	sorted := slices.Sorted(slices.Values(members))
	parts := make([]string, len(sorted))
	for i, id := range sorted {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, "-")
}

// ParseCycleDetail is the members a chain-cycle notice's detail names.
func ParseCycleDetail(detail string) ([]int64, error) {
	var out []int64
	for _, p := range strings.Split(detail, "-") {
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("chain-cycle detail %q: not positive task ids", detail)
		}
		out = append(out, id)
	}
	return out, nil
}
