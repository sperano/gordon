package dispatch_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

func prepareWith(t *testing.T, cfg dispatch.Config, s sample) route.Decision {
	t.Helper()
	routing := profile.Defaults()
	dec := route.Router{Config: routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	dispatch.Preparer{Builder: dispatch.Builder{Routing: routing, Config: cfg}}.
		Prepare(context.Background(), inboxID, ev, s.state, &dec)
	return dec
}

// withCommentsPrompt is cfg quoting the task comments, as a deployed
// configuration that still uses Context.comments does.
func withCommentsPrompt(cfg dispatch.Config) dispatch.Config {
	f := cfg.Families[run.TaskImplement]
	f.Prompt = "<vikunja-comments>\n{{.Context.comments}}\n</vikunja-comments>"
	cfg.Families[run.TaskImplement] = f
	return cfg
}

// TestCommentsSettingsIgnored: Gordon reads no comments any more, so the
// removed comments settings leave Context.comments empty, whatever they say.
func TestCommentsSettingsIgnored(t *testing.T) {
	const empty = "<vikunja-comments>\n\n</vikunja-comments>"
	cases := map[string]func(*dispatch.Config){
		"defaults":     func(*dispatch.Config) {},
		"comments on":  func(c *dispatch.Config) { c.Comments = true },
		"comments off": func(c *dispatch.Config) { c.Comments = false },
		"explicit cap": func(c *dispatch.Config) { c.Comments = true; c.CommentsMaxBytes = 10 },
		"negative cap": func(c *dispatch.Config) { c.Comments = true; c.CommentsMaxBytes = -1 },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := withCommentsPrompt(fixture(t))
			edit(&cfg)
			dec := prepareWith(t, cfg, taskUpdated(vikunjaTask(gordonID), "claude-opus"))
			if got := dec.Families[0].Runs[0].Task.Spec.Prompt; got != empty {
				t.Fatalf("prompt %q, want %q", got, empty)
			}
		})
	}
}

// TestGordonOnlyIsAlwaysTrue: every task is Gordon's alone, an imported
// one included, so the template's gordon_only is true for a task whose
// key is a Vikunja id.
func TestGordonOnlyIsAlwaysTrue(t *testing.T) {
	cfg := fixture(t)
	f := cfg.Families[run.TaskImplement]
	f.Prompt = "gordon_only={{.gordon_only}} task={{.task}}"
	cfg.Families[run.TaskImplement] = f
	dec := prepareWith(t, cfg, taskUpdated(vikunjaTask(gordonID), "claude-opus"))
	want := "gordon_only=true task=" + strconv.FormatInt(taskID, 10)
	if got := dec.Families[0].Runs[0].Task.Spec.Prompt; got != want {
		t.Fatalf("prompt %q, want %q", got, want)
	}
}

func TestNoTranscriptReadForGitHubRuns(t *testing.T) {
	tr := &fakeTranscripts{t: sampleTranscript()}
	dec := prepareTranscript(t, fixture(t), tr, prOpened())
	if len(tr.reads) != 0 || dec.Families[0].Runs[0].Task == nil {
		t.Fatalf("%d transcript reads for a review, Task %v", len(tr.reads), dec.Families[0].Runs[0].Task)
	}
}

