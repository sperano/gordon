package route_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const repo = "sperano/vigie"

func ghDelivery(t *testing.T, kind string, body map[string]any) event.Delivery {
	body["repository"] = map[string]any{"full_name": body["_repo"]}
	if body["_repo"] == nil {
		body["repository"] = map[string]any{"full_name": repo}
	}
	delete(body, "_repo")
	return signed(t, event.SourceGitHub, map[string]string{event.GitHubEventHeader: kind, event.GitHubDeliveryHeader: "guid"}, body)
}

func openPR(labels ...string) *event.PullRequest {
	return &event.PullRequest{Repository: repo, Number: 4, State: "open", Author: "sperano",
		HeadRef: "kelos/vikunja-5", HeadSHA: "abc12345", HeadRepo: repo, Labels: labels}
}

// linkedState is the fresh pr with its linked task read: a row naming no
// agent, in a project without settings.
func linkedState(pr *event.PullRequest) route.State {
	return withLinked(route.State{PullRequest: pr})
}

// withLinked is st with its pull request's linked task read: a row naming
// no agent, in a project without settings, its Gordon id gordonIDOf's.
func withLinked(st route.State) route.State {
	ref, _ := route.LinkedTask(*st.PullRequest)
	st.PRTask = &route.PRTask{Ref: ref, ID: ref.ID, GordonID: gordonIDOf(ref)}
	return st
}

// legacyGordonTask is the Gordon id of the row of the Vikunja task 5 a
// kelos/vikunja-5 pull request names.
const legacyGordonTask = 7

// gordonIDOf is the Gordon id of the task ref names in these tests: a
// Gordon ref's own; legacyGordonTask for Vikunja task 5, none for any
// other (no row).
func gordonIDOf(ref run.TaskRef) int64 {
	switch {
	case ref.Gordon:
		return ref.ID
	case ref.ID == 5:
		return legacyGordonTask
	}
	return 0
}

// suggesting is st with its linked task's fix-suggestions flag on.
func suggesting(st route.State) route.State {
	t := *st.PRTask
	t.FixSuggestions = true
	st.PRTask = &t
	return st
}

func issueComment(action, sender, text string, onPR bool) map[string]any {
	issue := map[string]any{"number": 4}
	if onPR {
		issue["pull_request"] = map[string]any{}
	}
	return map[string]any{"action": action, "sender": map[string]any{"login": sender}, "issue": issue,
		"comment": map[string]any{"id": 77, "node_id": "IC_77", "body": text}}
}

func review(sender, text string) map[string]any {
	return map[string]any{"action": "submitted", "sender": map[string]any{"login": sender},
		"review":       map[string]any{"id": 88, "node_id": "PRR_88", "body": text},
		"pull_request": map[string]any{"number": 4, "state": "open", "user": map[string]any{"login": "sperano"}}}
}

func TestPRCommentNonRequests(t *testing.T) {
	r := router()
	st := linkedState(openPR())
	cases := []struct {
		name    string
		kind    string
		body    map[string]any
		outcome route.Outcome
		reason  string
	}{
		{"plain issue", "issue_comment", issueComment("created", "sperano", "/gordon x", false), route.Ignore, route.ReasonNotAPullRequest},
		{"edited", "issue_comment", issueComment("edited", "sperano", "/gordon x", true), route.Ignore, route.ReasonActionNotRouted},
		{"no trigger", "issue_comment", issueComment("created", "sperano", "thanks", true), route.Ignore, route.ReasonNotARequest},
		{"trigger prefix only", "issue_comment", issueComment("created", "sperano", "/gordonx", true), route.Ignore, route.ReasonNotARequest},
		{"bot suggestions without opt-in", "pull_request_review",
			review("gordon-cole-ai[bot]", "**Review verdict: suggestions** (review/pr-challenger)"), route.Ignore, route.ReasonNotARequest},
		{"bot approve", "pull_request_review", review("gordon-cole-ai[bot]", "**Review verdict: approve** (review/pr-challenger)"),
			route.Ignore, route.ReasonNotARequest},
		{"unknown bot", "pull_request_review", review("other[bot]", "**Review verdict: blocking**"), route.Ignore, route.ReasonNotARequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			expect(t, r.Decide(ghDelivery(t, c.kind, c.body), st, replay.Ledger{}), c.outcome, c.reason)
		})
	}
	unknown := issueComment("created", "sperano", "/gordon x", true)
	unknown["_repo"] = "someone/else"
	expect(t, r.Decide(ghDelivery(t, "issue_comment", unknown), st, replay.Ledger{}), route.Ignore, route.ReasonRepositoryNotConfigured)
}

