package lifecycle

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// gordonLinks is Gordon's web app as the deployment configures it.
var gordonLinks = Links{Web: "https://gordon.example", Tasks: &fakeRows{}}

// TestChainNoticeLinksGordon: with Gordon's web app configured, a chain
// notice links its subtask's Gordon page, which the chain's started check
// finds.
func TestChainNoticeLinksGordon(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First", Assignees: []User{{Username: "claude-opus"}}})
	ex := executor(f, nil)
	ex.Links = gordonLinks
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")); err != nil {
		t.Fatal(err)
	}
	cs := f.posts(40)
	if len(cs) != 1 || cs[0].Comment != "Next up: [\\#1 First](https://gordon.example/vikunja/tasks/41)" {
		t.Fatalf("comments %+v, want one started notice linking Gordon's page", cs)
	}
	body := notice.HTML(cs[0].Comment)
	if !notice.ChainStartedFor([]event.TaskComment{{Author: gordon, Body: body}}, gordon, 41) {
		t.Errorf("the chain's started check missed %s", body)
	}
}

// TestChainNoticeAfterVikunjaLink: a started notice posted before, linking
// the subtask's Vikunja page, still counts: the new one is not posted
// again.
func TestChainNoticeAfterVikunjaLink(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
	f.put(Task{ID: 41, ProjectID: 3, Index: 1, Title: "First", Assignees: []User{{Username: "claude-opus"}}})
	old := notice.Chain{Web: "https://vikunja.example", StartBucket: "Doing"}.
		StartedText(event.Task{ID: 41, Index: 1, Title: "First"})
	f.seed(40, Comment{ID: 1, Author: User{Username: gordon}, Comment: notice.HTML(old)})
	ex := executor(f, nil)
	ex.Links = gordonLinks
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "41")); err != nil {
		t.Fatal(err)
	}
	if cs := f.posts(40); len(cs) != 1 {
		t.Fatalf("comments %+v, want the earlier notice only", cs)
	}
}

// TestBlockerWaitNoticeLinksGordon: with Gordon's web app configured, the
// blocker-wait notice links each blocker's Gordon page.
func TestBlockerWaitNoticeLinksGordon(t *testing.T) {
	f, ex := blockedWorld(t, blockedTask(false), store.StatusQueued)
	ex.Links = gordonLinks
	if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(5), notice.BlockerWait, "1")); err != nil {
		t.Fatal(err)
	}
	want := "NOT SO FAST. THIS CARD IS IN `Doing`, BUT IT IS BLOCKED BY " +
		"[\\#3 First](https://gordon.example/vikunja/tasks/41), [\\#5 Last](https://gordon.example/vikunja/tasks/43). " +
		"NO AGENT STARTS UNTIL EVERY ONE OF THEM IS DONE; THEN THE AGENT STARTS BY ITSELF."
	if cs := f.posts(5); len(cs) != 1 || cs[0].Comment != want {
		t.Fatalf("comments %+v, want one %q", cs, want)
	}
}

// TestChainNoticeAfterLegacyStarted: a started notice posted with the
// legacy "NEXT UP IN THE CHAIN" opener, in each of its old variants, still
// counts: the executor posts no new one.
func TestChainNoticeAfterLegacyStarted(t *testing.T) {
	b, err := os.ReadFile("../notice/testdata/html/texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var texts map[string]json.RawMessage
	if err := json.Unmarshal(b, &texts); err != nil {
		t.Fatal(err)
	}
	// The legacy goldens announce subtask 12, "#3 Ship <it> & \"more\"".
	for _, key := range []string{"chain_started", "chain_started_nested", "chain_started_parallel", "chain_started_parallel_nested"} {
		t.Run(key, func(t *testing.T) {
			var old string
			if err := json.Unmarshal(texts[key], &old); err != nil {
				t.Fatalf("golden %s: %v", key, err)
			}
			f := newFake(t)
			f.put(Task{ID: 40, ProjectID: 3, Title: "Parent"})
			f.put(Task{ID: 12, ProjectID: 3, Index: 3, Title: `Ship <it> & "more"`, Assignees: []User{{Username: "claude-opus"}}})
			f.seed(40, Comment{ID: 1, Author: User{Username: gordon}, Comment: old})
			ex := executor(f, nil)
			ex.Links = gordonLinks
			if err := ex.Execute(ctx, action.Notice(action.VikunjaTask(40), notice.ChainStarted, "12")); err != nil {
				t.Fatal(err)
			}
			if cs := f.posts(40); len(cs) != 1 || cs[0].Comment != old {
				t.Fatalf("comments %+v, want the legacy notice only", cs)
			}
		})
	}
}
