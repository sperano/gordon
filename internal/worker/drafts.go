package worker

import (
	"context"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// DraftClearMargin is how much older than a pull request read a draft
// record must be for that read, finding the pull request ready, to clear
// it: longer than a read takes and any clock skew between the worker and
// the database, so a read racing Gordon's own conversion (the record
// written, the mutation not landed yet) leaves its record.
const DraftClearMargin = 2 * time.Minute

// DraftRecords applies a fresh pull request read to Gordon's draft
// records (store.Store.ObserveDraft).
type DraftRecords interface {
	ObserveDraft(ctx context.Context, o store.DraftObservation) error
}

// observeDraft applies the pull request just read to its draft record:
// merged or closed clears it, ready clears one older than the margin (the
// owner marked it ready by hand, so a later draft of theirs is never
// undone), and a draft still carrying the retired follow-up label is
// recorded as Gordon's (the previous release drafted it). Nothing without
// a record store.
func (s StateReader) observeDraft(ctx context.Context, pr event.PullRequest) error {
	if s.Drafts == nil || pr.Repository == "" || pr.Number <= 0 {
		return nil
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	return s.Drafts.ObserveDraft(ctx, store.DraftObservation{Repository: pr.Repository, Number: pr.Number,
		Open: route.PRStateOf(pr) == route.PRStateOpen, Draft: pr.Draft,
		Retired: pr.Draft && pr.HasLabel(route.RetiredFollowUpLabel), ClearBefore: now().Add(-DraftClearMargin)})
}
