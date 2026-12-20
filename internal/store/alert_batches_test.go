package store_test

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/alert"
	"github.com/sperano/gordon/internal/alerttriage"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const (
	diskCause = "alert/NodeDiskFull/-/macmini1"
	batchWeb  = "https://gordon.example"
)

// batchPass is alertPass with the web app's base set, so the summaries
// link their tasks.
func batchPass(t *testing.T, s *store.Store, now time.Time) store.AlertPassed {
	t.Helper()
	set := alertSettings()
	set.Web, set.NoAgentLabel = batchWeb, "no-agent"
	labels := store.AlertLabels{Triage: route.ClusterTriageLabel, NoAgent: set.NoAgentLabel}
	out, err := s.AlertPass(ctx, now, labels, alertAuthor, func(snap store.AlertSnapshot) store.AlertPlan {
		return alerttriage.Plan(set, snap).AlertPlan
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// newBatch makes one batch of the crash cause (and disk's, when both)
// and returns the batch and its task.
func newBatch(t *testing.T, owner, ws *store.Store, both bool) (batch, task int64) {
	t.Helper()
	alerts := []route.IntakeAlert{crashAlert(alert.Firing, "0123456789abcdef", alertNow.Add(-time.Minute))}
	if both {
		disk := crashAlert(alert.Firing, "fedcba9876543210", alertNow.Add(-time.Minute))
		disk.Name, disk.Cause = "NodeDiskFull", diskCause
		alerts = append(alerts, disk)
	}
	recordAlerts(t, owner, ws, "alertmanager/body/1", alerts...)
	alertPass(t, ws, alertNow)
	out := alertPass(t, ws, alertNow.Add(5*time.Minute))
	if out.Batch == 0 {
		t.Fatalf("no batch: %+v", out)
	}
	return out.Batch, out.Task
}

// batchRunName is the batch's run name.
func batchRunName(batch, task int64) string {
	return "grdn-" + strconv.FormatInt(task, 10) + "-hollingsworth-triage-b" + strconv.FormatInt(batch, 10)
}

// startBatchRun records the batch's triage run, active.
func startBatchRun(t *testing.T, dbURL string, batch, task int64) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, project, inbox_id, identity, profile, state)
		VALUES ($1, 'alert-triage', 'hollingsworth', (SELECT min(id) FROM inbox),
			jsonb_build_object('family', 'alert-triage', 'task_id', $2::bigint, 'batch', $3::bigint), '{}', 'active')`,
		batchRunName(batch, task), task, batch)
}

// batchRunEnd is when endBatchRun records the run finished.
var batchRunEnd = alertNow.Add(15 * time.Minute)

// endBatchRun records the batch's run finished in phase.
func endBatchRun(t *testing.T, dbURL string, batch, task int64, phase string) {
	t.Helper()
	storetest.Exec(t, dbURL, `UPDATE runs SET state = 'finished', task_exists = true, phase = $2, updated_at = $3
		WHERE name = $1`, batchRunName(batch, task), phase, batchRunEnd)
}

// filedTask is a cluster-triage task in project holding cause, created
// during the batch's run; older moves its creation before the batch.
func filedTriageTask(t *testing.T, dbURL, project, cause string, older bool) int64 {
	t.Helper()
	id := labelledTask(t, dbURL, "Cause:\n\n`"+cause+"`\n", "backlog")
	created := alertNow.Add(10 * time.Minute)
	if older {
		created = alertNow.Add(-24 * time.Hour)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET project = $2, title = $3, created_at = $4 WHERE id = $1`,
		id, project, "filed "+project, created)
	return id
}

func related(t *testing.T, dbURL string, a, b int64) bool {
	t.Helper()
	return count(t, dbURL, `SELECT count(*) FROM task_relations WHERE kind = 'related'
		AND task_id = least($1::bigint, $2::bigint) AND other_id = greatest($1::bigint, $2::bigint)`, a, b) == 1
}

