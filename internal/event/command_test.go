package event_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestParseCommand(t *testing.T) {
	body := `{"key":"k-1","task":5,"command":"set-relation","relation":{"kind":"blocked_by","other_task":7}}`
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: []byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	want := event.Event{Source: event.SourceCommand, Kind: event.CommandTask, Action: "set-relation",
		DeliveryKey: "command/task/5/k-1", RequestKey: "command/task/5/k-1", OnTask: &event.OnTask{Task: event.Task{ID: 5}},
		Command: &event.Command{Key: "k-1", Task: 5, Name: event.CommandSetRelation,
			Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 7}}}
	if !reflect.DeepEqual(ev, want) {
		t.Errorf("event %+v, want %+v", ev, want)
	}
	if s := ev.Scope(); s != "" {
		t.Errorf("scope %q, want none: a command never waits behind a project", s)
	}
}

// TestParseCommandChainNeedsTheSyntheticHeader: a start naming a chain
// parses only from a delivery Gordon queued itself.
func TestParseCommandChainNeedsTheSyntheticHeader(t *testing.T) {
	body := []byte(`{"key":"gordon-1","task":5,"command":"start","agent":"claude-opus","chain":9}`)
	_, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body})
	if !errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), "only Gordon's own commands take a chain") {
		t.Fatalf("Parse without the header = %v, want ErrMalformed", err)
	}
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body,
		Headers: map[string]string{event.SyntheticHeader: "start"}})
	if err != nil || ev.Command.Chain != 9 || ev.Command.Agent != "claude-opus" {
		t.Fatalf("Parse with the header = %+v, %v, want the chain step", ev.Command, err)
	}
}

func TestParseCommandRunSteps(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"k","task":5,"command":"run-steps"}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Action != "run-steps" || ev.Command == nil || ev.Command.Name != event.CommandRunSteps {
		t.Errorf("event %+v, want action run-steps", ev)
	}
	if !slices.Contains(event.CommandNames, event.CommandRunSteps) || !slices.Contains(event.WordCommands, event.CommandRunSteps) {
		t.Errorf("run-steps missing from CommandNames %v or WordCommands %v", event.CommandNames, event.WordCommands)
	}
}

func TestParseCommandRetract(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"k","task":5,"command":"retract","comment":9001}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Action != "retract" || ev.Command == nil || ev.Command.Name != event.CommandRetract || ev.Command.Comment != 9001 {
		t.Errorf("event %+v, want a retract of comment 9001", ev)
	}
	if !slices.Contains(event.WordCommands, event.CommandRetract) {
		t.Errorf("retract missing from WordCommands %v", event.WordCommands)
	}
}

// TestParseCommandAsk: an ask carries its text; it is no word command
// (it needs its text) and no agent command, but a web one.
func TestParseCommandAsk(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"k","task":5,"command":"ask","text":"why **this**?"}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Action != "ask" || ev.Command == nil || ev.Command.Name != event.CommandAsk || ev.Command.Text != "why **this**?" {
		t.Errorf("event %+v, want an ask", ev)
	}
	for name, list := range map[string][]event.CommandName{"WordCommands": event.WordCommands,
		"AgentCommands": event.AgentCommands} {
		if slices.Contains(list, event.CommandAsk) {
			t.Errorf("ask in %s %v", name, list)
		}
	}
	if !slices.Contains(event.WebCommands, event.CommandAsk) {
		t.Errorf("ask missing from WebCommands %v: the web app's sendMessage sends it", event.WebCommands)
	}
}

// TestParseCommandNote: a note carries its text. It is a web command, no
// word command (it needs its text) and no agent command.
func TestParseCommandNote(t *testing.T) {
	body := []byte(`{"key":"web-k","task":5,"command":"note","text":"tried X"}`)
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body, InboxID: 42})
	if err != nil {
		t.Fatal(err)
	}
	want := &event.Command{Key: "web-k", Task: 5, Name: event.CommandNote, Text: "tried X"}
	if ev.Kind != event.CommandTask || !reflect.DeepEqual(ev.Command, want) {
		t.Errorf("event %+v command %+v, want kind %s command %+v", ev, ev.Command, event.CommandTask, want)
	}
	for name, list := range map[string][]event.CommandName{"WordCommands": event.WordCommands,
		"AgentCommands": event.AgentCommands, "MessageCommands": event.MessageCommands} {
		if slices.Contains(list, event.CommandNote) {
			t.Errorf("note in %s %v", name, list)
		}
	}
	if !slices.Contains(event.WebCommands, event.CommandNote) || !slices.Contains(event.CommandNames, event.CommandNote) {
		t.Errorf("note missing from WebCommands %v or CommandNames %v", event.WebCommands, event.CommandNames)
	}
}

