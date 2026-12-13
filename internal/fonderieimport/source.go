// Package fonderieimport copies fonderie's finished image builds into
// Gordon's image_builds table (`gordon import-fonderie`), once, before
// fonderie is retired: Task.builds and the queues' history survive the
// switch. It only reads fonderie's database, and refuses to run while
// fonderie still has a build not finished.
package fonderieimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/store"
)

// ErrActive is fonderie still having builds queued, waiting or running:
// the import would miss how they end.
var ErrActive = errors.New("fonderie has builds not finished")

// Snapshot is fonderie's builds table at one instant: how many builds
// are in each active state, and every finished build, oldest first.
type Snapshot struct {
	Active   map[store.BuildState]int
	Finished []store.ImageBuild
}

// Refuse is ErrActive, naming the count of each active state, when the
// snapshot has an active build; nil otherwise.
func (s Snapshot) Refuse() error {
	var counts []string
	for _, st := range store.ActiveBuildStates {
		if n := s.Active[st]; n > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", n, st))
		}
	}
	if len(counts) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s; drain it first", ErrActive, strings.Join(counts, ", "))
}

// fonderieColumns are the columns of fonderie's builds table the import
// copies: every one Gordon's image_builds has. rate_limited_attempts is
// left out: it only counts the retries of a build not finished.
const fonderieColumns = `id, image, environment, kind, ref, branch, sha, state, requested_by,
	source, not_before, created_at, started_at, finished_at, task_name, task_uid, attempt, result, reason,
	first_seen_at, merged_ids, cancelled_by`

// Read takes the snapshot in one read-only, repeatable-read transaction,
// so the active counts and the finished rows agree.
func Read(ctx context.Context, conn *pgx.Conn) (Snapshot, error) {
	snap := Snapshot{Active: map[store.BuildState]int{}}
	err := pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			var err error
			if snap.Active, err = activeCounts(ctx, tx); err != nil {
				return err
			}
			snap.Finished, err = finished(ctx, tx)
			return err
		})
	if err != nil {
		return Snapshot{}, fmt.Errorf("reading fonderie's builds: %w", err)
	}
	return snap, nil
}

// activeCounts counts fonderie's builds in each active state.
func activeCounts(ctx context.Context, tx pgx.Tx) (map[store.BuildState]int, error) {
	rows, err := tx.Query(ctx, `SELECT state, count(*) FROM builds WHERE state = ANY($1) GROUP BY state`,
		store.ActiveBuildStates)
	if err != nil {
		return nil, err
	}
	counts := map[store.BuildState]int{}
	var st store.BuildState
	var n int
	_, err = pgx.ForEachRow(rows, []any{&st, &n}, func() error {
		counts[st] = n
		return nil
	})
	return counts, err
}

// finished reads fonderie's finished builds, oldest first (created_at,
// then id).
func finished(ctx context.Context, tx pgx.Tx) ([]store.ImageBuild, error) {
	rows, err := tx.Query(ctx, `SELECT `+fonderieColumns+` FROM builds
		WHERE NOT (state = ANY($1)) ORDER BY created_at, id COLLATE "C"`, store.ActiveBuildStates)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanBuild)
}

// scanBuild reads one fonderie row, NULLs as ImageBuild's zero values.
func scanBuild(row pgx.CollectableRow) (store.ImageBuild, error) {
	var b store.ImageBuild
	var branch, sha, taskName, taskUID, reason, cancelledBy *string
	var result []byte
	err := row.Scan(&b.ID, &b.Image, &b.Environment, &b.Kind, &b.Ref, &branch, &sha, &b.State,
		&b.RequestedBy, &b.Source, &b.NotBefore, &b.CreatedAt, &b.StartedAt, &b.FinishedAt,
		&taskName, &taskUID, &b.Attempt, &result, &reason, &b.FirstSeenAt, &b.MergedIDs, &cancelledBy)
	b.Branch, b.SHA, b.TaskName, b.TaskUID = text(branch), text(sha), text(taskName), text(taskUID)
	b.Reason, b.CancelledBy = text(reason), text(cancelledBy)
	if len(b.MergedIDs) == 0 {
		b.MergedIDs = nil
	}
	if result != nil {
		b.Result = json.RawMessage(result)
	}
	return b, err
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// differences names the columns where Gordon's row g differs from
// fonderie's f, in the table's order; none when they are the same build.
func differences(f, g store.ImageBuild) []string {
	var d []string
	add := func(name string, same bool) {
		if !same {
			d = append(d, name)
		}
	}
	add("image", f.Image == g.Image)
	add("environment", f.Environment == g.Environment)
	add("kind", f.Kind == g.Kind)
	add("ref", f.Ref == g.Ref)
	add("branch", f.Branch == g.Branch)
	add("sha", f.SHA == g.SHA)
	add("state", f.State == g.State)
	add("requested_by", f.RequestedBy == g.RequestedBy)
	add("source", f.Source == g.Source)
	add("not_before", sameTime(f.NotBefore, g.NotBefore))
	add("created_at", f.CreatedAt.Equal(g.CreatedAt))
	add("started_at", sameTime(f.StartedAt, g.StartedAt))
	add("finished_at", sameTime(f.FinishedAt, g.FinishedAt))
	add("task_name", f.TaskName == g.TaskName)
	add("task_uid", f.TaskUID == g.TaskUID)
	add("attempt", max(f.Attempt, 1) == max(g.Attempt, 1))
	add("result", string(f.Result) == string(g.Result))
	add("reason", f.Reason == g.Reason)
	add("first_seen_at", sameTime(f.FirstSeenAt, g.FirstSeenAt))
	add("merged_ids", slices.Equal(f.MergedIDs, g.MergedIDs))
	add("cancelled_by", f.CancelledBy == g.CancelledBy)
	return d
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