func TestPRCommentGates(t *testing.T) {
	r := router()
	body := func() event.Delivery {
		return ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon\nplease", true))
	}
	expect(t, r.Decide(body(), route.State{}, replay.Ledger{}), route.Retry, route.ReasonStateUnavailable)
	expect(t, r.Decide(body(), linkedState(openPR()), replay.Ledger{Requests: []string{"github/sperano/vigie/c/77"}}),
		route.Duplicate, route.ReasonRequestHandled)
	stranger := openPR()
	stranger.Author = "mallory"
	expectFamily(t, family(t, r.Decide(body(), linkedState(stranger), replay.Ledger{})), run.PRFollowUp,
		route.Reject, route.ReasonAuthorNotAllowed)
	draft := openPR()
	draft.Draft = true
	fd := family(t, r.Decide(body(), linkedState(draft), replay.Ledger{}))
	want := []string{"submit-task:kelos/kelos-agents/grdn-7-vigie-followup-4-cmt77", "react:github/sperano/vigie/c/77:eyes",
		"post-notice:github/sperano/vigie/pull/4:start:grdn-7-vigie-followup-4-cmt77"}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Errorf("draft PR actions %v, want %v", got, want)
	}
}

func TestBotSuggestionsNeedOptIn(t *testing.T) {
	r := router()
	st := suggesting(linkedState(openPR()))
	st.History = &route.PRHistory{}
	suggestions := review("gordon-cole-ai[bot]", "**Review verdict: suggestions** (review/x)")
	fd := family(t, r.Decide(ghDelivery(t, "pull_request_review", suggestions), st, replay.Ledger{}))
	expectFamily(t, fd, run.PRFollowUp, route.Dispatch, "")
	if fd.Runs[0].Name != "grdn-7-vigie-followup-4-rev88" || fd.Runs[0].Profile.Variant != "claude-opus" {
		t.Errorf("run %s variant %s", fd.Runs[0].Name, fd.Runs[0].Profile.Variant)
	}
	st = linkedState(openPR())
	st.History = &route.PRHistory{}
	cubic := r.Decide(ghDelivery(t, "pull_request_review", review("cubic-dev-ai[bot]", "**3 issues found** across 2 files")),
		st, replay.Ledger{})
	expectFamily(t, family(t, cubic), run.PRFollowUp, route.Dispatch, "")
	// The task's flag off: suggestions are no request, even with the
	// retired fix-suggestions label on the pull request.
	off := linkedState(openPR("kelos:fix-suggestions"))
	expect(t, r.Decide(ghDelivery(t, "pull_request_review", suggestions), off, replay.Ledger{}),
		route.Ignore, route.ReasonNotARequest)
	unknown := r.Decide(ghDelivery(t, "pull_request_review", suggestions), route.State{}, replay.Ledger{})
	expect(t, unknown, route.Retry, route.ReasonStateUnavailable)
	// Another task's flag is no answer for this pull request's.
	other := suggesting(route.State{PullRequest: openPR(), PRTask: &route.PRTask{Ref: run.VikunjaRef(9), ID: 9}})
	expect(t, r.Decide(ghDelivery(t, "pull_request_review", suggestions), other, replay.Ledger{}),
		route.Retry, route.ReasonStateUnavailable)
	labelled := review("gordon-cole-ai[bot]", "**Review verdict: suggestions** (review/x)")
	labelled["pull_request"].(map[string]any)["labels"] = []map[string]any{{"name": "kelos:fix-suggestions"}}
	handled := replay.Ledger{Requests: []string{"github/sperano/vigie/r/88"}}
	// The delivery's label opts in to nothing: unread, the review waits
	// for the linked task.
	expect(t, r.Decide(ghDelivery(t, "pull_request_review", labelled), route.State{}, handled), route.Retry,
		route.ReasonStateUnavailable)
	blocking := review("gordon-cole-ai[bot]", "**Review verdict: blocking** (review/x)")
	expect(t, r.Decide(ghDelivery(t, "pull_request_review", blocking), route.State{}, handled), route.Duplicate, route.ReasonRequestHandled)
}

