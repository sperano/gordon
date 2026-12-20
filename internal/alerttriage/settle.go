package alerttriage

import (
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// Notice key prefixes of a batch's own notices: its summary once per
// triage run (a limit restart's retry is another run), its close once.
const (
	summaryKeyPrefix   = "gordon/alert-summary/"
	batchDoneKeyPrefix = "gordon/alert-batch-done/"
)

// settle plans the open batches: each links the triage tasks its run
// filed (created since the batch) or found open (created before it)
// for one of its causes, until it settles; once its run ended, with
// nothing left of it to create and no run of its task live, its summary
// is recorded. A succeeded run's summary settles it: a batch with no
// link closes then, and a settled one closes once every linked task is
// closed. A batch whose newest run failed stays open, its summary
// recorded, and settles if a retry of the run succeeds. A batch task
// carrying the no-agent label is the owner's: it settles but is not
// closed while it carries the label, and closes as above once it no
// longer does (a settled batch with no link left closes then too).
func (p *Planned) settle(s Settings, batches []store.AlertBatchState) {
	for _, b := range batches {
		p.settleBatch(s, b)
	}
}

func (p *Planned) settleBatch(s Settings, b store.AlertBatchState) {
	linked := slices.Clone(b.Linked)
	var outcomes []notice.AlertCauseOutcome
	if !b.Settled {
		outcomes = causeOutcomes(b)
		linked = p.link(b, linked)
	}
	if b.Live {
		return
	}
	if !b.Settled && b.Run != nil && b.Run.Finished && !b.FilingsPending {
		p.Notices = append(p.Notices, store.AlertNotice{Task: b.Task, Kind: notice.AlertSummary,
			Key:  summaryKeyPrefix + fmt.Sprintf("%d/%s", b.ID, b.Run.Name),
			Body: notice.AlertSummaryText(s.Web, b.Run.Failed, outcomes)})
		if b.Run.Failed {
			return
		}
		p.Settle = append(p.Settle, b.ID)
		b.Settled = true
	}
	if b.Settled && !held(s, b) && !slices.ContainsFunc(linked, func(t store.AlertTaskRef) bool { return !t.Closed }) {
		p.closeBatch(b, len(linked) == 0)
	}
}

// held reports a batch task carrying the no-agent label.
func held(s Settings, b store.AlertBatchState) bool {
	return s.NoAgentLabel != "" && slices.Contains(b.Labels, s.NoAgentLabel)
}

// link adds a link from the batch's task to each task its run filed or
// found open that is not linked yet, and returns the links with them.
func (p *Planned) link(b store.AlertBatchState, linked []store.AlertTaskRef) []store.AlertTaskRef {
	for _, f := range b.Found {
		if !counts(b, f) || slices.ContainsFunc(linked, func(t store.AlertTaskRef) bool { return t.ID == f.Task.ID }) {
			continue
		}
		p.Links = append(p.Links, store.AlertLink{Task: b.TaskID, Other: f.Task.ID})
		linked = append(linked, f.Task)
	}
	return linked
}

// counts reports a found task the batch's run filed (created at or
// after the batch, open or closed since) or found open (older, still
// open).
func counts(b store.AlertBatchState, f store.AlertFoundTask) bool {
	return filed(b, f) || !f.Task.Closed
}

func filed(b store.AlertBatchState, f store.AlertFoundTask) bool {
	return !f.CreatedAt.Before(b.CreatedAt)
}

// causeOutcomes is each cause's outcome, in the batch's order: the
// tasks filed for it, else the open ones found.
func causeOutcomes(b store.AlertBatchState) []notice.AlertCauseOutcome {
	out := make([]notice.AlertCauseOutcome, len(b.Causes))
	for i, c := range b.Causes {
		out[i].Cause = c
		for _, f := range b.Found {
			ref := notice.AlertBatchTask{ID: f.Task.ID, Project: f.Task.Project, Title: f.Task.Title}
			switch {
			case f.Cause != c:
			case filed(b, f):
				out[i].Filed = append(out[i].Filed, ref)
			case !f.Task.Closed:
				out[i].Open = append(out[i].Open, ref)
			}
		}
	}
	return out
}

// closeBatch closes the batch's task, after its notice.
func (p *Planned) closeBatch(b store.AlertBatchState, nothingFiled bool) {
	p.Notices = append(p.Notices, store.AlertNotice{Task: b.Task, Kind: notice.AlertBatchDone,
		Key: fmt.Sprintf("%s%d", batchDoneKeyPrefix, b.ID), Body: notice.AlertBatchDoneText(nothingFiled)})
	p.Close = append(p.Close, b.Task)
}
