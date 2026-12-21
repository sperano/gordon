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
	// Nodes are the nodes the builds' Tasks ran on, by Task name
	// (buildNodes): a build whose node is unknown is left out.
	Nodes map[string]string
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
		if v.Nodes, err = buildNodes(ctx, tx, taskNames(v.Active, v.Finished)); err != nil {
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

// taskNames are the Task names of builds, those without one left out.
func taskNames(builds ...[]ImageBuild) []string {
	names := []string{}
	for _, list := range builds {
		for _, b := range list {
			if b.TaskName != "" {
				names = append(names, b.TaskName)
			}
		}
	}
	return names
}

// buildNodes reads, in tx, the node each build Task of names ran on: the
// node of its stream's latest scheduled attempt (by container start, an
// attempt not started yet first, then by attempt id), in the newest
// stream of that name, as BuildRunStream picks it. A Task whose stream
// is not stored or holds no scheduled attempt is left out.
func buildNodes(ctx context.Context, tx pgx.Tx, names []string) (map[string]string, error) {
	nodes := map[string]string{}
	if len(names) == 0 {
		return nodes, nil
	}
	rows, err := tx.Query(ctx, `SELECT s.run_name, n.node FROM (
			SELECT DISTINCT ON (run_name) run_name, task_uid FROM run_streams
			WHERE task_key = $2 AND run_name = ANY($1)
			ORDER BY run_name, created_at DESC, task_uid DESC) s
		CROSS JOIN LATERAL (
			SELECT body->>'nodeName' AS node FROM run_attempts a
			WHERE a.task_uid = s.task_uid AND coalesce(body->>'nodeName', '') <> ''
			ORDER BY (body->'container'->>'startedAt')::timestamptz DESC NULLS FIRST, attempt_id DESC
			LIMIT 1) n`, names, buildTaskKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, node string
		if err := rows.Scan(&name, &node); err != nil {
			return nil, err
		}
		nodes[name] = node
	}
	return nodes, rows.Err()
}
