package dispatch_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/transcript"
)

// messageText is the Gordon-owned message of the samples below.
const messageText = "wrap the call, *then* go"

// messageReceivedAt is when the samples' message was received: after
// the last entry of sampleTranscript.
var messageReceivedAt = time.Date(2026, 12, 1, 9, 7, 0, 0, time.UTC)

// messageSent is a do command on the sample task: a Gordon-owned message
// whose inbox row, and so whose id, is inboxID.
func messageSent(t event.Task) sample {
	body, _ := json.Marshal(event.Command{Key: "web-k1", Task: t.ID, Name: event.CommandDo, Text: messageText})
	return sample{event.Delivery{Source: event.SourceCommand, Body: body, InboxID: inboxID, ReceivedAt: messageReceivedAt},
		route.State{Task: &t}, 0}
}

// askMessageSent is messageSent sent by the ask Session of agent on the
// owner's behalf.
func askMessageSent(t event.Task, agent string) sample {
	body, _ := json.Marshal(event.Command{Key: event.AskKeyPrefix + "send_do-r1", Task: t.ID, Name: event.CommandDo,
		Text: messageText})
	return sample{event.Delivery{Source: event.SourceCommand, Body: body, InboxID: inboxID, ReceivedAt: messageReceivedAt,
		Headers: map[string]string{event.AgentCommandHeader: "mcp", event.AskCommandHeader: agent}},
		route.State{Task: &t}, 0}
}

// TestMessageFollowUpIsBuilt renders the follow-up of a Gordon-owned
// message on a started task (its pull request open): named after the
// message, its prompt quoting the message where a comment's follow-up
// quotes the comment.
func TestMessageFollowUpIsBuilt(t *testing.T) {
	cfg := fixture(t)
	rn, _ := prepared(t, cfg, messageSent(vikunjaTask(gordonID, "pr open")), run.TaskFollowUp)
	if rn.Name != "grdn-2051-gordon-followup-msg42" || rn.Task == nil || rn.Task.Metadata.Name != rn.Name {
		t.Fatalf("run %q, Task %+v", rn.Name, rn.Task)
	}
	if rn.Identity.MessageID != inboxID || rn.Identity.CommentID != 0 {
		t.Fatalf("identity %+v", rn.Identity)
	}
	if got := rn.Task.Metadata.Labels[dispatch.ModeLabel]; got != string(profile.ModeFollowUp) {
		t.Fatalf("mode label %q", got)
	}
	prompt := rn.Task.Spec.Prompt
	for _, want := range []string{
		"Owner: eric\nMessage: 42 (sent through Gordon)\n",
		"the owner's\nmessage (Markdown).\n",
		"<request>\n" + messageText + "\n</request>",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "Comment:") || strings.Contains(prompt, "comment (HTML)") {
		t.Errorf("prompt names a comment:\n%s", prompt)
	}
	if got, ok := rn.Task.Metadata.Annotations["vikunja.spe.quebec/comment"]; !ok || got != "" {
		t.Errorf("comment annotation %q (%v)", got, ok)
	}
}

// TestMessageStartQuotesTheDescription: a do on a task not started is
// its start, and its implementation run's prompt is the start's: the
// description as the body, the message nowhere but as the transcript's
// newest entry (TestTranscriptReadAddsTheMessageOfADoStart); no message
// or comment is named.
func TestMessageStartQuotesTheDescription(t *testing.T) {
	cfg := fixture(t)
	rn, _ := prepared(t, cfg, messageSent(vikunjaTask(gordonID)), run.TaskCommand)
	if rn.Name != "grdn-2051-gordon-impl-opus" || rn.Task == nil || rn.Task.Metadata.Name != rn.Name ||
		rn.Identity.Family != run.TaskImplement || rn.Identity.MessageID != 0 {
		t.Fatalf("run %q %+v, Task %+v", rn.Name, rn.Identity, rn.Task)
	}
	start, _ := prepared(t, cfg, taskUpdated(vikunjaTask(gordonID), "claude-opus"), run.TaskImplement)
	prompt := rn.Task.Spec.Prompt
	// The start's prompt, with the message as the transcript's newest entry.
	want := strings.Replace(start.Task.Spec.Prompt, transcriptBlock(sampleRendered),
		transcriptBlock(sampleRendered+"\n\n"+doStartRendered), 1)
	if want == start.Task.Spec.Prompt {
		t.Fatalf("start prompt lacks the transcript:\n%s", start.Task.Spec.Prompt)
	}
	if prompt != want {
		t.Errorf("prompt:\n%s\n--- want:\n%s", prompt, want)
	}
	if !strings.Contains(prompt, desc) || strings.Count(prompt, messageText) != 1 || strings.Contains(prompt, "Message:") {
		t.Errorf("prompt names the message or lacks the description:\n%s", prompt)
	}
}

