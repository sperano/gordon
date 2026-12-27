package ghlife

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

var now = time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)

// ago is a time in the window unless d is under the grace or over the
// lookback.
func ago(d time.Duration) time.Time { return now.Add(-d) }

type fakeLister struct {
	open     map[string][]upstream.ListedPR
	closed   map[string][]upstream.ListedPR
	reviews  map[int][]upstream.ListedReview
	comments map[bool][]upstream.ListedComment
	fail     string
	// failErr is the failing repository's list error ("github down"
	// when nil).
	failErr error
	listed  []int // the PRs whose reviews were listed
	// inline is whether a review has inline comments; inlineRead the
	// reviews whose inline comments were read; inlineFail fails a read.
	inline     map[int64]bool
	inlineRead []int64
	inlineFail int64
}

func (f *fakeLister) ReviewHasComments(_ context.Context, _ string, _ int, review int64) (bool, error) {
	f.inlineRead = append(f.inlineRead, review)
	if review == f.inlineFail {
		return false, errors.New("github down")
	}
	return f.inline[review], nil
}

func (f *fakeLister) OpenPullRequests(_ context.Context, repo string) ([]upstream.ListedPR, error) {
	if repo == f.fail {
		if f.failErr != nil {
			return nil, f.failErr
		}
		return nil, errors.New("github down")
	}
	return f.open[repo], nil
}

func (f *fakeLister) ClosedPullRequests(_ context.Context, repo string, _ time.Time) ([]upstream.ListedPR, error) {
	return f.closed[repo], nil
}

func (f *fakeLister) Reviews(_ context.Context, _ string, n int) ([]upstream.ListedReview, error) {
	f.listed = append(f.listed, n)
	return f.reviews[n], nil
}

func (f *fakeLister) CommentsSince(_ context.Context, repo string, _ time.Time, inline bool) ([]upstream.ListedComment, error) {
	if repo != "sperano/vigie" {
		return nil, nil
	}
	return f.comments[inline], nil
}

// fakeInbox is the store's inbox: a key is stored once.
type fakeInbox struct {
	stored  []store.Delivery
	handled map[string]bool
}

func (f *fakeInbox) Enqueue(_ context.Context, ds []store.Delivery) (int, error) {
	n := 0
	for _, d := range ds {
		if !slices.ContainsFunc(f.stored, func(s store.Delivery) bool { return s.DeliveryKey == d.DeliveryKey }) {
			f.stored = append(f.stored, d)
			n++
		}
	}
	return n, nil
}

func (f *fakeInbox) HandledRequests(_ context.Context, keys []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, k := range keys {
		out[k] = f.handled[k]
	}
	return out, nil
}

var _ Inbox = (*fakeInbox)(nil)

func config() profile.Config {
	c := profiletest.Defaults()
	var keep []profile.Project
	for _, p := range c.Projects {
		if p.Repository == "sperano/vigie" || p.Repository == "sperano/gordon" {
			keep = append(keep, p)
		}
	}
	c.Projects = keep
	return c
}

func agentPR(n int, author, head string) upstream.ListedPR {
	return upstream.ListedPR{PullRequest: event.PullRequest{Repository: "sperano/vigie", Number: n, State: "open",
		Author: author, HeadRef: head, HeadSHA: "abc12345", HeadRepo: "sperano/vigie", BaseRef: "main"}, Updated: ago(time.Hour)}
}

func listed(id int64, author, body string, at time.Time) upstream.ListedReview {
	return upstream.ListedReview{Review: event.Review{ID: id, Author: author, Body: body, CommitID: "abc12345",
		SubmittedAt: at}, NodeID: "PRR_x"}
}

func reconciler(l *fakeLister, in *fakeInbox) (*Reconciler, *metrics.Metrics) {
	m := metrics.New()
	return &Reconciler{GitHub: l, Inbox: in, Config: config(), Lookback: 24 * time.Hour, Grace: 10 * time.Minute,
		Now: func() time.Time { return now }, Metrics: m, Log: logging.New(&bytes.Buffer{}, slog.LevelDebug)}, m
}

