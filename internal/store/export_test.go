package store

import (
	"context"
	"fmt"
	"io/fs"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/event"
)

// MigrationLockKey exposes the advisory lock key to the external tests.
const MigrationLockKey = migrationLockKey

// GordonTables exposes the tables a role's grants are revoked on.
var GordonTables = gordonTables

// MigrateTo applies the v1 migrations up to version (a numbered one), for the tests of a
// later migration's effect on rows of an earlier schema.
func (s *Store) MigrateTo(ctx context.Context, version int) error {
	return s.migrateTrackTo(ctx, trackV1, version)
}

// MigrateV2To applies every v1 migration, then the v2 migrations up to
// version, a numbered one: a database an earlier release migrated.
func (s *Store) MigrateV2To(ctx context.Context, version int) error {
	if err := s.migrateTrackTo(ctx, trackV1, len(trackV1.embedded())); err != nil {
		return err
	}
	return s.migrateTrackTo(ctx, trackV2, version)
}

// MigrateV2Before applies every v1 migration, then the v2 migrations
// that come before the one named name (its file name): a database an
// earlier release migrated, for the test of a stamped migration.
func (s *Store) MigrateV2Before(ctx context.Context, name string) error {
	ms := trackV2.embedded()
	for i, m := range ms {
		if m.name == name {
			return s.MigrateV2To(ctx, i)
		}
	}
	return fmt.Errorf("no v2 migration %s", name)
}

// ApplyV2 applies the one v2 migration named name (its file name) to a
// database migrated up to it, for a test of that migration alone.
func (s *Store) ApplyV2(ctx context.Context, name string) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	return ApplyV2On(ctx, conn.Conn(), name)
}

// ApplyV2On applies the v2 migration name on conn, for a test watching
// that connection (its notices, its settings).
func ApplyV2On(ctx context.Context, conn *pgx.Conn, name string) error {
	for _, m := range trackV2.embedded() {
		if m.name == name {
			return apply(ctx, conn, trackV2, m)
		}
	}
	return fmt.Errorf("no v2 migration %s", name)
}

// migrateTrackTo applies tr's first n migrations.
func (s *Store) migrateTrackTo(ctx context.Context, tr track, n int) error {
	ms := tr.embedded()
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if err := prepareVersions(ctx, conn.Conn(), tr, ms); err != nil {
		return err
	}
	for _, m := range ms[:n] {
		if err := apply(ctx, conn.Conn(), tr, m); err != nil {
			return err
		}
	}
	return nil
}

// testTrack is a track of the migrations in fsys's directory m, recorded
// in table, its first frozen ones numbered.
func testTrack(fsys fs.FS, table string, frozen int) (track, []migration, error) {
	tr := track{name: "test", dir: "m", table: table, frozen: frozen}
	ms, err := loadMigrations(fsys, tr.dir, frozen)
	return tr, ms, err
}

// MigrateFS applies the migrations of fsys's directory m that table does
// not record, as Migrate does a track's.
func (s *Store) MigrateFS(ctx context.Context, fsys fs.FS, table string, frozen int) (int, error) {
	tr, ms, err := testTrack(fsys, table, frozen)
	if err != nil {
		return 0, err
	}
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Release()
	return migrateTrack(ctx, conn.Conn(), tr, ms)
}

// TrackVersionFS is table's schema version for a binary embedding the
// migrations of fsys's directory m, as SchemaVersions reads a track's.
func (s *Store) TrackVersionFS(ctx context.Context, fsys fs.FS, table string, frozen int) (int, error) {
	tr, ms, err := testTrack(fsys, table, frozen)
	if err != nil {
		return 0, err
	}
	return trackVersion(ctx, s.pool, tr, ms)
}

// MigrationNamesV2 are the file names of the v2 migrations, in order.
func MigrationNamesV2() []string {
	var out []string
	for _, m := range trackV2.embedded() {
		out = append(out, m.name)
	}
	return out
}

