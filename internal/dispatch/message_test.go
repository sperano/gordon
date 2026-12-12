package dispatch_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// messageText is the Gordon-owned message of the samples below.
const messageText = "wrap the call, *then* go"

// messageSent is a do command on the sample task: a Gordon-owned message
// whose inbox row, and so whose id, is inboxID.
func messageSent(t event.Task) sample {
	return messageSentAs(event.CommandDo, t)
}

// messageSentAs is messageSent with the message command name: a do or
// a plan.
func messageSentAs(name event.CommandName, t event.Task) sample {
	body, _ := json.Marshal(event.Command{Key: "web-k1", Task: t.ID, Name: name, Text: messageText})
	return sample{event.Delivery{Source: event.SourceCommand, Body: body, InboxID: inboxID}, route.State{Task: &t}, run.TaskKey{}}
}

// TestMessageFollowUpIsBuilt renders the follow-up of a Gordon-owned
// message in each follow-up mode: named after the message, its prompt
// quoting the message where a comment's follow-up quotes the comment.
func TestMessageFollowUpIsBuilt(t *testing.T) {
	cfg := fixture(t)
	cases := []struct {
		name    string
		command event.CommandName
		labels  []string
		family  run.Family
		mode    profile.Mode
	}{
		{"follow-up", event.CommandDo, []string{"pr open"}, run.TaskFollowUp, profile.ModeFollowUp},
		{"answer", event.CommandDo, nil, run.TaskFollowUpAnswer, profile.ModeAnswer},
		{"discuss", event.CommandDo, []string{"discuss"}, run.TaskFollowUpDiscuss, profile.ModeDiscuss},
		// A plan is a discuss answer on a task in do mode with its pull request open.
		{"plan", event.CommandPlan, []string{"pr open"}, run.TaskFollowUpDiscuss, profile.ModeDiscuss},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rn, _ := prepared(t, cfg, messageSentAs(tc.command, vikunjaTask(gordonID, tc.labels...)), tc.family)
			if rn.Name != "grdn-2051-gordon-followup-msg42" || rn.Task == nil || rn.Task.Metadata.Name != rn.Name {
				t.Fatalf("run %q, Task %+v", rn.Name, rn.Task)
			}
			if rn.Identity.MessageID != inboxID || rn.Identity.CommentID != 0 {
				t.Fatalf("identity %+v", rn.Identity)
			}
			if got := rn.Task.Metadata.Labels[dispatch.ModeLabel]; got != string(tc.mode) {
				t.Fatalf("mode label %q", got)
			}
			prompt := rn.Task.Spec.Prompt
			for _, want := range []string{
				"Owner: eric\nMessage: 42 (sent through Gordon, not a Vikunja comment)\n",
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
		})
	}
}

// TestCommentFollowUpHasNoMessage keeps a comment's follow-up as it was:
// the comment named, the message empty.
func TestCommentFollowUpHasNoMessage(t *testing.T) {
	rn, _ := prepared(t, fixture(t), commentCreated(vikunjaTask(gordonID, "pr open")), run.TaskFollowUp)
	prompt := rn.Task.Spec.Prompt
	if !strings.Contains(prompt, "Owner: eric\nComment: 9001\n") || strings.Contains(prompt, "Message:") {
		t.Fatalf("prompt:\n%s", prompt)
	}
	if got := rn.Task.Metadata.Annotations["vikunja.spe.quebec/comment"]; got != "9001" {
		t.Fatalf("comment annotation %q", got)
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
			// The same configuration still builds a comment's follow-up.
			rn, _ := preparedBy(t, b, commentCreated(vikunjaTask(gordonID, "pr open")), run.TaskFollowUp)
			if rn.Task == nil {
				t.Fatal("a comment's follow-up was not built")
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
