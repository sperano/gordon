package store_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// webStore returns the owner's store with tasks 1 to 6 (Gordon ids 101
// to 106) and the web role's store on the same database.
func webStore(t *testing.T) (owner, web *store.Store, dbURL string) {
	owner, web, dbURL, _ = webRole(t)
	return owner, web, dbURL
}

// webRole is webStore, also returning the web role's name.
func webRole(t *testing.T) (owner, web *store.Store, dbURL, name string) {
	t.Helper()
	owner, dbURL = storetest.Open(t)
	rows := make([]store.TaskRow, 0, 6)
	for i := int64(101); i <= 106; i++ {
		rows = append(rows, taskRow(i, store.StatusBacklog))
	}
	if _, err := owner.SeedTasks(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	name = role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Web: name}); err != nil {
		t.Fatal(err)
	}
	web, err := store.Open(ctx, storetest.WithUser(t, dbURL, name, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(web.Close)
	return owner, web, dbURL, name
}

// roleConn connects to dbURL as the test role name.
func roleConn(t *testing.T, dbURL, name string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, name, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(ctx) })
	return conn
}

// gordonID is the Gordon id of Gordon task taskID.
func gordonID(t *testing.T, s *store.Store, taskID int64) int64 {
	t.Helper()
	return taskID
}