// prepareTranscript routes and prepares s with the transcript reader tr
// (none when nil).
func prepareTranscript(t *testing.T, cfg dispatch.Config, tr *fakeTranscripts, s sample) route.Decision {
	t.Helper()
	routing := profile.Defaults()
	dec := route.Router{Config: routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	p := dispatch.Preparer{Builder: dispatch.Builder{Routing: routing, Config: cfg}}
	if tr != nil {
		p.Transcripts = tr
	}
	p.Prepare(context.Background(), inboxID, ev, s.state, &dec)
	return dec
}

// transcriptBlock is the prompt's transcript block quoting text.
func transcriptBlock(text string) string { return "<transcript>\n" + text + "\n</transcript>" }

// sampleRendered is sampleTranscript as the prompt quotes it.
const sampleRendered = `[2026-12-01 09:00 UTC] eric created the task "Ship the thing" <https://vikunja.example/tasks/1624>

[2026-12-01 09:05 UTC] eric (owner) <https://vikunja.example/tasks/1624#comment-1>:
<p>earlier</p>

[2026-12-01 09:06 UTC] run grdn-2051-gordon-impl-opus (claude-opus) queued`

// TestTranscriptReadLeavesOutTheDecidedDelivery: a follow-up's prompt
// quotes its task's transcript, read once, without the entry the
// delivery itself may have recorded on an earlier attempt.
func TestTranscriptReadLeavesOutTheDecidedDelivery(t *testing.T) {
	s := messageSent(vikunjaTask(gordonID, "pr open"))
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	if ev.DeliveryKey == "" || ev.RequestKey == "" {
		t.Fatalf("sample keys %q, %q: want both", ev.DeliveryKey, ev.RequestKey)
	}
	tr := &fakeTranscripts{t: sampleTranscript()}
	dec := prepareTranscript(t, fixture(t), tr, s)
	want := []transcriptRead{{taskID, []string{ev.DeliveryKey, ev.RequestKey}, dispatch.TranscriptEntryLimit}}
	if !reflect.DeepEqual(tr.reads, want) {
		t.Fatalf("reads %+v, want %+v", tr.reads, want)
	}
	prompt := dec.Families[0].Runs[0].Task.Spec.Prompt
	if !strings.Contains(prompt, transcriptBlock(sampleRendered)) {
		t.Fatalf("prompt lacks the transcript:\n%s", prompt)
	}
}

// doStartRendered is the sample do's entry as the implementation run it
// started quotes it, after sampleRendered: the owner's message, its ref
// the message's.
const doStartRendered = "[2026-12-01 09:07 UTC] eric (owner) <message/42>:\n" + messageText

// TestTranscriptReadAddsTheMessageOfADoStart: the implementation run a
// do started (a do on a task not started) quotes the description, so its
// prompt's transcript ends with the do's message, as its entry is
// recorded: the entry is not recorded yet when the run is prepared, so
// the Preparer renders it from the delivery, after a read that leaves
// the delivery's own keys out (an earlier attempt may have recorded
// them). A do an ask sent for the owner is quoted as the ask's relay.
// A do's follow-up and a start's implementation run add nothing.
func TestTranscriptReadAddsTheMessageOfADoStart(t *testing.T) {
	cases := []struct {
		name   string
		s      sample
		family run.Family
		// added is the entry rendered after sampleRendered, "" for none.
		added string
	}{
		{"do on a task not started", messageSent(vikunjaTask(gordonID)), run.TaskCommand, doStartRendered},
		{"ask's do on a task not started", askMessageSent(vikunjaTask(gordonID), "claude-opus"), run.TaskCommand,
			"[2026-12-01 09:07 UTC] claude-opus (ask, relaying the owner's instruction in its own words) " +
				"<ask-for-owner/message/42>:\n" + messageText},
		{"do on a started task", messageSent(vikunjaTask(gordonID, "pr open")), run.TaskFollowUp, ""},
		{"start", taskUpdated(vikunjaTask(gordonID), "claude-opus"), run.TaskImplement, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev, err := event.Parse(c.s.delivery)
			if err != nil {
				t.Fatal(err)
			}
			if ev.DeliveryKey == "" || ev.RequestKey == "" {
				t.Fatalf("sample keys %q, %q: want both", ev.DeliveryKey, ev.RequestKey)
			}
			// The read lacks the do's entry, as on a first attempt.
			tr := &fakeTranscripts{t: sampleTranscript()}
			dec := prepareTranscript(t, fixture(t), tr, c.s)
			fd := familyOf(t, dec, c.family)
			if fd.Outcome != route.Dispatch || len(fd.Runs) != 1 || fd.Runs[0].Task == nil {
				t.Fatalf("%s %s %+v, want one run built", fd.Outcome, fd.Reason, fd.Runs)
			}
			want := []transcriptRead{{taskID, []string{ev.DeliveryKey, ev.RequestKey}, dispatch.TranscriptEntryLimit}}
			if !reflect.DeepEqual(tr.reads, want) {
				t.Fatalf("reads %+v, want %+v", tr.reads, want)
			}
			rendered := sampleRendered
			if c.added != "" {
				rendered += "\n\n" + c.added
			}
			if !strings.Contains(fd.Runs[0].Task.Spec.Prompt, transcriptBlock(rendered)) {
				t.Fatalf("prompt lacks the transcript %q:\n%s", rendered, fd.Runs[0].Task.Spec.Prompt)
			}
		})
	}
}

func TestTranscriptUnreadableSaysSo(t *testing.T) {
	cases := map[string]*fakeTranscripts{
		"read failed": {err: errors.New("store down")},
		"no reader":   nil,
	}
	for name, tr := range cases {
		t.Run(name, func(t *testing.T) {
			dec := prepareTranscript(t, fixture(t), tr, taskUpdated(vikunjaTask(gordonID), "claude-opus"))
			prompt := dec.Families[0].Runs[0].Task.Spec.Prompt
			if !strings.Contains(prompt, transcriptBlock(transcript.NoteUnavailable)) {
				t.Fatalf("prompt lacks the unavailable note:\n%s", prompt)
			}
		})
	}
}

