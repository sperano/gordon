package lifecycle

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/restart"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/worker"
)

// Links are the private links a start or failure notice carries.
type Links struct {
	// Lucarne and Cluster make the run link
	// (<lucarne>/runs/<cluster>/<namespace>/<Task uid>, run_link.run_url).
	Lucarne, Cluster, Namespace string
	// Sillage and VikunjaWeb make the activity link
	// (<sillage>/task/<Vikunja host>/<task id>, sillage_story_url).
	Sillage, VikunjaWeb string
}

// Run is the run's Lucarne link, "" without a base, a cluster or a uid.
func (l Links) Run(uid string) string {
	if l.Lucarne == "" || l.Cluster == "" || uid == "" {
		return ""
	}
	parts := []string{strings.TrimRight(l.Lucarne, "/"), "runs", url.PathEscape(l.Cluster),
		url.PathEscape(l.Namespace), url.PathEscape(uid)}
	return strings.Join(parts, "/")
}

// Activity is the task's Sillage story link, "" without a base.
func (l Links) Activity(task int64) string {
	u, err := url.Parse(l.VikunjaWeb)
	if l.Sillage == "" || err != nil || u.Hostname() == "" {
		return ""
	}
	return fmt.Sprintf("%s/task/%s/%d", strings.TrimRight(l.Sillage, "/"), url.PathEscape(u.Hostname()), task)
}

func (e *Executor) trusted(ctx context.Context, task int64) ([]event.TaskComment, error) {
	all, err := e.comments(ctx, task)
	if err != nil {
		return nil, err
	}
	return notice.Trusted(all, e.Policy.VikunjaServiceUser), nil
}

// comments is every comment on the task, whoever wrote it.
func (e *Executor) comments(ctx context.Context, task int64) ([]event.TaskComment, error) {
	cs, err := e.W.Comments(ctx, task)
	if err != nil {
		return nil, err
	}
	out := make([]event.TaskComment, len(cs))
	for i, c := range cs {
		out[i] = event.TaskComment{ID: c.ID, Author: c.Author.Username, Body: c.Comment}
	}
	return out, nil
}

// legacyPosted reports a notice of the same intent already on the task,
// posted by Gordon's user before Gordon kept action markers, or by the
// legacy script it replaces (the chain's notify_once, the start
// announcement of that Task).
func (e *Executor) legacyPosted(a action.Action, body string) bool {
	switch a.Value {
	case notice.Start:
		return notice.HasKind(body, notice.Start, a.Detail)
	case notice.ChainStarted, notice.ChainWaiting, notice.ChainStopped:
		sub, err := strconv.ParseInt(a.Detail, 10, 64)
		return err == nil && notice.AboutTask(body, a.Value, e.Policy.VikunjaWebURL, sub)
	case notice.ChainNoAgent:
		return notice.HasKind(body, a.Value, "")
	case notice.ChainDone: // a closed and a Review chain-done are distinct
		return notice.HasKind(body, a.Value, "") && notice.DoneClosed(body) == (a.Detail == notice.ChainClosed)
	case notice.Restart:
		return notice.HasKind(body, notice.Restart, a.Detail)
	case notice.RestartGaveUp:
		return notice.GaveUpPosted(body, a.Detail)
	case notice.Ready, notice.RoundLimit, notice.ChecksMissing, notice.MergeRefused:
		h, err := notice.ParseHead(a.Detail)
		return err == nil && notice.HeadPosted(body, a.Value, h)
	case notice.PROpen, notice.Merged:
		url, err := notice.PRURL(a.Detail)
		if err != nil {
			return false
		}
		if a.Value == notice.PROpen {
			return notice.PROpenPosted(body, url)
		}
		return notice.MergedPosted(body, url)
	}
	return false
}

func (e *Executor) noticeApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	all, err := e.comments(ctx, id)
	if err != nil {
		return false, err
	}
	marker := notice.ActionMarker(a.Key)
	if slices.ContainsFunc(notice.Trusted(all, e.Policy.VikunjaServiceUser), func(c event.TaskComment) bool {
		return strings.Contains(c.Body, marker) || e.legacyPosted(a, c.Body)
	}) {
		return true, nil
	}
	if a.Value == notice.MergeSteps { // nothing left to repost is done
		_, pending := e.pendingMergeSteps(all)
		return !pending, nil
	}
	return false, nil
}

