package lifecycle

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/worker"
)

// agentReply is the agent reply action of command key on task 5.
func agentReply(key, text string) action.Action {
	a := action.New(action.PostNotice, action.VikunjaTask(5), notice.AgentReply)
	a.Key += ":" + key
	a.Detail = notice.AgentReplyText("claude-opus", text)
	return a
}

// TestAgentReplyIsPostedAndRecovered: the reply is posted as rendered by
// the decision; a post whose answer was lost is found by its text (an
// agent reply is Gordon's user's comment, though no notice), so the retry
// posts nothing.
func TestAgentReplyIsPostedAndRecovered(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := agentReply("mcp-post_comment-1", "Done.")
	f.failNext["PUT "+`^/tasks/(\d+)/comments$`] = true
	if err := ex.Execute(ctx, a); !worker.IsAmbiguous(err) {
		t.Fatalf("lost answer: %v, want ambiguous", err)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover = %v, %v, want not applied until the locked check recovers it", applied, err)
	}
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	cs := f.comments[5]
	if len(cs) != 1 || cs[0].Comment != a.Detail {
		t.Fatalf("comments %+v, want the one reply", cs)
	}
	if got := noticeLog(ex).Post(a.Key); got.CommentID != cs[0].ID {
		t.Fatalf("record %+v, want comment %d", got, cs[0].ID)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
}

// TestAgentRepliesOfOneTextAreTwo: two requests of the same text are two
// replies: the first's recorded comment is no post of the second.
func TestAgentRepliesOfOneTextAreTwo(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	for _, key := range []string{"mcp-post_comment-1", "mcp-post_comment-2"} {
		if err := ex.Execute(ctx, agentReply(key, "Same.")); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(f.comments[5]); n != 2 {
		t.Fatalf("%d comments, want two replies", n)
	}
}

// TestAgentReplyIsNoNotice: a reply that reads like a merged notice
// posted before the markers (MERGED: and the pull request's link), posted
// by Gordon's user, does not stand for that notice: the notice is posted.
func TestAgentReplyIsNoNotice(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	merged := action.Notice(action.VikunjaTask(5), notice.Merged, "o/r#1")
	reply := notice.AgentReplyText("claude-opus", "MERGED: [#1](https://github.com/o/r/pull/1)")
	f.comments[5] = []Comment{{ID: 77, Author: User{Username: gordon}, Created: fakeNow, Comment: reply}}
	if !notice.MergedPosted(reply, "https://github.com/o/r/pull/1") {
		t.Fatal("the reply must read as a merged notice for this test to mean anything")
	}
	if err := ex.Execute(ctx, merged); err != nil {
		t.Fatal(err)
	}
	if n := len(f.comments[5]); n != 2 || f.comments[5][1].Comment != notice.MergedText("https://github.com/o/r/pull/1") {
		t.Fatalf("comments %+v, want the reply and the merged notice", f.comments[5])
	}
}
