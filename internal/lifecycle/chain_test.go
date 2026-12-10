package lifecycle

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

func TestChainNotices(t *testing.T) {
	f := newFake(t)
	f.board()
	parent := Task{ID: 40, ProjectID: 3, Title: "Parent"}
	parent.RelatedTasks = map[string][]Related{"subtask": {{ID: 42}, {ID: 41}}}
	f.put(parent)
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First", Done: true, Assignees: []User{{Username: "eric"}, {Username: "claude-opus"}}})
	f.put(Task{ID: 42, ProjectID: 3, Index: 2, Title: "Second", Done: true, Labels: []Label{{ID: 4, Title: "chain"}}})
	f.seed(41, Comment{ID: 1, Author: User{Username: gordon},
		Comment: `<p>MERGED: <a href="https://github.com/o/r/pull/1">#1</a></p>` + "<!-- kelos:merged -->"})
	f.seed(42, Comment{ID: 2, Author: User{Username: gordon},
		Comment: `<ul><li><a href="https://github.com/o/r/pull/2">x</a></li></ul>` + "<!-- kelos:chain-done -->"})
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
	if !strings.Contains(cs[0].Comment, "[\\#1 First](https://vikunja.example/tasks/41). AGENT `claude-opus`") {
		t.Errorf("started notice %s", cs[0].Comment)
	}
	if !strings.Contains(cs[1].Comment, "- [https://github.com/o/r/pull/1](https://github.com/o/r/pull/1)\n"+
		"- [https://github.com/o/r/pull/2](https://github.com/o/r/pull/2)") {
		t.Errorf("done notice %s", cs[1].Comment)
	}
	// A complete chain's card is not moved: the notice promises no move.
	if !strings.HasPrefix(cs[1].Comment, "CHAIN COMPLETE. EVERY SUBTASK IS DONE. LOOK IT OVER AND CLOSE IT YOURSELF.\n\n") {
		t.Errorf("done notice %s, want no card move promised", cs[1].Comment)
	}
	// The legacy chain posted the same notice: notify_once by kind and link.
	again := action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")
	again.Key += ":other-decision"
	if err := ex.Execute(ctx, again); err != nil || len(f.posts(40)) != 2 {
		t.Fatalf("second chain-started for 41: %v, %d comments", err, len(f.posts(40)))
	}
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "42")); err != nil || len(f.posts(40)) != 3 {
		t.Fatalf("chain-started for 42: %v, %d comments", err, len(f.posts(40)))
	}
}

// TestClosedChainDoneNotice pins that a nested chain's chain-done notice
// (detail closed) says the card is closed, not that it goes to Review,
// and keeps the chain-done marker.
func TestClosedChainDoneNotice(t *testing.T) {
	f := newFake(t)
	f.board()
	parent := Task{ID: 40, ProjectID: 3, Title: "Parent"}
	parent.RelatedTasks = map[string][]Related{"subtask": {{ID: 41}}}
	f.put(parent)
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First", Done: true})
	f.seed(41, Comment{ID: 1, Author: User{Username: gordon},
		Comment: `<p>MERGED: <a href="https://github.com/o/r/pull/1">#1</a></p>` + "<!-- kelos:merged -->"})
	if err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainDone, notice.ChainClosed)); err != nil {
		t.Fatal(err)
	}
	cs := f.posts(40)
	if len(cs) != 1 {
		t.Fatalf("%d comments on the parent", len(cs))
	}
	want := "CHAIN COMPLETE. EVERY SUBTASK IS DONE. THE CARD IS CLOSED, SO THE CHAIN ABOVE MOVES ON.\n\nMERGED:\n\n" +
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
			f.board()
			f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
			f.seed(40, Comment{ID: 1, Author: User{Username: gordon}, Comment: notice.HTML(c.earlier)})
			if err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainDone, c.detail)); err != nil {
				t.Fatal(err)
			}
			cs := f.posts(40)
			if posted := len(cs) == 2; posted != c.wantPosted {
				t.Fatalf("%d comments on the parent, want posted=%v", len(cs), c.wantPosted)
			}
			if c.wantPosted && notice.DoneClosed(cs[1].Comment) != (c.detail == notice.ChainClosed) {
				t.Errorf("posted notice %s, want closed=%v", cs[1].Comment, c.detail == notice.ChainClosed)
			}
		})
	}
}

