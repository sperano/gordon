package ghlife

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/restart"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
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

// AttemptSkew is how far a provider's clock may run behind the
// database's: a comment created up to this long before a post's attempt
// was recorded may still be that post.
const AttemptSkew = time.Minute

// isNotice reports whether a pull-request author's comment (id, body,
// created) is the notice rec records, whose text is text: its confirmed
// comment, or, while a post is pending (one whose comment id may never
// have come back), a comment with exactly its text, created since that
// post was attempted, less AttemptSkew, and recorded for none of the
// target's other notices. text "" matches the confirmed comment only.
// Two notices of one text whose posts both went unconfirmed within that
// window are not told apart; the target lock serializes their posts.
func isNotice(rec store.NoticePost, text string, id int64, body string, created time.Time) bool {
	if rec.CommentID != 0 && id == rec.CommentID {
		return true
	}
	return text != "" && !rec.Attempted.IsZero() && body == text &&
		!created.Before(rec.Attempted.Add(-AttemptSkew)) && !slices.Contains(rec.Others, id)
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
// pull-request author: the App's bot or a Workspace token's user. Anyone
// else's comment is never one of Gordon's notices.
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
	return nil, outcome.Permanent(fmt.Errorf("comments of %s#%d: over %d, the notice cannot be checked",
		t.FullName(), t.N, maxCommentPages*commentsPerPage))
}

// noticeApplied reports a notice already on the pull request: its
// recorded comment. Only the check under the lock, which has the text,
// recovers an ambiguous post.
// A start notice is never posted on a pull request any more: one still
// queued from before counts as done. A conflict run says it started with
// its own notice (notice.ConflictStarted).
func (e *Executor) noticeApplied(ctx context.Context, a action.Action, t Target) (bool, error) {
	if err := pullTarget(a, t); err != nil {
		return false, err
	}
	if a.Value == notice.Start {
		return true, nil
	}
	rec, err := e.Notices.NoticePost(ctx, a.Key)
	if err != nil {
		return false, err
	}
	id, err := e.findNotice(ctx, t, rec, "")
	return id != 0, err
}

// findNotice returns the trusted comment that is the notice rec records
// (isNotice), 0 for none.
func (e *Executor) findNotice(ctx context.Context, t Target, rec store.NoticePost, text string) (int64, error) {
	cs, err := e.trusted(ctx, t)
	if err != nil {
		return 0, err
	}
	for _, c := range cs {
		if isNotice(rec, text, c.ID, c.Body, c.CreatedAt) {
			return c.ID, nil
		}
	}
	return 0, nil
}

// postNotice renders the notice and records the attempt, then, holding
// the target lock, checks again that it is missing, posts it and records
// its comment. The render (the run's row) and the attempt happen before
// the lock: the lock's transaction holds a pool connection, and the
// attempt must survive a lost post.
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
		if found, err := e.findNotice(ctx, t, rec, text); err != nil || found != 0 {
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
	case notice.ReviewCap:
		return notice.ReviewCapText(e.bots(), p.MaxRoundsPerPR, p.Trigger, a.Detail == notice.ReviewCapWithCI), nil
	case notice.SuggestionsCap:
		return notice.SuggestionsCapText(p.SuggestionsMaxRounds, p.Trigger), nil
	case notice.CICap:
		return notice.CICapText(p.MaxRoundsPerPR, p.Trigger), nil
	case notice.Failed:
		return e.failedText(ctx, a.Detail, t)
	case notice.RestartGaveUp:
		return e.gaveUpText(ctx, a.Detail)
	case notice.ReviewUnfinished:
		return e.unfinishedText(ctx, a.Detail, t)
	case notice.ConflictStarted:
		if a.Detail == "" {
			return "", outcome.Permanent(fmt.Errorf("%s notice names no run", a.Value))
		}
		return notice.ConflictStartedText(a.Detail), nil
	}
	return "", outcome.Permanent(fmt.Errorf("no GitHub notice %q", a.Value))
}

// runTask is the run's task: its identity's Gordon id
// (run.Identity.Task), or the one its pull request's agent branch names;
// the zero ref for none.
func runTask(r store.RunInfo) run.TaskRef {
	if r.Identity.GordonTaskID != 0 {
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
	case outcome.IsPermanent(err):
		return repoVisibility{}, nil
	case err != nil:
		return repoVisibility{}, err
	}
	return repo, nil
}

// failedText is a failed PR run's notice: its Task's status message and
// the task page link on a private repository only, as the link names a
// private host: the message is the agent's or the cluster's text. A follow-up's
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
	f.Restartable = task.ID != 0
	if e.Messages == nil && !e.Links.MayLinkRef(task) {
		return notice.PRFailedText(f), nil
	}
	repo, err := e.visibility(ctx, t)
	if err != nil || !repo.Private {
		return notice.PRFailedText(f), err
	}
	f.TaskURL = e.Links.RefPage(task)
	if e.Messages != nil {
		if f.Message, err = e.Messages(ctx, name); err != nil {
			return "", err
		}
	}
	return notice.PRFailedText(f), nil
}

// gaveUpText is a PR run's gave-up notice, the task's text:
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
