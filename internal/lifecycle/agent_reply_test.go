package lifecycle

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// agentReply is the agent reply action of command key on task 5.
func agentReply(key, text string) action.Action {
	a := action.New(action.PostNotice, action.VikunjaTask(5), notice.AgentReply)
	a.Key += ":" + key
	a.Detail = notice.NewAgentReply("claude-opus", text).String()
	return a
}

// TestAgentReplyIsRecordedAsTheAgents: the reply is recorded on the
// task's thread as the agent's, its Markdown as written, keyed by the
// action, and nothing is posted on Vikunja; a retry records nothing more.
func TestAgentReplyIsRecordedAsTheAgents(t *testing.T) {
	f := newFake(t)
	f.board()
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	a := agentReply("mcp-post_comment-1", "Done: **see** the PR.")
	if applied, err := ex.Recover(ctx, a); err != nil || applied {
		t.Fatalf("Recover before = %v, %v, want not applied", applied, err)
	}
	for range 2 {
		if err := ex.Execute(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	want := []store.TranscriptRecord{{ID: 5001, At: fakeNow, Source: store.SourceGordon, Kind: store.KindAgentReply,
		Author: "claude-opus", Body: "Done: **see** the PR.", Key: a.Key}}
	if got := f.thread.recorded(5); len(got) != 1 || got[0] != want[0] {
		t.Fatalf("recorded %+v, want %+v", got, want)
	}
	if len(f.writes) != 0 {
		t.Fatalf("Vikunja writes %v, want none", f.writes)
	}
	if applied, err := ex.Recover(ctx, a); err != nil || !applied {
		t.Fatalf("Recover after = %v, %v, want applied", applied, err)
	}
}

// TestAgentReplyWithABadDetailFailsForGood: a detail that is no reply
// (not JSON) is refused permanently, recording nothing.
func TestAgentReplyWithABadDetailFailsForGood(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	a := agentReply("mcp-post_comment-1", "x")
	a.Detail = notice.AgentReplyText("claude-opus", "x")
	if err := executor(f, nil).Execute(ctx, a); !worker.IsPermanent(err) {
		t.Fatalf("a bad detail: %v, want permanent", err)
	}
	if got := f.thread.recorded(5); len(got) != 0 {
		t.Fatalf("recorded %+v, want nothing", got)
	}
}

// TestAgentReplyRecordFailureIsReturned: a record the store refuses is
// the action's error, retried.
func TestAgentReplyRecordFailureIsReturned(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	f.thread.writeErr = errors.New("db down")
	if err := executor(f, nil).Execute(ctx, agentReply("k", "x")); !errors.Is(err, f.thread.writeErr) {
		t.Fatalf("record refused: %v, want the store's error", err)
	}
}

// TestAgentRepliesOfOneTextAreTwo: two requests of the same text are two
// replies: they are keyed by their requests.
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
	if got := f.thread.bodies(5); len(got) != 2 || got[0] != "Same." || got[1] != "Same." {
		t.Fatalf("recorded %q, want two replies", got)
	}
}

// TestAgentReplyPostedOnVikunjaIsFound: a reply Gordon's user posted on
// Vikunja before the replies were recorded, carrying its action's
// marker, is the reply: nothing is recorded again.
func TestAgentReplyPostedOnVikunjaIsFound(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	a := agentReply("mcp-post_comment-1", "Done.")
	f.thread.comment(5, 77, gordon, notice.AgentReplyText("claude-opus", "Done.")+notice.ActionMarker(a.Key))
	if err := executor(f, nil).Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := f.thread.recorded(5); len(got) != 0 {
		t.Fatalf("recorded %+v, want nothing: the reply is on Vikunja", got)
	}
}

// TestAgentReplyIsNoNotice: a reply that reads like a merged notice
// posted before the markers (MERGED: and the pull request's link), on
// Vikunja by Gordon's user or recorded as the agent's, does not stand for
// that notice: the notice is recorded.
func TestAgentReplyIsNoNotice(t *testing.T) {
	for name, seed := range map[string]func(*fakeThread, string){
		"posted on Vikunja": func(th *fakeThread, md string) {
			th.comment(5, 77, gordon, notice.AgentReplyText("claude-opus", md))
		},
		"recorded": func(th *fakeThread, md string) { th.message(5, store.KindAgentReply, "claude-opus", md) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.board()
			f.put(Task{ID: 5, ProjectID: 3})
			ex := executor(f, nil)
			md := "MERGED: [#1](https://github.com/o/r/pull/1)"
			if !notice.MergedPosted(notice.AgentReplyText("claude-opus", md), "https://github.com/o/r/pull/1") {
				t.Fatal("the reply must read as a merged notice for this test to mean anything")
			}
			seed(f.thread, md)
			merged := action.Notice(action.VikunjaTask(5), notice.Merged, "o/r#1")
			if err := ex.Execute(ctx, merged); err != nil {
				t.Fatal(err)
			}
			if got := f.thread.bodies(5); len(got) != 1 || got[0] != notice.MergedText("https://github.com/o/r/pull/1") {
				t.Fatalf("recorded %q, want the merged notice", got)
			}
		})
	}
}
