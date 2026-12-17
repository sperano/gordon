package transcript

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

func commandEvent(t *testing.T, c event.Command) event.Event {
	t.Helper()
	c.Key, c.Task = "k-1", taskID
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.ParseCommand(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestCommandEntry(t *testing.T) {
	ev := commandEvent(t, event.Command{Name: event.CommandStart, Agent: "claude-opus"})
	got := Of(config(), ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, route.Decision{})
	want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1",
		Source: store.SourceGordon, Kind: store.KindCommand, Detail: "start claude-opus"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// TestAskEntry: an ask or a fan-out is the owner's message, its text the
// body, once (each Session's reply is its own entry).
func TestAskEntry(t *testing.T) {
	for _, name := range event.MessageCommands {
		ev := commandEvent(t, event.Command{Name: name, Text: "why **this**?"})
		cfg := config()
		got := Of(cfg, ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, route.Decision{})
		want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1",
			Source: store.SourceGordon, Kind: store.KindOwnerMessage, Author: cfg.Policy.VikunjaOwner,
			Detail: string(name), Body: "why **this**?"}}}
		if want.Entries[0].Author == "" {
			t.Fatal("the test configuration has no owner")
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %+v\nwant %+v", name, got, want)
		}
	}
}

func TestCreationAskEntry(t *testing.T) {
	for _, c := range []struct{ synthetic, ref string }{
		{store.SyntheticNewTaskTitleOnly, TitleOnlyCreationRef},
		{store.SyntheticNewTask, ""},
	} {
		t.Run(c.synthetic, func(t *testing.T) {
			ev := commandEvent(t, event.Command{Name: event.CommandAsk, Text: "Original title"})
			ev.Synthetic = c.synthetic
			cfg := config()
			got := Of(cfg, ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, route.Decision{})
			want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1",
				Source: store.SourceGordon, Kind: store.KindOwnerMessage, Author: cfg.Policy.VikunjaOwner,
				Detail: DetailAsk, Ref: c.ref, Body: "Original title"}}}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v\nwant %+v", got, want)
			}
		})
	}
}

// TestDoEntry: a do is the owner's message too; its ref names the
// message (its inbox row), which a retract takes back.
func TestDoEntry(t *testing.T) {
	ev := commandEvent(t, event.Command{Name: event.CommandDo, Text: "wrap the *call*"})
	ev.InboxID = 42
	cfg := config()
	dispatched := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Dispatch}}}
	got := Of(cfg, ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, dispatched)
	want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1",
		Source: store.SourceGordon, Kind: store.KindOwnerMessage, Author: cfg.Policy.VikunjaOwner, Detail: DetailDo,
		Ref: "message/42", Body: "wrap the *call*"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// TestPlanEntry: a plan is the owner's message, detail plan, its ref
// naming the message as a do's does.
func TestPlanEntry(t *testing.T) {
	ev := commandEvent(t, event.Command{Name: event.CommandPlan, Text: "how would you *split* it?"})
	ev.InboxID = 43
	cfg := config()
	dispatched := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Dispatch}}}
	got := Of(cfg, ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, dispatched)
	want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1",
		Source: store.SourceGordon, Kind: store.KindOwnerMessage, Author: cfg.Policy.VikunjaOwner, Detail: DetailPlan,
		Ref: "message/43", Body: "how would you *split* it?"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// TestNoteEntry: a note is the owner's message, detail note, with no ref
// (nothing takes it back) even though it has an inbox row.
func TestNoteEntry(t *testing.T) {
	ev := commandEvent(t, event.Command{Name: event.CommandNote, Text: "tried *X*"})
	ev.InboxID = 42
	cfg := config()
	acted := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Act}}}
	got := Of(cfg, ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, acted)
	want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1",
		Source: store.SourceGordon, Kind: store.KindOwnerMessage, Author: cfg.Policy.VikunjaOwner, Detail: "note",
		Body: "tried *X*"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// TestRefusalNotice: a command the decision did nothing for says why in
