package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

type lister struct {
	open, done  []upstream.ListedTask
	comments    map[int64][]event.TaskComment
	commentErrs map[int64]error
	filters     []string
}

func (l *lister) Tasks(_ context.Context, filter string, _ bool) ([]upstream.ListedTask, error) {
	l.filters = append(l.filters, filter)
	if strings.HasPrefix(filter, "done = true") {
		return l.done, nil
	}
	return l.open, nil
}

func (l *lister) TaskComments(_ context.Context, id int64) ([]event.TaskComment, error) {
	return l.comments[id], l.commentErrs[id]
}

func (l *lister) LabelID(_ context.Context, title string) (int64, bool, error) {
	id, ok := map[string]int64{"in progress": 1, queuedLabel: queuedLabelID}[title]
	return id, ok, nil
}

// inbox is an in-memory Inbox that, like the store, keeps each key once.
type inbox struct {
	keys    map[string]store.Delivery
	known   []string
	handled []string
}

func (i *inbox) Enqueue(_ context.Context, ds []store.Delivery) (int, error) {
	n := 0
	for _, d := range ds {
		if _, ok := i.keys[d.DeliveryKey]; !ok {
			i.keys[d.DeliveryKey], n = d, n+1
		}
	}
	return n, nil
}

func set(keys, of []string) map[string]bool {
	out := map[string]bool{}
	for _, k := range keys {
		out[k] = slices.Contains(of, k)
	}
	return out
}

func (i *inbox) KnownDeliveries(_ context.Context, keys []string) (map[string]bool, error) {
	return set(keys, i.known), nil
}

func (i *inbox) HandledRequests(_ context.Context, keys []string) (map[string]bool, error) {
	return set(keys, i.handled), nil
}