func noticeBody(t *testing.T, dbURL string, task int64, kind string) string {
	t.Helper()
	var body string
	storetest.QueryRow(t, dbURL, `SELECT body FROM transcript_entries WHERE task_key = $1 AND kind = 'notice'
		AND detail = $2 AND author = $3`, []any{task, kind, alertAuthor}, &body)
	return body
}

func setTaskStatus(t *testing.T, dbURL string, id int64, status string) {
	t.Helper()
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2 WHERE id = $1`, id, status)
}

// A task the run files in another project is linked while the run is
// live, an older open one holding another cause too; the run's end
// records the summary, and the batch closes once both are closed, not
// before.
func TestAlertPassLinksSummarizesAndClosesABatch(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	batch, task := newBatch(t, owner, ws, true)
	startBatchRun(t, dbURL, batch, task)
	open := filedTriageTask(t, dbURL, "hollingsworth", diskCause, true)
	filed := filedTriageTask(t, dbURL, "gordon", crashCause, false)
	// A task holding only a longer key is no match.
	other := filedTriageTask(t, dbURL, "puckdb", crashCause+"-api", false)
	// A task holding the key without the triage label is no match.
	unlabelled := filedTriageTask(t, dbURL, "puckdb", crashCause, false)
	storetest.Exec(t, dbURL, `DELETE FROM task_labels WHERE task_id = $1`, unlabelled)
	out := batchPass(t, ws, alertNow.Add(10*time.Minute))
	if !related(t, dbURL, task, filed) || !related(t, dbURL, task, open) || related(t, dbURL, task, other) ||
		related(t, dbURL, task, unlabelled) || len(out.Links) != 2 {
		t.Fatalf("links %+v, want the filed and the open task linked, not the others", out.Links)
	}
	if notices(t, dbURL, task, notice.AlertSummary) != 0 {
		t.Fatal("a summary while the run is live")
	}
	endBatchRun(t, dbURL, batch, task, "Succeeded")
	batchPass(t, ws, alertNow.Add(20*time.Minute))
	want := notice.AlertSummaryText(batchWeb, false, []notice.AlertCauseOutcome{
		{Cause: crashCause, Filed: []notice.AlertBatchTask{{ID: filed, Project: "gordon", Title: "filed gordon"}}},
		{Cause: diskCause, Open: []notice.AlertBatchTask{{ID: open, Project: "hollingsworth", Title: "filed hollingsworth"}}},
	})
	if got := noticeBody(t, dbURL, task, notice.AlertSummary); got != want {
		t.Fatalf("summary\n got %q\nwant %q", got, want)
	}
	if count(t, dbURL, `SELECT count(*) FROM alert_batches WHERE id = $1 AND settled_at = $2`, batch,
		alertNow.Add(20*time.Minute)) != 1 {
		t.Fatal("batch not settled at the pass")
	}
	setTaskStatus(t, dbURL, filed, "done")
	batchPass(t, ws, alertNow.Add(30*time.Minute))
	if s := taskStatus(t, dbURL, task); s != "backlog" {
		t.Fatalf("batch task %s with a linked task open, want it left as it was", s)
	}
	setTaskStatus(t, dbURL, open, "wont_do")
	out = batchPass(t, ws, alertNow.Add(40*time.Minute))
	if s := taskStatus(t, dbURL, task); s != "done" || len(out.Closed) != 1 || out.Closed[0] != task {
		t.Fatalf("batch task %s, closed %v, want it done once every linked task is closed", s, out.Closed)
	}
	if got := noticeBody(t, dbURL, task, notice.AlertBatchDone); got != notice.AlertBatchDoneText(false) {
		t.Fatalf("close notice %q", got)
	}
	if notices(t, dbURL, task, notice.AlertSummary) != 1 {
		t.Fatal("want the summary recorded once")
	}
}

func TestAlertPassClosesABatchThatFiledNothing(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	batch, task := newBatch(t, owner, ws, false)
	startBatchRun(t, dbURL, batch, task)
	endBatchRun(t, dbURL, batch, task, "Succeeded")
	batchPass(t, ws, alertNow.Add(20*time.Minute))
	if s := taskStatus(t, dbURL, task); s != "done" {
		t.Fatalf("batch task %s, want done", s)
	}
	want := notice.AlertSummaryText(batchWeb, false, []notice.AlertCauseOutcome{{Cause: crashCause}})
	if got := noticeBody(t, dbURL, task, notice.AlertSummary); got != want {
		t.Fatalf("summary %q, want %q", got, want)
	}
	if got := noticeBody(t, dbURL, task, notice.AlertBatchDone); got != notice.AlertBatchDoneText(true) {
		t.Fatalf("close notice %q", got)
	}
}

func TestAlertPassLeavesAFailedRunsBatchOpen(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	batch, task := newBatch(t, owner, ws, false)
	startBatchRun(t, dbURL, batch, task)
	endBatchRun(t, dbURL, batch, task, "Failed")
	batchPass(t, ws, alertNow.Add(20*time.Minute))
	batchPass(t, ws, alertNow.Add(30*time.Minute))
	if s := taskStatus(t, dbURL, task); s != "backlog" {
		t.Fatalf("batch task %s, want it left open", s)
	}
	want := notice.AlertSummaryText(batchWeb, true, []notice.AlertCauseOutcome{{Cause: crashCause}})
	if got := noticeBody(t, dbURL, task, notice.AlertSummary); got != want {
		t.Fatalf("summary %q, want %q", got, want)
	}
	if count(t, dbURL, `SELECT count(*) FROM alert_batches WHERE id = $1 AND settled_at IS NULL`, batch) != 1 ||
		notices(t, dbURL, task, notice.AlertBatchDone) != 0 {
		t.Fatal("a failed run's batch settled or closed")
	}
}

// A filing received before the run ended holds the summary until its
// task is created (its delivery decided, its create-task written).
func TestAlertPassWaitsForPendingFilings(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	batch, task := newBatch(t, owner, ws, false)
	startBatchRun(t, dbURL, batch, task)
	var filing int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, received_at)
		VALUES ('command', 'command/project/gordon/mcp-file_triage_task-r1', 'command/project', $1)
		RETURNING id`, []any{batchRunEnd.Add(-time.Minute)}, &filing)
	endBatchRun(t, dbURL, batch, task, "Succeeded")
	batchPass(t, ws, alertNow.Add(20*time.Minute))
	if notices(t, dbURL, task, notice.AlertSummary) != 0 || taskStatus(t, dbURL, task) != "backlog" {
		t.Fatal("summary or close while a filing is undecided")
	}
	storetest.Exec(t, dbURL, `UPDATE inbox SET state = 'done' WHERE id = $1`, filing)
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family) VALUES ($1, 'k', 'create-task', 'p', 'f')`,
		filing)
	batchPass(t, ws, alertNow.Add(30*time.Minute))
	if notices(t, dbURL, task, notice.AlertSummary) != 0 {
		t.Fatal("summary while the filing's create-task is pending")
	}
	filed := filedTriageTask(t, dbURL, "gordon", crashCause, false)
	storetest.Exec(t, dbURL, `UPDATE actions SET state = 'done' WHERE inbox_id = $1`, filing)
	batchPass(t, ws, alertNow.Add(40*time.Minute))
	if notices(t, dbURL, task, notice.AlertSummary) != 1 || !related(t, dbURL, task, filed) ||
		taskStatus(t, dbURL, task) != "backlog" {
		t.Fatal("want the summary once the filing's task exists, the task linked and the batch open")
	}
}

// The no-agent label on the batch's task, read with the batch, keeps it
// open.
func TestAlertPassNeverClosesANoAgentBatch(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	batch, task := newBatch(t, owner, ws, false)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by) VALUES ($1, 'no-agent', 'owner')`, task)
	startBatchRun(t, dbURL, batch, task)
	endBatchRun(t, dbURL, batch, task, "Succeeded")
	batchPass(t, ws, alertNow.Add(20*time.Minute))
	if s := taskStatus(t, dbURL, task); s != "backlog" || notices(t, dbURL, task, notice.AlertSummary) != 1 ||
		notices(t, dbURL, task, notice.AlertBatchDone) != 0 {
		t.Fatalf("batch task %s, want it summed up and left open", s)
	}
}

