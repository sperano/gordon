package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// chainKey is the MCP key of the request relations' world: 32 bytes.
var chainKey = []byte("request-relations-test-key-32byt")

// chainWorld is the held world with an MCP server on its store, whose
// token is the held task's: its create_task calls are stored, decided
// and made as in the worker.
type chainWorld struct {
	*heldWorld
	server *mcp.Server
	token  string
}

func newChainWorld(t *testing.T) *chainWorld {
	t.Helper()
	w := newHeldWorld(t)
	routing := w.proc.State.Config
	refs := make([]ProjectRef, len(routing.Projects))
	names := make([]string, len(routing.Projects))
	for i, p := range routing.Projects {
		refs[i], names[i] = ProjectRef{Name: p.Name, ID: p.ID}, p.Name
	}
	w.out.Executors[action.CreateTask] = &Executor{Policy: routing.Policy, Agents: []string{"claude-opus"},
		Runs: w.store, Lock: w.store, Thread: w.thread(routing), Namespace: route.KelosNamespace,
		Gordon: w.store, Tasks: w.store, Starts: w.store, Projects: refs, Requests: w.store}
	k, err := mcp.NewKeyring(chainKey)
	if err != nil {
		t.Fatal(err)
	}
	reads := mcp.Reads{Store: w.store, Commands: w.store, Requests: w.store, ProjectNames: names,
		Projects: func(name string) bool { _, ok := routing.ProjectNamed(name); return ok }}
	server := mcp.New(k, reads, "test", func(string, string) {}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return &chainWorld{heldWorld: w, server: server, token: k.Mint(heldID)}
}

// chainCall is a create_task call's decoded answer: its structured
// answer, or its error's text.
type chainCall struct {
	Created mcp.CreatedTask
	Error   string
}

// createTask calls create_task with args on the held task's token.
func (w *chainWorld) createTask(t *testing.T, args string) chainCall {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_task","arguments":` + args + `}}`
	req := httptest.NewRequest(http.MethodPost, mcp.Path, bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+w.token)
	rec := httptest.NewRecorder()
	w.server.Handler().ServeHTTP(rec, req)
	var a struct {
		Result struct {
			Content           []struct{ Text string } `json:"content"`
			StructuredContent json.RawMessage         `json:"structuredContent"`
			IsError           bool                    `json:"isError"`
		} `json:"result"`
		Error *struct{ Message string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatalf("create_task %s: %v: %s", args, err, rec.Body)
	}
	switch {
	case a.Error != nil:
		return chainCall{Error: a.Error.Message}
	case a.Result.IsError:
		return chainCall{Error: a.Result.Content[0].Text}
	}
	var c chainCall
	if err := json.Unmarshal(a.Result.StructuredContent, &c.Created); err != nil {
		t.Fatal(err)
	}
	return c
}

// decide decides every stored command and makes its actions.
func (w *chainWorld) decide(t *testing.T) {
	t.Helper()
	if _, err := w.proc.Tick(ctx, ctx); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
}

// settle makes the deferred create-tasks due again until none is
// pending: each retry creates the tasks whose blockers now exist, and
// defers those whose blockers were created in the same drain.
func (w *chainWorld) settle(t *testing.T) {
	t.Helper()
	for range maxDrainTicks {
		var n int
		storetest.QueryRow(t, w.dbURL, `SELECT count(*) FROM actions WHERE kind = 'create-task' AND state = 'pending'`,
			nil, &n)
		if n == 0 {
			return
		}
		w.retry(t)
	}
	t.Fatal("create-tasks still pending after the retries")
}

// taskTitled is the Gordon id of the task titled title, 0 for none.
func (w *chainWorld) taskTitled(t *testing.T, title string) int64 {
	t.Helper()
	var n int
	storetest.QueryRow(t, w.dbURL, `SELECT count(*) FROM tasks WHERE title = $1`, []any{title}, &n)
	if n == 0 {
		return 0
	}
	var id int64
	storetest.QueryRow(t, w.dbURL, `SELECT id FROM tasks WHERE title = $1`, []any{title}, &id)
	return id
}

// blockers are the tasks task id is stored blocked by, as "<blocker>".
func (w *chainWorld) blockers(t *testing.T, id int64) []int64 {
	t.Helper()
	var ids []int64
	storetest.QueryRow(t, w.dbURL, `SELECT coalesce(array_agg(other_id ORDER BY other_id), '{}')
		FROM task_relations WHERE task_id = $1 AND kind = 'blocked_by'`, []any{id}, &ids)
	return ids
}

// chainArgs is a create_task of title under request id request,
// blocked by the earlier create_task after ("": none).
func chainArgs(title, request, after string) string {
	args := `{"title":"` + title + `","agent":"claude-opus","request_id":"` + request + `"`
	if after != "" {
		args += `,"blocked_by":["` + after + `"]`
	}
	return args + "}"
}

// TestCreateTaskChainInOneTurn: three create_task calls in one turn,
// each blocked by the previous one's request_id before any is decided,
// end up linked A ← B ← C; replaying the last call under its request_id
// answers a duplicate and files nothing more.
func TestCreateTaskChainInOneTurn(t *testing.T) {
	w := newChainWorld(t)
	for _, c := range [][3]string{{"Chain A", "a", ""}, {"Chain B", "b", "a"}, {"Chain C", "c", "b"}} {
		got := w.createTask(t, chainArgs(c[0], c[1], c[2]))
		if got.Error != "" || got.Created.RequestID != c[1] || got.Created.Duplicate || got.Created.Warning != "" {
			t.Fatalf("%s: %+v", c[0], got)
		}
	}
	w.decide(t)
	w.settle(t) // a create-task run before its blocker's is deferred, not failed
	a, b, c := w.taskTitled(t, "Chain A"), w.taskTitled(t, "Chain B"), w.taskTitled(t, "Chain C")
	if a == 0 || b == 0 || c == 0 {
		t.Fatalf("tasks %d %d %d, want all three created", a, b, c)
	}
	if got := w.blockers(t, a); len(got) != 0 {
		t.Errorf("A blocked by %v, want none", got)
	}
	if got := w.blockers(t, b); !reflect.DeepEqual(got, []int64{a}) {
		t.Errorf("B blocked by %v, want [%d]", got, a)
	}
	if got := w.blockers(t, c); !reflect.DeepEqual(got, []int64{b}) {
		t.Errorf("C blocked by %v, want [%d]", got, b)
	}
	replay := w.createTask(t, chainArgs("Chain C", "c", "b"))
	if replay.Error != "" || !replay.Created.Duplicate || replay.Created.RequestID != "c" {
		t.Fatalf("replay %+v, want the first request's duplicate", replay)
	}
	w.decide(t)
	var n int
	storetest.QueryRow(t, w.dbURL, `SELECT count(*) FROM tasks WHERE title = 'Chain C'`, nil, &n)
	if n != 1 {
		t.Errorf("%d tasks titled Chain C after the replay, want 1", n)
	}
}

// TestCreateTaskWaitsForItsBlockersCreation: a create-task whose
// blocker's create-task is not made yet is deferred, and created
// blocked by it once it is.
func TestCreateTaskWaitsForItsBlockersCreation(t *testing.T) {
	w := newChainWorld(t)
	if got := w.createTask(t, chainArgs("First", "first", "")); got.Error != "" {
		t.Fatal(got.Error)
	}
	if got := w.createTask(t, chainArgs("Second", "second", "first")); got.Error != "" {
		t.Fatal(got.Error)
	}
	// Decide both, hold the first's creation back, and run the second's.
	if _, err := w.proc.Tick(ctx, ctx); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, w.dbURL, `UPDATE actions SET next_attempt_at = now() + interval '1 hour'
		WHERE kind = 'create-task' AND value LIKE '%-first'`)
	w.drain(t)
	var state, lastError string
	var attempts int
	storetest.QueryRow(t, w.dbURL, `SELECT state, attempts, coalesce(last_error, '') FROM actions
		WHERE kind = 'create-task' AND value LIKE '%-second'`, nil, &state, &attempts, &lastError)
	if state != "pending" || attempts != 0 || w.taskTitled(t, "Second") != 0 {
		t.Fatalf("second: %s after %d attempts (%s), want pending, not attempted, no task", state, attempts, lastError)
	}
	if !strings.Contains(lastError, "waiting for an earlier create-task's task") {
		t.Errorf("second's last error %q, want the wait", lastError)
	}
	w.settle(t)
	first, second := w.taskTitled(t, "First"), w.taskTitled(t, "Second")
	if first == 0 || !reflect.DeepEqual(w.blockers(t, second), []int64{first}) {
		t.Fatalf("second %d blocked by %v, want [%d]", second, w.blockers(t, second), first)
	}
}

// TestCreateTaskWhoseBlockerIsRefusedFails: a create-task whose
// blocker's create-task Gordon refused fails for good, creating nothing;
// a later call naming the refused request_id is refused at once.
func TestCreateTaskWhoseBlockerIsRefusedFails(t *testing.T) {
	w := newChainWorld(t)
	bad := `{"title":"Nowhere","agent":"no-such-agent","request_id":"bad"}`
	if got := w.createTask(t, bad); got.Error != "" {
		t.Fatal(got.Error)
	}
	if got := w.createTask(t, chainArgs("After nowhere", "after", "bad")); got.Error != "" {
		t.Fatal(got.Error)
	}
	w.decide(t)
	w.settle(t)
	var state string
	storetest.QueryRow(t, w.dbURL, `SELECT state FROM actions WHERE kind = 'create-task' AND value LIKE '%-after'`,
		nil, &state)
	if state != "failed" || w.taskTitled(t, "After nowhere") != 0 {
		t.Fatalf("after: %s, task %d; want failed, no task", state, w.taskTitled(t, "After nowhere"))
	}
	got := w.createTask(t, chainArgs("Again", "again", "bad"))
	want := `create_task request_id "bad" made no task (refused unknown-agent): file it again, or leave it out`
	if got.Error != want {
		t.Errorf("naming the refused request: %+v, want %q", got, want)
	}
}

// TestCreateTaskRefusesUnlinkableDependencies: an unknown request_id,
// an unknown Gordon id and a task outside the token's reach (another
// project's, unrelated) are refused with exact errors, and nothing is
// stored.
func TestCreateTaskRefusesUnlinkableDependencies(t *testing.T) {
	w := newChainWorld(t)
	storetest.Task(t, w.dbURL, 9001, "vigie")
	cases := map[string]string{
		`{"title":"T","request_id":"x","blocked_by":["never-filed"]}`: `no create_task of yours has request_id "never-filed"`,
		`{"title":"T","request_id":"x","blocking":[987654]}`:          "task 987654 is neither in your task's project nor related to it",
		`{"title":"T","request_id":"x","blocked_by":[9001]}`:          "task 9001 is neither in your task's project nor related to it",
	}
	for args, want := range cases {
		if got := w.createTask(t, args); got.Error != want {
			t.Errorf("%s: %+v, want %q", args, got, want)
		}
	}
	var n int
	storetest.QueryRow(t, w.dbURL, `SELECT count(*) FROM inbox WHERE delivery_key LIKE '%mcp-create_task-%'`, nil, &n)
	if n != 0 {
		t.Errorf("%d create-tasks stored, want none", n)
	}
}

// blockerKey is the command key of the earlier create-task the unit
// tests' spec waits for, in project gordon (id 3).
const blockerKey = "mcp-create_task-7-a"

// fakeRequests is the inbox's command progress by delivery key; err
// fails every read.
type fakeRequests struct {
	rows map[string]store.CommandProgress
	err  error
}

func (f *fakeRequests) CommandProgress(_ context.Context, keys []string) (store.CommandProgress, bool, error) {
	if f.err != nil {
		return store.CommandProgress{}, false, f.err
	}
	for _, k := range keys {
		if p, ok := f.rows[k]; ok {
			p.DeliveryKey = k
			return p, true, nil
		}
	}
	return store.CommandProgress{}, false, nil
}

// waitingSpec is a task blocked by the task of the earlier create-task
// blockerKey in project id project.
func waitingSpec(project int64) route.NewTaskSpec {
	return route.NewTaskSpec{Title: "After A", Project: "gordon", Agent: "claude-opus", Mode: event.NewTaskDo,
		RequestRelations: []route.NewTaskRequestRelation{{Kind: "blocked", Project: project, Key: blockerKey}}}
}

// blockerProgress is the earlier create-task's progress as fakeRequests
// holds it.
func blockerProgress(p store.CommandProgress) *fakeRequests {
	return &fakeRequests{rows: map[string]store.CommandProgress{"command/project/gordon/" + blockerKey: p}}
}

// TestCreateTaskRelatesTheEarlierCreateTasksTask: once the earlier
// create-task's task exists, the task is created blocked by it, and is
// recovered as applied only while both tasks exist and the edge does.
func TestCreateTaskRelatesTheEarlierCreateTasksTask(t *testing.T) {
	_, ex, g, _ := typedWorld(t)
	blocker := g.add(gordonTask{createKey: "task:3/" + blockerKey, row: store.TaskRow{Project: "gordon", Title: "A"}})
	a := specAction(t, waitingSpec(3))
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v; want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	var created int64
	for _, id := range g.ids() {
		if id != blocker {
			created = id
		}
	}
	gt, _, _ := g.GordonTaskByID(ctx, created)
	if len(gt.Relations) != 1 || gt.Relations[0].Kind != store.RelatedBlockedBy || gt.Relations[0].ID != blocker {
		t.Fatalf("relations %+v, want blocked by %d", gt.Relations, blocker)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v; want applied", applied, err)
	}
	edges := g.edges
	g.edges = nil
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover without the blocked_by edge = %v, %v; want not applied", applied, err)
	}
	g.edges = edges
	g.tasks[blocker].createKey = "task:3/another"
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover without the blocker's task = %v, %v; want not applied", applied, err)
	}
}

