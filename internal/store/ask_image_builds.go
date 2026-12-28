package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/event"
)

// problemSeparator joins the problems of a refused ask image build into
// the refusal's text.
const problemSeparator = "; "

// AskUnderway reports whether an ask on Gordon task task is under way:
// an ask-session action on it pending, running or ambiguous whose reply
// is not recorded yet (askUnansweredSQL). A failed ask, or one answered,
// is not.
func (s *Store) AskUnderway(ctx context.Context, task int64) (bool, error) {
	var underway bool
	err := s.pool.QueryRow(ctx, askUnansweredSQL, strconv.FormatInt(task, 10)).Scan(&underway)
	return underway, err
}

// AskImageBuild is the inbox delivery of manual build request r an ask
// on Gordon task task sends: an image-build row, as a signed request's
// (the body ParseManual reads, keyed by its digest), marked with
// event.AskImageBuildHeader. It fails on a request ParseManual would
// refuse against cat, its problems joined with "; ", or that is no
// manual one.
func AskImageBuild(r buildrequest.Request, task int64, cat buildrequest.Catalog) (Delivery, error) {
	if r.Kind != buildrequest.KindManual || r.Source != buildrequest.SourceAPI {
		return Delivery{}, fmt.Errorf("%w: an ask's build is a manual api request", event.ErrMalformed)
	}
	body := r.ManualBody()
	if _, problems := buildrequest.ParseManual(body, cat); len(problems) > 0 {
		return Delivery{}, fmt.Errorf("%w: %s", event.ErrMalformed, strings.Join(problems, problemSeparator))
	}
	return Delivery{Source: event.SourceImageBuild, DeliveryKey: event.BodyDeliveryKey(event.SourceImageBuild, body),
		Headers: map[string]string{event.AskImageBuildHeader: strconv.FormatInt(task, 10)}, Body: body}, nil
}

// AcceptAskImageBuild stores the image-build row of manual build
// request r an ask on Gordon task task sends (AskImageBuild), which the
// worker routes as a signed request's; dup when the same body is stored
// already.
func (s *Store) AcceptAskImageBuild(ctx context.Context, r buildrequest.Request, task int64,
	cat buildrequest.Catalog) (bool, error) {
	d, err := AskImageBuild(r, task, cat)
	if err != nil {
		return false, err
	}
	_, dup, err := s.insertDelivery(ctx, d)
	return dup, err
}
