package tasksync

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// testChoices are a deployment's cores and memory choices.
var testChoices = Choices{Cores: map[string]int{"cores:4": 4, "kelos:cores:4": 4, "cores:8": 8},
	Memory: map[string]string{"memory:16": "16Gi"}}

// TestFillTakesTheOneConfiguredLabel: a row's choice is the one label of
// its map the task carries; none, or two (aliases included), leave it
// empty, as does a label repeated (one label still).
func TestFillTakesTheOneConfiguredLabel(t *testing.T) {
	cases := []struct {
		name          string
		labels        []string
		cores, memory string
	}{
		{"no label", nil, "", ""},
		{"unconfigured labels", []string{"bug", "cores:16"}, "", ""},
		{"one of each", []string{"bug", "cores:8", "memory:16"}, "cores:8", "memory:16"},
		{"repeated label", []string{"cores:8", "cores:8"}, "cores:8", ""},
		{"two values", []string{"cores:4", "cores:8", "memory:16"}, "", "memory:16"},
		{"two aliases", []string{"cores:4", "kelos:cores:4"}, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var row store.TaskRow
			testChoices.fill(&row, event.Task{Labels: tc.labels})
			if row.Cores != tc.cores || row.Memory != tc.memory {
				t.Fatalf("cores %q memory %q, want %q %q", row.Cores, row.Memory, tc.cores, tc.memory)
			}
		})
	}
}

// TestPassFillsChoicesFromLabels: the pass hands the store each row's
// choices from its labels; without configured choices it hands none.
func TestPassFillsChoicesFromLabels(t *testing.T) {
	cfg := profile.Defaults()
	cfg.Projects = []profile.Project{{Name: "hollingsworth", VikunjaID: hollingsworthID}}
	listed := []event.Task{{ID: 1, ProjectID: hollingsworthID, Title: "big", Labels: []string{"cores:8", "memory:16"}}}
	for _, tc := range []struct {
		name          string
		choices       Choices
		cores, memory string
	}{
		{"configured", testChoices, "cores:8", "memory:16"},
		{"none configured", Choices{}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeStore{}
			s, _ := syncer(&fakeVikunja{listed: listed}, st, cfg)
			s.Choices = tc.choices
			if err := s.Once(ctx); err != nil {
				t.Fatal(err)
			}
			if len(st.rows) != 1 || st.rows[0].Cores != tc.cores || st.rows[0].Memory != tc.memory {
				t.Fatalf("rows %+v, want cores %q memory %q", st.rows, tc.cores, tc.memory)
			}
		})
	}
}