// heldNotice reports a hold notice whose run is still held: one that
// started or stopped before its notice was posted gets none.
func (e *Executor) heldNotice(ctx context.Context, a action.Action) (bool, error) {
	h, err := notice.ParseHold(a.Detail)
	if err != nil {
		return false, worker.Permanent(err)
	}
	return e.held(ctx, h.Run)
}

// noticeLockTimeout bounds the check and the post held under a notice's
// target lock, so a slow Vikunja cannot keep the lock's pool connection
// idle in its transaction for longer. A post cut short is ambiguous and
// recovered by its marker.
const noticeLockTimeout = time.Minute

// postNotice renders the notice, then, holding the target lock, checks
// again that it is missing and posts it with its action marker. The
// render (the run's row, the subtasks of a done chain) happens before the
// lock: the lock's transaction holds a pool connection, and a read needing
// a second one while every connection is so held would wait for ever.
func (e *Executor) postNotice(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	if a.Value == notice.Queued {
		if held, err := e.heldNotice(ctx, a); err != nil || !held {
			return err
		}
	}
	text, err := e.render(ctx, a, id)
	if err != nil || text == "" { // "": no after-merge steps to repost
		return err
	}
	text += notice.ActionMarker(a.Key)
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	return e.Lock.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
		if done, err := e.noticeApplied(ctx, a); err != nil || done {
			return err
		}
		_, err := e.W.Comment(ctx, id, text)
		return err
	})
}

// render is the notice's text.
func (e *Executor) render(ctx context.Context, a action.Action, task int64) (string, error) {
	p := e.Policy
	switch a.Value {
	case notice.Start:
		return e.startText(ctx, a.Detail, task)
	case notice.Unanswered:
		return e.unansweredText(ctx, a.Detail, task)
	case notice.Stop:
		t, err := e.W.Task(ctx, task)
		if err != nil {
			return "", err
		}
		note := ""
		if hasLabel(t, p.InProgressLabel) {
			note = notice.LabelKeptNote(p.InProgressLabel)
		}
		return notice.StopText(p.BacklogBucket, p.DoingBucket, strings.Split(a.Detail, ","), note), nil
	case notice.Failed:
		return e.failedText(ctx, a.Detail)
	case notice.PROpen, notice.Merged:
		return e.pullRequestText(a)
	case notice.MergeSteps:
		return e.mergeStepsText(ctx, a, task)
	case notice.StepsWaiting, notice.StepsFailed, notice.StepsDone:
		// The decision rendered it from the steps it saw.
		return a.Detail, nil
	case notice.Ready, notice.RoundLimit, notice.ChecksMissing, notice.MergeRefused:
		return e.readinessText(a)
	case notice.Restart:
		return e.restartText(ctx, a.Detail)
	case notice.RestartGaveUp:
		lt, err := e.limitType(ctx, a.Detail)
		return notice.GaveUpText(a.Detail, lt, e.maxRestarts()), err
	case notice.DoingUnassigned:
		return notice.Unassigned{DoingBucket: p.DoingBucket, NoAgentLabel: p.NoAgentLabel, AgentUsers: e.Agents}.Text(), nil
	case notice.BlockerWait:
		return e.blockedText(ctx, task)
	case notice.Queued:
		h, err := notice.ParseHold(a.Detail)
		if err != nil {
			return "", worker.Permanent(err)
		}
		return notice.QueuedText(h, p.QueuedLabel), nil
	}
	return e.chainText(ctx, a, task)
}

