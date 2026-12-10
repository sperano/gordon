package store

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/run"
)

// DraftObservation is a fresh read of a pull request, as the draft
// records take it (ObserveDraft).
type DraftObservation struct {
	Repository string
	Number     int
	// Open is a pull request neither merged nor closed; Draft is GitHub's
	// draft flag.
	Open, Draft bool
	// Retired is a draft still carrying the retired follow-up label: the
	// previous release drafted it.
	Retired bool
	// ClearBefore is the newest record a ready pull request clears: the
	// read's start, less a margin, so a read racing a conversion leaves
	// that conversion's record.
	ClearBefore time.Time
}

// MarkDrafted records that Gordon is converting the pull request to a
// draft (pull_request_drafts), or renews the record's time: each
// conversion attempt writes it just before its mutation.
func (s *Store) MarkDrafted(ctx context.Context, repository string, number int) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO pull_request_drafts (repository, number) VALUES ($1, $2)
		ON CONFLICT (repository, number) DO UPDATE SET drafted_at = now()`, repository, number)
	return err
}

// Drafted reads the pull request's draft record: its time, and whether
// there is one.
func (s *Store) Drafted(ctx context.Context, repository string, number int) (time.Time, bool, error) {
	var at time.Time
	err := s.pool.QueryRow(ctx, `SELECT drafted_at FROM pull_request_drafts WHERE repository = $1 AND number = $2`,
		repository, number).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}

// ClearDrafted deletes the pull request's draft record of time at, the
// one its caller read; a newer record (a conversion since) stays.
func (s *Store) ClearDrafted(ctx context.Context, repository string, number int, at time.Time) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM pull_request_drafts
		WHERE repository = $1 AND number = $2 AND drafted_at = $3`, repository, number, at)
	return err
}

// ObserveDraft applies a fresh read to the pull request's draft record:
// merged or closed, the record goes; ready, a record older than
// o.ClearBefore goes (the owner marked it ready by hand); a draft still
// carrying the retired follow-up label gets one if it has none.
func (s *Store) ObserveDraft(ctx context.Context, o DraftObservation) error {
	var err error
	switch {
	case !o.Open:
		_, err = s.pool.Exec(ctx, `DELETE FROM pull_request_drafts WHERE repository = $1 AND number = $2`,
			o.Repository, o.Number)
	case !o.Draft:
		_, err = s.pool.Exec(ctx, `DELETE FROM pull_request_drafts
			WHERE repository = $1 AND number = $2 AND drafted_at < $3`, o.Repository, o.Number, o.ClearBefore)
	case o.Retired:
		_, err = s.pool.Exec(ctx, `INSERT INTO pull_request_drafts (repository, number) VALUES ($1, $2)
			ON CONFLICT (repository, number) DO NOTHING`, o.Repository, o.Number)
	}
	return err
}

// ActiveFollowUps reports whether a PR follow-up run of pull request
// number in one of projects, other than except, is unfinished: submitted
// or queued, its Task running or not created yet.
func (s *Store) ActiveFollowUps(ctx context.Context, projects []string, number int, except string) (bool, error) {
	var active bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runs
		WHERE family = $1 AND state <> $2 AND project = ANY($3) AND name <> $4
			AND identity->>'pr' = $5)`,
		string(run.PRFollowUp), runFinished, projects, except, strconv.Itoa(number)).Scan(&active)
	return active, err
}

// RepositoryProject is a routing project of a repository: its follow-up
// runs are the repository's pull requests'.
type RepositoryProject struct {
	Repository, Project string
}

// StaleDraft is a pull request Gordon drafted (its record, DraftedAt)
// whose follow-ups have all finished, the latest (Run, of generation
// InboxID, in Project) other than Failed: nothing is left to mark it
// ready.
type StaleDraft struct {
	Repository string
	Number     int
	DraftedAt  time.Time
	Run        string
	InboxID    int64
	Project    string
}

// StaleDrafts lists the draft records of the repositories of projects
// whose latest follow-up run finished more than grace ago, its last phase
// not Failed (a failed follow-up leaves its draft, and its notice says
// so), while no follow-up of the pull request is unfinished, and whose
// record is older than grace too (a conversion settled). A run whose Task
// was deleted before the observer saw it finish, or that was cancelled,
// retracted or delivered into a live run, finishes without the observer's
// mark-ready: these are what is left. Ordered by repository and number.
func (s *Store) StaleDrafts(ctx context.Context, projects []RepositoryProject, grace time.Duration) ([]StaleDraft, error) {
	repos, names := make([]string, len(projects)), make([]string, len(projects))
	for i, p := range projects {
		repos[i], names[i] = p.Repository, p.Project
	}
	rows, err := s.pool.Query(ctx, `WITH p AS (SELECT * FROM unnest($1::text[], $2::text[]) AS p(repository, project)),
		latest AS (SELECT DISTINCT ON (d.repository, d.number) d.repository, d.number, d.drafted_at,
				r.name, r.inbox_id, r.project, r.state, r.phase, r.updated_at
			FROM pull_request_drafts d
			JOIN p ON p.repository = d.repository
			JOIN runs r ON r.project = p.project AND r.family = $3 AND r.identity->>'pr' = d.number::text
			ORDER BY d.repository, d.number, (r.state <> $4) DESC, r.updated_at DESC, r.name DESC)
		SELECT repository, number, drafted_at, name, inbox_id, project FROM latest
		WHERE state = $4 AND phase <> $5
			AND updated_at < now() - make_interval(secs => $6) AND drafted_at < now() - make_interval(secs => $6)
		ORDER BY repository, number`,
		repos, names, string(run.PRFollowUp), runFinished, kelos.PhaseFailed, grace.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StaleDraft, error) {
		var d StaleDraft
		err := r.Scan(&d.Repository, &d.Number, &d.DraftedAt, &d.Run, &d.InboxID, &d.Project)
		return d, err
	})
}