// setTask puts a task in status, changed minutes after a fixed time.
func setTask(t *testing.T, dbURL string, taskID int64, status store.TaskStatus, project string, minutes int) {
	t.Helper()
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2, project = $3, updated_at = $4 WHERE id = $1`,
		taskID, string(status), project, at)
}

func TestWebTaskView(t *testing.T) {
	owner, web, dbURL := webStore(t)
	storetest.Exec(t, dbURL, `UPDATE tasks SET agent = 'claude-opus', effort = 'high', flag_local = true,
		mode = 'aws-apply', title = 'Deploy', origin = 'cluster-triage' WHERE id = 102`)
	setTask(t, dbURL, 102, store.StatusRunning, "courge", 5)
	id := gordonID(t, owner, 102)
	v, err := web.TaskView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	want := store.TaskRow{ID: 102, Project: "courge", Title: "Deploy", Status: store.StatusRunning,
		Mode: store.ModeAWSApply, Agent: "claude-opus", Effort: "high", Local: true, FixSuggestions: true,
		Origin: store.OriginClusterTriage}
	if v.ID != id || v.Row != want || !v.UpdatedAt.Equal(time.Date(2026, 12, 6, 12, 5, 0, 0, time.UTC)) ||
		v.CreatedAt.IsZero() {
		t.Fatalf("TaskView = %+v, want id %d, %+v, updated 12:05", v, id, want)
	}
	if _, err := web.TaskView(ctx, id+100); err != store.ErrNoTask {
		t.Fatalf("TaskView of an unknown id = %v, want ErrNoTask", err)
	}
}

func TestWebTasksByStatusAndProject(t *testing.T) {
	_, web, dbURL := webStore(t)
	setTask(t, dbURL, 101, store.StatusReview, "gordon", 1)
	setTask(t, dbURL, 102, store.StatusWaitingOnYou, "gordon", 2)
	setTask(t, dbURL, 103, store.StatusWaitingOnYou, "gordon", 9)
	setTask(t, dbURL, 104, store.StatusWaitingOnYou, "gordon", 5)
	setTask(t, dbURL, 105, store.StatusWaitingOnYou, "courge", 7)
	setTask(t, dbURL, 106, store.StatusDone, "gordon", 3)
	views, totals, err := web.Tasks(ctx, store.TaskQuery{Project: "gordon",
		Statuses: []store.TaskStatus{store.StatusWaitingOnYou, store.StatusReview}, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := taskIDs(views), []int64{101, 103, 104}; !reflect.DeepEqual(got, want) {
		t.Errorf("Tasks = %v, want %v (review, then waiting on you's two most recent)", got, want)
	}
	if want := map[store.TaskLane]int{{Status: store.StatusReview}: 1, {Status: store.StatusWaitingOnYou}: 3}; !reflect.DeepEqual(totals, want) {
		t.Errorf("totals = %v, want %v", totals, want)
	}
	views, totals, err = web.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusWaitingOnYou}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := taskIDs(views), []int64{103, 105, 104, 102}; !reflect.DeepEqual(got, want) ||
		totals[store.TaskLane{Status: store.StatusWaitingOnYou}] != 4 {
		t.Errorf("every project's Tasks = %v %v, want %v and 4", got, totals, want)
	}
}

func TestWebTasksTiesBreakByID(t *testing.T) {
	_, web, dbURL := webStore(t)
	for _, v := range []int64{101, 102, 103} {
		setTask(t, dbURL, v, store.StatusQueued, "gordon", 0)
	}
	views, _, err := web.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusQueued}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := taskIDs(views), []int64{103, 102, 101}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Tasks = %v, want %v (highest id first on equal times)", got, want)
	}
}

func taskIDs(views []store.TaskView) []int64 {
	out := make([]int64, len(views))
	for i, v := range views {
		out[i] = v.Row.ID
	}
	return out
}

func TestWebRelatedViewsAndEdges(t *testing.T) {
	owner, web, _ := webStore(t)
	rels := []store.TaskRelation{{Task: 102, Kind: store.RelationParent, Other: 101},
		{Task: 103, Kind: store.RelationParent, Other: 101}, {Task: 104, Kind: store.RelationParent, Other: 101},
		{Task: 103, Kind: store.RelationBlockedBy, Other: 102}, {Task: 104, Kind: store.RelationBlockedBy, Other: 105},
		{Task: 101, Kind: store.RelationRelated, Other: 106}, {Task: 101, Kind: store.RelationBlockedBy, Other: 105}}
	rows := []store.TaskRow{taskRow(101, store.StatusBacklog), taskRow(102, store.StatusBacklog),
		taskRow(103, store.StatusBacklog), taskRow(104, store.StatusBacklog)}
	if _, err := owner.SeedTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	g := func(v int64) int64 { return gordonID(t, owner, v) }
	related, err := web.RelatedViews(ctx, g(101))
	if err != nil {
		t.Fatal(err)
	}
	type kv struct {
		Kind store.RelatedKind
		ID   int64
	}
	var got []kv
	for _, r := range related {
		got = append(got, kv{r.Kind, r.Task.Row.ID})
	}
	want := []kv{{store.RelatedBlockedBy, 105}, {store.RelatedRelated, 106}, {store.RelatedSubtask, 102},
		{store.RelatedSubtask, 103}, {store.RelatedSubtask, 104}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RelatedViews = %v, want %v", got, want)
	}
	edges, err := web.BlockedByAmong(ctx, []int64{g(102), g(103), g(104)})
	if err != nil {
		t.Fatal(err)
	}
	if want := []store.BlockedByEdge{{Task: g(103), BlockedBy: g(102)}}; !reflect.DeepEqual(edges, want) {
		t.Errorf("BlockedByAmong = %v, want %v (104's blocker is no subtask)", edges, want)
	}
}

func TestWebFirstParents(t *testing.T) {
	owner, web, _ := webStore(t)
	rels := []store.TaskRelation{{Task: 102, Kind: store.RelationParent, Other: 104},
		{Task: 102, Kind: store.RelationParent, Other: 101}, {Task: 103, Kind: store.RelationParent, Other: 105},
		{Task: 104, Kind: store.RelationBlockedBy, Other: 105}, {Task: 106, Kind: store.RelationParent, Other: 101}}
	var rows []store.TaskRow
	for i := int64(101); i <= 106; i++ {
		rows = append(rows, taskRow(i, store.StatusBacklog))
	}
	if _, err := owner.SeedTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	g := func(v int64) int64 { return gordonID(t, owner, v) }
	parents, err := web.FirstParents(ctx, []int64{g(101), g(102), g(103), g(104)})
	if err != nil {
		t.Fatal(err)
	}
	type pair struct{ Task, Parent int64 }
	var got []pair
	for _, p := range parents {
		got = append(got, pair{p.Task, p.Parent.Row.ID})
	}
	// 102's lowest-id parent is 101 (synced first, so the lower id);
	// 106 is not asked for, 104 is only blocked.
	want := []pair{{g(102), 101}, {g(103), 105}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FirstParents = %v, want %v", got, want)
	}
}

// TestWebFirstOpenBlockers: 102's lowest-id open blocker is 101 (104
// blocks it too, but done); 103 blocks on nothing open (its only blocker,
// 105, is won't do); 106's open blocker (101) is not asked for; 107's two
// open blockers (109 and 108) name the lower id, 108, not the order they
// were related in.
func TestWebFirstOpenBlockers(t *testing.T) {
	owner, web, dbURL := webStore(t)
	rels := []store.TaskRelation{{Task: 102, Kind: store.RelationBlockedBy, Other: 104},
		{Task: 102, Kind: store.RelationBlockedBy, Other: 101}, {Task: 103, Kind: store.RelationBlockedBy, Other: 105},
		{Task: 106, Kind: store.RelationBlockedBy, Other: 101},
		{Task: 107, Kind: store.RelationBlockedBy, Other: 109}, {Task: 107, Kind: store.RelationBlockedBy, Other: 108}}
	var rows []store.TaskRow
	for i := int64(101); i <= 109; i++ {
		rows = append(rows, taskRow(i, store.StatusBacklog))
	}
	if _, err := owner.SeedTasks(ctx, rows, rels); err != nil {
		t.Fatal(err)
	}
	setTask(t, dbURL, 104, store.StatusDone, "gordon", 0)
	setTask(t, dbURL, 105, store.StatusWontDo, "gordon", 0)
	g := func(v int64) int64 { return gordonID(t, owner, v) }
	blockers, err := web.FirstOpenBlockers(ctx, []int64{g(101), g(102), g(103), g(107)})
	if err != nil {
		t.Fatal(err)
	}
	type pair struct{ Task, Blocker int64 }
	var got []pair
	for _, b := range blockers {
		got = append(got, pair{b.Task, b.Blocker.Row.ID})
	}
	if want := []pair{{g(102), 101}, {g(107), 108}}; !reflect.DeepEqual(got, want) {
		t.Errorf("FirstOpenBlockers = %v, want %v", got, want)
	}
}

// TestWebPlanningOf: each of 101 and 102's planning rows reads back by
// Gordon id; 103 was never planned, so it has no entry, and 104, planned
// but not among the requested ids, is not answered either.
func TestWebPlanningOf(t *testing.T) {
	owner, web, dbURL := webStore(t)
	storetest.Exec(t, dbURL, `INSERT INTO task_planning (task_id, request, state, reason, requested_at, updated_at, base_revision)
		VALUES (101, 'web-r1', 'planning', '', '2026-12-06T10:00:00Z', '2026-12-06T10:01:00Z', 0),
			(102, 'web-r2', 'superseded', 'started', '2026-12-06T09:00:00Z', '2026-12-06T09:05:00Z', 2),
			(104, 'web-r3', 'planning', '', '2026-12-06T10:00:00Z', '2026-12-06T10:01:00Z', 0)`)
	g := func(v int64) int64 { return gordonID(t, owner, v) }
	planning, err := web.PlanningOf(ctx, []int64{g(101), g(102), g(103)})
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		Task                                           int64
		Request, State, Reason, RequestedAt, UpdatedAt string
		BaseRevision                                   int
	}
	var got []row
	for _, p := range planning {
		got = append(got, row{p.Task, p.Request, p.State, p.Reason,
			p.RequestedAt.UTC().Format(time.RFC3339), p.UpdatedAt.UTC().Format(time.RFC3339), p.BaseRevision})
	}
	want := []row{
		{g(101), "web-r1", "planning", "", "2026-12-06T10:00:00Z", "2026-12-06T10:01:00Z", 0},
		{g(102), "web-r2", "superseded", "started", "2026-12-06T09:00:00Z", "2026-12-06T09:05:00Z", 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("PlanningOf = %+v, want %+v", got, want)
	}
}

func TestWebTaskRuns(t *testing.T) {
	owner, web, dbURL := webStore(t)
	inbox := accept(t, owner, "k")
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, inbox_id, identity, profile, state, phase, generation,
			created_at, updated_at) VALUES
		('vik-101-impl', 'vikunja-impl', $1, '{"task_id": 101, "variant": "claude-opus"}', '{}', 'finished',
			'Succeeded', 2, '2026-12-06T10:00:00Z', '2026-12-06T11:00:00Z'),
		('vik-101-steps', 'post-merge-steps', $1, '{"task_id": 101}', '{}', 'active', '', 1,
			'2026-12-06T12:00:00Z', '2026-12-06T12:00:00Z'),
		('vik-102-impl', 'vikunja-impl', $1, '{"task_id": 102}', '{}', 'active', '', 1,
			'2026-12-06T13:00:00Z', '2026-12-06T13:00:00Z')`, inbox)
	runs, err := web.TaskRuns(ctx, 101)
	if err != nil {
		t.Fatal(err)
	}
	at := func(h int) time.Time { return time.Date(2026, 12, 6, h, 0, 0, 0, time.UTC) }
	want := []store.RunView{
		{Name: "vik-101-steps", Family: "post-merge-steps", State: "active", Generation: 1, CreatedAt: at(12), UpdatedAt: at(12)},
		{Name: "vik-101-impl", Family: "vikunja-impl", Variant: "claude-opus", State: "finished", Phase: "Succeeded",
			Generation: 2, CreatedAt: at(10), UpdatedAt: at(11)}}
	if len(runs) != len(want) {
		t.Fatalf("TaskRuns = %+v, want %+v", runs, want)
	}
	for i := range want {
		r := runs[i]
		r.CreatedAt, r.UpdatedAt = r.CreatedAt.UTC(), r.UpdatedAt.UTC()
		if r != want[i] {
			t.Errorf("TaskRuns[%d] = %+v, want %+v", i, r, want[i])
		}
	}
}