// the thread, after its own entry: refused, or unchanged when the task
// was already as it asked. One that acted, dispatched or is decided
// again adds nothing.
func TestRefusalNotice(t *testing.T) {
	family := func(o route.Outcome, reason string) route.Decision {
		return route.Decision{Families: []route.FamilyDecision{{Outcome: o, Reason: reason}}}
	}
	cases := []struct {
		name         string
		cmd          event.Command
		dec          route.Decision
		detail, body string // "" for no notice
	}{
		{"acted", event.Command{Name: event.CommandCancel}, family(route.Act, ""), "", ""},
		{"acted with a reason", event.Command{Name: event.CommandStart}, family(route.Act, route.ReasonBlocked), "", ""},
		{"dispatched", event.Command{Name: event.CommandDo, Text: "x"}, family(route.Dispatch, ""), "", ""},
		{"state unavailable", event.Command{Name: event.CommandCancel}, route.Decision{Outcome: route.Retry, Reason: route.ReasonStateUnavailable}, "", ""},
		{"request handled", event.Command{Name: event.CommandCancel}, route.Decision{Outcome: route.Duplicate, Reason: route.ReasonRequestHandled}, "", ""},
		{"undecided", event.Command{Name: event.CommandCancel}, route.Decision{}, "", ""},
		{"ignored", event.Command{Name: event.CommandReReview}, family(route.Ignore, "no-open-pull-request"),
			"refused no-open-pull-request", "re-review was refused: no-open-pull-request"},
		{"rejected", event.Command{Name: event.CommandDo, Text: "x"}, family(route.Reject, "task-spec-task-template-invalid"),
			"refused task-spec-task-template-invalid", "do was refused: task-spec-task-template-invalid"},
		{"conflict", event.Command{Name: event.CommandDo, Text: "x"}, family(route.Conflict, "multiple-agents"),
			"refused multiple-agents", "do was refused: multiple-agents"},
		{"already so", event.Command{Name: event.CommandMergeWhenGreen}, family(route.Duplicate, "auto-merge-set"),
			"unchanged auto-merge-set", "merge-when-green changed nothing: auto-merge-set"},
		{"off already", event.Command{Name: event.CommandCancelMergeWhenGreen}, family(route.Duplicate, "auto-merge-unset"),
			"unchanged auto-merge-unset", "cancel-merge-when-green changed nothing: auto-merge-unset"},
		{"without a reason", event.Command{Name: event.CommandClose}, family(route.Ignore, ""),
			"refused ignore", "close was refused: ignore"},
		{"fan-out off", event.Command{Name: event.CommandFanOut, Text: "x"}, family(route.Ignore, route.ReasonFanOutOff),
			"refused fan-out-off", "fan-out was refused: fan-out-off"},
		{"markdown in the reason", event.Command{Name: event.CommandClose}, family(route.Ignore, "a_b*c"),
			"refused a_b*c", `close was refused: a\_b\*c`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev := commandEvent(t, c.cmd)
			got := Of(config(), ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, c.dec).Entries
			if c.detail == "" {
				if len(got) != 1 {
					t.Fatalf("entries %+v, want the command's only", got)
				}
				return
			}
			want := store.TranscriptEntry{TaskID: taskID, Key: "command/task/2077/k-1/refused", Source: store.SourceGordon,
				Kind: store.KindNotice, Author: "gordon", Detail: c.detail, Body: c.body}
			if len(got) != 2 || !reflect.DeepEqual(got[1], want) {
				t.Fatalf("entries %+v, want the command's and %+v", got, want)
			}
		})
	}
}

// TestRefusalNoticeOnlyForOwnerCommands: Gordon's own commands and an
// agent's are read by no one in the thread: a refused one adds no notice.
func TestRefusalNoticeOnlyForOwnerCommands(t *testing.T) {
	refused := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Ignore, Reason: "task-done"}}}
	for _, prefix := range []string{event.SyntheticKeyPrefix, event.AgentKeyPrefix} {
		ev := commandEvent(t, event.Command{Name: event.CommandStart})
		ev.Command.Key = prefix + "1"
		if got := Of(config(), ev, route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}, refused); len(got.Entries) != 1 {
			t.Errorf("%s: entries %+v, want the command's only", prefix, got.Entries)
		}
	}
}

