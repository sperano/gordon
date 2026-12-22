package worker

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// fakePRFiles records what is recorded and answers siblings from the
// ledger it holds (status by task).
type fakePRFiles struct {
	recorded []string
	status   map[int64]string
	prs      map[int64][]route.SiblingPR
	asked    []int64
	// trials are by head; updates by pull request number.
	trials  map[string][]route.TrialMerge
	updates map[int][]route.BranchUpdate
	// resolutions are by pull request number; resolvedHead is the head
	// the last Resolutions read asked for.
	resolutions  map[int][]route.Resolution
	resolvedHead string
	// updatesErr and resolutionsErr fail those reads.
	updatesErr, resolutionsErr error
}

func (f *fakePRFiles) Resolutions(_ context.Context, _ string, number int, head string) ([]route.Resolution, error) {
	f.resolvedHead = head
	return f.resolutions[number], f.resolutionsErr
}

func (f *fakePRFiles) TrialMerges(_ context.Context, _ string, _ int, head string) ([]route.TrialMerge, error) {
	return f.trials[head], nil
}

func (f *fakePRFiles) BranchUpdates(_ context.Context, _ string, number int) ([]route.BranchUpdate, error) {
	return f.updates[number], f.updatesErr
}

func (f *fakePRFiles) RecordPullRequest(_ context.Context, pr event.PullRequest, withFiles bool) error {
	mark := "state"
	if withFiles {
		mark = "files"
	}
	f.recorded = append(f.recorded, pr.HeadRef+" "+mark)
	return nil
}

func (f *fakePRFiles) Siblings(_ context.Context, ids []int64) ([]route.Sibling, error) {
	f.asked = ids
	out := make([]route.Sibling, len(ids))
	for i, id := range ids {
		out[i] = route.Sibling{Task: id, Status: f.status[id], PRs: f.prs[id]}
	}
	return out, nil
}

// TestReadinessReadsTheSiblings pins the readiness read: the pull
// request is recorded with its files, the parents are read fresh (their
// subtasks' index and done), the lowest parent is the notice target, and
// the ledger answers each sibling once, the task included.
func TestReadinessReadsTheSiblings(t *testing.T) {
	f := &readinessFakes{}
	r := readinessReader(f, profiletest.Defaults(), candidatePR(4, rdHead))
	files := &fakePRFiles{status: map[int64]string{60: route.StatusReview}}
	r.PRFiles = files
	tasks := r.Tasks.(*fakeTasks)
	self := tasks.tasks[54]
	self.Relations.Parents = []event.Related{{ID: 9}, {ID: 7}}
	tasks.tasks[54] = self
	tasks.tasks[9] = event.Task{ID: 9, Relations: event.Relations{Subtasks: []event.Related{{ID: 60, Index: 1}, {ID: 54, Index: 2}}}}
	tasks.tasks[7] = event.Task{ID: 7, Relations: event.Relations{Subtasks: []event.Related{{ID: 60, Index: 1}, {ID: 61, Index: 3, Done: true}}}}
	st, err := r.Read(context.Background(), readinessEvent(4), replay.Ledger{})
	if err != nil || len(st.Readiness) != 1 {
		t.Fatalf("state %+v, %v", st, err)
	}
	rd := st.Readiness[0]
	if !slices.Equal(files.recorded, []string{"kelos/task-54 files"}) {
		t.Errorf("recorded %v, want the PR with its files", files.recorded)
	}
	if rd.Parent != 7 || !slices.Equal(files.asked, []int64{60, 54, 61}) {
		t.Fatalf("parent %d, asked %v", rd.Parent, files.asked)
	}
	want := []route.Sibling{{Task: 60, Index: 1, Status: route.StatusReview}, {Task: 54, Index: 2}, {Task: 61, Index: 3, Done: true}}
	if !slices.EqualFunc(rd.Siblings, want, func(a, b route.Sibling) bool {
		return a.Task == b.Task && a.Index == b.Index && a.Done == b.Done && a.Status == b.Status
	}) {
		t.Errorf("siblings %+v, want %+v", rd.Siblings, want)
	}
}

// TestReadinessWithoutParentReadsNoSibling: a task without a parent
// costs no extra read.
func TestReadinessWithoutParentReadsNoSibling(t *testing.T) {
	r := readinessReader(&readinessFakes{}, profiletest.Defaults(), candidatePR(4, rdHead))
	files := &fakePRFiles{}
	r.PRFiles = files
	st, err := r.Read(context.Background(), readinessEvent(4), replay.Ledger{})
	if err != nil || st.Readiness[0].Siblings != nil || files.asked != nil || st.Readiness[0].Parent != 0 {
		t.Fatalf("readiness %+v, asked %v, %v", st.Readiness, files.asked, err)
	}
}

