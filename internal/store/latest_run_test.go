package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store/storetest"
)

// TestLatestTaskRunPrefersTheActiveRun: the run scoping an agent call's
// derived request id is the task's newest active run of a task family
// (the caller's), not a newer one that already ended nor another
// family's; with none active, the newest; "" with none.
func TestLatestTaskRunPrefersTheActiveRun(t *testing.T) {
	s, dbURL := storetest.Open(t)
	latest := func(want string) {
		t.Helper()
		if got, err := s.LatestTaskRun(ctx, 5); err != nil || got != want {
			t.Fatalf("LatestTaskRun = %q, %v; want %q", got, err, want)
		}
	}
	latest("")
	seedResponder(t, dbURL, "impl", "vikunja-implement", 5, "active", "")
	seedResponder(t, dbURL, "fu-ended", "vikunja-followup", 5, "finished", "")
	seedResponder(t, dbURL, "steps", "post-merge-steps", 5, "active", "")
	seedResponder(t, dbURL, "other-task", "vikunja-implement", 6, "active", "")
	latest("impl")
	storetest.Exec(t, dbURL, `UPDATE runs SET state = 'finished' WHERE name = 'impl'`)
	latest("fu-ended")
}
