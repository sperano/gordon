package route_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const (
	cubic      = "cubic-dev-ai[bot]"
	kelosBot   = "gordon-cole-ai[bot]"
	blocking   = "**Review verdict: blocking** (review/pr-challenger)"
	suggestion = "**Review verdict: suggestions** (review/pr-challenger)"
	capNotice  = "post-notice:github/sperano/vigie/pull/4:review-cap"
	ciCapNote  = capNotice + ":ci"
	// threadCapNote and bothCapNote name the thread fixes, and both fixes,
	// among the cap's rounds.
	threadCapNote = capNotice + ":threads"
	bothCapNote   = capNotice + ":ci-threads"
)

// started is a start notice naming a review follow-up of PR 4.
func started(author string, review int64) event.IssueComment {
	return event.IssueComment{ID: review, Author: author,
		Body: fmt.Sprintf("A KELOS AGENT HAS STARTED THIS FOLLOW-UP ROUND.\n\n| KELOS TASK | `pr-followup-vigie-4-r%d` |", review)}
}

// rounds is a history of n earlier bot rounds of PR 4, each announced by
// gordon-cole-ai[bot], each on its own head.
func rounds(n int) *route.PRHistory {
	h := &route.PRHistory{}
	for i := range n {
		id := int64(1000 + i)
		h.Reviews = append(h.Reviews, event.Review{ID: id, Author: cubic, Body: "**2 issues found**", CommitID: fmt.Sprint("head", i)})
		h.Comments = append(h.Comments, started(kelosBot, id))
	}
	return h
}

// announcedAs is rounds(n) with each start notice naming its run by
// format, which takes the review id.
func announcedAs(n int, format string) *route.PRHistory {
	h := rounds(n)
	for i := range h.Comments {
		h.Comments[i].Body = fmt.Sprintf("| KELOS TASK | `"+format+"` |", h.Reviews[i].ID)
	}
	return h
}

func botReview(t *testing.T, sender, body, commit string) event.Delivery {
	b := review(sender, body)
	b["review"].(map[string]any)["commit_id"] = commit
	return ghDelivery(t, "pull_request_review", b)
}

