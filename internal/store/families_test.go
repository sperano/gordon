package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestRunReadsNameLegacyFamiliesByTheirCurrentNames: a run stored before
// the task families were renamed (family column and identity alike)
// reads under the current name, for the lifecycle, the submitter and
// the web app.
func TestRunReadsNameLegacyFamiliesByTheirCurrentNames(t *testing.T) {
	s, dbURL := storetest.Open(t)
	inbox := seedInboxRow(t, dbURL, "seed/runs")
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, request_key, inbox_id, identity, profile, state)
		VALUES ('vik-7-vigie-discuss-opus', 'vikunja-discuss', 'r', $1,
			jsonb_build_object('family', 'vikunja-discuss', 'task_id', 7), '{}', 'active')`, inbox)
	info, err := s.RunInfo(ctx, "vik-7-vigie-discuss-opus")
	if err != nil || info.Family != run.TaskDiscuss || info.Identity.Family != run.TaskDiscuss {
		t.Errorf("RunInfo = %+v, %v; want task-discuss", info, err)
	}
	sub, err := s.RunToSubmit(ctx, "vik-7-vigie-discuss-opus")
	if err != nil || sub.Family != run.TaskDiscuss {
		t.Errorf("RunToSubmit = %+v, %v; want task-discuss", sub, err)
	}
	views, err := s.TaskRuns(ctx, 7)
	if err != nil || len(views) != 1 || views[0].Family != string(run.TaskDiscuss) {
		t.Errorf("TaskRuns = %+v, %v; want one task-discuss run", views, err)
	}
}
