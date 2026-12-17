package apiv2

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// fakeTasks holds task 7 (Vikunja 2077), task 9 (gordonOnlyID, no
// Vikunja task) and an inbox that refuses a
// delivery key it already stored, as the store does.
type fakeTasks struct {
	readErr, acceptErr error
	accepted           []store.Delivery
}

var testRow = store.TaskRow{Key: testTaskKey, Project: "gordon", Title: "M1.4", Status: store.StatusRunning,
	Mode: store.ModeDo, Agent: "claude-opus", Effort: "high", Local: true, ManualSteps: true,
	FixSuggestions: true}

func (f *fakeTasks) TaskByID(_ context.Context, id int64) (store.TaskRow, error) {
	switch {
	case f.readErr != nil:
		return store.TaskRow{}, f.readErr
	case id == gordonOnlyID:
		return gordonOnlyRow, nil
	case id != 7:
		return store.TaskRow{}, store.ErrNoTask
	}
	return testRow, nil
}

// gordonOnlyID is the fake's task without a Vikunja task.
const gordonOnlyID = 9

var gordonOnlyRow = store.TaskRow{Key: gordonOnlyID, Project: "gordon", Title: "Gordon only",
	Status: store.StatusBacklog, Mode: store.ModeDo}

func (f *fakeTasks) Accept(_ context.Context, d store.Delivery) (int64, bool, error) {
	if f.acceptErr != nil {
		return 0, false, f.acceptErr
	}
	for _, a := range f.accepted {
		if a.DeliveryKey == d.DeliveryKey {
			return 0, true, nil
		}
	}
	f.accepted = append(f.accepted, d)
	return int64(len(f.accepted)), false, nil
}

func tasksAPI(t *testing.T, f *fakeTasks) *API {
	t.Helper()
	return New(&fakeSchema{}, testBuild).WithOwner(testOwner).WithTasks(TasksConfig{Store: f})
}

const commandsPath = "/v2/tasks/7/commands"

func postCommand(api *API, path, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set(HeaderUsername, testOwner)
	if key != "" {
		req.Header.Set(IdempotencyKeyHeader, key)
	}
	rec := httptest.NewRecorder()
	api.Handler().ServeHTTP(rec, req)
	return rec
}

func TestTaskStatus(t *testing.T) {
	rec := send(tasksAPI(t, &fakeTasks{}).Handler(), http.MethodGet, "/v2/tasks/7", testOwner, "")
	check(t, rec, http.StatusOK, `{"task_id":7,"project":"gordon","title":"M1.4",`+
		`"status":"running","mode":"do","agent":"claude-opus","effort":"high","local":true,"manual_steps":true,`+
		`"fix_suggestions":true}`+"\n")
}

// TestTaskStatusWithoutVikunja: a task without a Vikunja task is read
// without vikunja_task_id.
func TestTaskStatusWithoutVikunja(t *testing.T) {
	rec := send(tasksAPI(t, &fakeTasks{}).Handler(), http.MethodGet, "/v2/tasks/9", testOwner, "")
	check(t, rec, http.StatusOK, `{"task_id":9,"project":"gordon","title":"Gordon only",`+
		`"status":"backlog","mode":"do","agent":"","effort":"","local":false,"manual_steps":false,`+
		`"fix_suggestions":false}`+"\n")
}

// TestCommandWithoutVikunja: a command on a task without a Vikunja task
// is stored naming it by its task key, its Gordon id, keyed by it, and
// answered without a Vikunja id.
func TestCommandWithoutVikunja(t *testing.T) {
	f := &fakeTasks{}
	rec := postCommand(tasksAPI(t, f), "/v2/tasks/9/commands", "k-1", `{"command":"start"}`)
	check(t, rec, http.StatusAccepted, `{"task_id":9,"command":"start",`+
		`"delivery_key":"command/task/9/k-1","duplicate":false}`+"\n")
	if len(f.accepted) != 1 {
		t.Fatalf("%d deliveries stored, want 1", len(f.accepted))
	}
	ev, err := event.Parse(event.Delivery{Source: f.accepted[0].Source, Body: f.accepted[0].Body})
	if err != nil || ev.Command.Task != gordonOnlyID {
		t.Fatalf("stored command %+v, %v; want task %d", ev.Command, err, gordonOnlyID)
	}
}

