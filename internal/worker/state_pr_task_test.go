package worker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// fakeLinked serves task rows' agents, Gordon ids and projects' default
// agents, and records each read (task@project).
type fakeLinked struct {
	projects    map[int64]string
	agents      map[int64]string
	efforts     map[int64]string
	defaults    map[string]string
	suggestions map[int64]bool
	resources   map[int64]route.Resources
	err         error
	reads       []string
}

func (f *fakeLinked) LinkedTask(_ context.Context, id int64, project string) (store.LinkedTask, error) {
	f.reads = append(f.reads, fmt.Sprintf("%d@%s", id, project))
	return store.LinkedTask{Project: f.projects[id], Agent: f.agents[id], Effort: f.efforts[id], DefaultAgent: f.defaults[project],
		FixSuggestions: f.suggestions[id], Resources: f.resources[id]}, f.err
}

// taskFive serves task 5, labelled cores:4.
func taskFive() *fakeTasks {
	return &fakeTasks{tasks: map[int64]event.Task{5: {ID: 5, Labels: []string{"cores:4"}}}, comments: map[int64][]event.TaskComment{}}
}

// prCommentEvent is the owner's `/gordon` comment on pull request 3 of
// the first project's repository.
func prCommentEvent(cfg profile.Config) event.Event {
	return event.Event{Kind: event.GitHubIssueComment, Action: "created", Actor: cfg.Policy.GitHubOwner, RequestKey: "github/req/77",
		GitHub: &event.GitHub{Repository: cfg.Projects[0].Repository, OnPullRequest: true, CommentKind: event.CommentKindIssue,
			CommentID: 77, Body: cfg.Policy.Trigger + " go", PullRequest: event.PullRequest{Number: 3}}}
}

// TestStateReaderReadsThePRsLinkedTask: a request on a pull request reads
// its linked task after the fresh pull request: the task row's agent,
// effort, fix-suggestions flag, cores and memory choices and Gordon id, the
// project's default agent and the task's labels; a pull
// request on another branch reads only the project's default.
func TestStateReaderReadsThePRsLinkedTask(t *testing.T) {
	cfg := profiletest.Defaults()
	proj := cfg.Projects[0].Name
	ev := prCommentEvent(cfg)
	agent := fixedPRs{pr: event.PullRequest{Number: 3, Repository: cfg.Projects[0].Repository, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: "kelos/task-5"}}
	linked := &fakeLinked{projects: map[int64]string{5: proj}, agents: map[int64]string{5: "gpt-sol"},
		efforts: map[int64]string{5: "high"}, defaults: map[string]string{proj: "claude-sonnet"},
		suggestions: map[int64]bool{5: true}, resources: map[int64]route.Resources{5: {Cores: "cores:8", Memory: "memory:16"}}}
	st, err := StateReader{Config: cfg, PRs: agent, Linked: linked, Tasks: taskFive()}.Read(context.Background(), ev, replay.Ledger{})
	want := route.PRTask{Ref: run.GordonRef(5), Row: true, Agent: "gpt-sol", Effort: "high", DefaultAgent: "claude-sonnet",
		Labels: []string{"cores:4"}, FixSuggestions: true, Resources: route.Resources{Cores: "cores:8", Memory: "memory:16"}}
	if err != nil || st.PRTask == nil || st.PRTask.Row != want.Row || st.PRTask.Ref != want.Ref || st.PRTask.Agent != want.Agent ||
		st.PRTask.Effort != want.Effort ||
		st.PRTask.DefaultAgent != want.DefaultAgent || !slices.Equal(st.PRTask.Labels, want.Labels) ||
		st.PRTask.FixSuggestions != want.FixSuggestions || st.PRTask.Resources != want.Resources {
		t.Fatalf("linked task %+v (%v), want %+v", st.PRTask, err, want)
	}
	if w := []string{"5@" + proj}; !slices.Equal(linked.reads, w) {
		t.Errorf("reads %v, want %v", linked.reads, w)
	}
	byHand := fixedPRs{pr: event.PullRequest{Number: 3, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen, HeadRef: "feature"}}
	tasks := taskFive()
	st, err = StateReader{Config: cfg, PRs: byHand, Linked: linked, Tasks: tasks}.Read(context.Background(), ev, replay.Ledger{})
	if err != nil || st.PRTask == nil || st.PRTask.Row || st.PRTask.DefaultAgent != "claude-sonnet" || tasks.reads != 0 {
		t.Errorf("hand PR: linked task %+v (%v), %d task reads; want the project default alone", st.PRTask, err, tasks.reads)
	}
}

