package store_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestImportDoesNotArchiveATaskAtWork: a task to archive with a run not
// finished, a row at work or a hold Vikunja shows stays live and the
// result says why; once free it is archived.
func TestImportDoesNotArchiveATaskAtWork(t *testing.T) {
	s, dbURL := storetest.Open(t)
	importOrFail(t, s, imported(importParent, "<p>a</p>"))
	seedResponder(t, dbURL, "run-201", "vikunja-impl", importParent, "active", "")
	it := imported(importParent, "<p>a</p>")
	it.Archived = true
	if res := importOrFail(t, s, it); res.ArchiveHeld != "run run-201 active" || s.Ledger(ctx).TaskArchived(importParent) {
		t.Fatalf("held %q, archived %v; want left live for its run", res.ArchiveHeld, s.Ledger(ctx).TaskArchived(importParent))
	}
	storetest.Exec(t, dbURL, `UPDATE runs SET state = 'finished'`)
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'queued' WHERE vikunja_id = $1`, importParent)
	if res := importOrFail(t, s, it); res.ArchiveHeld != "row queued" {
		t.Fatalf("held %q, want its queued row", res.ArchiveHeld)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'ready_to_merge' WHERE vikunja_id = $1`, importParent)
	if res := importOrFail(t, s, it); res.ArchiveHeld != "row ready_to_merge" {
		t.Fatalf("held %q, want its ready-to-merge row", res.ArchiveHeld)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'backlog' WHERE vikunja_id = $1`, importParent)
	it.ArchiveHold = "pull request open"
	if res := importOrFail(t, s, it); res.ArchiveHeld != "pull request open" {
		t.Fatalf("held %q, want the hold given", res.ArchiveHeld)
	}
	it.ArchiveHold = ""
	if res := importOrFail(t, s, it); res.ArchiveHeld != "" || !s.Ledger(ctx).TaskArchived(importParent) {
		t.Fatalf("held %q; want archived once free", res.ArchiveHeld)
	}
	// Already archived: a run since (cancel is allowed) does not unarchive it.
	seedResponder(t, dbURL, "run-201b", "vikunja-impl", importParent, "active", "")
	if importOrFail(t, s, it); !s.Ledger(ctx).TaskArchived(importParent) {
		t.Fatal("an archived task was unarchived by a run")
	}
}

// TestUnarchiveTaskIsForGood: the owner's unarchive makes the row live
// and a later import does not archive it again; refused for a task not
// archived or without a row.
func TestUnarchiveTaskIsForGood(t *testing.T) {
	s, _ := storetest.Open(t)
	it := imported(importParent, "<p>a</p>")
	it.Archived = true
	importOrFail(t, s, it)
	if err := s.UnarchiveTask(ctx, importParent); err != nil {
		t.Fatal(err)
	}
	if res := importOrFail(t, s, it); res.ArchiveHeld != "" || s.Ledger(ctx).TaskArchived(importParent) {
		t.Fatal("an import archived again a task the owner unarchived")
	}
	st, err := s.ImportStateOf(ctx, importParent)
	if err != nil || !st.Unarchived || st.Archived {
		t.Fatalf("state %+v, %v", st, err)
	}
	if err := s.UnarchiveTask(ctx, importParent); !errors.Is(err, store.ErrNotArchived) {
		t.Fatalf("unarchive of a live task: %v", err)
	}
	if err := s.UnarchiveTask(ctx, 999); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("unarchive of no task: %v", err)
	}
}
