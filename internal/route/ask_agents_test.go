package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// sessionsRouter is the default router with sillage's ask Session on
// claude-sonnet and two fan-out Sessions, on gpt-sol and claude-fable.
func sessionsRouter() route.Router {
	r := askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-sonnet", TurnTimeoutSeconds: 120})
	for i := range r.Config.Projects {
		if r.Config.Projects[i].Name == "sillage" {
			r.Config.Projects[i].FanOutSessions = []profile.AskSession{
				{Name: "ask-sillage-gpt", Variant: "gpt-sol", TurnTimeoutSeconds: 300},
				{Name: "ask-sillage-fable", Variant: "claude-fable", TurnTimeoutSeconds: 60}}
		}
	}
	return r
}

// askTarget is the Session and agent of a decided family's one ask.
func askTarget(t *testing.T, fd route.FamilyDecision) (target string, spec route.AskSpec) {
	t.Helper()
	if len(fd.Actions) != 1 {
		t.Fatalf("family %+v, want one ask", fd)
	}
	return string(fd.Actions[0].Target), askSpecOf(t, fd.Actions[0].Detail)
}

// sessionCase is an ask's agent settings and the Session that answers.
type sessionCase struct {
	name    string
	agents  *route.AskAgents
	session string
	variant string
	timeout int
}

// chatCases are an ask's: the project's chat agent over the global one,
// a level no Session runs skipped, the ask Session without either, and
// the planning agent never taken.
var chatCases = []sessionCase{
	{"unread", nil, "ask-sillage", "claude-sonnet", 120},
	{"none set", &route.AskAgents{Chat: []string{"", ""}}, "ask-sillage", "claude-sonnet", 120},
	{"global", &route.AskAgents{Chat: []string{"", "gpt-sol"}}, "ask-sillage-gpt", "gpt-sol", 300},
	{"project over global", &route.AskAgents{Chat: []string{"claude-fable", "gpt-sol"}}, "ask-sillage-fable",
		"claude-fable", 60},
	{"project without a Session", &route.AskAgents{Chat: []string{"deepseek", "gpt-sol"}}, "ask-sillage-gpt",
		"gpt-sol", 300},
	{"global without a Session", &route.AskAgents{Chat: []string{"", "deepseek"}}, "ask-sillage", "claude-sonnet",
		120},
	{"the ask Session's own agent", &route.AskAgents{Chat: []string{"claude-sonnet", "gpt-sol"}}, "ask-sillage",
		"claude-sonnet", 120},
	{"planning only", &route.AskAgents{Plan: []string{"gpt-sol", ""}}, "ask-sillage", "claude-sonnet", 120},
}

// expectSession checks an ask went to c's Session as its agent.
func expectSession(t *testing.T, c sessionCase, fd route.FamilyDecision) route.AskSpec {
	t.Helper()
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	target, spec := askTarget(t, fd)
	if want := "kelos-session/kelos-agents/" + c.session; target != want {
		t.Errorf("target %s, want %s", target, want)
	}
	if spec.Variant != c.variant || spec.TurnTimeoutSeconds != c.timeout {
		t.Errorf("variant %s timeout %d, want %s %d", spec.Variant, spec.TurnTimeoutSeconds, c.variant, c.timeout)
	}
	return spec
}

// TestAskGoesToTheChatSession: a task's ask goes to the Session of its
// chat agent setting.
func TestAskGoesToTheChatSession(t *testing.T) {
	for _, c := range chatCases {
		t.Run(c.name, func(t *testing.T) {
			_, fd := decideCmd(t, sessionsRouter(), event.Command{Name: event.CommandAsk, Text: "why?"},
				route.State{Task: openTask(nil), AskAgents: c.agents}, replay.Ledger{})
			expectSession(t, c, fd)
		})
	}
}

// TestProjectChatGoesToTheChatSession: the project chat's ask goes to
// the chat agent's Session too, still marked a chat.
func TestProjectChatGoesToTheChatSession(t *testing.T) {
	for _, c := range chatCases {
		t.Run(c.name, func(t *testing.T) {
			_, fd := decideCmd(t, sessionsRouter(), event.Command{Name: event.CommandAsk, Text: "what is open?"},
				route.State{Task: projectChatTask(), AskAgents: c.agents}, replay.Ledger{})
			if spec := expectSession(t, c, fd); !spec.Chat {
				t.Errorf("spec %+v, want a chat", spec)
			}
		})
	}
}