// TestCreateTaskWaitsOrFailsOnItsEarlierCreateTask: while the earlier
// create-task has made no task, the task is not created: deferred while
// that command is undecided or applying, failed for good when it made
// none or cannot be read as one, and retried on a failed read of the
// inbox or of Gordon.
func TestCreateTaskWaitsOrFailsOnItsEarlierCreateTask(t *testing.T) {
	decided := func(note string, open, failed int) store.CommandProgress {
		return store.CommandProgress{CommandStatus: store.CommandStatus{State: store.InboxDone, Note: note},
			OpenActions: open, FailedActions: failed}
	}
	gordonDown := errors.New("gordon down")
	cases := []struct {
		name      string
		project   int64
		requests  CommandRequests
		deferred  bool
		permanent string
		// gordonFail fails every Gordon read, the error Execute returns.
		gordonFail error
	}{
		{"undecided", 3, blockerProgress(store.CommandProgress{CommandStatus: store.CommandStatus{State: store.InboxPending}}), true, "", nil},
		{"applying", 3, blockerProgress(decided("", 1, 0)), true, "", nil},
		{"refused", 3, blockerProgress(decided("refused unknown-agent", 0, 0)), false, "create-task gordon/" + blockerKey + " made no task", nil},
		{"action failed", 3, blockerProgress(decided("", 0, 1)), false, "create-task gordon/" + blockerKey + " made no task", nil},
		{"inbox failed", 3, blockerProgress(store.CommandProgress{CommandStatus: store.CommandStatus{State: store.InboxFailed}}), false,
			"create-task gordon/" + blockerKey + " made no task", nil},
		{"done without a task", 3, blockerProgress(decided("", 0, 0)), false, "an earlier create-task this one relates to made no task", nil},
		{"not stored", 3, &fakeRequests{}, false, "create-task gordon/" + blockerKey + " is not stored", nil},
		{"no reader", 3, nil, false, errNoRequests.Error(), nil},
		{"unconfigured project", 99, &fakeRequests{}, false, "create-task " + blockerKey + ": project 99 is not configured", nil},
		{"unchanged", 3, blockerProgress(decided("unchanged already-done", 0, 0)), false,
			"create-task gordon/" + blockerKey + " made no task", nil},
		{"failed read", 3, &fakeRequests{err: errors.New("db down")}, false, "", nil},
		{"failed Gordon read", 3, blockerProgress(decided("", 1, 0)), false, "", gordonDown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, ex, g, _ := typedWorld(t)
			ex.Requests, g.fail = c.requests, c.gordonFail
			err := ex.Execute(ctx, specAction(t, waitingSpec(c.project)))
			if len(g.ids()) != 0 {
				t.Fatalf("created %v, want nothing", g.ids())
			}
			d, deferred := outcome.AsDeferral(err)
			switch {
			case c.deferred && (!deferred || d.Limit != LimitFiledBlocker || !errors.Is(err, errRequestWaits)):
				t.Fatalf("err %v, want a %s deferral", err, LimitFiledBlocker)
			case c.permanent != "" && (!outcome.IsPermanent(err) || !strings.HasSuffix(err.Error(), c.permanent)):
				t.Fatalf("err %v, want permanent %q", err, c.permanent)
			case !c.deferred && c.permanent == "" && (err == nil || deferred || outcome.IsPermanent(err)):
				t.Fatalf("err %v, want a retried error", err)
			case c.gordonFail != nil && !errors.Is(err, c.gordonFail):
				t.Fatalf("err %v, want %v", err, c.gordonFail)
			}
		})
	}
}
