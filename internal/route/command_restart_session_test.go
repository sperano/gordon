package route_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// restartReceived is when the restart-session commands below were
// received.
var restartReceived = time.Date(2026, 12, 30, 4, 30, 0, 500_000_000, time.UTC)

// decideRestart decides a restart-session on task (its Gordon id) in st,
// received at restartReceived.
func decideRestart(t *testing.T, r route.Router, task int64, st route.State) (route.Decision, route.FamilyDecision) {
	t.Helper()
	d := cmd(t, event.Command{Name: event.CommandRestartSession, Task: task})
	d.ReceivedAt = restartReceived
	dec := r.DecideAuthenticated(d, st, replay.Ledger{})
	if len(dec.Families) != 1 {
		t.Fatalf("decision %+v, want one family", dec)
	}
	return dec, dec.Families[0]
}

// expectRestart checks the family restarts session for the chat task.
func expectRestart(t *testing.T, dec route.Decision, fd route.FamilyDecision, task int64, session string) {
	t.Helper()
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if len(fd.Actions) != 1 {
		t.Fatalf("actions %+v, want one", fd.Actions)
	}
	a := fd.Actions[0]
	want := action.New(action.RestartSession, action.Target("kelos-session/kelos-agents/"+session),
		route.AskValue(task, cmdKey))
	if a.Key != want.Key || a.Kind != want.Kind || a.Target != want.Target || a.Value != want.Value {
		t.Fatalf("action %+v, want %+v", a, want)
	}
	var spec route.RestartSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil {
		t.Fatal(err)
	}
	if wantSpec := (route.RestartSpec{Task: task, RequestedAt: restartReceived}); spec != wantSpec {
		t.Errorf("spec %+v, want %+v", spec, wantSpec)
	}
	if dec.StatusChange != nil {
		t.Errorf("status change %+v, want none", *dec.StatusChange)
	}
}

// TestRestartSessionOnTheGlobalChat restarts the global Session.
func TestRestartSessionOnTheGlobalChat(t *testing.T) {
	r := router()
	r.Config.GlobalSession = &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat", Variant: "claude-opus"}}
	dec, fd := decideRestart(t, r, 1000004, route.State{Task: globalTask()})
	expectRestart(t, dec, fd, 1000004, "global-chat")
}

// TestRestartSessionOnTheGlobalChatOff: without a global Session, a
// restart on the global chat task is refused global-chat-off.
func TestRestartSessionOnTheGlobalChatOff(t *testing.T) {
	_, fd := decideRestart(t, router(), 1000004, route.State{Task: globalTask()})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonGlobalChatOff)
	if len(fd.Actions) != 0 {
		t.Fatalf("actions %+v, want none", fd.Actions)
	}
}

// TestRestartSessionOnAProjectChat restarts the Session the project
// chat's asks go to: its chat agent's.
func TestRestartSessionOnAProjectChat(t *testing.T) {
	for _, c := range chatCases {
		t.Run(c.name, func(t *testing.T) {
			dec, fd := decideRestart(t, sessionsRouter(), 5, route.State{Task: projectChatTask(), AskAgents: c.agents})
			expectRestart(t, dec, fd, 5, c.session)
		})
	}
}

// TestRestartSessionOnAProjectChatOff: a project without an ask Session
// refuses its chat's restart ask-lane-off.
func TestRestartSessionOnAProjectChatOff(t *testing.T) {
	_, fd := decideRestart(t, router(), 5, route.State{Task: projectChatTask()})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonAskOff)
	if len(fd.Actions) != 0 {
		t.Fatalf("actions %+v, want none", fd.Actions)
	}
}

// TestRestartSessionOnAnyOtherTask is refused not-chat-task, even in a
// project with an ask Session.
func TestRestartSessionOnAnyOtherTask(t *testing.T) {
	r := askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-sonnet"})
	dec, fd := decideRestart(t, r, 5, route.State{Task: openTask(nil)})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonNotChatTask)
	if len(fd.Actions) != 0 || dec.StatusChange != nil {
		t.Fatalf("decision %+v, want nothing but the refusal", dec)
	}
}

// TestRestartSessionReadsTheAskAgents: a restart reads the chat agent
// settings its Session depends on.
func TestRestartSessionReadsTheAskAgents(t *testing.T) {
	ev, err := event.Parse(cmd(t, event.Command{Name: event.CommandRestartSession}))
	if err != nil {
		t.Fatal(err)
	}
	want := route.Reads{Task: 5, OwnerRequest: true, AskAgents: true}
	if got := router().Reads(ev); got != want {
		t.Errorf("restart-session reads %+v, want %+v", got, want)
	}
}
