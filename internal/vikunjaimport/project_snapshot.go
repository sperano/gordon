package vikunjaimport

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sperano/gordon/internal/store"
)

// projectSnapshot compares what Gordon keeps of imported project p (its
// object as Vikunja listed it, its views and Kanban buckets) with what
// Vikunja has, and keeps it when asked: Gordon models nothing of a
// project, so this is all that is left of it once Vikunja is gone. A
// failure is p's (a later run tries again); listed false is a run whose
// project listing failed (already a difference).
func (im *Importer) projectSnapshot(ctx context.Context, p *project, write, listed bool) {
	fail := func(what string, err error) {
		p.report.Failed = append(p.report.Failed, fmt.Sprintf("project %s: %v", what, err))
	}
	if !p.report.Imported || !listed {
		return
	}
	if p.raw == nil {
		fail("object", fmt.Errorf("not in Vikunja's project listing, not kept"))
		return
	}
	var views json.RawMessage
	err := im.Retry.do(ctx, func() (err error) { views, err = im.Vikunja.ProjectViews(ctx, p.conf.VikunjaID); return err })
	if err != nil {
		fail("views", err)
		return
	}
	want := store.ProjectSnapshot{Snapshot: p.raw, Views: views}
	for _, raw := range []*json.RawMessage{&want.Snapshot, &want.Views} {
		*raw, _ = snapshotWithoutNUL(*raw) // a NUL Postgres would refuse
	}
	have, ok, err := im.Store.ProjectImportOf(ctx, p.conf.VikunjaID)
	if err != nil {
		fail("kept", err)
		return
	}
	if ok && sameJSON(have.Snapshot, want.Snapshot) && sameJSON(have.Views, want.Views) {
		return
	}
	p.report.Differences = append(p.report.Differences, "project: object, views or buckets not kept as Vikunja has them")
	if write {
		if err := im.Store.ImportProject(ctx, p.conf.VikunjaID, want); err != nil {
			fail("write", err)
		}
	}
}