func TestTaskStatusStoreAnswers(t *testing.T) {
	check(t, send(tasksAPI(t, &fakeTasks{}).Handler(), http.MethodGet, "/v2/tasks/8", testOwner, ""),
		http.StatusNotFound, `{"error":"no such task"}`+"\n")
	check(t, send(tasksAPI(t, &fakeTasks{readErr: errors.New("down")}).Handler(), http.MethodGet, "/v2/tasks/7", testOwner, ""),
		http.StatusServiceUnavailable, `{"error":"database unavailable"}`+"\n")
}

func TestCommandIsStored(t *testing.T) {
	f := &fakeTasks{}
	rec := postCommand(tasksAPI(t, f), commandsPath, "k-1", `{"command":"start","agent":"claude-opus"}`)
	check(t, rec, http.StatusAccepted, `{"task_id":7,"command":"start",`+
		`"delivery_key":"command/task/2077/k-1","duplicate":false}`+"\n")
	if len(f.accepted) != 1 {
		t.Fatalf("%d deliveries stored, want 1", len(f.accepted))
	}
	d := f.accepted[0]
	if d.Source != event.SourceCommand || d.Kind != event.CommandTask || d.DeliveryKey != "command/task/2077/k-1" ||
		d.RequestKey != d.DeliveryKey || d.Scope != "" {
		t.Errorf("delivery %+v, want a command keyed command/task/2077/k-1 with no scope", d)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Body: d.Body})
	if err != nil {
		t.Fatalf("the stored body does not parse: %v", err)
	}
	want := event.Command{Key: "k-1", Task: testTaskKey, Name: event.CommandStart, Agent: "claude-opus"}
	if !reflect.DeepEqual(*ev.Command, want) || ev.DeliveryKey != d.DeliveryKey {
		t.Errorf("stored command %+v (%s), want %+v", *ev.Command, ev.DeliveryKey, want)
	}
}

func TestCommandRelationIsStored(t *testing.T) {
	f := &fakeTasks{}
	body := `{"command":"set-relation","relation":{"kind":"blocked_by","other_task":2075,"remove":true}}`
	if rec := postCommand(tasksAPI(t, f), commandsPath, "k-2", body); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d %s, want 202", rec.Code, rec.Body)
	}
	var stored event.Command
	if err := json.Unmarshal(f.accepted[0].Body, &stored); err != nil {
		t.Fatal(err)
	}
	if want := (event.CommandRelation{Kind: event.RelationBlockedBy, Other: 2075, Remove: true}); stored.Relation == nil || *stored.Relation != want {
		t.Errorf("relation %+v, want %+v", stored.Relation, want)
	}
}

