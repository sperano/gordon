package webapi

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// revisions are a plan's first n revisions.
func revisions(n int) []store.PlanRevisionRecord {
	out := make([]store.PlanRevisionRecord, n)
	for i := range out {
		out[i].Revision = i + 1
	}
	return out
}

// planEvent is the event plan of latest and approved, with a planning
// state and time when state is not "".
func planEvent(latest, approved int, applied bool, state string, at time.Time) string {
	planning := "null"
	if state != "" {
		planning = `"` + at.UTC().Format(time.RFC3339Nano) + `"`
	}
	return fmt.Sprintf("event: plan\ndata: {\"latest\":%d,\"approved\":%d,\"applied\":%t,"+
		"\"planningState\":%q,\"planningAt\":%s}\n\n", latest, approved, applied, state, planning)
}

// TestStreamSendsThePlanAsItChanges: a planned task's stream opens with
// its plan, then sends it again only when a revision, the planning or
// the approval changed it, the task's status unchanged throughout.
func TestStreamSendsThePlanAsItChanges(t *testing.T) {
	s := streamStore()
	waiting := stamp.Add(time.Minute)
	s.Plans = map[int64]store.TaskPlan{streamKey: {Revisions: revisions(1),
		Planning: &store.PlanningRecord{State: route.PlanningReady, UpdatedAt: stamp}}}
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	d.tick() // nothing new: nothing sent
	s.Lock()
	p := s.Plans[streamKey]
	p.Planning = &store.PlanningRecord{State: route.PlanningWaiting, UpdatedAt: waiting}
	s.Plans[streamKey] = p
	s.Unlock()
	d.tick()
	s.Lock()
	p.Revisions = revisions(2)
	s.Plans[streamKey] = p
	s.Unlock()
	d.tick()
	s.Lock()
	p.Approval = &store.PlanApprovalRecord{Revision: 2, Applied: true}
	s.Plans[streamKey] = p
	s.Unlock()
	d.tick()
	want := retry + taskEvent("RUNNING") + planEvent(1, 0, false, route.PlanningReady, stamp) +
		planEvent(1, 0, false, route.PlanningWaiting, waiting) + planEvent(2, 0, false, route.PlanningWaiting, waiting) +
		planEvent(2, 2, true, route.PlanningWaiting, waiting)
	if got := d.close(); got != want {
		t.Fatalf("stream\n%q\nwant\n%q", got, want)
	}
}

// TestStreamSendsNoPlanUntilTheTaskHasOne: a task without a plan or
// planning opens without event plan; its first revision sends one.
func TestStreamSendsNoPlanUntilTheTaskHasOne(t *testing.T) {
	s := streamStore()
	d := open(t, newAPI(s, nil), "/api/tasks/1/events", "")
	d.idle()
	d.tick()
	s.Lock()
	s.Plans = map[int64]store.TaskPlan{streamKey: {Revisions: revisions(1)}}
	s.Unlock()
	d.tick()
	if got, want := d.close(), retry+taskEvent("RUNNING")+planEvent(1, 0, false, "", time.Time{}); got != want {
		t.Fatalf("stream\n%q\nwant\n%q", got, want)
	}
}

// TestStreamClosesOnAFailedPlanRead: a failed plan read ends the stream
// and is logged, at its first read as at a later one.
func TestStreamClosesOnAFailedPlanRead(t *testing.T) {
	for name, atOpen := range map[string]bool{"open": true, "poll": false} {
		var logs bytes.Buffer
		s := streamStore()
		if atOpen {
			s.Fail = map[string]error{"PlanStampOf": errors.New("connection reset")}
		}
		d := open(t, newAPI(s, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: noTime}))),
			"/api/tasks/1/events", "")
		if !atOpen {
			d.idle()
			s.Lock()
			s.Fail = map[string]error{"PlanStampOf": errors.New("connection reset")}
			s.Unlock()
			if d.tick() {
				t.Fatalf("%s: stream still open after a failed plan read", name)
			}
		}
		if got, want := d.ended(), retry+taskEvent("RUNNING"); got != want {
			t.Errorf("%s: stream %q, want %q", name, got, want)
		}
		if want := "level=WARN msg=\"event stream read failed\" error=\"connection reset\"\n"; logs.String() != want {
			t.Errorf("%s: log %q, want %q", name, logs.String(), want)
		}
	}
}
