package store_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestSyntheticRefusesIDsTheRouterRefuses: a task id that is not
// positive fails building its delivery instead of panicking the worker;
// a valid one is a task update of the task source.
func TestSyntheticRefusesIDsTheRouterRefuses(t *testing.T) {
	syn := event.Synthetic{Reconcile: "request"}
	for _, id := range []int64{0, -3} {
		if _, err := store.TaskUpdate(id, 3, syn); !errors.Is(err, event.ErrMalformed) {
			t.Errorf("TaskUpdate(%d) = %v, want ErrMalformed", id, err)
		}
	}
	d, err := store.TaskUpdate(7, 3, syn)
	if err != nil || d.Source != event.SourceTask || d.Kind != event.TaskUpdated || d.RequestKey != "task/7" ||
		d.Scope != "task/project/3" || d.Headers[store.SyntheticHeader] != store.SyntheticReconcile {
		t.Fatalf("TaskUpdate(7) = %+v, %v", d, err)
	}
}

// TestStartCommand: Gordon's own start command is a synthetic command
// delivery keyed by its task and key; one Validate refuses is an error.
// StartKey is the reserved prefix and the first 128 bits of the SHA-256
// of its source (printf %s source | sha256sum).
func TestStartCommand(t *testing.T) {
	c := event.Command{Key: store.StartKey("vikunja/task.updated/40/abc"), Task: 41, Name: event.CommandStart,
		Agent: "claude-opus", Chain: 40}
	if c.Key != "gordon-e19e9bfef20f1840c8575f4d7a861e61" {
		t.Fatalf("StartKey = %q", c.Key)
	}
	d, err := store.StartCommand(c)
	if err != nil {
		t.Fatal(err)
	}
	want := "command/task/41/" + c.Key
	body := `{"key":"` + c.Key + `","task":41,"command":"start","agent":"claude-opus","chain":40}`
	if d.Source != event.SourceCommand || d.DeliveryKey != want || d.RequestKey != want || d.Kind != event.CommandTask ||
		d.Headers[store.SyntheticHeader] != store.SyntheticStart || len(d.Headers) != 1 || string(d.Body) != body {
		t.Fatalf("StartCommand = %+v", d)
	}
	c.Task = 0
	if _, err := store.StartCommand(c); !errors.Is(err, event.ErrMalformed) {
		t.Fatalf("StartCommand of task 0 = %v, want ErrMalformed", err)
	}
}

// TestCompleteSkipsARequeueOfAnInvalidTask: one bad relation id does not
// fail the decision or drop the other requeues.
func TestCompleteSkipsARequeueOfAnInvalidTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	accept(t, s, "k1")
	dec := route.Decision{Outcome: route.Ignore, DeliveryKey: "k1",
		Requeue: []route.Requeue{{TaskID: 0, ProjectID: 3, Depth: 1}, {TaskID: 8, ProjectID: 3, Depth: 1}}}
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
		t.Fatal(err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE request_key = 'task/8'`); got != 1 {
		t.Fatalf("%d requeues of task 8, want 1", got)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE headers ? 'X-Gordon-Synthetic'`); got != 1 {
		t.Fatalf("%d requeues queued, want 1", got)
	}
}

