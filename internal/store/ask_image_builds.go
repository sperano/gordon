package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/event"
)

// MaxAskImageBuildsPerTask bounds the image builds the asks of one task
// request (submit_image_build) within AgentCommandWindow: the owner asks
// for a build or two, so the limit only stops a runaway Session.
const MaxAskImageBuildsPerTask = 10

// LimitImageBuildsPerTask is the image builds the asks of one task
// request (MaxAskImageBuildsPerTask).
const LimitImageBuildsPerTask AgentLimit = "image builds per task"

// askImageBuildLockPrefix prefixes the advisory lock key that serializes
// the limit count and the insert of one task's ask image builds.
const askImageBuildLockPrefix = "gordon-ask-image-builds:"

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
// already. A new row past MaxAskImageBuildsPerTask is refused with an
// *AgentLimitError.
func (s *Store) AcceptAskImageBuild(ctx context.Context, r buildrequest.Request, task int64,
	cat buildrequest.Catalog) (bool, error) {
	d, err := AskImageBuild(r, task, cat)
	if err != nil {
		return false, err
	}
	dup := false
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
			askImageBuildLockPrefix+d.Headers[event.AskImageBuildHeader]); err != nil {
			return fmt.Errorf("ask image build lock: %w", err)
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inbox WHERE delivery_key = $1)`,
			d.DeliveryKey).Scan(&dup); err != nil || dup {
			return err
		}
		if err := askImageBuildLimit(ctx, tx, task); err != nil {
			return err
		}
		n, err := enqueue(ctx, tx, []Delivery{d})
		dup = n == 0
		return err
	})
	return dup && err == nil, err
}

// askImageBuildLimit refuses one more ask image build of task once
// MaxAskImageBuildsPerTask were stored within AgentCommandWindow.
func askImageBuildLimit(ctx context.Context, tx pgx.Tx, task int64) error {
	var n int
	var freesAt *time.Time
	if err := tx.QueryRow(ctx, `SELECT count(*),
		    (array_agg(received_at ORDER BY received_at DESC))[$4] + make_interval(secs => $3)
		FROM inbox WHERE source = $1 AND headers ->> $2 = $5
		  AND received_at > now() - make_interval(secs => $3)`,
		string(event.SourceImageBuild), event.AskImageBuildHeader, AgentCommandWindow.Seconds(),
		MaxAskImageBuildsPerTask, strconv.FormatInt(task, 10)).Scan(&n, &freesAt); err != nil {
		return fmt.Errorf("ask image build limit: %w", err)
	}
	if n >= MaxAskImageBuildsPerTask && freesAt != nil {
		return &AgentLimitError{Budget: AskBudget, Limit: LimitImageBuildsPerTask, Max: MaxAskImageBuildsPerTask,
			FreesAt: *freesAt}
	}
	return nil
}
