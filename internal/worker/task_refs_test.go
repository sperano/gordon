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
)

// fakeRefs resolves Gordon ids to Vikunja ids from ids (0 for one it
// lacks), as the task rows do, or fails with err; it records each
// resolution.
type fakeRefs struct {
	ids   map[int64]int64
	err   error
	asked []run.TaskRef
}

func (f *fakeRefs) ResolveTask(_ context.Context, ref run.TaskRef) (int64, error) {
	f.asked = append(f.asked, ref)
	return f.ids[ref.ID], f.err
}

// gordonFive maps Gordon id 900 to Vikunja task 5.
func gordonFive() *fakeRefs { return &fakeRefs{ids: map[int64]int64{900: 5}} }

// TestReadRefTask: a kelos/vikunja-<id> branch's task is read by its id
// without a resolution; a kelos/task-<id> branch's by the Vikunja id its
// Gordon id resolves to, with that Gordon id set; a Gordon id no task
// has, a failed resolution or no resolver reads nothing and fails.
func TestReadRefTask(t *testing.T) {
	ctx := context.Background()
	refs := gordonFive()
	r := StateReader{Tasks: taskFive(), Refs: refs}
	if got, err := r.readRefTask(ctx, run.VikunjaRef(5)); err != nil || got.ID != 5 || got.GordonID != 0 || len(refs.asked) != 0 {
		t.Errorf("Vikunja ref: %+v, %v after %v", got, err, refs.asked)
	}
	if got, err := r.readRefTask(ctx, run.GordonRef(900)); err != nil || got.ID != 5 || got.GordonID != 900 {
		t.Errorf("Gordon ref: %+v, %v", got, err)
	}
	tasks := taskFive()
	r.Tasks = tasks
	_, err := r.readRefTask(ctx, run.GordonRef(901))
	if err == nil || err.Error() != "no task with a Vikunja id has Gordon id 901" || tasks.reads != 0 {
		t.Errorf("unknown Gordon id: %v after %d task reads", err, tasks.reads)
	}
	down := errors.New("rows down")
	r.Refs = &fakeRefs{err: down}
	if _, err := r.readRefTask(ctx, run.GordonRef(900)); !errors.Is(err, down) || tasks.reads != 0 {
		t.Errorf("failed resolution: %v after %d task reads", err, tasks.reads)
	}
	r.Refs = nil
	if _, err := r.readRefTask(ctx, run.GordonRef(900)); !errors.Is(err, errNoTaskRefs) || tasks.reads != 0 {
		t.Errorf("no resolver: %v after %d task reads", err, tasks.reads)
	}
}

// TestReadTaskPrefersTheVikunjaID: reads naming a Vikunja task read it;
// reads naming only a branch read the branch's task.
func TestReadTaskPrefersTheVikunjaID(t *testing.T) {
	ctx := context.Background()
	r := StateReader{Tasks: &fakeTasks{tasks: map[int64]event.Task{5: {ID: 5}, 6: {ID: 6}}}, Refs: gordonFive()}
	if got, err := r.readTask(ctx, route.Reads{Task: 6}); err != nil || got.ID != 6 {
		t.Errorf("Task: %+v, %v", got, err)
	}
	if got, err := r.readTask(ctx, route.Reads{Branch: run.GordonRef(900)}); err != nil || got.ID != 5 || got.GordonID != 900 {
		t.Errorf("Branch: %+v, %v", got, err)
	}
}

// TestStateReaderReadsAGordonBranchsLinkedTask: a pull request on a
// kelos/task-<id> branch reads the linked task its Gordon id resolves
// to, keeping the branch's ref and its Gordon id; a resolution that fails leaves the
// linked task unread.
func TestStateReaderReadsAGordonBranchsLinkedTask(t *testing.T) {
	cfg := profile.Defaults()
	proj := cfg.Projects[0].Name
	ev := prCommentEvent(cfg)
	agent := fixedPRs{pr: event.PullRequest{Number: 3, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: "kelos/task-900"}}
	linked := &fakeLinked{agents: map[int64]string{5: "gpt-sol"}, rows: map[int64]int64{5: 901}}
	st, err := StateReader{Config: cfg, PRs: agent, Linked: linked, Tasks: taskFive(), Refs: gordonFive()}.Read(
		context.Background(), ev, replay.Ledger{})
	if err != nil || st.PRTask == nil || st.PRTask.Ref != run.GordonRef(900) || st.PRTask.ID != 5 || st.PRTask.GordonID != 900 ||
		st.PRTask.Agent != "gpt-sol" || !slices.Equal(st.PRTask.Labels, []string{"cores:4"}) {
		t.Fatalf("linked task %+v (%v)", st.PRTask, err)
	}
	if w := []string{"5@" + proj}; !slices.Equal(linked.reads, w) {
		t.Errorf("reads %v, want %v", linked.reads, w)
	}
	down := errors.New("rows down")
	st, err = StateReader{Config: cfg, PRs: agent, Linked: &fakeLinked{}, Tasks: taskFive(), Refs: &fakeRefs{err: down}}.Read(
		context.Background(), ev, replay.Ledger{})
	if !errors.Is(err, down) || st.PRTask != nil {
		t.Errorf("failed resolution: %+v, %v", st.PRTask, err)
	}
}

// TestStateReaderReadsAGordonBranchsTask: a reopened agent pull request
// on a kelos/task-<id> branch names its task by the branch alone, so Read
// reads the Vikunja task its Gordon id resolves to.
func TestStateReaderReadsAGordonBranchsTask(t *testing.T) {
	cfg := profile.Defaults()
	pr := event.PullRequest{Number: 3, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: run.GordonRef(900).Branch()}
	ev := event.Event{Kind: event.GitHubPullRequest, Action: "reopened", Actor: cfg.Policy.GitHubOwner,
		GitHub: &event.GitHub{Repository: cfg.Projects[0].Repository, PullRequest: pr}}
	if need := (route.Router{Config: cfg}).Reads(ev); need.Task != 0 || need.Branch != run.GordonRef(900) {
		t.Fatalf("reads %+v, want the branch's ref alone", need)
	}
	refs := gordonFive()
	st, err := StateReader{Config: cfg, PRs: fixedPRs{pr: pr}, Tasks: taskFive(), Refs: refs}.Read(
		context.Background(), ev, replay.Ledger{})
	if err != nil || st.Task == nil || st.Task.ID != 5 || st.Task.GordonID != 900 {
		t.Fatalf("task %+v (%v)", st.Task, err)
	}
	if !slices.Equal(refs.asked, []run.TaskRef{run.GordonRef(900)}) {
		t.Errorf("resolved %v, want the branch's ref", refs.asked)
	}
}
