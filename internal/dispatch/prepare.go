package dispatch

import (
	"context"
	"errors"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

// TranscriptReader reads the end of a task's transcript
// (store.Store.RecentTranscript).
type TranscriptReader interface {
	RecentTranscript(ctx context.Context, taskID int64, exclude []string, limit int) (store.RecentTranscript, error)
}

// BriefReader reads the title and description of the task row of a
// Gordon id (store.Store.TaskBriefByKey).
type BriefReader interface {
	TaskBriefByKey(ctx context.Context, key int64) (store.TaskBrief, error)
}

// Preparer builds the Task of every run a decision dispatches.
type Preparer struct {
	Builder Builder
	// Transcripts reads the transcript a task run's prompt quotes;
	// without it the prompt says the transcript could not be read.
	Transcripts TranscriptReader
	// Briefs reads the title and description a task run's prompt
	// quotes from the task's row; without it, or without a description
	// on the row, the prompt quotes the fresh task's.
	Briefs BriefReader
}

// Prepare sets each run's Task: a restart command's run copies the
// failed run's (route.Run.RestartOf), as the generation of inboxID;
// every other run's is built. A family one of whose runs cannot be
// built is a reject naming why, with no run and no write, as a profile
// refusal is: half a family is never submitted. A decision left with no
// run does not make its task running either (notRunning).
func (p Preparer) Prepare(ctx context.Context, inboxID int64, ev event.Event, st route.State, dec *route.Decision) {
	rejected := false
	transcripts := map[int64]string{}
	briefs := map[int64]*store.TaskBrief{}
	for i := range dec.Families {
		fd := &dec.Families[i]
		for j := range fd.Runs {
			rn := &fd.Runs[j]
			if rn.RestartOf != nil {
				t := Regenerated(RestartTask(*rn.RestartOf, rn.Name, rn.Identity.Retry), inboxID)
				rn.Task = &t
				continue
			}
			in := Input{Run: *rn, Event: ev, State: st, InboxID: inboxID}
			if quotesTask(rn.Identity.Family) {
				task := rn.Identity.TaskID
				if _, ok := transcripts[task]; !ok {
					transcripts[task], briefs[task] = p.transcript(ctx, task, ev, st, *dec, rn.Identity.Family), p.brief(ctx, task)
				}
				in.Transcript, in.Brief = transcripts[task], briefs[task]
			}
			t, prof, err := p.Builder.BuildRun(in)
			if err != nil {
				reject(fd, err)
				rejected = true
				break
			}
			rn.Task, rn.Profile = &t, prof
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

// transcript renders the end of the task's transcript, leaving out the
// entry of the delivery being decided (an earlier attempt's decision may
// have recorded it): the prompt quotes that event on its own. The one
// exception is the implementation run a do started (route.Router.cmdDo):
// its prompt quotes the description, so the message is the transcript's
// newest entry. The entry is not recorded yet when the run is prepared
// (the worker records the decision's transcript after), so it is
// rendered from the delivery itself, as transcript.Of records it, on
// every attempt. A failed read renders transcript.NoteUnavailable.
func (p Preparer) transcript(ctx context.Context, taskID int64, ev event.Event, st route.State, dec route.Decision,
	family run.Family) string {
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
	if startedByDo(ev, family) {
		if m, ok := p.doMessage(taskID, ev, st, dec); ok {
			t.Entries = append(t.Entries, m)
		}
	}
	return transcript.Prompt(t, p.Builder.Config.transcriptMax())
}

// startedByDo reports the implementation run a do on a task not started
// decided (route.Router.cmdDo).
func startedByDo(ev event.Event, family run.Family) bool {
	return family == run.TaskImplement && ev.Command != nil && ev.Command.Name == event.CommandDo
}

// doMessage is the do's owner_message entry on task taskID as the
// decision records it (transcript.Of: the owner's, or an ask's relay for
// the owner), at the delivery's received time; false when the decision
// records none on that task.
func (p Preparer) doMessage(taskID int64, ev event.Event, st route.State, dec route.Decision) (store.TranscriptRecord, bool) {
	for _, e := range transcript.Of(p.Builder.Routing, ev, st, dec).Entries {
		if e.TaskID == taskID && e.Kind == store.KindOwnerMessage {
			return store.TranscriptRecord{At: ev.ReceivedAt, Source: e.Source, Kind: e.Kind, Author: e.Author,
				Detail: e.Detail, Ref: e.Ref, Body: e.Body, Key: e.Key}, true
		}
	}
	return store.TranscriptRecord{}, false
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
// prompt then quotes the fresh task, as before Gordon held them.
func (p Preparer) brief(ctx context.Context, taskID int64) *store.TaskBrief {
	if p.Briefs == nil {
		return nil
	}
	b, err := p.Briefs.TaskBriefByKey(ctx, taskID)
	if err != nil || !b.Description.Set {
		return nil
	}
	return &b
}
