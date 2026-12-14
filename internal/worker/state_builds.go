package worker

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// BuildReader reads the image build a request id names: its own row,
// else the row that merged it; store.ErrBuildNotFound without one
// (store.ImageBuilds.FindRequest).
type BuildReader interface {
	FindRequest(ctx context.Context, id string) (store.ImageBuild, error)
}

// errNoBuildReader is a build read with no reader configured.
var errNoBuildReader = errors.New("no image build reader")

// readBuild reads a cancel-build's build: none found is a read (the
// router refuses it), a failure leaves it unread (the router retries).
func (s StateReader) readBuild(ctx context.Context, id string, st *route.State) error {
	if s.ImageBuilds == nil {
		return errNoBuildReader
	}
	b, err := s.ImageBuilds.FindRequest(ctx, id)
	switch {
	case errors.Is(err, store.ErrBuildNotFound):
		st.BuildRead = true
		return nil
	case err != nil:
		return err
	}
	st.Build = &route.BuildRef{ID: b.ID, Image: b.Image, Environment: b.Environment, State: string(b.State),
		Finished: b.State.Finished()}
	st.BuildRead = true
	return nil
}

// PushChangeReader reads the files whose content differs between two
// commits (upstream.GitHub.NetChanges).
type PushChangeReader interface {
	NetChanges(ctx context.Context, repo, base, head string) ([]string, error)
}

// errNoChanges is a push's net change read with no reader configured.
var errNoChanges = errors.New("no push change reader")

// readPushChanges reads a push's net change, from its before to its
// after. A failure is no read error: the change is recorded unknown, with
// why, and every image of the push is built (a needed build is never
// left out, nor held back by a GitHub outage), logged as a warning.
func (s StateReader) readPushChanges(ctx context.Context, ev event.Event, st *route.State) {
	gh := ev.GitHub
	var files []string
	err := errNoChanges
	if s.Changes != nil {
		files, err = s.Changes.NetChanges(ctx, gh.Repository, gh.Push.Before, gh.Push.After)
	}
	if err != nil {
		reason := logging.Scrub(err.Error())
		st.PushChanges = &route.PushChanges{Unknown: reason}
		if s.Log != nil {
			s.Log.Warn("the push's changed files are unknown: every image of its branch is queued",
				"repository", gh.Repository, "ref", gh.Push.Ref, "after", gh.Push.After, "error", reason)
		}
		return
	}
	st.PushChanges = &route.PushChanges{Files: files}
}