// TestHandPRSuggestionsNeverCount: a pull request with no task has no
// flag, so its bot suggestions start nothing.
func TestHandPRSuggestionsNeverCount(t *testing.T) {
	r := router()
	st := suggesting(linkedState(handPR()))
	d := r.Decide(ghDelivery(t, "pull_request_review", review("gordon-cole-ai[bot]", "**Review verdict: suggestions**")),
		st, replay.Ledger{})
	expect(t, d, route.Ignore, route.ReasonNotARequest)
}

func TestBadBotPatternRejectsInsteadOfPanicking(t *testing.T) {
	r := router()
	r.Config.Policy.ReviewBots = []profile.Bot{{Login: "gordon-cole-ai[bot]", FindingsPattern: "("}}
	d := r.Decide(ghDelivery(t, "pull_request_review", review("gordon-cole-ai[bot]", "**Review verdict: blocking**")),
		linkedState(openPR()), replay.Ledger{})
	expect(t, d, route.Reject, route.ReasonBadBotPattern)
	r.Config.Policy.ReviewBots = []profile.Bot{{Login: "gordon-cole-ai[bot]", FindingsPattern: "^never$", SuggestionsPattern: "("}}
	d = r.Decide(ghDelivery(t, "pull_request_review", review("gordon-cole-ai[bot]", "**Review verdict: suggestions**")),
		suggesting(linkedState(openPR())), replay.Ledger{})
	expect(t, d, route.Reject, route.ReasonBadBotPattern)
}

// TestTaskNameTooLongIsRejected: a pull request with no task names its
// run by the whole workspace, too long here.
func TestTaskNameTooLongIsRejected(t *testing.T) {
	r := router()
	longWorkspace(r)
	pr := openPR()
	pr.HeadRef = "feature"
	d := r.Decide(ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon go", true)),
		linkedState(pr), replay.Ledger{})
	fd := family(t, d)
	expectFamily(t, fd, run.PRFollowUp, route.Reject, route.ReasonNameTooLong)
	if len(fd.Runs) != 0 || len(fd.Actions) != 0 {
		t.Errorf("rejected run keeps runs %v actions %v", fd.Runs, keys(fd.Actions))
	}
}

// TestTaskLedNameShortensTheWorkspace: an agent pull request's run keeps
// its grdn-<task> lead and carries the workspace's code when the workspace is too
// long.
func TestTaskLedNameShortensTheWorkspace(t *testing.T) {
	r := router()
	ws := longWorkspace(r)
	d := r.Decide(ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon go", true)),
		linkedState(openPR()), replay.Ledger{})
	fd := family(t, d)
	expectFamily(t, fd, run.PRFollowUp, route.Dispatch, "")
	const want = "grdn-7-eb61332f-followup-4-cmt77"
	if len(fd.Runs) != 1 || fd.Runs[0].Name != want || fd.Runs[0].Identity.Workspace != ws {
		t.Errorf("runs %+v, want one named %s in workspace %s", fd.Runs, want, ws)
	}
}

// longWorkspace gives the vigie project a workspace no run name fits and
// returns it.
func longWorkspace(r route.Router) string {
	ws := strings.Repeat("w", run.MaxNameLength)
	for i := range r.Config.Projects {
		if r.Config.Projects[i].Name == "vigie" {
			r.Config.Projects[i].Workspace = ws
		}
	}
	return ws
}

