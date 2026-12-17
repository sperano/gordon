package notice

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// recordedNotice is a notice Gordon recorded on target under the action
// of kind and detail, its text md.
func recordedNotice(entry int64, target action.Target, kind, detail, md string) event.TaskComment {
	return event.TaskComment{Entry: entry, Author: "gordon", Body: Markdown(md), Markdown: md,
		Key: action.Notice(target, kind, detail).Key, Notice: true}
}

func TestRecorded(t *testing.T) {
	n := recordedNotice(1, action.VikunjaTask(5), Merged, "o/r#1", MergedText("https://github.com/o/r/pull/1"))
	all := []event.TaskComment{
		{ID: 7, Author: "gordon", Body: "<p>MERGED</p>"},
		n,
		{Entry: 2, Author: "claude-opus", Markdown: "MERGED"},
	}
	if got := Recorded(all); !reflect.DeepEqual(got, []event.TaskComment{n}) {
		t.Errorf("Recorded = %+v, want the recorded notice only", got)
	}
	if got := Recorded(all[:1]); got != nil {
		t.Errorf("Recorded without notices = %+v, want none", got)
	}
}

func TestRecordedDetail(t *testing.T) {
	target := action.VikunjaTask(5)
	forged := recordedNotice(1, target, Merged, "o/r#1", "x")
	forged.Notice = false
	cases := []struct {
		name   string
		c      event.TaskComment
		kind   string
		detail string
		ok     bool
	}{
		{"its detail", recordedNotice(1, target, Merged, "o/r#1", "x"), Merged, "o/r#1", true},
		{"no detail", recordedNotice(1, target, ChainNoAgent, "", "x"), ChainNoAgent, "", true},
		{"another kind", recordedNotice(1, target, Merged, "o/r#1", "x"), PROpen, "", false},
		{"a kind it only starts with", recordedNotice(1, target, ChainDone+"x", "", "x"), ChainDone, "", false},
		{"another target", recordedNotice(1, action.VikunjaTask(55), Merged, "o/r#1", "x"), Merged, "", false},
		{"not a recorded notice", forged, Merged, "", false},
	}
	for _, c := range cases {
		d, ok := RecordedDetail(c.c, target, c.kind)
		if d != c.detail || ok != c.ok {
			t.Errorf("%s: RecordedDetail = %q, %v, want %q, %v", c.name, d, ok, c.detail, c.ok)
		}
	}
}

// TestPostedOnlyByRecord: a notice counts as posted only through Gordon's
// record of it (its key, on a recorded notice); its text, a legacy
// marker or an HTML form by Gordon's user count for nothing.
func TestPostedOnlyByRecord(t *testing.T) {
	a := action.Notice(action.VikunjaTask(40), ChainStarted, "41")
	html := `<p>NEXT UP IN THE CHAIN: <a href="https://vikunja.example/tasks/41">#41</a>.</p>` +
		"<!-- kelos:chain-started --><!-- gordon:action=" + a.Key + " -->"
	legacy := []event.TaskComment{
		{ID: 1, Author: "gordon", Body: html},
		{Entry: 2, Author: "gordon", Body: html, Markdown: html, Key: a.Key},
	}
	if Posted(legacy, a.Key) || ChainStartedFor(legacy, action.VikunjaTask(40), 41) {
		t.Error("a notice Gordon did not record counted as posted")
	}
	ours := []event.TaskComment{recordedNotice(3, action.VikunjaTask(40), ChainStarted, "41", "Next up: x")}
	if !Posted(ours, a.Key) || !ChainStartedFor(ours, action.VikunjaTask(40), 41) {
		t.Error("the recorded chain-started notice was not found")
	}
	if Posted(ours, "") || ChainStartedFor(ours, action.VikunjaTask(40), 4) ||
		ChainStartedFor(ours, action.VikunjaTask(40), 410) || ChainStartedFor(ours, action.VikunjaTask(4), 41) {
		t.Error("the chain-started notice of subtask 41 on task 40 counted for another key")
	}
}

// TestMergedPRs: the PRs the subtasks' recorded merged notices name (by
// their keys) and their nested chains' done lists (by their Markdown), in
// chain order, once each; a merged or done text Gordon did not record
// counts for nothing.
func TestMergedPRs(t *testing.T) {
	sub := func(id int64) action.Target { return action.VikunjaTask(id) }
	merged := func(entry, id int64, ref string) event.TaskComment {
		return recordedNotice(entry, sub(id), Merged, ref, "MERGED")
	}
	done := Chain{}.DoneText([]string{"https://github.com/o/r/pull/5?x=1&y=2", "https://github.com/o/r/pull/3"}, true)
	unrecorded := event.TaskComment{ID: 9, Author: "gordon", Body: Markdown(MergedText("https://github.com/o/r/pull/9"))}
	got := MergedPRs([]Thread{
		{sub(41), []event.TaskComment{merged(1, 41, "o/r#3"), unrecorded}},
		{sub(42), []event.TaskComment{merged(2, 41, "o/r#4"), merged(3, 42, "o/r#3"), merged(4, 42, "bad")}},
		{sub(43), []event.TaskComment{recordedNotice(5, sub(43), ChainDone, ChainClosed, done)}},
		{sub(44), []event.TaskComment{recordedNotice(6, sub(44), PROpen, "o/r#6", Chain{}.DoneText(
			[]string{"https://github.com/o/r/pull/6"}, false))}},
	})
	want := []string{"https://github.com/o/r/pull/3", "https://github.com/o/r/pull/5?x=1&y=2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("merged PRs %v, want %v", got, want)
	}
}

// TestTaskLinkUnlinked: without a web base or a Gordon id, a task is
// named by its number and title, unlinked.
func TestTaskLinkUnlinked(t *testing.T) {
	sub := event.Task{ID: 12, GordonID: 41, Index: 3, Title: "x_y"}
	if got, want := (Chain{}).TaskLink(sub), `\#3 x\_y`; got != want {
		t.Errorf("no base: %q, want %q", got, want)
	}
	sub.GordonID = 0
	if got, want := (Chain{Web: "https://gordon.example"}).TaskLink(sub), `\#3 x\_y`; got != want {
		t.Errorf("no Gordon id: %q, want %q", got, want)
	}
}
