package dispatch_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// fakeBriefs answers every read with b (or err) and records the tasks
// read.
type fakeBriefs struct {
	b     store.TaskBrief
	err   error
	reads []int64
}

func (f *fakeBriefs) TaskBriefByVikunjaID(_ context.Context, vikunjaID int64) (store.TaskBrief, error) {
	f.reads = append(f.reads, vikunjaID)
	return f.b, f.err
}

// briefSuffix ends the implement prompt of briefConfig.
const briefSuffix = "\ntitle={{.Title}}\nformat={{.description_format}}\ndescription={{.description}}\nbody={{.Body}}"

// briefConfig is the fixture with the implement prompt quoting the
// task's title and description.
func briefConfig(t *testing.T) dispatch.Config {
	t.Helper()
	cfg := fixture(t)
	f := cfg.Families[run.VikunjaImplement]
	f.Prompt += briefSuffix
	cfg.Families[run.VikunjaImplement] = f
	return cfg
}

// briefPrompt is the implement prompt of a task update prepared with the
// brief reader br (none when nil).
func briefPrompt(t *testing.T, br *fakeBriefs) string {
	t.Helper()
	s := taskUpdated(vikunjaTask(gordonID), "claude-opus")
	routing := profile.Defaults()
	dec := route.Router{Config: routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	p := dispatch.Preparer{Builder: dispatch.Builder{Routing: routing, Config: briefConfig(t)},
		Transcripts: &fakeTranscripts{t: sampleTranscript()}}
	if br != nil {
		p.Briefs = br
	}
	p.Prepare(context.Background(), inboxID, ev, s.state, &dec)
	for _, fd := range dec.Families {
		if fd.Family == run.VikunjaImplement && len(fd.Runs) == 1 && fd.Runs[0].Task != nil {
			return fd.Runs[0].Task.Spec.Prompt
		}
	}
	t.Fatalf("no implement run in %+v", dec)
	return ""
}

// promptEnd is the end of a briefConfig prompt quoting title,
// format and description.
func promptEnd(title, format, description string) string {
	return "\ntitle=" + title + "\nformat=" + format + "\ndescription=" + description + "\nbody=" + description
}

// TestPromptQuotesTheRowsDescription: an implementation's prompt quotes
// its task row's title and description, edited in Gordon (Markdown),
// read once, not the fresh Vikunja task's.
func TestPromptQuotesTheRowsDescription(t *testing.T) {
	br := &fakeBriefs{b: store.TaskBrief{Title: "Ship it in Gordon",
		Description: store.TaskDescription{Text: "Make it *so*.", Format: store.FormatMarkdown, Set: true}}}
	prompt := briefPrompt(t, br)
	if want := promptEnd("Ship it in Gordon", "Markdown", "Make it *so*."); !strings.HasSuffix(prompt, want) {
		t.Fatalf("prompt ends %q, want %q", tail(prompt, len(want)), want)
	}
	if !reflect.DeepEqual(br.reads, []int64{taskID}) {
		t.Fatalf("reads %v, want [%d]", br.reads, taskID)
	}
}

// TestPromptQuotesTheRowsHTML: a row's description from Vikunja is named
// HTML.
func TestPromptQuotesTheRowsHTML(t *testing.T) {
	br := &fakeBriefs{b: store.TaskBrief{Title: "Row title",
		Description: store.TaskDescription{Text: "<p>From the row</p>", Format: store.FormatHTML, Set: true}}}
	if want := promptEnd("Row title", "HTML", "<p>From the row</p>"); !strings.HasSuffix(briefPrompt(t, br), want) {
		t.Fatalf("prompt does not end %q", want)
	}
}

// TestPromptFallsBackToTheFreshTask: without a reader, a failed read or
// a row with no description, the prompt quotes the fresh Vikunja task's
// title and HTML description.
func TestPromptFallsBackToTheFreshTask(t *testing.T) {
	want := promptEnd(title, "HTML", desc)
	cases := map[string]*fakeBriefs{
		"no reader":      nil,
		"failed read":    {err: errors.New("db down")},
		"no row":         {err: store.ErrNoTask},
		"no description": {b: store.TaskBrief{Title: "Row title", Description: store.TaskDescription{Format: store.FormatHTML}}},
	}
	for name, br := range cases {
		t.Run(name, func(t *testing.T) {
			if prompt := briefPrompt(t, br); !strings.HasSuffix(prompt, want) {
				t.Fatalf("prompt ends %q, want %q", tail(prompt, len(want)), want)
			}
		})
	}
}

// tail is the last n bytes of s (all of it when shorter).
func tail(s string, n int) string {
	if len(s) < n {
		return s
	}
	return s[len(s)-n:]
}