// TestParseCommandDo: a do carries its text, and its delivery's inbox row
// is the message's id. Like an ask it is a web command, no word command
// (it needs its text) and no agent command.
func TestParseCommandDo(t *testing.T) {
	body := []byte(`{"key":"web-k","task":5,"command":"do","text":"wrap the call"}`)
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body, InboxID: 42})
	if err != nil {
		t.Fatal(err)
	}
	want := event.Event{Source: event.SourceCommand, Kind: event.CommandTask, Action: "do", InboxID: 42,
		DeliveryKey: "command/task/5/web-k", RequestKey: "command/task/5/web-k",
		OnTask:  &event.OnTask{Task: event.Task{ID: 5}},
		Command: &event.Command{Key: "web-k", Task: 5, Name: event.CommandDo, Text: "wrap the call"}}
	if !reflect.DeepEqual(ev, want) {
		t.Errorf("event %+v, want %+v", ev, want)
	}
	for name, list := range map[string][]event.CommandName{"WordCommands": event.WordCommands,
		"AgentCommands": event.AgentCommands} {
		if slices.Contains(list, event.CommandDo) {
			t.Errorf("do in %s %v", name, list)
		}
	}
	if !slices.Contains(event.WebCommands, event.CommandDo) || !slices.Contains(event.CommandNames, event.CommandDo) {
		t.Errorf("do missing from WebCommands %v or CommandNames %v", event.WebCommands, event.CommandNames)
	}
}

// TestParseCommandPlan: a plan carries its text and its delivery's inbox
// row, as a do; a web command, no word command and no agent command.
func TestParseCommandPlan(t *testing.T) {
	body := []byte(`{"key":"web-k","task":5,"command":"plan","text":"how would you split it?"}`)
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body, InboxID: 42})
	if err != nil {
		t.Fatal(err)
	}
	want := event.Event{Source: event.SourceCommand, Kind: event.CommandTask, Action: "plan", InboxID: 42,
		DeliveryKey: "command/task/5/web-k", RequestKey: "command/task/5/web-k",
		OnTask:  &event.OnTask{Task: event.Task{ID: 5}},
		Command: &event.Command{Key: "web-k", Task: 5, Name: event.CommandPlan, Text: "how would you split it?"}}
	if !reflect.DeepEqual(ev, want) {
		t.Errorf("event %+v, want %+v", ev, want)
	}
	for name, list := range map[string][]event.CommandName{"WordCommands": event.WordCommands,
		"AgentCommands": event.AgentCommands} {
		if slices.Contains(list, event.CommandPlan) {
			t.Errorf("plan in %s %v", name, list)
		}
	}
	for name, list := range map[string][]event.CommandName{"WebCommands": event.WebCommands,
		"CommandNames": event.CommandNames, "OwnerMessageCommands": event.OwnerMessageCommands} {
		if !slices.Contains(list, event.CommandPlan) {
			t.Errorf("plan missing from %s %v", name, list)
		}
	}
}

// TestParseCommandRetractMessage: a retract may name the Gordon message
// whose follow-up it takes back.
func TestParseCommandRetractMessage(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"k","task":5,"command":"retract","message":12}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Command.Name != event.CommandRetract || ev.Command.Message != 12 || ev.Command.Comment != 0 {
		t.Errorf("command %+v, want a retract of message 12", ev.Command)
	}
}

func TestParseCommandRefusesMalformed(t *testing.T) {
	for _, body := range []string{`not json`, `{"key":"k","task":5,"command":"reboot"}`} {
		if _, err := event.ParseCommand([]byte(body)); !errors.Is(err, event.ErrMalformed) {
			t.Errorf("ParseCommand(%s) = %v, want ErrMalformed", body, err)
		}
	}
}

