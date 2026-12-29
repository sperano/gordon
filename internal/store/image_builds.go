package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildrequest"
)

// Image builds: the image_builds table, both the queues of
// internal/buildqueue and their history (fonderie's builds table).

// MaxBuildIDLength bounds a build request id (buildrequest.MaxIDLength).
const MaxBuildIDLength = buildrequest.MaxIDLength

// BuildIDRule says what a valid build request id is.
var BuildIDRule = buildrequest.IDRule

// ValidBuildID reports whether id is a valid build request id
// (BuildIDRule).
func ValidBuildID(id string) bool { return buildrequest.ValidID(id) }

// BuildKind says how a build's ref is chosen.
type BuildKind string

const (
	// BuildManual builds the ref it was asked for, never merged with
	// another.
	BuildManual BuildKind = buildrequest.KindManual
	// BuildBranchHead builds the head of a branch; newer pushes coalesce.
	BuildBranchHead BuildKind = buildrequest.KindBranchHead
)

// BuildArtifact is what a build makes (buildcatalog.Artifact): a
// container image or a TestFlight upload.
type BuildArtifact = buildcatalog.Artifact

const (
	BuildArtifactImage      = buildcatalog.ArtifactImage
	BuildArtifactTestFlight = buildcatalog.ArtifactTestFlight
)

// BuildSource says where a build request came from.
type BuildSource string

const (
	BuildSourceAPI       BuildSource = buildrequest.SourceAPI
	BuildSourcePush      BuildSource = buildrequest.SourcePush
	BuildSourceReconcile BuildSource = buildrequest.SourceReconcile
)

// BuildState is where a build is in its life.
type BuildState string

const (
	BuildQueued     BuildState = "queued"
	BuildWaiting    BuildState = "waiting"
	BuildRunning    BuildState = "running"
	BuildSucceeded  BuildState = "succeeded"
	BuildFailed     BuildState = "failed"
	BuildSuperseded BuildState = "superseded"
	BuildDeferred   BuildState = "deferred"
	BuildCancelled  BuildState = "cancelled"
)

// ActiveBuildStates are the states of a build not finished yet.
var ActiveBuildStates = []BuildState{BuildQueued, BuildWaiting, BuildRunning}

// BuiltStates are the final states of a build whose SHA needs no other
// build: it was published (or already pinned), or a newer head
// superseded it.
var BuiltStates = []BuildState{BuildSucceeded, BuildSuperseded}

var (
	buildArtifacts = []BuildArtifact{BuildArtifactImage, BuildArtifactTestFlight}
	buildKinds     = []BuildKind{BuildManual, BuildBranchHead}
	buildSources   = []BuildSource{BuildSourceAPI, BuildSourcePush, BuildSourceReconcile}
	buildStates    = []BuildState{BuildQueued, BuildWaiting, BuildRunning, BuildSucceeded,
		BuildFailed, BuildSuperseded, BuildDeferred, BuildCancelled}
)

// Finished reports whether s is a final state.
func (s BuildState) Finished() bool {
	return slices.Contains(buildStates, s) && !slices.Contains(ActiveBuildStates, s)
}

var (
	// ErrBuildNotFound refuses an id no build has.
	ErrBuildNotFound = errors.New("build not found")
	// ErrBuildExists refuses an insert whose id is taken.
	ErrBuildExists = errors.New("build already exists")
	// ErrBuildInvalid refuses a build outside the schema's vocabulary.
	ErrBuildInvalid = errors.New("invalid build")
	// ErrBuildConflict refuses a write that would break a queue
	// invariant: a second running build of a key, or a second pending
	// branch-head row of a key and branch.
	ErrBuildConflict = errors.New("build conflicts with another")
)

// uniqueViolation is Postgres' SQLSTATE for a duplicate key.
const uniqueViolation = "23505"

// buildsPkey is the primary key's name: a duplicate id, not a broken
// queue invariant.
const buildsPkey = "image_builds_pkey"