// TestTranscriptCapKeepsTheNewestEntries: the configured cap, or the
// default without one, bounds the quoted transcript.
func TestTranscriptCapKeepsTheNewestEntries(t *testing.T) {
	newest := sampleTranscript().Entries[1:]
	tail := transcript.Entry(newest[0]) + "\n\n" + transcript.Entry(newest[1])
	big := sampleTranscript()
	big.Entries[0].Detail = strings.Repeat("x", dispatch.DefaultTranscriptMaxBytes)
	cases := map[string]struct {
		cap  int
		t    store.RecentTranscript
		want string
	}{
		"configured cap": {len(tail), sampleTranscript(), transcript.NoteEarlier + "\n\n" + tail},
		"default cap":    {0, big, transcript.NoteEarlier + "\n\n" + tail},
		"under the cap":  {len(sampleRendered), sampleTranscript(), sampleRendered},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := fixture(t)
			cfg.TranscriptMaxBytes = tc.cap
			dec := prepareTranscript(t, cfg, &fakeTranscripts{t: tc.t}, taskUpdated(vikunjaTask(gordonID), "claude-opus"))
			prompt := dec.Families[0].Runs[0].Task.Spec.Prompt
			if !strings.Contains(prompt, transcriptBlock(tc.want)) {
				t.Fatalf("prompt lacks %q:\n%s", tc.want, prompt)
			}
		})
	}
}

// unbuildable is a dispatch config edit and the reject it makes.
type unbuildable struct {
	edit   func(*dispatch.Config)
	sample sample
	reason string
}

// withReviewPod edits the pr-review family's pod pieces.
func withReviewPod(edit func(*dispatch.Pod), reason string) unbuildable {
	return unbuildable{func(c *dispatch.Config) {
		f := c.Families[run.PRReview]
		edit(&f.Pod)
		c.Families[run.PRReview] = f
	}, prOpened(), reason}
}

