package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// TrialMergeRecord is a trial merge's outcome: the pull request (its
// repository, number, head and head branch), the sibling pull request
// and head merged into it, and the result (route.TrialClean and the rest).
type TrialMergeRecord struct {
	PR          event.PullRequest
	Sibling     int
	SiblingHead string
	Result      string
}

// BranchUpdateRecord is a branch update's outcome: the pull request (its
// head the one updated from), the merged sibling pull request and the
// result (route.UpdateUpdated and the rest).
type BranchUpdateRecord struct {
	PR      event.PullRequest
	Sibling int
	Result  string
}

// RecordTrialMerge records a trial merge, once per pair of heads, and
// queues a readiness decision of the pull request's head, keyed by the
// pair: the merge when green it held moves on.
func (s *Store) RecordTrialMerge(ctx context.Context, r TrialMergeRecord) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO sibling_trial_merges
			(repository, number, head_sha, sibling, sibling_head, result) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT DO NOTHING`, r.PR.Repository, r.PR.Number, r.PR.HeadSHA, r.Sibling, r.SiblingHead, r.Result)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return wakeReadiness(ctx, tx, r.PR, fmt.Sprintf("trial/%d/%s", r.Sibling, r.SiblingHead))
	})
}

// RecordBranchUpdate records a branch update, once per pull request and
// merged sibling, and queues a readiness decision of the head it
// updated from, keyed by the sibling: the merge when green it held moves
// on.
func (s *Store) RecordBranchUpdate(ctx context.Context, r BranchUpdateRecord) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO sibling_branch_updates (repository, number, sibling, from_sha, result)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`,
			r.PR.Repository, r.PR.Number, r.Sibling, r.PR.HeadSHA, r.Result)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return wakeReadiness(ctx, tx, r.PR, fmt.Sprintf("update/%d", r.Sibling))
	})
}

// wakeReadiness queues a readiness decision of pr's head, keyed by why.
func wakeReadiness(ctx context.Context, tx pgx.Tx, pr event.PullRequest, why string) error {
	p := event.PullRequest{Repository: pr.Repository, Number: pr.Number, HeadSHA: pr.HeadSHA, HeadRef: pr.HeadRef,
		State: event.PullRequestOpen}
	guid := fmt.Sprintf("gordon-readiness/%s/%d/%s/%s", p.Repository, p.Number, p.HeadSHA, why)
	d, err := GitHubSynthetic(event.GitHubEventPullRequest, guid, event.PullRequestPayload(event.ActionReadiness, p))
	if err != nil {
		return err
	}
	_, err = enqueue(ctx, tx, []Delivery{d})
	return err
}

// TrialMerged reports whether the trial merge of the pull request's head
// with the sibling's head is recorded.
func (s *Store) TrialMerged(ctx context.Context, repo string, number int, head string, sibling int,
	siblingHead string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sibling_trial_merges WHERE repository = $1
		AND number = $2 AND head_sha = $3 AND sibling = $4 AND sibling_head = $5)`,
		repo, number, head, sibling, siblingHead).Scan(&ok)
	return ok, err
}

// TrialMerges are the recorded trial merges of the pull request's head,
// by sibling and sibling head.
func (s *Store) TrialMerges(ctx context.Context, repo string, number int, head string) ([]route.TrialMerge, error) {
	rows, err := s.pool.Query(ctx, `SELECT sibling, sibling_head, result FROM sibling_trial_merges
		WHERE repository = $1 AND number = $2 AND head_sha = $3 ORDER BY sibling, sibling_head`, repo, number, head)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (route.TrialMerge, error) {
		var t route.TrialMerge
		err := r.Scan(&t.Sibling, &t.SiblingHead, &t.Result)
		return t, err
	})
}

// BranchUpdates are the recorded branch updates of the pull request, by
// sibling.
func (s *Store) BranchUpdates(ctx context.Context, repo string, number int) ([]route.BranchUpdate, error) {
	rows, err := s.pool.Query(ctx, `SELECT sibling, from_sha, result, recorded_at FROM sibling_branch_updates
		WHERE repository = $1 AND number = $2 ORDER BY sibling`, repo, number)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (route.BranchUpdate, error) {
		var u route.BranchUpdate
		err := r.Scan(&u.Sibling, &u.From, &u.Result, &u.RecordedAt)
		return u, err
	})
}