func TestCommandRetractCommentIsStored(t *testing.T) {
	f := &fakeTasks{}
	if rec := postCommand(tasksAPI(t, f), commandsPath, "k-3", `{"command":"retract","comment":9001}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d %s, want 202", rec.Code, rec.Body)
	}
	var stored event.Command
	if err := json.Unmarshal(f.accepted[0].Body, &stored); err != nil {
		t.Fatal(err)
	}
	if want := (event.Command{Key: "k-3", Task: testTaskKey, Name: event.CommandRetract, Comment: 9001}); !reflect.DeepEqual(stored, want) {
		t.Errorf("stored %+v, want %+v", stored, want)
	}
}

// TestCommandAskIsStored: an ask's text is stored with it, its longest
// text fully escaped fits the body cap.
func TestCommandAskIsStored(t *testing.T) {
	for name, text := range map[string]string{"plain": "why **this**?",
		"longest escaped": strings.Repeat("\x01", event.MaxAskText)} {
		t.Run(name, func(t *testing.T) {
			f := &fakeTasks{}
			body, err := json.Marshal(map[string]string{"command": "ask", "text": text})
			if err != nil {
				t.Fatal(err)
			}
			if rec := postCommand(tasksAPI(t, f), commandsPath, "k-4", string(body)); rec.Code != http.StatusAccepted {
				t.Fatalf("status %d %s, want 202", rec.Code, rec.Body)
			}
			var stored event.Command
			if err := json.Unmarshal(f.accepted[0].Body, &stored); err != nil {
				t.Fatal(err)
			}
			if want := (event.Command{Key: "k-4", Task: testTaskKey, Name: event.CommandAsk, Text: text}); !reflect.DeepEqual(stored, want) {
				t.Errorf("stored %+v, want %+v", stored, want)
			}
		})
	}
}

// TestCommandDoIsStored: a do, the owner's message to the task's agent,
// is stored with its text like an ask.
func TestCommandDoIsStored(t *testing.T) {
	f := &fakeTasks{}
	if rec := postCommand(tasksAPI(t, f), commandsPath, "k-5", `{"command":"do","text":"wrap the call"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d %s, want 202", rec.Code, rec.Body)
	}
	var stored event.Command
	if err := json.Unmarshal(f.accepted[0].Body, &stored); err != nil {
		t.Fatal(err)
	}
	if want := (event.Command{Key: "k-5", Task: testTaskKey, Name: event.CommandDo, Text: "wrap the call"}); !reflect.DeepEqual(stored, want) {
		t.Errorf("stored %+v, want %+v", stored, want)
	}
}

func TestCommandRetractMessageIsStored(t *testing.T) {
	f := &fakeTasks{}
	if rec := postCommand(tasksAPI(t, f), commandsPath, "k-6", `{"command":"retract","message":12}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d %s, want 202", rec.Code, rec.Body)
	}
	var stored event.Command
	if err := json.Unmarshal(f.accepted[0].Body, &stored); err != nil {
		t.Fatal(err)
	}
	if want := (event.Command{Key: "k-6", Task: testTaskKey, Name: event.CommandRetract, Message: 12}); !reflect.DeepEqual(stored, want) {
		t.Errorf("stored %+v, want %+v", stored, want)
	}
}

func TestCommandKeyRepeatedIsADuplicate(t *testing.T) {
	f := &fakeTasks{}
	api := tasksAPI(t, f)
	postCommand(api, commandsPath, "k-1", `{"command":"cancel"}`)
	rec := postCommand(api, commandsPath, "k-1", `{"command":"close"}`)
	check(t, rec, http.StatusAccepted, `{"task_id":7,`+
		`"delivery_key":"command/task/2077/k-1","duplicate":true}`+"\n")
	if len(f.accepted) != 1 || !strings.Contains(string(f.accepted[0].Body), `"cancel"`) {
		t.Errorf("stored %d deliveries, want only the first command", len(f.accepted))
	}
}

func TestCommandRefusals(t *testing.T) {
	cases := []struct {
		name, path, key, body string
		status                int
		err                   string
	}{
		{"no key", commandsPath, "", `{"command":"start"}`, http.StatusBadRequest, ErrNoIdempotencyKey},
		{"bad key", commandsPath, "a b", `{"command":"start"}`, http.StatusBadRequest,
			"idempotency key must be 1 to 128 characters of A-Z a-z 0-9 . _ : ~ -"},
		{"unknown command", commandsPath, "k", `{"command":"reboot"}`, http.StatusBadRequest, `unknown command \"reboot\"`},
		{"comment off retract", commandsPath, "k", `{"command":"cancel","comment":9001}`, http.StatusBadRequest,
			"only retract takes a comment"},
		{"ask without text", commandsPath, "k", `{"command":"ask"}`, http.StatusBadRequest, "text is required"},
		{"do without text", commandsPath, "k", `{"command":"do"}`, http.StatusBadRequest, "text is required"},
		{"message off retract", commandsPath, "k", `{"command":"cancel","message":12}`, http.StatusBadRequest,
			"only retract takes a message"},
		{"retract of a comment and a message", commandsPath, "k", `{"command":"retract","comment":9001,"message":12}`,
			http.StatusBadRequest, "retract takes a comment or a message, not both"},
		{"text off ask", commandsPath, "k", `{"command":"close","text":"x"}`, http.StatusBadRequest,
			"only ask, do, comment, create-subtask and set-flag take a text, a subtask or a flag"},
		{"agent comment with text", commandsPath, "k", `{"command":"comment","text":"x"}`, http.StatusBadRequest, ErrAgentCommand},
		{"agent comment", commandsPath, "k", `{"command":"comment"}`, http.StatusBadRequest, ErrAgentCommand},
		{"agent subtask", commandsPath, "k", `{"command":"create-subtask"}`, http.StatusBadRequest, ErrAgentCommand},
		{"agent flag", commandsPath, "k", `{"command":"set-flag"}`, http.StatusBadRequest, ErrAgentCommand},
		{"web-only set-mode", commandsPath, "k", `{"command":"set-mode"}`, http.StatusBadRequest, ErrWebOnlyCommand},
		{"create-task on a task", commandsPath, "k", `{"command":"create-task"}`, http.StatusBadRequest,
			"create-task names a project, not a task"},
		{"agent key", commandsPath, "mcp-set_relation-r1", `{"command":"close"}`, http.StatusBadRequest,
			"idempotency keys starting with mcp- are reserved for agents' commands"},
		{"gordon's key", commandsPath, "gordon-push-task", `{"command":"start"}`, http.StatusBadRequest,
			"idempotency keys starting with gordon- are reserved for Gordon's own commands"},
		{"web app's key", commandsPath, "web-k", `{"command":"close"}`, http.StatusBadRequest,
			"idempotency keys starting with web- are reserved for the web app's commands"},
		{"chain field", commandsPath, "k", `{"command":"start","chain":9}`, http.StatusBadRequest,
			`invalid body: json: unknown field \"chain\"`},
		{"agent off start", commandsPath, "k", `{"command":"close","agent":"claude-opus"}`, http.StatusBadRequest, "only start and set-agent take an agent"},
		{"bad agent", commandsPath, "k", `{"command":"start","agent":"claude opus"}`, http.StatusBadRequest,
			"agent must be 1 to 64 characters of A-Z a-z 0-9 . _ -"},
		{"unknown field", commandsPath, "k", `{"command":"start","force":true}`, http.StatusBadRequest,
			`invalid body: json: unknown field \"force\"`},
		{"too large", commandsPath, "k", `{"command":"start","agent":"` + strings.Repeat("a", maxCommandBody) + `"}`,
			http.StatusRequestEntityTooLarge, ErrBodyTooLarge},
		{"bad task id", "/v2/tasks/x/commands", "k", `{"command":"start"}`, http.StatusBadRequest, ErrBadTaskID},
		{"no such task", "/v2/tasks/8/commands", "k", `{"command":"start"}`, http.StatusNotFound, ErrNoTask},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeTasks{}
			check(t, postCommand(tasksAPI(t, f), c.path, c.key, c.body), c.status, `{"error":"`+c.err+`"}`+"\n")
			if len(f.accepted) != 0 {
				t.Errorf("a refused command was stored: %+v", f.accepted)
			}
		})
	}
}

