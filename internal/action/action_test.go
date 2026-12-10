package action

import (
	"testing"
	"time"
)

func TestKeysAreStableAndDistinct(t *testing.T) {
	cases := map[string]Action{
		"submit-task:kelos/kelos-agents/vikunja-vigie-gpt-sol-12": New(SubmitTask, KelosTask("kelos-agents", "vikunja-vigie-gpt-sol-12"), ""),
		"react:vikunja/comment/9:eyes":                            New(React, VikunjaComment(9), "eyes"),
		"add-label:github/sperano/vigie/pull/4:kelos:follow-up":   New(AddLabel, PullRequest("sperano/vigie", 4), "kelos:follow-up"),
		"react:github/sperano/vigie/l/7:eyes":                     New(React, GitHubComment("sperano/vigie", "l", 7), "eyes"),
		"post-notice:vikunja/task/12:merged:sperano/vigie#4":      Notice(VikunjaTask(12), "merged", "sperano/vigie#4"),
		"post-notice:vikunja/comment/9:discuss-start":             Notice(VikunjaComment(9), "discuss-start", ""),
	}
	for want, a := range cases {
		if a.Key != want {
			t.Errorf("key %q, want %q", a.Key, want)
		}
	}
	n := Notice(VikunjaComment(9), "unanswered", "task-done")
	if n.Kind != PostNotice || n.Value != "unanswered" || n.Detail != "task-done" {
		t.Errorf("notice %+v", n)
	}
	if Notice(VikunjaComment(9), "unanswered", "task-done").Key == Notice(VikunjaComment(9), "unanswered", "no-agent-label").Key {
		t.Error("two notice reasons share a key")
	}
}

// TestStaleReady: a sweep's mark-ready names the run, as the run's own
// does, and the draft record's time, so it is distinct from the run's own
// and from another draft's of the same run.
func TestStaleReady(t *testing.T) {
	at := time.UnixMicro(1765254211000001)
	a := StaleReady("sperano/gordon", 110, "vik-2297-gordon-followup-110-rev1", at)
	if a.Kind != MarkReady || a.Target != PullRequest("sperano/gordon", 110) || a.Detail != "vik-2297-gordon-followup-110-rev1" ||
		a.Key != "mark-ready:github/sperano/gordon/pull/110:vik-2297-gordon-followup-110-rev1:1765254211000001" {
		t.Errorf("stale ready %+v", a)
	}
	if a.Key == Ready("sperano/gordon", 110, "vik-2297-gordon-followup-110-rev1").Key {
		t.Error("stale ready keyed as the run's own mark-ready")
	}
	if StaleReady("sperano/gordon", 110, "vik-2297-gordon-followup-110-rev1", at.Add(time.Microsecond)).Key == a.Key {
		t.Error("two drafts' stale readies share a key")
	}
}
