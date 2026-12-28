package graph_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestCreateTaskAskFirstTakesItsText: an ask-first task's blank title is
// its text's first line, its blank description its title; a title and a
// description given are stored as given.
func TestCreateTaskAskFirstTakesItsText(t *testing.T) {
	long := strings.Repeat("w", event.MaxSubtaskTitle+10)
	cases := []struct {
		name, args string
		want       event.CommandNewTask
	}{
		{"the title only", `title: "let's translate gordon to italian"`,
			event.CommandNewTask{Title: "let's translate gordon to italian", Description: "let's translate gordon to italian", AskFirst: true}},
		{"the description only", `title: " ", description: "Translate it\n\nto *italian*"`,
			event.CommandNewTask{Title: "Translate it", Description: "Translate it\n\nto *italian*", AskFirst: true}},
		{"a long description only", `title: "", description: "` + long + `"`,
			event.CommandNewTask{Title: strings.Repeat("w", event.MaxSubtaskTitle-len("…")) + "…", Description: long, AskFirst: true}},
		{"both", `title: "Italian", description: "translate it"`,
			event.CommandNewTask{Title: "Italian", Description: "translate it", AskFirst: true}},
		{"mode do", `title: "Italian", fields: {mode: DO}`,
			event.CommandNewTask{Title: "Italian", Description: "Italian", Mode: event.NewTaskDo, AskFirst: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := settingsStore()
			args := c.args
			if !strings.Contains(args, "fields:") {
				args += `, fields: {askFirst: true}`
			} else {
				args = strings.Replace(args, "fields: {", "fields: {askFirst: true, ", 1)
			}
			run(t, s, `mutation { createTask(project: "gordon", key: "n", `+args+`) { duplicate } }`)
			if len(s.Commands) != 1 || !reflect.DeepEqual(*s.Commands[0].NewTask, c.want) {
				t.Fatalf("commands %+v, want the new task %+v", s.Commands, c.want)
			}
		})
	}
}

// TestCreateTaskAskFirstRefusals: an ask-first task takes no send, no
// mode but do, a project with an ask lane, and some text; nothing is
// stored when it is refused.
func TestCreateTaskAskFirstRefusals(t *testing.T) {
	cases := map[string]struct{ project, args, want string }{
		"sent": {"gordon", `title: "T", fields: {askFirst: true, send: true}`,
			"bad command: an ask-first task sends its own first ask: it takes no send"},
		"mode ask": {"gordon", `title: "T", fields: {askFirst: true, mode: ASK}`,
			`bad command: an ask-first task is a do task: mode "ask"`},
		"no ask lane": {"wiki", `title: "T", fields: {askFirst: true}`, "bad command: project wiki has no chat lane"},
		"no text":     {"gordon", `title: " ", description: "\n", fields: {askFirst: true}`, "bad command: title is required"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := settingsStore()
			wantError(t, run(t, s, `mutation { createTask(project: "`+c.project+`", key: "k", `+c.args+`) { project } }`),
				c.want, `null`)
			if len(s.Commands) != 0 {
				t.Errorf("commands %+v, want none", s.Commands)
			}
		})
	}
}
