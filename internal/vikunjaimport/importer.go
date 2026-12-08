// Package vikunjaimport is `gordon import-vikunja` (nextgen Gordon M5.1):
// it copies Vikunja's tasks into Gordon before Vikunja is switched off,
// and proves the copy complete. It only reads Vikunja.
//
// Every task of every routed project is imported: its typed row and
// relations, derived as the task sync derives them (internal/tasksync),
// its description, its creation and comments as transcript entries under
// the keys their webhook deliveries record them with (so neither path
// duplicates the other), its attachments (content in Postgres up to a
// cap), and Vikunja's task object as it was (vikunja_imports). A closed
// task is archived: read-only, every command on it refused. The tasks of
// the projects Gordon does not route are counted and reported, or, on
// request, archived as well.
//
// Without --write it writes nothing and reports what a write would do;
// the same comparison, after a write, is the verify. Each task is read
// and written on its own, in one transaction under the task sync's pass
// lock, keyed on Vikunja ids: a run interrupted anywhere leaves whole
// tasks, and the next run imports what is left and nothing twice.
package vikunjaimport

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// DefaultMaxAttachmentBytes caps the content of one imported attachment
// (Vikunja's own default upload cap is 20 MB); a larger one is recorded
// without its content (store.MissingTooLarge).
const DefaultMaxAttachmentBytes = 64 << 20

// ArchiveProjectPrefix names, in Gordon, the project of a task archived
// from a Vikunja project Gordon does not route: archive:<its title>.
const ArchiveProjectPrefix = "archive:"

// UnroutedPolicy is what the import does with the projects Gordon does
// not route.
type UnroutedPolicy string

const (
	// UnroutedReport counts and lists them, importing nothing.
	UnroutedReport UnroutedPolicy = "report"
	// UnroutedArchive imports their tasks archived.
	UnroutedArchive UnroutedPolicy = "archive"
)

// Vikunja is what the import reads (upstream.Vikunja).
type Vikunja interface {
	Projects(ctx context.Context) ([]upstream.Project, error)
	ImportTasks(ctx context.Context, filter string) ([]upstream.ImportTask, error)
	ImportTask(ctx context.Context, id int64) (upstream.ImportTask, error)
	ImportComments(ctx context.Context, id int64) ([]event.TaskComment, error)
	Attachments(ctx context.Context, task int64) ([]upstream.Attachment, error)
	StreamAttachment(ctx context.Context, task, id int64, read func(io.Reader, string) error) error
}

// Store is what the import reads and writes (*store.Store).
type Store interface {
	ImportStateOf(ctx context.Context, vikunjaID int64) (store.ImportState, error)
	ForeignEntryKeys(ctx context.Context, vikunjaID int64, keys []string) ([]string, error)
	ForeignAttachments(ctx context.Context, vikunjaID int64, ids []int64) ([]int64, error)
	AttachmentsOf(ctx context.Context, vikunjaID int64) (map[int64]store.StoredAttachment, error)
	StoredAttachmentIDs(ctx context.Context, vikunjaIDs []int64) (map[int64]int64, error)
	ImportTask(ctx context.Context, t store.ImportedTask) (store.ImportResult, error)
	ImportAttachment(ctx context.Context, m store.AttachmentMeta, body io.Reader, maxBytes int64) (store.StoredAttachment, error)
	RecordMissingAttachment(ctx context.Context, m store.AttachmentMeta, missing string) error
}

// Locker holds the task sync's pass lock around a task's fresh read and
// write (store.PassLock).
type Locker interface {
	Hold(ctx context.Context, fn func(context.Context) error) error
}

// Options are a run's.
type Options struct {
	// Write imports; false only compares (a dry run, or a verify).
	Write    bool
	Unrouted UnroutedPolicy
	// Projects restricts the run to these routed projects (by name);
	// empty is every project.
	Projects           []string
	MaxAttachmentBytes int64
}

// Importer imports Vikunja's tasks into Gordon.
type Importer struct {
	Vikunja  Vikunja
	Store    Store
	Lock     Locker
	Config   profile.Config
	Rewriter *Rewriter
	Retry    Retry
	Log      *slog.Logger
}