// ImageBuild is one row of image_builds. Empty strings and nil pointers
// are NULL in the optional columns.
type ImageBuild struct {
	ID          string
	Image       string
	Environment string
	// Artifact is what the build makes, fixed at insert; Insert stores
	// BuildArtifactImage when it is empty.
	Artifact BuildArtifact
	Kind     BuildKind
	// Ref is the SHA or branch requested; SHA the commit resolved when
	// the build is claimed.
	Ref         string
	Branch      string
	SHA         string
	State       BuildState
	RequestedBy string
	Source      BuildSource
	NotBefore   *time.Time
	// CreatedAt is the database's now() when the insert gets it zero.
	CreatedAt  time.Time
	StartedAt  *time.Time
	FinishedAt *time.Time
	TaskName   string
	// TaskUID is the Kubernetes UID of the Task named TaskName; empty
	// when unknown.
	TaskUID string
	// Attempt counts from 1; the insert stores 1 when it is zero.
	Attempt int
	Result  json.RawMessage
	Reason  string
	// FirstSeenAt is when a branch-head row's first request arrived; nil
	// for a manual build.
	FirstSeenAt *time.Time
	// MergedIDs are the request ids coalesced into this row, oldest
	// first; nil when none.
	MergedIDs []string
	// CancelledBy is who cancelled the build, when the cancel said.
	CancelledBy string
}

// Validate checks the fields the schema constrains.
func (b ImageBuild) Validate() error {
	switch {
	case !ValidBuildID(b.ID):
		return fmt.Errorf("%w: id %q %s", ErrBuildInvalid, b.ID, BuildIDRule)
	case b.Image == "" || b.Environment == "" || b.Ref == "" || b.RequestedBy == "":
		return fmt.Errorf("%w %s: image, environment, ref and requested_by are required", ErrBuildInvalid, b.ID)
	case b.Artifact != "" && !slices.Contains(buildArtifacts, b.Artifact):
		return fmt.Errorf("%w %s: unknown artifact %q", ErrBuildInvalid, b.ID, b.Artifact)
	case !slices.Contains(buildKinds, b.Kind):
		return fmt.Errorf("%w %s: unknown kind %q", ErrBuildInvalid, b.ID, b.Kind)
	case !slices.Contains(buildSources, b.Source):
		return fmt.Errorf("%w %s: unknown source %q", ErrBuildInvalid, b.ID, b.Source)
	case !slices.Contains(buildStates, b.State):
		return fmt.Errorf("%w %s: unknown state %q", ErrBuildInvalid, b.ID, b.State)
	case b.Kind == BuildBranchHead && b.Branch == "":
		return fmt.Errorf("%w %s: a branch-head build needs its branch", ErrBuildInvalid, b.ID)
	case b.Attempt < 0:
		return fmt.Errorf("%w %s: attempt %d is negative", ErrBuildInvalid, b.ID, b.Attempt)
	case b.Result != nil && !json.Valid(b.Result):
		return fmt.Errorf("%w %s: result is not JSON", ErrBuildInvalid, b.ID)
	}
	for _, m := range b.MergedIDs {
		if !ValidBuildID(m) {
			return fmt.Errorf("%w %s: merged id %q %s", ErrBuildInvalid, b.ID, m, BuildIDRule)
		}
	}
	return nil
}

// ImageBuilds reads and writes image_builds, on the pool (Store.ImageBuilds)
// or in a transaction holding the image build lock (Store.WithImageBuilds).
type ImageBuilds struct{ q querier }

// ImageBuilds reads and writes image_builds outside any transaction.
func (s *Store) ImageBuilds() ImageBuilds { return ImageBuilds{q: s.pool} }

const imageBuildColumns = `id, image, environment, kind, ref, branch, sha, state, requested_by,
	source, not_before, created_at, started_at, finished_at, task_name, task_uid, attempt, result, reason,
	first_seen_at, merged_ids, cancelled_by, artifact`