// snapshotBatches is the ids of the open batches a pass at now reads,
// the pass writing nothing.
func snapshotBatches(t *testing.T, s *store.Store, now time.Time) []int64 {
	t.Helper()
	var ids []int64
	labels := store.AlertLabels{Triage: route.ClusterTriageLabel, NoAgent: "no-agent"}
	if _, err := s.AlertPass(ctx, now, labels, alertAuthor, func(snap store.AlertSnapshot) store.AlertPlan {
		for _, b := range snap.Batches {
			ids = append(ids, b.ID)
		}
		return store.AlertPlan{}
	}); err != nil {
		t.Fatal(err)
	}
	return ids
}

// A settled batch the owner holds is not read; removing the label reads
// it again.
func TestAlertPassSkipsASettledNoAgentBatch(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	batch, task := newBatch(t, owner, ws, false)
	storetest.Exec(t, dbURL, `INSERT INTO task_labels (task_id, title, created_by) VALUES ($1, 'no-agent', 'owner')`, task)
	if got := snapshotBatches(t, ws, alertNow.Add(10*time.Minute)); !slices.Equal(got, []int64{batch}) {
		t.Fatalf("batches %v, want the unsettled no-agent batch %d read", got, batch)
	}
	startBatchRun(t, dbURL, batch, task)
	endBatchRun(t, dbURL, batch, task, "Succeeded")
	batchPass(t, ws, alertNow.Add(20*time.Minute))
	if got := snapshotBatches(t, ws, alertNow.Add(30*time.Minute)); len(got) != 0 {
		t.Fatalf("batches %v, want the settled no-agent batch skipped", got)
	}
	storetest.Exec(t, dbURL, `DELETE FROM task_labels WHERE task_id = $1 AND title = 'no-agent'`, task)
	if got := snapshotBatches(t, ws, alertNow.Add(40*time.Minute)); !slices.Equal(got, []int64{batch}) {
		t.Fatalf("batches %v, want batch %d read once the label is gone", got, batch)
	}
}

