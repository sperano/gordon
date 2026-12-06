package store_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// transcriptTask is the Vikunja task of dispatch()'s run.
const transcriptTask = 5

// entry is a transcript row as the tests compare it: no id or time.
type entry struct {
	Task                                    int64
	Source, Kind, Author, Detail, Ref, Body string
}

// entries reads every transcript row, in transcript order.
func entries(t *testing.T, dbURL string) []entry {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT vikunja_id, source, kind, author, detail, ref, body
		FROM transcript_entries ORDER BY at, id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (entry, error) {
		var e entry
		err := r.Scan(&e.Task, &e.Source, &e.Kind, &e.Author, &e.Detail, &e.Ref, &e.Body)
		return e, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func ownerMessage(key string) store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: transcriptTask, Key: key, Source: store.SourceVikunja,
		Kind: store.KindOwnerMessage, Author: "eric", Body: "<p>go</p>"}
}

// completeWith claims a fresh delivery of key and completes it with dec
// and t; it returns the inbox id.
func completeWith(t *testing.T, s *store.Store, key string, dec route.Decision, tr store.Transcript) int64 {
	t.Helper()
	id := acceptRequest(t, s, key, "req/"+key)
	if _, err := s.CompleteWith(ctx, claimOne(t, s, "w").Lease, dec, tr); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCompleteWithRecordsMessagesAtTheirReceivedTime(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := completeWith(t, s, "k1", route.Decision{Outcome: route.Ignore},
		store.Transcript{Entries: []store.TranscriptEntry{ownerMessage("vikunja/comment/1")}})
	want := []entry{{Task: transcriptTask, Source: "vikunja", Kind: "owner_message", Author: "eric", Body: "<p>go</p>"}}
	if got := entries(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %+v, want %+v", got, want)
	}
	same := count(t, dbURL, `SELECT count(*) FROM transcript_entries e JOIN inbox i ON i.id = $1
		WHERE e.at = i.received_at`, id)
	if same != 1 {
		t.Fatalf("%d entries at the delivery's received time, want 1", same)
	}
	// A reconciler resend of the comment is another delivery of its key.
	completeWith(t, s, "k2", route.Decision{Outcome: route.Duplicate},
		store.Transcript{Entries: []store.TranscriptEntry{ownerMessage("vikunja/comment/1")}})
	if got := entries(t, dbURL); len(got) != 1 {
		t.Fatalf("after a resend: %+v, want the one entry", got)
	}
}

func TestCompleteWithFindsAPullRequestCommentsTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	comment := store.TranscriptEntry{Repository: "sperano/gordon", Number: 52, Key: "github/c/1",
		Source: store.SourceGitHub, Kind: store.KindOwnerMessage, Author: "sperano", Body: "fix"}
	completeWith(t, s, "k0", route.Decision{Outcome: route.Ignore},
		store.Transcript{Entries: []store.TranscriptEntry{comment}})
	if got := entries(t, dbURL); len(got) != 0 {
		t.Fatalf("comment before any link: %+v, want it dropped", got)
	}
	link := store.PRLink{Repository: "sperano/gordon", Number: 52, TaskID: transcriptTask}
	completeWith(t, s, "k1", route.Decision{Outcome: route.Ignore}, store.Transcript{Links: []store.PRLink{link}})
	// A second link of the pull request keeps the first task.
	other := link
	other.TaskID = 99
	completeWith(t, s, "k2", route.Decision{Outcome: route.Ignore}, store.Transcript{Links: []store.PRLink{other}})
	comment.Key = "github/c/2"
	completeWith(t, s, "k3", route.Decision{Outcome: route.Ignore},
		store.Transcript{Entries: []store.TranscriptEntry{comment}})
	want := []entry{{Task: transcriptTask, Source: "github", Kind: "owner_message", Author: "sperano", Body: "fix"}}
	if got := entries(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %+v, want %+v", got, want)
	}
}

func TestCompleteWithLostLeaseRecordsNothing(t *testing.T) {
	s, dbURL := storetest.Open(t)
	accept(t, s, "k")
	it := claimOne(t, s, "w")
	storetest.Exec(t, dbURL, `UPDATE inbox SET lease_token = gen_random_uuid()`)
	_, err := s.CompleteWith(ctx, it.Lease, route.Decision{Outcome: route.Ignore},
		store.Transcript{Entries: []store.TranscriptEntry{ownerMessage("vikunja/comment/1")}})
	if !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("CompleteWith = %v, want ErrLeaseLost", err)
	}
	if got := entries(t, dbURL); len(got) != 0 {
		t.Fatalf("entries %+v, want none", got)
	}
}

