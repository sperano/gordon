package vikunjaimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// errMoved is a task that left its project (or was deleted) between the
// listing and its write: the next run imports it where it is.
var errMoved = errors.New("moved or deleted since it was listed; run again")

// taskRun imports or compares a run's tasks one by one.
type taskRun struct {
	im    *Importer
	opts  Options
	scope map[int64]bool
	// later are the written tasks whose bodies link an attachment of
	// another task not stored when they were written.
	later []later
}

type later struct {
	p  *project
	it upstream.ImportTask
}

// task compares one task, writes it when asked and it differs, and adds
// what it found to its project's report (count false: only failures).
func (r *taskRun) task(ctx context.Context, p *project, it upstream.ImportTask) {
	r.one(ctx, p, it, true)
}

func (r *taskRun) one(ctx context.Context, p *project, it upstream.ImportTask, count bool) {
	id := it.Task.ID
	fail := func(err error) {
		p.report.Failed = append(p.report.Failed, fmt.Sprintf("task %d: %v", id, err))
		r.im.Log.Warn("vikunja import: task failed", "task", id, "error", err)
	}
	in, err := r.read(ctx, p, it)
	if err != nil {
		fail(err)
		return
	}
	d, err := r.compare(ctx, in)
	if err != nil {
		fail(err)
		return
	}
	if r.opts.Write && (d.changes || d.retry) {
		if err := r.write(ctx, in, d); err != nil {
			fail(err)
			return
		}
	}
	if count {
		d.addTo(p.report)
	}
}

// read reads a task's comments and attachments.
func (r *taskRun) read(ctx context.Context, p *project, it upstream.ImportTask) (input, error) {
	in := input{p: p, it: it}
	id := it.Task.ID
	err := r.im.Retry.do(ctx, func() (err error) { in.comments, err = r.im.Vikunja.ImportComments(ctx, id); return err })
	if err != nil {
		return in, fmt.Errorf("comments: %w", err)
	}
	err = r.im.Retry.do(ctx, func() (err error) { in.atts, err = r.im.Vikunja.Attachments(ctx, id); return err })
	if err != nil {
		return in, fmt.Errorf("attachments: %w", err)
	}
	return in, nil
}

// write imports the task: its row and transcript from a fresh read under
// the pass lock, then its missing attachments, then its bodies again
// when they link an attachment just stored.
func (r *taskRun) write(ctx context.Context, in input, d *diff) error {
	if err := r.writeTask(ctx, &in, d.idmap, true); err != nil {
		return err
	}
	stored, err := r.attachments(ctx, in, d.stored)
	if err != nil {
		return err
	}
	pending := false
	for _, ref := range d.refs {
		if _, ok := d.idmap[ref]; !ok {
			pending = true
		}
	}
	if !pending {
		return nil
	}
	if slices.ContainsFunc(stored, func(id int64) bool { return slices.Contains(d.refs, id) }) {
		idmap, err := r.im.Store.StoredAttachmentIDs(ctx, d.refs)
		if err != nil {
			return err
		}
		if err := r.writeTask(ctx, &in, idmap, false); err != nil {
			return err
		}
		d.idmap = idmap
	}
	if len(d.idmap) < len(d.refs) {
		r.later = append(r.later, later{p: in.p, it: in.it})
	}
	return nil
}

// writeTask writes the task under the pass lock, from a fresh read when
// fresh (the state a task sync pass would write meanwhile is no newer).
func (r *taskRun) writeTask(ctx context.Context, in *input, idmap map[int64]int64, fresh bool) error {
	return r.im.Lock.Hold(ctx, func(ctx context.Context) error {
		if fresh {
			var it upstream.ImportTask
			err := r.im.Retry.do(ctx, func() (err error) { it, err = r.im.Vikunja.ImportTask(ctx, in.it.Task.ID); return err })
			if upstream.ClassOf(err) == upstream.NotFound {
				return errMoved
			}
			if err != nil {
				return fmt.Errorf("task: %w", err)
			}
			if it.Task.ProjectID != in.it.Task.ProjectID {
				return errMoved
			}
			// The snapshot stays the listing's object, the one the run
			// compared: a single read adds the reader's own state
			// (Vikunja's subscription), which no listing has, so a
			// verify would find every such task changed.
			it.Raw = in.it.Raw
			in.it = it
		}
		exp, _ := r.expected(*in, idmap) // the compare reported any NUL
		_, err := r.im.Store.ImportTask(ctx, exp)
		return err
	})
}

