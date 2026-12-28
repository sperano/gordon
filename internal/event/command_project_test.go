package event_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func newTask(title, description string) *event.CommandNewTask {
	return &event.CommandNewTask{Title: title, Description: description}
}

func TestParseCommandCreateTask(t *testing.T) {
	body := `{"key":"web-k","task":0,"command":"create-task","project":"gordon","new_task":{"title":"T","description":"*d*"}}`
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: []byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	want := event.Event{Source: event.SourceCommand, Kind: event.CommandProject, Action: "create-task",
		DeliveryKey: "command/project/gordon/web-k", RequestKey: "command/project/gordon/web-k",
		Command: &event.Command{Key: "web-k", Name: event.CommandCreateTask, Project: "gordon",
			NewTask: newTask("T", "*d*")}}
	if !reflect.DeepEqual(ev, want) {
		t.Errorf("event %+v, want %+v", ev, want)
	}
	if s := ev.Scope(); s != "" {
		t.Errorf("scope %q, want none: a command never waits behind a project", s)
	}
}

func TestCommandKind(t *testing.T) {
	for name, want := range map[event.CommandName]event.Kind{event.CommandCreateTask: event.CommandProject,
		event.CommandStart: event.CommandTask, event.CommandAsk: event.CommandTask} {
		if got := (event.Command{Name: name}).Kind(); got != want {
			t.Errorf("Kind of %s = %s, want %s", name, got, want)
		}
	}
}

func TestWebCommandsAreTheOwnersAndCreateTask(t *testing.T) {
	for _, c := range event.AgentCommands {
		if slices.Contains(event.WebCommands, c) {
			t.Errorf("WebCommands %v hold the agent command %s", event.WebCommands, c)
		}
	}
	for _, c := range event.GordonCommands {
		if slices.Contains(event.WebCommands, c) || slices.Contains(event.AgentCommands, c) {
			t.Errorf("Gordon's own command %s is the web app's or an agent's", c)
		}
	}
	for _, c := range event.CommandNames {
		if !slices.Contains(event.AgentCommands, c) && !slices.Contains(event.WebCommands, c) &&
			!slices.Contains(event.GordonCommands, c) {
			t.Errorf("WebCommands %v lack the owner's command %s", event.WebCommands, c)
		}
	}
}

