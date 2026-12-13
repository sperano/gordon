package buildintake

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/store"
)

// Heads reads a branch's head commit: upstream.GitHub.BranchHead.
type Heads interface {
	BranchHead(ctx context.Context, repository, branch string) (string, error)
}

// NewHeads queues a head unless its key knows it:
// *buildqueue.Scheduler.
type NewHeads interface {
	SubmitNewHead(ctx context.Context, r buildqueue.Request) (store.ImageBuild, buildqueue.Outcome, error)
}

// Images lists the catalogue: *buildcatalog.Catalog.
type Images interface {
	Images() []buildcatalog.Image
}

// Reconciler is fonderie's reconcile ticker: it reads the head of every
// onPush branch of every image with onPush.coalesce and queues it as a
// branch-head build unless the key already has it pending, running, last
// built or cancelled, or has a pending build of the branch
// (buildqueue.Scheduler.SubmitNewHead). It catches what a lost push
// delivery missed, and the head that moved while a build ran. It does
// not apply onPush.filePatterns: every new head is built.
type Reconciler struct {
	Heads   Heads
	Queue   NewHeads
	Catalog Images
	Log     *slog.Logger
}

// Once reconciles every branch, in the catalogue's order. One branch's
// error does not stop the others; they are returned joined.
func (r *Reconciler) Once(ctx context.Context) error {
	var errs []error
	for _, img := range r.Catalog.Images() {
		if img.OnPush == nil || !img.OnPush.Coalesce {
			continue
		}
		for _, branch := range img.OnPush.Branches {
			if err := r.branch(ctx, img, branch); err != nil {
				errs = append(errs, fmt.Errorf("%s %s: %w", img.Name, branch, err))
			}
		}
	}
	return errors.Join(errs...)
}

func (r *Reconciler) branch(ctx context.Context, img buildcatalog.Image, branch string) error {
	sha, err := r.Heads.BranchHead(ctx, img.Repository, branch)
	if err != nil {
		return err
	}
	b, outcome, err := r.Queue.SubmitNewHead(ctx, Request(buildrequest.ReconcileRequest(img, branch, sha)))
	if err != nil {
		return err
	}
	if outcome == buildqueue.OutcomeCreated || outcome == buildqueue.OutcomeMerged {
		r.Log.Info("queued a branch head", "image", img.Name, "branch", branch, "sha", sha,
			"build", b.ID, "outcome", string(outcome))
	}
	return nil
}