// The unsettled batches fill the bound before a settled one waiting on
// its links.
func TestAlertPassReadsUnsettledBatchesFirst(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	batch, task := newBatch(t, owner, ws, false)
	startBatchRun(t, dbURL, batch, task)
	filedTriageTask(t, dbURL, "gordon", crashCause, false)
	endBatchRun(t, dbURL, batch, task, "Succeeded")
	batchPass(t, ws, alertNow.Add(20*time.Minute))
	if count(t, dbURL, `SELECT count(*) FROM alert_batches WHERE id = $1 AND settled_at IS NOT NULL`, batch) != 1 {
		t.Fatal("batch not settled")
	}
	storetest.Exec(t, dbURL, `INSERT INTO alert_batches (created_at, task_id, causes)
		SELECT $1, $2, ARRAY[$3] FROM generate_series(1, $4)`,
		alertNow.Add(25*time.Minute), task, crashCause, store.MaxOpenAlertBatches)
	got := snapshotBatches(t, ws, alertNow.Add(30*time.Minute))
	if len(got) != store.MaxOpenAlertBatches || slices.Contains(got, batch) || !slices.IsSorted(got) || got[0] <= batch {
		t.Fatalf("batches %v, want the newer unsettled ones alone, oldest first", got)
	}
}

// receivedFiling records a command delivery keyed key, received a
// minute before the batch's run ends, in state, and returns its id.
func receivedFiling(t *testing.T, dbURL, key, state string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, received_at, state)
		VALUES ('command', $1, 'command/project', $2, $3) RETURNING id`,
		[]any{key, batchRunEnd.Add(-time.Minute), state}, &id)
	return id
}

// A filing's create-task holds the summary while pending, running or
// ambiguous; a failed one creates nothing more and releases it.
func TestAlertPassFilingStatesHoldingTheSummary(t *testing.T) {
	for _, c := range []struct {
		state string
		holds bool
	}{{"running", true}, {"ambiguous", true}, {"failed", false}} {
		t.Run(c.state, func(t *testing.T) {
			owner, dbURL := storetest.Open(t)
			ws := workerStore(t, owner, dbURL)
			batch, task := newBatch(t, owner, ws, false)
			startBatchRun(t, dbURL, batch, task)
			filing := receivedFiling(t, dbURL, "command/project/gordon/mcp-file_triage_task-r1", "done")
			storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family, state)
				VALUES ($1, 'k', 'create-task', 'p', 'f', $2)`, filing, c.state)
			endBatchRun(t, dbURL, batch, task, "Succeeded")
			batchPass(t, ws, alertNow.Add(20*time.Minute))
			want := 1
			if c.holds {
				want = 0
			}
			if got := notices(t, dbURL, task, notice.AlertSummary); got != want {
				t.Fatalf("summaries %d, want %d", got, want)
			}
			if got := count(t, dbURL, `SELECT count(*) FROM alert_batches WHERE id = $1 AND settled_at IS NOT NULL`,
				batch); got != want {
				t.Fatalf("settled %d, want %d", got, want)
			}
		})
	}
}