// Insert stores a new build: ErrBuildExists when its id is taken,
// ErrBuildConflict when it would break a queue invariant.
func (ib ImageBuilds) Insert(ctx context.Context, b ImageBuild) error {
	if err := b.Validate(); err != nil {
		return err
	}
	var created *time.Time
	if !b.CreatedAt.IsZero() {
		created = &b.CreatedAt
	}
	_, err := ib.q.Exec(ctx, `INSERT INTO image_builds (`+imageBuildColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, coalesce($12, now()),
			$13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23)`,
		b.ID, b.Image, b.Environment, b.Kind, b.Ref, nullText(b.Branch), nullText(b.SHA), b.State,
		b.RequestedBy, b.Source, b.NotBefore, created, b.StartedAt, b.FinishedAt,
		nullText(b.TaskName), nullText(b.TaskUID), max(b.Attempt, 1), nullJSON(b.Result), nullText(b.Reason),
		b.FirstSeenAt, mergedIDs(b.MergedIDs), nullText(b.CancelledBy), artifactOf(b))
	return buildUniqueErr(err, b.ID)
}

// artifactOf is b's artifact as Insert stores it: an image when unset.
func artifactOf(b ImageBuild) BuildArtifact {
	if b.Artifact == "" {
		return BuildArtifactImage
	}
	return b.Artifact
}

// Update writes every mutable column of b (all but id, image,
// environment, artifact, kind, requested_by, source and created_at) as given, but
// for a zero Attempt, stored as 1 as Insert does: the scheduler owns the
// timestamps. ErrBuildNotFound when no row has b's
// id, ErrBuildConflict when the write would break a queue invariant.
func (ib ImageBuilds) Update(ctx context.Context, b ImageBuild) error {
	if err := b.Validate(); err != nil {
		return err
	}
	tag, err := ib.q.Exec(ctx, `UPDATE image_builds SET ref = $2, branch = $3, sha = $4, state = $5,
			not_before = $6, started_at = $7, finished_at = $8, task_name = $9, task_uid = $10, attempt = $11,
			result = $12, reason = $13, first_seen_at = $14, merged_ids = $15, cancelled_by = $16
		WHERE id = $1`,
		b.ID, b.Ref, nullText(b.Branch), nullText(b.SHA), b.State, b.NotBefore, b.StartedAt, b.FinishedAt,
		nullText(b.TaskName), nullText(b.TaskUID), max(b.Attempt, 1), nullJSON(b.Result), nullText(b.Reason),
		b.FirstSeenAt, mergedIDs(b.MergedIDs), nullText(b.CancelledBy))
	if err != nil {
		return buildUniqueErr(err, b.ID)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: %s", ErrBuildNotFound, b.ID)
	}
	return nil
}

func scanImageBuild(row pgx.CollectableRow) (ImageBuild, error) {
	var b ImageBuild
	var branch, sha, taskName, taskUID, reason, cancelledBy *string
	var result []byte
	err := row.Scan(&b.ID, &b.Image, &b.Environment, &b.Kind, &b.Ref, &branch, &sha, &b.State,
		&b.RequestedBy, &b.Source, &b.NotBefore, &b.CreatedAt, &b.StartedAt, &b.FinishedAt,
		&taskName, &taskUID, &b.Attempt, &result, &reason, &b.FirstSeenAt, &b.MergedIDs, &cancelledBy, &b.Artifact)
	if len(b.MergedIDs) == 0 {
		b.MergedIDs = nil
	}
	b.Branch, b.SHA, b.TaskName, b.TaskUID = textOf(branch), textOf(sha), textOf(taskName), textOf(taskUID)
	b.Reason, b.CancelledBy = textOf(reason), textOf(cancelledBy)
	if result != nil {
		b.Result = json.RawMessage(result)
	}
	return b, err
}

// buildUniqueErr turns a duplicate id into ErrBuildExists and a broken
// queue invariant (a unique index) into ErrBuildConflict.
func buildUniqueErr(err error, id string) error {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	switch {
	case !ok || pgErr.Code != uniqueViolation:
		return err
	case pgErr.ConstraintName == buildsPkey:
		return fmt.Errorf("%w: %s", ErrBuildExists, id)
	default:
		return fmt.Errorf("%w: %s (%s)", ErrBuildConflict, id, pgErr.ConstraintName)
	}
}

// mergedIDs is merged_ids as the NOT NULL column wants it.
func mergedIDs(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// nullText is s as a query argument, NULL when empty.
func nullText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// textOf is a nullable text column, "" for NULL.
func textOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