func TestPRFollowUpExistingRunReplaysWrites(t *testing.T) {
	r := router()
	const name = "grdn-7-vigie-followup-4-cmt77"
	owner := ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon\nplease", true))
	bot := ghDelivery(t, "pull_request_review", review("cubic-dev-ai[bot]", "**3 issues found**"))
	react := "react:github/sperano/vigie/c/77:eyes"
	drafts := []string{"convert-to-draft:github/sperano/vigie/pull/4"}
	active := replay.Ledger{Runs: []route.RunRecord{{Name: name, Active: true}}}
	finished := replay.Ledger{Runs: []route.RunRecord{{Name: name, Exists: true}}}
	botActive := replay.Ledger{Runs: []route.RunRecord{{Name: "grdn-7-vigie-followup-4-rev88", Active: true}}}
	botFinished := replay.Ledger{Runs: []route.RunRecord{{Name: "grdn-7-vigie-followup-4-rev88", Exists: true}}}
	cases := []struct {
		name    string
		d       event.Delivery
		led     replay.Ledger
		outcome route.Outcome
		reason  string
		actions []string
	}{
		{"owner active", owner, active, route.Act, route.ReasonRunActive, append([]string{react}, drafts...)},
		{"owner finished", owner, finished, route.Act, route.ReasonRunExists, []string{react}},
		{"bot active", bot, botActive, route.Act, route.ReasonRunActive, drafts},
		{"bot finished", bot, botFinished, route.Duplicate, route.ReasonRunExists, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fd := family(t, r.Decide(c.d, linkedState(openPR()), c.led))
			expectFamily(t, fd, run.PRFollowUp, c.outcome, c.reason)
			if len(fd.Runs) != 0 {
				t.Errorf("runs %+v, want none", fd.Runs)
			}
			if got := keys(fd.Actions); !slices.Equal(got, c.actions) {
				t.Errorf("actions %v, want %v", got, c.actions)
			}
		})
	}
}

func TestOwnerReactionTargetsNodeID(t *testing.T) {
	r := router()
	st := linkedState(openPR())
	fd := family(t, r.Decide(ghDelivery(t, "pull_request_review", review("sperano", "/gordon fix it")), st, replay.Ledger{}))
	if i := slices.IndexFunc(fd.Actions, func(a action.Action) bool { return a.Kind == action.React }); i < 0 ||
		fd.Actions[i].Key != "react:github/sperano/vigie/r/88:eyes" || fd.Actions[i].Detail != "PRR_88" {
		t.Errorf("review reaction %+v, want r/88 with node id PRR_88", fd.Actions)
	}
	noNode := issueComment("created", "sperano", "/gordon go", true)
	delete(noNode["comment"].(map[string]any), "node_id")
	fd = family(t, r.Decide(ghDelivery(t, "issue_comment", noNode), st, replay.Ledger{}))
	want := []string{"submit-task:kelos/kelos-agents/grdn-7-vigie-followup-4-cmt77",
		"convert-to-draft:github/sperano/vigie/pull/4",
		"post-notice:github/sperano/vigie/pull/4:start:grdn-7-vigie-followup-4-cmt77"}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Errorf("no node id actions %v, want %v", got, want)
	}
}

func inlineComment(sender, text string, reviewID int64) map[string]any {
	c := map[string]any{"id": 66, "node_id": "PRRC_66", "body": text}
	if reviewID != 0 {
		c["pull_request_review_id"] = reviewID
	}
	return map[string]any{"action": "created", "sender": map[string]any{"login": sender}, "comment": c,
		"pull_request": map[string]any{"number": 4, "state": "open", "user": map[string]any{"login": "sperano"}}}
}

// handPR is a pull request the owner opened by hand: no task branch, no
// variant label.
func handPR(labels ...string) *event.PullRequest {
	pr := openPR(labels...)
	pr.HeadRef = "feature"
	return pr
}

