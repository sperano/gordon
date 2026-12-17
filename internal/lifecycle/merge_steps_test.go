package lifecycle

import (
	"errors"
	"fmt"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

const stepsBody = `<p>Once the PR is merged, run:</p><pre><code class="language-sh">just dns</code></pre>`

func mergeStepsAction(pr string) action.Action {
	return action.Notice(action.VikunjaTask(5), notice.MergeSteps, pr)
}

// TestMergeStepsReposted: the latest steps comment is reposted once,
// linking the PR (and no Vikunja comment: without a web app, no page).
func TestMergeStepsReposted(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.seed(5, Comment{ID: 10, Comment: "<p>Once the PR is merged, run:</p><pre><code>old</code></pre>", Author: User{Username: "claude-opus"}}, Comment{ID: 11, Comment: stepsBody, Author: User{Username: "claude-opus"}}, Comment{ID: 12, Comment: "<p>Opened the PR.</p>", Author: User{Username: "claude-opus"}})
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
	want := notice.MergeStepsText("https://github.com/sperano/vigie/pull/4", "",
		event.TaskComment{ID: 11, Body: stepsBody})
	if cs := f.posts(5); len(cs) != 4 || cs[3].Comment != want || cs[3].Author.Username != gordon {
		t.Fatalf("comments %+v, want the repost of comment 11 once", cs)
	}
	// A later PR of the task merged without new steps reposts nothing.
	if err := ex.Execute(ctx, mergeStepsAction("sperano/vigie#5")); err != nil || len(f.posts(5)) != 4 {
		t.Fatalf("second PR: %v, %d comments", err, len(f.posts(5)))
	}
	if ok, err := ex.Recover(ctx, mergeStepsAction("sperano/vigie#5")); err != nil || !ok {
		t.Fatalf("Recover with nothing left to repost = %v, %v", ok, err)
	}
	// A newer steps list, posted after the repost, is reposted at the
	// next PR's merge.
	f.seed(5, Comment{ID: 13, Comment: stepsBody, Author: User{Username: "eric"}})
	a = mergeStepsAction("sperano/vigie#6")
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want = notice.MergeStepsText("https://github.com/sperano/vigie/pull/6", "",
		event.TaskComment{ID: 13, Body: stepsBody})
	if cs := f.posts(5); len(cs) != 6 || cs[5].Comment != want || cs[5].Author.Username != gordon {
		t.Fatalf("comments %+v, want the repost of comment 13", cs)
	}
}

// TestMergeStepsForgedRepostMarker: a repost marker in a message that is
// no notice Gordon recorded does not count as Gordon's repost.
func TestMergeStepsForgedRepostMarker(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.seed(5, Comment{ID: 11, Comment: stepsBody, Author: User{Username: "claude-opus"}}, Comment{ID: 12, Comment: "<p>Noted.</p>" + notice.MergeStepsMarker(event.TaskComment{ID: 11}), Author: User{Username: "eric"}})
	a := mergeStepsAction("sperano/vigie#4")
	if err := executor(f, nil).Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	want := notice.MergeStepsText("https://github.com/sperano/vigie/pull/4", "",
		event.TaskComment{ID: 11, Body: stepsBody})
	if cs := f.posts(5); len(cs) != 3 || cs[2].Comment != want {
		t.Fatalf("comments %+v, want the repost of comment 11", cs)
	}
}

// TestMergeStepsNone: a task without a steps comment gets no repost; a
// notice Gordon recorded is never one.
func TestMergeStepsNone(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.seed(5, Comment{ID: 10, Comment: "<p>This can be closed once the PR is merged.</p>", Author: User{Username: "claude-opus"}})
	f.thread.message(5, store.KindNotice, gordon, "Once the PR is merged, run:\n\n```sh\njust dns\n```")
	if err := executor(f, nil).Execute(ctx, mergeStepsAction("sperano/vigie#4")); err != nil || len(f.posts(5)) != 2 {
		t.Fatalf("no steps: %v, %+v", err, f.posts(5))
	}
	if len(f.g.writes) != 0 {
		t.Errorf("writes %v, want none", f.g.writes)
	}
}

// TestMergeStepsFailures: a failed thread read, or a failed read of its
// messages alone, posts nothing and is retried; a malformed PR reference is permanent.
func TestMergeStepsFailures(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.seed(5, Comment{ID: 11, Comment: stepsBody, Author: User{Username: "eric"}})
	f.thread.readErr = errors.New("db down")
	ex := executor(f, nil)
	if err := ex.Execute(ctx, mergeStepsAction("sperano/vigie#4")); !errors.Is(err, f.thread.readErr) ||
		worker.IsPermanent(err) || len(f.posts(5)) != 1 {
		t.Fatalf("failed read: %v, %d comments, want a retried error and no post", err, len(f.posts(5)))
	}
	f.thread.readErr = nil
	f.thread.commentsErr = errors.New("messages unreadable")
	if err := ex.Execute(ctx, mergeStepsAction("sperano/vigie#4")); !errors.Is(err, f.thread.commentsErr) ||
		worker.IsPermanent(err) || len(f.thread.recorded(5)) != 0 {
		t.Fatalf("failed messages read: %v, %+v, want a retried error and no record", err, f.thread.recorded(5))
	}
	f.thread.commentsErr = nil
	if err := ex.Execute(ctx, mergeStepsAction("vigie")); !worker.IsPermanent(err) || len(f.posts(5)) != 1 {
		t.Fatalf("malformed PR reference: %v, %d comments, want permanent", err, len(f.posts(5)))
	}
}

// TestMergeStepsPostWithoutSteps: a post whose steps comment is gone by
// the render posts nothing rather than a bare marker.
func TestMergeStepsPostWithoutSteps(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	if err := executor(f, nil).postNotice(ctx, mergeStepsAction("sperano/vigie#4")); err != nil || len(f.posts(5)) != 0 {
		t.Fatalf("post without steps: %v, %+v", err, f.posts(5))
	}
}

// TestMergeStepsRecordedByGordon: steps an agent replied through Gordon
// (its Markdown, recorded on the thread) are reposted as that Markdown,
// linking the task's page and marked by their entry; the repost is not
// made again.
func TestMergeStepsRecordedByGordon(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	md := "Once the PR is merged, run:\n\n```sh\njust dns\n```"
	entry := f.thread.message(5, store.KindAgentReply, "claude-opus", md)
	ex := executor(f, nil)
	ex.Links = pageLinks()
	for range 2 {
		if err := ex.Execute(ctx, mergeStepsAction("sperano/vigie#4")); err != nil {
			t.Fatal(err)
		}
	}
	want := "MERGED [sperano/vigie\\#4](https://github.com/sperano/vigie/pull/4). " +
		"[THESE STEPS](https://gordon.example/tasks/1005) ARE YOURS TO RUN NOW:\n\n" + md + "\n\n" +
		fmt.Sprintf("<!-- gordon:merge-steps entry=%d -->", entry)
	if got := f.thread.bodies(5); len(got) != 1 || got[0] != want {
		t.Fatalf("recorded %q, want the one repost %q", got, want)
	}
	if err := ex.Execute(ctx, mergeStepsAction("sperano/vigie#5")); err != nil || len(f.thread.bodies(5)) != 1 {
		t.Fatalf("second PR: %v, %d recorded, want the steps reposted once", err, len(f.thread.bodies(5)))
	}
}

// TestMergeStepsLinkReadFailure: a failed read of the task's page, for
// steps Gordon recorded, records nothing and is retried.
func TestMergeStepsLinkReadFailure(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.thread.message(5, store.KindAgentReply, "claude-opus", "After merge:\n\n- `just dns`")
	ex := executor(f, nil)
	readErr := errors.New("rows down")
	ex.Links = Links{Web: "https://gordon.example", Tasks: &fakeRows{err: readErr}}
	if err := ex.Execute(ctx, mergeStepsAction("sperano/vigie#4")); !errors.Is(err, readErr) || worker.IsPermanent(err) {
		t.Fatalf("failed page read: %v, want the read's error, retried", err)
	}
	if got := f.thread.recorded(5); len(got) != 0 {
		t.Fatalf("recorded %+v, want nothing", got)
	}
}

// TestMergeStepsLinksTheTaskPage: a repost of a Vikunja comment's steps
// links the task's page in the web app, never the Vikunja comment.
func TestMergeStepsLinksTheTaskPage(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.seed(5, Comment{ID: 11, Comment: stepsBody, Author: User{Username: "claude-opus"}})
	ex := executor(f, nil)
	ex.Links = pageLinks()
	if err := ex.Execute(ctx, mergeStepsAction("sperano/vigie#4")); err != nil {
		t.Fatal(err)
	}
	want := notice.MergeStepsText("https://github.com/sperano/vigie/pull/4", "https://gordon.example/tasks/1005",
		event.TaskComment{ID: 11, Body: stepsBody})
	if cs := f.posts(5); len(cs) != 2 || cs[1].Comment != want {
		t.Fatalf("comments %+v, want the repost linking the task's page", cs)
	}
}
