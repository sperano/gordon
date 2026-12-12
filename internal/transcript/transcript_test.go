package transcript

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

const (
	repo      = "sperano/gordon"
	projectID = 147
	taskID    = 2077
	bot       = "gordon-cole-ai[bot]"
	owner     = "sperano"
	vowner    = "eric"
	agentHead = "kelos/vikunja-2077"
)

func config() profile.Config {
	return profile.Config{
		Projects: []profile.Project{{Name: "gordon", VikunjaID: projectID, Repository: repo}},
		Variants: map[string]profile.Variant{"claude-opus": {Runner: "claude-code"}},
		Policy: profile.Policy{
			VikunjaOwner: vowner, GitHubOwner: owner, VikunjaServiceUser: "gordon",
			VikunjaWebURL:      "https://vikunja.example",
			PullRequestAuthors: []string{owner, bot},
			ReviewBots: []profile.Bot{
				{Login: bot, FindingsPattern: `(?m)^\*\*Review verdict: blocking\*\*`,
					SuggestionsPattern: `(?m)^\*\*Review verdict: suggestions\*\*`},
				{Login: "broken[bot]", FindingsPattern: `(`},
				{Login: "cubic[bot]", FindingsPattern: `issues found`},
			},
		},
	}
}

func vikunjaComment(actor string, project int64) event.Event {
	return event.Event{Source: event.SourceVikunja, Kind: event.VikunjaTaskCommentCreated, Actor: actor,
		DeliveryKey: "vikunja/comment/9113", RequestKey: "vikunja/comment/9113",
		Vikunja: &event.Vikunja{Task: event.Task{ID: taskID, ProjectID: project},
			Comment: &event.Comment{ID: 9113, Body: "<p>hello</p>"}}}
}

func TestVikunjaCommentKinds(t *testing.T) {
	cases := map[string]store.TranscriptKind{
		vowner:        store.KindOwnerMessage,
		"gordon":      store.KindNotice,
		"claude-opus": store.KindAgentReply,
		"someone":     store.KindComment,
		"":            store.KindComment,
	}
	for actor, kind := range cases {
		got := Of(config(), vikunjaComment(actor, projectID), route.State{}, route.Decision{})
		want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "vikunja/comment/9113",
			Source: store.SourceVikunja, Kind: kind, Author: actor, Body: "<p>hello</p>",
			Ref: "https://vikunja.example/tasks/2077#comment-9113"}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("actor %q:\n got %+v\nwant %+v", actor, got, want)
		}
	}
}

// TestVikunjaAgentReplyByGordon: a comment Gordon's user posted for an
// agent (its marker first) is the agent's reply, by the agent; the same
// text by anyone else is that author's comment.
func TestVikunjaAgentReplyByGordon(t *testing.T) {
	body := notice.AgentReplyText("claude-opus", "hello")
	for actor, want := range map[string][2]string{
		"gordon":  {string(store.KindAgentReply), "claude-opus"},
		"someone": {string(store.KindComment), "someone"},
	} {
		ev := vikunjaComment(actor, projectID)
		ev.Vikunja.Comment.Body = body
		got := Of(config(), ev, route.State{}, route.Decision{})
		if len(got.Entries) != 1 || string(got.Entries[0].Kind) != want[0] || got.Entries[0].Author != want[1] ||
			got.Entries[0].Body != body {
			t.Errorf("actor %q: %+v, want kind %s by %s", actor, got.Entries, want[0], want[1])
		}
	}
}

func TestVikunjaCommentWithoutWebBaseHasNoRef(t *testing.T) {
	cfg := config()
	cfg.Policy.VikunjaWebURL = ""
	got := Of(cfg, vikunjaComment(vowner, projectID), route.State{}, route.Decision{})
	if len(got.Entries) != 1 || got.Entries[0].Ref != "" {
		t.Fatalf("entries %+v, want one without a ref", got.Entries)
	}
}

func TestVikunjaUnconfiguredProjectAddsNothing(t *testing.T) {
	if got := Of(config(), vikunjaComment(vowner, 999), route.State{}, route.Decision{}); !reflect.DeepEqual(got, store.Transcript{}) {
		t.Fatalf("unconfigured project: %+v, want nothing", got)
	}
}

