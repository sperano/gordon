package graph_test

import (
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// globalChatStore holds task 1, a task of project gordon, and task
// 1000004, the global chat task.
func globalChatStore() *graphtest.Store {
	chat := view(1000004, store.StatusBacklog, 0)
	chat.Row.VikunjaID, chat.Row.Project, chat.Row.Title, chat.Row.Mode, chat.Row.Origin =
		store.NoVikunjaID, profile.GlobalChatProject, "Global chat", store.ModeAsk, store.OriginGlobalChat
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), chat}}
}

func TestGlobalChatAnswersItsID(t *testing.T) {
	wantData(t, run(t, globalChatStore(), `{ globalChat { id } }`), `{"globalChat":{"id":"1000004"}}`)
}

func TestGlobalChatWithoutItsTask(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0)}}
	wantError(t, run(t, s, `{ globalChat { id } }`), store.ErrNoGlobalChat.Error(), `null`)
}

// TestTaskKind: the global chat task is of kind GLOBAL_CHAT, with no
// origin (its kind says what it is), as a task and as a summary; any
// other task is a TASK.
func TestTaskKind(t *testing.T) {
	s := globalChatStore()
	wantData(t, run(t, s, `{ task(id: 1000004) { kind origin } }`),
		`{"task":{"kind":"GLOBAL_CHAT","origin":null}}`)
	wantData(t, run(t, s, `{ task(id: 1) { kind } }`), `{"task":{"kind":"TASK"}}`)
	wantData(t, run(t, s, `{ taskByVikunjaId(vikunjaId: 1000004) { kind } }`),
		`{"taskByVikunjaId":{"kind":"GLOBAL_CHAT"}}`)
}

// TestGlobalChatMessageModes: the reply box offers the global chat task
// ASK alone, and nothing without a global Session; no agent, no move.
func TestGlobalChatMessageModes(t *testing.T) {
	const query = `{ task(id: 1000004) { messageModes agents moveProjects } }`
	routing := testRouting()
	wantData(t, runResolver(t, &graph.Resolver{Store: globalChatStore(), Routing: routing}, query),
		`{"task":{"messageModes":[],"agents":[],"moveProjects":[]}}`)
	routing.GlobalSession = &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat", Variant: "claude-opus"}}
	wantData(t, runResolver(t, &graph.Resolver{Store: globalChatStore(), Routing: routing}, query),
		`{"task":{"messageModes":["ASK"],"agents":[],"moveProjects":[]}}`)
}