func TestWebTaskPullRequestsAndProjects(t *testing.T) {
	_, web, dbURL := webStore(t)
	storetest.Exec(t, dbURL, `INSERT INTO task_pull_requests (repository, number, task_key) VALUES
		('sperano/gordon', 60, 101), ('sperano/gordon', 66, 101), ('sperano/vigie', 66, 101), ('sperano/gordon', 7, 102)`)
	links, err := web.TaskPullRequests(ctx, 101)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.PRLink{{Repository: "sperano/gordon", Number: 66, TaskID: 101},
		{Repository: "sperano/vigie", Number: 66, TaskID: 101}, {Repository: "sperano/gordon", Number: 60, TaskID: 101}}
	if !reflect.DeepEqual(links, want) {
		t.Errorf("TaskPullRequests = %v, want %v", links, want)
	}
	setTask(t, dbURL, 103, store.StatusBacklog, "courge", 0)
	projects, err := web.TaskProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"courge", "gordon"}; !reflect.DeepEqual(projects, want) {
		t.Errorf("TaskProjects = %v, want %v", projects, want)
	}
}

func TestWebPullRequestsOfSeveralTasks(t *testing.T) {
	owner, web, dbURL := webStore(t)
	storetest.Exec(t, dbURL, `INSERT INTO task_pull_requests (repository, number, task_key) VALUES
		('sperano/gordon', 7, 103), ('sperano/gordon', 60, 101), ('sperano/vigie', 66, 101),
		('sperano/gordon', 66, 101), ('sperano/gordon', 9, 102), ('sperano/gordon', 80, 103)`)
	g101, g103 := gordonID(t, owner, 101), gordonID(t, owner, 103)
	links, err := web.PullRequestsOf(ctx, []int64{g103, g101, g103 + g101})
	if err != nil {
		t.Fatal(err)
	}
	want := []store.PRLink{{Repository: "sperano/gordon", Number: 66, TaskID: g101},
		{Repository: "sperano/vigie", Number: 66, TaskID: g101}, {Repository: "sperano/gordon", Number: 60, TaskID: g101},
		{Repository: "sperano/gordon", Number: 80, TaskID: g103}, {Repository: "sperano/gordon", Number: 7, TaskID: g103}}
	if !reflect.DeepEqual(links, want) {
		t.Errorf("PullRequestsOf = %v, want %v", links, want)
	}
	if links, err := web.PullRequestsOf(ctx, nil); err != nil || len(links) != 0 {
		t.Errorf("PullRequestsOf(nil) = %v, %v; want none", links, err)
	}
}

