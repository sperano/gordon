package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// ResolveGUIDPrefix leads the delivery id of a speculative resolution's
// synthetic delivery. It sits under the conflict reconciliation's
// gordon-conflict/ prefix, so the conflict runs' bound
// (RunsInFlight) counts one queued and not decided yet.
const ResolveGUIDPrefix = "gordon-conflict/resolve/"

// ResolutionKey names a speculative resolution: the pull request and its
// head, the sibling pull request and its head.
type ResolutionKey struct {
	Repository  string
	Number      int
	Head        string
	Sibling     int
	SiblingHead string
}

// DeliveryKey is the inbox key of the resolution's synthetic delivery.
func (k ResolutionKey) DeliveryKey() string {
	return event.GitHubDeliveryKeyPrefix + k.guid()
}

func (k ResolutionKey) guid() string {
	return fmt.Sprintf("%s%s/%d/%s/%d/%s", ResolveGUIDPrefix, k.Repository, k.Number, k.Head, k.Sibling, k.SiblingHead)
}

// StartResolution records a speculative resolution of pr's head (pr names
// its repository, number, head, head branch, author and head repository
// as read fresh) against the sibling's head, once per pair of heads, and
// queues the synthetic delivery its run is decided from. It reports
// whether it recorded it.
func (s *Store) StartResolution(ctx context.Context, pr event.PullRequest, sibling int, siblingHead string) (bool, error) {
	k := ResolutionKey{Repository: pr.Repository, Number: pr.Number, Head: pr.HeadSHA, Sibling: sibling,
		SiblingHead: siblingHead}
	var started bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO sibling_resolutions (repository, number, head_sha, sibling, sibling_head)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, k.Repository, k.Number, k.Head, k.Sibling, k.SiblingHead)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		body := event.SiblingResolvePayload(pr, event.SiblingResolve{Sibling: sibling, SiblingHead: siblingHead})
		d, err := GitHubSynthetic(event.GitHubEventPullRequest, k.guid(), body)
		if err != nil {
			return err
		}
		started = true
		_, err = enqueue(ctx, tx, []Delivery{d})
		return err
	})
	return started, err
}

// RefuseResolution records a resolution GitHub refused to start (its
// side branch), settled failed at once: it is not tried again, and no
// run starts. Like any fallback, it queues a readiness decision of the
// pull request's head headRef branch, so its branch update and conflict
// run follow.
func (s *Store) RefuseResolution(ctx context.Context, k ResolutionKey, headRef string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO sibling_resolutions
			(repository, number, head_sha, sibling, sibling_head, outcome, settled_at) VALUES ($1, $2, $3, $4, $5, $6, now())
			ON CONFLICT DO NOTHING`, k.Repository, k.Number, k.Head, k.Sibling, k.SiblingHead, route.ResolveFailed)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return wakeFallback(ctx, tx, k, headRef, route.ResolveFailed)
	})
}

// wakeFallback queues the readiness decision of a resolution settled
// outcome, other than replayed, of the pull request's head headRef.
func wakeFallback(ctx context.Context, tx pgx.Tx, k ResolutionKey, headRef, outcome string) error {
	pr := event.PullRequest{Repository: k.Repository, Number: k.Number, HeadSHA: k.Head, HeadRef: headRef}
	return wakeReadiness(ctx, tx, pr, fmt.Sprintf("resolve/%d/%s/%s", k.Sibling, k.SiblingHead, outcome))
}

// SettleResolution sets an unsettled resolution's outcome
// (route.ResolveReplayed and the rest), once; a fallback (any outcome
// but replayed) queues a readiness decision of the pull request's head
// headRef branch, so its branch update and conflict run follow. It
// reports whether it settled it.
func (s *Store) SettleResolution(ctx context.Context, k ResolutionKey, headRef, outcome string) (bool, error) {
	var settled bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE sibling_resolutions SET outcome = $6, settled_at = now()
			WHERE repository = $1 AND number = $2 AND head_sha = $3 AND sibling = $4 AND sibling_head = $5
			  AND outcome IS NULL`, k.Repository, k.Number, k.Head, k.Sibling, k.SiblingHead, outcome)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		settled = true
		if outcome == route.ResolveReplayed {
			return nil
		}
		return wakeFallback(ctx, tx, k, headRef, outcome)
	})
	return settled, err
}

// ErrNoResolution is a speculative resolution the store has no record of.
var ErrNoResolution = errors.New("no such speculative resolution")

// Resolution reads one recorded resolution (ErrNoResolution for none).
func (s *Store) Resolution(ctx context.Context, k ResolutionKey) (route.Resolution, error) {
	r := route.Resolution{Head: k.Head, Sibling: k.Sibling, SiblingHead: k.SiblingHead}
	err := s.pool.QueryRow(ctx, `SELECT coalesce(outcome, '') FROM sibling_resolutions
		WHERE repository = $1 AND number = $2 AND head_sha = $3 AND sibling = $4 AND sibling_head = $5`,
		k.Repository, k.Number, k.Head, k.Sibling, k.SiblingHead).Scan(&r.Outcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return route.Resolution{}, ErrNoResolution
	}
	return r, err
}

// Resolutions are the pull request's recorded resolutions a readiness
// decision of head reads: every unsettled one, whatever its head, and
// every one of head, by head, sibling and sibling head.
func (s *Store) Resolutions(ctx context.Context, repo string, number int, head string) ([]route.Resolution, error) {
	rows, err := s.pool.Query(ctx, `SELECT head_sha, sibling, sibling_head, coalesce(outcome, '')
		FROM sibling_resolutions WHERE repository = $1 AND number = $2 AND (outcome IS NULL OR head_sha = $3)
		ORDER BY head_sha, sibling, sibling_head`, repo, number, head)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (route.Resolution, error) {
		var res route.Resolution
		err := r.Scan(&res.Head, &res.Sibling, &res.SiblingHead, &res.Outcome)
		return res, err
	})
}

// ResolutionPending reports an unsettled resolution of the pull
// request's head: its replay, not a conflict run, is to bring in the
// sibling's merge.
func (s *Store) ResolutionPending(ctx context.Context, repo string, number int, head string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sibling_resolutions WHERE repository = $1
		AND number = $2 AND head_sha = $3 AND outcome IS NULL)`, repo, number, head).Scan(&ok)
	return ok, err
}

// ResolveRun is where a speculative resolution's run stands: its
// newest run (a limit restart is newer than its original) with its
// state and Kelos phase, or none; and whether its synthetic delivery is
// still queued, so a run may still start.
type ResolveRun struct {
	Found        bool
	State, Phase string
	Queued       bool
}

// ResolveRunOf reads the run of the resolution k: the pr-conflict runs
// whose identity names its pull request and both heads.
func (s *Store) ResolveRunOf(ctx context.Context, k ResolutionKey) (ResolveRun, error) {
	var r ResolveRun
	err := s.pool.QueryRow(ctx, `SELECT state, coalesce(phase, '') FROM runs WHERE family = $1
		AND identity->>'pr' = $2 AND identity->>'head_sha' = $3 AND identity->>'sibling_head' = $4
		ORDER BY created_at DESC, name DESC LIMIT 1`,
		string(run.PRConflict), fmt.Sprint(k.Number), k.Head, k.SiblingHead).Scan(&r.State, &r.Phase)
	switch {
	case err == nil:
		r.Found = true
	case !errors.Is(err, pgx.ErrNoRows):
		return ResolveRun{}, err
	}
	err = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inbox WHERE delivery_key = $1 AND state = 'pending')`,
		k.DeliveryKey()).Scan(&r.Queued)
	return r, err
}
