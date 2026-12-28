package worker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// fakeTaskPRs links task 5 to sperano/sillage#12, or fails.
type fakeTaskPRs struct {
	err   error
	reads int
}

func (f *fakeTaskPRs) TaskPullRequest(_ context.Context, id int64) (string, int, bool, error) {
	f.reads++
	if f.err != nil {
		return "", 0, false, f.err
	}
	if id != 5 {
		return "", 0, false, nil
	}
	return "sperano/sillage", 12, true, nil
}

// fakeDefaults holds sillage's settings and each project's auto-merge
// default (off for one it does not name), or fails: err every read,
// autoMergeErr the auto-merge default's, settingsErr the settings'.
type fakeDefaults struct {
	err          error
	autoMergeErr error
	settingsErr  error
	agentsErr    error
	autoMerge    map[string]bool
	projects     []string
	// global are the global settings' default agents, sessionAgents
	// sillage's chat and planning agents; agentReads the projects whose
	// default agents were read.
	global        store.AgentDefaults
	sessionAgents store.SessionAgents
	agentReads    []string
}

// AgentDefaults reads sillage's row (gpt-sol and sessionAgents), no row
// for any other project, and the global agents.
func (f *fakeDefaults) AgentDefaults(_ context.Context, project string) (store.AgentDefaultLevels, error) {
	f.agentReads = append(f.agentReads, project)
	if err := cmp.Or(f.agentsErr, f.err); err != nil {
		return store.AgentDefaultLevels{}, err
	}
	d := store.AgentDefaultLevels{Global: f.global}
	if project == "sillage" {
		d.Project = store.AgentDefaults{Implementation: "gpt-sol", SessionAgents: f.sessionAgents}
	}
	return d, nil
}

func (f *fakeDefaults) AutoMergeDefault(_ context.Context, project string) (bool, error) {
	if err := cmp.Or(f.autoMergeErr, f.err); err != nil {
		return false, err
	}
	return f.autoMerge[project], nil
}

func (f *fakeDefaults) ProjectSettings(_ context.Context, project string) (store.ProjectSettings, error) {
	f.projects = append(f.projects, project)
	if err := cmp.Or(f.settingsErr, f.err); err != nil {
		return store.ProjectSettings{}, err
	}
	if project != "sillage" {
		return store.ProjectSettings{}, store.ErrNoProjectSettings
	}
	return store.ProjectSettings{Project: project, DefaultAgent: "gpt-sol", DefaultMode: store.ModeAsk,
		DefaultEffort: "high"}, nil
}