func TestRoundCapCountsAnnouncedBotRounds(t *testing.T) {
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 3
	d := botReview(t, cubic, "**1 issue found**", "now")
	cases := []struct {
		name    string
		h       *route.PRHistory
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"below the cap", rounds(2), replay.Ledger{}, route.Dispatch, ""},
		{"at the cap", rounds(3), replay.Ledger{}, route.Act, route.ReasonRoundCap},
		{"a submitted run not announced yet counts", rounds(2), replay.Ledger{Runs: []route.RunRecord{
			{Name: "pr-followup-vigie-4-r999", Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}, route.Act, route.ReasonRoundCap},
		{"another PR's run does not count", rounds(2), replay.Ledger{Runs: []route.RunRecord{
			{Name: "pr-followup-vigie-5-r999", Family: run.PRFollowUp, Workspace: "vigie", PR: 5}}}, route.Dispatch, ""},
		{"a submitted task-led run counts", rounds(2), replay.Ledger{Runs: []route.RunRecord{
			{Name: "grdn-5-vigie-followup-4-rev999-retry1", Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}, route.Act, route.ReasonRoundCap},
		{"a task-led comment run does not count", rounds(2), replay.Ledger{Runs: []route.RunRecord{
			{Name: "grdn-5-vigie-followup-4-cmt999", Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}, route.Dispatch, ""},
		{"a CI fix's head counts", rounds(2), replay.Ledger{Runs: []route.RunRecord{
			{Name: "grdn-5-vigie-followup-4-ci01234567", Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}, route.Act, route.ReasonRoundCap},
		{"a CI fix of another PR does not count", rounds(2), replay.Ledger{Runs: []route.RunRecord{
			{Name: "grdn-5-vigie-followup-5-ci01234567", Family: run.PRFollowUp, Workspace: "vigie", PR: 5}}}, route.Dispatch, ""},
		{"a thread fix's head counts", rounds(2), replay.Ledger{Runs: []route.RunRecord{
			{Name: "grdn-5-vigie-followup-4-thr01234567", Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}, route.Act, route.ReasonRoundCap},
		{"a CI fix's and a thread fix's heads count", rounds(1), replay.Ledger{Runs: []route.RunRecord{
			{Name: "grdn-5-vigie-followup-4-ci01234567", Family: run.PRFollowUp, Workspace: "vigie", PR: 4},
			{Name: "grdn-5-vigie-followup-4-thr89abcdef", Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}, route.Act, route.ReasonRoundCap},
		{"a thread fix of another PR does not count", rounds(2), replay.Ledger{Runs: []route.RunRecord{
			{Name: "grdn-5-vigie-followup-5-thr01234567", Family: run.PRFollowUp, Workspace: "vigie", PR: 5}}}, route.Dispatch, ""},
		{"rounds announced by task-led names count", announcedAs(3, "grdn-5-vigie-followup-4-rev%d"), replay.Ledger{}, route.Act, route.ReasonRoundCap},
		{"rounds announced by coded pr- names count", announcedAs(3, "pr-vigie-followup-4-rev%d"), replay.Ledger{}, route.Act, route.ReasonRoundCap},
		{"rounds announced by older coded pr-followup names count", announcedAs(3, "pr-followup-vigie-4-rev%d"), replay.Ledger{}, route.Act, route.ReasonRoundCap},
		{"rounds announced by notask names count", announcedAs(3, "notask-vigie-followup-4-rev%d"), replay.Ledger{}, route.Act, route.ReasonRoundCap},
		{"rounds announced by task-led names with the workspace code count", announcedAs(3, "grdn-5-2374c080-followup-4-rev%d"), replay.Ledger{}, route.Act, route.ReasonRoundCap},
		{"a submitted notask run counts", rounds(2), replay.Ledger{Runs: []route.RunRecord{
			{Name: "notask-vigie-followup-4-rev999-retry1", Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}, route.Act, route.ReasonRoundCap},
		{"a submitted run with the workspace code counts", rounds(2), replay.Ledger{Runs: []route.RunRecord{
			{Name: "grdn-5-2374c080-followup-4-rev999", Family: run.PRFollowUp, Workspace: "vigie", PR: 4}}}, route.Act, route.ReasonRoundCap},
		{"another PR's notask announcements do not count", announcedAs(3, "notask-vigie-followup-44-rev%d"), replay.Ledger{}, route.Dispatch, ""},
		{"another PR's pr- announcements do not count", announcedAs(3, "pr-vigie-followup-44-rev%d"), replay.Ledger{}, route.Dispatch, ""},
		{"another PR's task-led announcements do not count", announcedAs(3, "grdn-5-vigie-followup-44-rev%d"), replay.Ledger{}, route.Dispatch, ""},
		// The former task-<id> and vik-<id> leads are no task-led names.
		{"rounds announced by former task- names do not count", announcedAs(3, "task-900-vigie-followup-4-rev%d"), replay.Ledger{}, route.Dispatch, ""},
		{"rounds announced by former vik- names do not count", announcedAs(3, "vik-5-vigie-followup-4-rev%d"), replay.Ledger{}, route.Dispatch, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if strings.HasPrefix(c.name, "a submitted") || strings.HasPrefix(c.name, "a task-led") {
				c.h.Reviews = append(c.h.Reviews, event.Review{ID: 999, Author: kelosBot, Body: blocking})
			}
			fd := family(t, r.Decide(d, withLinked(route.State{PullRequest: openPR(), History: c.h}), c.led))
			expectFamily(t, fd, run.PRFollowUp, c.outcome, c.reason)
			if c.outcome == route.Act {
				want := capNotice
				switch ci, thr := strings.Contains(c.name, "CI fix"), strings.Contains(c.name, "thread fix"); {
				case ci && thr:
					want = bothCapNote
				case ci:
					want = ciCapNote
				case thr:
					want = threadCapNote
				}
				if got := keys(fd.Actions); !slices.Equal(got, []string{want}) || len(fd.Runs) != 0 {
					t.Errorf("capped actions %v runs %v, want only the cap notice %s", got, fd.Runs, want)
				}
			}
		})
	}
}

func TestRoundCapIgnoresWhatIsNoRound(t *testing.T) {
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 2
	h := rounds(1)
	// A stranger's comment naming a run, the owner's own review named by
	// a start notice, and the review under decision are no rounds.
	h.Comments = append(h.Comments, started("mallory", 1001))
	h.Reviews = append(h.Reviews, event.Review{ID: 1001, Author: cubic, Body: "**1 issue found**"},
		event.Review{ID: 1002, Author: "sperano", Body: "/gordon fix"}, event.Review{ID: 88, Author: cubic, Body: "**1 issue found**"})
	h.Comments = append(h.Comments, started("sperano", 1002), started(kelosBot, 88))
	fd := family(t, r.Decide(botReview(t, cubic, "**1 issue found**", "now"), withLinked(route.State{PullRequest: openPR(), History: h}), replay.Ledger{}))
	expectFamily(t, fd, run.PRFollowUp, route.Dispatch, "")
}

func TestOwnerRequestIsNeverCapped(t *testing.T) {
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 1
	d := ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon go on", true))
	fd := family(t, r.Decide(d, withLinked(route.State{PullRequest: openPR()}), replay.Ledger{}))
	expectFamily(t, fd, run.PRFollowUp, route.Dispatch, "")
}

func TestRoundCapNeedsTheHistory(t *testing.T) {
	r := router()
	d := botReview(t, cubic, "**1 issue found**", "now")
	expectFamily(t, family(t, r.Decide(d, withLinked(route.State{PullRequest: openPR()}), replay.Ledger{})),
		run.PRFollowUp, route.Retry, route.ReasonStateUnavailable)
	r.Config.Policy.MaxRoundsPerPR, r.Config.Policy.SuggestionsMaxRounds = 0, 0
	expectFamily(t, family(t, r.Decide(d, withLinked(route.State{PullRequest: openPR()}), replay.Ledger{})),
		run.PRFollowUp, route.Dispatch, "")
	// The suggestions cap alone needs it too.
	r.Config.Policy.SuggestionsMaxRounds = 4
	expectFamily(t, family(t, r.Decide(d, withLinked(route.State{PullRequest: openPR()}), replay.Ledger{})),
		run.PRFollowUp, route.Retry, route.ReasonStateUnavailable)
}

// suggestionRounds are announced suggestions-only Kelos reviews, one per
// head in heads.
func suggestionRounds(heads ...string) *route.PRHistory {
	h := &route.PRHistory{}
	for i, head := range heads {
		id := int64(2000 + i)
		h.Reviews = append(h.Reviews, event.Review{ID: id, Author: kelosBot, Body: suggestion, CommitID: head})
		h.Comments = append(h.Comments, started(kelosBot, id))
	}
	return h
}

func TestSuggestionsCapCountsReviewedHeads(t *testing.T) {
	r := router()
	r.Config.Policy.SuggestionsMaxRounds = 2
	pr := openPR()
	d := botReview(t, kelosBot, suggestion, "now")
	cases := []struct {
		name    string
		h       *route.PRHistory
		outcome route.Outcome
		reason  string
	}{
		{"one head", suggestionRounds("a"), route.Dispatch, ""},
		{"two reviewers on one head count once", suggestionRounds("a", "a"), route.Dispatch, ""},
		{"the head under review is not over", suggestionRounds("a", "now"), route.Dispatch, ""},
		{"two heads", suggestionRounds("a", "b"), route.Act, route.ReasonSuggestionsCap},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fd := family(t, r.Decide(d, suggesting(withLinked(route.State{PullRequest: pr, History: c.h})), replay.Ledger{}))
			expectFamily(t, fd, run.PRFollowUp, c.outcome, c.reason)
			if c.outcome == route.Act {
				want := []string{"post-notice:github/sperano/vigie/pull/4:suggestions-cap"}
				if got := keys(fd.Actions); !slices.Equal(got, want) {
					t.Errorf("actions %v, want %v", got, want)
				}
			}
		})
	}
	// Blocking findings are never held by the suggestions cap.
	fd := family(t, r.Decide(botReview(t, kelosBot, blocking, "now"), suggesting(withLinked(route.State{PullRequest: pr,
		History: suggestionRounds("a", "b")})), replay.Ledger{}))
	expectFamily(t, fd, run.PRFollowUp, route.Dispatch, "")
}

// TestSuggestionsCapIsPerPullRequest: two pull requests of task 5, its
// fix-suggestions flag on. Capping pull request 4 writes nothing to the
// task, so pull request 6 still gets its suggestions fixed; with the
// owner's flag off neither counts suggestions, and on again both do.
func TestSuggestionsCapIsPerPullRequest(t *testing.T) {
	r := router()
	r.Config.Policy.SuggestionsMaxRounds = 2
	other := openPR()
	other.Number = 6
	otherReview := review(kelosBot, suggestion)
	otherReview["pull_request"].(map[string]any)["number"] = 6
	otherReview["review"].(map[string]any)["commit_id"] = "now"
	cases := []struct {
		name    string
		d       event.Delivery
		pr      *event.PullRequest
		h       *route.PRHistory
		flag    bool
		outcome route.Outcome
		reason  string
	}{
		{"capped pull request", botReview(t, kelosBot, suggestion, "now"), openPR(), suggestionRounds("a", "b"), true,
			route.Act, route.ReasonSuggestionsCap},
		{"the task's other pull request", ghDelivery(t, "pull_request_review", otherReview), other,
			suggestionRounds("c"), true, route.Dispatch, ""},
		{"the other pull request, flag turned off", ghDelivery(t, "pull_request_review", otherReview), other,
			suggestionRounds("c"), false, route.Ignore, route.ReasonNotARequest},
		{"the capped pull request, flag turned off", botReview(t, kelosBot, suggestion, "now"), openPR(),
			suggestionRounds("a", "b"), false, route.Ignore, route.ReasonNotARequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := withLinked(route.State{PullRequest: c.pr, History: c.h})
			if c.flag {
				st = suggesting(st)
			}
			dec := r.Decide(c.d, st, replay.Ledger{})
			if c.outcome == route.Ignore {
				if dec.Outcome != c.outcome || dec.Reason != c.reason || len(dec.Families) != 0 {
					t.Errorf("decision %s/%s %d families, want %s/%s", dec.Outcome, dec.Reason, len(dec.Families),
						c.outcome, c.reason)
				}
				return
			}
			fd := family(t, dec)
			expectFamily(t, fd, run.PRFollowUp, c.outcome, c.reason)
			for _, a := range fd.Actions {
				if a.Target == "task/5" {
					t.Errorf("the cap wrote %s to the task", a.Key)
				}
			}
		})
	}
}

func TestCappedRequestIsNotDrafted(t *testing.T) {
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 1
	fd := family(t, r.Decide(botReview(t, cubic, "**1 issue found**", "now"),
		withLinked(route.State{PullRequest: openPR(), History: rounds(1)}), replay.Ledger{}))
	for _, a := range fd.Actions {
		if a.Key != capNotice {
			t.Errorf("capped request writes %s", a.Key)
		}
	}
	// The same request dispatched below the cap is drafted; no start
	// notice is posted on the pull request.
	fd = family(t, r.Decide(botReview(t, cubic, "**1 issue found**", "now"),
		withLinked(route.State{PullRequest: openPR(), History: rounds(0)}), replay.Ledger{}))
	want := []string{"submit-task:kelos/kelos-agents/grdn-5-vigie-followup-4-rev88",
		"convert-to-draft:github/sperano/vigie/pull/4"}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Errorf("actions %v, want %v", got, want)
	}
	if fd.Actions[1].After != "" {
		t.Errorf("draft waits for %q", fd.Actions[1].After)
	}
}

// TestBotReviewReadsHistoryOnlyWhenARequest: with a cap on, a bot review
// that can be a request (findings, or suggestions the label may opt in)
// reads the PR history; one that is no request does not.
func TestBotReviewReadsHistoryOnlyWhenARequest(t *testing.T) {
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 3
	for _, c := range []struct {
		name, sender, body string
		history            bool
	}{
		{"findings", cubic, "**1 issue found**", true},
		{"suggestions", kelosBot, suggestion, true},
		{"approve", kelosBot, "**Review verdict: approve** (review/pr-challenger)", false},
		{"a body matching nothing", cubic, "thanks", false},
	} {
		ev, err := event.Parse(botReview(t, c.sender, c.body, "now"))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := r.Reads(ev), (route.Reads{PullRequest: true, History: c.history, LinkedTask: "vigie"}); got != want {
			t.Errorf("%s reads %+v, want %+v", c.name, got, want)
		}
	}
}

// TestSuggestionsCapAloneReadsHistory: with only the suggestions cap on
// (no bot-round cap), a suggestions review still reads the PR history;
// with no cap at all it does not, there being no cap to decide.
func TestSuggestionsCapAloneReadsHistory(t *testing.T) {
	const suggestionsLimit = 4
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 0
	r.Config.Policy.SuggestionsMaxRounds = suggestionsLimit
	ev, err := event.Parse(botReview(t, kelosBot, suggestion, "now"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.Reads(ev), (route.Reads{PullRequest: true, History: true, LinkedTask: "vigie"}); got != want {
		t.Errorf("suggestions review under the suggestions cap alone reads %+v, want %+v", got, want)
	}
	r.Config.Policy.SuggestionsMaxRounds = 0
	if got, want := r.Reads(ev), (route.Reads{PullRequest: true, LinkedTask: "vigie"}); got != want {
		t.Errorf("suggestions review without a cap reads %+v, want %+v", got, want)
	}
}

// TestBotReviewSkipsHistoryWithTheCapsOff: with no round cap, even a
// findings review reads only the pull request.
func TestBotReviewSkipsHistoryWithTheCapsOff(t *testing.T) {
	r := router()
	r.Config.Policy.MaxRoundsPerPR = 0
	r.Config.Policy.SuggestionsMaxRounds = 0
	ev, err := event.Parse(botReview(t, cubic, "**1 issue found**", "now"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.Reads(ev), (route.Reads{PullRequest: true, LinkedTask: "vigie"}); got != want {
		t.Errorf("findings review with the caps off reads %+v, want %+v", got, want)
	}
}