// TestRefusalNoticeOfProposalDecisions: the owner's go or no-go on an
// agent's proposals is an owner command, so one that did nothing says
// why in the thread; Gordon's own wake, refused, adds no notice.
func TestRefusalNoticeOfProposalDecisions(t *testing.T) {
	st := route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}
	family := func(o route.Outcome, reason string) route.Decision {
		return route.Decision{Families: []route.FamilyDecision{{Outcome: o, Reason: reason}}}
	}
	approve := commandEvent(t, event.Command{Name: event.CommandApproveSubtasks, Proposals: []int64{1}})
	got := Of(config(), approve, st, family(route.Duplicate, route.ReasonProposalsDecided)).Entries
	if len(got) != 2 || got[1].Detail != "unchanged proposals-decided" ||
		got[1].Body != "approve-subtasks changed nothing: proposals-decided" {
		t.Errorf("approve entries %+v, want the command's and its unchanged notice", got)
	}
	reject := commandEvent(t, event.Command{Name: event.CommandRejectSubtasks, Proposals: []int64{9}})
	got = Of(config(), reject, st, family(route.Reject, route.ReasonUnknownProposal)).Entries
	if len(got) != 2 || got[1].Detail != "refused unknown-proposal" {
		t.Errorf("reject entries %+v, want the command's and its refusal", got)
	}
	wake := commandEvent(t, event.Command{Name: event.CommandWake, Wake: 3})
	wake.Command.Key = event.SyntheticKeyPrefix + "wake-3"
	if got := Of(config(), wake, st, family(route.Reject, route.ReasonNoWake)).Entries; len(got) != 1 {
		t.Errorf("wake entries %+v, want the command's only", got)
	}
}

// TestCommandEntryNeedsAConfiguredFreshTask: the command names no
// project, so an unread task or one of another project adds nothing.
func TestCommandEntryNeedsAConfiguredFreshTask(t *testing.T) {
	ev := commandEvent(t, event.Command{Name: event.CommandCancel})
	for name, st := range map[string]route.State{
		"unread":       {},
		"unconfigured": {Task: &event.Task{ID: taskID, ProjectID: 999}},
		"another task": {Task: &event.Task{ID: taskID + 1, ProjectID: projectID}},
	} {
		if got := Of(config(), ev, st, route.Decision{}); len(got.Entries) != 0 {
			t.Errorf("%s: %+v, want nothing", name, got)
		}
	}
}

// TestGlobalChatTaskEntries: the global chat task's project is no
// configured one, yet its commands are recorded: an ask is the owner's
// message, a refused command its refusal notice.
func TestGlobalChatTaskEntries(t *testing.T) {
	cfg := config()
	st := route.State{Task: &event.Task{ID: taskID, Origin: event.OriginGlobalChat}}
	ask := Of(cfg, commandEvent(t, event.Command{Name: event.CommandAsk, Text: "hi"}), st, route.Decision{})
	want := []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1", Source: store.SourceGordon,
		Kind: store.KindOwnerMessage, Author: cfg.Policy.VikunjaOwner, Detail: "ask", Body: "hi"}}
	if !reflect.DeepEqual(ask.Entries, want) {
		t.Fatalf("ask: %+v\nwant %+v", ask.Entries, want)
	}
	refused := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Ignore, Reason: route.ReasonGlobalTask}}}
	start := Of(cfg, commandEvent(t, event.Command{Name: event.CommandStart}), st, refused)
	want = []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/k-1", Source: store.SourceGordon,
		Kind: store.KindCommand, Detail: "start"}, {TaskID: taskID, Key: "command/task/2077/k-1/refused",
		Source: store.SourceGordon, Kind: store.KindNotice, Author: "gordon", Detail: "refused global-task",
		Body: "start was refused: global-task"}}
	if !reflect.DeepEqual(start.Entries, want) {
		t.Fatalf("start: %+v\nwant %+v", start.Entries, want)
	}
}