func TestWebRoleReadsTheTranscript(t *testing.T) {
	owner, web, dbURL := webStore(t)
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (task_key, source, kind, body) VALUES
		(101, 'vikunja', 'owner_message', '<p>go</p>')`)
	entries, err := web.TaskTranscript(ctx, gordonID(t, owner, 101), 0, 10)
	if err != nil || len(entries) != 1 || entries[0].Body != "<p>go</p>" {
		t.Fatalf("TaskTranscript = %+v, %v; want task 101's one entry", entries, err)
	}
}

func TestWebLastMessages(t *testing.T) {
	owner, web, dbURL := webStore(t)
	// 101: its newest message is the agent reply, not the later notice
	// or run event; 102: the comment entered last, not the reply dated
	// later; 103: no message; 104: not asked for; 105: an owner message.
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (task_key, at, source, kind, author, body) VALUES
		(101, '2026-12-06T10:00:00Z', 'vikunja', 'owner_message', 'eric', '<p>go</p>'),
		(101, '2026-12-06T10:05:00Z', 'vikunja', 'agent_reply', 'claude-opus', '<p>done</p>'),
		(101, '2026-12-06T10:06:00Z', 'vikunja', 'notice', 'gordon', '<p>run</p>'),
		(101, '2026-12-06T10:07:00Z', 'gordon', 'run_event', 'claude-opus', ''),
		(102, '2026-12-06T11:30:00Z', 'vikunja', 'agent_reply', 'claude-opus', '<p>dated later</p>'),
		(102, '2026-12-06T11:00:00Z', 'github', 'comment', 'octo', 'looks good'),
		(103, '2026-12-06T12:00:00Z', 'gordon', 'notice', 'gordon', '<p>queued</p>'),
		(104, '2026-12-06T13:00:00Z', 'vikunja', 'owner_message', 'eric', '<p>later</p>'),
		(105, '2026-12-06T14:00:00Z', 'vikunja', 'owner_message', 'eric', '<p>ship it</p>')`)
	g := func(v int64) int64 { return gordonID(t, owner, v) }
	got, err := web.LastMessages(ctx, []int64{g(105), g(103), g(102), g(101)})
	if err != nil {
		t.Fatal(err)
	}
	type msg struct {
		Task         int64
		At           time.Time
		Source       store.TranscriptSource
		Kind         store.TranscriptKind
		Author, Body string
	}
	var have []msg
	for _, m := range got {
		have = append(have, msg{m.Task, m.Entry.At.UTC(), m.Entry.Source, m.Entry.Kind, m.Entry.Author, m.Entry.Body})
	}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 6, h, m, 0, 0, time.UTC) }
	want := []msg{{g(101), at(10, 5), store.SourceImported, store.KindAgentReply, "claude-opus", "<p>done</p>"},
		{g(102), at(11, 0), store.SourceGitHub, store.KindComment, "octo", "looks good"},
		{g(105), at(14, 0), store.SourceImported, store.KindOwnerMessage, "eric", "<p>ship it</p>"}}
	if !reflect.DeepEqual(have, want) {
		t.Errorf("LastMessages = %+v, want %+v", have, want)
	}
}

