package worker

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
)

// TaskReader reads a fresh task by its Gordon id.
type TaskReader interface {
	Task(ctx context.Context, id int64) (event.Task, error)
}

// ThreadReader reads the messages on a task's thread, Gordon's
// notices among them (transcript.Thread).
type ThreadReader interface {
	TaskComments(ctx context.Context, id int64) ([]event.TaskComment, error)
}

// PullRequestReader reads a fresh GitHub pull request.
type PullRequestReader interface {
	PullRequest(ctx context.Context, repo string, number int, withFiles bool) (event.PullRequest, error)
}

// HistoryReader reads what the review-round caps count: a pull request's
// reviews and conversation comments.
type HistoryReader interface {
	History(ctx context.Context, repo string, number int) ([]event.Review, []event.IssueComment, error)
}

// BranchReader reads a branch's head and the files changed since a
// commit (upstream.GitHub.BranchSince).
type BranchReader interface {
	BranchSince(ctx context.Context, repo, branch, base string) (head string, files []string, truncated bool, err error)
}

// ReviewReader reads whether a submitted review has inline comments
// (upstream.GitHub.ReviewHasComments).
type ReviewReader interface {
	ReviewHasComments(ctx context.Context, repo string, number int, review int64) (bool, error)
}

// errNoReviews is a review read with no reader configured.
var errNoReviews = errors.New("no review reader")

// errNoThread is a thread read with no reader configured.
var errNoThread = errors.New("no task thread reader")

// taskComments reads the messages on task id's thread.
func (s StateReader) taskComments(ctx context.Context, id int64) ([]event.TaskComment, error) {
	if s.Thread == nil {
		return nil, errNoThread
	}
	return s.Thread.TaskComments(ctx, id)
}

// errNoHistory is a history read with no reader configured.
var errNoHistory = errors.New("no pull-request history reader")

// StateReader reads the fresh upstream state a delivery's decision needs:
// only what the router would read (route.Router.Reads), so a delivery the
// router refuses before looking at the state (an unconfigured repository,
// a comment by someone other than the owner) or an owner request already
// handled costs no API call. A failed read leaves that part of the state
// nil, which the router answers with retry.
type StateReader struct {
	Config profile.Config
	Tasks  TaskReader
	// Thread reads a task's messages, for a chain's, a readiness
	// verdict's and a merge's notices.
	Thread  ThreadReader
	PRs     PullRequestReader
	History HistoryReader
	// Readiness reads the PR readiness state.
	Readiness Readiness
	// Branches reads a push-trigger rule's branch for a catch-up.
	Branches BranchReader
	// Reviews reads an owner's bodyless review's inline comments.
	Reviews ReviewReader
	// TaskPRs finds a re-review command's pull request; Defaults reads a
	// start command's project default agent.
	TaskPRs  TaskPullRequests
	Defaults ProjectDefaults
	// Linked reads a pull request's linked task row and its project's
	// default agent, for the runs on a pull request (Reads.LinkedTask).
	Linked LinkedTasks
	// Resources reads the fresh task's row's cores and memory choices
	// whenever the task is read (nil: none are read, and its runs take
	// their labels alone).
	Resources TaskResourceReader
	// Relations reads whether a set-relation's new parent or blocker
	// would close a cycle.
	Relations RelationPaths
	// Steps reads a task's post-merge steps (nil: none are read, as if
	// the task had none); Syncs whether the ArgoCD Application its next
	// step waits for synced the merge commit (nil: such a step's
	// decision is retried).
	Steps StepsReader
	Syncs SyncReader
	// PRFiles records each agent pull request read and reads a
	// readiness task's siblings (nil: neither, no sibling holds a merge).
	PRFiles PullRequestFiles
	// BaseUpdates reads whether a synchronize's head is Gordon's branch
	// update (nil: never, so every push is reviewed).
	BaseUpdates BaseUpdateReader
	// Log logs what a read ignores (a linked task of another project);
	// nil discards it.
	Log *slog.Logger
	// Drafts takes each fresh pull request read into Gordon's draft
	// records (nil: none kept); Now is the clock of those reads and of
	// the accounts' end dates (nil: time.Now).
	Drafts DraftRecords
	Now    func() time.Time
	// Accounts reads the subscription accounts' settings, with a task
	// row's or a linked task's account choice and a create-task's
	// defaults (nil: every account is offered).
	Accounts AccountSettingsReader
	// Subtasks reads a task's agent-created subtasks and fired wakes
	// (nil: a decision that needs them is retried).
	Subtasks AgentSubtaskReader
	// Plans reads a task's plan for a plan command (nil: such a command
	// is retried).
	Plans PlanReader
	// Planning reads a task's planning for the commands that decide on
	// it (nil: a planning command is retried).
	Planning PlanningReader
	// Builds is the image catalogue the router routes pushes against
	// (nil: image builds off, no push's net change is read); Changes
	// reads a push's net change for the images' file patterns (nil:
	// unknown, so every image of the push is built).
	Builds  buildrequest.Catalog
	Changes PushChangeReader
	// ImageBuilds reads a cancel-build's build (nil: its decision is
	// retried).
	ImageBuilds BuildReader
	// Latest reads a restart's latest run of its task (nil: its
	// decision is retried).
	Latest LatestRuns
}