func TestCommandValidate(t *testing.T) {
	rel := func(kind event.RelationKind, other int64) *event.CommandRelation {
		return &event.CommandRelation{Kind: kind, Other: other}
	}
	cases := []struct {
		name string
		c    event.Command
		want string // "" for valid
	}{
		{"start", event.Command{Key: "k", Task: 5, Name: event.CommandStart}, ""},
		{"start with an agent", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Agent: "claude-opus"}, ""},
		{"agent with a dot and an underscore", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Agent: "claude.opus_4"}, ""},
		{"relation", event.Command{Key: "k", Task: 5, Name: event.CommandSetRelation, Relation: rel(event.RelationRelated, 6)}, ""},
		{"longest key", event.Command{Key: strings.Repeat("a", event.MaxCommandKeyLength), Task: 5, Name: event.CommandClose}, ""},
		{"no key", event.Command{Task: 5, Name: event.CommandClose}, "idempotency key"},
		{"long key", event.Command{Key: strings.Repeat("a", event.MaxCommandKeyLength+1), Task: 5, Name: event.CommandClose}, "idempotency key"},
		{"key with a slash", event.Command{Key: "a/b", Task: 5, Name: event.CommandClose}, "idempotency key"},
		{"no task", event.Command{Key: "k", Name: event.CommandClose}, "task must be a positive"},
		{"unknown command", event.Command{Key: "k", Task: 5, Name: "status"}, `unknown command "status"`},
		{"longest agent", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Agent: strings.Repeat("a", event.MaxAgentLength)}, ""},
		{"long agent", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Agent: strings.Repeat("a", event.MaxAgentLength+1)}, "agent must be 1 to 64 characters"},
		{"agent with a space", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Agent: "claude opus"}, "agent must be 1 to 64 characters"},
		{"agent off start", event.Command{Key: "k", Task: 5, Name: event.CommandCancel, Agent: "x"}, "only start and set-agent take an agent"},
		{"set-agent", event.Command{Key: "k", Task: 5, Name: event.CommandSetAgent, Agent: "claude-sonnet"}, ""},
		{"set-agent without an agent", event.Command{Key: "k", Task: 5, Name: event.CommandSetAgent}, "malformed delivery: set-agent needs an agent"},
		{"set-agent with a space", event.Command{Key: "k", Task: 5, Name: event.CommandSetAgent, Agent: "claude opus"}, "agent must be 1 to 64 characters"},
		{"set-agent with a text", event.Command{Key: "k", Task: 5, Name: event.CommandSetAgent, Agent: "claude-opus", Text: "x"}, "only ask, do, comment, create-subtask and set-flag take a text"},
		{"set-agent with a chain", event.Command{Key: "k", Task: 5, Name: event.CommandSetAgent, Agent: "claude-opus", Chain: 9}, "only start takes a chain"},
		{"relation off set-relation", event.Command{Key: "k", Task: 5, Name: event.CommandClose, Relation: rel(event.RelationRelated, 6)}, "only set-relation takes a relation"},
		{"set-relation without one", event.Command{Key: "k", Task: 5, Name: event.CommandSetRelation}, "set-relation needs a relation"},
		{"set-relation with an agent", event.Command{Key: "k", Task: 5, Name: event.CommandSetRelation, Agent: "x", Relation: rel(event.RelationRelated, 6)}, "only start and set-agent take an agent"},
		{"run-steps", event.Command{Key: "k", Task: 5, Name: event.CommandRunSteps}, ""},
		{"run-steps with an agent", event.Command{Key: "k", Task: 5, Name: event.CommandRunSteps, Agent: "x"}, "malformed delivery: only start and set-agent take an agent"},
		{"run-steps with a relation", event.Command{Key: "k", Task: 5, Name: event.CommandRunSteps, Relation: rel(event.RelationRelated, 6)}, "malformed delivery: only set-relation takes a relation"},
		{"unknown kind", event.Command{Key: "k", Task: 5, Name: event.CommandSetRelation, Relation: rel("duplicates", 6)}, `unknown relation kind "duplicates"`},
		{"no other task", event.Command{Key: "k", Task: 5, Name: event.CommandSetRelation, Relation: rel(event.RelationRelated, 0)}, "other_task must be"},
		{"itself", event.Command{Key: "k", Task: 5, Name: event.CommandSetRelation, Relation: rel(event.RelationRelated, 5)}, "cannot relate to itself"},
		{"chain step", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Agent: "claude-opus", Chain: 9}, ""},
		{"chain off start", event.Command{Key: "k", Task: 5, Name: event.CommandCancel, Chain: 9}, "only start takes a chain"},
		{"chain on an agent command", event.Command{Key: "k", Task: 5, Name: event.CommandComment, Text: "x", Chain: 9}, "only start takes a chain"},
		{"negative chain", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Chain: -9}, "only start takes a chain, another positive task id"},
		{"chain of itself", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Chain: 5}, "only start takes a chain"},
		{"retract", event.Command{Key: "k", Task: 5, Name: event.CommandRetract}, ""},
		{"retract of a comment", event.Command{Key: "k", Task: 5, Name: event.CommandRetract, Comment: 9001}, ""},
		{"negative comment", event.Command{Key: "k", Task: 5, Name: event.CommandRetract, Comment: -1}, "malformed delivery: comment must be a positive comment id"},
		{"comment off retract", event.Command{Key: "k", Task: 5, Name: event.CommandCancel, Comment: 9001}, "only retract takes a comment"},
		{"comment on set-relation", event.Command{Key: "k", Task: 5, Name: event.CommandSetRelation, Relation: rel(event.RelationRelated, 6), Comment: 9001}, "only retract takes a comment"},
		{"comment on an agent command", event.Command{Key: "k", Task: 5, Name: event.CommandComment, Text: "x", Comment: 9001}, "only retract takes a comment"},
		{"retract with an agent", event.Command{Key: "k", Task: 5, Name: event.CommandRetract, Agent: "x"}, "only start and set-agent take an agent"},
		{"ask", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: "why?"}, ""},
		{"longest ask", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: strings.Repeat("a", event.MaxAskText)}, ""},
		{"long ask", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: strings.Repeat("a", event.MaxAskText+1)}, "text is over 16384 bytes"},
		{"blank ask", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: " \n"}, "text is required"},
		{"ask without text", event.Command{Key: "k", Task: 5, Name: event.CommandAsk}, "text is required"},
		{"ask with a NUL", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: "a\x00b"}, "text must be UTF-8 text without NUL"},
		{"ask not UTF-8", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: "a\xffb"}, "text must be UTF-8 text without NUL"},
		{"ask with an agent", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: "x", Agent: "claude-opus"}, "ask takes only its text"},
		{"ask with a flag", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: "x", Flag: &event.CommandFlag{Name: event.FlagLocal}}, "ask takes only its text"},
		{"ask with a subtask", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: "x", Subtask: &event.CommandSubtask{Title: "T"}}, "ask takes only its text"},
		{"ask with a relation", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: "x", Relation: rel(event.RelationRelated, 6)}, "only set-relation takes a relation"},
		{"text off ask", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Text: "x"}, "only ask, do, comment, create-subtask and set-flag take a text"},
		{"do", event.Command{Key: "k", Task: 5, Name: event.CommandDo, Text: "go"}, ""},
		{"longest do", event.Command{Key: "k", Task: 5, Name: event.CommandDo, Text: strings.Repeat("a", event.MaxAskText)}, ""},
		{"long do", event.Command{Key: "k", Task: 5, Name: event.CommandDo, Text: strings.Repeat("a", event.MaxAskText+1)}, "text is over 16384 bytes"},
		{"do without text", event.Command{Key: "k", Task: 5, Name: event.CommandDo}, "text is required"},
		{"blank do", event.Command{Key: "k", Task: 5, Name: event.CommandDo, Text: "\t"}, "text is required"},
		{"do with a NUL", event.Command{Key: "k", Task: 5, Name: event.CommandDo, Text: "a\x00b"}, "text must be UTF-8 text without NUL"},
		{"do with an agent", event.Command{Key: "k", Task: 5, Name: event.CommandDo, Text: "x", Agent: "claude-opus"}, "do takes only its text"},
		{"do with a comment", event.Command{Key: "k", Task: 5, Name: event.CommandDo, Text: "x", Comment: 9001}, "only retract takes a comment"},
		{"do with a message", event.Command{Key: "k", Task: 5, Name: event.CommandDo, Text: "x", Message: 12}, "only retract takes a message"},
		{"do with a chain", event.Command{Key: "k", Task: 5, Name: event.CommandDo, Text: "x", Chain: 9}, "only start takes a chain"},
		{"plan", event.Command{Key: "k", Task: 5, Name: event.CommandPlan, Text: "split it?"}, ""},
		{"plan without text", event.Command{Key: "k", Task: 5, Name: event.CommandPlan}, "text is required"},
		{"long plan", event.Command{Key: "k", Task: 5, Name: event.CommandPlan, Text: strings.Repeat("a", event.MaxAskText+1)}, "text is over 16384 bytes"},
		{"plan with an agent", event.Command{Key: "k", Task: 5, Name: event.CommandPlan, Text: "x", Agent: "claude-opus"}, "plan takes only its text"},
		{"note", event.Command{Key: "k", Task: 5, Name: event.CommandNote, Text: "for the record"}, ""},
		{"long note", event.Command{Key: "k", Task: 5, Name: event.CommandNote, Text: strings.Repeat("a", event.MaxAskText+1)}, "text is over 16384 bytes"},
		{"note without text", event.Command{Key: "k", Task: 5, Name: event.CommandNote}, "text is required"},
		{"note with an agent", event.Command{Key: "k", Task: 5, Name: event.CommandNote, Text: "x", Agent: "claude-opus"}, "note takes only its text"},
		{"retract of a message", event.Command{Key: "k", Task: 5, Name: event.CommandRetract, Message: 12}, ""},
		{"negative message", event.Command{Key: "k", Task: 5, Name: event.CommandRetract, Message: -1}, "message must be a positive Gordon message id"},
		{"message off retract", event.Command{Key: "k", Task: 5, Name: event.CommandCancel, Message: 12}, "only retract takes a message"},
		{"retract of a comment and a message", event.Command{Key: "k", Task: 5, Name: event.CommandRetract, Comment: 9001, Message: 12}, "a comment or a message, not both"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.c.Validate()
			switch {
			case c.want == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
				t.Errorf("Validate() = %v, want ErrMalformed naming %q", err, c.want)
			}
		})
	}
}