func keysOf(ds []store.Delivery) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.DeliveryKey
	}
	return out
}

func TestReconcileRecoversMissedRequests(t *testing.T) {
	merged := agentPR(9, "gordon-cole-ai[bot]", "kelos/task-41")
	merged.State, merged.Merged, merged.Closed = "closed", true, ago(time.Hour)
	feature := agentPR(10, "sperano", "feature")
	feature.State, feature.Closed = "closed", ago(time.Hour)
	gordonBranch := agentPR(11, "sperano", "kelos/task-900")
	gordonBranch.State, gordonBranch.Closed = "closed", ago(time.Hour)
	strangerBranch := agentPR(12, "mallory", "kelos/task-901")
	strangerBranch.State, strangerBranch.Closed = "closed", ago(time.Hour)
	stale := agentPR(6, "sperano", "kelos/task-7")
	stale.Updated = ago(25 * time.Hour)
	l := &fakeLister{
		open: map[string][]upstream.ListedPR{"sperano/vigie": {agentPR(4, "sperano", "kelos/task-5"),
			agentPR(5, "mallory", "kelos/task-6"), stale}},
		closed: map[string][]upstream.ListedPR{"sperano/vigie": {merged, feature, gordonBranch, strangerBranch}},
		reviews: map[int][]upstream.ListedReview{
			4: {listed(1, "cubic-dev-ai[bot]", "**2 issues found**", ago(3*time.Hour)),
				listed(2, "cubic-dev-ai[bot]", "**1 issue found**", ago(2*time.Hour)),
				listed(3, "cubic-dev-ai[bot]", "", ago(time.Hour)), // a thread reply
				listed(4, "sperano", "/gordon fix the tests", ago(time.Hour)),
				listed(5, "sperano", "looks good", ago(time.Hour)),
				listed(6, "gordon-cole-ai[bot]", "**Review verdict: blocking**", ago(time.Minute))}, // within the grace
			5: {listed(7, "cubic-dev-ai[bot]", "**1 issue found**", ago(time.Hour))}, // a stranger's PR
			// Never listed: the PR is untouched since before the window.
			6: {listed(8, "cubic-dev-ai[bot]", "**1 issue found**", ago(time.Hour))},
		},
		comments: map[bool][]upstream.ListedComment{
			false: {{ID: 70, Author: "sperano", Body: "/gordon please", PR: 4, Created: ago(time.Hour)},
				{ID: 71, Author: "mallory", Body: "/gordon please", PR: 4, Created: ago(time.Hour)},
				{ID: 72, Author: "sperano", Body: "/gordon old", PR: 4, Created: ago(25 * time.Hour)},
				{ID: 73, Author: "sperano", Body: "/gordon other", PR: 99, Created: ago(time.Hour)}},
			true: {{ID: 80, ReviewID: 4, Author: "sperano", Body: "/gordon here", PR: 4, Created: ago(time.Hour)}},
		},
	}
	in := &fakeInbox{handled: map[string]bool{"github/sperano/vigie/r/4": true}}
	r, m := reconciler(l, in)
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"github/delivery/gordon-reconcile/sperano/vigie/r/2",
		"github/delivery/gordon-reconcile/sperano/vigie/c/70",
		"github/delivery/gordon-reconcile/sperano/vigie/l/80",
		"github/delivery/gordon-reconcile/sperano/vigie/closed/9",
		"github/delivery/gordon-reconcile/sperano/vigie/closed/11",
	}
	if got := keysOf(in.stored); !slices.Equal(got, want) {
		t.Fatalf("queued %v, want %v", got, want)
	}
	if !slices.Equal(l.listed, []int{4}) {
		t.Errorf("listed the reviews of %v, want the updated PR by an author alone", l.listed)
	}
	if err := r.Once(context.Background()); err != nil || len(in.stored) != len(want) {
		t.Fatalf("a second pass queued again: %v, %v", err, keysOf(in.stored))
	}
	if got := testutil.ToFloat64(m.GitHubReconcileQueued); got != float64(len(want)) {
		t.Errorf("queued metric %v", got)
	}
	if got := testutil.ToFloat64(m.GitHubReconciles.WithLabelValues(ReconcileOK)); got != 2 {
		t.Errorf("ok passes %v", got)
	}
}

