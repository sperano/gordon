package vikunjaimport

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/vikunjaimport/derive"
)

// png is an attachment's content.
var png = []byte("\x89PNG fake image")

// world is alpha's open task 1 (two comments, an image embedded in its
// description, a comment linking task 2's file, a subtask, a relation
// kind Gordon cannot model), its closed task 2 (won't do), beta's open
// task 3 and the unrouted project Old's task 5.
func world() *fakeVikunja {
	f := newFake()
	f.projects = []upstream.Project{{ID: alphaID, Title: "Alpha"}, {ID: betaID, Title: "Beta"},
		{ID: oldID, Title: "Old"}}
	f.task(1, alphaID, false).task(2, alphaID, true, route.WontDoLabel).task(3, betaID, false).task(5, oldID, false)
	f.attach(1, 11, "image/png", png).attach(2, 21, "application/pdf", []byte("%PDF"))
	f.edit(1, func(it *upstream.ImportTask) {
		it.Task.Description = `<p>see <img src="` + attachmentURL(1, 11) + `"></p>`
	})
	f.comment(1, 101, testOwner, "<p>first</p>").
		comment(1, 102, "claude-opus", `<p>report <a href="`+attachmentURL(2, 21)+`">pdf</a></p>`)
	f.comment(2, 201, testOwner, "<p>dropped</p>")
	f.relate(1, "subtask", 2).relate(2, "parenttask", 1).relate(1, "copiedfrom", 3).relate(3, "copiedto", 1).
		relate(3, "related", 5).relate(5, "related", 3)
	return f
}

// TestDryRunWritesNothing: a dry run reports what a write would import,
// the unrouted project's tasks counted but not imported, and writes no
// row.
// importedOnly leaves out of a count of a table's rows those a migration
// wrote: the global chat task, by table.
var importedOnly = map[string]string{"tasks": " WHERE origin IS DISTINCT FROM 'global-chat'"}

func TestDryRunWritesNothing(t *testing.T) {
	s, dbURL := storetest.Open(t)
	rep := run(t, testImporter(t, s, world()), Options{})
	alpha := projectOf(t, rep, "alpha")
	if alpha.Open != 1 || alpha.Closed != 1 || alpha.Tasks.Add != 2 || alpha.Comments.Add != 5 ||
		alpha.Attachments.Add != 2 || alpha.Relations.Add != 1 || alpha.Unmodeled["copiedfrom"] != 1 {
		t.Fatalf("alpha %+v", alpha)
	}
	old := projectOf(t, rep, ArchiveProjectPrefix+"Old")
	if old.Imported || old.Routed || old.Open != 1 || old.Tasks.Add != 0 {
		t.Fatalf("unrouted project %+v, want counted and not imported", old)
	}
	if beta := projectOf(t, rep, "beta"); beta.Unresolved != 1 {
		t.Fatalf("beta's relation to the unrouted task: %+v", beta)
	}
	if rep.Differences() == 0 {
		t.Fatal("a dry run on an empty Gordon reports no difference")
	}
	for _, table := range []string{"tasks", "transcript_entries", "task_attachments", "vikunja_imports"} {
		if n := count(t, dbURL, "SELECT count(*) FROM "+table+importedOnly[table]); n != 0 {
			t.Fatalf("dry run wrote %d rows to %s", n, table)
		}
	}
}

