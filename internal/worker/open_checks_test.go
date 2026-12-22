package worker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/store"
)

// checkRecords records each RecordUnfinishedChecks, failing with err.
type checkRecords struct {
	got []string
	err error
}

func (c *checkRecords) RecordUnfinishedChecks(_ context.Context, repo string, number int, head string,
	checks []store.UnfinishedCheck) error {
	c.got = append(c.got, fmt.Sprintf("%s#%d@%s %v", repo, number, head, checks))
	return c.err
}

// TestReadinessRecordsUnfinishedChecks: a candidate's read records the
// checks whose latest run is unfinished and has a start, in the order
// first named; a pull request no longer a candidate records none.
func TestReadinessRecordsUnfinishedChecks(t *testing.T) {
	started := rdNow.Add(-2 * time.Hour)
	f := &readinessFakes{runs: []event.CheckRun{
		{ID: 1, Name: "test", Status: "in_progress", StartedAt: started},
		{ID: 3, Name: "review/pr-challenger", Status: "in_progress", StartedAt: started},
		{ID: 2, Name: "test", Status: event.CheckRunCompleted, StartedAt: started},
		{ID: 4, Name: "lint", Status: "queued"},
		{ID: 5, Name: "", Status: "in_progress", StartedAt: started}}}
	closed := candidatePR(5, rdHead)
	closed.State = "closed"
	rec := &checkRecords{}
	r := readinessReader(f, profiletest.Defaults(), candidatePR(4, rdHead), closed)
	r.Readiness.Checks = rec
	for _, n := range []int{4, 5} {
		if _, err := r.Read(context.Background(), readinessEvent(n), replay.Ledger{}); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		fmt.Sprintf("%s#4@%s %v", rdRepo, rdHead, []store.UnfinishedCheck{{Name: "review/pr-challenger", Started: started}}),
		fmt.Sprintf("%s#5@%s %v", rdRepo, rdHead, []store.UnfinishedCheck(nil))}
	if !reflect.DeepEqual(rec.got, want) {
		t.Errorf("recorded %v, want %v", rec.got, want)
	}
}

// TestReadinessReadSurvivesAFailedCheckRecord: the record feeds a metric
// only: its failure is logged and the read goes on.
func TestReadinessReadSurvivesAFailedCheckRecord(t *testing.T) {
	f := &readinessFakes{}
	var logs bytes.Buffer
	r := readinessReader(f, profiletest.Defaults(), candidatePR(4, rdHead))
	r.Readiness.Checks = &checkRecords{err: errors.New("db down")}
	r.Log = logging.New(&logs, slog.LevelDebug)
	st, err := r.Read(context.Background(), readinessEvent(4), replay.Ledger{})
	if err != nil || !st.ReadinessRead {
		t.Fatalf("state %+v, %v; want the readiness read", st, err)
	}
	if line := logs.String(); !strings.Contains(line, `"msg":"unfinished check runs not recorded"`) ||
		!strings.Contains(line, `"error":"db down"`) || !strings.Contains(line, `"pr":4`) {
		t.Errorf("log %q, want the failed record", line)
	}
}

// TestReadinessFailedCheckReadClearsUnfinishedChecks: a failed check
// read records none, so the rows of an earlier read, which may have
// completed since, stop counting as open.
func TestReadinessFailedCheckReadClearsUnfinishedChecks(t *testing.T) {
	started := rdNow.Add(-2 * time.Hour)
	f := &readinessFakes{runs: []event.CheckRun{{ID: 1, Name: "test", Status: "in_progress", StartedAt: started}},
		failOn: "checks " + rdRepo + "@" + rdHead}
	rec := &checkRecords{}
	r := readinessReader(f, profiletest.Defaults(), candidatePR(4, rdHead))
	r.Readiness.Checks = rec
	if _, err := r.Read(context.Background(), readinessEvent(4), replay.Ledger{}); err == nil ||
		err.Error() != "readiness of "+rdRepo+"#4: checks "+rdRepo+"@"+rdHead+" down" {
		t.Fatalf("Read = %v, want the failed check read", err)
	}
	want := []string{fmt.Sprintf("%s#4@%s %v", rdRepo, rdHead, []store.UnfinishedCheck(nil))}
	if !reflect.DeepEqual(rec.got, want) {
		t.Errorf("recorded %v, want %v", rec.got, want)
	}
}
