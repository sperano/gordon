package worker

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store/storetest"
)

// webDo is the web app's do of key on the implementation task.
func webDo(key, text string) event.Command {
	return event.Command{Key: event.WebKeyPrefix + key, Task: implementTaskID, Name: event.CommandDo, Text: text}
}

// acceptWeb stores c as the web app does; it returns the stored row's id
// (the first one's for a key sent before) and whether the key was sent
// before.
func (e *env) acceptWeb(t *testing.T, c event.Command) (int64, bool) {
	t.Helper()
	key, dup, err := e.store.AcceptWebCommand(ctx, c, 0)
	if err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM inbox WHERE delivery_key = $1`, key); n != 1 {
		t.Fatalf("%d rows keyed %s, want 1", n, key)
	}
	return int64(e.count(t, `SELECT id::int FROM inbox WHERE delivery_key = $1`, key)), dup
}

// started marks the implementation task's row running: its start
// happened, so a do is a follow-up of its work.
func (e *env) started(t *testing.T) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `UPDATE tasks SET status = 'running' WHERE task_key = $1`, implementTaskID)
}

// followUpName is the follow-up run of message id on the implementation
// task.
func followUpName(t *testing.T, e *env, id int64) string {
	t.Helper()
	return fmt.Sprintf("grdn-%d-hollingsworth-followup-msg%d", rowGordonID(t, e, implementTaskID), id)
}

// TestDoThroughTheProcessor: a do the web app stored on a task started
// becomes the follow-up run named after its inbox row, the message's id,
// with the owner's message in the transcript; the same key sent again is
// the same message and starts nothing more.
func TestDoThroughTheProcessor(t *testing.T) {
	e := newEnv(t)
	e.started(t)
	e.tasks.tasks[implementTaskID] = eligible()
	id, dup := e.acceptWeb(t, webDo("m1", "also cover the README"))
	if dup {
		t.Fatal("the first do is a duplicate")
	}
	e.tick(t)
	if state, _, lastErr := e.inboxRow(t, id); state != "done" {
		t.Fatalf("message row %s (%s), want done", state, lastErr)
	}
	name := followUpName(t, e, id)
	if n := e.count(t, `SELECT count(*) FROM runs WHERE name = $1 AND inbox_id = $2 AND family = 'task-followup'
		AND (identity->>'message_id')::bigint = $2 AND NOT identity ? 'comment_id'`, name, id); n != 1 {
		t.Fatalf("%d runs named %s for message %d, want 1", n, name, id)
	}
	if n := e.count(t, `SELECT count(*) FROM actions WHERE inbox_id = $1 AND kind = 'react'`, id); n != 0 {
		t.Errorf("%d reactions queued, want none: a message is no Vikunja comment", n)
	}
	if n := e.count(t, `SELECT count(*) FROM transcript_entries WHERE kind = 'owner_message' AND source = 'gordon'
		AND detail = 'do' AND ref = $1 AND key = $2 AND body = 'also cover the README'`,
		fmt.Sprintf("message/%d", id), "command/task/4101/web-m1"); n != 1 {
		t.Fatalf("%d entries of the message, want 1; transcript %v", n, e.transcriptRows(t))
	}
	want := [][4]string{{"4101", "owner_message", "eric", "do"}, {"4101", "run_event", "claude-opus", "queued"}}
	if got := e.transcriptRows(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript %v, want %v", got, want)
	}

	again, dup := e.acceptWeb(t, webDo("m1", "something else"))
	if !dup || again != id {
		t.Fatalf("the key again: row %d duplicate %v, want row %d again", again, dup, id)
	}
	e.tick(t)
	if n := e.count(t, `SELECT count(*) FROM runs`); n != 1 {
		t.Fatalf("%d runs after the retry, want 1", n)
	}
	if got := e.transcriptRows(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript after the retry %v, want %v", got, want)
	}
}

// TestDoOnATaskNotStartedStartsIt: a do on a task whose start has not
// happened (its row queued behind a blocker now done) is the task's
// start: the implementation run, not a follow-up named after the
// message, its row running, the message in the transcript before the
// run event.
func TestDoOnATaskNotStartedStartsIt(t *testing.T) {
	e := newEnv(t)
	e.tasks.tasks[implementTaskID] = eligible()
	id, _ := e.acceptWeb(t, webDo("m1", "go ahead, cover the README too"))
	e.tick(t)
	if state, _, lastErr := e.inboxRow(t, id); state != "done" {
		t.Fatalf("message row %s (%s), want done", state, lastErr)
	}
	name := implementRun(t, e)
	if n := e.count(t, `SELECT count(*) FROM runs WHERE name = $1 AND inbox_id = $2 AND family = 'task-implement'
		AND NOT identity ? 'message_id'`, name, id); n != 1 {
		t.Fatalf("%d implementation runs named %s for message %d, want 1; runs %d", n, name, id,
			e.count(t, `SELECT count(*) FROM runs`))
	}
	if n := e.count(t, `SELECT count(*) FROM runs WHERE name = $1`, followUpName(t, e, id)); n != 0 {
		t.Errorf("%d follow-up runs of the message, want none: the do started the task", n)
	}
	if n := e.count(t, `SELECT count(*) FROM tasks WHERE task_key = $1 AND status = 'running'`, implementTaskID); n != 1 {
		t.Errorf("the task's row is not running after its start")
	}
	want := [][4]string{{"4101", "owner_message", "eric", "do"}, {"4101", "run_event", "claude-opus", "queued"}}
	if got := e.transcriptRows(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript %v, want %v", got, want)
	}
}

// TestDoOnAClosedTaskIsRefused: a do on a done task is refused as its
// start would be, in the thread, with no run.
func TestDoOnAClosedTaskIsRefused(t *testing.T) {
	e := newEnv(t)
	storetest.Exec(t, e.dbURL, `UPDATE tasks SET status = 'done' WHERE task_key = $1`, implementTaskID)
	done := eligible()
	done.Done = true
	e.tasks.tasks[implementTaskID] = done
	id, _ := e.acceptWeb(t, webDo("m1", "one more thing"))
	e.tick(t)
	if state, _, lastErr := e.inboxRow(t, id); state != "done" {
		t.Fatalf("message row %s (%s), want done", state, lastErr)
	}
	want := [][4]string{{"4101", "owner_message", "eric", "do"}, {"4101", "notice", "gordon", "refused task-done"}}
	if got := e.transcriptRows(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript %v, want %v", got, want)
	}
	if n := e.count(t, `SELECT count(*) FROM runs`); n != 0 {
		t.Errorf("%d runs, want none", n)
	}
}

// TestTwoMessagesAreTwoRuns: two dos on one task started are two
// messages, each with its own run, as two comments are.
func TestTwoMessagesAreTwoRuns(t *testing.T) {
	e := newEnv(t)
	e.started(t)
	e.tasks.tasks[implementTaskID] = eligible()
	first, _ := e.acceptWeb(t, webDo("m1", "one"))
	second, _ := e.acceptWeb(t, webDo("m2", "two"))
	e.tick(t)
	e.tick(t)
	for _, id := range []int64{first, second} {
		if n := e.count(t, `SELECT count(*) FROM runs WHERE (identity->>'message_id')::bigint = $1`, id); n != 1 {
			t.Errorf("%d runs for message %d, want 1", n, id)
		}
	}
}

// TestRefusedDoSaysWhyInTheThread: a do no agent answers is recorded with
// a notice naming why, and writes nothing on the Vikunja task.
func TestRefusedDoSaysWhyInTheThread(t *testing.T) {
	e := newEnv(t)
	e.started(t)
	unassigned := eligible()
	unassigned.Assignees = nil
	e.tasks.tasks[implementTaskID] = unassigned
	id, _ := e.acceptWeb(t, webDo("m1", "one more thing"))
	e.tick(t)
	if state, _, lastErr := e.inboxRow(t, id); state != "done" {
		t.Fatalf("message row %s (%s), want done", state, lastErr)
	}
	want := [][4]string{{"4101", "owner_message", "eric", "do"}, {"4101", "notice", "gordon", "refused no-agent-assignee"}}
	if got := e.transcriptRows(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript %v, want %v", got, want)
	}
	if n := e.count(t, `SELECT count(*) FROM transcript_entries WHERE kind = 'notice' AND source = 'gordon'
		AND key = 'command/task/4101/web-m1/refused' AND body = 'do was refused: no-agent-assignee'`); n != 1 {
		t.Errorf("%d refusal notices keyed by the command, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM actions`) + e.count(t, `SELECT count(*) FROM runs`); n != 0 {
		t.Errorf("%d actions and runs, want none", n)
	}
}

