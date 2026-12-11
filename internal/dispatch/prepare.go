package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

// CommentReader reads a Vikunja task's comments as raw JSON, reading no
// more than maxBytes of them.
type CommentReader interface {
	Comments(ctx context.Context, taskID int64, maxBytes int) (json.RawMessage, error)
}

// TranscriptReader reads the end of a Vikunja task's transcript
// (store.Store.RecentTranscript).
type TranscriptReader interface {
	RecentTranscript(ctx context.Context, vikunjaID int64, exclude []string, limit int) (store.RecentTranscript, error)
}

// BriefReader reads the title and description of a Vikunja task's row
// (store.Store.TaskBriefByVikunjaID).
type BriefReader interface {
	TaskBriefByVikunjaID(ctx context.Context, vikunjaID int64) (store.TaskBrief, error)
}

// Preparer builds the Task of every run a decision dispatches.
type Preparer struct {
	Builder  Builder
	Comments CommentReader
	// Transcripts reads the transcript a Vikunja run's prompt quotes;
	// without it the prompt says the transcript could not be read.
	Transcripts TranscriptReader
	// Briefs reads the title and description a Vikunja run's prompt
	// quotes from the task's row; without it, or without a description
	// on the row, the prompt quotes the fresh Vikunja task's.
	Briefs BriefReader
}

// Prepare sets each run's Task. A family one of whose runs cannot be
// built is a reject naming why, with no run and no write, as a profile
// refusal is: half a family is never submitted. A decision left with no
// run does not make its task running either (notRunning).
func (p Preparer) Prepare(ctx context.Context, inboxID int64, ev event.Event, st route.State, dec *route.Decision) {
	comments, fetched, rejected := "", false, false
	transcripts := map[int64]string{}
	briefs := map[int64]*store.TaskBrief{}
	for i := range dec.Families {
		fd := &dec.Families[i]
		for j := range fd.Runs {
			rn := &fd.Runs[j]
			in := Input{Run: *rn, Event: ev, State: st, InboxID: inboxID}
			if vikunjaFamily(rn.Identity.Family) {
				if p.Builder.Config.Comments && !fetched {
					comments, fetched = p.comments(ctx, rn.Identity.TaskID), true
				}
				task := rn.Identity.TaskID
				if _, ok := transcripts[task]; !ok {
					transcripts[task], briefs[task] = p.transcript(ctx, task, ev), p.brief(ctx, task)
				}
				in.Comments, in.Transcript, in.Brief = comments, transcripts[task], briefs[task]
			}
			t, err := p.Builder.Build(in)
			if err != nil {
				reject(fd, err)
				rejected = true
				break
			}
			rn.Task = &t
		}
	}
	if len(dec.Families) > 0 {
		dec.Outcome = route.Overall(dec.Families)
	}
	// unwoken first: a refused wake leaves its task waiting on the owner,
	// a change notRunning then has no reason to drop.
	unwoken(dec)
	if rejected {
		notRunning(dec)
	}
}

// unwoken leaves a task whose wake run cannot be built waiting on the
// owner (its results notice is posted by its own family), not running
// with no run.
func unwoken(dec *route.Decision) {
	for _, fd := range dec.Families {
		if slices.Contains(run.WakeFamilies, fd.Family) && fd.Outcome == route.Reject && dec.StatusChange != nil {
			dec.StatusChange = &route.StatusChange{TaskID: dec.StatusChange.TaskID, Status: route.StatusWaitingOnYou,
				From: []string{route.StatusQueued, route.StatusRunning}}
		}
	}
}

// notRunning drops the decision's change of its task to running once no
// family is left with a run: the router set it for the run it dispatched,
// and a task shown running with nothing started would wait forever.
func notRunning(dec *route.Decision) {
	if dec.StatusChange == nil || dec.StatusChange.Status != route.StatusRunning {
		return
	}
	for _, fd := range dec.Families {
		if len(fd.Runs) > 0 {
			return
		}
	}
	dec.StatusChange = nil
}

// comments reads the task's comments; "" when the read fails or the
// answer is over the cap, as a failed legacy fetch (failurePolicy
// Ignore): the prompts tell the agent to read them itself.
func (p Preparer) comments(ctx context.Context, taskID int64) string {
	if p.Comments == nil {
		return ""
	}
	limit := p.Builder.Config.commentsMax()
	raw, err := p.Comments.Comments(ctx, taskID, limit)
	if err != nil || len(raw) > limit {
		return ""
	}
	return string(raw)
}

// transcript renders the end of the task's transcript, leaving out the
// entry of the delivery being decided (an earlier attempt's decision may
// have recorded it): the prompt quotes that event on its own. A failed
// read renders transcript.NoteUnavailable.
func (p Preparer) transcript(ctx context.Context, taskID int64, ev event.Event) string {
	if p.Transcripts == nil {
		return transcript.NoteUnavailable
	}
	var exclude []string
	for _, k := range []string{ev.DeliveryKey, ev.RequestKey} {
		if k != "" {
			exclude = append(exclude, k)
		}
	}
	t, err := p.Transcripts.RecentTranscript(ctx, taskID, exclude, TranscriptEntryLimit)
	if err != nil {
		return transcript.NoteUnavailable
	}
	return transcript.Prompt(t, p.Builder.Config.transcriptMax())
}

func reject(fd *route.FamilyDecision, err error) {
	code := CodeTemplate
	var e *Error
	if errors.As(err, &e) {
		code = e.Code
	}
	fd.Outcome, fd.Reason, fd.Runs, fd.Actions = route.Reject, ReasonPrefix+code, nil, nil
}

// brief reads the title and description of the task's row; nil without a
// reader, when the read fails, or while the row has no description: the
// prompt then quotes the fresh Vikunja task, as before Gordon held them.
func (p Preparer) brief(ctx context.Context, taskID int64) *store.TaskBrief {
	if p.Briefs == nil {
		return nil
	}
	b, err := p.Briefs.TaskBriefByVikunjaID(ctx, taskID)
	if err != nil || !b.Description.Set {
		return nil
	}
	return &b
}