// TestUnbuildableTaskRejectsTheFamily: a Task the configuration cannot
// build (or admission would refuse) is an explicit reject naming why,
// with no run and no write left.
func TestUnbuildableTaskRejectsTheFamily(t *testing.T) {
	cases := map[string]unbuildable{
		"no template": {func(c *dispatch.Config) { delete(c.Families, run.TaskFollowUp) },
			messageSent(vikunjaTask(gordonID, "pr open")), "task-spec-no-task-template"},
		"missing variable": {func(c *dispatch.Config) {
			f := c.Families[run.TaskImplement]
			f.Prompt = "Task {{.task}} for {{.nobody}}"
			c.Families[run.TaskImplement] = f
		}, taskUpdated(vikunjaTask(gordonID), "claude-opus"), "task-spec-task-template-invalid"},
		"bad template": {func(c *dispatch.Config) {
			f := c.Families[run.TaskImplement]
			f.Labels = map[string]string{"x": "{{.task"}
			c.Families[run.TaskImplement] = f
		}, taskUpdated(vikunjaTask(gordonID), "claude-opus"), "task-spec-task-template-invalid"},
		"secret not granted": {func(c *dispatch.Config) {
			p := c.Profiles["puckdb"]
			p.Secrets = []string{"github-token", "kelos-dispatch-image-build", "kelos-github-readonly"}
			c.Profiles["puckdb"] = p
		}, taskUpdated(vikunjaTask(puckdbID), "claude-opus"), "task-spec-secret-not-granted"},
		"variant identity not granted": {func(c *dispatch.Config) {
			c.CommonSecrets = []string{"claude-oauth"}
		}, prComment(), "task-spec-secret-not-granted"},
		"pod template invalid": {func(c *dispatch.Config) {
			f := c.Families[run.PRReview]
			f.Pod.Env = append(f.Pod.Env, json.RawMessage(`{"name":"X","value":"{{.nope}}"}`))
			c.Families[run.PRReview] = f
		}, prOpened(), "task-spec-task-template-invalid"},
		"pod value not JSON": {func(c *dispatch.Config) {
			f := c.Families[run.PRReview]
			f.Pod.Env = append(f.Pod.Env, json.RawMessage(`{"name":"X","value":"{{.task}}`))
			c.Families[run.PRReview] = f
		}, prOpened(), "task-spec-pod-invalid"},
		"variant not configured": {func(c *dispatch.Config) { delete(c.Variants, "claude-opus") },
			taskUpdated(vikunjaTask(gordonID), "claude-opus"), "task-spec-unknown-variant"},
		"profile not configured": {func(c *dispatch.Config) { delete(c.Profiles, "review") },
			prOpened(), "task-spec-unknown-profile"},
		"secret volume not granted": withReviewPod(func(p *dispatch.Pod) {
			p.Volumes = append(p.Volumes, json.RawMessage(`{"name":"v","secret":{"secretName":"vault-root"}}`))
		}, "task-spec-secret-not-granted"),
		"projected secret not granted": withReviewPod(func(p *dispatch.Pod) {
			p.Volumes = append(p.Volumes, json.RawMessage(`{"name":"v","projected":{"sources":[{"secret":{"name":"vault-root"}}]}}`))
		}, "task-spec-secret-not-granted"),
		"csi secret not granted": withReviewPod(func(p *dispatch.Pod) {
			p.Volumes = append(p.Volumes, json.RawMessage(`{"name":"v","csi":{"driver":"d","nodePublishSecretRef":{"name":"vault-root"}}}`))
		}, "task-spec-secret-not-granted"),
		"init envFrom not granted": withReviewPod(func(p *dispatch.Pod) {
			p.ExtraInitContainers = append(p.ExtraInitContainers, json.RawMessage(`{"name":"i","envFrom":[{"secretRef":{"name":"vault-root"}}]}`))
		}, "task-spec-secret-not-granted"),
		"env entry not an object": withReviewPod(func(p *dispatch.Pod) {
			p.Env = append(p.Env, json.RawMessage(`"FOO=bar"`))
		}, "task-spec-pod-invalid"),
		"volume not an object": withReviewPod(func(p *dispatch.Pod) {
			p.Volumes = append(p.Volumes, json.RawMessage(`"vault-root"`))
		}, "task-spec-pod-invalid"),
		"init container not an object": withReviewPod(func(p *dispatch.Pod) {
			p.ExtraInitContainers = append(p.ExtraInitContainers, json.RawMessage(`"busybox"`))
		}, "task-spec-pod-invalid"),
		"in-tree volume secret not granted": withReviewPod(func(p *dispatch.Pod) {
			p.Volumes = append(p.Volumes, json.RawMessage(`{"name":"v","rbd":{"image":"i","secretRef":{"name":"vault-root"}}}`))
		}, "task-spec-secret-not-granted"),
		"cephfs secret not granted":     inTreeVolume(`cephfs`, `{"monitors":["m"],"secretRef":{"name":"vault-root"}}`),
		"iscsi secret not granted":      inTreeVolume(`iscsi`, `{"targetPortal":"t","iqn":"q","lun":0,"secretRef":{"name":"vault-root"}}`),
		"cinder secret not granted":     inTreeVolume(`cinder`, `{"volumeID":"v","secretRef":{"name":"vault-root"}}`),
		"flexVolume secret not granted": inTreeVolume(`flexVolume`, `{"driver":"d","secretRef":{"name":"vault-root"}}`),
		"scaleIO secret not granted":    inTreeVolume(`scaleIO`, `{"gateway":"g","system":"s","secretRef":{"name":"vault-root"}}`),
		"storageos secret not granted":  inTreeVolume(`storageos`, `{"volumeName":"v","secretRef":{"name":"vault-root"}}`),
		"null env": withReviewPod(func(p *dispatch.Pod) {
			p.Env = append(p.Env, json.RawMessage(`null`))
		}, "task-spec-pod-invalid"),
		"null volume": withReviewPod(func(p *dispatch.Pod) {
			p.Volumes = append(p.Volumes, json.RawMessage(`null`))
		}, "task-spec-pod-invalid"),
		"null init container": withReviewPod(func(p *dispatch.Pod) {
			p.ExtraInitContainers = append(p.ExtraInitContainers, json.RawMessage(`null`))
		}, "task-spec-pod-invalid"),
		"azure file secret not granted": withReviewPod(func(p *dispatch.Pod) {
			p.Volumes = append(p.Volumes, json.RawMessage(`{"name":"v","azureFile":{"shareName":"s","secretName":"vault-root"}}`))
		}, "task-spec-secret-not-granted"),
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := fixture(t)
			tc.edit(&cfg)
			dec := prepareWith(t, cfg, tc.sample)
			fd := dec.Families[0]
			if fd.Outcome != route.Reject || fd.Reason != tc.reason || len(fd.Runs) != 0 || len(fd.Actions) != 0 ||
				dec.Outcome != route.Reject {
				t.Fatalf("family %s %s runs %d actions %d, overall %s; want reject %s with nothing left",
					fd.Outcome, fd.Reason, len(fd.Runs), len(fd.Actions), dec.Outcome, tc.reason)
			}
		})
	}
}

