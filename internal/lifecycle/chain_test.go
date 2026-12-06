package lifecycle

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
)

func TestChainNotices(t *testing.T) {
	f := newFake(t)
	f.board()
	parent := Task{ID: 40, ProjectID: 3, Title: "Parent"}
	parent.RelatedTasks = map[string][]Related{"subtask": {{ID: 42}, {ID: 41}}}
	f.put(parent)
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First", Done: true, Assignees: []User{{Username: "eric"}, {Username: "claude-opus"}}})
	f.put(Task{ID: 42, ProjectID: 3, Index: 2, Title: "Second", Done: true, Labels: []Label{{ID: 4, Title: "chain"}}})
	f.comments[41] = []Comment{{ID: 1, Author: User{Username: gordon},
		Comment: `<p>MERGED: <a href="https://github.com/o/r/pull/1">#1</a></p>` + "<!-- kelos:merged -->"}}
	f.comments[42] = []Comment{{ID: 2, Author: User{Username: gordon},
		Comment: `<ul><li><a href="https://github.com/o/r/pull/2">x</a></li></ul>` + "<!-- kelos:chain-done -->"}}
	ex := executor(f, nil)
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")); err != nil {
		t.Fatal(err)
	}
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainDone, "")); err != nil {
		t.Fatal(err)
	}
	cs := f.comments[40]
	if len(cs) != 2 {
		t.Fatalf("%d comments on the parent", len(cs))
	}
	if !strings.Contains(cs[0].Comment, `<a href="https://vikunja.example/tasks/41">#1 First</a>. AGENT <code>claude-opus</code>`) {
		t.Errorf("started notice %s", cs[0].Comment)
	}
	if !strings.Contains(cs[1].Comment, `<li><a href="https://github.com/o/r/pull/1">https://github.com/o/r/pull/1</a></li>`+
		`<li><a href="https://github.com/o/r/pull/2">https://github.com/o/r/pull/2</a></li>`) {
		t.Errorf("done notice %s", cs[1].Comment)
	}
	// A complete chain's card is not moved: the notice promises no move.
	if !strings.Contains(cs[1].Comment, "<p>CHAIN COMPLETE. EVERY SUBTASK IS DONE. LOOK IT OVER AND CLOSE IT YOURSELF.</p>") {
		t.Errorf("done notice %s, want no card move promised", cs[1].Comment)
	}
	// The legacy chain posted the same notice: notify_once by kind and link.
	again := action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")
	again.Key += ":other-decision"
	if err := ex.Execute(ctx, again); err != nil || len(f.comments[40]) != 2 {
		t.Fatalf("second chain-started for 41: %v, %d comments", err, len(f.comments[40]))
	}
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "42")); err != nil || len(f.comments[40]) != 3 {
		t.Fatalf("chain-started for 42: %v, %d comments", err, len(f.comments[40]))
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
	f.comments[41] = []Comment{{ID: 1, Author: User{Username: gordon},
		Comment: `<p>MERGED: <a href="https://github.com/o/r/pull/1">#1</a></p>` + "<!-- kelos:merged -->"}}
	if err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainDone, notice.ChainClosed)); err != nil {
		t.Fatal(err)
	}
	cs := f.comments[40]
	if len(cs) != 1 {
		t.Fatalf("%d comments on the parent", len(cs))
	}
	want := `<p>CHAIN COMPLETE. EVERY SUBTASK IS DONE. THE CARD IS CLOSED, SO THE CHAIN ABOVE MOVES ON.</p><p>MERGED:</p>` +
		`<ul><li><a href="https://github.com/o/r/pull/1">https://github.com/o/r/pull/1</a></li></ul>`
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
			f.comments[40] = []Comment{{ID: 1, Author: User{Username: gordon}, Comment: c.earlier}}
			if err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainDone, c.detail)); err != nil {
				t.Fatal(err)
			}
			cs := f.comments[40]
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
// phrase: a re-run under another decision posts nothing.
func TestUnmarkedChainNoAgentIsNotPostedTwice(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.comments[40] = []Comment{{ID: 1, Author: User{Username: gordon}, Comment: notice.Chain{}.NoAgentText()}}
	if err := executor(f, nil).Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainNoAgent, "")); err != nil {
		t.Fatal(err)
	}
	if cs := f.comments[40]; len(cs) != 1 {
		t.Fatalf("%d comments on the parent, want the earlier notice only", len(cs))
	}
}
