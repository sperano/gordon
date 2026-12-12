package ghlife

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/restart"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/worker"
)

// commentsPerPage is GitHub's largest page; maxCommentPages bounds one
// listing (10,000 comments).
const (
	commentsPerPage = 100
	maxCommentPages = 100
)

// NoticeLog is Gordon's record of its notice posts on GitHub, by action
// key (the store's): notices carry no action marker, so it is what tells
// a posted notice, and an ambiguous post, apart.
type NoticeLog interface {
	// NoticePost reads the record of the notice key.
	NoticePost(ctx context.Context, key string) (store.NoticePost, error)
	// NoticeAttempt records, committed, that key may be posted on
	// target now.
	NoticeAttempt(ctx context.Context, target, key string) error
	// WithNoticeLock runs fn holding target's lock with key's record and
	// the comments of target's other notices, and records the comment fn
	// returns (> 0) as key's post.
	WithNoticeLock(ctx context.Context, target, key string,
		fn func(context.Context, store.NoticePost) (int64, error)) error
}

// noticeLockTimeout bounds the check and the post held under a notice's
// target lock (lifecycle's), so a slow GitHub cannot keep the lock's pool
// connection idle for longer. A post cut short is ambiguous and
// recovered by its text.
const noticeLockTimeout = time.Minute