func TestCommandDetail(t *testing.T) {
	cases := map[string]event.Command{
		"close":                         {Name: event.CommandClose},
		"start gpt-sol":                 {Name: event.CommandStart, Agent: "gpt-sol"},
		"start claude-opus chain 12":    {Name: event.CommandStart, Agent: "claude-opus", Chain: 12},
		"set-relation blocked_by 12":    {Name: event.CommandSetRelation, Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 12}},
		"set-relation remove related 3": {Name: event.CommandSetRelation, Relation: &event.CommandRelation{Kind: event.RelationRelated, Other: 3, Remove: true}},
		"set-flag local on":             {Name: event.CommandSetFlag, Flag: &event.CommandFlag{Name: event.FlagLocal, Set: true}},
		"set-fix-suggestions off":       {Name: event.CommandSetFixSuggestions, FixSuggestions: new(false)},
		"set-fix-suggestions on":        {Name: event.CommandSetFixSuggestions, FixSuggestions: new(true)},
		"set-agent claude-sonnet":       {Name: event.CommandSetAgent, Agent: "claude-sonnet"},
		"set-resources cores cores-8 memory default": {Name: event.CommandSetResources,
			Resources: &event.CommandResources{Cores: "cores-8"}},
		"set-resources cores default memory 16Gi": {Name: event.CommandSetResources,
			Resources: &event.CommandResources{Memory: "16Gi"}},
		"move dummy":                {Name: event.CommandMove, Project: "dummy"},
		"retract":                   {Name: event.CommandRetract},
		"ask":                       {Name: event.CommandAsk, Text: "why?"},
		"retract comment 9001":      {Name: event.CommandRetract, Comment: 9001},
		"retract message 42":        {Name: event.CommandRetract, Message: 42},
		"do":                        {Name: event.CommandDo, Text: "go"},
		"set-flag manual_steps off": {Name: event.CommandSetFlag, Flag: &event.CommandFlag{Name: event.FlagManualSteps}},
		"comment":                   {Name: event.CommandComment, Text: "private reply"},
		"create-subtask":            {Name: event.CommandCreateSubtask, Subtask: &event.CommandSubtask{Title: "T"}},
	}
	for want, c := range cases {
		if got := CommandDetail(c); got != want {
			t.Errorf("CommandDetail(%+v) = %q, want %q", c, got, want)
		}
	}
}

