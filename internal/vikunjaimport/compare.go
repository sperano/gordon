package vikunjaimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// commentKeyPrefix starts a Vikunja comment's transcript key.
const commentKeyPrefix = "vikunja/comment/"

// diff is how Gordon's copy of one task differs from Vikunja's.
type diff struct {
	exp     store.ImportedTask
	stored  map[int64]store.StoredAttachment
	idmap   map[int64]int64
	refs    []int64
	rep     ProjectReport // the task's counts, added to its project's
	changes bool
	// retry is an attachment stored without content that a write
	// fetches again (gone upstream, or now within the cap).
	retry bool
}

// compare reads what Gordon holds of in's task and compares it with
// what it should hold.
func (r *taskRun) compare(ctx context.Context, in input) (*diff, error) {
	id := in.it.Task.ID
	st, err := r.im.Store.ImportStateOf(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &diff{refs: r.refs(in)}
	if d.stored, err = r.im.Store.AttachmentsOf(ctx, id); err != nil {
		return nil, err
	}
	if d.idmap, err = r.im.Store.StoredAttachmentIDs(ctx, d.refs); err != nil {
		return nil, err
	}
	var stripped bool
	if d.exp, stripped = r.expected(in, d.idmap); stripped {
		d.rep.NULStripped = 1
	}
	d.task(st)
	d.entries(st)
	r.relations(d, in, st)
	d.attachments(in, r.opts.MaxAttachmentBytes)
	if in.attDoubt != "" {
		d.rep.Listing = append(d.rep.Listing, in.attDoubt)
	}
	if err := r.conflicts(ctx, d, in); err != nil {
		return nil, err
	}
	d.changes = d.rep.Tasks.Add+d.rep.Tasks.Change+d.rep.Comments.Add+d.rep.Comments.Change+
		d.rep.Relations.Add+d.rep.RelationsRemoved+d.rep.Attachments.Add > 0
	return d, nil
}

func (d *diff) differ(what string) {
	d.rep.Differences = append(d.rep.Differences, fmt.Sprintf("task %d: %s", d.exp.Row.VikunjaID, what))
}

// task compares the row.
func (d *diff) task(st store.ImportState) {
	archive := d.archive(st)
	if !st.Exists {
		d.rep.Tasks.Add = 1
		d.differ("no task row")
		return
	}
	var what []string
	exp := d.exp
	check := func(name string, differs bool) {
		if differs {
			what = append(what, name)
		}
	}
	check("project", st.Row.Project != exp.Row.Project)
	check("title", st.Row.Title != exp.Row.Title)
	// A write keeps an ask row Vikunja reads as do (store.KeptMode).
	check("mode", st.Row.Mode != store.KeptMode(st.Row.Mode, exp.Row.Mode))
	check("local", st.Row.Local != exp.Row.Local)
	check("agent", exp.Row.Agent != "" && st.Row.Agent != exp.Row.Agent)
	check("origin", exp.Row.Origin != store.OriginNone && st.Row.Origin != exp.Row.Origin)
	check("status", exp.Close != "" && st.Row.Status != store.StatusDone && st.Row.Status != store.StatusWontDo)
	check("archived", st.Archived != archive)
	check("description", !st.DescriptionEdited && (st.Description == nil || *st.Description != exp.Description))
	check("created", !exp.CreatedAt.IsZero() && !st.CreatedAt.Equal(exp.CreatedAt))
	check("import record", !st.Imported)
	// The fields Gordon does not model live only in the snapshot.
	check("snapshot", st.Imported && !sameJSON(st.Snapshot, exp.Snapshot))
	if len(what) == 0 {
		d.rep.Tasks.Present = 1
		return
	}
	d.rep.Tasks.Change = 1
	d.differ(strings.Join(what, ", "))
}

// archive is whether Gordon should hold the task archived, as the write
// decides (store.ImportedTask.Archived): one not archived yet stays live
// while something holds it, reported, or once the owner unarchived it.
func (d *diff) archive(st store.ImportState) bool {
	if !d.exp.Archived || st.Archived {
		return d.exp.Archived
	}
	if st.Unarchived {
		d.rep.OwnerUnarchived++
		return false
	}
	hold := d.exp.ArchiveHold
	if hold == "" {
		hold = st.ArchiveHold
	}
	if hold == "" {
		return true
	}
	d.rep.Held = append(d.rep.Held, fmt.Sprintf("task %d: not archived: %s", d.exp.Row.VikunjaID, hold))
	return false
}

// entries compares the transcript's Vikunja entries, and sums the
// bodies the import expects.
func (d *diff) entries(st store.ImportState) {
	want := map[string]bool{}
	d.rep.digest = append(d.rep.digest, digestOf(d.exp.Row.VikunjaID, "description", d.exp.Description))
	var added, changed int
	for _, e := range d.exp.Entries {
		want[e.Key] = true
		body, ok := st.Bodies[e.Key]
		switch {
		case !ok:
			added++
		case e.KeepBody:
			d.rep.Comments.Present++
		case body != e.Body || !sameInstant(st.Updated[e.Key], e.Updated):
			changed++
		default:
			d.rep.Comments.Present++
		}
		if !e.KeepBody {
			d.rep.digest = append(d.rep.digest, digestOf(d.exp.Row.VikunjaID, e.Key, e.Body))
		}
	}
	d.rep.Comments.Add, d.rep.Comments.Change = added, changed
	if added+changed > 0 {
		d.differ(fmt.Sprintf("transcript: %d missing, %d with another body or edit time", added, changed))
	}
	for key := range st.Bodies {
		if strings.HasPrefix(key, commentKeyPrefix) && !want[key] {
			d.rep.OnlyInGordon++
		}
	}
}

// relations compares the relations between the run's tasks, and reports
// those to tasks left out and the kinds Gordon cannot model.
func (r *taskRun) relations(d *diff, in input, st store.ImportState) {
	id := in.it.Task.ID
	want, have := map[relKey]bool{}, map[relKey]bool{}
	for _, rel := range d.exp.Relations {
		if r.scope[rel.Task] && r.scope[rel.Other] {
			want[keyOf(rel)] = true
		}
	}
	for _, rel := range st.Relations {
		if r.scope[rel.Task] && r.scope[rel.Other] {
			have[keyOf(rel)] = true
		}
	}
	var added, removed int
	for k := range want {
		switch {
		case !k.countedBy(id):
		case have[k]:
			d.rep.Relations.Present++
		default:
			added++
		}
	}
	for k := range have {
		if k.countedBy(id) && !want[k] {
			removed++
		}
	}
	d.rep.Relations.Add, d.rep.RelationsRemoved = added, removed
	if added+removed > 0 {
		d.differ(fmt.Sprintf("relations: %d missing, %d removed in Vikunja", added, removed))
	}
	for kind, others := range in.it.Relations {
		for _, o := range others {
			switch {
			case !slices.Contains(modeledKinds, kind):
				bump(&d.rep.Unmodeled, kind)
			case !r.scope[o]:
				d.rep.Unresolved++
			}
		}
	}
}

// attachments compares the attachments, lists those without content
// (and which a write fetches again, under cap), and counts the body links
// to none Gordon holds or will.
func (d *diff) attachments(in input, maxBytes int64) {
	listed := map[int64]bool{}
	for _, a := range in.atts {
		listed[a.ID] = true
		s, ok := d.stored[a.ID]
		switch {
		case !ok:
			d.rep.Attachments.Add++
		case s.Missing != "":
			d.rep.Attachments.Present++
			bump(&d.rep.WithoutContent, s.Missing)
			d.rep.MissingContent = append(d.rep.MissingContent,
				fmt.Sprintf("task %d: attachment %d, %d bytes: %s", in.it.Task.ID, a.ID, a.Size, s.Missing))
			if retryable(a, s, maxBytes) {
				d.retry = true
				d.rep.Retry++
			}
		default:
			d.rep.Attachments.Present++
		}
	}
	if d.rep.Attachments.Add > 0 {
		d.differ(fmt.Sprintf("attachments: %d missing", d.rep.Attachments.Add))
	}
	for _, ref := range d.refs {
		if _, ok := d.idmap[ref]; !ok && !listed[ref] {
			d.rep.UnresolvedRefs++
		}
	}
}

// retryable reports an attachment stored without content that a write
// fetches again: any but one Vikunja still lists over the cap.
func retryable(a upstream.Attachment, s store.StoredAttachment, maxBytes int64) bool {
	return s.Missing != "" && (s.Missing != store.MissingTooLarge || a.Size <= maxBytes)
}

// conflicts are the task's entries and attachments Gordon holds under
// another task: a write cannot settle them.
func (r *taskRun) conflicts(ctx context.Context, d *diff, in input) error {
	id := in.it.Task.ID
	keys := make([]string, len(d.exp.Entries))
	for i, e := range d.exp.Entries {
		keys[i] = e.Key
	}
	foreign, err := r.im.Store.ForeignEntryKeys(ctx, id, keys)
	if err != nil {
		return err
	}
	for _, k := range foreign {
		d.rep.Conflicts = append(d.rep.Conflicts, fmt.Sprintf("task %d: %s is on another task's transcript", id, k))
	}
	ids := make([]int64, len(in.atts))
	for i, a := range in.atts {
		ids[i] = a.ID
	}
	others, err := r.im.Store.ForeignAttachments(ctx, id, ids)
	for _, a := range others {
		d.rep.Conflicts = append(d.rep.Conflicts, fmt.Sprintf("task %d: attachment %d is stored under another task", id, a))
	}
	return err
}

// sameInstant compares two times as Postgres keeps them (microseconds),
// zero for none.
func sameInstant(a, b time.Time) bool {
	return a.Truncate(time.Microsecond).Equal(b.Truncate(time.Microsecond))
}

// digestOf is one body's line of a project's body digest.
func digestOf(task int64, key, body string) string {
	sum := sha256.Sum256([]byte(body))
	return fmt.Sprintf("%d %s %s", task, key, hex.EncodeToString(sum[:]))
}