// planCases are a planning request's: the project's planning agent over
// the global one, a level no Session runs skipped, the ask Session
// without either, and the chat agent never taken.
var planCases = []sessionCase{
	{"unread", nil, "ask-sillage", "claude-sonnet", 120},
	{"global", &route.AskAgents{Plan: []string{"", "claude-fable"}}, "ask-sillage-fable", "claude-fable", 60},
	{"project over global", &route.AskAgents{Plan: []string{"gpt-sol", "claude-fable"}}, "ask-sillage-gpt",
		"gpt-sol", 300},
	{"project without a Session", &route.AskAgents{Plan: []string{"deepseek", "claude-fable"}}, "ask-sillage-fable",
		"claude-fable", 60},
	{"global without a Session", &route.AskAgents{Plan: []string{"", "deepseek"}}, "ask-sillage", "claude-sonnet",
		120},
	{"chat only", &route.AskAgents{Chat: []string{"gpt-sol", ""}}, "ask-sillage", "claude-sonnet", 120},
}

// TestPlanNowGoesToThePlanningSession: a plan-now goes to the Session of
// the planning agent setting, carrying its request.
func TestPlanNowGoesToThePlanningSession(t *testing.T) {
	for _, c := range planCases {
		t.Run(c.name, func(t *testing.T) {
			st := planningState("")
			st.AskAgents = c.agents
			_, fd := decideCmd(t, sessionsRouter(), planNow, st, rowStatus(route.StatusBacklog))
			if spec := expectSession(t, c, fd); spec.PlanRequest != cmdKey {
				t.Errorf("spec %+v, want the planning request %s", spec, cmdKey)
			}
		})
	}
}

// TestAskFirstGoesToThePlanningSession: the ask-first ask, which asks
// for a plan, goes to the planning agent's Session; an ask under any
// other key to the chat agent's.
func TestAskFirstGoesToThePlanningSession(t *testing.T) {
	agents := &route.AskAgents{Chat: []string{"gpt-sol", ""}, Plan: []string{"", "claude-fable"}}
	for key, c := range map[string]sessionCase{
		event.AskFirstKey:     {session: "ask-sillage-fable", variant: "claude-fable", timeout: 60},
		event.NewTaskStartKey: {session: "ask-sillage-gpt", variant: "gpt-sol", timeout: 300},
		cmdKey:                {session: "ask-sillage-gpt", variant: "gpt-sol", timeout: 300},
	} {
		t.Run(key, func(t *testing.T) {
			_, fd := decideCmd(t, sessionsRouter(), event.Command{Key: key, Name: event.CommandAsk, Text: "why?"},
				route.State{Task: openTask(nil), AskAgents: agents}, replay.Ledger{})
			if spec := expectSession(t, c, fd); spec.AskFirst != (key == event.AskFirstKey) {
				t.Errorf("spec %+v, want ask-first %v", spec, key == event.AskFirstKey)
			}
		})
	}
}

// TestFanOutIgnoresTheAgentSettings: a fan-out still asks every Session.
func TestFanOutIgnoresTheAgentSettings(t *testing.T) {
	_, fd := decideCmd(t, sessionsRouter(), event.Command{Name: event.CommandFanOut, Text: "which?"},
		route.State{Task: openTask(nil), AskAgents: &route.AskAgents{Chat: []string{"gpt-sol", ""}}}, replay.Ledger{})
	if len(fd.Actions) != 3 {
		t.Fatalf("actions %v, want one per Session", keys(fd.Actions))
	}
}

// TestAsksReadTheAgentSettings: an ask and a plan-now read the agent
// settings; a fan-out, a start and a cancel do not.
func TestAsksReadTheAgentSettings(t *testing.T) {
	for name, want := range map[event.CommandName]bool{event.CommandAsk: true, event.CommandPlanNow: true,
		event.CommandFanOut: false, event.CommandStart: false, event.CommandCancel: false} {
		c := event.Command{Name: name}
		if name == event.CommandAsk || name == event.CommandFanOut {
			c.Text = "why?"
		}
		ev, err := event.Parse(cmd(t, c))
		if err != nil {
			t.Fatal(err)
		}
		if got := router().Reads(ev).AskAgents; got != want {
			t.Errorf("%s reads the agent settings %v, want %v", name, got, want)
		}
	}
}