// AcceptAgentCommandWithin is AcceptAgentCommand of RunBudget with limit
// in place of its maximum.
func (s *Store) AcceptAgentCommandWithin(ctx context.Context, c event.Command, limit int) (string, bool, error) {
	l := LimitCommandsPerTask
	if c.Kind() == event.CommandProject {
		l = LimitProjectCommands
	}
	_, pattern := agentCommandScope(c)
	return s.acceptAgentCommand(ctx, c, RunBudget, agentLimit{l, pattern, limit})
}

// AcceptAgentFiledTaskWithin is AcceptAgentFiledTask of RunBudget with
// toolMax and filerMax in place of its maximums.
func (s *Store) AcceptAgentFiledTaskWithin(ctx context.Context, c event.Command, filer int64, toolMax, filerMax int) (string, bool, error) {
	return s.acceptAgentFiledTask(ctx, c, filer, RunBudget, toolMax, filerMax)
}

// AgentCommandLockPrefix exposes the agent command lock key's prefix to
// the external tests.
const AgentCommandLockPrefix = agentCommandLockPrefix

// APITokenNameLockPrefix exposes the mint's per-owner lock key prefix to
// the external tests.
const APITokenNameLockPrefix = apiTokenNameLockPrefix

// MigrateBefore applies the v1 migrations that come before the one named
// name (its file name): a database an earlier release migrated, for the
// test of a stamped v1 migration.
func (s *Store) MigrateBefore(ctx context.Context, name string) error {
	for i, m := range trackV1.embedded() {
		if m.name == name {
			return s.migrateTrackTo(ctx, trackV1, i)
		}
	}
	return fmt.Errorf("no v1 migration %s", name)
}

// MigrateOnBefore applies, to a database MigrateBefore(from) left, the v1
// migrations from the one named from on, then the v2 migrations that come
// before the one named until: a v1 migration's test that stops short of
// a later v2 one.
func (s *Store) MigrateOnBefore(ctx context.Context, from, until string) error {
	v1 := trackV1.embedded()
	i := slices.IndexFunc(v1, func(m migration) bool { return m.name == from })
	v2 := trackV2.embedded()
	j := slices.IndexFunc(v2, func(m migration) bool { return m.name == until })
	if i < 0 || j < 0 {
		return fmt.Errorf("no v1 migration %s or v2 migration %s", from, until)
	}
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	for _, step := range []struct {
		tr track
		ms []migration
	}{{trackV1, v1[i:]}, {trackV2, v2[:j]}} {
		if err := prepareVersions(ctx, conn.Conn(), step.tr, step.tr.embedded()); err != nil {
			return err
		}
		for _, m := range step.ms {
			if err := apply(ctx, conn.Conn(), step.tr, m); err != nil {
				return err
			}
		}
	}
	return nil
}

// PushSubscriptionsLock exposes SavePushSubscription's advisory lock key
// to the store's tests.
const PushSubscriptionsLock = pushSubscriptionsLock

// TagsLock exposes the tags' advisory lock key to the store's tests.
const TagsLock = tagsLock

// Tasks', TaskPullRequests' and PullRequestsOf's SQL, for the tests that
// EXPLAIN them.
const (
	TasksQuery            = tasksQuery
	TaskPullRequestsQuery = taskPullRequestsQuery
	PullRequestsOfQuery   = pullRequestsOfQuery
)

// The label and project reads' SQL, for the tests that EXPLAIN them.
const (
	TriageTasksQuery      = triageTasksQuery
	FoundTriageTasksQuery = foundTriageTasksQuery
	LabelledTasksQuery    = labelledTasksQuery
	TaskProjectsQuery     = taskProjectsQuery
	PushRuleTasksQuery    = pushRuleTasksQuery
)

// WordConditions exposes SearchTasks' word conditions, for the test that
// the search index serves them.
var WordConditions = wordConditions

// ExtensionRefused exposes the CREATE EXTENSION failures migrate
// tolerates, for its table test.
var ExtensionRefused = extensionRefused