func boolPtr(b bool) *bool { return &b }

// inlineState is the fresh agent PR, its linked task read, and whether
// the review has inline comments.
func inlineState(inline bool) route.State {
	st := linkedState(openPR())
	st.ReviewInline = boolPtr(inline)
	return st
}

// TestImplicitPRRequests: with implicit requests on, an owner comment or
// review without the trigger on an agent pull request is a request; one
// that fails a condition is ignored without a 👀.
func TestImplicitPRRequests(t *testing.T) {
	closed := openPR()
	closed.State = "closed"
	stranger := openPR()
	stranger.Author = "mallory"
	const onTask, onHand = "grdn-7-vigie-followup-4-", "notask-vigie-followup-4-"
	cases := []struct {
		name    string
		r       route.Router
		kind    string
		body    map[string]any
		st      route.State
		outcome route.Outcome
		reason  string
		run     string // the dispatched run's name, "" for none
	}{
		{"comment on a task branch PR", implicitRouter(), "issue_comment", issueComment("created", "sperano", "rename it", true),
			linkedState(openPR()), route.Dispatch, "", onTask + "cmt77"},
		{"comment on a variant-labelled hand PR", implicitRouter(), "issue_comment", issueComment("created", "sperano", "rename it", true),
			linkedState(handPR("kelos:claude-opus")), route.Ignore, route.ReasonNotARequest, ""},
		{"comment on an unlabelled owner PR", implicitRouter(), "issue_comment", issueComment("created", "sperano", "rename it", true),
			linkedState(handPR()), route.Ignore, route.ReasonNotARequest, ""},
		{"comment on a closed PR", implicitRouter(), "issue_comment", issueComment("created", "sperano", "rename it", true),
			linkedState(closed), route.Ignore, route.ReasonNotARequest, ""},
		{"comment on a stranger's PR", implicitRouter(), "issue_comment", issueComment("created", "sperano", "rename it", true),
			linkedState(stranger), route.Ignore, route.ReasonNotARequest, ""},
		{"comment by another user", implicitRouter(), "issue_comment", issueComment("created", "mallory", "rename it", true),
			linkedState(openPR()), route.Ignore, route.ReasonNotARequest, ""},
		{"flag off", router(), "issue_comment", issueComment("created", "sperano", "rename it", true),
			linkedState(openPR()), route.Ignore, route.ReasonNotARequest, ""},
		{"state unavailable", implicitRouter(), "issue_comment", issueComment("created", "sperano", "rename it", true),
			route.State{}, route.Retry, route.ReasonStateUnavailable, ""},
		{"review with a body", implicitRouter(), "pull_request_review", review("sperano", "a few nits"),
			linkedState(openPR()), route.Dispatch, "", onTask + "rev88"},
		{"bodyless review with inline comments", implicitRouter(), "pull_request_review", review("sperano", ""),
			inlineState(true), route.Dispatch, "", onTask + "rev88"},
		{"bodyless approval", implicitRouter(), "pull_request_review", review("sperano", ""),
			inlineState(false), route.Ignore, route.ReasonNotARequest, ""},
		{"bodyless review, inline comments unread", implicitRouter(), "pull_request_review", review("sperano", " \n"),
			linkedState(openPR()), route.Retry, route.ReasonStateUnavailable, ""},
		{"inline comment of a review", implicitRouter(), "pull_request_review_comment", inlineComment("sperano", "here", 88),
			linkedState(openPR()), route.Ignore, route.ReasonNotARequest, ""},
		{"inline comment without a review", implicitRouter(), "pull_request_review_comment", inlineComment("sperano", "here", 0),
			linkedState(openPR()), route.Dispatch, "", onTask + "inl66"},
		{"explicit inline comment of a review", implicitRouter(), "pull_request_review_comment",
			inlineComment("sperano", "/gordon here", 88), linkedState(openPR()), route.Dispatch, "", onTask + "inl66"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.r.Decide(ghDelivery(t, c.kind, c.body), c.st, replay.Ledger{})
			if c.run == "" {
				expect(t, d, c.outcome, c.reason)
				if len(d.Families) != 0 {
					t.Errorf("families %+v, want none: no 👀", d.Families)
				}
				return
			}
			fd := family(t, d)
			expectFamily(t, fd, run.PRFollowUp, c.outcome, c.reason)
			if len(fd.Runs) != 1 || fd.Runs[0].Name != c.run {
				t.Fatalf("runs %+v, want %s", fd.Runs, c.run)
			}
			if i := slices.IndexFunc(fd.Actions, func(a action.Action) bool { return a.Kind == action.React }); i < 0 {
				t.Errorf("actions %v, want the 👀", keys(fd.Actions))
			}
		})
	}
}