// blockedText is the blocker-wait notice from the task's fresh
// blockers: "" (nothing to post) once it is done, left Doing, or none is
// open.
func (e *Executor) blockedText(ctx context.Context, task int64) (string, error) {
	t, err := e.W.Task(ctx, task)
	if err != nil || t.Done || !inBucket(t, e.Policy.DoingBucket) {
		return "", err
	}
	var open []event.Task
	for _, b := range t.RelatedTasks[relationBlocked] {
		if !b.Done {
			open = append(open, event.Task{ID: b.ID, Title: b.Title, Index: b.Index})
		}
	}
	if len(open) == 0 {
		return "", nil
	}
	return notice.Blocked{Web: e.Policy.VikunjaWebURL, DoingBucket: e.Policy.DoingBucket, Blockers: open}.Text(), nil
}

// relationBlocked is Vikunja's relation kind of the tasks blocking one.
const relationBlocked = "blocked"

var followUps = []run.Family{run.VikunjaFollowUp, run.VikunjaFollowUpAnswer, run.VikunjaFollowUpDiscuss}

func (e *Executor) startText(ctx context.Context, name string, task int64) (string, error) {
	r, err := e.Runs.RunInfo(ctx, name)
	if err != nil {
		return "", err
	}
	s := notice.StartInfo{Task: name, Model: r.Model, Effort: r.Effort,
		FollowUp: slices.Contains(followUps, r.Family),
		Discuss:  r.Family == run.VikunjaDiscuss || r.Family == run.VikunjaFollowUpDiscuss,
		RunURL:   e.Links.Run(r.TaskUID), ActivityURL: e.Links.Activity(task)}
	if r.Family == run.VikunjaFollowUpDiscuss {
		s.SourceComment = r.Identity.CommentID
	}
	if !e.VerboseStart {
		return notice.StartLinkText(s), nil
	}
	return notice.StartText(s), nil
}

func (e *Executor) unansweredText(ctx context.Context, detail string, task int64) (string, error) {
	cs, reason, ok := strings.Cut(detail, ":")
	comment, err := strconv.ParseInt(cs, 10, 64)
	if !ok || err != nil {
		return "", worker.Permanent(fmt.Errorf("unanswered detail %q", detail))
	}
	t, err := e.W.Task(ctx, task)
	if err != nil {
		return "", err
	}
	var assigned []string
	for _, u := range t.Assignees {
		if slices.Contains(e.Agents, u.Username) {
			assigned = append(assigned, u.Username)
		}
	}
	item := notice.UnansweredReason(reason, e.Policy.NoAgentLabel, e.Agents, assigned)
	return notice.UnansweredText(e.Policy.Trigger, comment, []string{item}), nil
}

// pullRequestText is the pr-open or merged notice of the pull request
// the detail names (pr_open.py, merge_close.py).
func (e *Executor) pullRequestText(a action.Action) (string, error) {
	url, err := notice.PRURL(a.Detail)
	if err != nil {
		return "", worker.Permanent(fmt.Errorf("%s detail: %w", a.Value, err))
	}
	if a.Value == notice.PROpen {
		return notice.PROpenText(url, e.Policy.PRReadiness), nil
	}
	return notice.MergedText(url), nil
}

// readinessText is a readiness notice's text, from the head its detail
// names.
func (e *Executor) readinessText(a action.Action) (string, error) {
	h, err := notice.ParseHead(a.Detail)
	if err != nil {
		return "", worker.Permanent(err)
	}
	var text string
	switch a.Value {
	case notice.Ready:
		return notice.ReadyText(h), nil
	case notice.MergeRefused:
		return notice.MergeRefusedText(h), nil
	case notice.RoundLimit:
		text, err = notice.RoundLimitText(h)
	default:
		text, err = notice.ChecksMissingText(h, e.Policy.Readiness.MissingCheckMinutes)
	}
	if err != nil {
		return "", worker.Permanent(err)
	}
	return text, nil
}

func (e *Executor) failedText(ctx context.Context, name string) (string, error) {
	r, err := e.Runs.RunInfo(ctx, name)
	if err != nil {
		return "", err
	}
	msg := ""
	if e.Messages != nil {
		if msg, err = e.Messages(ctx, name); err != nil {
			return "", err
		}
	}
	return notice.FailedText(notice.FailedInfo{Task: name, Message: msg, InProgressLabel: e.Policy.InProgressLabel,
		ErrorLabel: e.Policy.AgentErrorLabel, Namespace: e.Namespace, FollowUp: slices.Contains(followUps, r.Family),
		RunURL: e.Links.Run(r.TaskUID)}), nil
}

