package notice

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// golden holds the exact notice texts for the same inputs (the terse
// start_link_* forms are Gordon's own), the rest first printed
// by the scripts Gordon replaced (Hollingsworth helm/kelos/scripts at
// 034b9a4: wait_for_blockers, drag_cancel, unanswered_notice,
// subtask_chain, pr_open, merge_close). Gordon's notices
// must equal them byte for byte: vigie and sillage read them.
func golden(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile("testdata/texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func want(t *testing.T, texts map[string]json.RawMessage, key string) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(texts[key], &s); err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	return s
}

func TestTextsGolden(t *testing.T) {
	l := golden(t)
	c := Chain{Web: "https://gordon.example/", NoAgentLabel: "no-agent",
		AgentUsers: []string{"claude-opus", "gpt-sol"}}
	sub := event.Task{ID: 41, Index: 3, Title: `Ship <it> & "more"`}
	cases := map[string]string{
		"start_impl": StartText(StartInfo{Task: "vikunja-gordon-claude-opus-1626", Model: "claude-opus-5-5[1m]",
			Effort: "medium", TaskURL: "https://gordon.example/tasks/41"}),
		"start_fu": StartText(StartInfo{Task: "vikunja-fu-gordon-1626-c9", Model: "m", Effort: "high", FollowUp: true}),
		"start_link_impl": StartLinkText(StartInfo{Task: "vikunja-gordon-claude-opus-1626", Model: "claude-opus-5-5[1m]",
			Effort: "medium", TaskURL: "https://gordon.example/tasks/41"}),
		"start_link_fu": StartLinkText(StartInfo{Task: "vikunja-fu-gordon-1626-c9", Model: "m", Effort: "high",
			FollowUp: true}),
		"cancel_stop":       CancelText("/gordon", []string{"vikunja-a-claude-opus-5"}),
		"pr_runs_stop":      PRRunsStopText("/gordon", []string{"grdn-7-gordon-fu-r12-c5", "grdn-7-gordon-12-idiomatic-go-0123abcd"}),
		"chain_started":     c.StartedText(sub),
		"chain_waiting":     c.WaitingText(sub),
		"chain_stopped":     c.StoppedText(sub),
		"chain_no_agent":    c.NoAgentText(),
		"chain_done":        c.DoneText([]string{"https://github.com/o/r/pull/1", "https://github.com/o/r/pull/2?a=1&b=2"}, false),
		"chain_done_none":   c.DoneText(nil, false),
		"chain_done_closed": c.DoneText([]string{"https://github.com/o/r/pull/1"}, true),
		// Gordon's own: the cycle; a member without a Gordon id is not
		// linked.
		"chain_cycle": c.CycleText([]event.Task{sub, {Index: 13, Title: "Other"}}),
		// Sibling pull requests changing the same files.
		"pr_overlap": c.OverlapText(event.Task{ID: 2, Index: 2, Title: "Other"}, sub),
		"merge_held": c.HeldText("0123456789abcdef", event.Task{ID: 2, Index: 2, Title: "Other"}),
		// An agent's subtasks: its proposals, and the results of a wake.
		"subtasks_proposed": ProposedText("claude-opus", "/gordon", []Proposed{{Title: "Fix <it>", Mode: "do"},
			{Title: "Test", Mode: "do"}}),
		"subtasks_proposed_one": ProposedText("claude-opus", "/gordon", []Proposed{{Title: "Fix", Mode: "do"}}),
		// The standalone tasks an ask filed, each in its project.
		"tasks_proposed": TasksProposedText("claude-opus", "/gordon", []Proposed{{Title: "Fix <it>", Mode: "do",
			Project: "gordon"}, {Title: "Test", Mode: "do", Project: "vigie"}}),
		"tasks_proposed_one": TasksProposedText("claude-opus", "/gordon", []Proposed{{Title: "Fix", Mode: "do",
			Project: "gordon"}}),
		"subtasks_settled": SettledText("claude-opus", []Settled{{TaskID: 40, Title: "A & B", Mode: "do",
			Outcome: "done"}, {Title: "C", Mode: "do", Outcome: "rejected"}}),
		// Gordon's own: a blocked task waiting for no start, its last
		// blocker done.
		"blocker_done": c.BlockerDoneText(sub),
	}
	for key, got := range cases {
		if w := want(t, l, key); got != w {
			t.Errorf("%s:\n got %s\nwant %s", key, got, w)
		}
	}
}

func TestPickLineGolden(t *testing.T) {
	var lines []string
	if err := json.Unmarshal(golden(t)["pick"], &lines); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"a", "vikunja-x-1", "vikunja-x-1-retry2", "zz"} {
		if got := PickLine(TaskStartedLines, name); got != lines[i] {
			t.Errorf("PickLine(%q) = %q, want %q", name, got, lines[i])
		}
	}
	if PickLine(TaskStartedLines, "vikunja-x-1-retry2") != PickLine(TaskStartedLines, "vikunja-x-1") {
		t.Error("a restart's opener differs from its original's")
	}
}

