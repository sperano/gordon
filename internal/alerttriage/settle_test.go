package alerttriage

import (
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

const (
	batchID   = 7
	batchTask = 500
	batchRun  = "grdn-500-hollingsworth-triage-b7"
	web       = "https://gordon.example"
)

var batchMade = now.Add(-time.Hour)

// openBatch is batch batchID over causes, its run finished (failed
// when failed) with nothing pending.
func openBatch(failed bool, causes ...string) store.AlertBatchState {
	return store.AlertBatchState{ID: batchID, Task: batchTask, TaskID: batchTask, CreatedAt: batchMade, Causes: causes,
		Run: &store.AlertBatchRun{Name: batchRun, Finished: true, Failed: failed, EndedAt: now.Add(-time.Minute)}}
}

func ref(id int64, project string, closed bool) store.AlertTaskRef {
	return store.AlertTaskRef{ID: id, Key: id, Project: project, Title: "task " + project, Closed: closed}
}

// found is task t holding cause, created at made.
func found(cause string, t store.AlertTaskRef, made time.Time) store.AlertFoundTask {
	return store.AlertFoundTask{Cause: cause, Task: t, CreatedAt: made}
}

func settled(batches ...store.AlertBatchState) Planned {
	s := settings()
	s.Web = web
	snap := snapshot()
	snap.Batches = batches
	return Plan(s, snap)
}

func summaryKey() string { return "gordon/alert-summary/7/" + batchRun }

const doneKey = "gordon/alert-batch-done/7"

func noticeKeys(p Planned) []string {
	var keys []string
	for _, n := range p.Notices {
		keys = append(keys, n.Key)
	}
	return keys
}

// A task the run filed for a cause, in another project, and an older
// open one holding another cause are both linked; the summary names
// each cause's outcome, nothing filed included.
func TestABatchLinksWhatItsRunFiledAndFoundOpen(t *testing.T) {
	b := openBatch(false, crash, down, disk)
	b.Found = []store.AlertFoundTask{
		found(crash, ref(601, "gordon", false), batchMade.Add(time.Minute)),
		found(down, ref(400, "hollingsworth", false), batchMade.Add(-time.Hour)),
		// An older closed task is history, not this run's.
		found(disk, ref(300, "puckdb", true), batchMade.Add(-2*time.Hour)),
	}
	p := settled(b)
	want := []store.AlertLink{{Task: batchTask, Other: 601}, {Task: batchTask, Other: 400}}
	if !slices.Equal(p.Links, want) {
		t.Fatalf("links %+v, want %+v", p.Links, want)
	}
	if !slices.Equal(p.Settle, []int64{batchID}) || len(p.Close) != 0 {
		t.Fatalf("settle %v close %v, want settled and open while its tasks are", p.Settle, p.Close)
	}
	wantBody := notice.AlertSummaryText(web, false, []notice.AlertCauseOutcome{
		{Cause: crash, Filed: []notice.AlertBatchTask{{ID: 601, Project: "gordon", Title: "task gordon"}}},
		{Cause: down, Open: []notice.AlertBatchTask{{ID: 400, Project: "hollingsworth", Title: "task hollingsworth"}}},
		{Cause: disk},
	})
	if len(p.Notices) != 1 || p.Notices[0] != (store.AlertNotice{Task: batchTask, Kind: notice.AlertSummary,
		Key: summaryKey(), Body: wantBody}) {
		t.Fatalf("notices %+v, want the summary alone", p.Notices)
	}
}

// A task filed during the run is linked at once, before the run ends;
// the summary waits for the run.
func TestABatchLinksWhileItsRunIsLive(t *testing.T) {
	b := openBatch(false, crash)
	b.Run.Finished, b.Live = false, true
	b.Found = []store.AlertFoundTask{found(crash, ref(601, "gordon", false), batchMade.Add(time.Minute))}
	p := settled(b)
	if !slices.Equal(p.Links, []store.AlertLink{{Task: batchTask, Other: 601}}) {
		t.Fatalf("links %+v, want the filed task linked", p.Links)
	}
	if len(p.Notices) != 0 || len(p.Settle) != 0 || len(p.Close) != 0 {
		t.Fatalf("plan %+v, want no summary, settle or close while the run is live", p.AlertPlan)
	}
}

func TestATaskLinkedAlreadyIsNotLinkedAgain(t *testing.T) {
	b := openBatch(false, crash)
	filedTask := ref(601, "gordon", false)
	b.Found = []store.AlertFoundTask{found(crash, filedTask, batchMade.Add(time.Minute))}
	b.Linked = []store.AlertTaskRef{filedTask}
	if p := settled(b); len(p.Links) != 0 {
		t.Fatalf("links %+v, want none", p.Links)
	}
}

// The summary waits while a filing received before the run ended is
// still to create its task.
func TestTheSummaryWaitsForPendingFilings(t *testing.T) {
	b := openBatch(false, crash)
	b.FilingsPending = true
	if p := settled(b); len(p.Notices) != 0 || len(p.Settle) != 0 || len(p.Close) != 0 {
		t.Fatalf("plan %+v, want nothing while a filing is pending", p.AlertPlan)
	}
}

// Another run of the batch task live (the owner's follow-up) holds the
// summary and the close.
func TestALiveRunHoldsTheSummaryAndTheClose(t *testing.T) {
	b := openBatch(false, crash)
	b.Live = true
	if p := settled(b); len(p.Notices) != 0 || len(p.Close) != 0 {
		t.Fatalf("plan %+v, want nothing while a run is live", p.AlertPlan)
	}
	b.Settled, b.Linked = true, []store.AlertTaskRef{ref(601, "gordon", true)}
	if p := settled(b); len(p.Close) != 0 {
		t.Fatalf("close %v, want none while a run is live", p.Close)
	}
}

func TestABatchWithNoRunRecordedOnlyLinks(t *testing.T) {
	b := openBatch(false, crash)
	b.Run = nil
	b.Found = []store.AlertFoundTask{found(crash, ref(601, "gordon", false), batchMade.Add(time.Minute))}
	p := settled(b)
	if !slices.Equal(p.Links, []store.AlertLink{{Task: batchTask, Other: 601}}) {
		t.Fatalf("links %+v, want the found task linked", p.Links)
	}
	if len(p.Notices) != 0 || len(p.Settle) != 0 || len(p.Close) != 0 {
		t.Fatalf("plan %+v, want no summary, settle or close before its run", p.AlertPlan)
	}
}

func TestABatchThatFiledNothingClosesWhenItsRunEnds(t *testing.T) {
	p := settled(openBatch(false, crash))
	if !slices.Equal(noticeKeys(p), []string{summaryKey(), doneKey}) {
		t.Fatalf("notices %v, want the summary then the close notice", noticeKeys(p))
	}
	if p.Notices[1].Kind != notice.AlertBatchDone || p.Notices[1].Body != notice.AlertBatchDoneText(true) ||
		p.Notices[1].Task != batchTask {
		t.Fatalf("close notice %+v, want the nothing-filed text", p.Notices[1])
	}
	if p.Notices[0].Body != notice.AlertSummaryText(web, false, []notice.AlertCauseOutcome{{Cause: crash}}) {
		t.Fatalf("summary %q, want nothing filed", p.Notices[0].Body)
	}
	if !slices.Equal(p.Settle, []int64{batchID}) || !slices.Equal(p.Close, []int64{batchTask}) {
		t.Fatalf("settle %v close %v, want the batch settled and closed", p.Settle, p.Close)
	}
}

// A failed run's batch gets its summary and stays open, unsettled, even
// with nothing filed, and with every linked task closed.
func TestAFailedRunsBatchStaysOpen(t *testing.T) {
	b := openBatch(true, crash)
	p := settled(b)
	wantBody := notice.AlertSummaryText(web, true, []notice.AlertCauseOutcome{{Cause: crash}})
	if len(p.Notices) != 1 || p.Notices[0].Key != summaryKey() || p.Notices[0].Body != wantBody {
		t.Fatalf("notices %+v, want the failed run's summary alone", p.Notices)
	}
	if len(p.Settle) != 0 || len(p.Close) != 0 {
		t.Fatalf("settle %v close %v, want neither after a failed run", p.Settle, p.Close)
	}
	b.Linked = []store.AlertTaskRef{ref(601, "gordon", true)}
	if p := settled(b); len(p.Close) != 0 {
		t.Fatalf("close %v, want none after a failed run", p.Close)
	}
}

// A retry of the failed run that succeeds has a summary of its own and
// settles the batch.
func TestARetrySucceedingSettlesTheBatch(t *testing.T) {
	b := openBatch(false, crash)
	b.Run.Name = batchRun + "-retry1"
	b.Found = []store.AlertFoundTask{found(crash, ref(601, "gordon", false), batchMade.Add(time.Minute))}
	p := settled(b)
	if !slices.Equal(noticeKeys(p), []string{summaryKey() + "-retry1"}) || !slices.Equal(p.Settle, []int64{batchID}) {
		t.Fatalf("notices %v settle %v, want the retry's summary and the batch settled", noticeKeys(p), p.Settle)
	}
}

func TestASettledBatchClosesOnceEveryLinkedTaskIsClosed(t *testing.T) {
	b := openBatch(false, crash, down)
	b.Settled = true
	b.Linked = []store.AlertTaskRef{ref(601, "gordon", true), ref(602, "puckdb", false)}
	if p := settled(b); len(p.Close) != 0 || len(p.Notices) != 0 {
		t.Fatalf("plan %+v, want nothing while a linked task is open", p.AlertPlan)
	}
	b.Linked[1].Closed = true
	p := settled(b)
	if !slices.Equal(p.Close, []int64{batchTask}) || !slices.Equal(noticeKeys(p), []string{doneKey}) ||
		p.Notices[0].Body != notice.AlertBatchDoneText(false) {
		t.Fatalf("plan %+v, want the batch closed with the all-closed notice", p.AlertPlan)
	}
	if len(p.Settle) != 0 || len(p.Links) != 0 {
		t.Fatalf("settle %v links %v, want none for a settled batch", p.Settle, p.Links)
	}
}

// A batch task carrying the no-agent label settles but never closes,
// with nothing filed or with every linked task closed.
func TestANoAgentBatchIsNeverClosed(t *testing.T) {
	s := settings()
	s.NoAgentLabel = "no-agent"
	b := openBatch(false, crash)
	b.Labels = []string{"no-agent"}
	snap := snapshot()
	snap.Batches = []store.AlertBatchState{b}
	p := Plan(s, snap)
	if !slices.Equal(noticeKeys(p), []string{summaryKey()}) || !slices.Equal(p.Settle, []int64{batchID}) || len(p.Close) != 0 {
		t.Fatalf("plan %+v, want the summary and the batch settled, not closed", p.AlertPlan)
	}
	b.Settled, b.Linked = true, []store.AlertTaskRef{ref(601, "gordon", true)}
	snap.Batches = []store.AlertBatchState{b}
	if p := Plan(s, snap); len(p.Close) != 0 || len(p.Notices) != 0 {
		t.Fatalf("plan %+v, want nothing for a held settled batch", p.AlertPlan)
	}
}

// A batch settled while held, with nothing linked, closes with the
// nothing-filed notice once the label is gone.
func TestAHeldBatchWithNoLinkClosesOnceUnheld(t *testing.T) {
	s := settings()
	s.NoAgentLabel = "no-agent"
	b := openBatch(false, crash)
	b.Settled, b.Labels = true, []string{"no-agent"}
	snap := snapshot()
	snap.Batches = []store.AlertBatchState{b}
	if p := Plan(s, snap); len(p.Close) != 0 || len(p.Notices) != 0 {
		t.Fatalf("plan %+v, want nothing while held", p.AlertPlan)
	}
	b.Labels = nil
	snap.Batches = []store.AlertBatchState{b}
	p := Plan(s, snap)
	if !slices.Equal(p.Close, []int64{batchTask}) || !slices.Equal(noticeKeys(p), []string{doneKey}) ||
		p.Notices[0].Body != notice.AlertBatchDoneText(true) || len(p.Settle) != 0 {
		t.Fatalf("plan %+v, want the batch closed with the nothing-filed notice", p.AlertPlan)
	}
}

// A task created at the batch's own time is one its run filed, not one
// found open.
func TestATaskCreatedWithTheBatchCountsAsFiled(t *testing.T) {
	b := openBatch(false, crash)
	b.Found = []store.AlertFoundTask{found(crash, ref(601, "gordon", false), batchMade)}
	p := settled(b)
	want := notice.AlertSummaryText(web, false, []notice.AlertCauseOutcome{
		{Cause: crash, Filed: []notice.AlertBatchTask{{ID: 601, Project: "gordon", Title: "task gordon"}}}})
	if len(p.Notices) != 1 || p.Notices[0].Body != want {
		t.Fatalf("notices %+v, want the task listed as filed", p.Notices)
	}
}

// A settled batch links nothing more: a task filed later for one of its
// causes belongs to a later run.
func TestASettledBatchLinksNothingMore(t *testing.T) {
	b := openBatch(false, crash)
	b.Settled = true
	b.Linked = []store.AlertTaskRef{ref(601, "gordon", false)}
	b.Found = []store.AlertFoundTask{found(crash, ref(700, "gordon", false), now)}
	if p := settled(b); len(p.Links) != 0 {
		t.Fatalf("links %+v, want none", p.Links)
	}
}

// A run whose filed tasks are all closed by its end settles and closes
// in one pass, with the all-closed notice.
func TestABatchWhoseFiledTasksClosedAlreadyClosesWhenItsRunEnds(t *testing.T) {
	b := openBatch(false, crash)
	b.Found = []store.AlertFoundTask{found(crash, ref(601, "gordon", true), batchMade.Add(time.Minute))}
	p := settled(b)
	if !slices.Equal(p.Links, []store.AlertLink{{Task: batchTask, Other: 601}}) ||
		!slices.Equal(noticeKeys(p), []string{summaryKey(), doneKey}) || p.Notices[1].Body != notice.AlertBatchDoneText(false) ||
		!slices.Equal(p.Close, []int64{batchTask}) {
		t.Fatalf("plan %+v, want the closed filed task linked, the summary and the close", p.AlertPlan)
	}
}
