package run

import "testing"

// planRequestCodes are PlanRequestCode's expectations, the first 8 hex
// digits of `printf '%s' <request> | sha256sum`.
var planRequestCodes = map[string]string{
	"web-abc": "a9423c4f",
	"web-def": "20403bfa",
}

// TestPlanRequestCode: the code is the first 8 hex digits of the
// request's SHA-256, and two requests have two codes.
func TestPlanRequestCode(t *testing.T) {
	for request, want := range planRequestCodes {
		if got := PlanRequestCode(request); got != want {
			t.Errorf("PlanRequestCode(%q) = %q, want %q", request, got, want)
		}
	}
}

// TestPlanRunName: a plan run is named
// grdn-<Gordon id>-<project>-plan-<request code>, one per request, and
// pushes no branch.
func TestPlanRunName(t *testing.T) {
	id := Identity{Family: TaskPlan, Project: "hollingsworth", TaskID: 12, GordonTaskID: 7, PlanRequest: "web-abc"}
	if got, want := id.Name(), "grdn-7-hollingsworth-plan-a9423c4f"; got != want {
		t.Errorf("Name = %q, want %q", got, want)
	}
	if got := id.Branch(); got != "" {
		t.Errorf("Branch = %q, want none", got)
	}
	other := id
	other.PlanRequest = "web-def"
	if got, want := other.Name(), "grdn-7-hollingsworth-plan-20403bfa"; got != want {
		t.Errorf("another request's Name = %q, want %q", got, want)
	}
}
