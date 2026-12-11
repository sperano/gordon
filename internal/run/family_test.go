package run

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestParseFamily(t *testing.T) {
	cases := map[string]Family{
		"vikunja-implement":        TaskImplement,
		"vikunja-discuss":          TaskDiscuss,
		"vikunja-followup":         TaskFollowUp,
		"vikunja-followup-answer":  TaskFollowUpAnswer,
		"vikunja-followup-discuss": TaskFollowUpDiscuss,
		"vikunja-wake":             TaskWake,
		"vikunja-wake-discuss":     TaskWakeDiscuss,
		"vikunja-ops":              "task-ops",
		"vikunja-aws-apply":        "task-aws-apply",
		"vikunja-ansible-apply":    "task-ansible-apply",
		"task-implement":           TaskImplement,
		"vikunja-chain":            VikunjaChain,
		"pr-review":                PRReview,
		"unknown":                  "unknown",
	}
	for name, want := range cases {
		if got := ParseFamily(name); got != want {
			t.Errorf("ParseFamily(%q) = %q, want %q", name, got, want)
		}
	}
	if !IsLegacyFamily("vikunja-followup") || IsLegacyFamily("task-followup") || IsLegacyFamily("vikunja-chain") {
		t.Error("IsLegacyFamily: only an old task family name is legacy")
	}
}

// TestFamilyJSON: a stored identity naming a legacy family decodes as
// the current one, as a map key too, and encodes with the new name.
func TestFamilyJSON(t *testing.T) {
	var id Identity
	if err := json.Unmarshal([]byte(`{"family":"vikunja-implement","task_id":3}`), &id); err != nil {
		t.Fatal(err)
	}
	if id.Family != TaskImplement || id.Name() != "vik-3--impl-" {
		t.Errorf("decoded %+v, name %q", id, id.Name())
	}
	var m map[Family]int
	if err := json.Unmarshal([]byte(`{"vikunja-wake":1,"pr-review":2}`), &m); err != nil {
		t.Fatal(err)
	}
	if m[TaskWake] != 1 || m[PRReview] != 2 || len(m) != 2 {
		t.Errorf("decoded map %v", m)
	}
	out, err := json.Marshal(Identity{Family: TaskWake})
	if err != nil || string(out) != `{"family":"task-wake"}` {
		t.Errorf("encoded %s, %v", out, err)
	}
}

func TestFamilyNames(t *testing.T) {
	got := FamilyNames([]Family{TaskImplement, PRReview, TaskWake})
	want := []string{"task-implement", "pr-review", "task-wake", "vikunja-implement", "vikunja-wake"}
	if !slices.Equal(got, want) {
		t.Errorf("FamilyNames = %q, want %q", got, want)
	}
}