// A command whose key only the unescaped underscores would match is no
// triage filing: it holds nothing.
func TestAlertPassIgnoresALookAlikeFiling(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	batch, task := newBatch(t, owner, ws, false)
	startBatchRun(t, dbURL, batch, task)
	receivedFiling(t, dbURL, "command/project/gordon/mcp-file-triage-task-x", "pending")
	endBatchRun(t, dbURL, batch, task, "Succeeded")
	batchPass(t, ws, alertNow.Add(20*time.Minute))
	if notices(t, dbURL, task, notice.AlertSummary) != 1 {
		t.Fatal("summary held by a command that is no triage filing")
	}
}

// A filing received after the run ended is not the run's: it holds
// nothing.
func TestAlertPassIgnoresAFilingReceivedAfterTheRunEnded(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	batch, task := newBatch(t, owner, ws, false)
	startBatchRun(t, dbURL, batch, task)
	storetest.Exec(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, received_at)
		VALUES ('command', 'command/project/gordon/mcp-file_triage_task-r1', 'command/project', $1)`,
		batchRunEnd.Add(time.Minute))
	endBatchRun(t, dbURL, batch, task, "Succeeded")
	batchPass(t, ws, alertNow.Add(20*time.Minute))
	if notices(t, dbURL, task, notice.AlertSummary) != 1 {
		t.Fatal("summary held by a filing received after the run ended")
	}
}

// A limit restart's retry is the batch's newest run: its success
// settles the batch, its summary keyed by its own name.
func TestAlertPassSettlesOnTheRetrysSuccess(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	batch, task := newBatch(t, owner, ws, false)
	startBatchRun(t, dbURL, batch, task)
	endBatchRun(t, dbURL, batch, task, "Failed")
	batchPass(t, ws, alertNow.Add(20*time.Minute))
	retry := batchRunName(batch, task) + "-r1"
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, project, inbox_id, identity, profile, state, phase,
			task_exists, created_at, updated_at)
		SELECT $1, family, project, inbox_id, identity, profile, 'finished', 'Succeeded', true,
			created_at + interval '1 minute', $3
		FROM runs WHERE name = $2`, retry, batchRunName(batch, task), batchRunEnd.Add(10*time.Minute))
	out := batchPass(t, ws, alertNow.Add(30*time.Minute))
	if count(t, dbURL, `SELECT count(*) FROM alert_batches WHERE id = $1 AND settled_at IS NOT NULL`, batch) != 1 {
		t.Fatal("batch not settled by its retry's success")
	}
	wantKey := "gordon/alert-summary/" + strconv.FormatInt(batch, 10) + "/" + retry
	if len(out.Notices) == 0 || out.Notices[0].Key != wantKey {
		t.Fatalf("notices %+v, want the summary keyed %q first", out.Notices, wantKey)
	}
	if notices(t, dbURL, task, notice.AlertSummary) != 2 || taskStatus(t, dbURL, task) != "done" {
		t.Fatalf("want both runs' summaries and the batch closed, task %s", taskStatus(t, dbURL, task))
	}
}
