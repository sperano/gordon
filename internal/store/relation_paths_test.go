package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestRelationReaches: the stored relations of one kind followed from a
// task to its parent or blocker and on, a stored cycle included; another
// kind, the other direction, a related pair and a task without a row
// reach nothing.
func TestRelationReaches(t *testing.T) {
	s, _ := storetest.Open(t)
	var rows []store.TaskRow
	for id := int64(1); id <= 7; id++ {
		rows = append(rows, taskRow(id, store.StatusBacklog))
	}
	rels := []store.TaskRelation{
		{Task: 1, Kind: store.RelationBlockedBy, Other: 2},
		{Task: 2, Kind: store.RelationBlockedBy, Other: 3},
		{Task: 3, Kind: store.RelationParent, Other: 4},
		{Task: 4, Kind: store.RelationParent, Other: 5},
		{Task: 5, Kind: store.RelationRelated, Other: 6},
		// A cycle the tracker allowed: the walk ends.
		{Task: 6, Kind: store.RelationBlockedBy, Other: 7},
		{Task: 7, Kind: store.RelationBlockedBy, Other: 6},
	}
	if _, err := s.SyncTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		kind     store.RelationKind
		from, to int64
		want     bool
	}{
		{"its blocker", store.RelationBlockedBy, 1, 2, true},
		{"its blocker's blocker", store.RelationBlockedBy, 1, 3, true},
		{"the other direction", store.RelationBlockedBy, 3, 1, false},
		{"through another kind", store.RelationBlockedBy, 1, 4, false},
		{"its parent's parent", store.RelationParent, 3, 5, true},
		{"a blocker is no parent", store.RelationParent, 1, 2, false},
		{"itself, unrelated", store.RelationBlockedBy, 1, 1, false},
		{"around a cycle", store.RelationBlockedBy, 6, 6, true},
		{"out of a cycle", store.RelationBlockedBy, 6, 1, false},
		{"a related pair", store.RelationRelated, 5, 6, false},
		{"no row", store.RelationBlockedBy, 99, 2, false},
		{"to no row", store.RelationBlockedBy, 1, 99, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.RelationReaches(ctx, c.kind, c.from, c.to)
			if err != nil || got != c.want {
				t.Errorf("reaches %v (%v), want %v", got, err, c.want)
			}
		})
	}
}

// TestWorkerRoleReadsRelationPaths: the worker's role may read the paths
// its set-relation decisions need.
func TestWorkerRoleReadsRelationPaths(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	name := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: name}); err != nil {
		t.Fatal(err)
	}
	w, err := store.Open(ctx, storetest.WithUser(t, dbURL, name, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	if _, err := w.RelationReaches(ctx, store.RelationParent, 1, 2); err != nil {
		t.Fatalf("worker role: %v", err)
	}
}
