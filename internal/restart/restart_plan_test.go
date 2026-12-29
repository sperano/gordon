package restart

import (
	"context"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// TestALimitStoppedPlanRunIsNeverRestarted: a plan run's stop is decided
// LimitNone with no restart run, while the same stop of an implementation
// run is restarted.
func TestALimitStoppedPlanRunIsNeverRestarted(t *testing.T) {
	const planName, implName = "grdn-5-gordon-plan-abcd1234", "grdn-6-gordon-impl-opus"
	reset := now.Add(-time.Hour)
	planRun := implRun(planName, 9, 5, 0)
	planRun.Identity.Family = run.TaskPlan
	st := &fakeStore{failed: []store.FailedRun{planRun, implRun(implName, 10, 6, 0)}}
	r, _ := reaper(st, []kelos.Task{
		stopTask(planName, 9, implLabels("5"), "", reset),
		stopTask(implName, 10, implLabels("6"), "", reset),
	})
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.decisions) != 2 {
		t.Fatalf("decisions %+v, want 2", st.decisions)
	}
	byName := map[string]decision{}
	for _, d := range st.decisions {
		byName[d.name] = d
	}
	if d := byName[planName]; d.mark != store.LimitNone || d.restart != nil {
		t.Errorf("plan run decision %+v, want %s with no restart", d, store.LimitNone)
	}
	if d := byName[implName]; d.mark != store.LimitRestarted || d.restart == nil {
		t.Errorf("implementation run decision %+v, want %s with a restart", d, store.LimitRestarted)
	}
}
