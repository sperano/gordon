package buildqueue

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/sperano/gordon/internal/store"
)

// OutcomeKnown: SubmitNewHead found the request's SHA already pending,
// running, last built or cancelled for its key, or a pending branch-head
// row of the request's branch; nothing was queued.
const OutcomeKnown Outcome = "known"

// LastBuilt returns the key's latest finished build that needs no
// rebuild (store.BuiltStates: succeeded, superseded); found is false when
// the key has none.
func (s *Scheduler) LastBuilt(ctx context.Context, image, environment string) (b store.ImageBuild, found bool, err error) {
	b, err = locked(ctx, s.store, func(tx Tx) (store.ImageBuild, error) {
		var err error
		b, found, err = lastBuilt(ctx, tx, image, environment)
		return b, err
	})
	return b, found && err == nil, err
}

func lastBuilt(ctx context.Context, tx Tx, image, environment string) (store.ImageBuild, bool, error) {
	return foundRow(tx.LastBuilt(ctx, image, environment))
}

// foundRow turns store.ErrBuildNotFound into found false.
func foundRow(b store.ImageBuild, err error) (store.ImageBuild, bool, error) {
	switch {
	case errors.Is(err, store.ErrBuildNotFound):
		return store.ImageBuild{}, false, nil
	case err != nil:
		return store.ImageBuild{}, false, err
	}
	return b, true, nil
}

// SubmitNewHead is Submit for a branch-head request the reconcile ticker
// makes, unless knownHead finds the head known, in which case it returns
// that row with OutcomeKnown. The check and the submit share one locked
// transaction, so a build finishing in between cannot be missed.
func (s *Scheduler) SubmitNewHead(ctx context.Context, r Request) (store.ImageBuild, Outcome, error) {
	var outcome Outcome
	b, err := locked(ctx, s.store, func(tx Tx) (store.ImageBuild, error) {
		known, found, err := knownHead(ctx, tx, r)
		if err != nil || found {
			outcome = OutcomeKnown
			return known, err
		}
		var b store.ImageBuild
		b, outcome, err = s.submit(ctx, tx, r)
		return b, err
	})
	if err != nil {
		return store.ImageBuild{}, "", err
	}
	return b, outcome, nil
}

// knownHead finds, for r's key, a pending or running row of r.SHA, a
// pending branch-head row of r.Branch, the last built build when it is of
// r.SHA, else the latest cancelled build of r.SHA. A pending row of the
// branch is left alone whatever its SHA: the reconcile read the head
// before taking the lock, and merging it could undo a newer push; the
// next round queues the head once that row is built. A cancelled SHA
// stays cancelled until the branch moves.
func knownHead(ctx context.Context, tx Tx, r Request) (store.ImageBuild, bool, error) {
	k := key{r.Image, r.Environment}
	b, found, err := activeHead(ctx, tx, k, r.Branch, r.SHA)
	if err != nil || found {
		return b, found, err
	}
	last, found, err := lastBuilt(ctx, tx, k.image, k.environment)
	if err != nil {
		return store.ImageBuild{}, false, err
	}
	if found && last.SHA == r.SHA {
		return last, true, nil
	}
	return foundRow(tx.FindCancelled(ctx, k.image, k.environment, r.SHA))
}

// activeHead finds k's pending or running row of sha, else its pending
// branch-head row of branch.
func activeHead(ctx context.Context, tx Tx, k key, branch, sha string) (store.ImageBuild, bool, error) {
	active, err := tx.ListActive(ctx)
	if err != nil {
		return store.ImageBuild{}, false, err
	}
	var pending *store.ImageBuild
	for _, b := range active {
		switch {
		case keyOf(b) != k:
		case b.SHA == sha:
			return b, true, nil
		case pending == nil && b.Kind == store.BuildBranchHead && b.Branch == branch && isPending(b.State):
			pending = &b
		}
	}
	if pending != nil {
		return *pending, true, nil
	}
	return store.ImageBuild{}, false, nil
}

// headIDSHALength is how much of the SHA a branch-head request id keeps;
// headIDKeyLength how many hex digits of the key's hash follow it.
const (
	headIDSHALength = 12
	headIDKeyLength = 6
)

// HeadRequestID is the id of the branch-head request prefix (push,
// reconcile) makes for sha on the key (image, environment):
// "<prefix>-<first 12 of sha>-<first 6 hex of SHA-256(image NUL
// environment)>". One push can build several images, and ids are global,
// so the key's hash keeps them apart; a redelivery of the same push gets
// the same id, which Submit answers with the row it already made.
func HeadRequestID(prefix, image, environment, sha string) string {
	sum := sha256.Sum256([]byte(image + "\x00" + environment))
	return prefix + "-" + sha[:min(len(sha), headIDSHALength)] + "-" + hex.EncodeToString(sum[:])[:headIDKeyLength]
}