var now = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func reconciler(l *lister, in *inbox) *Reconciler {
	return &Reconciler{Tasks: l, Inbox: in, Config: profile.Defaults(), Lookback: DefaultLookback,
		After: DefaultRedispatchAge, Now: func() time.Time { return now }, Metrics: metrics.New(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func request(id int64, author string, age time.Duration) event.TaskComment {
	return event.TaskComment{ID: id, Author: author, Body: "<p>/gordon go</p>", Created: now.Add(-age)}
}

func queuedTasks(in *inbox) []string {
	var out []string
	for _, d := range in.keys {
		var body struct {
			Event string `json:"event_name"`
			Data  struct {
				Task    struct{ ID int64 }
				Comment *struct{ ID int64 }
			}
		}
		json.Unmarshal(d.Body, &body) //nolint:errcheck // built by store
		if body.Data.Comment != nil {
			out = append(out, "comment/"+itoa(body.Data.Comment.ID))
		} else {
			out = append(out, "task/"+itoa(body.Data.Task.ID))
		}
	}
	slices.Sort(out)
	return out
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestReconcileQueuesCandidatesOnce(t *testing.T) {
	agent := upstream.ListedTask{Task: event.Task{ID: 1, ProjectID: 3, Assignees: []string{"claude-opus"}}}
	human := upstream.ListedTask{Task: event.Task{ID: 2, ProjectID: 3, Assignees: []string{"eric"}}}
	chain := upstream.ListedTask{Task: event.Task{ID: 3, ProjectID: 3, Labels: []string{"chain"}}}
	doneLabelled := upstream.ListedTask{Task: event.Task{ID: 4, ProjectID: 3, Done: true, Labels: []string{"in progress"}}}
	l := &lister{open: []upstream.ListedTask{agent, human, chain}, done: []upstream.ListedTask{doneLabelled}}
	in := &inbox{keys: map[string]store.Delivery{}}
	r := reconciler(l, in)
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := queuedTasks(in); !slices.Equal(got, []string{"task/1", "task/3", "task/4"}) {
		t.Fatalf("queued %v, want the agent, chain and done-labelled tasks", got)
	}
	if !slices.Contains(l.filters, "done = true && labels in 1 && project in "+r.projectIDs()) {
		t.Errorf("filters %q lack the done sweep", l.filters)
	}
	n, err := r.pass(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("an unchanged second pass queued %d (%v)", n, err)
	}
	l.open[0].Task.Relations.BlockedBy = []event.Related{{ID: 9, Done: true}}
	if n, _ := r.pass(context.Background()); n != 1 {
		t.Fatalf("a blocker done since queued %d, want the task again", n)
	}
	for _, d := range in.keys {
		if d.Headers[store.SyntheticHeader] != store.SyntheticReconcile {
			t.Errorf("synthetic header %q", d.Headers[store.SyntheticHeader])
		}
	}
}

func TestReconcileRecoversLostRequests(t *testing.T) {
	cancelled := request(14, "eric", time.Hour)
	cancelled.Reactions = map[string][]string{"👎": {"eric"}}
	task := upstream.ListedTask{Task: event.Task{ID: 1, ProjectID: 3, Assignees: []string{"eric"}},
		Comments: []event.TaskComment{
			request(10, "eric", time.Hour),    // lost: recovered
			request(11, "eric", time.Minute),  // the webhook may be on its way
			request(12, "eric", 13*time.Hour), // out of the window
			request(13, "mallory", time.Hour), // not the owner
			cancelled,                         // withdrawn
			request(15, "eric", time.Hour),    // its webhook arrived
			request(16, "eric", time.Hour),    // handled
			{ID: 17, Author: "eric", Body: "<p>thanks</p>", Created: now.Add(-time.Hour)}, // no request
		}}
	cut := upstream.ListedTask{Task: event.Task{ID: 2, ProjectID: 3}, CommentCount: 60}
	l := &lister{open: []upstream.ListedTask{task, cut},
		comments: map[int64][]event.TaskComment{2: {request(20, "eric", time.Hour)}}}
	in := &inbox{keys: map[string]store.Delivery{}, known: []string{"vikunja/comment/15"}, handled: []string{"vikunja/comment/16"}}
	if err := reconciler(l, in).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := queuedTasks(in); !slices.Equal(got, []string{"comment/10", "comment/20"}) {
		t.Fatalf("recovered %v, want comments 10 and 20", got)
	}
	for _, d := range in.keys {
		ev, err := event.ParseVikunja(d.Body)
		if err != nil || ev.Actor != "eric" || ev.RequestKey == "" || !strings.Contains(ev.DeliveryKey, "/redispatch/") {
			t.Errorf("recovered delivery %+v (%v): want the owner's request under a redispatch key", ev, err)
		}
	}
}

// TestReconcileRequeuesAChainWhenASubtaskChanges: a subtask's blocker
// getting done changes nothing on its chain parent, so the parent's state
// key covers its open subtasks.
func TestReconcileRequeuesAChainWhenASubtaskChanges(t *testing.T) {
	parent := upstream.ListedTask{Task: event.Task{ID: 3, ProjectID: 3, Labels: []string{"chain"},
		Relations: event.Relations{Subtasks: []event.Related{{ID: 5}}}}}
	sub := upstream.ListedTask{Task: event.Task{ID: 5, ProjectID: 3,
		Relations: event.Relations{BlockedBy: []event.Related{{ID: 9}}}}}
	l := &lister{open: []upstream.ListedTask{parent, sub}}
	r := reconciler(l, &inbox{keys: map[string]store.Delivery{}})
	if n, err := r.pass(context.Background()); err != nil || n != 1 {
		t.Fatalf("first pass queued %d (%v), want the chain parent", n, err)
	}
	l.open[1].Task.Relations.BlockedBy[0].Done = true
	if n, err := r.pass(context.Background()); err != nil || n != 1 {
		t.Fatalf("a subtask's blocker done since queued %d (%v), want the parent again", n, err)
	}
}

// TestReconcileIgnoresTheSubtasksOfANonChainParent: only a chain parent's
// state covers its subtasks; another candidate with an open subtask is
// not queued again when that subtask's blocker gets done.
func TestReconcileIgnoresTheSubtasksOfANonChainParent(t *testing.T) {
	parent := upstream.ListedTask{Task: event.Task{ID: 3, ProjectID: 3, Labels: []string{"in progress"},
		Relations: event.Relations{Subtasks: []event.Related{{ID: 5}}}}}
	sub := upstream.ListedTask{Task: event.Task{ID: 5, ProjectID: 3,
		Relations: event.Relations{BlockedBy: []event.Related{{ID: 9}}}}}
	l := &lister{open: []upstream.ListedTask{parent, sub}}
	r := reconciler(l, &inbox{keys: map[string]store.Delivery{}})
	if n, err := r.pass(context.Background()); err != nil || n != 1 {
		t.Fatalf("first pass queued %d (%v), want the in-progress parent", n, err)
	}
	l.open[1].Task.Relations.BlockedBy[0].Done = true
	if n, err := r.pass(context.Background()); err != nil || n != 0 {
		t.Fatalf("a non-chain parent's subtask changing queued %d (%v), want none", n, err)
	}
}

// TestReconcileSkipsOnlyATaskWhoseCommentsFail: one task's comment read
// failing still queues the rest of the pass.
func TestReconcileSkipsOnlyATaskWhoseCommentsFail(t *testing.T) {
	broken := upstream.ListedTask{Task: event.Task{ID: 1, ProjectID: 3, Assignees: []string{"claude-opus"}}, CommentCount: 60}
	cut := upstream.ListedTask{Task: event.Task{ID: 2, ProjectID: 3}, CommentCount: 60}
	l := &lister{open: []upstream.ListedTask{broken, cut},
		comments:    map[int64][]event.TaskComment{2: {request(20, "eric", time.Hour)}},
		commentErrs: map[int64]error{1: errors.New("vikunja: unavailable")}}
	in := &inbox{keys: map[string]store.Delivery{}}
	if err := reconciler(l, in).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := queuedTasks(in); !slices.Equal(got, []string{"comment/20", "task/1"}) {
		t.Fatalf("queued %v, want task 1's update and task 2's request", got)
	}
}

// heldTasks answers HeldTasks from a set, recording the asks.
type heldTasks struct {
	held map[int64]bool
	asks [][]int64
	err  error
}

func (h *heldTasks) HeldTasks(_ context.Context, ids []int64, families []run.Family) (map[int64]bool, error) {
	if !slices.Equal(families, run.TaskFamilies) {
		return nil, errors.New("asked for other families")
	}
	h.asks = append(h.asks, ids)
	return h.held, h.err
}

// TestReconcileRequeuesAQueuedTaskOnceNoRunIsHeld: a task carrying queued
// is a candidate, and its run's hold ending is a new state even though
// nothing on the task changed, so the router can take a stale label off.
func TestReconcileRequeuesAQueuedTaskOnceNoRunIsHeld(t *testing.T) {
	q := upstream.ListedTask{Task: event.Task{ID: 1, ProjectID: 3, Labels: []string{queuedLabel}}}
	plain := upstream.ListedTask{Task: event.Task{ID: 2, ProjectID: 3, Labels: []string{"in progress"}}}
	doneQueued := upstream.ListedTask{Task: event.Task{ID: 4, ProjectID: 3, Done: true, Labels: []string{queuedLabel}}}
	l := &lister{open: []upstream.ListedTask{q, plain}, done: []upstream.ListedTask{doneQueued}}
	in := &inbox{keys: map[string]store.Delivery{}}
	r := reconciler(l, in)
	r.Config.Policy.QueuedLabel = queuedLabel
	held := &heldTasks{held: map[int64]bool{1: true}}
	r.Held = held
	if n, err := r.pass(context.Background()); err != nil || n != 3 {
		t.Fatalf("first pass queued %d (%v), want the queued, in-progress and done queued tasks", n, err)
	}
	if !slices.Contains(l.filters, fmt.Sprintf("done = true && labels in %d && project in %s", queuedLabelID, r.projectIDs())) {
		t.Errorf("filters %q lack the queued done sweep", l.filters)
	}
	// Both done sweeps list task 4 here; it is asked for once. The
	// in-progress task carries no queued label.
	if len(held.asks) != 1 || !slices.Equal(held.asks[0], []int64{1, 4}) {
		t.Fatalf("held asked %v, want tasks 1 and 4 once", held.asks)
	}
	if n, _ := r.pass(context.Background()); n != 0 {
		t.Fatalf("an unchanged pass queued %d", n)
	}
	held.held = nil
	if n, _ := r.pass(context.Background()); n != 1 {
		t.Fatalf("the hold ending queued %d, want the queued task again", n)
	}
	held.err = errors.New("store down")
	if _, err := r.pass(context.Background()); err == nil || err.Error() != "held runs of queued tasks: store down" {
		t.Fatalf("a failed held read: %v", err)
	}
}

// TestReconcileWithoutQueuedLabelAsksNothing: no queued label configured,
// the held runs are never read and the label makes no candidate.
func TestReconcileWithoutQueuedLabelAsksNothing(t *testing.T) {
	q := upstream.ListedTask{Task: event.Task{ID: 1, ProjectID: 3, Labels: []string{queuedLabel}}}
	l := &lister{open: []upstream.ListedTask{q}}
	r := reconciler(l, &inbox{keys: map[string]store.Delivery{}})
	held := &heldTasks{}
	r.Held = held
	if n, err := r.pass(context.Background()); err != nil || n != 0 || len(held.asks) != 0 {
		t.Fatalf("queued %d (%v) with %d held asks, want nothing", n, err, len(held.asks))
	}
}

// TestReconcileQueuesAnUnassignedCardInDoing pins that an undone card in
// Doing is a candidate with no agent or label (its doing-unassigned
// notice), and that a done one in Doing or a human's card elsewhere is
// not.
func TestReconcileQueuesAnUnassignedCardInDoing(t *testing.T) {
	doing := upstream.ListedTask{Task: event.Task{ID: 5, ProjectID: 3, Assignees: []string{"eric"}, Buckets: []string{"Doing"}}}
	elsewhere := upstream.ListedTask{Task: event.Task{ID: 6, ProjectID: 3, Buckets: []string{"To-Do"}}}
	doneDoing := upstream.ListedTask{Task: event.Task{ID: 7, ProjectID: 3, Done: true, Buckets: []string{"Doing"}}}
	l := &lister{open: []upstream.ListedTask{doing, elsewhere, doneDoing}}
	in := &inbox{keys: map[string]store.Delivery{}}
	if err := reconciler(l, in).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := queuedTasks(in); !slices.Equal(got, []string{"task/5"}) {
		t.Fatalf("queued %v, want only the undone card in Doing", got)
	}
}

// TestReconcileRecoversLostImplicitRequests: with implicit requests on,
// an owner comment without the trigger on an agent-assigned task whose
// webhook was lost is queued, once; on a task an implicit request does
// not reach, or by another user, it is not.
func TestReconcileRecoversLostImplicitRequests(t *testing.T) {
	plain := func(id int64, author string) event.TaskComment {
		return event.TaskComment{ID: id, Author: author, Body: "<p>also the README</p>", Created: now.Add(-time.Hour)}
	}
	assigned := upstream.ListedTask{Task: event.Task{ID: 1, ProjectID: 3, Assignees: []string{"claude-opus"}},
		Comments: []event.TaskComment{plain(10, "eric"), plain(11, "mallory")}}
	human := upstream.ListedTask{Task: event.Task{ID: 2, ProjectID: 3, Assignees: []string{"eric"}},
		Comments: []event.TaskComment{plain(20, "eric")}}
	held := upstream.ListedTask{Task: event.Task{ID: 4, ProjectID: 3, Assignees: []string{"claude-opus"},
		Labels: []string{"no-agent"}}, Comments: []event.TaskComment{plain(40, "eric")}}
	l := &lister{open: []upstream.ListedTask{assigned, human, held}}
	in := &inbox{keys: map[string]store.Delivery{}}
	r := reconciler(l, in)
	r.Config.Policy.ImplicitRequests = true
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	var comments []string
	for _, q := range queuedTasks(in) {
		if strings.HasPrefix(q, "comment/") {
			comments = append(comments, q)
		}
	}
	if !slices.Equal(comments, []string{"comment/10"}) {
		t.Fatalf("recovered %v, want comment 10 alone", comments)
	}
	if n, err := r.pass(context.Background()); err != nil || n != 0 {
		t.Fatalf("a second pass queued %d (%v), want none", n, err)
	}
	r.Config.Policy.ImplicitRequests = false
	in.keys = map[string]store.Delivery{}
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, q := range queuedTasks(in) {
		if strings.HasPrefix(q, "comment/") {
			t.Errorf("flag off recovered %s", q)
		}
	}
}