func TestFailedText(t *testing.T) {
	got := FailedText(FailedInfo{Task: "vikunja-g-claude-opus-5", Message: "Job   has\nreached the backoff limit",
		ErrorLabel: "agent-error", Namespace: "kelos-agents"})
	for _, part := range []string{
		"KELOS TASK `vikunja-g-claude-opus-5` FAILED. LABELLED `agent-error` UNTIL THE NEXT ATTEMPT STARTS.\n\n",
		"\n\nTHE LAST WORD: `Job has reached the backoff limit`\n\n",
		"TO RETRY: RESTART IT (THE WEB APP'S RESTART, OR `restart_task` FROM AN ASK): IT DELETES THE FAILED TASK " +
			"AND STARTS THE SAME RUN AGAIN. BY HAND: DELETE THE FAILED TASK " +
			"(`kubectl -n kelos-agents delete task vikunja-g-claude-opus-5`, OR WAIT FOR ITS TTL), THEN EDIT THIS TASK. MOVING THE CARD STARTS NOTHING WHILE THE FAILED TASK IS THERE.",
	} {
		if !strings.Contains(got, part) {
			t.Errorf("failed notice lacks %q:\n%s", part, got)
		}
	}
	if strings.Contains(got, "<!--") {
		t.Errorf("failed notice carries a marker:\n%s", got)
	}
	if strings.Contains(got, "[GORDON]") {
		t.Errorf("failed notice without a page links one:\n%s", got)
	}
	linked := FailedText(FailedInfo{Task: "vikunja-g-claude-opus-5", Namespace: "kelos-agents",
		TaskURL: "https://gordon.example/tasks/41?a=1&b=2"})
	const page = "\n\nTHE TASK IS ON [GORDON](https://gordon.example/tasks/41?a=1&b=2). " +
		"SIGN IN AND YOU LAND RIGHT ON IT.\n\n" + setbackCloser
	if !strings.HasSuffix(linked, page) {
		t.Errorf("failed notice with a page:\n got %s\nwant the suffix %s", linked, page)
	}
	fu := FailedText(FailedInfo{Task: "vikunja-fu-g-5-c1", FollowUp: true})
	if !strings.Contains(fu, "TO RETRY: RESTART IT (THE WEB APP'S RESTART, OR `restart_task` FROM AN ASK): THE SAME "+
		"FOLLOW-UP RUNS AGAIN; OR COMMENT AGAIN: A NEW COMMENT STARTS A NEW FOLLOW-UP.") ||
		strings.Contains(fu, "THE LAST WORD") {
		t.Errorf("follow-up failed notice: %s", fu)
	}
	if long := truncate(strings.Repeat("é", 400), maxFailureChars); len([]rune(long)) != maxFailureChars || !strings.HasSuffix(long, "…") {
		t.Errorf("truncated to %d runes", len([]rune(long)))
	}
}

// TestStartLinkText: the terse start notice is the Task's name, a link to
// the task's page when there is one, and no marker, a follow-up's too.
func TestStartLinkText(t *testing.T) {
	const name = "vik-1626-gordon-impl-opus"
	cases := map[string]struct {
		s    StartInfo
		want string
	}{
		"linked": {StartInfo{Task: name, Model: "m", Effort: "high", TaskURL: "https://gordon.example/tasks/41?a=1&b=2"},
			"[" + name + "](https://gordon.example/tasks/41?a=1&b=2)"},
		"no page":   {StartInfo{Task: name}, "`" + name + "`"},
		"follow-up": {StartInfo{Task: "vik-1626-c9", FollowUp: true}, "`vik-1626-c9`"},
	}
	for label, c := range cases {
		if got := StartLinkText(c.s); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", label, got, c.want)
		}
	}
}