func runEvent(detail string) entry {
	return entry{Task: transcriptTask, Source: "gordon", Kind: "run_event", Detail: detail, Ref: runName}
}

// TestRunEvents: a task's run is queued with its decision, started once
// its Task is created and succeeded when it finishes; a later generation
// is queued again, and a cancelled one stopped.
func TestRunEvents(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := completeWith(t, s, "k1", submitOnly(), store.Transcript{
		Entries: []store.TranscriptEntry{ownerMessage("vikunja/comment/1")}})
	if err := s.RunSubmitted(ctx, runName, id, "uid", "Running"); err != nil {
		t.Fatal(err)
	}
	// Observations that change nothing add nothing.
	if err := s.ObserveRun(ctx, runName, id, true, "Running"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ObservedRuns(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if err := s.ObserveRun(ctx, runName, id, true, kelos.PhaseSucceeded); err != nil {
		t.Fatal(err)
	}
	if err := s.ObserveRun(ctx, runName, id, false, ""); err != nil {
		t.Fatal(err)
	}
	completeWith(t, s, "k2", submitOnly(), store.Transcript{})
	if _, err := s.CancelRuns(ctx, []string{runName}); err != nil {
		t.Fatal(err)
	}
	want := []entry{
		{Task: transcriptTask, Source: "vikunja", Kind: "owner_message", Author: "eric", Body: "<p>go</p>"},
		runEvent("queued"), runEvent("started"), runEvent("succeeded"), runEvent("queued"), runEvent("stopped"),
	}
	if got := entries(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries\n%+v\nwant\n%+v", got, want)
	}
}

func TestRunEventFailedCarriesTheVariant(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := completeWith(t, s, "k1", withTask("p"), store.Transcript{})
	if err := s.ObserveRun(ctx, runName, id, true, kelos.PhaseFailed); err != nil {
		t.Fatal(err)
	}
	failed := runEvent("failed")
	failed.Author = "claude-opus"
	queued := runEvent("queued")
	queued.Author = "claude-opus"
	if got, want := entries(t, dbURL), []entry{queued, failed}; !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %+v, want %+v", got, want)
	}
}

func TestRunWithoutATaskHasNoEvents(t *testing.T) {
	s, dbURL := storetest.Open(t)
	dec := submitOnly()
	dec.Families[0].Runs[0].Identity.TaskID = 0
	completeWith(t, s, "k1", dec, store.Transcript{})
	if got := entries(t, dbURL); len(got) != 0 {
		t.Fatalf("entries %+v, want none", got)
	}
}

func subtaskEvent(detail string, child int64) entry {
	return entry{Task: 1, Source: "gordon", Kind: "subtask_event", Detail: detail,
		Ref: map[int64]string{2: "2", 3: "3"}[child], Body: "T"}
}

// TestSubtaskEvents: a parent's transcript hears of a subtask added, its
// status changes and its removal, and nothing of an unchanged sync.
func TestSubtaskEvents(t *testing.T) {
	s, dbURL := storetest.Open(t)
	rows := []store.TaskRow{taskRow(1, store.StatusRunning), taskRow(2, store.StatusBacklog), taskRow(3, store.StatusBacklog)}
	child := []store.TaskRelation{{Task: 2, Kind: store.RelationParent, Other: 1},
		{Task: 3, Kind: store.RelationBlockedBy, Other: 2}}
	for range 2 {
		if _, err := s.SyncTasks(ctx, rows, child); err != nil {
			t.Fatal(err)
		}
	}
	rows[1].Status = store.StatusRunning
	rows[2].Status = store.StatusRunning
	if _, err := s.SyncTasks(ctx, rows, child); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseTasks(ctx, []int64{2}, store.StatusDone); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncTasks(ctx, rows[1:2], nil); err != nil {
		t.Fatal(err)
	}
	want := []entry{subtaskEvent("added", 2), subtaskEvent("running", 2), subtaskEvent("done", 2),
		subtaskEvent("running", 2), subtaskEvent("removed", 2)}
	if got := entries(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries\n%+v\nwant\n%+v", got, want)
	}
}

func TestTaskTranscriptOrdersAndPages(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(transcriptTask, store.StatusRunning), taskRow(6, store.StatusRunning)}, nil); err != nil {
		t.Fatal(err)
	}
	gordonID, _, err := s.TaskByVikunjaID(ctx, transcriptTask)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	// Inserted out of time order, with two entries at one time.
	for _, e := range []struct {
		task int64
		at   time.Duration
		body string
	}{{transcriptTask, 2, "c"}, {transcriptTask, 0, "a"}, {6, 1, "other"}, {transcriptTask, 1, "b1"}, {transcriptTask, 1, "b2"}} {
		storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, at, source, kind, body)
			VALUES ($1, $2, 'vikunja', 'comment', $3)`, e.task, base.Add(e.at*time.Minute), e.body)
	}
	read := func(after int64, limit int) ([]string, []int64) {
		t.Helper()
		v, recs, err := s.TaskTranscript(ctx, gordonID, after, limit)
		if err != nil || v != transcriptTask {
			t.Fatalf("TaskTranscript = %d, %v; want task %d", v, err, transcriptTask)
		}
		var bodies []string
		var ids []int64
		for _, r := range recs {
			if r.Source != store.SourceVikunja || r.Kind != store.KindComment {
				t.Fatalf("record %+v, want a vikunja comment", r)
			}
			bodies, ids = append(bodies, r.Body), append(ids, r.ID)
		}
		return bodies, ids
	}
	if got, _ := read(0, 10); !reflect.DeepEqual(got, []string{"a", "b1", "b2", "c"}) {
		t.Fatalf("whole transcript %v", got)
	}
	first, ids := read(0, 2)
	if !reflect.DeepEqual(first, []string{"a", "b1"}) {
		t.Fatalf("first page %v", first)
	}
	if rest, _ := read(ids[1], 10); !reflect.DeepEqual(rest, []string{"b2", "c"}) {
		t.Fatalf("after %d: %v, want b2 c", ids[1], rest)
	}
	var foreign int64
	storetest.QueryRow(t, dbURL, `SELECT id FROM transcript_entries WHERE vikunja_id = 6`, nil, &foreign)
	if got, _ := read(foreign, 10); len(got) != 0 {
		t.Fatalf("after another task's entry: %v, want nothing", got)
	}
	if _, _, err := s.TaskTranscript(ctx, gordonID+100, 0, 10); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("unknown task: %v, want ErrNoTask", err)
	}
}

// TestTranscriptGrants: the worker records messages and its writes fire
// the run and subtask events; the receiver reads a transcript and a
// task's ids, and writes none of it.
func TestTranscriptGrants(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	accept(t, owner, "k")
	link := store.PRLink{Repository: "sperano/gordon", Number: 52, TaskID: transcriptTask}
	if _, err := ws.CompleteWith(ctx, claimOne(t, ws, "w").Lease, submitOnly(), store.Transcript{
		Links: []store.PRLink{link}, Entries: []store.TranscriptEntry{ownerMessage("vikunja/comment/1")}}); err != nil {
		t.Fatalf("worker CompleteWith: %v", err)
	}
	rows := []store.TaskRow{taskRow(1, store.StatusRunning), taskRow(transcriptTask, store.StatusRunning)}
	if _, err := ws.SyncTasks(ctx, rows, []store.TaskRelation{{Task: transcriptTask, Kind: store.RelationParent, Other: 1}}); err != nil {
		t.Fatalf("worker SyncTasks: %v", err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries`); n != 3 {
		t.Fatalf("%d entries, want the message, the run queued and the subtask added", n)
	}
	rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	gordonID, _, err := owner.TaskByVikunjaID(ctx, transcriptTask)
	if err != nil {
		t.Fatal(err)
	}
	if _, recs, err := rs.TaskTranscript(ctx, gordonID, 0, 10); err != nil || len(recs) != 2 {
		t.Fatalf("receiver TaskTranscript = %d records, %v; want the message and the run", len(recs), err)
	}
	wconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer wconn.Close(ctx)
	for _, q := range []string{`UPDATE transcript_entries SET body = ''`, `DELETE FROM transcript_entries`,
		`UPDATE task_pull_requests SET vikunja_id = 1`, `DELETE FROM task_pull_requests`} {
		if _, err := wconn.Exec(ctx, q); !denied(err) {
			t.Errorf("worker %s = %v, want permission denied", q, err)
		}
	}
	rconn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rconn.Close(ctx)
	for _, q := range []string{
		`INSERT INTO transcript_entries (vikunja_id, source, kind) VALUES (1, 'gordon', 'notice')`,
		`UPDATE transcript_entries SET body = ''`, `SELECT 1 FROM task_pull_requests`, `SELECT title FROM tasks`,
	} {
		if _, err := rconn.Exec(ctx, q); !denied(err) {
			t.Errorf("receiver %s = %v, want permission denied", q, err)
		}
	}
}
