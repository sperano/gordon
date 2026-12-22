// Package buildintake feeds the image build scheduler (internal/buildqueue)
// from outside it, as fonderie's webhook and reconcile ticker did: the
// outbox executor of the queue-image-build actions the router decides
// for a push or a signed request (buildrequest), that of the
// cancel-image-build actions of the owner's cancel-build, and the
// reconcile ticker that queues the branch heads the queues lack.
package buildintake

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// Queue is the part of the scheduler the executor uses:
// *buildqueue.Scheduler.
type Queue interface {
	Submit(ctx context.Context, r buildqueue.Request) (store.ImageBuild, buildqueue.Outcome, error)
	Get(ctx context.Context, id string) (store.ImageBuild, error)
}

// Executor performs action.QueueImageBuild: it submits the action's
// request to the scheduler. Submitting an id the scheduler knows
// changes nothing, so a retry after an ambiguous write is safe.
type Executor struct {
	Queue Queue
}

// Execute submits the action's request. A request the scheduler refuses
// for good (an image or branch the catalogue no longer has, an invalid
// row) fails permanently; a store error is retried.
func (e Executor) Execute(ctx context.Context, a action.Action) error {
	r, err := buildrequest.FromAction(a)
	if err != nil {
		return outcome.Permanent(err)
	}
	_, _, err = e.Queue.Submit(ctx, Request(r))
	if refused(err) {
		return outcome.Permanent(fmt.Errorf("queueing image build %s: %w", r.ID, err))
	}
	if err != nil {
		return fmt.Errorf("queueing image build %s: %w", r.ID, err)
	}
	return nil
}

// Recover reports the request queued when the scheduler knows its id
// (its own row, or the row that merged it) as a build of the request's
// image and environment: a row of another key is another build reusing
// the id, which Execute then refuses.
func (e Executor) Recover(ctx context.Context, a action.Action) (bool, error) {
	r, err := buildrequest.FromAction(a)
	if err != nil {
		return false, outcome.Permanent(err)
	}
	b, err := e.Queue.Get(ctx, r.ID)
	switch {
	case errors.Is(err, store.ErrBuildNotFound):
		return false, nil
	case err != nil:
		return false, err
	}
	return b.Image == r.Image && b.Environment == r.Environment, nil
}

// refused reports a submit error no retry fixes.
func refused(err error) bool {
	for _, target := range []error{buildqueue.ErrInvalidRequest, buildcatalog.ErrUnknownImage,
		buildcatalog.ErrWrongEnvironment, store.ErrBuildInvalid} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// Request is the scheduler's request of r.
func Request(r buildrequest.Request) buildqueue.Request {
	return buildqueue.Request{
		ID: r.ID, Image: r.Image, Environment: r.Environment, Kind: store.BuildKind(r.Kind),
		Ref: r.Ref, Branch: r.Branch, SHA: r.SHA, RequestedBy: r.RequestedBy, Source: store.BuildSource(r.Source),
	}
}