func TestWebRoleWritesNothingElse(t *testing.T) {
	owner, web, dbURL, name := webRole(t)
	accept(t, owner, "k")
	if v, err := web.SchemaVersions(ctx); err != nil || v != store.LatestVersions() {
		t.Fatalf("web SchemaVersions = %+v, %v; want %+v", v, err, store.LatestVersions())
	}
	conn := roleConn(t, dbURL, name)
	refused := map[string]string{
		"inbox read":       `SELECT body FROM inbox LIMIT 1`,
		"inbox insert":     `INSERT INTO inbox (source, delivery_key) VALUES ('vikunja', 'x')`,
		"task update":      `UPDATE tasks SET status = 'done'`,
		"run profile":      `SELECT profile FROM runs LIMIT 1`,
		"run task":         `SELECT task FROM runs LIMIT 1`,
		"decisions":        `SELECT 1 FROM decisions LIMIT 1`,
		"actions":          `SELECT 1 FROM actions LIMIT 1`,
		"settings rename":  `UPDATE project_settings SET project = 'x'`,
		"settings created": `UPDATE project_settings SET created_at = now()`,
		"settings insert":  `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots) VALUES ('x', 'a', 'do', 0)`,
		"settings delete":  `DELETE FROM project_settings`,
		"transcript write": `INSERT INTO transcript_entries (task_key, source, kind) VALUES (101, 'gordon', 'notice')`,
		"relation delete":  `DELETE FROM task_relations`,
	}
	for name, q := range refused {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", name, err)
		}
	}
}

