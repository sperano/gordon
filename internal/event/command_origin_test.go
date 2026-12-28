package event_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestCreateTaskOriginShape(t *testing.T) {
	for _, c := range []struct {
		origin string
		want   string
	}{
		{"", ""},
		{event.OriginClusterTriage, ""},
		{"triage", `origin "triage": a new task takes one of [cluster-triage]`},
	} {
		nt := newTask("T", "")
		nt.Origin = c.origin
		err := event.Command{Key: "mcp-k", Name: event.CommandCreateTask, Project: "gordon", NewTask: nt}.Validate()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("origin %q refused: %v", c.origin, err)
		case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
			t.Errorf("origin %q: error %v, want %q", c.origin, err, c.want)
		}
	}
}

// TestCreateTaskOriginByRow: only an agent's row sets an origin, and an
// agent's create-task, with an origin (the triage's) or without (a task
// agent's), takes none of the owner's extras.
func TestCreateTaskOriginByRow(t *testing.T) {
	agent := map[string]string{event.AgentCommandHeader: "mcp"}
	web := map[string]string{event.WebCommandHeader: "web"}
	synthetic := map[string]string{event.SyntheticHeader: "start"}
	triage := func(edit func(*event.CommandNewTask)) []byte {
		nt := event.CommandNewTask{Title: "T", Origin: event.OriginClusterTriage}
		if edit != nil {
			edit(&nt)
		}
		raw, err := json.Marshal(event.Command{Key: "mcp-k", Name: event.CommandCreateTask, Project: "gordon", NewTask: &nt})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	plain := triage(func(n *event.CommandNewTask) { n.Origin = "" })
	planNow := triage(func(n *event.CommandNewTask) { n.Origin, n.PlanNow = "", true })
	for _, c := range []struct {
		name    string
		body    []byte
		headers map[string]string
		want    string
	}{
		{"agent's triage task", triage(nil), agent, ""},
		{"web app's triage task", triage(nil), web, "only an agent's create-task takes an origin"},
		{"owner's triage task", triage(nil), nil, "only an agent's create-task takes an origin"},
		{"Gordon's triage task", triage(nil), synthetic, "only an agent's create-task takes an origin"},
		{"web app's plain task", plain, web, ""},
		{"agent's plain task", plain, agent, ""},
		{"agent's sent plain task", func() []byte {
			b, err := json.Marshal(event.Command{Key: "mcp-k", Name: event.CommandCreateTask, Project: "gordon",
				NewTask: &event.CommandNewTask{Title: "T", Send: true}})
			if err != nil {
				t.Fatal(err)
			}
			return b
		}(), agent, "an agent's create-task neither sends, branches nor attaches"},
		{"agent's sent task", triage(func(n *event.CommandNewTask) { n.Send = true }), agent,
			"an agent's create-task neither sends, branches nor attaches"},
		{"agent's ask-first task", triage(func(n *event.CommandNewTask) { n.AskFirst = true }), agent,
			"an agent's create-task neither sends, branches nor attaches"},
		{"agent's branch", triage(func(n *event.CommandNewTask) {
			n.BranchedFrom = 3
			n.Relations = []event.CommandRelation{{Kind: event.RelationParent, Other: 4}}
		}), agent, "an agent's create-task neither sends, branches nor attaches"},
		{"agent's plan-now task", planNow, agent, "an agent's create-task neither sends, branches nor attaches"},
		{"web app's plan-now task", planNow, web, ""},
		{"agent's uploads", triage(func(n *event.CommandNewTask) { n.Attachments = []int64{7} }), agent,
			"an agent's create-task neither sends, branches nor attaches"},
		{"agent's copies", triage(func(n *event.CommandNewTask) { n.CopyAttachments = []int64{7} }), agent, ""},
		{"agent's auto-merge", triage(func(n *event.CommandNewTask) { n.AutoMerge = new(true) }), agent,
			"an agent's create-task does not set auto-merge"},
		{"agent's no-auto-merge", triage(func(n *event.CommandNewTask) { n.AutoMerge = new(false) }), agent,
			"an agent's create-task does not set auto-merge"},
		{"web app's auto-merge", func() []byte {
			b, err := json.Marshal(event.Command{Key: "web-k", Name: event.CommandCreateTask, Project: "gordon",
				NewTask: &event.CommandNewTask{Title: "T", AutoMerge: new(true)}})
			if err != nil {
				t.Fatal(err)
			}
			return b
		}(), web, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: c.body, Headers: c.headers})
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}

// TestCommentAuthorByRow: only an agent's row names a comment's author;
// the owner's, the web app's or Gordon's own row cannot attribute a
// reply to an agent.
func TestCommentAuthorByRow(t *testing.T) {
	body, err := json.Marshal(event.Command{Key: "mcp-post_comment-1", Task: 5, Name: event.CommandComment, Text: "hi",
		Author: "workstation-codex"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{"agent's", map[string]string{event.AgentCommandHeader: "mcp"}, ""},
		{"web app's", map[string]string{event.WebCommandHeader: "web"}, "only an agent's comment takes an author"},
		{"owner's", nil, "only an agent's comment takes an author"},
		{"Gordon's", map[string]string{event.SyntheticHeader: "start"}, "only an agent's comment takes an author"},
		{"Gordon's as an agent's", map[string]string{event.SyntheticHeader: "start", event.AgentCommandHeader: "mcp"},
			"only an agent's comment takes an author"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: body, Headers: c.headers})
			switch {
			case c.want == "" && (err != nil || ev.Command.Author != "workstation-codex"):
				t.Fatalf("event %+v, %v; want the author kept", ev.Command, err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}
