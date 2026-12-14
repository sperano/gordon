package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/buildrequest"
)

// The web mode's reads of the image builds (the Builds page, a task's
// builds, the pods page, the laptop CLI's build): plain reads, no image
// build lock, which the web role cannot take part in.

// BuildsView is the Builds page's read: the active builds, each key's
// latest finished ones and the builders' probes, as of one snapshot.
type BuildsView struct {
	// Active are the queued, waiting and running builds, oldest first
	// (ImageBuilds.ListActive).
	Active []ImageBuild
	// Finished are each key's perKey latest finished builds, by key then
	// newest first (ImageBuilds.ListRecentFinished).
	Finished []ImageBuild
	// Builders are the builders' latest probes, by platform: none while
	// the probes are off or before their first round.
	Builders []BuilderProbe
}

// BuildsView reads the builds and the builders in one read-only
// transaction, so a build finishing meanwhile shows once.
func (s *Store) BuildsView(ctx context.Context, perKey int) (BuildsView, error) {
	var v BuildsView
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error {
		ib := ImageBuilds{q: tx}
		var err error
		if v.Active, err = ib.ListActive(ctx); err != nil {
			return err
		}
		if v.Finished, err = ib.ListRecentFinished(ctx, perKey); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+builderProbeColumns+` FROM builder_probes ORDER BY platform`)
		if err != nil {
			return err
		}
		v.Builders, err = collectBuilderProbes(rows)
		return err
	})
	return v, err
}

// ImageBuild is the build a request id names: its own row, else the row
// that merged it (ImageBuilds.FindRequest); ErrBuildNotFound without one.
func (s *Store) ImageBuild(ctx context.Context, id string) (ImageBuild, error) {
	return s.ImageBuilds().FindRequest(ctx, id)
}

// BuildsOfCommits are the builds of the commits shas: those that built
// one (their SHA), and the branch-head rows that merged a request of one
// (buildrequest.HeadIDPrefixes), oldest first (created_at, then id).
func (s *Store) BuildsOfCommits(ctx context.Context, shas []string) ([]ImageBuild, error) {
	if len(shas) == 0 {
		return []ImageBuild{}, nil
	}
	var prefixes []string
	for _, sha := range shas {
		for _, p := range buildrequest.HeadIDPrefixes(sha) {
			// A request id holds no LIKE wildcard (BuildIDRule).
			prefixes = append(prefixes, p+"%")
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT `+imageBuildColumns+` FROM image_builds b
		WHERE sha = ANY($1) OR EXISTS (SELECT 1 FROM unnest(b.merged_ids) m WHERE m LIKE ANY($2))
		ORDER BY created_at, id COLLATE "C"`, shas, prefixes)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanImageBuild)
}

// BuildsByTask are the builds whose Task is one of names, by Task name;
// a name no build has is left out.
func (s *Store) BuildsByTask(ctx context.Context, names []string) (map[string]ImageBuild, error) {
	out := map[string]ImageBuild{}
	if len(names) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT `+imageBuildColumns+` FROM image_builds
		WHERE task_name = ANY($1)`, names)
	if err != nil {
		return nil, err
	}
	builds, err := pgx.CollectRows(rows, scanImageBuild)
	for _, b := range builds {
		out[b.TaskName] = b
	}
	return out, err
}