// TestEnqueueCountsNothingOnFailure: a failed insert rolls the whole
// batch back, so the count of stored deliveries is zero.
func TestEnqueueCountsNothingOnFailure(t *testing.T) {
	s, dbURL := storetest.Open(t)
	good, err := store.TaskUpdate(7, 3, event.Synthetic{Reconcile: "x"})
	if err != nil {
		t.Fatal(err)
	}
	bad := good
	bad.DeliveryKey = "bad\x00key" // Postgres text refuses NUL
	n, err := s.Enqueue(ctx, []store.Delivery{good, bad})
	if err == nil || n != 0 {
		t.Fatalf("Enqueue = %d, %v; want 0 and an error", n, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key <> ALL($1)`,
		[]string{store.ImageBuildInbox, store.GlobalSessionInbox, store.WebPushInbox}); got != 0 {
		t.Fatalf("%d rows stored after a failed Enqueue", got)
	}
}

// TestCompleteQueuesAReReview: a decision's re-review becomes one
// synthetic pull_request synchronize of the pull request at its head,
// keyed by its GUID; one the parser would refuse is skipped.
func TestCompleteQueuesAReReview(t *testing.T) {
	s, dbURL := storetest.Open(t)
	accept(t, s, "k1")
	pr := event.PullRequest{Repository: "sperano/sillage", Number: 12, State: "open", HeadRef: "kelos/vikunja-5",
		HeadSHA: "0123456789abcdef0123456789abcdef01234567", Author: "sperano"}
	dec := route.Decision{Outcome: route.Act, DeliveryKey: "k1", Reviews: []route.ReviewRequest{
		{PullRequest: event.PullRequest{Number: 3}, GUID: "gordon-command/bad"},
		{PullRequest: pr, GUID: "gordon-command/command/task/5/k"}}}
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
		t.Fatal(err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE headers ? 'X-Gordon-Synthetic'`); got != 1 {
		t.Fatalf("%d synthetic deliveries, want only the valid re-review", got)
	}
	it := claimOne(t, s, "w")
	if it.DeliveryKey != "github/delivery/gordon-command/command/task/5/k" || it.Kind != event.GitHubPullRequest ||
		it.Scope != "github/sperano/sillage" {
		t.Fatalf("queued %s %s %s, want the re-review's pull_request", it.DeliveryKey, it.Kind, it.Scope)
	}
	ev, err := event.Parse(it.Delivery())
	if err != nil {
		t.Fatal(err)
	}
	got := ev.GitHub.PullRequest
	if ev.Action != event.ActionSynchronize || !ev.GitHub.Synthetic || got.Number != pr.Number || got.HeadSHA != pr.HeadSHA {
		t.Fatalf("queued %s of %+v (synthetic %v), want a synchronize of #12 at its head", ev.Action, got, ev.GitHub.Synthetic)
	}
}

// TestCompleteQueuesChainStarts: a family's start commands are queued in
// the decision's transaction as Gordon's own commands, keyed by the
// deciding delivery, which the worker role may insert and the router
// parses back; one Validate refuses is skipped; the decision is recorded
// executed though it has no run or action; the same start enqueued again
// is not stored again.
func TestCompleteQueuesChainStarts(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := accept(t, s, "k1")
	dec := route.Decision{Outcome: route.Act, DeliveryKey: "k1", Families: []route.FamilyDecision{
		{Outcome: route.Act, Starts: []route.Start{{TaskID: 0, Chain: 40}, {TaskID: 41, Agent: "claude-opus", Chain: 40}}}}}
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
		t.Fatal(err)
	}
	key := "command/task/41/" + store.StartKey("k1")
	if queued, err := s.Queued(ctx, key); err != nil || !queued {
		t.Fatalf("Queued(%s) = %v, %v, want the start", key, queued, err)
	}
	if queued, err := s.Queued(ctx, "command/task/0/"+store.StartKey("k1")); err != nil || queued {
		t.Fatalf("the invalid start queued: %v, %v", queued, err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE source = 'command'`); got != 1 {
		t.Fatalf("%d commands queued, want only the valid start", got)
	}
	var executed bool
	storetest.QueryRow(t, dbURL, `SELECT executed FROM decisions WHERE inbox_id = $1`, []any{id}, &executed)
	if !executed {
		t.Fatal("decision recorded not executed, want executed: it queued a start")
	}
	it := claimOne(t, s, "w")
	ev, err := event.Parse(it.Delivery())
	if err != nil {
		t.Fatal(err)
	}
	if c := ev.Command; it.DeliveryKey != key || c.Name != event.CommandStart || c.Task != 41 || c.Agent != "claude-opus" || c.Chain != 40 {
		t.Fatalf("queued %s %+v, want the chain step", it.DeliveryKey, c)
	}
	d, err := store.StartCommand(event.Command{Key: store.StartKey("k1"), Task: 41, Name: event.CommandStart, Agent: "claude-opus", Chain: 40})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.Enqueue(ctx, []store.Delivery{d}); err != nil || n != 0 {
		t.Fatalf("Enqueue of the same start = %d, %v, want 0 stored", n, err)
	}
}

// TestNewTaskCommand: a created task's first message is a synthetic
// command delivery keyed by its task; one Validate refuses is an error.
func TestNewTaskCommand(t *testing.T) {
	d, err := store.NewTaskCommand(event.Command{Key: "gordon-new-task", Task: 41, Name: event.CommandAsk, Text: "why?"}, true)
	if err != nil {
		t.Fatal(err)
	}
	const key = "command/task/41/gordon-new-task"
	if d.Source != event.SourceCommand || d.DeliveryKey != key || d.RequestKey != key || d.Kind != event.CommandTask ||
		d.Headers[store.SyntheticHeader] != store.SyntheticNewTaskTitleOnly || len(d.Headers) != 1 ||
		string(d.Body) != `{"key":"gordon-new-task","task":41,"command":"ask","text":"why?"}` {
		t.Fatalf("NewTaskCommand = %+v", d)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
	if err != nil || ev.Synthetic != store.SyntheticNewTaskTitleOnly {
		t.Fatalf("parsed synthetic kind = %q, %v", ev.Synthetic, err)
	}
	if _, err := store.NewTaskCommand(event.Command{Key: "gordon-new-task", Task: 41, Name: event.CommandAsk}, false); err == nil {
		t.Fatal("NewTaskCommand of an ask without a text: no error")
	}
}