// inTreeVolume adds to the review pod an in-tree volume of that type
// whose source is src.
func inTreeVolume(kind, src string) unbuildable {
	return withReviewPod(func(p *dispatch.Pod) {
		p.Volumes = append(p.Volumes, json.RawMessage(`{"name":"v","`+kind+`":`+src+`}`))
	}, "task-spec-secret-not-granted")
}

func TestBuildRefusals(t *testing.T) {
	b := dispatch.Builder{Routing: profile.Defaults(), Config: fixture(t)}
	rn, _ := prepared(t, b.Config, taskUpdated(vikunjaTask(gordonID), "claude-opus"), run.TaskImplement)
	rn.Identity.Project = "nowhere"
	_, err := b.Build(dispatch.Input{Run: rn})
	var e *dispatch.Error
	if !errors.As(err, &e) || e.Code != dispatch.CodeUnknownProject {
		t.Fatalf("Build = %v, want %s", err, dispatch.CodeUnknownProject)
	}
}

func TestPodTemplatesRendered(t *testing.T) {
	cfg := fixture(t)
	f := cfg.Families[run.TaskImplement]
	// A literal kept byte for byte, a template rendered inside a nested value.
	f.Pod.Env = []json.RawMessage{json.RawMessage(`{"name": "LITERAL",  "value": "x"}`),
		json.RawMessage(`{"name":"NESTED","valueFrom":{"secretKeyRef":{"name":"vikunja-agent-{{.variant}}","key":"{{.task}}"}}}`)}
	cfg.Families[run.TaskImplement] = f
	rn, _ := prepared(t, cfg, taskUpdated(vikunjaTask(gordonID), "claude-opus"), run.TaskImplement)
	env := rn.Task.Spec.Worker.PodOverrides.Env
	if string(env[0]) != `{"name": "LITERAL",  "value": "x"}` ||
		string(env[1]) != `{"name":"NESTED","valueFrom":{"secretKeyRef":{"key":"1624","name":"vikunja-agent-claude-opus"}}}` {
		t.Fatalf("env %s / %s", env[0], env[1])
	}
}

// checkRequestIDs checks a PR follow-up Task names its request as the
// legacy Task does: a review by its review annotation, a comment by its
// comment annotation.
func checkRequestIDs(t *testing.T, rn route.Run) {
	t.Helper()
	if rn.Identity.Family != run.PRFollowUp {
		return
	}
	id := strconv.FormatInt(rn.Identity.CommentID, 10)
	want := map[string]string{"vikunja.spe.quebec/comment": id, "vikunja.spe.quebec/review": ""}
	if rn.Identity.CommentKind == string(rune(event.CommentKindReview)) {
		want = map[string]string{"vikunja.spe.quebec/comment": "", "vikunja.spe.quebec/review": id}
	}
	for k, v := range want {
		if got := rn.Task.Metadata.Annotations[k]; got != v {
			t.Errorf("run %s (%s %s): %s = %q, want %q", rn.Name, rn.Identity.CommentKind, id, k, got, v)
		}
	}
}

// TestReplayFixturesBuild prepares every replay fixture's decision: each
// dispatched run gets a Task named as the run, and the recorded decision
// is exactly the fixture's (the Task is not part of it).
func TestReplayFixturesBuild(t *testing.T) {
	fixtures, err := replay.Load("../replay/testdata")
	if err != nil {
		t.Fatal(err)
	}
	cfg, built := fixture(t), 0
	for _, f := range fixtures {
		t.Run(f.Name, func(t *testing.T) {
			dec, err := f.Run()
			if err != nil {
				t.Fatal(err)
			}
			d, err := f.Build()
			if err != nil {
				t.Fatal(err)
			}
			ev, err := event.Parse(d)
			if err != nil {
				return // refused before routing: nothing to build
			}
			r := f.Router()
			dispatch.Preparer{Builder: dispatch.Builder{Routing: r.Config, Config: cfg}}.
				Prepare(context.Background(), inboxID, ev, f.State, &dec)
			got, _ := json.Marshal(dec)
			want, _ := json.Marshal(f.Expect)
			if string(got) != string(want) {
				t.Fatalf("prepared decision\n%s\nwant\n%s", got, want)
			}
			for _, fd := range dec.Families {
				for _, rn := range fd.Runs {
					if rn.Task == nil || rn.Task.Metadata.Name != rn.Name {
						t.Fatalf("run %s: Task %v", rn.Name, rn.Task)
					}
					checkRequestIDs(t, rn)
					built++
				}
			}
		})
	}
	if built == 0 {
		t.Fatal("no fixture dispatched a run")
	}
}