// errNoBranches is a catch-up read with no branch reader configured.
var errNoBranches = errors.New("no branch reader")

// Read returns the state and the reads' errors, joined. led answers
// whether an owner request was already handled.
func (s StateReader) Read(ctx context.Context, ev event.Event, led route.Ledger) (route.State, error) {
	var st route.State
	need := route.Router{Config: s.Config, Builds: s.Builds}.Reads(ev)
	if need.OwnerRequest && ev.RequestKey != "" && led.HandledRequest(ev.RequestKey) {
		return st, nil
	}
	errs := s.readPRState(ctx, ev, need, &st)
	errs = append(errs, s.readTaskState(ctx, ev, need, led, &st)...)
	if need.PushChanges {
		s.readPushChanges(ctx, ev, &st)
	}
	if need.Build != "" {
		errs = append(errs, s.readBuild(ctx, need.Build, &st))
	}
	return st, errors.Join(errs...)
}

// readPRState reads the event's pull request and what hangs off it into
// st, returning the reads' errors.
func (s StateReader) readPRState(ctx context.Context, ev event.Event, need route.Reads, st *route.State) []error {
	var errs []error
	if need.PullRequest {
		gh := ev.GitHub
		if p, err := s.PRs.PullRequest(ctx, gh.Repository, gh.PullRequest.Number, need.Files); err != nil {
			errs = append(errs, err)
		} else {
			st.PullRequest = &p
			errs = append(errs, s.recordPR(ctx, p, need.Files))
		}
	}
	if need.BaseUpdate {
		errs = append(errs, s.readBaseUpdate(ctx, st))
	}
	if need.LinkedTask != "" && st.PullRequest != nil {
		errs = append(errs, s.readPRTask(ctx, need.LinkedTask, st))
	}
	if st.PRTask != nil {
		errs = append(errs, s.readOffAccounts(ctx, st))
	}
	if need.History {
		errs = append(errs, s.readHistory(ctx, ev, st))
	}
	// Only on a fresh agent PR: on any other the router ignores the
	// review without the read, whose failure would retry it.
	if need.ReviewInline && st.PullRequest != nil && (route.Router{Config: s.Config}).AgentPR(*st.PullRequest) {
		errs = append(errs, s.readReviewInline(ctx, ev, st))
	}
	if need.Readiness {
		errs = append(errs, s.readReadiness(ctx, ev, st))
	}
	return errs
}

// readTaskState reads the event's task and what hangs off it into st,
// returning the reads' errors.
func (s StateReader) readTaskState(ctx context.Context, ev event.Event, need route.Reads, led route.Ledger,
	st *route.State) []error {
	var errs []error
	if need.Task != 0 || need.Branch.ID != 0 {
		if t, err := s.readTask(ctx, need); err != nil {
			errs = append(errs, err)
		} else {
			st.Task = &t
		}
	}
	if s.Resources != nil && st.Task != nil {
		errs = append(errs, s.readTaskResources(ctx, st))
	}
	if st.TaskResources != nil {
		errs = append(errs, s.readOffAccounts(ctx, st))
	}
	if (need.TaskPullRequest || need.ProjectDefaults || need.AskAgents || need.RelationCycle || need.Thread) &&
		st.Task != nil {
		errs = append(errs, s.readCommand(ctx, need, ev, st))
	}
	if need.NewTaskDefaults {
		errs = append(errs, s.readNewTaskDefaults(ctx, ev.Command.Project, st))
	}
	return append(errs, s.readTaskRelated(ctx, ev, need, led, st)...)
}