// createIn is a parsed create-task in project.
func createIn(t *testing.T, project string) event.Event {
	t.Helper()
	raw, err := json.Marshal(event.Command{Key: "k", Name: event.CommandCreateTask, Project: project,
		NewTask: &event.CommandNewTask{Title: "T"}})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.ParseCommand(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// TestStateReaderReadsACreateTasksDefaults: a create-task reads its
// project's settings (empty ones for a project without a row), no task,
// and nothing for a project the configuration lacks.
func TestStateReaderReadsACreateTasksDefaults(t *testing.T) {
	defaults := &fakeDefaults{autoMerge: map[string]bool{"sillage": true, "vigie": true}}
	tasks := commandTasks()
	sr := StateReader{Config: profiletest.Defaults(), Tasks: tasks, Defaults: defaults}
	st, err := sr.Read(context.Background(), createIn(t, "sillage"), replay.Ledger{})
	want := route.ProjectDefaults{Agent: "gpt-sol", Mode: "ask", Effort: "high", AutoMerge: true}
	if err != nil || st.Defaults == nil || !reflect.DeepEqual(*st.Defaults, want) || st.Task != nil {
		t.Fatalf("state %+v (%v), want sillage's defaults %+v and no task", st, err, want)
	}
	st, err = sr.Read(context.Background(), createIn(t, "vigie"), replay.Ledger{})
	if err != nil || st.Defaults == nil || !reflect.DeepEqual(*st.Defaults, route.ProjectDefaults{AutoMerge: true}) {
		t.Fatalf("project without settings: state %+v (%v), want empty defaults but the global auto-merge", st, err)
	}
	st, err = sr.Read(context.Background(), createIn(t, "nowhere"), replay.Ledger{})
	if err != nil || st.Defaults != nil || len(defaults.projects) != 2 {
		t.Fatalf("unconfigured project: state %+v (%v), reads %v, want no settings read", st, err, defaults.projects)
	}
}

func TestStateReaderCreateTaskFailuresLeaveTheDefaultsUnread(t *testing.T) {
	down := errors.New("down")
	for name, c := range map[string]struct {
		d    ProjectDefaults
		want error
	}{
		"read":            {&fakeDefaults{err: down}, down},
		"auto-merge read": {&fakeDefaults{autoMergeErr: down}, down},
		"settings read after auto-merge": {&fakeDefaults{settingsErr: down,
			autoMerge: map[string]bool{"sillage": true}}, down},
		"no reader": {nil, errNoDefaults},
	} {
		t.Run(name, func(t *testing.T) {
			sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Defaults: c.d}
			st, err := sr.Read(context.Background(), createIn(t, "sillage"), replay.Ledger{})
			if !errors.Is(err, c.want) || st.Defaults != nil {
				t.Fatalf("state %+v (%v), want no defaults and %v", st, err, c.want)
			}
		})
	}
}

// commandOn is a parsed command name on task.
func commandOn(t *testing.T, task int64, name event.CommandName) event.Event {
	t.Helper()
	raw, err := json.Marshal(event.Command{Key: "k", Task: task, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.ParseCommand(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func commandTasks() *fakeTasks {
	return &fakeTasks{tasks: map[int64]event.Task{5: {ID: 5, ProjectID: 136}, 6: {ID: 6, ProjectID: 136},
		8: {ID: 8, ProjectID: 99}}}
}

func TestStateReaderReadsAReReviewsPullRequest(t *testing.T) {
	pr := event.PullRequest{Repository: "sperano/sillage", Number: 12, State: "open"}
	prs := &fakeTaskPRs{}
	sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), PRs: fixedPRs{pr: pr}, TaskPRs: prs}
	st, err := sr.Read(context.Background(), commandOn(t, 5, event.CommandReReview), replay.Ledger{})
	if err != nil || st.Task == nil || st.PullRequest == nil || st.PullRequest.Number != 12 {
		t.Fatalf("state %+v (%v), want the task and its pull request", st, err)
	}
	st, err = sr.Read(context.Background(), commandOn(t, 6, event.CommandReReview), replay.Ledger{})
	if err != nil || st.Task == nil || st.PullRequest != nil {
		t.Fatalf("unlinked task: state %+v (%v), want the task and no pull request", st, err)
	}
	if _, err := sr.Read(context.Background(), commandOn(t, 5, event.CommandCancel), replay.Ledger{}); err != nil || prs.reads != 2 {
		t.Fatalf("a cancel read the pull request link (%d reads, %v)", prs.reads, err)
	}
}

// TestStateReaderReReviewFailuresLeaveTheTaskUnread: a failed link or
// pull request read must not read as no pull request.
func TestStateReaderReReviewFailuresLeaveTheTaskUnread(t *testing.T) {
	down := errors.New("down")
	cases := map[string]StateReader{
		"link":         {Config: profiletest.Defaults(), Tasks: commandTasks(), PRs: fixedPRs{}, TaskPRs: &fakeTaskPRs{err: down}},
		"pull request": {Config: profiletest.Defaults(), Tasks: commandTasks(), PRs: fixedPRs{err: down}, TaskPRs: &fakeTaskPRs{}},
		"no reader":    {Config: profiletest.Defaults(), Tasks: commandTasks(), PRs: fixedPRs{}},
	}
	for name, sr := range cases {
		t.Run(name, func(t *testing.T) {
			st, err := sr.Read(context.Background(), commandOn(t, 5, event.CommandReReview), replay.Ledger{})
			if err == nil || st.Task != nil || st.PullRequest != nil {
				t.Fatalf("state %+v (%v), want nothing read and the error", st, err)
			}
		})
	}
}

func TestStateReaderReadsAStartsDefaultAgent(t *testing.T) {
	defaults := &fakeDefaults{}
	sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Defaults: defaults}
	st, err := sr.Read(context.Background(), commandOn(t, 5, event.CommandStart), replay.Ledger{})
	if err != nil || st.Task == nil || st.DefaultAgent != "gpt-sol" {
		t.Fatalf("state %+v (%v), want sillage's default agent", st, err)
	}
	st, err = sr.Read(context.Background(), commandOn(t, 8, event.CommandStart), replay.Ledger{})
	if err != nil || st.Task == nil || st.DefaultAgent != "" || len(defaults.agentReads) != 1 {
		t.Fatalf("unconfigured project: state %+v (%v), reads %v, want no settings read", st, err, defaults.agentReads)
	}
	noSettings := profiletest.Defaults()
	noSettings.Projects = append(noSettings.Projects, profile.Project{Name: "empty", ID: 77})
	tasks := commandTasks()
	tasks.tasks[9] = event.Task{ID: 9, ProjectID: 77}
	sr = StateReader{Config: noSettings, Tasks: tasks, Defaults: defaults}
	st, err = sr.Read(context.Background(), commandOn(t, 9, event.CommandStart), replay.Ledger{})
	if err != nil || st.Task == nil || st.DefaultAgent != "" {
		t.Fatalf("project without settings: state %+v (%v), want no default", st, err)
	}
}

func TestStateReaderStartFailuresLeaveTheTaskUnread(t *testing.T) {
	for name, d := range map[string]ProjectDefaults{"read": &fakeDefaults{err: errors.New("down")}, "no reader": nil} {
		t.Run(name, func(t *testing.T) {
			sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Defaults: d}
			st, err := sr.Read(context.Background(), commandOn(t, 5, event.CommandStart), replay.Ledger{})
			if err == nil || st.Task != nil {
				t.Fatalf("state %+v (%v), want nothing read and the error", st, err)
			}
		})
	}
}

func TestStateReaderSkipsAHandledCommand(t *testing.T) {
	tasks := commandTasks()
	sr := StateReader{Config: profiletest.Defaults(), Tasks: tasks}
	ev := commandOn(t, 5, event.CommandCancel)
	st, err := sr.Read(context.Background(), ev, replay.Ledger{Requests: []string{ev.RequestKey}})
	if err != nil || st.Task != nil || tasks.reads != 0 {
		t.Fatalf("handled command: state %+v (%v), %d reads, want none", st, err, tasks.reads)
	}
}

// fakePaths answers a relation path read, recording what was asked.
type fakePaths struct {
	reaches bool
	err     error
	asked   []string
}

func (f *fakePaths) RelationReaches(_ context.Context, kind store.RelationKind, from, to int64) (bool, error) {
	f.asked = append(f.asked, fmt.Sprintf("%s %d->%d", kind, from, to))
	return f.reaches, f.err
}

// relationOn is a parsed set-relation of task 5 to task 6.
func relationOn(t *testing.T, kind event.RelationKind, remove bool) event.Event {
	t.Helper()
	raw, err := json.Marshal(event.Command{Key: "k", Task: 5, Name: event.CommandSetRelation,
		Relation: &event.CommandRelation{Kind: kind, Other: 6, Remove: remove}})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.ParseCommand(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// TestStateReaderReadsASetRelationsCycle: a set-relation adding a parent
// or a blocker reads whether the stored relations lead back from the
// edge's end to its start; a related task and a removal read nothing.
func TestStateReaderReadsASetRelationsCycle(t *testing.T) {
	cases := []struct {
		name   string
		kind   event.RelationKind
		remove bool
		asked  []string
	}{
		{"blocked by", event.RelationBlockedBy, false, []string{"blocked_by 6->5"}},
		{"blocking", event.RelationBlocking, false, []string{"blocked_by 5->6"}},
		{"parent", event.RelationParent, false, []string{"parent 6->5"}},
		{"subtask", event.RelationSubtask, false, []string{"parent 5->6"}},
		{"related", event.RelationRelated, false, nil},
		{"a removal", event.RelationBlockedBy, true, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			paths := &fakePaths{reaches: true}
			sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Relations: paths}
			st, err := sr.Read(context.Background(), relationOn(t, c.kind, c.remove), replay.Ledger{})
			if err != nil || st.Task == nil || !slices.Equal(paths.asked, c.asked) {
				t.Fatalf("state %+v (%v), asked %v, want the task and %v", st, err, paths.asked, c.asked)
			}
			if read := st.RelationCycle != nil && *st.RelationCycle; read != (c.asked != nil) {
				t.Errorf("cycle %v, want %v", st.RelationCycle, c.asked != nil)
			}
		})
	}
}

// TestStateReaderSetRelationFailuresLeaveTheTaskUnread: a failed path
// read must not read as no cycle.
func TestStateReaderSetRelationFailuresLeaveTheTaskUnread(t *testing.T) {
	for name, paths := range map[string]RelationPaths{"read": &fakePaths{err: errors.New("down")}, "no reader": nil} {
		t.Run(name, func(t *testing.T) {
			sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Relations: paths}
			st, err := sr.Read(context.Background(), relationOn(t, event.RelationBlockedBy, false), replay.Ledger{})
			if err == nil || st.Task != nil || st.RelationCycle != nil {
				t.Fatalf("state %+v (%v), want nothing read and the error", st, err)
			}
		})
	}
}

