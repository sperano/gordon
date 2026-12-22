package graph_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// openGordonChat opens project gordon's chat.
const openGordonChat = `mutation { openProjectChat(project: "gordon") { id project session variant } }`

// TestChatProjects: the projects with an ask Session, in the
// configuration's order (testRouting: gordon alone).
func TestChatProjects(t *testing.T) {
	wantData(t, run(t, &graphtest.Store{}, `{ chatProjects }`), `{"chatProjects":["gordon"]}`)
}

// TestOpenProjectChatCreatesItOnce: the first open creates the project's
// chat task, a later one answers the same task; each names the Session
// answering it.
func TestOpenProjectChatCreatesItOnce(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0)}}
	want := `{"openProjectChat":{"id":"2","project":"gordon","session":"ask-gordon","variant":"claude-fable"}}`
	wantData(t, run(t, s, openGordonChat), want)
	wantData(t, run(t, s, openGordonChat), want)
	if len(s.Views) != 2 || s.Views[1].Row.Origin != store.OriginProjectChat || s.Views[1].Row.Project != "gordon" {
		t.Fatalf("views %+v, want task 1 and gordon's chat task", s.Views)
	}
}

// TestOpenProjectChatRefused: a project not configured, or one without
// an ask Session, has no chat, and the store is not asked for one.
func TestOpenProjectChatRefused(t *testing.T) {
	for _, c := range []struct{ project, msg string }{
		{"nope", graph.ErrUnknownProject.Error() + `: "nope"`},
		{"wiki", graph.ErrProjectChatOff.Error() + `: "wiki"`},
	} {
		t.Run(c.project, func(t *testing.T) {
			s := &graphtest.Store{}
			wantError(t, run(t, s, `mutation { openProjectChat(project: "`+c.project+`") { id } }`), c.msg, `null`)
			if n := s.Reads["ProjectChatTask"]; n != 0 {
				t.Fatalf("ProjectChatTask read %d times, want none", n)
			}
		})
	}
}

// TestOpenProjectChatStoreFailure: the store's error is the answer's.
func TestOpenProjectChatStoreFailure(t *testing.T) {
	s := &graphtest.Store{Fail: map[string]error{"ProjectChatTask": errors.New("down")}}
	wantError(t, run(t, s, openGordonChat), "down", `null`)
}

// projectChatStore holds task 1 and task 2, gordon's chat task.
func projectChatStore() *graphtest.Store {
	chat := view(2, store.StatusBacklog, 0)
	chat.Row.Title, chat.Row.Mode, chat.Row.Origin = "gordon chat", store.ModeAsk, store.OriginProjectChat
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), chat}}
}

// TestProjectChatTask: a project's chat task is of kind PROJECT_CHAT,
// with no origin, its reply box offers ASK alone, and no agent or move.
func TestProjectChatTask(t *testing.T) {
	wantData(t, run(t, projectChatStore(), `{ task(id: 2) { kind origin messageModes agents moveProjects } }`),
		`{"task":{"kind":"PROJECT_CHAT","origin":null,"messageModes":["ASK"],"agents":[],"moveProjects":[]}}`)
}

// TestProjectChatTaskWithoutAskSession: once its project has no ask
// Session, the chat task's reply box offers nothing.
func TestProjectChatTaskWithoutAskSession(t *testing.T) {
	routing := testRouting()
	for i := range routing.Projects {
		routing.Projects[i].AskSession = nil
	}
	wantData(t, runResolver(t, &graph.Resolver{Store: projectChatStore(), Routing: routing},
		`{ task(id: 2) { messageModes } }`), `{"task":{"messageModes":[]}}`)
}
