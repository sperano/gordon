package worker

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store/storetest"
)

// transcriptRows reads every transcript entry as task/kind/author/detail.
func (e *env) transcriptRows(t *testing.T) [][4]string {
	t.Helper()
	conn, err := pgx.Connect(ctx, e.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT vikunja_id::text, kind, author, detail FROM transcript_entries ORDER BY at, id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) ([4]string, error) {
		var row [4]string
		err := r.Scan(&row[0], &row[1], &row[2], &row[3])
		return row, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestDecisionRecordsTheTranscript: the owner's request lands on its
// task's transcript with the run it queued; a reconciler resend of the
// request, a duplicate, adds nothing.
func TestDecisionRecordsTheTranscript(t *testing.T) {
	e := newEnv(t)
	task := eligible()
	task.Labels = append(task.Labels, "in progress")
	e.tasks.tasks[implementTaskID] = task
	e.accept(t, storedDelivery(t, event.SourceVikunja, nil, ownerCommentOn(3)))
	e.tick(t)
	resend := `{"event_name":"task.comment.created","data":{"task":{"id":4101,"project_id":3},` +
		`"comment":{"id":91,"comment":"/gordon go"},"doer":{"username":"eric"},"redispatch":"2026-12-06T00:00:00Z"}}`
	e.accept(t, storedDelivery(t, event.SourceVikunja, nil, resend))
	e.tick(t)
	want := [][4]string{{"4101", "owner_message", "eric", ""}, {"4101", "run_event", "claude-opus", "queued"}}
	if got := e.transcriptRows(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript %v, want %v", got, want)
	}
}

func TestUnconfiguredProjectHasNoTranscript(t *testing.T) {
	e := newEnv(t)
	e.accept(t, storedDelivery(t, event.SourceVikunja, nil, ownerCommentOn(unconfiguredProject)))
	e.tick(t)
	if got := e.transcriptRows(t); len(got) != 0 {
		t.Fatalf("transcript %v, want none", got)
	}
}

// TestFailedTranscriptKeepsTheDecision: a transcript write that fails
// is logged and dropped; the decision and its run are still recorded.
func TestFailedTranscriptKeepsTheDecision(t *testing.T) {
	e := newEnv(t)
	storetest.Exec(t, e.dbURL, `ALTER TABLE transcript_entries
		ADD CONSTRAINT no_owner_message CHECK (kind <> 'owner_message')`)
	task := eligible()
	task.Labels = append(task.Labels, "in progress")
	e.tasks.tasks[implementTaskID] = task
	id := e.accept(t, storedDelivery(t, event.SourceVikunja, nil, ownerCommentOn(3)))
	e.tick(t)
	if state, attempts, lastErr := e.inboxRow(t, id); state != "done" || attempts != 1 || lastErr != "" {
		t.Fatalf("inbox row %s/%d/%q, want done/1/\"\"", state, attempts, lastErr)
	}
	want := [][4]string{{"4101", "run_event", "claude-opus", "queued"}}
	if got := e.transcriptRows(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript %v, want %v", got, want)
	}
	const logged = `"msg":"transcript entries dropped; the decision is recorded"`
	if !strings.Contains(e.logs.String(), logged) || !strings.Contains(e.logs.String(), "no_owner_message") {
		t.Fatalf("logs %s, want %s naming the constraint", e.logs.String(), logged)
	}
}
