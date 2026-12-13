package fonderieimport

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

func TestDifferencesNamesEachDifferingColumnInTheTablesOrder(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Minute)
	base := store.ImageBuild{ID: "a", Image: "i", Environment: "e", Kind: store.BuildManual, Ref: "r",
		State: store.BuildSucceeded, RequestedBy: "eric", Source: store.BuildSourceAPI, CreatedAt: t0, Attempt: 1}
	if d := differences(base, base); d != nil {
		t.Fatalf("same build differs in %v", d)
	}
	other := base
	other.CreatedAt = t0.In(time.FixedZone("x", 3600))
	other.Attempt = 0 // stored as 1
	if d := differences(base, other); d != nil {
		t.Fatalf("same instant in another zone and attempt 0 differ in %v", d)
	}
	other = store.ImageBuild{ID: "a", Image: "j", Environment: "f", Kind: store.BuildBranchHead, Ref: "s",
		Branch: "b", SHA: "c", State: store.BuildFailed, RequestedBy: "x", Source: store.BuildSourcePush,
		NotBefore: &t0, CreatedAt: t1, StartedAt: &t0, FinishedAt: &t0, TaskName: "n", TaskUID: "u", Attempt: 2,
		Result: json.RawMessage(`{}`), Reason: "why", FirstSeenAt: &t0, MergedIDs: []string{"m"}, CancelledBy: "y"}
	want := []string{"image", "environment", "kind", "ref", "branch", "sha", "state", "requested_by", "source",
		"not_before", "created_at", "started_at", "finished_at", "task_name", "task_uid", "attempt", "result",
		"reason", "first_seen_at", "merged_ids", "cancelled_by"}
	if d := differences(base, other); !slices.Equal(d, want) {
		t.Fatalf("differences %v, want %v", d, want)
	}
	withTime := base
	withTime.FinishedAt = &t1
	other = base
	other.FinishedAt = &t0
	if d := differences(withTime, other); !slices.Equal(d, []string{"finished_at"}) {
		t.Fatalf("differences %v, want finished_at", d)
	}
}
