package vikunjaimport

import (
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/vikunjaimport/derive"
)

// modeledKinds are Vikunja's relation kinds Gordon stores (folded into
// parent, blocked by and related); the others are reported.
var modeledKinds = []string{"subtask", "parenttask", "blocked", "blocking", "related"}

// input is what a run read of one task.
type input struct {
	p        *project
	it       upstream.ImportTask
	comments []event.TaskComment
	atts     []upstream.Attachment
	// attDoubt is a doubt about the attachment listing, "" for none.
	attDoubt string
}

// expected is what Gordon should hold of in's task, its bodies'
// attachment links rewritten to the attachments stored (by Vikunja id),
// every NUL stripped (withoutNUL), and whether it held one.
func (r *taskRun) expected(in input, stored map[int64]int64) (store.ImportedTask, bool) {
	t, cfg := in.it.Task, r.im.Config
	row, rels := derive.Derive(cfg, in.p.conf, t)
	out := store.ImportedTask{Row: row, Archived: t.Done || !in.p.report.Routed, ProjectID: t.ProjectID,
		Description: r.im.Rewriter.Apply(t.Description, stored), CreatedAt: in.it.Created, Snapshot: in.it.Raw,
		TrustedCreator: cfg.Policy.AutoMergeLabelCreator}
	// Every relation, as the task sync writes them: one to a task without
	// a row is skipped, and one to a task of a project this run leaves
	// out (--project) is kept, not replaced away.
	out.Relations = rels
	if l := cfg.Policy.PROpenLabel; l != "" && t.HasLabel(l) {
		out.ArchiveHold = "pull request open (label " + l + ")"
	}
	if t.Done {
		out.Close = store.StatusDone
		if t.HasLabel(route.WontDoLabel) {
			out.Close = store.StatusWontDo
		}
		out.Row.Status = out.Close
	}
	created := transcript.TaskCreated(cfg, t, "")
	created.Key, created.Body = transcript.TaskCreatedKey(t.ID), out.Description
	out.Entries = append(out.Entries, store.ImportedEntry{TranscriptEntry: created, At: in.it.Created, KeepBody: true})
	for _, c := range in.comments {
		e := transcript.Comment(cfg, t.ID, c.ID, c.Author, r.im.Rewriter.Apply(c.Body, stored))
		e.Key = transcript.CommentKey(c.ID)
		out.Entries = append(out.Entries, store.ImportedEntry{TranscriptEntry: e, At: c.Created, Updated: c.Updated})
	}
	return out, withoutNUL(&out)
}

// refs are the attachment ids in's bodies link.
func (r *taskRun) refs(in input) []int64 {
	out := r.im.Rewriter.Refs(in.it.Task.Description)
	for _, c := range in.comments {
		for _, id := range r.im.Rewriter.Refs(c.Body) {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// relKey is a relation as compared: a related pair lower id first.
type relKey struct {
	task  int64
	kind  store.RelationKind
	other int64
}

func keyOf(r store.TaskRelation) relKey {
	if r.Kind == store.RelationRelated && r.Task > r.Other {
		r.Task, r.Other = r.Other, r.Task
	}
	return relKey{r.Task, r.Kind, r.Other}
}

// counted reports whether task counts relation k: each relation once,
// at its lower end, so the two tasks it joins do not both count it.
func (k relKey) countedBy(task int64) bool { return min(k.task, k.other) == task }
