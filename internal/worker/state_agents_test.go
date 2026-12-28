package worker

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// TestStateReaderStartTakesTheGlobalAgent: a start in a project without
// settings takes the global implementation agent when it is a
// configured one; a project's own beats it.
func TestStateReaderStartTakesTheGlobalAgent(t *testing.T) {
	noSettings := profiletest.Defaults()
	noSettings.Projects = append(noSettings.Projects, profile.Project{Name: "empty", ID: 77})
	tasks := commandTasks()
	tasks.tasks[9] = event.Task{ID: 9, ProjectID: 77}
	for _, c := range []struct {
		name   string
		task   int64
		global string
		want   string
	}{
		{"no row", 9, "claude-fable", "claude-fable"},
		{"no row, global not configured", 9, "retired", ""},
		{"a row", 5, "claude-fable", "gpt-sol"},
	} {
		t.Run(c.name, func(t *testing.T) {
			defaults := &fakeDefaults{global: store.AgentDefaults{Implementation: c.global}}
			sr := StateReader{Config: noSettings, Tasks: tasks, Defaults: defaults}
			st, err := sr.Read(context.Background(), commandOn(t, c.task, event.CommandStart), replay.Ledger{})
			if err != nil || st.Task == nil || st.DefaultAgent != c.want {
				t.Fatalf("state %+v (%v), want default agent %q", st, err, c.want)
			}
		})
	}
}

// TestStateReaderCreateTaskTakesTheGlobalAgent: a create-task in a
// project without settings takes the global implementation agent when
// it is a configured one, else none; a project's row keeps its own.
func TestStateReaderCreateTaskTakesTheGlobalAgent(t *testing.T) {
	for _, c := range []struct {
		project, global, want string
	}{{"vigie", "claude-fable", "claude-fable"}, {"vigie", "retired", ""}, {"sillage", "claude-fable", "gpt-sol"}} {
		t.Run(c.project+" "+c.global, func(t *testing.T) {
			defaults := &fakeDefaults{global: store.AgentDefaults{Implementation: c.global}}
			sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Defaults: defaults}
			st, err := sr.Read(context.Background(), createIn(t, c.project), replay.Ledger{})
			if err != nil || st.Defaults == nil || st.Defaults.Agent != c.want {
				t.Fatalf("defaults %+v (%v), want agent %q", st.Defaults, err, c.want)
			}
		})
	}
	defaults := &fakeDefaults{agentsErr: errors.New("down")}
	sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Defaults: defaults}
	if st, err := sr.Read(context.Background(), createIn(t, "vigie"), replay.Ledger{}); err == nil || st.Defaults != nil {
		t.Fatalf("failed agent read: defaults %+v (%v), want none and the error", st.Defaults, err)
	}
}

// askOn is a parsed ask on task.
func askOn(t *testing.T, task int64) event.Event {
	t.Helper()
	raw, err := json.Marshal(event.Command{Key: "k", Task: task, Name: event.CommandAsk, Text: "why?"})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.ParseCommand(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// TestStateReaderReadsAnAsksAgents: an ask and a plan-now read the chat
// and planning agents of the task's project at both levels; a project
// the configuration lacks reads none, and a failed read leaves the task
// unread.
func TestStateReaderReadsAnAsksAgents(t *testing.T) {
	defaults := &fakeDefaults{global: store.AgentDefaults{SessionAgents: store.SessionAgents{Chat: "gpt-sol",
		Plan: "claude-fable"}}, sessionAgents: store.SessionAgents{Chat: "claude-sonnet"}}
	sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Defaults: defaults,
		Planning: &fakePlanning{}}
	want := route.AskAgents{Chat: []string{"claude-sonnet", "gpt-sol"}, Plan: []string{"", "claude-fable"}}
	for _, ev := range []event.Event{askOn(t, 5), commandOn(t, 5, event.CommandPlanNow)} {
		name := ev.Command.Name
		st, err := sr.Read(context.Background(), ev, replay.Ledger{})
		if err != nil || st.Task == nil || st.AskAgents == nil || !reflect.DeepEqual(*st.AskAgents, want) {
			t.Fatalf("%s: agents %+v (%v), want %+v", name, st.AskAgents, err, want)
		}
	}
	st, err := sr.Read(context.Background(), commandOn(t, 8, event.CommandPlanNow), replay.Ledger{})
	if err != nil || st.Task == nil || st.AskAgents != nil || !slices.Equal(defaults.agentReads, []string{"sillage", "sillage"}) {
		t.Fatalf("unconfigured project: agents %+v (%v), reads %v, want none read", st.AskAgents, err, defaults.agentReads)
	}
	for name, d := range map[string]ProjectDefaults{"read": &fakeDefaults{agentsErr: errors.New("down")}, "no reader": nil} {
		t.Run(name, func(t *testing.T) {
			sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Defaults: d,
				Planning: &fakePlanning{}}
			st, err := sr.Read(context.Background(), commandOn(t, 5, event.CommandPlanNow), replay.Ledger{})
			if err == nil || st.Task != nil || st.AskAgents != nil {
				t.Fatalf("state %+v (%v), want nothing read and the error", st, err)
			}
		})
	}
}