func TestGrantRefusesTheWebRoleForAnotherMode(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	shared := role(t, dbURL)
	for name, r := range map[string]store.Roles{"receiver": {Receiver: shared, Web: shared},
		"worker": {Worker: shared, Web: shared}} {
		if err := owner.Grant(ctx, r); err != store.ErrSameRole {
			t.Errorf("Grant with the %s's role as web = %v, want ErrSameRole", name, err)
		}
	}
}

func TestGrantReusedWorkerRoleAsWebKeepsNoWrite(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	reused := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: reused}); err != nil {
		t.Fatal(err)
	}
	if err := owner.Grant(ctx, store.Roles{Web: reused}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, reused, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if _, err := ws.TaskProjects(ctx); err != nil {
		t.Fatalf("web TaskProjects = %v", err)
	}
	conn := roleConn(t, dbURL, reused)
	if _, err := conn.Exec(ctx, `INSERT INTO tasks (project, title, status, mode)
		VALUES ('gordon', 'T', 'backlog', 'do')`); !denied(err) {
		t.Fatalf("former worker's task insert = %v, want permission denied", err)
	}
}

// TestWebRoleReadsProjectSettings: the web role reads a project's
// defaults, which a new task takes (the new-task form, the quick-add
// line).
func TestWebRoleReadsProjectSettings(t *testing.T) {
	owner, web, _, _ := webRole(t)
	if _, err := owner.SeedProjectSettings(ctx, []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-fable",
		DefaultMode: store.ModeAsk, DefaultEffort: "low"}}); err != nil {
		t.Fatal(err)
	}
	got, err := web.ProjectSettings(ctx, "gordon")
	if err != nil || got.DefaultAgent != "claude-fable" || got.DefaultMode != store.ModeAsk || got.DefaultEffort != "low" {
		t.Fatalf("web ProjectSettings = %+v, %v", got, err)
	}
	if _, err := web.ProjectSettings(ctx, "nowhere"); err != store.ErrNoProjectSettings {
		t.Fatalf("web ProjectSettings of no project = %v, want ErrNoProjectSettings", err)
	}
}

// proposal is an agent's subtask proposal of task 101: its Gordon id
// and its state.
type proposal struct {
	subtask int64
	state   string
}

// proposeSubtasks records proposals.
func proposeSubtasks(t *testing.T, dbURL string, proposals []proposal) {
	t.Helper()
	for _, p := range proposals {
		storetest.Exec(t, dbURL, `INSERT INTO agent_subtasks (parent, key, batch, position, title, mode, state, subtask)
			VALUES (101, $1, 'b', $2, 'x', 'do', $3, $4)`, fmt.Sprintf("k%d", p.subtask), p.subtask, p.state, p.subtask)
	}
}