func TestRelationVikunjaKinds(t *testing.T) {
	want := map[event.RelationKind]string{event.RelationParent: "parenttask", event.RelationSubtask: "subtask",
		event.RelationBlockedBy: "blocked", event.RelationBlocking: "blocking", event.RelationRelated: "related", "copiedto": ""}
	for k, v := range want {
		if got := k.VikunjaKind(); got != v {
			t.Errorf("%s.VikunjaKind() = %q, want %q", k, got, v)
		}
	}
}

// TestPullRequestPayloadParsesBack: the synthetic payload parses back to
// the pull request it was built from, base SHA, draft and merged included.
func TestPullRequestPayloadParsesBack(t *testing.T) {
	open := event.PullRequest{Repository: "sperano/sillage", Number: 12, Title: "Fix", URL: "https://github.com/sperano/sillage/pull/12",
		State: "open", Author: "sperano", HeadRef: "kelos/vikunja-5", HeadSHA: "0123456789abcdef0123456789abcdef01234567",
		HeadRepo: "sperano/sillage", BaseRef: "main", BaseSHA: "89abcdef0123456789abcdef0123456789abcdef", Labels: []string{"kelos:claude-opus"}}
	draft, merged := open, open
	draft.Draft = true
	merged.State, merged.Merged = "closed", true
	for name, pr := range map[string]event.PullRequest{"open": open, "draft": draft, "merged": merged} {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(event.PullRequestPayload(event.ActionSynchronize, pr))
			if err != nil {
				t.Fatal(err)
			}
			headers := map[string]string{event.GitHubEventHeader: event.GitHubEventPullRequest, event.GitHubDeliveryHeader: "g-1"}
			ev, err := event.ParseGitHub(event.Delivery{Source: event.SourceGitHub, Headers: headers, Body: raw})
			if err != nil {
				t.Fatal(err)
			}
			if ev.Kind != event.GitHubPullRequest || ev.Action != event.ActionSynchronize {
				t.Errorf("parsed %s/%s, want a pull_request synchronize", ev.Kind, ev.Action)
			}
			if got := ev.GitHub.PullRequest; !reflect.DeepEqual(got, pr) {
				t.Errorf("parsed %+v, want %+v", got, pr)
			}
		})
	}
}