// TestVikunjaFreshProjectDecides: the fresh task's project decides, so a
// task moved out of the configured projects adds nothing and one moved
// in does.
func TestVikunjaFreshProjectDecides(t *testing.T) {
	out := route.State{Task: &event.Task{ID: taskID, ProjectID: 999}}
	if got := Of(config(), vikunjaComment(vowner, projectID), out, route.Decision{}); len(got.Entries) != 0 {
		t.Fatalf("task moved out: %+v, want nothing", got)
	}
	in := route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}
	if got := Of(config(), vikunjaComment(vowner, 999), in, route.Decision{}); len(got.Entries) != 1 {
		t.Fatalf("task moved in: %+v, want one entry", got)
	}
}

func taskCreated(sent event.Task) event.Event {
	return event.Event{Source: event.SourceVikunja, Kind: event.VikunjaTaskCreated, Actor: vowner,
		DeliveryKey: "vikunja/task.created/2077", RequestKey: "vikunja/task.created/2077",
		Vikunja: &event.Vikunja{Task: sent}}
}

func TestVikunjaTaskCreatedPrefersFreshTask(t *testing.T) {
	sent := event.Task{ID: taskID, ProjectID: projectID, Title: "old", Description: "<p>old</p>"}
	fresh := event.Task{ID: taskID, ProjectID: projectID, Title: "M1.3", Description: "<p>spec</p>", CreatedBy: "creator"}
	got := Of(config(), taskCreated(sent), route.State{Task: &fresh}, route.Decision{})
	want := store.Transcript{Entries: []store.TranscriptEntry{{TaskID: taskID, Key: "vikunja/task.created/2077",
		Source: store.SourceVikunja, Kind: store.KindTaskCreated, Author: "creator", Detail: "M1.3",
		Body: "<p>spec</p>", Ref: "https://vikunja.example/tasks/2077"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	got = Of(config(), taskCreated(sent), route.State{}, route.Decision{})
	if e := got.Entries[0]; e.Author != vowner || e.Detail != "old" || e.Body != "<p>old</p>" {
		t.Fatalf("without a fresh read: %+v, want the delivery's task and doer", e)
	}
	other := event.Task{ID: 1, ProjectID: projectID, Title: "other"}
	if e := Of(config(), taskCreated(sent), route.State{Task: &other}, route.Decision{}).Entries[0]; e.Detail != "old" {
		t.Fatalf("fresh read of another task: %+v, want the delivery's", e)
	}
}

func TestVikunjaTaskUpdatedAddsNothing(t *testing.T) {
	ev := taskCreated(event.Task{ID: taskID, ProjectID: projectID})
	ev.Kind = event.VikunjaTaskUpdated
	if got := Of(config(), ev, route.State{}, route.Decision{}); !reflect.DeepEqual(got, store.Transcript{}) {
		t.Fatalf("task.updated: %+v, want nothing", got)
	}
}

func agentPR() event.PullRequest {
	return event.PullRequest{Repository: repo, Number: 52, Author: owner, HeadRef: agentHead,
		URL: "https://github.com/sperano/gordon/pull/52", State: "open"}
}

func link() []store.PRLink { return []store.PRLink{{Repository: repo, Number: 52, TaskID: taskID}} }

func prEventOf(action string, pr event.PullRequest) event.Event {
	return event.Event{Source: event.SourceGitHub, Kind: event.GitHubPullRequest, Action: action, Actor: owner,
		RequestKey: "github/sperano/gordon/pull/52/" + action + "/sha",
		GitHub:     &event.GitHub{Repository: repo, OnPullRequest: true, PullRequest: pr}}
}

func TestPullRequestEvents(t *testing.T) {
	merged := agentPR()
	merged.Merged = true
	cases := []struct {
		action string
		pr     event.PullRequest
		detail string
	}{
		{"opened", agentPR(), PROpened},
		{"reopened", agentPR(), PRReopened},
		{"closed", merged, PRMerged},
		{"closed", agentPR(), PRClosed},
	}
	for _, c := range cases {
		got := Of(config(), prEventOf(c.action, c.pr), route.State{}, route.Decision{})
		want := store.Transcript{Links: link(), Entries: []store.TranscriptEntry{{TaskID: taskID, Repository: repo,
			Number: 52, Key: "github/sperano/gordon/pull/52/" + c.action + "/sha", Source: store.SourceGitHub,
			Kind: store.KindPREvent, Author: owner, Detail: c.detail, Ref: "https://github.com/sperano/gordon/pull/52"}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s:\n got %+v\nwant %+v", c.action, c.detail, got, want)
		}
	}
}

// TestPullRequestMergedFreshly: a closed delivery that says unmerged of a
// pull request the fresh read finds merged is a merge.
func TestPullRequestMergedFreshly(t *testing.T) {
	fresh := agentPR()
	fresh.Merged = true
	got := Of(config(), prEventOf("closed", agentPR()), route.State{PullRequest: &fresh}, route.Decision{})
	if len(got.Entries) != 1 || got.Entries[0].Detail != PRMerged {
		t.Fatalf("entries %+v, want merged", got.Entries)
	}
}

// TestMergeCommitIsLinked: the link of a pull request the fresh read
// finds merged carries its merge commit; a merge commit that is no full
// SHA and one of an unmerged pull request are left out.
func TestMergeCommitIsLinked(t *testing.T) {
	sha := strings.Repeat("0123456789", 4)
	merged := func(sha string, isMerged bool) *event.PullRequest {
		pr := agentPR()
		pr.Merged, pr.State, pr.MergeSHA = isMerged, "closed", sha
		return &pr
	}
	cases := []struct {
		name  string
		fresh *event.PullRequest
		want  string
	}{
		{"merged", merged(sha, true), sha},
		{"short", merged(sha[:12], true), ""},
		{"uppercase", merged(strings.ToUpper(strings.Repeat("abcdef0123", 4)), true), ""},
		{"unmerged", merged(sha, false), ""},
	}
	for _, c := range cases {
		delivery := agentPR()
		delivery.Merged = true
		got := Of(config(), prEventOf("closed", delivery), route.State{PullRequest: c.fresh}, route.Decision{})
		want := []store.PRLink{{Repository: repo, Number: 52, TaskID: taskID, MergeSHA: c.want}}
		if !reflect.DeepEqual(got.Links, want) {
			t.Errorf("%s: links %+v, want %+v", c.name, got.Links, want)
		}
	}
}

func TestPullRequestOtherActionLinksOnly(t *testing.T) {
	got := Of(config(), prEventOf("synchronize", agentPR()), route.State{}, route.Decision{})
	if want := (store.Transcript{Links: link()}); !reflect.DeepEqual(got, want) {
		t.Fatalf("synchronize: %+v, want only the link", got)
	}
}

func TestNonAgentPullRequestAddsNothing(t *testing.T) {
	handmade := agentPR()
	handmade.HeadRef = "feature"
	stranger := agentPR()
	stranger.Author = "stranger"
	zero := agentPR()
	zero.HeadRef = "kelos/vikunja-0"
	for name, pr := range map[string]event.PullRequest{"other branch": handmade, "other author": stranger,
		"task 0": zero} {
		if got := Of(config(), prEventOf("opened", pr), route.State{}, route.Decision{}); !reflect.DeepEqual(got, store.Transcript{}) {
			t.Errorf("%s: %+v, want nothing", name, got)
		}
	}
}

func TestReconciledDeliveryIsRecorded(t *testing.T) {
	synthetic := prEventOf("closed", agentPR())
	synthetic.GitHub.Synthetic = true
	got := Of(config(), synthetic, route.State{}, route.Decision{})
	want := store.Transcript{Links: link(), Entries: []store.TranscriptEntry{{TaskID: taskID, Repository: repo,
		Number: 52, Key: "github/sperano/gordon/pull/52/closed/sha", Source: store.SourceGitHub,
		Kind: store.KindPREvent, Author: owner, Detail: PRClosed, Ref: "https://github.com/sperano/gordon/pull/52"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestGitHubSkippedDeliveries(t *testing.T) {
	unconfigured := prEventOf("opened", agentPR())
	unconfigured.GitHub.Repository = "sperano/other"
	issue := ghComment(event.GitHubIssueComment, "created", owner, "hi")
	issue.GitHub.OnPullRequest = false
	push := event.Event{Source: event.SourceGitHub, Kind: event.GitHubPush,
		GitHub: &event.GitHub{Repository: repo, Push: &event.Push{Ref: "refs/heads/main"}}}
	for name, ev := range map[string]event.Event{"unconfigured repository": unconfigured,
		"plain issue": issue, "push": push} {
		if got := Of(config(), ev, route.State{}, route.Decision{}); !reflect.DeepEqual(got, store.Transcript{}) {
			t.Errorf("%s: %+v, want nothing", name, got)
		}
	}
	if got := Of(config(), event.Event{}, route.State{}, route.Decision{}); !reflect.DeepEqual(got, store.Transcript{}) {
		t.Errorf("no source: %+v, want nothing", got)
	}
}

// ghComment is a GitHub comment or review on pull request 52; an issue
// comment carries no head branch, the others the agent's.
func ghComment(kind event.Kind, action, actor, body string) event.Event {
	letter := map[event.Kind]byte{event.GitHubIssueComment: event.CommentKindIssue,
		event.GitHubReviewComment: event.CommentKindInline, event.GitHubReview: event.CommentKindReview}[kind]
	pr := event.PullRequest{Repository: repo, Number: 52}
	if kind != event.GitHubIssueComment {
		pr = agentPR()
	}
	return event.Event{Source: event.SourceGitHub, Kind: kind, Action: action, Actor: actor,
		RequestKey: "github/sperano/gordon/x/1",
		GitHub: &event.GitHub{Repository: repo, CommentKind: letter, CommentID: 1, Body: body,
			CommentURL: "https://github.com/c/1", OnPullRequest: true, PullRequest: pr}}
}

func TestIssueCommentFindsItsTaskThroughTheLink(t *testing.T) {
	got := Of(config(), ghComment(event.GitHubIssueComment, "created", owner, "/gordon fix"), route.State{}, route.Decision{})
	want := store.Transcript{Entries: []store.TranscriptEntry{{Repository: repo, Number: 52,
		Key: "github/sperano/gordon/x/1", Source: store.SourceGitHub, Kind: store.KindOwnerMessage, Author: owner,
		Ref: "https://github.com/c/1", Body: "/gordon fix"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	fresh := agentPR()
	got = Of(config(), ghComment(event.GitHubIssueComment, "created", owner, "x"), route.State{PullRequest: &fresh}, route.Decision{})
	if !reflect.DeepEqual(got.Links, link()) || got.Entries[0].TaskID != taskID {
		t.Fatalf("with the fresh pull request: %+v, want its link and task", got)
	}
}

func TestGitHubCommentKindsAndVerdicts(t *testing.T) {
	cases := []struct {
		name          string
		kind          event.Kind
		action, actor string
		body          string
		want          store.TranscriptKind
		verdict       string
	}{
		{"owner comment", event.GitHubIssueComment, "created", owner, "x", store.KindOwnerMessage, ""},
		{"owner review", event.GitHubReview, "submitted", owner, "x", store.KindOwnerMessage, ""},
		{"blocking", event.GitHubReview, "submitted", bot, "**Review verdict: blocking**\n", store.KindReviewVerdict, VerdictBlocking},
		{"suggestions", event.GitHubReview, "submitted", bot, "**Review verdict: suggestions**", store.KindReviewVerdict, VerdictSuggestions},
		{"approve", event.GitHubReview, "submitted", bot, "**Review verdict: approve**", store.KindReviewVerdict, VerdictApprove},
		{"no suggestions pattern", event.GitHubReview, "submitted", "cubic[bot]", "clean", store.KindReviewVerdict, VerdictApprove},
		{"broken pattern", event.GitHubReview, "submitted", "broken[bot]", "x", store.KindReviewVerdict, VerdictUnknown},
		{"bot inline comment", event.GitHubReviewComment, "created", bot, "nit", store.KindAgentReply, ""},
		{"bot comment", event.GitHubIssueComment, "created", bot, "**Review verdict: blocking**", store.KindAgentReply, ""},
		{"stranger review", event.GitHubReview, "submitted", "stranger", "x", store.KindComment, ""},
	}
	for _, c := range cases {
		got := Of(config(), ghComment(c.kind, c.action, c.actor, c.body), route.State{}, route.Decision{})
		if len(got.Entries) != 1 {
			t.Errorf("%s: %+v, want one entry", c.name, got)
			continue
		}
		e := got.Entries[0]
		if e.Kind != c.want || e.Detail != c.verdict || e.Body != c.body || e.Author != c.actor {
			t.Errorf("%s: kind %q detail %q body %q author %q; want %q %q", c.name, e.Kind, e.Detail, e.Body, e.Author,
				c.want, c.verdict)
		}
	}
}

func TestBrokenSuggestionsPatternIsUnknown(t *testing.T) {
	cfg := config()
	cfg.Policy.ReviewBots = []profile.Bot{{Login: bot, FindingsPattern: `blocking`, SuggestionsPattern: `(`}}
	got := Of(cfg, ghComment(event.GitHubReview, "submitted", bot, "fine"), route.State{}, route.Decision{})
	if got.Entries[0].Detail != VerdictUnknown {
		t.Fatalf("detail %q, want %q", got.Entries[0].Detail, VerdictUnknown)
	}
}

func TestGitHubEditsAddNothing(t *testing.T) {
	for _, ev := range []event.Event{
		ghComment(event.GitHubIssueComment, "edited", owner, "x"),
		ghComment(event.GitHubReviewComment, "deleted", owner, "x"),
		ghComment(event.GitHubReview, "dismissed", bot, "x"),
	} {
		if got := Of(config(), ev, route.State{}, route.Decision{}); len(got.Entries) != 0 {
			t.Errorf("%s %s: %+v, want no entry", ev.Kind, ev.Action, got.Entries)
		}
	}
}

// TestInlineCommentRecordsItsReview: an inline review comment records the
// request key of the review it was posted in, so a read names that
// review's reviewer; a review, an issue comment and an inline comment
// without a review record none.
func TestInlineCommentRecordsItsReview(t *testing.T) {
	inline := ghComment(event.GitHubReviewComment, "created", bot, "**Suggestion** main.go:20")
	inline.GitHub.ReviewID = 77
	orphan := ghComment(event.GitHubReviewComment, "created", bot, "nit")
	review := ghComment(event.GitHubReview, "submitted", bot, "**Review verdict: approve** (review/pr-challenger)")
	review.GitHub.ReviewID = 77
	issue := ghComment(event.GitHubIssueComment, "created", bot, "x")
	for name, c := range map[string]struct {
		ev   event.Event
		want string
	}{
		"inline": {inline, "github/sperano/gordon/r/77"}, "inline without review": {orphan, ""},
		"review": {review, ""}, "issue comment": {issue, ""},
	} {
		got := Of(config(), c.ev, route.State{}, route.Decision{})
		if len(got.Entries) != 1 || got.Entries[0].ReviewKey != c.want {
			t.Errorf("%s: %+v, want one entry with review key %q", name, got.Entries, c.want)
		}
	}
}

// TestGordonBranchLinksTheTaskRead: a pull request on a kelos/task-<id>
// branch links the Vikunja task its Gordon id resolved to, once the
// decision read that task (fresh, or as the pull request's linked task);
// unread, or read for another Gordon id, it links nothing (its pull
// request event, which needs the link, records nothing either).
func TestGordonBranchLinksTheTaskRead(t *testing.T) {
	const gordonID = 90
	pr := agentPR()
	pr.HeadRef = run.GordonRef(gordonID).Branch()
	ref := run.GordonRef(gordonID)
	cases := []struct {
		name   string
		st     route.State
		linked bool
	}{
		{"fresh task", route.State{Task: &event.Task{ID: taskID, GordonID: gordonID}}, true},
		{"linked task", route.State{PRTask: &route.PRTask{Ref: ref, ID: taskID}}, true},
		{"unread", route.State{}, false},
		{"another Gordon id", route.State{Task: &event.Task{ID: taskID, GordonID: gordonID + 1}}, false},
		{"linked to another branch", route.State{PRTask: &route.PRTask{Ref: run.VikunjaRef(gordonID), ID: taskID}}, false},
		{"linked without a Vikunja task", route.State{PRTask: &route.PRTask{Ref: ref}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Of(config(), prEventOf("opened", pr), c.st, route.Decision{})
			if !c.linked {
				if !reflect.DeepEqual(got, store.Transcript{}) {
					t.Fatalf("%+v, want nothing: a pull request event belongs to a linked task", got)
				}
				return
			}
			if !reflect.DeepEqual(got.Links, link()) || len(got.Entries) != 1 || got.Entries[0].TaskID != taskID {
				t.Errorf("links %+v entries %+v, want the link and the opened event of task %d", got.Links, got.Entries, taskID)
			}
		})
	}
}