// TestUnmarkedChainNoAgentIsNotPostedTwice pins that a chain-no-agent
// notice Gordon already posted without a marker counts by its opening
// phrase, in HTML on Vikunja or recorded in Markdown on the thread: a
// re-run under another decision posts nothing.
func TestUnmarkedChainNoAgentIsNotPostedTwice(t *testing.T) {
	text := notice.Chain{}.NoAgentText()
	for name, earlier := range map[string]func(*fakeVikunja){
		"html on vikunja": func(f *fakeVikunja) {
			f.seed(40, Comment{ID: 1, Author: User{Username: gordon}, Comment: notice.HTML(text)})
		},
		"markdown recorded": func(f *fakeVikunja) { f.thread.message(40, store.KindNotice, gordon, text) },
	} {
		f := newFake(t)
		f.board()
		f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
		earlier(f)
		if err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainNoAgent, "")); err != nil {
			t.Fatal(err)
		}
		if cs := f.posts(40); len(cs) != 1 {
			t.Fatalf("%s: %d comments on the parent, want the earlier notice only", name, len(cs))
		}
	}
}

// TestParallelChainStartedNotice pins the started notice of a subtask of
// a parent in a parallel project: side by side, not one at a time, with
// the opener the chain's in-flight check finds; a parent elsewhere keeps
// the sequential text.
func TestParallelChainStartedNotice(t *testing.T) {
	for _, c := range []struct {
		name     string
		parallel map[int64]bool
		want     string
	}{
		{"parallel project", map[int64]bool{3: true}, "SIDE BY SIDE"},
		{"other project", map[int64]bool{9: true}, "ONE CASE AT A TIME"},
		{"none", nil, "ONE CASE AT A TIME"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.board()
			f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
			f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First", Assignees: []User{{Username: "claude-opus"}}})
			ex := executor(f, nil)
			ex.ParallelProjects = c.parallel
			if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")); err != nil {
				t.Fatal(err)
			}
			cs := f.posts(40)
			if len(cs) != 1 || !strings.Contains(cs[0].Comment, c.want) ||
				!notice.ChainStartedFor([]event.TaskComment{{Author: gordon, Body: notice.HTML(cs[0].Comment)}}, gordon, "https://vikunja.example", 41) {
				t.Fatalf("comments %+v, want one started notice saying %q", cs, c.want)
			}
		})
	}
}

// TestChainCycleNotice pins the cycle notice: its members linked in id
// order, posted once per cycle, and a detail naming no task refused for
// good.
func TestChainCycleNotice(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First"})
	f.put(Task{ID: 42, ProjectID: 3, Index: 2, Title: "Second"})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(40), notice.ChainCycle, notice.CycleDetail([]int64{42, 41}))
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	want := "THE CHAIN IS STUCK IN A CYCLE: [\\#1 First](https://vikunja.example/tasks/41), " +
		"[\\#2 Second](https://vikunja.example/tasks/42). EACH OF THEM WAITS FOR ANOTHER, SO NONE CAN START. " +
		"REMOVE ONE OF THEIR BLOCKED-BY RELATIONS AND THE CHAIN MOVES ON."
	if cs := f.posts(40); len(cs) != 1 || cs[0].Comment != want {
		t.Fatalf("comments %+v, want one %s", cs, want)
	}
	bad := action.Notice(action.VikunjaTask(40), notice.ChainCycle, "x")
	if err := ex.Execute(ctx, bad); err == nil || !worker.IsPermanent(err) {
		t.Errorf("bad detail: %v, want a permanent error", err)
	}
}
