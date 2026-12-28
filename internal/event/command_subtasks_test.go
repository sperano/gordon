package event_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestSubtaskCommandValidate(t *testing.T) {
	item := func(mode string, blockedBy ...int) event.CommandNewSubtask {
		return event.CommandNewSubtask{Title: "T", Mode: mode, BlockedBy: blockedBy}
	}
	batch := func(items ...event.CommandNewSubtask) event.Command {
		return event.Command{Key: "k", Task: 5, Name: event.CommandCreateSubtasks,
			Subtasks: &event.CommandSubtasks{Items: items}}
	}
	standalone := func(wake bool, items ...event.CommandNewSubtask) event.Command {
		c := batch(items...)
		c.Subtasks.Standalone, c.Subtasks.Wake = true, wake
		return c
	}
	in := func(project string, blockedBy ...int) event.CommandNewSubtask {
		s := item(event.SubtaskDo, blockedBy...)
		s.Project = project
		return s
	}
	many := make([]event.CommandNewSubtask, event.MaxSubtasksPerCommand+1)
	for i := range many {
		many[i] = item(event.SubtaskDo)
	}
	cases := []struct {
		name string
		c    event.Command
		want string // "" for valid
	}{
		{"batch", batch(item(event.SubtaskDo), item(event.SubtaskDo, 0)), ""},
		{"discuss mode", batch(item("discuss")), `mode "discuss": a subtask takes one of [do]`},
		{"no subtasks", event.Command{Key: "k", Task: 5, Name: event.CommandCreateSubtasks}, "needs its subtasks"},
		{"empty", batch(), "takes 1 to 8 subtasks"},
		{"too many", batch(many...), "takes 1 to 8 subtasks"},
		{"ask mode", batch(item(event.NewTaskAsk)), `mode "ask"`},
		{"blocked by itself", batch(item(event.SubtaskDo, 0)), "waits only for an earlier one"},
		{"blocked by a later one", batch(item(event.SubtaskDo, 1), item(event.SubtaskDo)), "waits only for an earlier one"},
		{"blocked twice", batch(item(event.SubtaskDo), item(event.SubtaskDo, 0, 0)), "named twice"},
		{"untitled", batch(event.CommandNewSubtask{Mode: event.SubtaskDo}), "title is required"},
		{"resources", batch(event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo, Cores: "cores-8", Memory: "16Gi"}), ""},
		{"long cores", batch(event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo,
			Cores: strings.Repeat("c", event.MaxChoiceLength+1)}), "subtask 0: cores must be empty or at most 64 bytes"},
		{"unprintable memory", batch(event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo, Memory: "8\nGi"}),
			"subtask 0: memory must be empty or at most 64 bytes"},
		{"with a text", func() event.Command { c := batch(item(event.SubtaskDo)); c.Text = "x"; return c }(),
			"takes only its own argument"},
		{"standalone", standalone(false, in("vigie"), in("")), ""},
		{"standalone with a wake", standalone(true, in("vigie")), "standalone tasks take no wake"},
		{"standalone blocked", standalone(false, in("vigie"), in("vigie", 0)), "a standalone task takes no blocked_by"},
		{"standalone bad project", standalone(false, in("a b")), "project must be 1 to 64 characters"},
		{"standalone long project", standalone(false, in(strings.Repeat("p", event.MaxProjectNameLength+1))),
			"project must be 1 to 64 characters"},
		{"subtask in a project", batch(in("vigie")), "only a standalone task names one"},
		{"copies", batch(event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo, CopyAttachments: []int64{3, 4}}), ""},
		{"copied twice", batch(item(event.SubtaskDo), event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo,
			CopyAttachments: []int64{3, 3}}), "subtask 1: attachment 3 is copied twice"},
		{"wait", event.Command{Key: "k", Task: 5, Name: event.CommandWaitSubtasks, WaitFor: []int64{7}}, ""},
		{"wait for all", event.Command{Key: "k", Task: 5, Name: event.CommandWaitSubtasks}, ""},
		{"wait twice", event.Command{Key: "k", Task: 5, Name: event.CommandWaitSubtasks, WaitFor: []int64{7, 7}},
			"each once"},
		// Only the one-word comment, which has no body, decides them all.
		{"approve all", event.Command{Key: "k", Task: 5, Name: event.CommandApproveSubtasks},
			"approve-subtasks names the proposals it decides"},
		{"reject none", event.Command{Key: "k", Task: 5, Name: event.CommandRejectSubtasks, Proposals: []int64{}},
			"reject-subtasks names the proposals it decides"},
		{"approve some", event.Command{Key: "k", Task: 5, Name: event.CommandApproveSubtasks, Proposals: []int64{3}}, ""},
		{"approve and start", event.Command{Key: "k", Task: 5, Name: event.CommandApproveSubtasks, Proposals: []int64{3},
			Start: true}, ""},
		{"reject and start", event.Command{Key: "k", Task: 5, Name: event.CommandRejectSubtasks, Proposals: []int64{3},
			Start: true}, "only approve-subtasks takes start"},
		{"start with start", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Start: true},
			"only approve-subtasks takes start"},
		{"create-task with start", event.Command{Key: "k", Name: event.CommandCreateTask, Project: "p",
			NewTask: &event.CommandNewTask{Title: "T"}, Start: true}, "only approve-subtasks takes start"},
		{"reject some", event.Command{Key: "k", Task: 5, Name: event.CommandRejectSubtasks, Proposals: []int64{1, 2}}, ""},
		{"bad proposal", event.Command{Key: "k", Task: 5, Name: event.CommandRejectSubtasks, Proposals: []int64{0}},
			"must be positive"},
		{"proposals on a start", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Proposals: []int64{1}},
			"only the subtask commands"},
		{"wake", event.Command{Key: "k", Task: 5, Name: event.CommandWake, Wake: 3}, ""},
		{"wake without one", event.Command{Key: "k", Task: 5, Name: event.CommandWake}, "positive wake id"},
		{"wake with proposals", event.Command{Key: "k", Task: 5, Name: event.CommandWake, Wake: 3, Proposals: []int64{1}},
			"takes only its own argument"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.c.Validate()
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.want != "" && (err == nil || !errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}

// TestOwnerDecidesProposals: Parse refuses the owner's go or no-go on an
// agent's row and on Gordon's own row, and a wake on any row but
// Gordon's own: an agent can never approve its own proposals.
func TestOwnerDecidesProposals(t *testing.T) {
	approve, _ := json.Marshal(event.Command{Key: "k", Task: 5, Name: event.CommandApproveSubtasks, Proposals: []int64{1}})
	wake, _ := json.Marshal(event.Command{Key: "k", Task: 5, Name: event.CommandWake, Wake: 3})
	for _, c := range []struct {
		name    string
		body    []byte
		headers map[string]string
		ok      bool
	}{
		{"owner's approve", approve, nil, true},
		{"web app's approve", approve, map[string]string{event.WebCommandHeader: "web"}, true},
		{"agent's approve", approve, map[string]string{event.AgentCommandHeader: "mcp"}, false},
		{"Gordon's approve", approve, map[string]string{event.SyntheticHeader: "start"}, false},
		{"Gordon's wake", wake, map[string]string{event.SyntheticHeader: "wake"}, true},
		{"owner's wake", wake, nil, false},
		{"agent's wake", wake, map[string]string{event.AgentCommandHeader: "mcp"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: c.body, Headers: c.headers})
			if (err == nil) != c.ok || err != nil && !errors.Is(err, event.ErrMalformed) {
				t.Errorf("error %v, want ok %v", err, c.ok)
			}
		})
	}
}

func TestOwnerSubtaskCommandsAreNoAgents(t *testing.T) {
	for _, c := range event.OwnerSubtaskCommands {
		for _, a := range event.AgentCommands {
			if a == c {
				t.Errorf("%s is an agent command", c)
			}
		}
	}
}