// readTaskRelated reads the task's steps, runs, parents, chain, subtasks
// and push head into st, returning the reads' errors. Each read checks
// the task again: a failed steps or chain read leaves it unread.
func (s StateReader) readTaskRelated(ctx context.Context, ev event.Event, need route.Reads, led route.Ledger,
	st *route.State) []error {
	var errs []error
	if need.Steps && st.Task != nil {
		errs = append(errs, s.readSteps(ctx, st))
	}
	if need.LatestRun && st.Task != nil {
		errs = append(errs, s.readLatestRun(ctx, st))
	}
	if need.Plan > 0 && st.Task != nil {
		errs = append(errs, s.readPlan(ctx, need.Plan, st))
	}
	if need.Planning && st.Task != nil {
		planning := ev.Command != nil && slices.Contains(event.PlanningCommands, ev.Command.Name)
		errs = append(errs, s.readPlanning(ctx, planning, st))
	}
	if need.Parents && st.Task != nil {
		errs = append(errs, s.readParents(ctx, st))
	}
	if need.Chain && st.Task != nil && (route.Router{Config: s.Config}).ChainTask(*st.Task, led) {
		errs = append(errs, s.readChain(ctx, st))
	}
	// After every read of the task and its subtasks: see
	// readAgentSubtasks for why the order matters.
	if (need.AgentSubtasks || need.Wake || need.SubtaskDefaults) && st.Task != nil && s.configured(st.Task) {
		errs = append(errs, s.readAgentSubtasks(ctx, ev, need, st))
	}
	if need.PushCatchUp && st.Task != nil && (route.Router{Config: s.Config}).CatchUpTask(*st.Task) {
		errs = append(errs, s.readPushHead(ctx, st))
	}
	return errs
}

// readPushHead reads the branch of the rule that created the done task,
// since the commit the task recorded; a failure leaves it unread, which
// the router answers with retry.
func (s StateReader) readPushHead(ctx context.Context, st *route.State) error {
	if s.Branches == nil {
		return errNoBranches
	}
	rule, mark, _ := route.Router{Config: s.Config}.PushTaskMark(*st.Task)
	head, files, truncated, err := s.Branches.BranchSince(ctx, rule.Repository, rule.Branch, mark.SHA)
	if err != nil {
		return err
	}
	st.PushHead = &route.PushHead{SHA: head, Files: files, Truncated: truncated}
	return nil
}

func (s StateReader) readParents(ctx context.Context, st *route.State) error {
	parents, err := s.readRelated(ctx, st.Task.Relations.Parents)
	if err != nil {
		return err
	}
	st.Parents, st.ParentsRead = parents, true
	return nil
}

func (s StateReader) readRelated(ctx context.Context, rels []event.Related) ([]event.Task, error) {
	tasks := make([]event.Task, len(rels))
	for i, rel := range rels {
		t, err := s.Tasks.Task(ctx, rel.ID)
		if err != nil {
			return nil, err
		}
		tasks[i] = t
	}
	return tasks, nil
}

// readHistory reads the pull request's reviews and comments; a failure
// leaves the history unread, which the router answers with retry.
func (s StateReader) readHistory(ctx context.Context, ev event.Event, st *route.State) error {
	if s.History == nil {
		return errNoHistory
	}
	gh := ev.GitHub
	reviews, comments, err := s.History.History(ctx, gh.Repository, gh.PullRequest.Number)
	if err != nil {
		return err
	}
	st.History = &route.PRHistory{Reviews: reviews, Comments: comments}
	return nil
}

// readReviewInline reads whether the event's review has inline
// comments; a failure leaves it unread, which the router answers with
// retry.
func (s StateReader) readReviewInline(ctx context.Context, ev event.Event, st *route.State) error {
	if s.Reviews == nil {
		return errNoReviews
	}
	gh := ev.GitHub
	inline, err := s.Reviews.ReviewHasComments(ctx, gh.Repository, gh.PullRequest.Number, gh.CommentID)
	if err != nil {
		return err
	}
	st.ReviewInline = &inline
	return nil
}

// chainReadFanOut bounds the subtask reads of one chain decision in
// flight at once, so a long chain fits the read deadline without one
// decision taking every upstream slot.
const chainReadFanOut = 4

// readChain reads a chain task's subtasks and comments. Any failure
// leaves the task unread: a chain decided on part of its subtasks could
// start one out of order, so the router answers retry instead.
func (s StateReader) readChain(ctx context.Context, st *route.State) error {
	t := st.Task
	subs, err := s.readSubtasks(ctx, t.Relations.Subtasks)
	if err != nil {
		st.Task = nil
		return err
	}
	comments, err := s.taskComments(ctx, t.ID)
	if err != nil {
		st.Task = nil
		return err
	}
	st.Subtasks, st.Comments = subs, comments
	return nil
}

// readSubtasks reads the subtasks concurrently, at most chainReadFanOut
// at a time, in relation order; the errors are joined.
func (s StateReader) readSubtasks(ctx context.Context, rels []event.Related) ([]event.Task, error) {
	subs, errs := make([]event.Task, len(rels)), make([]error, len(rels))
	slots := make(chan struct{}, chainReadFanOut)
	var wg sync.WaitGroup
	for i, rel := range rels {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			subs[i], errs[i] = s.Tasks.Task(ctx, rel.ID)
		})
	}
	wg.Wait()
	return subs, errors.Join(errs...)
}
