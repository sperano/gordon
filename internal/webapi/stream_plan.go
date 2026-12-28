package webapi

import (
	"context"
	"encoding/json"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// Plan is an event plan's data: what changed on the task's plan or its
// planning, which the task's summary and transcript need not show (a
// plan's second revision leaves the task's status and thread as they
// were), so the page reads its plan again.
type Plan struct {
	Latest        int        `json:"latest"`
	Approved      int        `json:"approved"`
	Applied       bool       `json:"applied"`
	PlanningState string     `json:"planningState"`
	PlanningAt    *time.Time `json:"planningAt"`
}

// planOf is stamp as an event's data.
func planOf(stamp store.PlanStamp) Plan {
	p := Plan{Latest: stamp.Latest, Approved: stamp.Approved, Applied: stamp.Applied,
		PlanningState: stamp.PlanningState}
	if stamp.PlanningAt != nil {
		at := stamp.PlanningAt.UTC()
		p.PlanningAt = &at
	}
	return p
}

// sendPlan sends the task's plan stamp when it changed since the last
// sent, and returns how many it sent (0 or 1). On a stream's first read
// a task without a plan or planning sends nothing: the page read it
// just before.
func (s *stream) sendPlan(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, streamReadTimeout)
	defer cancel()
	stamp, err := s.api.cfg.Store.PlanStampOf(ctx, s.key)
	if err != nil {
		return 0, err
	}
	b, err := json.Marshal(planOf(stamp))
	if err != nil {
		return 0, err
	}
	if s.plan == nil && stamp == (store.PlanStamp{}) {
		s.plan = b
		return 0, nil
	}
	if string(b) == string(s.plan) {
		return 0, nil
	}
	if err := s.write("event: " + EventPlan + "\ndata: " + string(b) + "\n\n"); err != nil {
		return 0, err
	}
	s.plan = b
	return 1, nil
}