// TestReadinessSiblingMergeReadErrors: for a task with a parent, a failed read of the branch
// updates or of the speculative resolutions fails the readiness read
// with that error, rather than deciding from partial reads.
func TestReadinessSiblingMergeReadErrors(t *testing.T) {
	errRead := errors.New("ledger down")
	for name, files := range map[string]*fakePRFiles{
		"branch updates": {updatesErr: errRead},
		"resolutions":    {resolutionsErr: errRead},
	} {
		t.Run(name, func(t *testing.T) {
			r := readinessReader(&readinessFakes{}, profiletest.Defaults(), candidatePR(4, rdHead))
			r.PRFiles = files
			tasks := r.Tasks.(*fakeTasks)
			self := tasks.tasks[54]
			self.Relations.Parents = []event.Related{{ID: 9}}
			tasks.tasks[54] = self
			tasks.tasks[9] = event.Task{ID: 9, Relations: event.Relations{Subtasks: []event.Related{{ID: 54, Index: 1}}}}
			if _, err := r.Read(context.Background(), readinessEvent(4), replay.Ledger{}); !errors.Is(err, errRead) {
				t.Errorf("Read = %v, want %v", err, errRead)
			}
		})
	}
}

// TestReadinessReadsAnOverlappingSiblingAgain pins no deadlock on a
// missed event: a sibling's pull request recorded open that changes the
// same files is read again from GitHub, recorded, and the gate sees it
// merged; one changing other files is not read.
func TestReadinessReadsAnOverlappingSiblingAgain(t *testing.T) {
	pr := candidatePR(4, rdHead)
	pr.Files = []string{"main.go"}
	merged := candidatePR(6, "f00d")
	merged.Merged, merged.State = true, "closed"
	r := readinessReader(&readinessFakes{}, profiletest.Defaults(), pr, merged)
	files := &fakePRFiles{prs: map[int64][]route.SiblingPR{56: {
		{Repository: rdRepo, Number: 6, State: route.PRStateOpen, Files: []string{"main.go"}},
		{Repository: rdRepo, Number: 7, State: route.PRStateOpen, Files: []string{"other.go"}}}}}
	r.PRFiles = files
	tasks := r.Tasks.(*fakeTasks)
	self := tasks.tasks[54]
	self.Relations.Parents = []event.Related{{ID: 9}}
	tasks.tasks[54] = self
	tasks.tasks[9] = event.Task{ID: 9, Relations: event.Relations{Subtasks: []event.Related{{ID: 56, Index: 1}, {ID: 54, Index: 2}}}}
	st, err := r.Read(context.Background(), readinessEvent(4), replay.Ledger{})
	if err != nil {
		t.Fatal(err)
	}
	sib := st.Readiness[0].Siblings[0]
	if sib.Task != 56 || sib.PRs[0].State != route.PRStateMerged || sib.PRs[1].State != route.PRStateOpen {
		t.Errorf("sibling %+v, want PR 6 read merged, PR 7 untouched", sib)
	}
	if sib.PRs[0].Head != "f00d" || sib.PRs[1].Head != "" {
		t.Errorf("sibling heads %q, %q, want PR 6's fresh head and PR 7's untouched", sib.PRs[0].Head, sib.PRs[1].Head)
	}
	if !slices.Equal(files.recorded, []string{"kelos/task-54 files", "kelos/task-56 state"}) {
		t.Errorf("recorded %v", files.recorded)
	}
}

// TestReadinessReadsTheSiblingMerges: a task with a parent reads the
// trial merges of its head, and the branch updates and speculative
// resolutions of its pull request (those its head's decision needs).
func TestReadinessReadsTheSiblingMerges(t *testing.T) {
	r := readinessReader(&readinessFakes{}, profiletest.Defaults(), candidatePR(4, rdHead))
	trial := route.TrialMerge{Sibling: 6, SiblingHead: "f00d", Result: route.TrialClean}
	update := route.BranchUpdate{Sibling: 7, From: "beef", Result: route.UpdateCurrent}
	res := route.Resolution{Head: "beef", Sibling: 6, SiblingHead: "f00d"}
	files := &fakePRFiles{trials: map[string][]route.TrialMerge{rdHead: {trial}, "other": {{Sibling: 8}}},
		updates:     map[int][]route.BranchUpdate{4: {update}, 5: {{Sibling: 9}}},
		resolutions: map[int][]route.Resolution{4: {res}, 5: {{Sibling: 9}}}}
	r.PRFiles = files
	tasks := r.Tasks.(*fakeTasks)
	self := tasks.tasks[54]
	self.Relations.Parents = []event.Related{{ID: 9}}
	tasks.tasks[54] = self
	tasks.tasks[9] = event.Task{ID: 9, Relations: event.Relations{Subtasks: []event.Related{{ID: 54, Index: 1}}}}
	st, err := r.Read(context.Background(), readinessEvent(4), replay.Ledger{})
	if err != nil {
		t.Fatal(err)
	}
	rd := st.Readiness[0]
	if !slices.Equal(rd.Trials, []route.TrialMerge{trial}) || !slices.Equal(rd.BranchUpdates, []route.BranchUpdate{update}) {
		t.Errorf("trials %+v updates %+v, want the head's and the pull request's", rd.Trials, rd.BranchUpdates)
	}
	if !slices.Equal(rd.Resolutions, []route.Resolution{res}) || files.resolvedHead != rdHead {
		t.Errorf("resolutions %+v for head %q, want the pull request's for %s", rd.Resolutions, files.resolvedHead, rdHead)
	}
}