// attachments imports in's attachments Gordon lacks or holds without
// content (but one still over the cap), and returns the Vikunja ids of
// those whose content it stored. One over the cap, or gone upstream, is
// recorded without content.
func (r *taskRun) attachments(ctx context.Context, in input, have map[int64]store.StoredAttachment) ([]int64, error) {
	var stored []int64
	id := in.it.Task.ID
	for _, a := range in.atts {
		if s, ok := have[a.ID]; ok && !retryable(a, s, r.opts.MaxAttachmentBytes) {
			continue
		}
		m := store.AttachmentMeta{VikunjaID: a.ID, Task: id, FileName: strings.ReplaceAll(a.Name, nul, ""),
			ContentType: strings.ReplaceAll(a.Mime, nul, ""), Size: a.Size, CreatedAt: a.Created,
			Author: strings.ReplaceAll(a.Author, nul, ""), SourcePath: upstream.AttachmentPath(id, a.ID)}
		if a.Size > r.opts.MaxAttachmentBytes {
			if err := r.im.Store.RecordMissingAttachment(ctx, m, store.MissingTooLarge); err != nil {
				return stored, err
			}
			continue
		}
		var got store.StoredAttachment
		err := r.im.Retry.do(ctx, func() error {
			return r.im.Vikunja.StreamAttachment(ctx, id, a.ID, func(body io.Reader, contentType string) (err error) {
				if m.ContentType == "" {
					m.ContentType = contentType
				}
				got, err = r.im.Store.ImportAttachment(ctx, m, body, r.opts.MaxAttachmentBytes)
				return err
			})
		})
		switch {
		case upstream.ClassOf(err) == upstream.NotFound:
			err = r.im.Store.RecordMissingAttachment(ctx, m, store.MissingGone)
		case err == nil && got.Missing == "":
			stored = append(stored, a.ID)
		}
		if err != nil {
			return stored, fmt.Errorf("attachment %d: %w", a.ID, err)
		}
	}
	return stored, nil
}

// again writes once more the tasks whose bodies linked another task's
// attachment not stored yet, now that the run stored what it could.
func (r *taskRun) again(ctx context.Context) {
	pending := r.later
	r.later = nil
	for _, l := range pending {
		r.one(ctx, l.p, l.it, false)
	}
}

// addTo adds the task's findings to its project's report.
func (d *diff) addTo(p *ProjectReport) {
	t := &d.rep
	p.Tasks.add(t.Tasks)
	p.Comments.add(t.Comments)
	p.Attachments.add(t.Attachments)
	p.Relations.add(t.Relations)
	p.RelationsRemoved += t.RelationsRemoved
	p.Unresolved += t.Unresolved
	p.UnresolvedRefs += t.UnresolvedRefs
	p.OnlyInGordon += t.OnlyInGordon
	for k, n := range t.Unmodeled {
		for range n {
			bump(&p.Unmodeled, k)
		}
	}
	for k, n := range t.WithoutContent {
		for range n {
			bump(&p.WithoutContent, k)
		}
	}
	p.MissingContent = append(p.MissingContent, t.MissingContent...)
	p.Held = append(p.Held, t.Held...)
	p.OwnerUnarchived += t.OwnerUnarchived
	p.NULStripped += t.NULStripped
	p.Retry += t.Retry
	p.Differences = append(p.Differences, t.Differences...)
	p.Conflicts = append(p.Conflicts, t.Conflicts...)
	p.digest = append(p.digest, t.digest...)
}
