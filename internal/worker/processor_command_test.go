package worker

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// commandDelivery is a stored command as the /v2/ API keeps it.
func commandDelivery(t *testing.T, c event.Command) store.Delivery {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return storedDelivery(t, event.SourceCommand, map[string]string{}, string(raw))
}

// TestCommandThroughTheProcessor: a stored close command is decided from
// the fresh task into its writes, with its transcript entry.
func TestCommandThroughTheProcessor(t *testing.T) {
	e := newEnv(t)
	e.tasks.tasks[implementTaskID] = eligible()
	id := e.accept(t, commandDelivery(t, event.Command{Key: "k", Task: implementTaskID, Name: event.CommandClose}))
	e.tick(t)
	if state, _, lastErr := e.inboxRow(t, id); state != "done" {
		t.Fatalf("command row %s (%s), want done", state, lastErr)
	}
	for _, kind := range []string{"add-label", "mark-done"} {
		if n := e.count(t, `SELECT count(*) FROM actions WHERE inbox_id = $1 AND kind = $2 AND family = 'task-command'`, id, kind); n != 1 {
			t.Errorf("%d %s actions, want 1", n, kind)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM transcript_entries WHERE task_key = $1 AND kind = 'command' AND detail = 'close'`,
		implementTaskID); n != 1 {
		t.Errorf("%d command entries, want 1", n)
	}
}

// TestReReviewReachesTheReviewFamily: a re-review command queues a
// synthetic synchronize of the task's pull request, which the next tick
// decides into review runs.
func TestReReviewReachesTheReviewFamily(t *testing.T) {
	e := newEnv(t)
	e.tasks.tasks[implementTaskID] = eligible()
	pr := event.PullRequest{Repository: "sperano/hollingsworth", Number: 12, State: "open", Author: "sperano",
		HeadRef: "kelos/vikunja-4101", HeadSHA: "0123456789abcdef0123456789abcdef01234567", HeadRepo: "sperano/hollingsworth",
		BaseRef: "main", Files: []string{"README.md"}}
	e.prs.prs["sperano/hollingsworth#12"] = pr
	e.proc.State.TaskPRs = linkedPR{repo: pr.Repository, number: pr.Number}
	e.accept(t, commandDelivery(t, event.Command{Key: "k", Task: implementTaskID, Name: event.CommandReReview}))
	e.tick(t)
	if n := e.count(t, `SELECT count(*) FROM inbox WHERE kind = 'github/pull_request' AND headers ? 'X-Gordon-Synthetic'`); n != 1 {
		t.Fatalf("%d synthetic pull_request deliveries, want 1", n)
	}
	e.tick(t)
	if n := e.count(t, `SELECT count(*) FROM runs WHERE family = 'pr-review'`); n == 0 {
		t.Fatal("the synthetic synchronize started no review run")
	}
}

// linkedPR links every task to one pull request.
type linkedPR struct {
	repo   string
	number int
}

func (l linkedPR) TaskPullRequest(_ context.Context, _ int64) (string, int, bool, error) {
	return l.repo, l.number, true, nil
}

// TestCreateTaskThroughTheProcessor: the web app's stored create-task is
// decided without a task read, from its project's settings, into its
// create-task action in the named project, with no transcript entry (the
// task has no row yet).
func TestCreateTaskThroughTheProcessor(t *testing.T) {
	e := newEnv(t)
	e.proc.State.Defaults = e.store
	d, err := store.WebCommand(event.Command{Key: event.WebKeyPrefix + "n1", Name: event.CommandCreateTask,
		Project: "hollingsworth", NewTask: &event.CommandNewTask{Title: "Fix it"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	id := e.accept(t, d)
	e.tick(t)
	if state, _, lastErr := e.inboxRow(t, id); state != "done" {
		t.Fatalf("command row %s (%s), want done", state, lastErr)
	}
	if n := e.count(t, `SELECT count(*) FROM actions WHERE inbox_id = $1 AND kind = 'create-task' AND family = 'task-command'
		AND value = 'web-n1'`, id); n != 1 {
		t.Errorf("%d create-task actions, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM transcript_entries`); n != 0 {
		t.Errorf("%d transcript entries, want none", n)
	}
}

// TestRefusedAgentCommandNotesItsVerdict: an agent's command the router
// refuses notes its verdict on its inbox row, which get_request_status
// reads, and adds no refusal notice to the thread.
func TestRefusedAgentCommandNotesItsVerdict(t *testing.T) {
	e := newEnv(t)
	e.tasks.tasks[implementTaskID] = eligible()
	e.proc.State.TaskPRs = e.store
	c := event.Command{Key: event.AgentKeyPrefix + "move_task-r1", Task: implementTaskID, Name: event.CommandMove,
		Project: "nowhere"}
	key, _, err := e.store.AcceptAgentCommand(ctx, c, store.RunBudget)
	if err != nil {
		t.Fatal(err)
	}
	e.tick(t)
	p, ok, err := e.store.CommandProgress(ctx, []string{key})
	if err != nil || !ok || p.State != store.InboxDone || p.Note != "refused unknown-project" || p.OpenActions != 0 {
		t.Fatalf("progress %+v, %t, %v; want done, refused unknown-project", p, ok, err)
	}
	if n := e.count(t, `SELECT count(*) FROM transcript_entries WHERE kind = 'notice' AND key = $1`,
		key+"/refused"); n != 0 {
		t.Errorf("%d refusal notices, want none", n)
	}
}