// TestRecoveredDeliveriesRouteAsWebhooks: each synthetic delivery carries
// the webhook's request key and is decided as the webhook would be.
func TestRecoveredDeliveriesRouteAsWebhooks(t *testing.T) {
	pr := agentPR(4, "sperano", "kelos/task-5")
	rv, err := reviewDelivery(pr, listed(2, "cubic-dev-ai[bot]", "**1 issue found**", ago(time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	c, err := commentDelivery(pr, upstream.ListedComment{ID: 70, NodeID: "IC_70", Author: "sperano", Body: "/gordon please", PR: 4}, false)
	if err != nil {
		t.Fatal(err)
	}
	merged := pr
	merged.State, merged.Merged = "closed", true
	cl, err := closedDelivery(merged)
	if err != nil {
		t.Fatal(err)
	}
	r := route.Router{Config: config()}
	fresh := pr.PullRequest
	task := event.Task{ID: 5, ProjectID: 1}
	linked := &route.PRTask{Ref: run.GordonRef(5), Row: true}
	cases := []struct {
		d       store.Delivery
		st      route.State
		request string
		outcome route.Outcome
	}{
		{rv, route.State{PullRequest: &fresh, PRTask: linked, History: &route.PRHistory{}}, "github/sperano/vigie/r/2", route.Dispatch},
		{c, route.State{PullRequest: &fresh, PRTask: linked}, "github/sperano/vigie/c/70", route.Dispatch},
		{cl, route.State{PullRequest: &merged.PullRequest, Task: &task}, "github/sperano/vigie/pull/4/closed/abc12345", route.Act},
	}
	for _, tc := range cases {
		if tc.d.RequestKey != tc.request || tc.d.Headers[store.SyntheticHeader] != store.SyntheticReconcile {
			t.Errorf("%s: request %q headers %v", tc.d.DeliveryKey, tc.d.RequestKey, tc.d.Headers)
		}
		d := r.DecideAuthenticated(event.Delivery{Source: tc.d.Source, Headers: tc.d.Headers, Body: tc.d.Body}, tc.st, replay.Ledger{})
		if d.Outcome != tc.outcome {
			t.Errorf("%s decided %s/%s, want %s", tc.d.DeliveryKey, d.Outcome, d.Reason, tc.outcome)
		}
	}
}

func TestReconcileKeepsGoingPastAFailingRepository(t *testing.T) {
	l := &fakeLister{fail: "sperano/gordon", closed: map[string][]upstream.ListedPR{}, reviews: map[int][]upstream.ListedReview{},
		open:     map[string][]upstream.ListedPR{"sperano/vigie": {agentPR(4, "sperano", "kelos/task-5")}},
		comments: map[bool][]upstream.ListedComment{false: {{ID: 70, Author: "sperano", Body: "/gordon please", PR: 4, Created: ago(time.Hour)}}}}
	in := &fakeInbox{}
	r, m := reconciler(l, in)
	err := r.Once(context.Background())
	if err == nil || err.Error() != "sperano/gordon: open pull requests: github down" {
		t.Fatalf("error %v", err)
	}
	if got := keysOf(in.stored); !slices.Equal(got, []string{"github/delivery/gordon-reconcile/sperano/vigie/c/70"}) {
		t.Errorf("the healthy repository's recovery was dropped: %v", got)
	}
	if got := testutil.ToFloat64(m.GitHubReconciles.WithLabelValues(ReconcileError)); got != 1 {
		t.Errorf("error passes %v", got)
	}
}

// TestReconcileRecoversImplicitRequests: with implicit requests on, the
// owner's comments and reviews without the trigger on an agent pull
// request are recovered, once; a bodyless review only with inline
// comments, read only for such a review in the window, and an inline
// comment of a review never (its review is the request).
func TestReconcileRecoversImplicitRequests(t *testing.T) {
	l := &fakeLister{
		open: map[string][]upstream.ListedPR{"sperano/vigie": {agentPR(4, "sperano", "kelos/task-5"),
			agentPR(7, "sperano", "feature")}},
		closed: map[string][]upstream.ListedPR{},
		reviews: map[int][]upstream.ListedReview{
			4: {listed(30, "sperano", "a few nits", ago(time.Hour)),
				listed(31, "sperano", "", ago(time.Hour)),            // inline comments
				listed(32, "sperano", "", ago(time.Hour)),            // a bare approval
				listed(33, "sperano", "", ago(25*time.Hour)),         // out of the window
				listed(34, "mallory", "a few nits", ago(time.Hour))}, // not the owner
			7: {listed(40, "sperano", "a few nits", ago(time.Hour))}, // the owner's own PR
		},
		comments: map[bool][]upstream.ListedComment{
			false: {{ID: 91, Author: "sperano", Body: "rename it", PR: 4, Created: ago(time.Hour)},
				{ID: 94, Author: "mallory", Body: "rename it", PR: 4, Created: ago(time.Hour)},
				{ID: 90, Author: "sperano", Body: "rename it", PR: 7, Created: ago(time.Hour)}},
			true: {{ID: 92, ReviewID: 31, Author: "sperano", Body: "here", PR: 4, Created: ago(time.Hour)},
				{ID: 93, Author: "sperano", Body: "here", PR: 4, Created: ago(time.Hour)}},
		},
		inline: map[int64]bool{31: true},
	}
	in := &fakeInbox{}
	r, _ := reconciler(l, in)
	r.Config.Policy.ImplicitRequests = true
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"github/delivery/gordon-reconcile/sperano/vigie/r/30",
		"github/delivery/gordon-reconcile/sperano/vigie/r/31",
		"github/delivery/gordon-reconcile/sperano/vigie/c/91",
		"github/delivery/gordon-reconcile/sperano/vigie/l/93",
	}
	if got := keysOf(in.stored); !slices.Equal(got, want) {
		t.Fatalf("queued %v, want %v", got, want)
	}
	if !slices.Equal(l.inlineRead, []int64{31, 32}) {
		t.Errorf("read the inline comments of %v, want the bodyless reviews in the window", l.inlineRead)
	}
	if n, err := r.pass(context.Background()); err != nil || n != 0 {
		t.Fatalf("a second pass queued %d (%v), want none", n, err)
	}
}

// TestReconcileImplicitInlineReadFailure: a failed inline read skips
// that review with the error; the pull request's other reviews and its
// comments are still recovered.
func TestReconcileImplicitInlineReadFailure(t *testing.T) {
	l := &fakeLister{
		open:   map[string][]upstream.ListedPR{"sperano/vigie": {agentPR(4, "sperano", "kelos/task-5")}},
		closed: map[string][]upstream.ListedPR{},
		reviews: map[int][]upstream.ListedReview{4: {listed(30, "sperano", "a few nits", ago(time.Hour)),
			listed(31, "sperano", "", ago(time.Hour)),
			listed(32, "cubic-dev-ai[bot]", "**1 issue found**", ago(time.Hour))}},
		comments: map[bool][]upstream.ListedComment{
			false: {{ID: 91, Author: "sperano", Body: "rename it", PR: 4, Created: ago(time.Hour)}}},
		inlineFail: 31,
	}
	in := &fakeInbox{}
	r, _ := reconciler(l, in)
	r.Config.Policy.ImplicitRequests = true
	err := r.Once(context.Background())
	if err == nil || err.Error() != "sperano/vigie: review 31 of #4: github down" {
		t.Fatalf("error %v", err)
	}
	want := []string{
		"github/delivery/gordon-reconcile/sperano/vigie/r/30",
		"github/delivery/gordon-reconcile/sperano/vigie/r/32",
		"github/delivery/gordon-reconcile/sperano/vigie/c/91",
	}
	if got := keysOf(in.stored); !slices.Equal(got, want) {
		t.Errorf("queued %v, want %v", got, want)
	}
}
