package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/pushtask"
	"github.com/sperano/gordon/internal/worker"
)

const (
	pushSHA   = "4f2a9c1e0b7d3a5c8e6f1a2b3c4d5e6f7a8b9c0d"
	pushOther = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"
	// syncLabel is the rule's label in the fake.
	syncLabel, syncLabelID = "sync", 9
)

// taskFilter is the filter ProjectTasks sends.
var taskFilter = regexp.MustCompile(`^done = (true|false) && project = (\d+)$`)

func init() {
	routes = append(routes,
		fakeRoute{"GET", regexp.MustCompile(`^/tasks$`), (*fakeVikunja).listTasks},
		fakeRoute{"PUT", regexp.MustCompile(`^/projects/(\d+)/tasks$`), (*fakeVikunja).createTask},
		fakeRoute{"DELETE", regexp.MustCompile(`^/tasks/(\d+)/assignees/(\d+)$`), (*fakeVikunja).unassign})
}

// listTasks serves GET /tasks for ProjectTasks's filter, newest first,
// keeping with a search s only the titles that contain it, case
// insensitively, as Vikunja's title search does; any other filter or
// order is refused.
func (f *fakeVikunja) listTasks(w http.ResponseWriter, r *http.Request, _ []int64) {
	if f.refuseTaskLists > 0 {
		f.refuseTaskLists--
		http.Error(w, "down", http.StatusInternalServerError)
		return
	}
	q := r.URL.Query()
	m := taskFilter.FindStringSubmatch(q.Get("filter"))
	if m == nil || q.Get("sort_by") != "id" || q.Get("order_by") != "desc" {
		http.Error(w, "unsupported filter or order", http.StatusBadRequest)
		return
	}
	project, _ := strconv.ParseInt(m[2], 10, 64)
	search, searched := q["s"]
	if searched {
		f.searches = append(f.searches, search[0])
	}
	var out []Task
	for _, t := range f.tasks {
		if t.ProjectID == project && t.Done == (m[1] == "true") &&
			(!searched || strings.Contains(strings.ToLower(t.Title), strings.ToLower(search[0]))) {
			out = append(out, *t)
		}
	}
	slices.SortFunc(out, func(a, b Task) int { return int(b.ID - a.ID) })
	if f.repeatTaskPages {
		reply(w, out[:min(len(out), commentsPageSize)])
		return
	}
	reply(w, paged(r, out))
}

// unassign takes a user off a task.
func (f *fakeVikunja) unassign(w http.ResponseWriter, _ *http.Request, ids []int64) {
	t := f.task(w, ids[0])
	if t == nil {
		return
	}
	t.Assignees = slices.DeleteFunc(t.Assignees, func(u User) bool { return u.ID == ids[1] })
	reply(w, map[string]string{})
}