// TestImplicitPRRequestHandledOnce: a handled implicit request is a
// duplicate before its state is read (the worker skips the read).
func TestImplicitPRRequestHandledOnce(t *testing.T) {
	d := implicitRouter().Decide(ghDelivery(t, "issue_comment", issueComment("created", "sperano", "rename it", true)),
		route.State{}, replay.Ledger{Requests: []string{"github/sperano/vigie/c/77"}})
	expect(t, d, route.Duplicate, route.ReasonRequestHandled)
}

// TestImplicitPRRequestReads: an owner comment without the trigger reads
// the pull request while implicit requests are on, and a bodyless
// review its inline comments; an inline comment of a review reads
// nothing.
func TestImplicitPRRequestReads(t *testing.T) {
	cases := []struct {
		name string
		r    route.Router
		kind string
		body map[string]any
		want route.Reads
	}{
		{"comment", implicitRouter(), "issue_comment", issueComment("created", "sperano", "rename it", true),
			route.Reads{PullRequest: true, OwnerRequest: true, LinkedTask: "vigie"}},
		{"review with a body", implicitRouter(), "pull_request_review", review("sperano", "nits"),
			route.Reads{PullRequest: true, OwnerRequest: true, LinkedTask: "vigie"}},
		{"bodyless review", implicitRouter(), "pull_request_review", review("sperano", ""),
			route.Reads{PullRequest: true, OwnerRequest: true, ReviewInline: true, LinkedTask: "vigie"}},
		{"inline comment of a review", implicitRouter(), "pull_request_review_comment", inlineComment("sperano", "here", 88),
			route.Reads{}},
		{"flag off", router(), "issue_comment", issueComment("created", "sperano", "rename it", true), route.Reads{}},
		{"another user", implicitRouter(), "issue_comment", issueComment("created", "mallory", "rename it", true), route.Reads{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev, err := event.Parse(ghDelivery(t, c.kind, c.body))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.r.Reads(ev); got != c.want {
				t.Errorf("reads %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestImplicitGitHubRequestInline: the inline comments of a review are
// read only for a bodyless review, and their read error is the
// predicate's.
func TestImplicitGitHubRequestInline(t *testing.T) {
	r := implicitRouter()
	down := errors.New("github down")
	calls := 0
	failing := func() (bool, error) { calls++; return false, down }
	withBody := route.PRComment{Author: "sperano", Body: "nits", Kind: event.CommentKindReview}
	if ok, err := r.ImplicitGitHubRequest(withBody, *openPR(), failing); !ok || err != nil || calls != 0 {
		t.Errorf("review with a body: %v, %v after %d reads; want true without a read", ok, err, calls)
	}
	bodyless := route.PRComment{Author: "sperano", Kind: event.CommentKindReview}
	if ok, err := r.ImplicitGitHubRequest(bodyless, *openPR(), failing); ok || !errors.Is(err, down) || calls != 1 {
		t.Errorf("bodyless review: %v, %v after %d reads; want the read's error", ok, err, calls)
	}
	if ok, err := r.ImplicitGitHubRequest(bodyless, *handPR(), failing); ok || err != nil || calls != 1 {
		t.Errorf("bodyless review on a hand PR: %v, %v after %d reads; want false without a read", ok, err, calls)
	}
}