// askEvent is the ask of agent claude-opus's command c, parsed from its
// row as the worker parses it.
func askEvent(t *testing.T, c event.Command) event.Event {
	t.Helper()
	c.Key, c.Task = event.AskKeyPrefix+"t-r1", taskID
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: raw,
		Headers: map[string]string{event.AgentCommandHeader: "mcp", event.AskCommandHeader: "claude-opus"}})
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// TestAskForOwnerEntries: an ask's command for the owner is its agent's,
// with the ask's ref, never the owner's own (a note too); one that did
// nothing says why in the thread, which the owner reads.
func TestAskForOwnerEntries(t *testing.T) {
	st := route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}
	acted := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Act}}}
	key := "command/task/2077/mcp-ask-t-r1"
	got := Of(config(), askEvent(t, event.Command{Name: event.CommandClose}), st, acted)
	want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: key, Source: store.SourceGordon,
		Kind: store.KindCommand, Author: "claude-opus", Detail: "close", Ref: RefAskForOwner}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("close: got %+v\nwant %+v", got, want)
	}
	got = Of(config(), askEvent(t, event.Command{Name: event.CommandNote, Text: "tried *X*"}), st, acted)
	want = store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: key, Source: store.SourceGordon,
		Kind: store.KindOwnerMessage, Author: "claude-opus", Detail: "note", Ref: RefAskForOwner, Body: "tried *X*"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("note: got %+v\nwant %+v", got, want)
	}
	got = Of(config(), askEvent(t, event.Command{Name: event.CommandRetract, Message: 42}), st, acted)
	want = store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: key, Source: store.SourceGordon,
		Kind: store.KindCommand, Author: "claude-opus", Detail: "retract message 42", Ref: RefAskForOwner}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("retract: got %+v\nwant %+v", got, want)
	}
	nothing := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Ignore, Reason: route.ReasonNothingQueued}}}
	got = Of(config(), askEvent(t, event.Command{Name: event.CommandRetract}), st, nothing)
	retractNotice := store.TranscriptEntry{TaskID: taskID, Key: key + "/refused", Source: store.SourceGordon,
		Kind: store.KindNotice, Author: "gordon", Detail: "refused nothing-queued",
		Body: "retract was refused: nothing-queued"}
	if len(got.Entries) != 2 || got.Entries[0].Author != "claude-opus" || !reflect.DeepEqual(got.Entries[1], retractNotice) {
		t.Errorf("retract with nothing queued: got %+v, want the agent's command and %+v", got, retractNotice)
	}
	refused := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Ignore, Reason: "task-done"}}}
	got = Of(config(), askEvent(t, event.Command{Name: event.CommandStart}), st, refused)
	notice := store.TranscriptEntry{TaskID: taskID, Key: key + "/refused", Source: store.SourceGordon,
		Kind: store.KindNotice, Author: "gordon", Detail: "refused task-done", Body: "start was refused: task-done"}
	if len(got.Entries) != 2 || !reflect.DeepEqual(got.Entries[1], notice) || got.Verdict != "refused task-done" {
		t.Errorf("refused start: got %+v, want the command's and %+v", got, notice)
	}
}

// TestAskPullRequestCommandEntries: an ask's re-review, merge when green
// and run-steps for the owner are its agent's, and one the worker
// refused or found done already says why in the thread.
func TestAskPullRequestCommandEntries(t *testing.T) {
	st := route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}
	key := "command/task/2077/mcp-ask-t-r1"
	cases := []struct {
		name    event.CommandName
		outcome route.Outcome
		reason  string
		notice  store.TranscriptEntry
	}{
		{event.CommandReReview, route.Ignore, route.ReasonNoPullRequest, store.TranscriptEntry{TaskID: taskID,
			Key: key + "/refused", Source: store.SourceGordon, Kind: store.KindNotice, Author: "gordon",
			Detail: "refused no-open-pull-request", Body: "re-review was refused: no-open-pull-request"}},
		{event.CommandMergeWhenGreen, route.Duplicate, route.ReasonAutoMergeSet, store.TranscriptEntry{TaskID: taskID,
			Key: key + "/refused", Source: store.SourceGordon, Kind: store.KindNotice, Author: "gordon",
			Detail: "unchanged auto-merge-set", Body: "merge-when-green changed nothing: auto-merge-set"}},
		{event.CommandRunSteps, route.Ignore, route.ReasonNoPendingSteps, store.TranscriptEntry{TaskID: taskID,
			Key: key + "/refused", Source: store.SourceGordon, Kind: store.KindNotice, Author: "gordon",
			Detail: "refused no-pending-steps", Body: "run-steps was refused: no-pending-steps"}},
	}
	for _, c := range cases {
		dec := route.Decision{Families: []route.FamilyDecision{{Outcome: c.outcome, Reason: c.reason}}}
		got := Of(config(), askEvent(t, event.Command{Name: c.name}), st, dec)
		command := store.TranscriptEntry{TaskID: taskID, Key: key, Source: store.SourceGordon, Kind: store.KindCommand,
			Author: "claude-opus", Detail: string(c.name), Ref: RefAskForOwner}
		if len(got.Entries) != 2 || !reflect.DeepEqual(got.Entries[0], command) || !reflect.DeepEqual(got.Entries[1], c.notice) {
			t.Errorf("%s: got %+v\nwant %+v and %+v", c.name, got.Entries, command, c.notice)
		}
	}
}

