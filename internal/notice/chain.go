package notice

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
)

// The chain notices' opening phrases (subtask_chain.py).
const (
	chainStartedMark = "NEXT UP IN THE CHAIN"
	chainWaitingMark = "THE CHAIN WAITS ON YOU"
	chainStoppedMark = "THE CHAIN STOPS HERE"
	chainNoAgentMark = "THIS CHAIN HAS NO AGENT"
	chainDoneMark    = "CHAIN COMPLETE"
	// chainCycleMark is Gordon's own (subtask_chain.py had no cycle
	// notice: its chain waited on a cycle forever).
	chainCycleMark = "THE CHAIN IS STUCK IN A CYCLE"
)

// chainParallelSentence ends a parallel chain's started notice in place
// of the one-at-a-time sentence.
const chainParallelSentence = "SUBTASKS NO BLOCKED-BY RELATION HOLDS BACK RUN SIDE BY SIDE, AS MANY AS THE PROJECT'S SLOTS ALLOW."

// chainPhrases maps each chain notice kind to its opening phrase.
var chainPhrases = map[string]string{
	ChainStarted: chainStartedMark, ChainWaiting: chainWaitingMark, ChainStopped: chainStoppedMark,
	ChainNoAgent: chainNoAgentMark, ChainDone: chainDoneMark, ChainCycle: chainCycleMark,
}

// IsChain reports whether text is the chain notice of kind: by its legacy
// marker when it carries any, else by the opening phrase the notice
// starts with (a title quoting the phrase later in another notice does
// not count).
func IsChain(text, kind string) bool {
	if len(Kinds(text)) > 0 {
		return HasKind(text, kind, "")
	}
	phrase, ok := chainPhrases[kind]
	return ok && strings.HasPrefix(text, "<p>"+phrase)
}

// Chain is what a chain notice names.
type Chain struct {
	Web, StartBucket, ReviewBucket, NoAgentLabel string
	AgentUsers                                   []string
}

// TaskLink is subtask_chain.task_link.
func (c Chain) TaskLink(t event.Task) string {
	n := t.Index
	if n == 0 {
		n = t.ID
	}
	label := strings.TrimSpace(fmt.Sprintf("#%d %s", n, t.Title))
	return mdLink(label, taskURL(c.Web, t.ID))
}

// StartedText is subtask_chain.started_comment.
func (c Chain) StartedText(t event.Task, agent string, nested bool) string {
	who := fmt.Sprintf("AGENT %s TAKES IT FROM %s.", code(agent), code(c.StartBucket))
	if nested {
		who = fmt.Sprintf("IT HAS SUBTASKS OF ITS OWN, SO IT RUNS AS A CHAIN TOO: AGENT %s TAKES THEM ONE BY ONE FROM %s.",
			code(agent), code(c.StartBucket))
	}
	return fmt.Sprintf("%s: %s. %s ONE CASE AT A TIME. THE NEXT ONE STARTS WHEN THIS ONE IS DONE.",
		chainStartedMark, c.TaskLink(t), who)
}

// ParallelStartedText is the started notice of a parallel chain's
// subtask: its opener is StartedText's, so ChainStartedFor finds it, and
// it says the subtasks run side by side instead of one at a time.
func (c Chain) ParallelStartedText(t event.Task, agent string, nested bool) string {
	who := fmt.Sprintf("AGENT %s TAKES IT FROM %s.", code(agent), code(c.StartBucket))
	if nested {
		who = fmt.Sprintf("IT HAS SUBTASKS OF ITS OWN, SO IT RUNS AS A CHAIN TOO: AGENT %s TAKES THEM FROM %s.",
			code(agent), code(c.StartBucket))
	}
	return fmt.Sprintf("%s: %s. %s %s", chainStartedMark, c.TaskLink(t), who, chainParallelSentence)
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

// StoppedText is subtask_chain.stopped_comment.
func (c Chain) StoppedText(t event.Task) string {
	b := code(c.StartBucket)
	return fmt.Sprintf("%s: %s. YOU PULLED IT OFF %s, SO I WON'T PUSH IT BACK. DRAG IT TO %s TO RETRY, OR "+
		"MARK IT DONE TO SKIP IT, AND THE CHAIN MOVES ON.", chainStoppedMark, c.TaskLink(t), b, b)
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

// chainClosedMark is what every closed chain-done notice says, a nested
// chain's posted before every chain closed included (" THE CARD IS
// CLOSED, SO THE CHAIN ABOVE MOVES ON.").
const chainClosedMark = " THE CARD IS CLOSED"

// DoneClosed reports a chain-done notice of a chain Gordon closed,
// telling it apart from one posted before 2026-12-17 on a top-level
// chain, which went to review for the owner to close.
func DoneClosed(text string) bool {
	return strings.Contains(text, chainClosedMark)
}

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
	switch {
	case closed:
		next = chainClosedText
	case c.ReviewBucket != "":
		next = fmt.Sprintf(" THE CARD GOES TO %s.", code(c.ReviewBucket)) + next
	}
	return paragraphs(fmt.Sprintf("%s. EVERY SUBTASK IS DONE.%s", chainDoneMark, next), "MERGED:",
		strings.Join(items, "\n"))
}

var (
	anyLink    = regexp.MustCompile(`<a href="([^"]+)"`)
	mergedLink = regexp.MustCompile(`(?:MERGED|Merged): <a href="([^"]+)"`)
	doneLink   = regexp.MustCompile(`<li><a href="([^"]+)"`)
)

// MergedPRs is subtask_chain.merged_prs over the subtasks' trusted
// comments, in chain order: each merge notice's PR link and a nested
// chain's done list.
func MergedPRs(comments [][]event.TaskComment, service string) []string {
	var out []string
	for _, cs := range comments {
		for _, c := range Trusted(cs, service) {
			for _, u := range commentPRs(c.Body) {
				if u = unescape(u); !slices.Contains(out, u) {
					out = append(out, u)
				}
			}
		}
	}
	return out
}

func commentPRs(text string) []string {
	pick := func(re *regexp.Regexp) []string {
		var out []string
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			out = append(out, m[1])
		}
		return out
	}
	switch {
	case IsChain(text, ChainDone):
		return pick(doneLink)
	case HasKind(text, Merged, ""):
		return pick(anyLink)
	case len(Kinds(text)) == 0 && mergedLink.MatchString(text):
		return pick(mergedLink)
	}
	return nil
}

func unescape(s string) string {
	return strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#x27;", "'", "&#39;", "'").Replace(s)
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