// maxRestarts is the restarts a chain may take, the pass's default
// unless configured.
func (e *Executor) maxRestarts() int { return cmp.Or(e.MaxRestarts, restart.DefaultMaxRestarts) }

func (e *Executor) limitType(ctx context.Context, name string) (string, error) {
	if e.Limits == nil {
		return "", nil
	}
	return e.Limits(ctx, name)
}

// restartText is the restart notice of the restart run name: the Task it
// restarts is the run's previous attempt.
func (e *Executor) restartText(ctx context.Context, name string) (string, error) {
	r, err := e.Runs.RunInfo(ctx, name)
	if err != nil {
		return "", err
	}
	if r.Identity.Retry <= 0 {
		return "", worker.Permanent(fmt.Errorf("restart notice of %s, which restarts nothing", name))
	}
	prev := r.Identity
	prev.Retry--
	lt, err := e.limitType(ctx, prev.Name())
	if err != nil {
		return "", err
	}
	return notice.RestartText(notice.RestartInfo{Stopped: prev.Name(), Restart: name, LimitType: lt,
		Attempt: r.Identity.Retry, Max: e.maxRestarts(), RunURL: e.Links.Run(r.TaskUID)}), nil
}

func (e *Executor) chain() notice.Chain {
	p := e.Policy
	return notice.Chain{Web: p.VikunjaWebURL, StartBucket: p.DoingBucket, ReviewBucket: p.ReviewBucket,
		NoAgentLabel: p.NoAgentLabel, AgentUsers: e.Agents}
}

func eventTask(t Task) event.Task { return event.Task{ID: t.ID, Title: t.Title, Index: t.Index} }

func (e *Executor) chainText(ctx context.Context, a action.Action, parent int64) (string, error) {
	c := e.chain()
	switch a.Value {
	case notice.ChainNoAgent:
		return c.NoAgentText(), nil
	case notice.ChainDone:
		return e.doneText(ctx, parent, a.Detail == notice.ChainClosed)
	case notice.ChainStarted, notice.ChainWaiting, notice.ChainStopped:
	default:
		return "", worker.Permanent(fmt.Errorf("no text for notice kind %q", a.Value))
	}
	sub, err := strconv.ParseInt(a.Detail, 10, 64)
	if err != nil {
		return "", worker.Permanent(fmt.Errorf("%s detail %q", a.Value, a.Detail))
	}
	t, err := e.W.Task(ctx, sub)
	if err != nil {
		return "", err
	}
	switch a.Value {
	case notice.ChainWaiting:
		return c.WaitingText(eventTask(t)), nil
	case notice.ChainStopped:
		return c.StoppedText(eventTask(t)), nil
	}
	agent := ""
	if i := slices.IndexFunc(t.Assignees, func(u User) bool { return slices.Contains(e.Agents, u.Username) }); i >= 0 {
		agent = t.Assignees[i].Username
	}
	return c.StartedText(eventTask(t), agent, hasLabel(t, e.Policy.ChainLabel)), nil
}

// doneText lists the PRs the subtasks' merge notices (and nested chains'
// done notices) name, in chain order.
func (e *Executor) doneText(ctx context.Context, parent int64, closed bool) (string, error) {
	pt, err := e.W.Task(ctx, parent)
	if err != nil {
		return "", err
	}
	var subs []Task
	for _, rel := range pt.RelatedTasks["subtask"] {
		t, err := e.W.Task(ctx, rel.ID)
		if err != nil {
			return "", err
		}
		subs = append(subs, t)
	}
	slices.SortFunc(subs, func(a, b Task) int { return cmp.Or(cmp.Compare(a.Index, b.Index), cmp.Compare(a.ID, b.ID)) })
	var comments [][]event.TaskComment
	for _, t := range subs {
		cs, err := e.trusted(ctx, t.ID)
		if err != nil {
			return "", err
		}
		comments = append(comments, cs)
	}
	return e.chain().DoneText(notice.MergedPRs(comments, e.Policy.VikunjaServiceUser), closed), nil
}