// TestStateReaderLinkedTaskWithoutARow: a branch naming a Gordon id no
// task row has links no task (ID 0, no fix-suggestions flag) and reads
// no labels, its runs still leading with the branch's id.
func TestStateReaderLinkedTaskWithoutARow(t *testing.T) {
	cfg := profiletest.Defaults()
	proj := cfg.Projects[0].Name
	agent := fixedPRs{pr: event.PullRequest{Number: 3, Repository: cfg.Projects[0].Repository, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: "kelos/task-5"}}
	linked := &fakeLinked{defaults: map[string]string{proj: "claude-sonnet"}}
	tasks := taskFive()
	st, err := StateReader{Config: cfg, PRs: agent, Linked: linked, Tasks: tasks}.Read(context.Background(),
		prCommentEvent(cfg), replay.Ledger{})
	want := route.PRTask{Ref: run.GordonRef(5), DefaultAgent: "claude-sonnet"}
	if err != nil || st.PRTask == nil || st.PRTask.Row || st.PRTask.Ref != want.Ref ||
		st.PRTask.DefaultAgent != want.DefaultAgent || st.PRTask.FixSuggestions || len(st.PRTask.Labels) != 0 ||
		tasks.reads != 0 {
		t.Fatalf("linked task %+v (%v) after %d task reads, want %+v", st.PRTask, err, tasks.reads, want)
	}
	if st.PRTask.Ref.ID != 5 {
		t.Errorf("runs lead with %d, want the branch's 5", st.PRTask.Ref.ID)
	}
}

// TestStateReaderLinkedTaskFailures: a failing row read or task read
// leaves the linked task unread (the router retries); a task no longer
// read selects no cores by label but is read, its row's choices
// kept.
func TestStateReaderLinkedTaskFailures(t *testing.T) {
	cfg := profiletest.Defaults()
	ev := prCommentEvent(cfg)
	agent := fixedPRs{pr: event.PullRequest{Number: 3, Repository: cfg.Projects[0].Repository, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: "kelos/task-5"}}
	rowOfFive := map[int64]string{5: cfg.Projects[0].Name}
	down := errors.New("rows down")
	st, err := StateReader{Config: cfg, PRs: agent, Linked: &fakeLinked{err: down}, Tasks: taskFive()}.Read(context.Background(), ev,
		replay.Ledger{})
	if !errors.Is(err, down) || st.PRTask != nil || st.PullRequest == nil {
		t.Errorf("row failure: %+v, %v", st.PRTask, err)
	}
	st, err = StateReader{Config: cfg, PRs: agent, Tasks: taskFive()}.Read(context.Background(), ev, replay.Ledger{})
	if !errors.Is(err, errNoLinkedTasks) || st.PRTask != nil {
		t.Errorf("no reader: %+v, %v", st.PRTask, err)
	}
	unavailable := taskFive()
	unavailable.down = true
	st, err = StateReader{Config: cfg, PRs: agent, Linked: &fakeLinked{projects: rowOfFive}, Tasks: unavailable}.Read(context.Background(), ev,
		replay.Ledger{})
	if upstream.ClassOf(err) != upstream.Unavailable || st.PRTask != nil {
		t.Errorf("tasks down: %+v, %v", st.PRTask, err)
	}
	gone := &fakeTasks{tasks: map[int64]event.Task{}, comments: map[int64][]event.TaskComment{}}
	st, err = StateReader{Config: cfg, PRs: agent, Linked: &fakeLinked{projects: rowOfFive, agents: map[int64]string{5: "gpt-sol"}}, Tasks: gone}.Read(
		context.Background(), ev, replay.Ledger{})
	if err != nil || st.PRTask == nil || st.PRTask.Agent != "gpt-sol" || len(st.PRTask.Labels) != 0 {
		t.Errorf("task gone: %+v, %v; want the row's agent and no labels", st.PRTask, err)
	}
	st, err = StateReader{Config: cfg, PRs: agent, Tasks: gone, Linked: &fakeLinked{projects: rowOfFive,
		resources: map[int64]route.Resources{5: {Cores: "cores:8"}}}}.Read(context.Background(), ev, replay.Ledger{})
	if err != nil || st.PRTask == nil || st.PRTask.Resources != (route.Resources{Cores: "cores:8"}) {
		t.Errorf("task gone: %+v, %v; want the row's cores choice", st.PRTask, err)
	}
}
