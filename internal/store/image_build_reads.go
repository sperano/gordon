package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Get returns the build with id; ErrBuildNotFound without one.
func (ib ImageBuilds) Get(ctx context.Context, id string) (ImageBuild, error) {
	rows, err := ib.q.Query(ctx, `SELECT `+imageBuildColumns+` FROM image_builds WHERE id = $1`, id)
	return oneBuild(rows, err, id)
}

// FindRequest returns the build a request id names: the row with that id,
// else the oldest row that merged it. ErrBuildNotFound when neither
// exists. The merged-id half is a containment (@>) so that
// image_builds_merged_ids, a GIN index, serves it.
func (ib ImageBuilds) FindRequest(ctx context.Context, id string) (ImageBuild, error) {
	rows, err := ib.q.Query(ctx, `SELECT `+imageBuildColumns+` FROM (
			SELECT *, 0 AS merged FROM image_builds WHERE id = $1
			UNION ALL
			SELECT *, 1 FROM image_builds WHERE merged_ids @> ARRAY[$1]::text[]
		) found ORDER BY merged, created_at, id COLLATE "C" LIMIT 1`, id)
	return oneBuild(rows, err, id)
}

// ListActive returns the builds not finished yet (queued, waiting,
// running), oldest first (created_at, then id).
func (ib ImageBuilds) ListActive(ctx context.Context) ([]ImageBuild, error) {
	rows, err := ib.q.Query(ctx, `SELECT `+imageBuildColumns+` FROM image_builds
		WHERE state = ANY($1) ORDER BY created_at, id COLLATE "C"`, ActiveBuildStates)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanImageBuild)
}

// ListRecentFinished returns, for every key, its perKey most recently
// finished builds; ordered by key (image, environment), then newest first
// (finished_at, then id, descending). Text sorts bytewise (COLLATE "C"),
// as Go compares strings.
func (ib ImageBuilds) ListRecentFinished(ctx context.Context, perKey int) ([]ImageBuild, error) {
	rows, err := ib.q.Query(ctx, `SELECT `+imageBuildColumns+` FROM (
			SELECT *, row_number() OVER (PARTITION BY image, environment
				ORDER BY finished_at DESC NULLS LAST, id COLLATE "C" DESC) AS n
			FROM image_builds WHERE NOT (state = ANY($1))
		) recent WHERE n <= $2
		ORDER BY image COLLATE "C", environment COLLATE "C", finished_at DESC NULLS LAST,
			id COLLATE "C" DESC`, ActiveBuildStates, perKey)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanImageBuild)
}

// LastBuilt returns the key's most recently finished build in
// BuiltStates (finished_at, then id, descending, as ListRecentFinished
// orders); ErrBuildNotFound when the key has none.
func (ib ImageBuilds) LastBuilt(ctx context.Context, image, environment string) (ImageBuild, error) {
	rows, err := ib.q.Query(ctx, `SELECT `+imageBuildColumns+` FROM image_builds
		WHERE image = $1 AND environment = $2 AND state = ANY($3)
		ORDER BY finished_at DESC NULLS LAST, id COLLATE "C" DESC LIMIT 1`,
		image, environment, BuiltStates)
	return oneBuild(rows, err, fmt.Sprintf("no built build of %s/%s", image, environment))
}

// FindCancelled returns the key's most recently finished cancelled build
// of sha (finished_at, then id, descending); ErrBuildNotFound when it has
// none.
func (ib ImageBuilds) FindCancelled(ctx context.Context, image, environment, sha string) (ImageBuild, error) {
	rows, err := ib.q.Query(ctx, `SELECT `+imageBuildColumns+` FROM image_builds
		WHERE image = $1 AND environment = $2 AND sha = $3 AND state = $4
		ORDER BY finished_at DESC NULLS LAST, id COLLATE "C" DESC LIMIT 1`,
		image, environment, sha, BuildCancelled)
	return oneBuild(rows, err, fmt.Sprintf("no cancelled build of %s/%s at %s", image, environment, sha))
}

// oneBuild collects the one row a query returns, ErrBuildNotFound
// (with what) for none.
func oneBuild(rows pgx.Rows, err error, what string) (ImageBuild, error) {
	if err != nil {
		return ImageBuild{}, err
	}
	b, err := pgx.CollectExactlyOneRow(rows, scanImageBuild)
	if errors.Is(err, pgx.ErrNoRows) {
		return ImageBuild{}, fmt.Errorf("%w: %s", ErrBuildNotFound, what)
	}
	return b, err
}