func TestWebTasksSplitApproval(t *testing.T) {
	_, web, dbURL := webStore(t)
	for i, v := range []int64{101, 102, 103, 104, 105, 106} {
		setTask(t, dbURL, v, store.StatusBacklog, "gordon", i)
	}
	setTask(t, dbURL, 104, store.StatusDone, "gordon", 3)
	setTask(t, dbURL, 106, store.StatusQueued, "gordon", 5)
	proposeSubtasks(t, dbURL, []proposal{{102, "proposed"}, {103, "approved"}, {104, "proposed"}, {105, "proposed"},
		{106, "proposed"}})
	views, totals, err := web.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog,
		store.StatusQueued, store.StatusDone}, Limit: 1, SplitApproval: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := taskIDs(views), []int64{103, 104, 106}; !reflect.DeepEqual(got, want) {
		t.Errorf("split Tasks = %v, want %v (each lane's most recent, by status: backlog, done, awaiting)", got, want)
	}
	backlog := store.TaskLane{Status: store.StatusBacklog}
	if want := map[store.TaskLane]int{backlog: 2, store.ApprovalLane: 3, {Status: store.StatusDone}: 1}; !reflect.DeepEqual(totals, want) {
		t.Errorf("split totals = %v, want %v (one lane of 102, 105 and 106 across statuses; approved 103 and done 104 are not awaiting)",
			totals, want)
	}
	if got := awaitingIDs(views); !reflect.DeepEqual(got, []int64{106}) {
		t.Errorf("awaiting approval = %v, want [106]", got)
	}
	views, totals, err = web.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[store.TaskLane]int{backlog: 4}; !reflect.DeepEqual(totals, want) {
		t.Errorf("unsplit totals = %v, want %v", totals, want)
	}
	if got := awaitingIDs(views); !reflect.DeepEqual(got, []int64{105, 102}) {
		t.Errorf("unsplit awaiting approval = %v, want [105 102]", got)
	}
}

// TestWebTasksSplitApprovalGordonOnly: a Gordon-only subtask (no imported
// key, its proposal naming its Gordon id) still proposed is in the approval
// lane, and leaves it for its status's once approved.
func TestWebTasksSplitApprovalGordonOnly(t *testing.T) {
	owner, web, dbURL := webStore(t)
	sub := newGordon(t, owner, "subtask:101/1")
	proposeSubtasks(t, dbURL, []proposal{{sub, "proposed"}})
	query := store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog}, Limit: 10, SplitApproval: true}
	views, totals, err := web.Tasks(ctx, query)
	if err != nil {
		t.Fatal(err)
	}
	if got := awaitingGordonIDs(views); !reflect.DeepEqual(got, []int64{sub}) {
		t.Errorf("awaiting approval = %v, want [%d]", got, sub)
	}
	backlog := store.TaskLane{Status: store.StatusBacklog}
	if want := map[store.TaskLane]int{backlog: 6, store.ApprovalLane: 1}; !reflect.DeepEqual(totals, want) {
		t.Errorf("split totals = %v, want %v", totals, want)
	}
	storetest.Exec(t, dbURL, `UPDATE agent_subtasks SET state = 'approved' WHERE subtask = $1`, sub)
	views, totals, err = web.Tasks(ctx, query)
	if err != nil {
		t.Fatal(err)
	}
	if got := awaitingGordonIDs(views); got != nil {
		t.Errorf("approved: awaiting approval = %v, want none", got)
	}
	if want := map[store.TaskLane]int{backlog: 7}; !reflect.DeepEqual(totals, want) {
		t.Errorf("approved: totals = %v, want %v", totals, want)
	}
}

// awaitingGordonIDs are the Gordon ids of the views awaiting approval, in
// order.
func awaitingGordonIDs(views []store.TaskView) []int64 {
	var out []int64
	for _, v := range views {
		if v.AwaitingApproval {
			out = append(out, v.ID)
		}
	}
	return out
}

// awaitingIDs are the Gordon ids of the views awaiting approval, in order.
func awaitingIDs(views []store.TaskView) []int64 {
	var out []int64
	for _, v := range views {
		if v.AwaitingApproval {
			out = append(out, v.Row.ID)
		}
	}
	return out
}