// TestAskMessageFollowUpQuotesTheRelay: the follow-up of a do an ask
// sent for the owner quotes its text as the ask's relay, naming its
// agent, never as the owner's own words; the owner is still the task's
// owner.
func TestAskMessageFollowUpQuotesTheRelay(t *testing.T) {
	cfg := fixture(t)
	rn, _ := prepared(t, cfg, askMessageSent(vikunjaTask(gordonID, "pr open"), "claude-opus"), run.TaskFollowUp)
	prompt := rn.Task.Spec.Prompt
	want := "<request>\n" + transcript.Relayed("claude-opus", messageText) + "\n</request>"
	if !strings.Contains(prompt, want) || !strings.Contains(prompt, "Owner: eric\nMessage: 42 (sent through Gordon)\n") {
		t.Errorf("prompt lacks %q:\n%s", want, prompt)
	}
	if !strings.Contains(want, "Relayed for the owner by the ask agent claude-opus") {
		t.Errorf("relay %q names no agent", want)
	}
}

// TestMessageFollowUpRefusesACommentOnlyTemplate is a dispatch
// configuration written before Gordon-owned messages: its follow-up
// templates name the comment without asking for the message. A message's
// follow-up has no comment, so its Task is refused, with no run and no
// write, rather than built around an empty comment.
func TestMessageFollowUpRefusesACommentOnlyTemplate(t *testing.T) {
	for _, where := range []string{"prompt", "annotation"} {
		t.Run(where, func(t *testing.T) {
			cfg := fixture(t)
			fam := cfg.Families[run.TaskFollowUp]
			if where == "prompt" {
				fam.Prompt = "Comment: {{.comment}}\n\n{{.Body}}"
			} else {
				fam.Annotations = map[string]string{"vikunja.spe.quebec/comment": "{{.comment}}"}
			}
			cfg.Families[run.TaskFollowUp] = fam
			b := dispatch.Builder{Routing: profile.Defaults(), Config: cfg}
			fd := decided(t, b, messageSent(vikunjaTask(gordonID, "pr open")), run.TaskFollowUp)
			if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeTemplate ||
				len(fd.Runs) != 0 || len(fd.Actions) != 0 {
				t.Fatalf("decision %+v", fd)
			}
		})
	}
}

// TestRefusedBuildLeavesTheTaskNotRunning: the router makes the task
// running for the follow-up it dispatches; once the build refused that
// run nothing started, so the status change goes with it. A decision
// that keeps its run keeps its change.
func TestRefusedBuildLeavesTheTaskNotRunning(t *testing.T) {
	for name, broken := range map[string]bool{"refused": true, "built": false} {
		t.Run(name, func(t *testing.T) {
			cfg := fixture(t)
			if broken {
				fam := cfg.Families[run.TaskFollowUp]
				fam.Prompt = "Comment: {{.comment}}"
				cfg.Families[run.TaskFollowUp] = fam
			}
			s := messageSent(vikunjaTask(gordonID, "pr open"))
			b := dispatch.Builder{Routing: profile.Defaults(), Config: cfg}
			dec := route.Router{Config: b.Routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
			if dec.StatusChange == nil || dec.StatusChange.Status != route.StatusRunning {
				t.Fatalf("routed status change %+v, want running", dec.StatusChange)
			}
			ev, err := event.Parse(s.delivery)
			if err != nil {
				t.Fatal(err)
			}
			dispatch.Preparer{Builder: b}.Prepare(context.Background(), inboxID, ev, s.state, &dec)
			if got := dec.StatusChange != nil; got == broken {
				t.Fatalf("status change %+v after outcome %s", dec.StatusChange, dec.Outcome)
			}
		})
	}
}
