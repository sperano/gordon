package lifecycle

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// recordMerged records the merged notice of the pull request ref on
// task's thread, as Gordon records it.
func recordMerged(f *fake, task int64, ref string) {
	url, _ := notice.PRURL(ref)
	f.thread.notice(task, action.Notice(action.VikunjaTask(task), notice.Merged, ref), notice.MergedText(url))
}

// TestChainNotices: the started notice names its subtask; the done notice
// lists the pull requests the merged and nested done notices Gordon
// recorded on the subtasks name, not a merged notice posted on Vikunja.
func TestChainNotices(t *testing.T) {
	f := newFake(t)
	parent := Task{ID: 40, ProjectID: 3, Title: "Parent"}
	parent.RelatedTasks = map[string][]Related{"subtask": {{ID: 42}, {ID: 41}}}
	f.put(parent)
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First", Done: true, Assignees: []User{{Username: "claude-opus"}}})
	f.put(Task{ID: 42, ProjectID: 3, Index: 2, Title: "Second", Done: true, Labels: []Label{{Title: "chain"}}})
	f.seed(41, Comment{ID: 1, Author: User{Username: gordon},
		Comment: `<p>MERGED: <a href="https://github.com/o/r/pull/9">#9</a></p>` + "<!-- kelos:merged -->"})
	recordMerged(f, 41, "o/r#1")
	f.thread.notice(42, action.Notice(action.VikunjaTask(42), notice.ChainDone, notice.ChainClosed),
		notice.Chain{}.DoneText([]string{"https://github.com/o/r/pull/2"}, true))
	ex := executor(f, nil)
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")); err != nil {
		t.Fatal(err)
	}
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainDone, "")); err != nil {
		t.Fatal(err)
	}
	cs := f.posts(40)
	if len(cs) != 2 {
		t.Fatalf("%d comments on the parent", len(cs))
	}
	if cs[0].Comment != "Next up: \\#1 First" {
		t.Errorf("started notice %s", cs[0].Comment)
	}
	// Exactly the recorded pull requests, not #9 of the Vikunja comment;
	// a complete chain's card is not moved: the notice promises no move.
	const wantDone = "CHAIN COMPLETE. EVERY SUBTASK IS DONE. LOOK IT OVER AND CLOSE IT YOURSELF.\n\n" +
		"MERGED:\n\n" +
		"- [https://github.com/o/r/pull/1](https://github.com/o/r/pull/1)\n" +
		"- [https://github.com/o/r/pull/2](https://github.com/o/r/pull/2)"
	if cs[1].Comment != wantDone {
		t.Errorf("done notice %q, want %q", cs[1].Comment, wantDone)
	}
	// Recorded once: the same notice again records nothing.
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")); err != nil ||
		len(f.posts(40)) != 2 {
		t.Fatalf("second chain-started for 41: %v, %d comments", err, len(f.posts(40)))
	}
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "42")); err != nil || len(f.posts(40)) != 3 {
		t.Fatalf("chain-started for 42: %v, %d comments", err, len(f.posts(40)))
	}
}

// TestClosedChainDoneNotice pins that a chain's chain-done notice
// (detail closed) says the card is closed, not that it goes to Review,
// and keeps the chain-done marker.
func TestClosedChainDoneNotice(t *testing.T) {
	f := newFake(t)
	parent := Task{ID: 40, ProjectID: 3, Title: "Parent"}
	parent.RelatedTasks = map[string][]Related{"subtask": {{ID: 41}}}
	f.put(parent)
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First", Done: true})
	recordMerged(f, 41, "o/r#1")
	if err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainDone, notice.ChainClosed)); err != nil {
		t.Fatal(err)
	}
	cs := f.posts(40)
	if len(cs) != 1 {
		t.Fatalf("%d comments on the parent", len(cs))
	}
	want := "CHAIN COMPLETE. EVERY SUBTASK IS DONE. THE CARD IS CLOSED. A CHAIN ABOVE, IF ANY, MOVES ON.\n\nMERGED:\n\n" +
		"- [https://github.com/o/r/pull/1](https://github.com/o/r/pull/1)"
	if cs[0].Comment != want {
		t.Errorf("closed done notice %s, want %s", cs[0].Comment, want)
	}
}

