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
	c := Chain{Web: "https://vikunja.example", StartBucket: "Doing", ReviewBucket: "Review", NoAgentLabel: "no-agent",
		AgentUsers: []string{"claude-opus", "gpt-sol"}}
	sub := event.Task{ID: 12, Index: 3, Title: `Ship <it> & "more"`}
	unanswered := func(c int64, assigned []string, reason string) string {
		return UnansweredText("/gordon", c, []string{UnansweredReason(reason, "no-agent", []string{"claude-opus", "gpt-sol"}, assigned)})
	}
	cases := map[string]string{
		"start_impl": StartText(StartInfo{Task: "vikunja-gordon-claude-opus-1626", Model: "claude-opus-5-5[1m]",
			Effort: "medium", TaskURL: "https://gordon.example/tasks/41"}),
		"start_fu_discuss": StartText(StartInfo{Task: "vikunja-fu-gordon-1626-c9", Model: "m", Effort: "high",
			FollowUp: true, Discuss: true}),
		"start_link_impl": StartLinkText(StartInfo{Task: "vikunja-gordon-claude-opus-1626", Model: "claude-opus-5-5[1m]",
			Effort: "medium", TaskURL: "https://gordon.example/tasks/41"}),
		"start_link_fu_discuss": StartLinkText(StartInfo{Task: "vikunja-fu-gordon-1626-c9", Model: "m", Effort: "high",
			FollowUp: true, Discuss: true}),
		"stop":              StopText("To-Do", "Doing", []string{"vikunja-a-claude-opus-5", "vikunja-a-claude-opus-5-retry1"}),
		"cancel_stop":       CancelText("/gordon", []string{"vikunja-a-claude-opus-5"}),
		"unanswered":        unanswered(77, nil, "no-agent-assignee"),
		"unanswered_two":    unanswered(78, []string{"claude-opus", "gpt-sol"}, "multiple-agent-assignees"),
		"chain_started":     c.StartedText(sub),
		"chain_waiting":     c.WaitingText(sub),
		"chain_stopped":     c.StoppedText(sub),
		"chain_no_agent":    c.NoAgentText(),
		"chain_done":        c.DoneText([]string{"https://github.com/o/r/pull/1", "https://github.com/o/r/pull/2?a=1&b=2"}, false),
		"chain_done_none":   c.DoneText(nil, false),
		"chain_done_closed": c.DoneText([]string{"https://github.com/o/r/pull/1"}, true),
		// Gordon's own: the cycle.
		"chain_cycle": c.CycleText([]event.Task{sub, {ID: 13, Title: "Other"}}),
		// Sibling pull requests changing the same files.
		"pr_overlap": c.OverlapText(event.Task{ID: 13, Index: 2, Title: "Other"}, sub),
		"merge_held": c.HeldText("0123456789abcdef", event.Task{ID: 13, Index: 2, Title: "Other"}),
		// An agent's subtasks: its proposals, and the results of a wake.
		"subtasks_proposed": ProposedText("claude-opus", "/gordon", []Proposed{{Title: "Fix <it>", Mode: "do"},
			{Title: "Test", Mode: "do"}}),
		"subtasks_proposed_one": ProposedText("claude-opus", "/gordon", []Proposed{{Title: "Fix", Mode: "do"}}),
		"subtasks_settled": SettledText("claude-opus", []Settled{{TaskID: 40, Title: "A & B", Mode: "do",
			Outcome: "done"}, {Title: "C", Mode: "do", Outcome: "rejected"}}),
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

// TestTrustOnlyGordon pins that a marker counts only on a comment by
// Gordon's own user: anyone else pasting one suppresses nothing.
func TestTrustOnlyGordon(t *testing.T) {
	body := `<p>NEXT UP: <a href="https://vikunja.example/tasks/12">x</a></p>` + "<!-- kelos:chain-started -->"
	forged := []event.TaskComment{{ID: 1, Author: "eric", Body: body}}
	if ChainStartedFor(forged, "gordon", 12) {
		t.Error("a chain-started marker by the owner counted")
	}
	ours := []event.TaskComment{{ID: 2, Author: "gordon", Body: body}}
	if !ChainStartedFor(ours, "gordon", 12) {
		t.Error("Gordon's own chain-started notice was not found")
	}
	if ChainStartedFor(ours, "gordon", 1) {
		t.Error("the notice of subtask 12 counted for subtask 1 (prefix of its link)")
	}
	if ChainStartedFor(ours, "", 12) {
		t.Error("with no service user configured, a comment was trusted")
	}
}

// TestChainStartedForLinks: a started notice counts for the task whose
// link ends in /tasks/<id>, on Vikunja's page (notices posted before) or
// Gordon's, and for no task whose id only ends or starts the same.
func TestChainStartedForLinks(t *testing.T) {
	for _, web := range []string{"https://vikunja.example", "https://gordon.example/vikunja"} {
		c := Chain{Web: web, StartBucket: "Doing"}
		body := HTML(c.StartedText(event.Task{ID: 12, Index: 3, Title: "x"}))
		ours := []event.TaskComment{{ID: 1, Author: "gordon", Body: body}}
		if !ChainStartedFor(ours, "gordon", 12) {
			t.Errorf("%s: the notice of subtask 12 was not found: %s", web, body)
		}
		for _, other := range []int64{1, 2, 120} {
			if ChainStartedFor(ours, "gordon", other) {
				t.Errorf("%s: the notice of subtask 12 counted for subtask %d", web, other)
			}
		}
	}
}

// TestChainStartedWithoutMarker: a chain-started notice posted without the
// legacy marker is found by its opening phrase in its HTML, by Gordon's
// user only.
func TestChainStartedWithoutMarker(t *testing.T) {
	c := Chain{Web: "https://vikunja.example", StartBucket: "Doing"}
	body := HTML(c.StartedText(event.Task{ID: 12, Index: 3, Title: "x"}))
	if !ChainStartedFor([]event.TaskComment{{ID: 1, Author: "gordon", Body: body}}, "gordon", 12) {
		t.Errorf("Gordon's unmarked chain-started notice was not found: %s", body)
	}
	if ChainStartedFor([]event.TaskComment{{ID: 1, Author: "eric", Body: body}}, "gordon", 12) {
		t.Error("an unmarked chain-started notice by the owner counted")
	}
	stopped := HTML(c.StoppedText(event.Task{ID: 12, Title: "Next up: next up in the chain"}))
	if ChainStartedFor([]event.TaskComment{{ID: 1, Author: "gordon", Body: stopped}}, "gordon", 12) {
		t.Errorf("a chain-stopped notice whose title quotes the phrase counted as started: %s", stopped)
	}
}

// TestIsChain: a chain notice's HTML is told by its legacy marker when it
// carries any, else by its opening phrase at its start.
func TestIsChain(t *testing.T) {
	done := HTML(Chain{}.DoneText(nil, false))
	sub := event.Task{ID: 41, Title: "First"}
	waiting, stopped, noAgent := HTML(Chain{}.WaitingText(sub)), HTML(Chain{}.StoppedText(sub)), HTML(Chain{}.NoAgentText())
	started := HTML(Chain{}.StartedText(sub))
	legacy := goldenFile(t, "testdata/html/texts.json")
	cases := []struct {
		name, text, kind string
		want             bool
	}{
		{"unmarked done", done, ChainDone, true},
		{"unmarked done is not started", done, ChainStarted, false},
		{"unmarked waiting", waiting, ChainWaiting, true},
		{"unmarked waiting is not stopped", waiting, ChainStopped, false},
		{"unmarked stopped", stopped, ChainStopped, true},
		{"unmarked stopped is not waiting", stopped, ChainWaiting, false},
		{"unmarked no-agent", noAgent, ChainNoAgent, true},
		{"unmarked no-agent is not done", noAgent, ChainDone, false},
		{"unmarked started", started, ChainStarted, true},
		{"unmarked started is not stopped", started, ChainStopped, false},
		{"legacy started", legacy["chain_started"], ChainStarted, true},
		{"legacy nested started", legacy["chain_started_nested"], ChainStarted, true},
		{"legacy parallel started", legacy["chain_started_parallel"], ChainStarted, true},
		{"legacy parallel nested started", legacy["chain_started_parallel_nested"], ChainStarted, true},
		{"legacy started is not waiting", legacy["chain_started"], ChainWaiting, false},
		{"phrase not at the start", "<p>NOTE: " + chainDoneMark + "</p>", ChainDone, false},
		{"marker wins over the phrase", done + "<!-- kelos:merged -->", ChainDone, false},
		{"legacy marker", "<p>x</p><!-- kelos:chain-no-agent -->", ChainNoAgent, true},
		{"not a chain kind", "<p>" + chainDoneMark + "</p>", Merged, false},
	}
	for _, c := range cases {
		if got := IsChain(c.text, c.kind); got != c.want {
			t.Errorf("%s: IsChain = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestActionMarkerStaysAComment(t *testing.T) {
	m := ActionMarker("post-notice:vikunja/task/1:stop:a--b,c>d")
	inner := strings.TrimSuffix(strings.TrimPrefix(m, "<!-- "), " -->")
	if strings.Contains(inner, "--") || strings.Contains(inner, ">") {
		t.Errorf("marker %q can end the HTML comment early", m)
	}
	if ActionMarker("a:b") == ActionMarker("a:c") {
		t.Error("distinct keys share a marker")
	}
}

func TestMergedPRs(t *testing.T) {
	merged := `<p>MERGED: <a href="https://github.com/o/r/pull/3">#3</a></p>` + "<!-- kelos:merged -->"
	old := `<p>Merged: <a href="https://github.com/o/r/pull/4">#4</a></p>`
	nested := `<ul><li><a href="https://github.com/o/r/pull/5?x=1&amp;y=2">p</a></li></ul>` + "<!-- kelos:chain-done -->"
	unmarked := HTML(MergedText("https://github.com/o/r/pull/6"))
	unmarkedDone := HTML(Chain{}.DoneText([]string{"https://github.com/o/r/pull/7"}, true))
	got := MergedPRs([][]event.TaskComment{
		{{Author: "gordon", Body: merged}, {Author: "eric", Body: `MERGED: <a href="https://evil/pull/9">`}},
		{{Author: "gordon", Body: old}, {Author: "gordon", Body: merged}},
		{{Author: "gordon", Body: nested}},
		{{Author: "gordon", Body: unmarked}, {Author: "gordon", Body: unmarkedDone}},
	}, "gordon")
	wantPRs := []string{"https://github.com/o/r/pull/3", "https://github.com/o/r/pull/4", "https://github.com/o/r/pull/5?x=1&y=2",
		"https://github.com/o/r/pull/6", "https://github.com/o/r/pull/7"}
	if strings.Join(got, " ") != strings.Join(wantPRs, " ") {
		t.Errorf("merged PRs %v, want %v", got, wantPRs)
	}
}

func TestFailedText(t *testing.T) {
	got := FailedText(FailedInfo{Task: "vikunja-g-claude-opus-5", Message: "Job   has\nreached the backoff limit",
		ErrorLabel: "agent-error", Namespace: "kelos-agents"})
	for _, part := range []string{
		"KELOS TASK `vikunja-g-claude-opus-5` FAILED. LABELLED `agent-error` UNTIL THE NEXT ATTEMPT STARTS.\n\n",
		"\n\nTHE LAST WORD: `Job has reached the backoff limit`\n\n",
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
	if !strings.Contains(fu, "COMMENT AGAIN: A NEW COMMENT STARTS A NEW FOLLOW-UP") || strings.Contains(fu, "THE LAST WORD") {
		t.Errorf("follow-up failed notice: %s", fu)
	}
	if long := truncate(strings.Repeat("é", 400), maxFailureChars); len([]rune(long)) != maxFailureChars || !strings.HasSuffix(long, "…") {
		t.Errorf("truncated to %d runes", len([]rune(long)))
	}
}

// TestStartLinkText: the terse start notice is the Task's name, a link to
// the task's page when there is one, and no marker, a discuss one's too.
func TestStartLinkText(t *testing.T) {
	const name = "vik-1626-gordon-impl-opus"
	cases := map[string]struct {
		s    StartInfo
		want string
	}{
		"linked": {StartInfo{Task: name, Model: "m", Effort: "high", TaskURL: "https://gordon.example/tasks/41?a=1&b=2"},
			"[" + name + "](https://gordon.example/tasks/41?a=1&b=2)"},
		"no page":           {StartInfo{Task: name}, "`" + name + "`"},
		"discuss follow-up": {StartInfo{Task: "vik-1626-c9", FollowUp: true, Discuss: true}, "`vik-1626-c9`"},
	}
	for label, c := range cases {
		if got := StartLinkText(c.s); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", label, got, c.want)
		}
	}
}

// TestDoneClosedReadsTheNestedOnlyText pins that a closed chain-done
// notice in Markdown posted before every chain closed (its sentence named
// "the chain above") still reads as closed, so its chain is not sent a
// second closed notice; the open variant never does.
func TestDoneClosedReadsTheNestedOnlyText(t *testing.T) {
	before := "CHAIN COMPLETE. EVERY SUBTASK IS DONE. THE CARD IS CLOSED, SO THE CHAIN ABOVE MOVES ON.\n\nMERGED:\n\n- NONE ON RECORD."
	if !DoneClosed(before) {
		t.Errorf("DoneClosed(%q) = false, want true", before)
	}
	if open := (Chain{}).DoneText(nil, false); DoneClosed(open) {
		t.Errorf("DoneClosed(%q) = true, want false", open)
	}
}
