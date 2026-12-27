package event_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestAskFirstTitle: the title of a free text is its first non-blank
// line, trimmed, cut on a character boundary to the title's limit with
// an ellipsis.
func TestAskFirstTitle(t *testing.T) {
	long := strings.Repeat("a", event.MaxSubtaskTitle-4) + "ééé"
	cases := []struct {
		name, text, want string
	}{
		{"one line", "let's translate gordon to italian", "let's translate gordon to italian"},
		{"first non-blank line", "\n  \n  Translate it  \nto italian\n", "Translate it"},
		{"blank", " \n\t\n", ""},
		{"at the limit", strings.Repeat("b", event.MaxSubtaskTitle), strings.Repeat("b", event.MaxSubtaskTitle)},
		// 246 a's then é (2 bytes each): the cut at 247 bytes falls inside
		// the first é, so it ends after the a's.
		{"cut inside a character", long, strings.Repeat("a", event.MaxSubtaskTitle-4) + "…"},
		{"cut before a blank", strings.Repeat("c", event.MaxSubtaskTitle-5) + "   dddd", strings.Repeat("c", event.MaxSubtaskTitle-5) + "…"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := event.AskFirstTitle(c.text)
			if got != c.want || len(got) > event.MaxSubtaskTitle {
				t.Errorf("AskFirstTitle = %q (%d bytes), want %q", got, len(got), c.want)
			}
		})
	}
}

// TestCreateTaskAskFirstValidate: an ask-first task is a do task that
// sends its own first ask.
func TestCreateTaskAskFirstValidate(t *testing.T) {
	cases := []struct {
		name string
		edit func(*event.CommandNewTask)
		want string // "" for valid
	}{
		{"ask first", func(*event.CommandNewTask) {}, ""},
		{"mode do", func(n *event.CommandNewTask) { n.Mode = event.NewTaskDo }, ""},
		{"mode ask", func(n *event.CommandNewTask) { n.Mode = event.NewTaskAsk }, `an ask-first task is a do task: mode "ask"`},
		{"mode ops", func(n *event.CommandNewTask) { n.Mode, n.OpsTarget = event.NewTaskOps, "aws" },
			`an ask-first task is a do task: mode "ops"`},
		{"sent", func(n *event.CommandNewTask) { n.Send = true }, "an ask-first task sends its own first ask: it takes no send"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			nt := newTask("T", "the text")
			nt.AskFirst = true
			c.edit(nt)
			err := event.Command{Key: "k", Name: event.CommandCreateTask, Project: "gordon", NewTask: nt}.Validate()
			switch {
			case c.want == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
				t.Errorf("Validate() = %v, want ErrMalformed naming %q", err, c.want)
			}
		})
	}
}