// TestChainDoneVariantsAreDistinct pins that an earlier chain-done of the
// other variant does not count as posted: a top-level chain that went to
// Review, later nested and completed again, still gets its closed notice
// (and the reverse), while the same variant is not posted twice.
func TestChainDoneVariantsAreDistinct(t *testing.T) {
	open := notice.Chain{}.DoneText(nil, false)
	closed := notice.Chain{}.DoneText(nil, true)
	cases := []struct {
		name, earlier, detail string
		wantPosted            bool
	}{
		{"closed after review", open, notice.ChainClosed, true},
		{"review after closed", closed, "", true},
		{"closed again", closed, notice.ChainClosed, false},
		{"review again", open, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
			earlier := notice.ChainClosed
			if c.earlier == open {
				earlier = ""
			}
			f.thread.notice(40, action.Notice(action.VikunjaTask(40), notice.ChainDone, earlier), c.earlier)
			if err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainDone, c.detail)); err != nil {
				t.Fatal(err)
			}
			cs := f.posts(40)
			if posted := len(cs) == 2; posted != c.wantPosted {
				t.Fatalf("%d comments on the parent, want posted=%v", len(cs), c.wantPosted)
			}
			if c.wantPosted && strings.Contains(cs[1].Comment, "THE CARD IS CLOSED") != (c.detail == notice.ChainClosed) {
				t.Errorf("posted notice %s, want closed=%v", cs[1].Comment, c.detail == notice.ChainClosed)
			}
		})
	}
}

// TestChainNoAgentPostedOnce: a chain-no-agent notice Gordon recorded
// under its key is not recorded again; the same text posted on Vikunja,
// or recorded under no key, does not count.
func TestChainNoAgentPostedOnce(t *testing.T) {
	text := notice.Chain{}.NoAgentText()
	a := action.Notice(action.VikunjaTask(40), notice.ChainNoAgent, "")
	for name, c := range map[string]struct {
		earlier func(*fake)
		want    int
	}{
		"recorded under its key": {func(f *fake) { f.thread.notice(40, a, text) }, 1},
		"html on vikunja": {func(f *fake) {
			f.seed(40, Comment{ID: 1, Author: User{Username: gordon}, Comment: notice.Markdown(text)})
		}, 2},
		"recorded under no key": {func(f *fake) { f.thread.message(40, store.KindNotice, gordon, text) }, 2},
	} {
		f := newFake(t)
		f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
		c.earlier(f)
		if err := executor(f, nil).Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
		if cs := f.posts(40); len(cs) != c.want {
			t.Fatalf("%s: %d comments on the parent, want %d", name, len(cs), c.want)
		}
	}
}

// TestChainStartedNotice pins the started notice of a subtask: its link
// alone, whatever its agent, its own subtasks or its parent's project,
// with the opener the chain's in-flight check finds.
func TestChainStartedNotice(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First", Assignees: []User{{Username: "claude-opus"}}})
	ex := executor(f, nil)
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")); err != nil {
		t.Fatal(err)
	}
	cs := f.posts(40)
	const want = "Next up: \\#1 First"
	thread, err := f.thread.TaskComments(ctx, 40)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs[0].Comment != want || !notice.ChainStartedFor(thread, action.VikunjaTask(40), 41) {
		t.Fatalf("comments %+v, want one started notice %q", cs, want)
	}
}

// TestChainCycleNotice pins the cycle notice: its members linked to
// their Gordon pages in id order, posted once per cycle, and a detail
// naming no task refused for good.
func TestChainCycleNotice(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First"})
	f.put(Task{ID: 42, ProjectID: 3, Index: 2, Title: "Second"})
	ex := executor(f, nil)
	ex.Links = gordonLinks
	a := action.Notice(action.VikunjaTask(40), notice.ChainCycle, notice.CycleDetail([]int64{42, 41}))
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	want := "THE CHAIN IS STUCK IN A CYCLE: [\\#1 First](https://gordon.example/tasks/1), " +
		"[\\#2 Second](https://gordon.example/tasks/2). EACH OF THEM WAITS FOR ANOTHER, SO NONE CAN START. " +
		"REMOVE ONE OF THEIR BLOCKED-BY RELATIONS AND THE CHAIN MOVES ON."
	if cs := f.posts(40); len(cs) != 1 || cs[0].Comment != want {
		t.Fatalf("comments %+v, want one %s", cs, want)
	}
	bad := action.Notice(action.VikunjaTask(40), notice.ChainCycle, "x")
	if err := ex.Execute(ctx, bad); err == nil || !worker.IsPermanent(err) {
		t.Errorf("bad detail: %v, want a permanent error", err)
	}
}