// TestStateReaderReadsAMergesPullRequestAndThread: a merge reads the
// task's pull request and its thread, where the head's ready-to-merge
// notice is; a failed thread read, or none configured, leaves the task
// unread.
func TestStateReaderReadsAMergesPullRequestAndThread(t *testing.T) {
	pr := event.PullRequest{Repository: "sperano/sillage", Number: 12, State: "open"}
	tasks := commandTasks()
	ready := event.TaskComment{Entry: 3, Notice: true, Key: "post-notice:task/5:ready:sperano/sillage#12@0123abcd"}
	tasks.comments = map[int64][]event.TaskComment{5: {ready}}
	sr := StateReader{Config: profiletest.Defaults(), Tasks: tasks, PRs: fixedPRs{pr: pr}, TaskPRs: &fakeTaskPRs{},
		Thread: tasks}
	st, err := sr.Read(context.Background(), commandOn(t, 5, event.CommandMerge), replay.Ledger{})
	if err != nil || st.Task == nil || st.PullRequest == nil || st.PullRequest.Number != 12 ||
		len(st.Comments) != 1 || st.Comments[0].Key != ready.Key {
		t.Fatalf("state %+v (%v), want the task, its pull request and its thread", st, err)
	}
	for name, thread := range map[string]ThreadReader{"read": downThread{}, "no reader": nil} {
		t.Run(name, func(t *testing.T) {
			sr := StateReader{Config: profiletest.Defaults(), Tasks: tasks, PRs: fixedPRs{pr: pr}, TaskPRs: &fakeTaskPRs{},
				Thread: thread}
			st, err := sr.Read(context.Background(), commandOn(t, 5, event.CommandMerge), replay.Ledger{})
			if err == nil || st.Task != nil || st.PullRequest != nil || st.Comments != nil {
				t.Fatalf("state %+v (%v), want nothing read and the error", st, err)
			}
		})
	}
}

