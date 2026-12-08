package vikunjaimport

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/sperano/gordon/internal/upstream"
)

// crossCheck compares p's task listing (the project's own) with what
// another path says, and records in p's report each mismatch: a
// difference, since a task one listing misses could be left out.
//
// Vikunja's global listing (GET /tasks, filtered by project and done) is
// resolved through other code than the project's own (v2.7.1:
// getRelevantProjectsFromCollection), so for a project Vikunja lists as
// not archived both must name the same tasks. It hides the tasks of an
// archived project: there no second listing exists, and an archived
// project (or one Vikunja's project listing did not name) that lists no
// task is a difference unless the owner names it empty
// (Options.EmptyArchived).
func (im *Importer) crossCheck(ctx context.Context, p *project, opts Options) {
	id := p.conf.VikunjaID
	if !p.report.Listed || p.report.Archived {
		if len(p.tasks) == 0 && !slices.Contains(opts.EmptyArchived, id) {
			state := "archived"
			if !p.report.Listed {
				state = "not in Vikunja's project listing"
			}
			p.report.Listing = append(p.report.Listing, fmt.Sprintf(
				"%s and no task listed: nothing confirms it is empty (--empty-archived-project=%d if it is)", state, id))
		}
		return
	}
	global, err := im.globalTasks(ctx, id)
	if err != nil {
		p.report.Listing = append(p.report.Listing, fmt.Sprintf("cross-check listing (GET /tasks): %v", err))
		return
	}
	listed := map[int64]bool{}
	for _, t := range p.tasks {
		listed[t.Task.ID] = true
	}
	for _, t := range global {
		if !listed[t] {
			p.report.Listing = append(p.report.Listing,
				fmt.Sprintf("task %d: in the global listing, not in the project's", t))
		}
		delete(listed, t)
	}
	for _, t := range slices.Sorted(maps.Keys(listed)) {
		p.report.Listing = append(p.report.Listing,
			fmt.Sprintf("task %d: in the project's listing, not in the global one", t))
	}
}

// globalTasks are the ids of project id's tasks in Vikunja's global
// listing, open then done, each a filter of its own.
func (im *Importer) globalTasks(ctx context.Context, id int64) ([]int64, error) {
	var out []int64
	seen := map[int64]bool{}
	for _, done := range []bool{false, true} {
		filter := fmt.Sprintf("done = %t && project = %d", done, id)
		var tasks []upstream.ImportTask
		err := im.Retry.do(ctx, func() (err error) { tasks, err = im.Vikunja.ImportTasks(ctx, filter); return err })
		if err != nil {
			return nil, err
		}
		for _, t := range tasks {
			if t.Task.ProjectID == id && t.Task.Done == done && !seen[t.Task.ID] {
				seen[t.Task.ID] = true
				out = append(out, t.Task.ID)
			}
		}
	}
	return out, nil
}
