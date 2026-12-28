package event_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestParseAgentCommand(t *testing.T) {
	body := `{"key":"mcp-set_flag-1","task":5,"command":"set-flag","flag":{"name":"local","set":true}}`
	ev, err := event.ParseCommand([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := &event.Command{Key: "mcp-set_flag-1", Task: 5, Name: event.CommandSetFlag,
		Flag: &event.CommandFlag{Name: event.FlagLocal, Set: true}}
	if ev.Action != "set-flag" || !reflect.DeepEqual(ev.Command, want) {
		t.Errorf("event %+v, command %+v, want %+v", ev, ev.Command, want)
	}
}

func TestAgentCommandsAreNoWordCommands(t *testing.T) {
	for _, n := range event.AgentCommands {
		if !slices.Contains(event.CommandNames, n) || slices.Contains(event.WordCommands, n) {
			t.Errorf("%s: want a command and no word command", n)
		}
	}
}

func TestAgentCommandValidate(t *testing.T) {
	sub := func(title, desc string) *event.CommandSubtask {
		return &event.CommandSubtask{Title: title, Description: desc}
	}
	flag := &event.CommandFlag{Name: event.FlagManualSteps}
	cmd := func(name event.CommandName) event.Command { return event.Command{Key: "k", Task: 5, Name: name} }
	with := func(c event.Command, f func(*event.Command)) event.Command { f(&c); return c }
	cases := []struct {
		name string
		c    event.Command
		want string // "" for valid
	}{
		{"comment", with(cmd(event.CommandComment), func(c *event.Command) { c.Text = "hi" }), ""},
		{"longest comment", with(cmd(event.CommandComment), func(c *event.Command) { c.Text = strings.Repeat("a", event.MaxCommentText) }), ""},
		{"long comment", with(cmd(event.CommandComment), func(c *event.Command) { c.Text = strings.Repeat("a", event.MaxCommentText+1) }),
			"text is over 16384 bytes"},
		{"blank comment", with(cmd(event.CommandComment), func(c *event.Command) { c.Text = " \n" }), "text is required"},
		{"comment with a NUL", with(cmd(event.CommandComment), func(c *event.Command) { c.Text = "a\x00b" }), "text must be UTF-8 text without NUL"},
		{"comment not UTF-8", with(cmd(event.CommandComment), func(c *event.Command) { c.Text = "a\xffb" }), "text must be UTF-8 text without NUL"},
		{"comment with a flag", with(cmd(event.CommandComment), func(c *event.Command) { c.Text, c.Flag = "hi", flag }),
			"comment takes only its own argument"},
		{"comment with an agent", with(cmd(event.CommandComment), func(c *event.Command) { c.Text, c.Agent = "hi", "x" }),
			"comment takes only its own argument"},
		{"comment with an author", with(cmd(event.CommandComment), func(c *event.Command) {
			c.Text, c.Author = "hi", "workstation-claude"
		}), ""},
		{"comment with a longest author", with(cmd(event.CommandComment), func(c *event.Command) {
			c.Text, c.Author = "hi", strings.Repeat("a", event.MaxAgentLength)
		}), ""},
		{"comment with a long author", with(cmd(event.CommandComment), func(c *event.Command) {
			c.Text, c.Author = "hi", strings.Repeat("a", event.MaxAgentLength+1)
		}), "author must be 1 to 64 characters"},
		{"comment with a spaced author", with(cmd(event.CommandComment), func(c *event.Command) {
			c.Text, c.Author = "hi", "eric (owner)"
		}), "author must be 1 to 64 characters"},
		{"flag with an author", with(cmd(event.CommandSetFlag), func(c *event.Command) { c.Flag, c.Author = flag, "codex" }),
			"only comment and edit take an author"},
		{"create-task with an author", event.Command{Key: "k", Name: event.CommandCreateTask, Project: "gordon",
			NewTask: &event.CommandNewTask{Title: "T"}, Author: "codex"}, "only comment and edit take an author"},
		{"subtask", with(cmd(event.CommandCreateSubtask), func(c *event.Command) { c.Subtask = sub("T", "") }), ""},
		{"subtask without one", cmd(event.CommandCreateSubtask), "create-subtask needs a subtask"},
		{"untitled subtask", with(cmd(event.CommandCreateSubtask), func(c *event.Command) { c.Subtask = sub(" ", "d") }), "title is required"},
		{"long title", with(cmd(event.CommandCreateSubtask), func(c *event.Command) {
			c.Subtask = sub(strings.Repeat("t", event.MaxSubtaskTitle+1), "")
		}), "title is over 250 bytes"},
		{"long description", with(cmd(event.CommandCreateSubtask), func(c *event.Command) {
			c.Subtask = sub("T", strings.Repeat("d", event.MaxSubtaskDescText+1))
		}), "description is over 16384 bytes"},
		{"description with a NUL", with(cmd(event.CommandCreateSubtask), func(c *event.Command) { c.Subtask = sub("T", "\x00") }),
			"description must be UTF-8"},
		{"subtask with a text", with(cmd(event.CommandCreateSubtask), func(c *event.Command) { c.Subtask, c.Text = sub("T", ""), "x" }),
			"create-subtask takes only its own argument"},
		{"flag", with(cmd(event.CommandSetFlag), func(c *event.Command) { c.Flag = flag }), ""},
		{"flag without one", cmd(event.CommandSetFlag), "set-flag needs a flag"},
		{"unknown flag", with(cmd(event.CommandSetFlag), func(c *event.Command) { c.Flag = &event.CommandFlag{Name: "urgent"} }),
			`unknown flag "urgent"`},
		{"text off agent commands", with(cmd(event.CommandClose), func(c *event.Command) { c.Text = "x" }),
			"only ask, do, comment, create-subtask and set-flag take"},
		{"flag off agent commands", with(cmd(event.CommandStart), func(c *event.Command) { c.Flag = flag }),
			"only ask, do, comment, create-subtask and set-flag take"},
		{"set-relation with a text", with(cmd(event.CommandSetRelation), func(c *event.Command) {
			c.Relation, c.Text = &event.CommandRelation{Kind: event.RelationRelated, Other: 6}, "x"
		}), "set-relation takes only its relation"},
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