func TestCreateTaskValidate(t *testing.T) {
	create := func(edit func(*event.Command)) event.Command {
		c := event.Command{Key: "k", Name: event.CommandCreateTask, Project: "gordon", NewTask: newTask("T", "")}
		edit(&c)
		return c
	}
	cases := []struct {
		name string
		c    event.Command
		want string // "" for valid
	}{
		{"create", create(func(*event.Command) {}), ""},
		{"with a description", create(func(c *event.Command) { c.NewTask.Description = "d" }), ""},
		{"longest project", create(func(c *event.Command) { c.Project = strings.Repeat("p", event.MaxProjectNameLength) }), ""},
		{"long project", create(func(c *event.Command) { c.Project = strings.Repeat("p", event.MaxProjectNameLength+1) }), "project must be 1 to 64"},
		{"no project", create(func(c *event.Command) { c.Project = "" }), "project must be 1 to 64"},
		{"project with a slash", create(func(c *event.Command) { c.Project = "a/b" }), "project must be 1 to 64"},
		{"bad key", create(func(c *event.Command) { c.Key = "a b" }), "idempotency key"},
		{"on a task", create(func(c *event.Command) { c.Task = 5 }), "names a project, not a task"},
		{"no new task", create(func(c *event.Command) { c.NewTask = nil }), "needs a new task"},
		{"blank title", create(func(c *event.Command) { c.NewTask.Title = " " }), "title is required"},
		{"long title", create(func(c *event.Command) { c.NewTask.Title = strings.Repeat("t", event.MaxSubtaskTitle+1) }), "title is over"},
		{"long description", create(func(c *event.Command) {
			c.NewTask.Description = strings.Repeat("d", event.MaxSubtaskDescText+1)
		}), "description is over"},
		{"every typed field", create(func(c *event.Command) {
			*c.NewTask = event.CommandNewTask{Title: "T", Agent: "claude-fable", Mode: event.NewTaskDo, Effort: "high",
				Local: true, ManualSteps: true, Send: true, Relations: []event.CommandRelation{
					{Kind: event.RelationParent, Other: 7}, {Kind: event.RelationBlockedBy, Other: 9}}}
		}), ""},
		{"bad new agent", create(func(c *event.Command) { c.NewTask.Agent = "claude opus" }), "agent must be 1 to 64"},
		{"long new agent", create(func(c *event.Command) { c.NewTask.Agent = strings.Repeat("a", event.MaxAgentLength+1) }),
			"agent must be 1 to 64"},
		{"retired mode", create(func(c *event.Command) { c.NewTask.Mode = "aws-apply" }),
			`mode "aws-apply": a new task takes one of [ask do ops]`},
		{"discuss mode", create(func(c *event.Command) { c.NewTask.Mode = "discuss" }), `mode "discuss": a new task takes one of [ask do ops]`},
		{"ops without a target", create(func(c *event.Command) { c.NewTask.Mode = "ops" }),
			"mode ops needs an ops_target, one of [cluster aws ansible]"},
		{"ops with an unknown target", create(func(c *event.Command) { c.NewTask.Mode, c.NewTask.OpsTarget = "ops", "prod" }),
			"mode ops needs an ops_target, one of [cluster aws ansible]"},
		{"a target without ops", create(func(c *event.Command) { c.NewTask.Mode, c.NewTask.OpsTarget = "do", "aws" }),
			"only mode ops takes an ops_target"},
		{"ops with a target", create(func(c *event.Command) { c.NewTask.Mode, c.NewTask.OpsTarget = "ops", "aws" }), ""},
		{"bad effort", create(func(c *event.Command) { c.NewTask.Effort = "Very High" }), "effort must be 1 to 32"},
		{"long effort", create(func(c *event.Command) { c.NewTask.Effort = strings.Repeat("e", event.MaxEffortLength+1) }),
			"effort must be 1 to 32"},
		{"too many relations", create(func(c *event.Command) {
			for i := range event.MaxNewTaskRelations + 1 {
				c.NewTask.Relations = append(c.NewTask.Relations, event.CommandRelation{Kind: event.RelationRelated, Other: int64(i + 1)})
			}
		}), "at most 16 relations"},
		{"attachments", create(func(c *event.Command) { c.NewTask.Attachments = []int64{4, 2} }), ""},
		{"most attachments", create(func(c *event.Command) {
			for i := range event.MaxNewTaskAttachments {
				c.NewTask.Attachments = append(c.NewTask.Attachments, int64(i+1))
			}
		}), ""},
		{"too many attachments", create(func(c *event.Command) {
			for i := range event.MaxNewTaskAttachments + 1 {
				c.NewTask.Attachments = append(c.NewTask.Attachments, int64(i+1))
			}
		}), "at most 10 attachments"},
		{"attachment of no upload", create(func(c *event.Command) { c.NewTask.Attachments = []int64{3, 0} }),
			"an attachment must be a positive upload id"},
		{"upload attached twice", create(func(c *event.Command) { c.NewTask.Attachments = []int64{3, 5, 3} }),
			"upload 3 is attached twice"},
		{"copies", create(func(c *event.Command) { c.NewTask.CopyAttachments = []int64{4, 2} }), ""},
		{"most copies", create(func(c *event.Command) {
			for i := range event.MaxNewTaskAttachments {
				c.NewTask.CopyAttachments = append(c.NewTask.CopyAttachments, int64(i+1))
			}
		}), ""},
		{"too many copies", create(func(c *event.Command) {
			for i := range event.MaxNewTaskAttachments + 1 {
				c.NewTask.CopyAttachments = append(c.NewTask.CopyAttachments, int64(i+1))
			}
		}), "copies at most 10 attachments"},
		{"copy of no attachment", create(func(c *event.Command) { c.NewTask.CopyAttachments = []int64{3, -1} }),
			"a copied attachment must be a positive attachment id"},
		{"attachment copied twice", create(func(c *event.Command) { c.NewTask.CopyAttachments = []int64{3, 5, 3} }),
			"attachment 3 is copied twice"},
		{"unknown relation kind", create(func(c *event.Command) {
			c.NewTask.Relations = []event.CommandRelation{{Kind: "cousin", Other: 7}}
		}), `unknown relation kind "cousin"`},
		{"relation to no task", create(func(c *event.Command) {
			c.NewTask.Relations = []event.CommandRelation{{Kind: event.RelationRelated}}
		}), "other_task must be a positive"},
		{"relation removed", create(func(c *event.Command) {
			c.NewTask.Relations = []event.CommandRelation{{Kind: event.RelationRelated, Other: 7, Remove: true}}
		}), "no relation to remove"},
		{"task related twice", create(func(c *event.Command) {
			c.NewTask.Relations = []event.CommandRelation{{Kind: event.RelationRelated, Other: 7}, {Kind: event.RelationParent, Other: 7}}
		}), "task 7 is related twice"},
		{"branched from a message", create(func(c *event.Command) {
			c.NewTask.BranchedFrom = 31
			c.NewTask.Relations = []event.CommandRelation{{Kind: event.RelationRelated, Other: 9}, {Kind: event.RelationParent, Other: 7}}
		}), ""},
		{"branch without a parent", create(func(c *event.Command) {
			c.NewTask.BranchedFrom = 31
			c.NewTask.Relations = []event.CommandRelation{{Kind: event.RelationSubtask, Other: 7}}
		}), "a task branched from a message has one parent"},
		{"branch with two parents", create(func(c *event.Command) {
			c.NewTask.BranchedFrom = 31
			c.NewTask.Relations = []event.CommandRelation{{Kind: event.RelationParent, Other: 7}, {Kind: event.RelationParent, Other: 8}}
		}), "a task branched from a message has one parent"},
		{"branch from no entry", create(func(c *event.Command) {
			c.NewTask.BranchedFrom = -1
			c.NewTask.Relations = []event.CommandRelation{{Kind: event.RelationParent, Other: 7}}
		}), "branched_from must be a positive transcript entry id"},
		{"with an agent", create(func(c *event.Command) { c.Agent = "codex" }), "takes only its project and its new task"},
		{"with a text", create(func(c *event.Command) { c.Text = "x" }), "takes only its project and its new task"},
		{"with a chain", create(func(c *event.Command) { c.Chain = 9 }), "takes only its project and its new task"},
		{"project on a start", event.Command{Key: "k", Task: 5, Name: event.CommandStart, Project: "gordon"},
			"only create-task and move take a project"},
		{"new task on an ask", event.Command{Key: "k", Task: 5, Name: event.CommandAsk, Text: "x", NewTask: newTask("T", "")},
			"only create-task and move take a project"},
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

// TestBranchParent: a task branched from a message names its parent,
// the task whose thread holds the message; any other task names none.
func TestBranchParent(t *testing.T) {
	rels := []event.CommandRelation{{Kind: event.RelationBlockedBy, Other: 9}, {Kind: event.RelationParent, Other: 7}}
	cases := map[string]struct {
		nt   event.CommandNewTask
		want int64
	}{
		"a branch":             {event.CommandNewTask{BranchedFrom: 31, Relations: rels}, 7},
		"a subtask, no branch": {event.CommandNewTask{Relations: rels}, 0},
		"no parent":            {event.CommandNewTask{BranchedFrom: 31, Relations: rels[:1]}, 0},
	}
	for name, c := range cases {
		if got := c.nt.BranchParent(); got != c.want {
			t.Errorf("%s: parent %d, want %d", name, got, c.want)
		}
	}
}

// TestProjectCommandKey: a create-task's key as its delivery spells it.
func TestProjectCommandKey(t *testing.T) {
	c := event.Command{Key: "web-k", Name: event.CommandCreateTask, Project: "gordon", NewTask: newTask("T", "")}
	if got := event.ProjectCommandKey("gordon", "web-k"); got != "command/project/gordon/web-k" || got != c.DeliveryKey() {
		t.Fatalf("key %q, want the delivery key %q", got, c.DeliveryKey())
	}
}
