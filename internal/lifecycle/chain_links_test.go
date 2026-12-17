package lifecycle

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
)

// gordonLinks is Gordon's web app as the deployment configures it.
var gordonLinks = Links{Web: "https://gordon.example", Tasks: &fakeRows{}}

// TestChainNoticeLinksGordon: with Gordon's web app configured, a chain
// notice links its subtask's Gordon page, by its Gordon id; the notice
// recorded is what the chain's started check finds.
func TestChainNoticeLinksGordon(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Index: 7, Title: "First", Assignees: []User{{Username: "claude-opus"}}})
	ex := executor(f, nil)
	ex.Links = gordonLinks
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")); err != nil {
		t.Fatal(err)
	}
	cs := f.posts(40)
	if len(cs) != 1 || cs[0].Comment != "Next up: [\\#7 First](https://gordon.example/tasks/7)" {
		t.Fatalf("comments %+v, want one started notice linking Gordon's page", cs)
	}
	thread, err := f.thread.TaskComments(ctx, 40)
	if err != nil {
		t.Fatal(err)
	}
	if !notice.ChainStartedFor(thread, action.VikunjaTask(40), 41) {
		t.Errorf("the chain's started check missed %+v", thread)
	}
}

// TestChainNoticeUnlinkedWithoutWeb: without Gordon's web app, a chain
// notice names its subtask unlinked: it never links Vikunja.
func TestChainNoticeUnlinkedWithoutWeb(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Index: 7, Title: "First", Assignees: []User{{Username: "claude-opus"}}})
	ex := executor(f, nil)
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")); err != nil {
		t.Fatal(err)
	}
	if cs := f.posts(40); len(cs) != 1 || cs[0].Comment != "Next up: \\#7 First" {
		t.Fatalf("comments %+v, want one unlinked started notice", cs)
	}
}

// TestChainNoticeAfterVikunjaNotice: a started notice Gordon's user
// posted on Vikunja, which Gordon never recorded, does not count: the
// notice is recorded.
func TestChainNoticeAfterVikunjaNotice(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Index: 7, Title: "First", Assignees: []User{{Username: "claude-opus"}}})
	old := `<p>NEXT UP IN THE CHAIN: <a href="https://vikunja.example/tasks/41">#7</a>.</p><!-- kelos:chain-started -->`
	f.seed(40, Comment{ID: 1, Author: User{Username: gordon}, Comment: old})
	ex := executor(f, nil)
	a := action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := f.thread.recorded(40); len(got) != 1 || got[0].Key != a.Key {
		t.Fatalf("recorded %+v, want the started notice", got)
	}
}