// project is one Vikunja project of a run and its tasks.
type project struct {
	report *ProjectReport
	conf   profile.Project
	tasks  []upstream.ImportTask
}

// Run imports (opts.Write) or compares, and reports by project. Its error
// is a failure to list what to import; a task that fails is reported in
// its project's Failed and the run goes on.
func (im *Importer) Run(ctx context.Context, opts Options) (Report, error) {
	if opts.MaxAttachmentBytes <= 0 {
		opts.MaxAttachmentBytes = DefaultMaxAttachmentBytes
	}
	if opts.Unrouted == "" {
		opts.Unrouted = UnroutedReport
	}
	if im.Log == nil {
		im.Log = slog.New(slog.DiscardHandler)
	}
	rep := Report{Write: opts.Write, Unrouted: opts.Unrouted}
	projects, err := im.projects(ctx, opts, &rep)
	if err != nil {
		return rep, err
	}
	scope := map[int64]bool{}
	for _, p := range projects {
		rep.Projects = append(rep.Projects, p.report)
		for _, t := range p.tasks {
			if p.report.Imported {
				scope[t.Task.ID] = true
			}
		}
	}
	run := &taskRun{im: im, opts: opts, scope: scope}
	for _, p := range projects {
		if p.report.Imported {
			for _, t := range p.tasks {
				run.task(ctx, p, t)
			}
		}
	}
	run.again(ctx)
	return rep, ctx.Err()
}

// projects lists the run's projects (the routed ones, then those Gordon
// does not route, by Vikunja id) and their tasks.
func (im *Importer) projects(ctx context.Context, opts Options, rep *Report) ([]*project, error) {
	var out []*project
	for _, c := range im.Config.Projects {
		if len(opts.Projects) > 0 && !slices.Contains(opts.Projects, c.Name) {
			continue
		}
		out = append(out, &project{conf: c,
			report: &ProjectReport{Name: c.Name, VikunjaID: c.VikunjaID, Routed: true, Imported: true}})
	}
	if len(opts.Projects) == 0 {
		var all []upstream.Project
		err := im.Retry.do(ctx, func() (err error) { all, err = im.Vikunja.Projects(ctx); return err })
		if err != nil {
			rep.ProjectsError = err.Error()
		}
		out = append(out, im.unrouted(all, opts.Unrouted)...)
	}
	for _, p := range out {
		if err := im.list(ctx, p); err != nil {
			return out, fmt.Errorf("listing the tasks of project %s: %w", p.report.Name, err)
		}
	}
	return out, nil
}

// unrouted are the projects of all the configuration does not route,
// imported under policy archive.
func (im *Importer) unrouted(all []upstream.Project, policy UnroutedPolicy) []*project {
	var out []*project
	for _, v := range all {
		if _, ok := im.Config.Project(v.ID); ok {
			continue
		}
		name := ArchiveProjectPrefix + v.Title
		out = append(out, &project{conf: profile.Project{Name: name, VikunjaID: v.ID},
			report: &ProjectReport{Name: name, VikunjaID: v.ID, Imported: policy == UnroutedArchive}})
	}
	return out
}

// list reads p's open and closed tasks.
func (im *Importer) list(ctx context.Context, p *project) error {
	for _, done := range []bool{false, true} {
		filter := fmt.Sprintf("done = %t && project = %d", done, p.conf.VikunjaID)
		var tasks []upstream.ImportTask
		err := im.Retry.do(ctx, func() (err error) { tasks, err = im.Vikunja.ImportTasks(ctx, filter); return err })
		if err != nil {
			return err
		}
		for _, t := range tasks {
			// A filter Vikunja did not apply must not import another
			// project's task under this one.
			if t.Task.ProjectID != p.conf.VikunjaID || t.Task.Done != done {
				continue
			}
			p.tasks = append(p.tasks, t)
			if done {
				p.report.Closed++
			} else {
				p.report.Open++
			}
		}
	}
	return nil
}