// TestUnbuildableDoSaysWhyInTheThread: a do whose Task the dispatch
// configuration cannot build (follow-up templates written for comments
// only) is refused in the thread, never dropped silently.
func TestUnbuildableDoSaysWhyInTheThread(t *testing.T) {
	e := newEnv(t)
	e.started(t)
	e.proc.Tasks = &rejecting{}
	e.tasks.tasks[implementTaskID] = eligible()
	e.acceptWeb(t, webDo("m1", "one more thing"))
	e.tick(t)
	want := [][4]string{{"4101", "owner_message", "eric", "do"}, {"4101", "notice", "gordon", "refused task-spec-x"}}
	if got := e.transcriptRows(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript %v, want %v", got, want)
	}
	if n := e.count(t, `SELECT count(*) FROM runs`); n != 0 {
		t.Errorf("%d runs, want none", n)
	}
}

// TestRetractOfAMessageThroughTheProcessor: a retract naming a message
// takes back that message's queued follow-up only.
func TestRetractOfAMessageThroughTheProcessor(t *testing.T) {
	e := newEnv(t)
	e.started(t)
	e.tasks.tasks[implementTaskID] = eligible()
	first, _ := e.acceptWeb(t, webDo("m1", "one"))
	second, _ := e.acceptWeb(t, webDo("m2", "two"))
	e.tick(t)
	e.tick(t)
	retract, _ := e.acceptWeb(t, event.Command{Key: event.WebKeyPrefix + "r1", Task: implementTaskID,
		Name: event.CommandRetract, Message: second})
	e.tick(t)
	if state, _, lastErr := e.inboxRow(t, retract); state != "done" {
		t.Fatalf("retract row %s (%s), want done", state, lastErr)
	}
	kept, taken := followUpName(t, e, first), followUpName(t, e, second)
	if n := e.count(t, `SELECT count(*) FROM actions WHERE inbox_id = $1 AND kind = 'retract-run' AND detail = $2`, retract, taken); n != 1 {
		t.Fatalf("%d retractions of %s, want 1 (and none of %s)", n, taken, kept)
	}
}
