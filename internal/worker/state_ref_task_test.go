package worker

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/upstream"
)

// TestReadRefTask: a kelos/task-<id> branch's task is read by that id,
// with the branch's Gordon id set; the zero ref reads nothing and fails,
// and a Gordon id no task has is a not-found read.
func TestReadRefTask(t *testing.T) {
	ctx := context.Background()
	tasks := &fakeTasks{tasks: map[int64]event.Task{900: {ID: 900}}}
	r := StateReader{Tasks: tasks}
	if got, err := r.readRefTask(ctx, run.GordonRef(900)); err != nil || got.ID != 900 || got.GordonID != 900 {
		t.Errorf("Gordon ref: %+v, %v", got, err)
	}
	if _, err := r.readRefTask(ctx, run.TaskRef{}); !errors.Is(err, errNoBranchTask) || tasks.reads != 1 {
		t.Errorf("zero ref: %v after %d task reads", err, tasks.reads)
	}
	if _, err := r.readRefTask(ctx, run.GordonRef(901)); upstream.ClassOf(err) != upstream.NotFound {
		t.Errorf("unknown Gordon id: %v, want not found", err)
	}
}

// TestReadTaskPrefersTheTaskID: reads naming a task read it; reads
// naming only a branch read the branch's task; reads naming both read
// the task.
func TestReadTaskPrefersTheTaskID(t *testing.T) {
	ctx := context.Background()
	r := StateReader{Tasks: &fakeTasks{tasks: map[int64]event.Task{5: {ID: 5}, 6: {ID: 6}}}}
	if got, err := r.readTask(ctx, route.Reads{Task: 6}); err != nil || got.ID != 6 {
		t.Errorf("Task: %+v, %v", got, err)
	}
	if got, err := r.readTask(ctx, route.Reads{Branch: run.GordonRef(5)}); err != nil || got.ID != 5 || got.GordonID != 5 {
		t.Errorf("Branch: %+v, %v", got, err)
	}
	if got, err := r.readTask(ctx, route.Reads{Task: 6, Branch: run.GordonRef(5)}); err != nil || got.ID != 6 {
		t.Errorf("Task and Branch: %+v, %v", got, err)
	}
}

// TestStateReaderReadsAGordonBranchsLinkedTask: a pull request on a
// kelos/task-<id> branch reads the linked task of that Gordon id,
// keeping the branch's ref, its runs' Gordon id; a failed row read leaves
// the linked task unread.
func TestStateReaderReadsAGordonBranchsLinkedTask(t *testing.T) {
	cfg := profile.Defaults()
	proj := cfg.Projects[0].Name
	ev := prCommentEvent(cfg)
	agent := fixedPRs{pr: event.PullRequest{Number: 3, Repository: cfg.Projects[0].Repository, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: "kelos/task-5"}}
	linked := &fakeLinked{projects: map[int64]string{5: proj}, agents: map[int64]string{5: "gpt-sol"}}
	st, err := StateReader{Config: cfg, PRs: agent, Linked: linked, Tasks: taskFive()}.Read(
		context.Background(), ev, replay.Ledger{})
	if err != nil || st.PRTask == nil || st.PRTask.Ref != run.GordonRef(5) || st.PRTask.ID != 5 || st.PRTask.GordonID() != 5 ||
		st.PRTask.Agent != "gpt-sol" || !slices.Equal(st.PRTask.Labels, []string{"cores:4"}) {
		t.Fatalf("linked task %+v (%v)", st.PRTask, err)
	}
	if w := []string{"5@" + proj}; !slices.Equal(linked.reads, w) {
		t.Errorf("reads %v, want %v", linked.reads, w)
	}
	down := errors.New("rows down")
	st, err = StateReader{Config: cfg, PRs: agent, Linked: &fakeLinked{err: down}, Tasks: taskFive()}.Read(
		context.Background(), ev, replay.Ledger{})
	if !errors.Is(err, down) || st.PRTask != nil {
		t.Errorf("failed row read: %+v, %v", st.PRTask, err)
	}
}

// TestStateReaderReadsAGordonBranchsTask: a reopened agent pull request
// on a kelos/task-<id> branch names its task by the branch alone, so Read
// reads the task of that Gordon id.
func TestStateReaderReadsAGordonBranchsTask(t *testing.T) {
	cfg := profile.Defaults()
	pr := event.PullRequest{Number: 3, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: run.GordonRef(900).Branch()}
	ev := event.Event{Kind: event.GitHubPullRequest, Action: "reopened", Actor: cfg.Policy.GitHubOwner,
		GitHub: &event.GitHub{Repository: cfg.Projects[0].Repository, PullRequest: pr}}
	if need := (route.Router{Config: cfg}).Reads(ev); need.Task != 0 || need.Branch != run.GordonRef(900) {
		t.Fatalf("reads %+v, want the branch's ref alone", need)
	}
	tasks := &fakeTasks{tasks: map[int64]event.Task{900: {ID: 900}}}
	st, err := StateReader{Config: cfg, PRs: fixedPRs{pr: pr}, Tasks: tasks}.Read(
		context.Background(), ev, replay.Ledger{})
	if err != nil || st.Task == nil || st.Task.ID != 900 || st.Task.GordonID != 900 || tasks.reads != 1 {
		t.Fatalf("task %+v (%v) after %d reads", st.Task, err, tasks.reads)
	}
}
