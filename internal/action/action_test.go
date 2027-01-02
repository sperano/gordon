package action

import (
	"testing"
	"time"
)

func TestKeysAreStableAndDistinct(t *testing.T) {
	cases := map[string]Action{
		"submit-task:kelos/kelos-agents/grdn-12-vigie-impl-sol": New(SubmitTask, KelosTask("kelos-agents", "grdn-12-vigie-impl-sol"), ""),
		"react:task/comment/9:eyes":                             New(React, Target("task/comment/9"), "eyes"),
		"add-label:github/sperano/vigie/pull/4:kelos:follow-up": New(AddLabel, PullRequest("sperano/vigie", 4), "kelos:follow-up"),
		"react:github/sperano/vigie/l/7:eyes":                   New(React, GitHubComment("sperano/vigie", "l", 7), "eyes"),
		"post-notice:task/12:merged:sperano/vigie#4":            Notice(Task(12), "merged", "sperano/vigie#4"),
		"post-notice:task/comment/9:discuss-start":              Notice(Target("task/comment/9"), "discuss-start", ""),
		"create-push-task:task/project/3:rule":                  New(CreatePushTask, TaskProject(3), "rule"),
	}
	for want, a := range cases {
		if a.Key != want {
			t.Errorf("key %q, want %q", a.Key, want)
		}
	}
	n := Notice(Target("task/comment/9"), "unanswered", "task-done")
	if n.Kind != PostNotice || n.Value != "unanswered" || n.Detail != "task-done" {
		t.Errorf("notice %+v", n)
	}
	if Notice(Target("task/comment/9"), "unanswered", "task-done").Key == Notice(Target("task/comment/9"), "unanswered", "no-agent-label").Key {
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

// TestUnfinishedReview: the completion names the check, the head and the
// run in its key, not the end: each run's end on each head is its own
// intent, and a repeated observation of one is the same.
func TestUnfinishedReview(t *testing.T) {
	const run = "grdn-41-gordon-pr-review-chal-7-0123abcd"
	a := UnfinishedReview("sperano/gordon", 7, "review/pr-challenger", "0123abcd", run, "2026-12-11T10:00:00Z")
	if a.Kind != ReviewCheck || a.Target != PullRequest("sperano/gordon", 7) || a.Value != "review/pr-challenger@0123abcd" ||
		a.Detail != run+"@2026-12-11T10:00:00Z" ||
		a.Key != "complete-review-check:github/sperano/gordon/pull/7:review/pr-challenger@0123abcd:"+run {
		t.Errorf("unfinished review %+v", a)
	}
	if UnfinishedReview("sperano/gordon", 7, "review/pr-challenger", "0123abcd", run, "").Key != a.Key {
		t.Error("the end changed the key")
	}
	other := UnfinishedReview("sperano/gordon", 7, "review/pr-challenger", "89abcdef", run+"-retry1", "")
	if other.Key == a.Key {
		t.Error("another run's completion shares the key")
	}
}

// TestCancelBuild: the key names the build's queue, the build and the
// command, so two cancels of one build are two intents.
func TestCancelBuild(t *testing.T) {
	a := CancelBuild("app", "lab", "b-1", "eric", "web-c1")
	if a.Kind != CancelImageBuild || a.Target != BuildKey("app", "lab") || a.Value != "b-1" || a.Detail != "eric" ||
		a.Key != "cancel-image-build:image-build/app/lab:b-1:web-c1" {
		t.Errorf("cancel build %+v", a)
	}
	if CancelBuild("app", "lab", "b-1", "eric", "web-c2").Key == a.Key {
		t.Error("two commands share a key")
	}
}

// TestBuildTask: the key names the Task, the build and the attempt, so
// each attempt's create and delete are their own intents.
func TestBuildTask(t *testing.T) {
	a := BuildTask(CreateBuildTask, "kelos-agents", "img-app-m1-0123abcd", "m1", 2)
	if a.Kind != CreateBuildTask || a.Target != KelosTask("kelos-agents", "img-app-m1-0123abcd") || a.Value != "m1" ||
		a.Detail != "2" || a.Key != "create-build-task:kelos/kelos-agents/img-app-m1-0123abcd:m1:2" {
		t.Errorf("build task %+v", a)
	}
	if d := BuildTask(DeleteBuildTask, "kelos-agents", "img-app-m1-0123abcd", "m1", 2); d.Key == a.Key ||
		d.Key != "delete-build-task:kelos/kelos-agents/img-app-m1-0123abcd:m1:2" {
		t.Errorf("delete key %q", d.Key)
	}
	if BuildTask(CreateBuildTask, "kelos-agents", "img-app-m1-0123abcd", "m1", 3).Key == a.Key {
		t.Error("two attempts share a key")
	}
}

// TestSpeculationKeysBothHeads: a speculative resolution's action names
// the head and the sibling's head, each kind and each pair of heads its
// own key.
func TestSpeculationKeysBothHeads(t *testing.T) {
	a := Speculation(SiblingReplay, "sperano/vigie", 4, "abc", 9, "def")
	if a.Key != "sibling-replay:github/sperano/vigie/pull/4:abc:9@def" || a.Value != "abc" || a.Detail != "9@def" {
		t.Errorf("action %+v", a)
	}
	if Speculation(SiblingDiscard, "sperano/vigie", 4, "abc", 9, "def").Key == a.Key ||
		Speculation(SiblingReplay, "sperano/vigie", 4, "abc", 9, "fed").Key == a.Key {
		t.Error("two speculations share a key")
	}
}

func TestNotificationTargetRoundTrips(t *testing.T) {
	a := WebPushNotification(42)
	if a.Key != "web-push:gordon/notification/42" || a.Kind != WebPush || a.Target != "gordon/notification/42" {
		t.Fatalf("WebPushNotification(42) = %+v", a)
	}
	if id, ok := NotificationID(a.Target); !ok || id != 42 {
		t.Fatalf("NotificationID = %d, %v; want 42", id, ok)
	}
	for _, bad := range []Target{"gordon/notification/0", "gordon/notification/-1", "gordon/notification/x",
		"gordon/notification/042", "gordon/notification/", "task/42"} {
		if id, ok := NotificationID(bad); ok {
			t.Errorf("NotificationID(%q) = %d, want refused", bad, id)
		}
	}
}

// TestBuilderKeysAreLiteral pins each builder's whole action, key
// included, to a literal: an idempotency key that drifts makes a pending
// action's retry a second write.
func TestBuilderKeysAreLiteral(t *testing.T) {
	first := New(SubmitTask, KelosTask("kelos-agents", "grdn-12-vigie-impl"), "")
	cases := []struct {
		name string
		got  Action
		want Action
	}{
		{"KelosSession", New(SubmitTask, KelosSession("kelos-agents", "grdn-12-vigie-ask"), ""), Action{
			Key: "submit-task:kelos-session/kelos-agents/grdn-12-vigie-ask", Kind: SubmitTask,
			Target: "kelos-session/kelos-agents/grdn-12-vigie-ask",
		}},
		{"WaitFor", Notice(Task(12), "start", "grdn-12-vigie-impl").WaitFor(first), Action{
			Key: "post-notice:task/12:start:grdn-12-vigie-impl", Kind: PostNotice, Target: "task/12",
			Value: "start", Detail: "grdn-12-vigie-impl", After: "submit-task:kelos/kelos-agents/grdn-12-vigie-impl",
		}},
		{"PushTask", PushTask(3, "deploy", "0123abcd"), Action{
			Key: "create-push-task:task/project/3:deploy:0123abcd", Kind: CreatePushTask,
			Target: "task/project/3", Value: "deploy", Detail: "0123abcd",
		}},
		{"QueueBuild", QueueBuild("app", "lab", "b-1", "push:0123abcd"), Action{
			Key: "queue-image-build:image-build/app/lab:b-1", Kind: QueueImageBuild,
			Target: "image-build/app/lab", Value: "b-1", Detail: "push:0123abcd",
		}},
		{"MajorTask", MajorTask(3, "sperano/vigie", 41, "go-1.26"), Action{
			Key: "create-major-task:task/project/3:sperano/vigie:41:go-1.26", Kind: CreateMajorTask,
			Target: "task/project/3", Value: "sperano/vigie", Detail: "41:go-1.26",
		}},
		{"Trial", Trial("sperano/vigie", 4, "abc", 9, "def"), Action{
			Key: "trial-merge:github/sperano/vigie/pull/4:abc:9@def", Kind: TrialMerge,
			Target: "github/sperano/vigie/pull/4", Value: "abc", Detail: "9@def",
		}},
		{"BranchUpdate", BranchUpdate("sperano/vigie", 4, "abc", 9), Action{
			Key: "update-branch:github/sperano/vigie/pull/4:abc:9", Kind: UpdateBranch,
			Target: "github/sperano/vigie/pull/4", Value: "abc", Detail: "9",
		}},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %+v, want %+v", c.name, c.got, c.want)
		}
	}
}

// TestBuilderKeysSeparateIntents: each part a builder's comment says its
// key carries changes the key.
func TestBuilderKeysSeparateIntents(t *testing.T) {
	pairs := []struct {
		name string
		a, b Action
	}{
		{"PushTask commit", PushTask(3, "deploy", "0123abcd"), PushTask(3, "deploy", "89abcdef")},
		{"QueueBuild request", QueueBuild("app", "lab", "b-1", "d"), QueueBuild("app", "lab", "b-2", "d")},
		{"MajorTask pull request", MajorTask(3, "sperano/vigie", 41, "k"), MajorTask(3, "sperano/vigie", 42, "k")},
		{"MajorTask update", MajorTask(3, "sperano/vigie", 41, "k1"), MajorTask(3, "sperano/vigie", 41, "k2")},
		{"Trial head", Trial("sperano/vigie", 4, "abc", 9, "def"), Trial("sperano/vigie", 4, "abd", 9, "def")},
		{"Trial sibling head", Trial("sperano/vigie", 4, "abc", 9, "def"), Trial("sperano/vigie", 4, "abc", 9, "deg")},
		{"BranchUpdate sibling", BranchUpdate("sperano/vigie", 4, "abc", 9), BranchUpdate("sperano/vigie", 4, "abc", 10)},
		{"KelosSession vs KelosTask",
			New(SubmitTask, KelosSession("ns", "n"), ""), New(SubmitTask, KelosTask("ns", "n"), "")},
	}
	for _, p := range pairs {
		if p.a.Key == p.b.Key {
			t.Errorf("%s: both keyed %q", p.name, p.a.Key)
		}
	}
	if QueueBuild("app", "lab", "b-1", "d1").Key != QueueBuild("app", "lab", "b-1", "d2").Key {
		t.Error("QueueBuild's detail changed its key")
	}
}