type comment struct {
	ID        int64     `json:"id"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	User      struct {
		Login string `json:"login"`
	} `json:"user"`
}

// trusted lists the pull request's conversation comments by a
// pull-request author: the App's bot or a Workspace token's user, the
// legacy start comments' authors (START_COMMENT_AUTHORS). A marker in
// anyone else's comment suppresses nothing.
func (e *Executor) trusted(ctx context.Context, t Target) ([]comment, error) {
	var out []comment
	// The page after the cap tells a full last page (exactly the cap)
	// from more comments than one listing reads.
	for page := 1; page <= maxCommentPages+1; page++ {
		var batch []comment
		p := fmt.Sprintf("%s?per_page=%d&page=%d", path("repos", t.Owner, t.Name, "issues", fmt.Sprint(t.N), "comments"),
			commentsPerPage, page)
		if err := e.W.REST(ctx, t.Repo, githubapp.Comments, http.MethodGet, p, nil, &batch); err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			return out, nil
		}
		if page > maxCommentPages {
			break
		}
		for _, c := range batch {
			if slices.Contains(e.Policy.PullRequestAuthors, c.User.Login) {
				out = append(out, c)
			}
		}
		if len(batch) < commentsPerPage {
			return out, nil
		}
	}
	// Retrying reads the same comments: the notice cannot be checked.
	return nil, worker.Permanent(fmt.Errorf("comments of %s#%d: over %d, the notice cannot be checked",
		t.FullName(), t.N, maxCommentPages*commentsPerPage))
}

// legacyPosted reports a notice of the same intent posted by the legacy
// script it replaces: the start comment of that Task, the PR's one cap
// notice of each kind.
func legacyPosted(a action.Action, body string) bool {
	switch a.Value {
	case notice.Start:
		return notice.HasKind(body, notice.Start, a.Detail)
	case notice.ReviewCap:
		return notice.ReviewCapPosted(body)
	case notice.SuggestionsCap:
		return notice.SuggestionsCapPosted(body)
	}
	return false
}

// noticeApplied reports a notice already on the pull request: its
// recorded comment, or one posted before Gordon recorded them. Only the
// check under the lock, which has the text, recovers an ambiguous post.
func (e *Executor) noticeApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	if err := pullTarget(a, t); err != nil {
		return false, err
	}
	rec, err := e.Notices.NoticePost(ctx, a.Key)
	if err != nil {
		return false, err
	}
	id, err := e.findNotice(ctx, a, t, rec, "")
	return id != 0, err
}

// findNotice returns the trusted comment that is the notice
// (lifecycle.IsNotice, or a comment posted before notices were recorded:
// its action marker, or the legacy script's notice), 0 for none.
func (e *Executor) findNotice(ctx context.Context, a action.Action, t Target, rec store.NoticePost, text string) (int64, error) {
	cs, err := e.trusted(ctx, t)
	if err != nil {
		return 0, err
	}
	marker := notice.ActionMarker(a.Key)
	for _, c := range cs {
		if lifecycle.IsNotice(rec, text, c.ID, c.Body, c.CreatedAt) || strings.Contains(c.Body, marker) ||
			legacyPosted(a, c.Body) {
			return c.ID, nil
		}
	}
	return 0, nil
}

// postNotice renders the notice and records the attempt, then, holding
// the target lock, checks again that it is missing, posts it and records
// its comment. The render (the run's row) and the attempt happen before
// the lock, as the Vikunja notices' do: the lock's transaction holds a
// pool connection, and the attempt must survive a lost post.
func (e *Executor) postNotice(ctx context.Context, a action.Action, t Target) error {
	text, err := e.render(ctx, a, t)
	if err != nil {
		return err
	}
	if err := e.Notices.NoticeAttempt(ctx, string(a.Target), a.Key); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	return e.Notices.WithNoticeLock(ctx, string(a.Target), a.Key, func(ctx context.Context, rec store.NoticePost) (int64, error) {
		if found, err := e.findNotice(ctx, a, t, rec, text); err != nil || found != 0 {
			return found, err
		}
		var posted comment
		p := path("repos", t.Owner, t.Name, "issues", fmt.Sprint(t.N), "comments")
		err := e.W.REST(ctx, t.Repo, githubapp.Comments, http.MethodPost, p, map[string]string{"body": text}, &posted)
		return posted.ID, err
	})
}

func (e *Executor) bots() []string {
	out := make([]string, len(e.Policy.ReviewBots))
	for i, b := range e.Policy.ReviewBots {
		out[i] = b.Login
	}
	return out
}

// render is the notice's Markdown text.
func (e *Executor) render(ctx context.Context, a action.Action, t Target) (string, error) {
	p := e.Policy
	switch a.Value {
	case notice.Start:
		return e.startText(ctx, a.Detail, t)
	case notice.ReviewCap:
		return notice.ReviewCapText(e.bots(), p.MaxRoundsPerPR, p.Trigger), nil
	case notice.SuggestionsCap:
		return notice.SuggestionsCapText(p.SuggestionsMaxRounds, p.Trigger), nil
	case notice.Failed:
		return e.failedText(ctx, a.Detail, t)
	case notice.RestartGaveUp:
		return e.gaveUpText(ctx, a.Detail)
	case notice.ReviewUnfinished:
		return e.unfinishedText(ctx, a.Detail, t)
	}
	return "", worker.Permanent(fmt.Errorf("no GitHub notice %q", a.Value))
}

// startText is the run's start notice; the task page link only on a
// private repository (announce_github_start.private_links): it names a
// private host. A public repository's notice reads no task row.
func (e *Executor) startText(ctx context.Context, name string, t Target) (string, error) {
	r, err := e.Runs.RunInfo(ctx, name)
	if err != nil {
		return "", err
	}
	s := notice.PRStartInfo{Task: name, Model: r.Model, Effort: r.Effort}
	task := runTask(r)
	if !e.Links.MayLinkRef(task) {
		return notice.PRStartText(s), nil
	}
	repo, err := e.visibility(ctx, t)
	if err != nil {
		return "", err
	}
	if !repo.Private {
		return notice.PRStartText(s), nil
	}
	if s.TaskURL, err = e.Links.RefPage(ctx, task); err != nil {
		return "", err
	}
	return notice.PRStartText(s), nil
}

// runTask is the run's task: its identity's (run.Identity.Task), or the
// one its pull request's agent branch names; the zero ref for none.
func runTask(r store.RunInfo) run.TaskRef {
	if r.Identity.TaskID != 0 {
		return r.Identity.Task()
	}
	ref, _ := run.ParseBranch(r.Identity.HeadRef)
	return ref
}

// repoVisibility is the part of a repository its notices' links need.
type repoVisibility struct {
	Private bool `json:"private"`
}

// visibility reads whether the repository is private; one GitHub refuses
// for good counts as public (no private links), a transient failure is
// returned and retried.
func (e *Executor) visibility(ctx context.Context, t Target) (repoVisibility, error) {
	var repo repoVisibility
	err := e.W.REST(ctx, t.Repo, githubapp.Comments, http.MethodGet, path("repos", t.Owner, t.Name), nil, &repo)
	switch {
	case worker.IsPermanent(err):
		return repoVisibility{}, nil
	case err != nil:
		return repoVisibility{}, err
	}
	return repo, nil
}

// failedText is a failed PR run's notice: its Task's status message and
// the task page link on a private repository only, as for the start
// notice: the message is the agent's or the cluster's text. A follow-up's
// says its pull request is left a draft while Gordon's draft record is
// there.
func (e *Executor) failedText(ctx context.Context, name string, t Target) (string, error) {
	r, err := e.Runs.RunInfo(ctx, name)
	if err != nil {
		return "", err
	}
	f := notice.PRFailedInfo{Task: name, Trigger: e.Policy.Trigger, Conflict: r.Family == run.PRConflict,
		Namespace: e.Namespace}
	if !f.Conflict {
		if _, f.Drafted, err = e.draftRecord(ctx, t); err != nil {
			return "", err
		}
	}
	task := runTask(r)
	if e.Messages == nil && !e.Links.MayLinkRef(task) {
		return notice.PRFailedText(f), nil
	}
	repo, err := e.visibility(ctx, t)
	if err != nil || !repo.Private {
		return notice.PRFailedText(f), err
	}
	if f.TaskURL, err = e.Links.RefPage(ctx, task); err != nil {
		return "", err
	}
	if e.Messages != nil {
		if f.Message, err = e.Messages(ctx, name); err != nil {
			return "", err
		}
	}
	return notice.PRFailedText(f), nil
}

// gaveUpText is a PR run's gave-up notice, the Vikunja task's text:
// the limit that stopped it, and the restarts allowed.
func (e *Executor) gaveUpText(ctx context.Context, name string) (string, error) {
	lt := ""
	if e.Limits != nil {
		var err error
		if lt, err = e.Limits(ctx, name); err != nil {
			return "", err
		}
	}
	return notice.GaveUpText(name, lt, cmp.Or(e.MaxRestarts, restart.DefaultMaxRestarts)), nil
}
