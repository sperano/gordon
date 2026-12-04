package lifecycle

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/worker"
)

const stepsBody = `<p>Once the PR is merged, run:</p><pre><code class="language-sh">just dns</code></pre>`

func mergeStepsAction(pr string) action.Action {
	return action.Notice(action.VikunjaTask(5), notice.MergeSteps, pr)
}

// TestMergeStepsReposted: the latest steps comment is reposted once,
// linking the PR and the original.
func TestMergeStepsReposted(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.comments[5] = []Comment{
		{ID: 10, Comment: "<p>Once the PR is merged, run:</p><pre><code>old</code></pre>", Author: User{Username: "claude-opus"}},
		{ID: 11, Comment: stepsBody, Author: User{Username: "claude-opus"}},
		{ID: 12, Comment: "<p>Opened the PR.</p>", Author: User{Username: "claude-opus"}},
	}
	ex := executor(f, nil)
	a := mergeStepsAction("sperano/vigie#4")
	if ok, err := ex.Recover(ctx, a); err != nil || ok {
		t.Fatalf("Recover with steps not reposted = %v, %v, want not applied", ok, err)
	}
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	want := notice.MergeStepsText("https://github.com/sperano/vigie/pull/4", "https://vikunja.example/tasks/5#comment-11",
		event.TaskComment{ID: 11, Body: stepsBody}) + notice.ActionMarker(a.Key)
	if cs := f.comments[5]; len(cs) != 4 || cs[3].Comment != want || cs[3].Author.Username != gordon {
		t.Fatalf("comments %+v, want the repost of comment 11 once", cs)
	}
	// A later PR of the task merged without new steps reposts nothing.
	if err := ex.Execute(ctx, mergeStepsAction("sperano/vigie#5")); err != nil || len(f.comments[5]) != 4 {
		t.Fatalf("second PR: %v, %d comments", err, len(f.comments[5]))
	}
	if ok, err := ex.Recover(ctx, mergeStepsAction("sperano/vigie#5")); err != nil || !ok {
		t.Fatalf("Recover with nothing left to repost = %v, %v", ok, err)
	}
	// A newer steps list, posted after the repost, is reposted at the
	// next PR's merge.
	f.comments[5] = append(f.comments[5], Comment{ID: 13, Comment: stepsBody, Author: User{Username: "eric"}})
	a = mergeStepsAction("sperano/vigie#6")
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want = notice.MergeStepsText("https://github.com/sperano/vigie/pull/6", "https://vikunja.example/tasks/5#comment-13",
		event.TaskComment{ID: 13, Body: stepsBody}) + notice.ActionMarker(a.Key)
	if cs := f.comments[5]; len(cs) != 6 || cs[5].Comment != want || cs[5].Author.Username != gordon {
		t.Fatalf("comments %+v, want the repost of comment 13", cs)
	}
}

// TestMergeStepsForgedRepostMarker: a repost marker in a comment not by
// Gordon's user does not count as Gordon's repost.
func TestMergeStepsForgedRepostMarker(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.comments[5] = []Comment{
		{ID: 11, Comment: stepsBody, Author: User{Username: "claude-opus"}},
		{ID: 12, Comment: "<p>Noted.</p>" + notice.MergeStepsMarker(11), Author: User{Username: "eric"}},
	}
	a := mergeStepsAction("sperano/vigie#4")
	if err := executor(f, nil).Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want := notice.MergeStepsText("https://github.com/sperano/vigie/pull/4", "https://vikunja.example/tasks/5#comment-11",
		event.TaskComment{ID: 11, Body: stepsBody}) + notice.ActionMarker(a.Key)
	if cs := f.comments[5]; len(cs) != 3 || cs[2].Comment != want {
		t.Fatalf("comments %+v, want the repost of comment 11", cs)
	}
}

// TestMergeStepsNone: a task without a steps comment gets no repost.
func TestMergeStepsNone(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.comments[5] = []Comment{
		{ID: 10, Comment: "<p>This can be closed once the PR is merged.</p>", Author: User{Username: "claude-opus"}},
		{ID: 11, Comment: stepsBody, Author: User{Username: gordon}},
	}
	if err := executor(f, nil).Execute(ctx, mergeStepsAction("sperano/vigie#4")); err != nil || len(f.comments[5]) != 2 {
		t.Fatalf("no steps: %v, %+v", err, f.comments[5])
	}
	if len(f.writes) != 0 {
		t.Errorf("writes %v, want none", f.writes)
	}
}

// TestMergeStepsFailures: a failed comment read posts nothing and is
// retried; a malformed PR reference is permanent.
func TestMergeStepsFailures(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.comments[5] = []Comment{{ID: 11, Comment: stepsBody, Author: User{Username: "eric"}}}
	f.failNext["GET ^/tasks/(\\d+)/comments$"] = true
	ex := executor(f, nil)
	if err := ex.Execute(ctx, mergeStepsAction("sperano/vigie#4")); err == nil || worker.IsPermanent(err) || len(f.comments[5]) != 1 {
		t.Fatalf("failed read: %v, %d comments, want a retried error and no post", err, len(f.comments[5]))
	}
	if err := ex.Execute(ctx, mergeStepsAction("vigie")); !worker.IsPermanent(err) || len(f.comments[5]) != 1 {
		t.Fatalf("malformed PR reference: %v, %d comments, want permanent", err, len(f.comments[5]))
	}
}

// TestMergeStepsPostWithoutSteps: a post whose steps comment is gone by
// the render posts nothing rather than a bare marker.
func TestMergeStepsPostWithoutSteps(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	if err := executor(f, nil).postNotice(ctx, mergeStepsAction("sperano/vigie#4")); err != nil || len(f.comments[5]) != 0 {
		t.Fatalf("post without steps: %v, %+v", err, f.comments[5])
	}
}