// TestAskProposalDecisionEntries: an ask's go and no-go on proposals for
// the owner are its agent's, and one that did nothing says why in the
// thread.
func TestAskProposalDecisionEntries(t *testing.T) {
	st := route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}
	key := "command/task/2077/mcp-ask-t-r1"
	cases := []struct {
		name    event.CommandName
		outcome route.Outcome
		reason  string
		notice  store.TranscriptEntry
	}{
		{event.CommandApproveSubtasks, route.Duplicate, route.ReasonProposalsDecided, store.TranscriptEntry{
			TaskID: taskID, Key: key + "/refused", Source: store.SourceGordon, Kind: store.KindNotice, Author: "gordon",
			Detail: "unchanged proposals-decided", Body: "approve-subtasks changed nothing: proposals-decided"}},
		{event.CommandRejectSubtasks, route.Reject, route.ReasonUnknownProposal, store.TranscriptEntry{
			TaskID: taskID, Key: key + "/refused", Source: store.SourceGordon, Kind: store.KindNotice, Author: "gordon",
			Detail: "refused unknown-proposal", Body: "reject-subtasks was refused: unknown-proposal"}},
	}
	for _, c := range cases {
		dec := route.Decision{Families: []route.FamilyDecision{{Outcome: c.outcome, Reason: c.reason}}}
		got := Of(config(), askEvent(t, event.Command{Name: c.name, Proposals: []int64{1}}), st, dec)
		command := store.TranscriptEntry{TaskID: taskID, Key: key, Source: store.SourceGordon, Kind: store.KindCommand,
			Author: "claude-opus", Detail: string(c.name), Ref: RefAskForOwner}
		if len(got.Entries) != 2 || !reflect.DeepEqual(got.Entries[0], command) || !reflect.DeepEqual(got.Entries[1], c.notice) {
			t.Errorf("%s: got %+v\nwant %+v and %+v", c.name, got.Entries, command, c.notice)
		}
	}
}

// TestAskMessageEntries: an ask's do or plan for the owner is an owner's
// message by the ask's agent, its ref the ask's followed by the
// message's (which a retract names and the web app follows), its text
// the ask's; the owner's own keeps the owner and the message's ref.
func TestAskMessageEntries(t *testing.T) {
	st := route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}
	dispatched := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Dispatch}}}
	for _, name := range []event.CommandName{event.CommandDo, event.CommandPlan} {
		ev := askEvent(t, event.Command{Name: name, Text: "go ahead"})
		ev.InboxID = 42
		got := Of(config(), ev, st, dispatched)
		want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "command/task/2077/mcp-ask-t-r1",
			Source: store.SourceGordon, Kind: store.KindOwnerMessage, Author: "claude-opus", Detail: string(name),
			Ref: "ask-for-owner/message/42", Body: "go ahead"}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v\nwant %+v", name, got, want)
		}
		if !IsAskRelay(got.Entries[0].Ref) {
			t.Errorf("%s: ref %q is no ask's relay", name, got.Entries[0].Ref)
		}
		own := commandEvent(t, event.Command{Name: name, Text: "go ahead"})
		own.InboxID = 42
		if e := Of(config(), own, st, dispatched).Entries[0]; e.Author != "eric" || e.Ref != "message/42" || IsAskRelay(e.Ref) {
			t.Errorf("%s: the owner's own entry %+v", name, e)
		}
	}
}

// TestIsAskRelay: the ask's ref alone or followed by "/" and more; no
// other ref, a message's included.
func TestIsAskRelay(t *testing.T) {
	for ref, want := range map[string]bool{"ask-for-owner": true, "ask-for-owner/message/42": true,
		"message/42": false, "": false, "ask-for-owners": false, "x/ask-for-owner": false} {
		if got := IsAskRelay(ref); got != want {
			t.Errorf("IsAskRelay(%q) = %v, want %v", ref, got, want)
		}
	}
}