// downThread fails every thread read.
type downThread struct{}

func (downThread) TaskComments(context.Context, int64) ([]event.TaskComment, error) {
	return nil, errors.New("down")
}

// subtaskBatchNaming is standaloneOn's batch made a subtask batch after
// parsing, which refuses a project on a subtask item: only the batch's
// standalone flag keeps its items' projects from being read.
func subtaskBatchNaming(t *testing.T, task int64, projects ...string) event.Event {
	t.Helper()
	ev := standaloneOn(t, task, projects...)
	ev.Command.Subtasks.Standalone = false
	return ev
}

// standaloneOn is a parsed standalone create-subtasks on task, one item
// per project named ("" for the task's own).
func standaloneOn(t *testing.T, task int64, projects ...string) event.Event {
	t.Helper()
	c := event.Command{Key: "k", Task: task, Name: event.CommandCreateSubtasks,
		Subtasks: &event.CommandSubtasks{Standalone: true}}
	for _, p := range projects {
		c.Subtasks.Items = append(c.Subtasks.Items, event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo, Project: p})
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.ParseCommand(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// TestStateReaderReadsAStandaloneBatchsProjects: a standalone
// create-subtasks reads its task's project's settings and, once each,
// those of every other configured project its items name, not one the
// configuration lacks; a subtask batch reads no item defaults and only
// its task's settings, a wait neither.
func TestStateReaderReadsAStandaloneBatchsProjects(t *testing.T) {
	defaults := &fakeDefaults{autoMerge: map[string]bool{"vigie": true}}
	sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Defaults: defaults,
		Subtasks: loggedSubtasks{log: &readLog{}}}
	st, err := sr.Read(context.Background(), standaloneOn(t, 5, "", "vigie", "sillage", "vigie", "nowhere"),
		replay.Ledger{})
	want := map[string]route.ProjectDefaults{"vigie": {AutoMerge: true}}
	if err != nil || st.Defaults == nil || !reflect.DeepEqual(st.ItemDefaults, want) {
		t.Fatalf("state defaults %+v items %+v (%v), want %+v", st.Defaults, st.ItemDefaults, err, want)
	}
	if !slices.Equal(defaults.projects, []string{"sillage", "vigie"}) {
		t.Errorf("settings read %v, want sillage then vigie once", defaults.projects)
	}
	for _, c := range []struct {
		name  string
		ev    event.Event
		reads []string
	}{
		{"a subtask batch", subtaskBatchNaming(t, 5, "vigie"), []string{"sillage"}},
		{"a wait", commandOn(t, 5, event.CommandWaitSubtasks), nil},
	} {
		defaults.projects = nil
		st, err = sr.Read(context.Background(), c.ev, replay.Ledger{})
		if err != nil || st.ItemDefaults != nil || !slices.Equal(defaults.projects, c.reads) {
			t.Fatalf("%s: items %+v, settings read %v (%v), want no items and %v", c.name, st.ItemDefaults,
				defaults.projects, err, c.reads)
		}
	}
}

// TestStateReaderStandaloneProjectFailureIsAnError: another project's
// failed settings read fails the state read.
func TestStateReaderStandaloneProjectFailureIsAnError(t *testing.T) {
	down := errors.New("down")
	defaults := &fakeDefaults{autoMerge: map[string]bool{"sillage": true}}
	sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Defaults: &failingFor{defaults, "vigie", down},
		Subtasks: loggedSubtasks{log: &readLog{}}}
	if _, err := sr.Read(context.Background(), standaloneOn(t, 5, "vigie"), replay.Ledger{}); !errors.Is(err, down) {
		t.Fatalf("Read = %v, want %v", err, down)
	}
}

// failingFor is d failing every read of project with err.
type failingFor struct {
	d       *fakeDefaults
	project string
	err     error
}

func (f *failingFor) AutoMergeDefault(ctx context.Context, project string) (bool, error) {
	if project == f.project {
		return false, f.err
	}
	return f.d.AutoMergeDefault(ctx, project)
}

func (f *failingFor) ProjectSettings(ctx context.Context, project string) (store.ProjectSettings, error) {
	return f.d.ProjectSettings(ctx, project)
}

func (f *failingFor) AgentDefaults(ctx context.Context, project string) (store.AgentDefaultLevels, error) {
	if project == f.project {
		return store.AgentDefaultLevels{}, f.err
	}
	return f.d.AgentDefaults(ctx, project)
}
