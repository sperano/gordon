package worker

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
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

// TestDecisionRecordsTheTranscript: the owner's PR request lands on its
// linked task's transcript (its run, a pull request's follow-up, names no
// task and adds no run event); a resend of the request, a duplicate,
// adds nothing.
func TestDecisionRecordsTheTranscript(t *testing.T) {
	e := newEnv(t)
	gordon := servePR(t, e)
	e.accept(t, ownerPRComment(t, firstGUID))
	e.tick(t)
	e.accept(t, ownerPRComment(t, secondGUID))
	e.tick(t)
	want := [][4]string{{"4101", "owner_message", "sperano", ""}}
	if got := e.transcriptRows(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript %v, want %v", got, want)
	}
	if n := e.count(t, `SELECT count(*) FROM runs WHERE name = $1`, prFollowupRun(gordon)); n != 1 {
		t.Fatalf("%d runs named %s, want 1", n, prFollowupRun(gordon))
	}
}

// prFollowupRun is the follow-up run ownerPRComment's request starts on
// the pull request of the task of Gordon id gordon.
func prFollowupRun(gordon int64) string {
	return fmt.Sprintf("grdn-%d-hollingsworth-followup-%d-cmt%d", gordon, prNumber, prCommentID)
}

func TestUnconfiguredProjectHasNoTranscript(t *testing.T) {
	e := newEnv(t)
	e.accept(t, storedDelivery(t, event.SourceTask,
		map[string]string{event.SyntheticHeader: store.SyntheticRequeue}, doneRequeueOn(unconfiguredProject)))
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
	gordon := servePR(t, e)
	id := e.accept(t, ownerPRComment(t, firstGUID))
	e.tick(t)
	if state, attempts, lastErr := e.inboxRow(t, id); state != "done" || attempts != 1 || lastErr != "" {
		t.Fatalf("inbox row %s/%d/%q, want done/1/\"\"", state, attempts, lastErr)
	}
	if got := e.transcriptRows(t); len(got) != 0 {
		t.Fatalf("transcript %v, want none", got)
	}
	if n := e.count(t, `SELECT count(*) FROM runs WHERE name = $1 AND inbox_id = $2`, prFollowupRun(gordon), id); n != 1 {
		t.Fatalf("%d runs named %s for the request, want 1", n, prFollowupRun(gordon))
	}
	const logged = `"msg":"transcript entries dropped; the decision is recorded"`
	if !strings.Contains(e.logs.String(), logged) || !strings.Contains(e.logs.String(), "no_owner_message") {
		t.Fatalf("logs %s, want %s naming the constraint", e.logs.String(), logged)
	}
}