// TestWriteThenVerify: a write imports everything, a verify then finds
// nothing to do, and a second write changes nothing.
func TestWriteThenVerify(t *testing.T) {
	s, dbURL := storetest.Open(t)
	im := testImporter(t, s, world())
	written := run(t, im, Options{Write: true})
	if written.Problems() != 0 {
		t.Fatalf("write problems: %+v", projectOf(t, written, "alpha"))
	}
	verified := verifyClean(t, im, Options{})
	alpha := projectOf(t, verified, "alpha")
	if alpha.Tasks.Present != 2 || alpha.Comments.Present != 5 || alpha.Attachments.Present != 2 ||
		alpha.Relations.Present != 1 || alpha.BodyDigest() != projectOf(t, verifyClean(t, im, Options{}), "alpha").BodyDigest() {
		t.Fatalf("verified alpha %+v", alpha)
	}
	var status string
	var archived bool
	storetest.QueryRow(t, dbURL, `SELECT status, archived_at IS NOT NULL FROM tasks WHERE vikunja_id = 2`, nil,
		&status, &archived)
	if status != string(store.StatusWontDo) || !archived {
		t.Fatalf("closed task: %s archived %v", status, archived)
	}
	if !s.Ledger(ctx).TaskArchived(2) || s.Ledger(ctx).TaskArchived(1) {
		t.Fatal("only the closed task is archived")
	}
	ids, err := s.StoredAttachmentIDs(ctx, []int64{11, 21})
	if err != nil || len(ids) != 2 {
		t.Fatalf("stored attachments %v, %v", ids, err)
	}
	var desc, reply string
	storetest.QueryRow(t, dbURL, `SELECT description FROM tasks WHERE vikunja_id = 1`, nil, &desc)
	storetest.QueryRow(t, dbURL, `SELECT body FROM transcript_entries WHERE key = 'vikunja/comment/102'`, nil, &reply)
	if !strings.Contains(desc, AttachmentRoute+strconv.FormatInt(ids[11], 10)) ||
		!strings.Contains(reply, AttachmentRoute+strconv.FormatInt(ids[21], 10)) || strings.Contains(reply, testAPI) {
		t.Fatalf("bodies not rewritten: %q, %q", desc, reply)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE kind = 'agent_reply'`); n != 1 {
		t.Fatalf("%d agent replies, want the agent's comment", n)
	}
	entries := count(t, dbURL, `SELECT count(*) FROM transcript_entries`)
	again := run(t, im, Options{Write: true})
	if a := projectOf(t, again, "alpha"); a.Tasks.Change+a.Tasks.Add+a.Comments.Add+a.Comments.Change != 0 {
		t.Fatalf("second write %+v", a)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries`); n != entries {
		t.Fatalf("%d entries after a second write, want %d", n, entries)
	}
}

// TestInterruptedRunResumes: a run cut off midway leaves whole tasks;
// the next run imports the rest, nothing twice.
func TestInterruptedRunResumes(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	im := testImporter(t, s, fake)
	c, cancel := contextWithCancel()
	fake.onRead = func(id int64) {
		if id == 2 {
			cancel()
		}
	}
	if _, err := im.Run(c, Options{Write: true}); err == nil {
		t.Fatal("an interrupted run reported no error")
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks`+importedOnly["tasks"]); n != 1 {
		t.Fatalf("%d tasks after the interruption, want the first one only", n)
	}
	if rep := run(t, im, Options{}); rep.Differences() == 0 {
		t.Fatal("verify after an interruption found nothing missing")
	}
	fake.onRead = nil
	run(t, im, Options{Write: true})
	verifyClean(t, im, Options{})
	if n := count(t, dbURL, `SELECT count(*) - count(DISTINCT key) FROM transcript_entries`); n != 0 {
		t.Fatalf("%d duplicate entries", n)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_attachments`); n != 2 {
		t.Fatalf("%d attachments, want 2", n)
	}
}