// createTask creates a task as Gordon, in each manual view's first
// bucket, assigned to the project users asked for.
func (f *fakeVikunja) createTask(w http.ResponseWriter, r *http.Request, ids []int64) {
	var body struct {
		Title, Description string
		Assignees          []struct{ ID int64 }
	}
	raw, _ := io.ReadAll(r.Body)
	f.createBodies = append(f.createBodies, string(raw))
	if err := json.Unmarshal(raw, &body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f.nextID++
	t := &Task{ID: f.nextID, ProjectID: ids[0], Title: body.Title, Description: body.Description,
		CreatedBy: User{ID: 80, Username: gordon}}
	for _, a := range body.Assignees {
		for _, u := range f.users[ids[0]] {
			if u.ID == a.ID && !f.createDropsAssignees {
				t.Assignees = append(t.Assignees, u)
			}
		}
	}
	if f.createAddsAssignee != nil {
		t.Assignees = append(t.Assignees, *f.createAddsAssignee)
	}
	for _, v := range f.views[ids[0]] {
		if v.Manual() && len(f.buckets[v.ID]) > 0 {
			t.Buckets = append(t.Buckets, f.buckets[v.ID][0])
		}
	}
	f.tasks[t.ID] = t
	if f.createWithoutID {
		reply(w, map[string]string{"title": t.Title})
		return
	}
	reply(w, t)
}

// pushFake is the board of project 3 with the rule's label.
func pushFake(t *testing.T) *fakeVikunja {
	f := newFake(t)
	f.board()
	f.labels = append(f.labels, Label{ID: syncLabelID, Title: syncLabel})
	return f
}

func pushRule() profile.PushTask {
	return profile.PushTask{Name: "agentshared", Repository: "sperano/hollingsworth", Branch: "main",
		Paths: []string{"helm/kelos/agentshared/**"}, ProjectID: 3, Title: "Sync agentshared {short_sha}",
		Description: "<p>Run the sync.</p>", Labels: []string{syncLabel}, Agent: "claude-opus"}
}

func pushExecutor(f *fakeVikunja, rules ...profile.PushTask) *Executor {
	ex := executor(f, nil)
	ex.PushTasks = rules
	return ex
}

// pushTasks are the project's tasks created since the fake started.
func pushTasks(f *fakeVikunja) []Task {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Task
	for _, t := range f.tasks {
		if t.ProjectID == 3 {
			out = append(out, *t)
		}
	}
	slices.SortFunc(out, func(a, b Task) int { return int(a.ID - b.ID) })
	return out
}

// marked is a task of project 3 carrying the rule's mark for sha.
func marked(id int64, rule, sha, creator string, done bool) Task {
	return Task{ID: id, ProjectID: 3, Done: done, CreatedBy: User{Username: creator},
		Description: "<p>" + pushtask.MarkText(rule, sha) + "</p>"}
}

// TestCreatePushTask: the task is created as titled and described,
// assigned in the create, labelled and moved to Doing in every manual
// view; it does not get the in-progress label, which the run's claim adds.
func TestCreatePushTask(t *testing.T) {
	f := pushFake(t)
	ex := pushExecutor(f, pushRule())
	a := action.PushTask(3, "agentshared", pushSHA)
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	tasks := pushTasks(f)
	if len(tasks) != 1 {
		t.Fatalf("%d tasks, want 1", len(tasks))
	}
	got := f.get(tasks[0].ID)
	wantDesc := "<p>Run the sync.</p>\n<p>Created by Gordon for a push to <code>sperano/hollingsworth</code> <code>main</code> at <code>" +
		pushSHA + "</code>.</p>\n<p><code>gordon:push-task=agentshared@" + pushSHA + "</code></p>"
	if got.Title != "Sync agentshared 4f2a9c1" || got.Description != wantDesc {
		t.Fatalf("title %q description %q", got.Title, got.Description)
	}
	labels := []string{}
	for _, l := range got.Labels {
		labels = append(labels, l.Title)
	}
	if !slices.Equal(labels, []string{syncLabel}) {
		t.Fatalf("labels %v, want only %s", labels, syncLabel)
	}
	if len(got.Assignees) != 1 || got.Assignees[0].Username != "claude-opus" {
		t.Fatalf("assignees %+v", got.Assignees)
	}
	if f.inBucket(got.ID, 1) != "Doing" || f.inBucket(got.ID, 3) != "Doing" {
		t.Fatalf("buckets %+v, want Doing in both manual views", got.Buckets)
	}
	want := []string{"PUT /projects/3/tasks", "PUT /tasks/1001/labels",
		"POST /projects/3/views/1/buckets/11/tasks", "POST /projects/3/views/3/buckets/31/tasks"}
	if !slices.Equal(f.writes, want) {
		t.Fatalf("writes %v, want %v", f.writes, want)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
}

// TestCreatePushTaskAssignsWhenTheCreateDidNot: a Vikunja that ignores
// the create's assignees gets the agent user assigned before the move.
func TestCreatePushTaskAssignsWhenTheCreateDidNot(t *testing.T) {
	f := pushFake(t)
	f.createDropsAssignees = true
	if err := pushExecutor(f, pushRule()).Execute(ctx, action.PushTask(3, "agentshared", pushSHA)); err != nil {
		t.Fatal(err)
	}
	got := f.get(1001)
	if len(got.Assignees) != 1 || got.Assignees[0].Username != "claude-opus" {
		t.Fatalf("assignees %+v", got.Assignees)
	}
	if i := slices.Index(f.writes, "PUT /tasks/1001/assignees"); i < 0 || i > slices.Index(f.writes, "POST /projects/3/views/1/buckets/11/tasks") {
		t.Fatalf("writes %v, want the assignment before the move", f.writes)
	}
}

// TestCreatePushTaskDedupe: an undone task Gordon created for the rule,
// for another commit, creates nothing; other tasks do not count.
func TestCreatePushTaskDedupe(t *testing.T) {
	cases := []struct {
		name     string
		existing Task
		creates  bool
	}{
		{"undone, same rule", marked(50, "agentshared", pushOther, gordon, false), false},
		{"undone, by another user", marked(50, "agentshared", pushOther, "eric", false), true},
		{"done, same rule", marked(50, "agentshared", pushOther, gordon, true), true},
		{"undone, other rule", marked(50, "other", pushOther, gordon, false), true},
		{"same commit, done", marked(50, "agentshared", pushSHA, gordon, true), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := pushFake(t)
			f.put(tc.existing)
			ex := pushExecutor(f, pushRule())
			a := action.PushTask(3, "agentshared", pushSHA)
			applied, err := ex.Recover(ctx, a)
			if err != nil || applied == tc.creates {
				t.Fatalf("Recover = %v, %v, want applied %v", applied, err, !tc.creates)
			}
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			if n := len(pushTasks(f)); n != 1+map[bool]int{true: 1}[tc.creates] {
				t.Fatalf("%d tasks, want creates=%v", n, tc.creates)
			}
			if !tc.creates && len(f.writes) != 0 {
				t.Fatalf("writes %v, want none", f.writes)
			}
		})
	}
}

// TestCreatePushTaskRecoversALostCreate: a create whose answer was lost
// is found again by its mark and set up, never created twice.
func TestCreatePushTaskRecoversALostCreate(t *testing.T) {
	f := pushFake(t)
	f.failNext["PUT ^/projects/(\\d+)/tasks$"] = true
	ex := pushExecutor(f, pushRule())
	a := action.PushTask(3, "agentshared", pushSHA)
	if err := ex.Execute(ctx, a); !worker.IsAmbiguous(err) {
		t.Fatalf("Execute = %v, want ambiguous", err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v, want found but not set up", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	tasks := pushTasks(f)
	if len(tasks) != 1 || f.inBucket(tasks[0].ID, 1) != "Doing" || len(tasks[0].Labels) != 1 {
		t.Fatalf("tasks %+v, want one set up", tasks)
	}
	if n := strings.Count(strings.Join(f.writes, "\n"), "PUT /projects/3/tasks"); n != 1 {
		t.Fatalf("%d creates, want 1", n)
	}
}

// createOnLock creates the twin task (another worker winning the race)
// before running fn.
type createOnLock struct{ f *fakeVikunja }

func (l createOnLock) WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error {
	if target != "vikunja/project/3" {
		return context.Canceled
	}
	l.f.put(marked(60, "agentshared", pushOther, gordon, false))
	return fn(ctx)
}

// TestCreatePushTaskChecksAgainUnderTheLock: a task another worker
// created between the first check and the project's lock is the dedupe.
func TestCreatePushTaskChecksAgainUnderTheLock(t *testing.T) {
	f := pushFake(t)
	ex := pushExecutor(f, pushRule())
	ex.Lock = createOnLock{f}
	if err := ex.Execute(ctx, action.PushTask(3, "agentshared", pushSHA)); err != nil {
		t.Fatal(err)
	}
	if n := len(pushTasks(f)); n != 1 {
		t.Fatalf("%d tasks, want only the other worker's", n)
	}
}

// TestCreatePushTaskLabelMissing: a label Gordon cannot see is reported
// and refuses the action before anything is created.
func TestCreatePushTaskLabelMissing(t *testing.T) {
	f := pushFake(t)
	rule := pushRule()
	rule.Labels = []string{syncLabel, "hidden"}
	ex := pushExecutor(f, rule)
	var reported []string
	ex.LabelMissing = func(rule, label string) { reported = append(reported, rule+"/"+label) }
	err := ex.Execute(ctx, action.PushTask(3, "agentshared", pushSHA))
	if !worker.IsPermanent(err) || !strings.Contains(err.Error(), `no label titled "hidden" visible to Gordon`) {
		t.Fatalf("Execute = %v, want a permanent missing-label error", err)
	}
	if !slices.Equal(reported, []string{"agentshared/hidden"}) {
		t.Fatalf("reported %v", reported)
	}
	if len(f.writes) != 0 || len(pushTasks(f)) != 0 {
		t.Fatalf("writes %v, want none", f.writes)
	}
	ex.LabelMissing = nil // unset: still refused
	if err := ex.Execute(ctx, action.PushTask(3, "agentshared", pushSHA)); !worker.IsPermanent(err) {
		t.Fatalf("Execute without a reporter = %v, want permanent", err)
	}
}

// TestCreatePushTaskRefusals: an agent without access to the project, an
// unknown rule, a rule of another project and a task target are refused
// for good, with nothing written.
func TestCreatePushTaskRefusals(t *testing.T) {
	stranger := pushRule()
	stranger.Agent = "gpt-sol"
	elsewhere := pushRule()
	elsewhere.ProjectID = 4
	cases := map[string]struct {
		rule profile.PushTask
		a    action.Action
		want string
	}{
		"agent without access": {stranger, action.PushTask(3, "agentshared", pushSHA), `no Vikunja user "gpt-sol"`},
		"unknown rule":         {pushRule(), action.PushTask(3, "gone", pushSHA), `no push task rule "gone"`},
		"other project":        {elsewhere, action.PushTask(3, "agentshared", pushSHA), "creates in project 4, not 3"},
		"task target": {pushRule(), action.Action{Kind: action.CreatePushTask, Target: action.VikunjaTask(3),
			Value: "agentshared", Detail: pushSHA}, "needs a project target"},
	}
	for name, tc := range cases {
		f := pushFake(t)
		err := pushExecutor(f, tc.rule).Execute(ctx, tc.a)
		if !worker.IsPermanent(err) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: Execute = %v, want permanent %q", name, err, tc.want)
		}
		if len(f.writes) != 0 {
			t.Errorf("%s: writes %v", name, f.writes)
		}
	}
}

// TestCreatePushTaskReadsOnlyTheNewestDoneTask: a done task of the
// commit behind a newer done task of another commit is not looked for,
// so the commit gets a new task (an old push redelivered by hand).
func TestCreatePushTaskReadsOnlyTheNewestDoneTask(t *testing.T) {
	f := pushFake(t)
	f.put(marked(70, "agentshared", pushSHA, gordon, true))
	f.put(marked(71, "agentshared", pushOther, gordon, true))
	if err := pushExecutor(f, pushRule()).Execute(ctx, action.PushTask(3, "agentshared", pushSHA)); err != nil {
		t.Fatal(err)
	}
	want := []string{"PUT /projects/3/tasks", "PUT /tasks/1001/labels",
		"POST /projects/3/views/1/buckets/11/tasks", "POST /projects/3/views/3/buckets/31/tasks"}
	if !slices.Equal(f.writes, want) {
		t.Fatalf("writes %v, want %v", f.writes, want)
	}
}

// TestCreatePushTaskLeavesADoneTask: the commit's task done before its
// setup finished is left as it is.
func TestCreatePushTaskLeavesADoneTask(t *testing.T) {
	f := pushFake(t)
	f.put(marked(70, "agentshared", pushSHA, gordon, true))
	ex := pushExecutor(f, pushRule())
	if err := ex.createPushTask(ctx, action.PushTask(3, "agentshared", pushSHA)); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 0 {
		t.Fatalf("writes %v, want none", f.writes)
	}
}

// inBuckets is the task's card in a bucket of each manual view of the
// board: title is To-Do, Doing or Review.
func inBuckets(title string) []Bucket {
	i := map[string]int64{"To-Do": 0, "Doing": 1, "Review": 2}[title]
	return []Bucket{{ID: 10 + i, Title: title, ViewID: 1}, {ID: 30 + i, Title: title, ViewID: 3}}
}

// setUp is the commit's undone task with the rule's label and agent, its
// card in bucket.
func setUp(id int64, bucket string, extra ...Label) Task {
	t := marked(id, "agentshared", pushSHA, gordon, false)
	t.Labels = append([]Label{{ID: syncLabelID, Title: syncLabel}}, extra...)
	t.Assignees = []User{{ID: 7, Username: "claude-opus"}}
	t.Buckets = inBuckets(bucket)
	return t
}

// TestCreatePushTaskLeavesAClaimedTask: a commit's task its run claimed
// (in progress) and moved on to Review is applied and never moved back
// to Doing, by a later catch-up of the same head.
func TestCreatePushTaskLeavesAClaimedTask(t *testing.T) {
	f := pushFake(t)
	f.put(setUp(70, "Review", Label{ID: 1, Title: "in progress"}))
	ex := pushExecutor(f, pushRule())
	a := action.PushTask(3, "agentshared", pushSHA)
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 0 || f.inBucket(70, 1) != "Review" {
		t.Fatalf("writes %v, bucket %s, want none and Review", f.writes, f.inBucket(70, 1))
	}
}

// TestCreatePushTaskMovesAnUnclaimedTask: a labelled, assigned task not
// in Doing and not claimed (its setup stopped before the move) is not
// applied, and Execute moves it.
func TestCreatePushTaskMovesAnUnclaimedTask(t *testing.T) {
	f := pushFake(t)
	f.put(setUp(70, "To-Do"))
	ex := pushExecutor(f, pushRule())
	a := action.PushTask(3, "agentshared", pushSHA)
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v, want not applied", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /projects/3/views/1/buckets/11/tasks", "POST /projects/3/views/3/buckets/31/tasks"}
	if !slices.Equal(f.writes, want) {
		t.Fatalf("writes %v, want %v", f.writes, want)
	}
}

// TestCreatePushTaskReplacesAnotherAgent: an agent user the project's
// auto-assignment added besides the rule's is taken off before the
// move, so the rule's agent runs the task alone.
func TestCreatePushTaskReplacesAnotherAgent(t *testing.T) {
	f := pushFake(t)
	sol := User{ID: 9, Username: "gpt-sol"}
	f.users[3] = append(f.users[3], sol)
	f.createDropsAssignees, f.createAddsAssignee = true, &sol
	ex := pushExecutor(f, pushRule())
	a := action.PushTask(3, "agentshared", pushSHA)
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	got := f.get(1001)
	if len(got.Assignees) != 1 || got.Assignees[0].Username != "claude-opus" {
		t.Fatalf("assignees %+v, want only claude-opus", got.Assignees)
	}
	want := []string{"PUT /projects/3/tasks", "PUT /tasks/1001/labels", "PUT /tasks/1001/assignees",
		"DELETE /tasks/1001/assignees/9", "POST /projects/3/views/1/buckets/11/tasks", "POST /projects/3/views/3/buckets/31/tasks"}
	if !slices.Equal(f.writes, want) {
		t.Fatalf("writes %v, want %v", f.writes, want)
	}
	// Both agents on a set-up task: not applied until the other is off.
	f.put(setUp(70, "Doing"))
	twin := f.get(70)
	twin.Assignees = append(twin.Assignees, sol)
	f.put(twin)
	if applied, err := pushExecutor(f, pushRule()).pushTaskReady(ctx, pushPlan{rule: pushRule(), task: twin}); err != nil || applied {
		t.Fatalf("ready with two agents = %v, %v, want not", applied, err)
	}
	sole := setUp(71, "Doing")
	sole.Assignees = []User{sol}
	f.put(sole)
	if applied, err := pushExecutor(f, pushRule()).pushTaskReady(ctx, pushPlan{rule: pushRule(), task: sole}); err != nil || applied {
		t.Fatalf("ready without the rule agent = %v, %v, want not", applied, err)
	}
}

// TestCreatePushTaskWithoutAnID: a create answered without an id is
// ambiguous; the retry finds the task by its mark and creates no other.
func TestCreatePushTaskWithoutAnID(t *testing.T) {
	f := pushFake(t)
	f.createWithoutID = true
	ex := pushExecutor(f, pushRule())
	a := action.PushTask(3, "agentshared", pushSHA)
	err := ex.Execute(ctx, a)
	if !worker.IsAmbiguous(err) || !strings.Contains(err.Error(), "vikunja created a task in project 3 without an id") {
		t.Fatalf("Execute = %v, want ambiguous", err)
	}
	f.createWithoutID = false
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if tasks := pushTasks(f); len(tasks) != 1 || f.inBucket(tasks[0].ID, 1) != "Doing" {
		t.Fatalf("tasks %+v, want one set up", tasks)
	}
}

// TestCreatePushTaskFindsTheDedupePastThePage: the rule's undone task
// past the first page of newer tasks is still the dedupe.
func TestCreatePushTaskFindsTheDedupePastThePage(t *testing.T) {
	f := pushFake(t)
	f.put(marked(10, "agentshared", pushOther, gordon, false))
	projectTasks(f, 100, commentsPageSize+1, false)
	if err := pushExecutor(f, pushRule()).Execute(ctx, action.PushTask(3, "agentshared", pushSHA)); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 0 {
		t.Fatalf("writes %v, want none", f.writes)
	}
}

// TestCreatePushTaskPastThePageCap: done tasks past the cap with no task
// of the rule among them create the commit's task; undone ones past the
// cap are an error and create nothing.
func TestCreatePushTaskPastThePageCap(t *testing.T) {
	f := pushFake(t)
	projectTasks(f, 1, maxSearchPages*commentsPageSize, true)
	a := action.PushTask(3, "agentshared", pushSHA)
	if err := pushExecutor(f, pushRule()).Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if n := len(f.writes); n == 0 || f.writes[0] != "PUT /projects/3/tasks" {
		t.Fatalf("writes %v, want the create", f.writes)
	}
	g := pushFake(t)
	projectTasks(g, 1, maxSearchPages*commentsPageSize, false)
	if err := pushExecutor(g, pushRule()).Execute(ctx, a); !errors.Is(err, ErrTaskPages) {
		t.Fatalf("Execute = %v, want ErrTaskPages", err)
	}
	if len(g.writes) != 0 {
		t.Fatalf("writes %v, want none", g.writes)
	}
}