func TestCommandDatabaseFailures(t *testing.T) {
	for name, f := range map[string]*fakeTasks{"read": {readErr: errors.New("down")}, "insert": {acceptErr: errors.New("down")}} {
		t.Run(name, func(t *testing.T) {
			check(t, postCommand(tasksAPI(t, f), commandsPath, "k", `{"command":"start"}`),
				http.StatusServiceUnavailable, `{"error":"database unavailable"}`+"\n")
		})
	}
}

func TestTaskRoutesIdentity(t *testing.T) {
	f := &fakeTasks{}
	api := tasksAPI(t, f)
	for _, r := range []struct{ method, path string }{{http.MethodGet, "/v2/tasks/7"}, {http.MethodPost, commandsPath}} {
		check(t, send(api.Handler(), r.method, r.path, "", `{"command":"start"}`),
			http.StatusUnauthorized, `{"error":"`+ErrNoIdentity+`"}`+"\n")
		check(t, send(api.Handler(), r.method, r.path, "mallory", `{"command":"start"}`),
			http.StatusForbidden, `{"error":"`+ErrForbidden+`"}`+"\n")
	}
	if len(f.accepted) != 0 {
		t.Errorf("a refused command was stored: %+v", f.accepted)
	}
}

func TestTaskRoutesNotConfigured(t *testing.T) {
	api := New(&fakeSchema{}, testBuild).WithOwner(testOwner)
	check(t, send(api.Handler(), http.MethodGet, "/v2/tasks/7", testOwner, ""),
		http.StatusServiceUnavailable, `{"error":"task API not configured"}`+"\n")
	check(t, postCommand(api, commandsPath, "k", `{"command":"start"}`),
		http.StatusServiceUnavailable, `{"error":"task API not configured"}`+"\n")
}

func TestTaskRoutesMethods(t *testing.T) {
	api := tasksAPI(t, &fakeTasks{})
	cases := []struct{ method, path, allow string }{
		{http.MethodPost, "/v2/tasks/7", "GET, HEAD"},
		{http.MethodGet, commandsPath, "POST"},
	}
	for _, c := range cases {
		rec := send(api.Handler(), c.method, c.path, testOwner, "")
		check(t, rec, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`+"\n")
		if got := rec.Header().Get("Allow"); got != c.allow {
			t.Errorf("%s %s Allow %q, want %q", c.method, c.path, got, c.allow)
		}
	}
}

func TestTaskRoutesBusy(t *testing.T) {
	api := tasksAPI(t, &fakeTasks{})
	for range maxTaskRequests {
		api.taskSlots <- struct{}{}
	}
	check(t, postCommand(api, commandsPath, "k", `{"command":"start"}`),
		http.StatusServiceUnavailable, `{"error":"busy"}`+"\n")
}
