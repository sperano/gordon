package lifecycle

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/worker"
)

// trustedAutoMergeID is the fake's auto-merge label as the trusted
// creator made it (board); untrustedAutoMergeID the same title by
// another user.
const (
	trustedAutoMergeID   = 5
	untrustedAutoMergeID = 6
)

func labelIDs(t Task) []int64 {
	var out []int64
	for _, l := range t.Labels {
		out = append(out, l.ID)
	}
	return out
}

// TestCreateTaskAddsTheTrustedAutoMergeLabel: an auto-merge task carries
// the auto-merge label its trusted creator made, never another user's of
// the same title; a second run writes nothing.
func TestCreateTaskAddsTheTrustedAutoMergeLabel(t *testing.T) {
	f, ex, _, _ := typedWorld(t)
	spec := typedSpec()
	spec.AutoMergeLabel = "auto-merge"
	a := specAction(t, spec)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	task := createdTask(t, f)
	ids := labelIDs(task)
	if !slices.Contains(ids, trustedAutoMergeID) || slices.Contains(ids, untrustedAutoMergeID) {
		t.Fatalf("labels %v, want %d and not %d", ids, trustedAutoMergeID, untrustedAutoMergeID)
	}
	writes := len(f.writes)
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil || len(f.writes) != writes {
		t.Fatalf("second Execute: %v, writes %v; want nothing new", err, f.writes[writes:])
	}
}

// TestCreateTaskWithoutATrustedAutoMergeLabel: an auto-merge label only
// another user made, or no trusted creator configured, refuses the
// action before the task is created.
func TestCreateTaskWithoutATrustedAutoMergeLabel(t *testing.T) {
	cases := map[string]func(*fakeVikunja, *Executor){
		"another user's label": func(f *fakeVikunja, _ *Executor) {
			f.labels = slices.DeleteFunc(f.labels, func(l Label) bool { return l.ID == trustedAutoMergeID })
		},
		"no trusted creator": func(_ *fakeVikunja, ex *Executor) { ex.Policy.AutoMergeLabelCreator = "" },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			f, ex, rows, _ := typedWorld(t)
			edit(f, ex)
			spec := typedSpec()
			spec.AutoMergeLabel = "auto-merge"
			if err := ex.Execute(ctx, specAction(t, spec)); !worker.IsPermanent(err) {
				t.Fatalf("Execute = %v, want permanent", err)
			}
			if len(pushTasks(f)) != 2 || len(f.writes) != 0 || len(rows.stamped) != 0 {
				t.Fatalf("writes %v, stamps %v; want none", f.writes, rows.stamped)
			}
		})
	}
}
