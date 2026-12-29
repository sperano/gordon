package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// imageBuildArtifactMigration adds image_builds.artifact.
const imageBuildArtifactMigration = "202612292243_image_build_artifact.sql"

// insertBuildWithoutArtifact inserts a queued manual build the way a pod
// older than imageBuildArtifactMigration does: without the column.
func insertBuildWithoutArtifact(t *testing.T, dbURL, id string) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO image_builds (id, image, environment, kind, ref, state, requested_by, source)
		VALUES ($1, 'app', 'prod', 'manual', 'main', 'queued', 'eric', 'api')`, id)
}

// TestMigrateImageBuildArtifactReadsOldRowsAsImages: a row written before
// the migration, and one an older pod inserts after it without the
// column, both read back as image builds.
func TestMigrateImageBuildArtifactReadsOldRowsAsImages(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, imageBuildArtifactMigration); err != nil {
		t.Fatal(err)
	}
	insertBuildWithoutArtifact(t, dbURL, "before")
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	insertBuildWithoutArtifact(t, dbURL, "older-pod")
	for _, id := range []string{"before", "older-pod"} {
		got, err := s.ImageBuilds().Get(ctx, id)
		if err != nil {
			t.Fatalf("Get(%s): %v", id, err)
		}
		if got.Artifact != store.BuildArtifactImage {
			t.Errorf("%s: artifact %q, want %q", id, got.Artifact, store.BuildArtifactImage)
		}
	}
}