// TestArchiveUnrouted: --unrouted=archive imports the unrouted
// project's tasks archived under archive:<title>.
func TestArchiveUnrouted(t *testing.T) {
	s, dbURL := storetest.Open(t)
	im := testImporter(t, s, world())
	run(t, im, Options{Write: true, Unrouted: UnroutedArchive})
	verifyClean(t, im, Options{Unrouted: UnroutedArchive})
	var project string
	storetest.QueryRow(t, dbURL, `SELECT project FROM tasks WHERE vikunja_id = 5`, nil, &project)
	if project != ArchiveProjectPrefix+"Old" || !s.Ledger(ctx).TaskArchived(5) {
		t.Fatalf("unrouted task in %q, archived %v", project, s.Ledger(ctx).TaskArchived(5))
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_relations`); n != 2 {
		t.Fatalf("%d relations, want the subtask and beta's related one", n)
	}
	open, err := s.OpenTasks(ctx)
	if err != nil || len(open) != 2 {
		t.Fatalf("open tasks %v, %v; want alpha's and beta's open ones", open, err)
	}
}

// TestProjectFlagKeepsOtherRelations: a run restricted to one project
// leaves alone a relation the sync wrote to another project's task.
func TestProjectFlagKeepsOtherRelations(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	run(t, testImporter(t, s, fake), Options{Write: true, Unrouted: UnroutedArchive})
	before := count(t, dbURL, `SELECT count(*) FROM task_relations`)
	im := testImporter(t, s, fake)
	run(t, im, Options{Write: true, Projects: []string{"beta"}})
	if n := count(t, dbURL, `SELECT count(*) FROM task_relations`); n != before {
		t.Fatalf("%d relations after a beta-only run, want %d", n, before)
	}
}

// TestImportWritesTheOrigin: a task with the cluster triage label is
// imported with its origin, and a verify reports a row that lost it.
func TestImportWritesTheOrigin(t *testing.T) {
	s, dbURL := storetest.Open(t)
	f := newFake()
	f.projects = []upstream.Project{{ID: alphaID, Title: "Alpha"}, {ID: betaID, Title: "Beta"}}
	f.task(1, alphaID, false, derive.ClusterTriageLabel).task(2, alphaID, false)
	im := testImporter(t, s, f)
	run(t, im, Options{Write: true})
	verifyClean(t, im, Options{})
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id = 1 AND origin = 'cluster-triage'`); n != 1 {
		t.Fatalf("labelled task: %d rows with the cluster-triage origin, want 1", n)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id = 2 AND origin IS NULL`); n != 1 {
		t.Fatalf("plain task: %d rows without an origin, want 1", n)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET origin = NULL WHERE vikunja_id = 1`)
	rep := run(t, im, Options{})
	if got, want := projectOf(t, rep, "alpha").Differences, []string{"task 1: origin"}; !slices.Equal(got, want) {
		t.Fatalf("differences %q, want %q", got, want)
	}
}

// TestVerifyAcceptsAKeptAskMode: a write keeps an ask row Vikunja reads
// as do, and the verify passes on it; an ask row Vikunja reads as discuss
// and a discuss row Vikunja reads as do are still differences.
func TestVerifyAcceptsAKeptAskMode(t *testing.T) {
	s, dbURL := storetest.Open(t)
	f := newFake()
	f.projects = []upstream.Project{{ID: alphaID, Title: "Alpha"}, {ID: betaID, Title: "Beta"}}
	f.task(1, alphaID, false).task(2, alphaID, false, testConfig().Policy.DiscussLabel)
	im := testImporter(t, s, f)
	run(t, im, Options{Write: true})
	storetest.Exec(t, dbURL, `UPDATE tasks SET mode = 'ask' WHERE vikunja_id = 1`)
	run(t, im, Options{Write: true})
	verifyClean(t, im, Options{})
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id = 1 AND mode = 'ask'`); n != 1 {
		t.Fatalf("plain task: %d ask rows after a write, want 1", n)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET mode = CASE vikunja_id WHEN 1 THEN 'discuss' ELSE 'ask' END`)
	rep := run(t, im, Options{})
	if got, want := projectOf(t, rep, "alpha").Differences, []string{"task 1: mode", "task 2: mode"}; !slices.Equal(got, want) {
		t.Fatalf("differences %q, want %q", got, want)
	}
}

// TestImportGivesATitleToTheTrustedCreator: a task whose snapshot carries
// a title twice, an untrusted label first, gets that title as the
// routing configuration's trusted auto-merge creator's.
func TestImportGivesATitleToTheTrustedCreator(t *testing.T) {
	s, dbURL := storetest.Open(t)
	f := newFake()
	f.projects = []upstream.Project{{ID: alphaID, Title: "Alpha"}, {ID: betaID, Title: "Beta"}}
	p := testConfig().Policy
	f.fields[1] = map[string]any{"labels": []map[string]any{
		{"id": 3, "title": p.AutoMergeLabel, "created_by": map[string]string{"username": "mallory"}},
		{"id": 9, "title": p.AutoMergeLabel, "created_by": map[string]string{"username": p.AutoMergeLabelCreator}}}}
	f.task(1, alphaID, false)
	run(t, testImporter(t, s, f), Options{Write: true})
	if n := count(t, dbURL, `SELECT count(*) FROM task_labels l JOIN tasks t ON t.id = l.task_id
		WHERE t.vikunja_id = 1 AND l.title = $1 AND l.created_by = $2`,
		p.AutoMergeLabel, p.AutoMergeLabelCreator); n != 1 {
		t.Fatalf("%d labels %q by %q, want 1", n, p.AutoMergeLabel, p.AutoMergeLabelCreator)
	}
}
