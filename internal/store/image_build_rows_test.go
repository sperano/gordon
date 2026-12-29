package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// execBuildErr runs sql on dbURL as its owner and returns its error.
func execBuildErr(dbURL, sql string, args ...any) error {
	conn, err := pgx.Connect(context.Background(), dbURL)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	_, err = conn.Exec(context.Background(), sql, args...)
	return err
}

func minimalBuild(id string) store.ImageBuild {
	return store.ImageBuild{ID: id, Image: "vigie", Environment: "hollingsworth", Kind: store.BuildManual,
		Ref: "main", State: store.BuildQueued, RequestedBy: "eric", Source: store.BuildSourceAPI}
}

func TestImageBuildInsertAndGetEveryField(t *testing.T) {
	ctx := context.Background()
	s, _ := storetest.Open(t)
	at := func(sec int) *time.Time {
		v := time.Date(2026, 11, 28, 12, 0, sec, 0, time.UTC)
		return &v
	}
	want := store.ImageBuild{
		ID: "req-42", Image: "puckdb", Environment: "hollingsworth", Artifact: store.BuildArtifactTestFlight,
		Kind: store.BuildBranchHead,
		Ref:  "main", Branch: "main", SHA: strings.Repeat("a", 40), State: store.BuildFailed,
		RequestedBy: "push", Source: store.BuildSourcePush, NotBefore: at(1), CreatedAt: *at(0),
		StartedAt: at(2), FinishedAt: at(3), TaskName: "img-puckdb-req-42", Attempt: 2,
		Result: json.RawMessage(`{"status": "failed"}`), Reason: "build step failed",
		FirstSeenAt: at(0), MergedIDs: []string{"req-43", "req-44"}, CancelledBy: "eric",
		TaskUID: "0b9a6c1e-3f4d-4a8e-9c2b-7d5e1f6a8b90",
	}
	if err := s.ImageBuilds().Insert(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err := s.ImageBuilds().Get(ctx, want.ID)
	if err != nil {
		t.Fatal(err)
	}
	got = buildUTC(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Get =\n%+v\nwant\n%+v", got, want)
	}
}

func TestImageBuildInsertDefaults(t *testing.T) {
	ctx := context.Background()
	s, _ := storetest.Open(t)
	if err := s.ImageBuilds().Insert(ctx, minimalBuild("r1")); err != nil {
		t.Fatal(err)
	}
	got, err := s.ImageBuilds().Get(ctx, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Attempt != 1 || got.CreatedAt.IsZero() || got.Branch != "" || got.SHA != "" ||
		got.NotBefore != nil || got.StartedAt != nil || got.FinishedAt != nil ||
		got.TaskName != "" || got.Result != nil || got.Reason != "" ||
		got.FirstSeenAt != nil || got.MergedIDs != nil || got.CancelledBy != "" || got.TaskUID != "" {
		t.Fatalf("Get = %+v, want attempt 1, created_at set, the rest empty", got)
	}
}

func TestImageBuildInsertRefusesADuplicateID(t *testing.T) {
	ctx := context.Background()
	s, _ := storetest.Open(t)
	if err := s.ImageBuilds().Insert(ctx, minimalBuild("dup")); err != nil {
		t.Fatal(err)
	}
	if err := s.ImageBuilds().Insert(ctx, minimalBuild("dup")); !errors.Is(err, store.ErrBuildExists) {
		t.Fatalf("second Insert = %v, want ErrExists", err)
	}
}

func TestImageBuildInsertRefusesAnInvalidBuild(t *testing.T) {
	s, _ := storetest.Open(t)
	b := minimalBuild("bad")
	b.State = "paused"
	if err := s.ImageBuilds().Insert(context.Background(), b); !errors.Is(err, store.ErrBuildInvalid) {
		t.Fatalf("Insert = %v, want ErrInvalid", err)
	}
}

func TestImageBuildSchemaRefusesValuesOutsideTheVocabulary(t *testing.T) {
	_, dbURL := storetest.Open(t)
	const insert = `INSERT INTO image_builds (id, image, environment, kind, ref, state, requested_by, source)
		VALUES ($1, 'vigie', 'hollingsworth', $2, 'main', $3, 'eric', $4)`
	cases := [][]any{
		{"", "manual", "queued", "api"},
		{"a_b", "manual", "queued", "api"},
		{"Req-1", "manual", "queued", "api"},
		{"-req", "manual", "queued", "api"},
		{"req-", "manual", "queued", "api"},
		{"h", "branch-head", "queued", "api"},
		{strings.Repeat("a", store.MaxBuildIDLength+1), "manual", "queued", "api"},
		{"k", "nightly", "queued", "api"},
		{"s", "manual", "paused", "api"},
		{"o", "manual", "queued", "cron"},
	}
	for _, args := range cases {
		if err := execBuildErr(dbURL, insert, args...); err == nil || !strings.Contains(err.Error(), "SQLSTATE 23514") {
			t.Errorf("insert %v: err = %v, want a check violation", args, err)
		}
	}
}

func TestImageBuildSchemaRefusesAnAttemptBelowOne(t *testing.T) {
	_, dbURL := storetest.Open(t)
	const insert = `INSERT INTO image_builds (id, image, environment, kind, ref, state, requested_by, source, attempt)
		VALUES ('a', 'vigie', 'hollingsworth', 'manual', 'main', 'queued', 'eric', 'api', 0)`
	if err := execBuildErr(dbURL, insert); err == nil || !strings.Contains(err.Error(), "SQLSTATE 23514") {
		t.Fatalf("insert with attempt 0: err = %v, want a check violation", err)
	}
}

func TestImageBuildGetUnknownID(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.ImageBuilds().Get(context.Background(), "nope"); !errors.Is(err, store.ErrBuildNotFound) {
		t.Fatalf("Get = %v, want ErrNotFound", err)
	}
}

func validBuild() store.ImageBuild {
	return store.ImageBuild{ID: "req-1", Image: "vigie", Environment: "hollingsworth", Kind: store.BuildManual,
		Ref: "main", State: store.BuildQueued, RequestedBy: "eric", Source: store.BuildSourceAPI}
}

func TestImageBuildValidate(t *testing.T) {
	if err := validBuild().Validate(); err != nil {
		t.Fatalf("valid build: %v", err)
	}
	cases := []struct {
		name string
		edit func(*store.ImageBuild)
		want string
	}{
		{"empty id", func(b *store.ImageBuild) { b.ID = "" }, `invalid build: id "" must be 1 to 30 of [a-z0-9-], starting and ending with a letter or digit`},
		{"id too long", func(b *store.ImageBuild) { b.ID = strings.Repeat("a", store.MaxBuildIDLength+1) },
			`invalid build: id "` + strings.Repeat("a", store.MaxBuildIDLength+1) + `" must be 1 to 30 of [a-z0-9-], starting and ending with a letter or digit`},
		{"uppercase id", func(b *store.ImageBuild) { b.ID = "Req-1" }, `invalid build: id "Req-1" must be 1 to 30 of [a-z0-9-], starting and ending with a letter or digit`},
		{"id with underscore", func(b *store.ImageBuild) { b.ID = "a_b" }, `invalid build: id "a_b" must be 1 to 30 of [a-z0-9-], starting and ending with a letter or digit`},
		{"id ending in a dash", func(b *store.ImageBuild) { b.ID = "req-" }, `invalid build: id "req-" must be 1 to 30 of [a-z0-9-], starting and ending with a letter or digit`},
		{"id starting with a dash", func(b *store.ImageBuild) { b.ID = "-req" }, `invalid build: id "-req" must be 1 to 30 of [a-z0-9-], starting and ending with a letter or digit`},
		{"no image", func(b *store.ImageBuild) { b.Image = "" }, "invalid build req-1: image, environment, ref and requested_by are required"},
		{"no environment", func(b *store.ImageBuild) { b.Environment = "" }, "invalid build req-1: image, environment, ref and requested_by are required"},
		{"no ref", func(b *store.ImageBuild) { b.Ref = "" }, "invalid build req-1: image, environment, ref and requested_by are required"},
		{"no requester", func(b *store.ImageBuild) { b.RequestedBy = "" }, "invalid build req-1: image, environment, ref and requested_by are required"},
		{"artifact", func(b *store.ImageBuild) { b.Artifact = "apk" }, `invalid build req-1: unknown artifact "apk"`},
		{"kind", func(b *store.ImageBuild) { b.Kind = "nightly" }, `invalid build req-1: unknown kind "nightly"`},
		{"source", func(b *store.ImageBuild) { b.Source = "cron" }, `invalid build req-1: unknown source "cron"`},
		{"state", func(b *store.ImageBuild) { b.State = "paused" }, `invalid build req-1: unknown state "paused"`},
		{"branch-head without branch", func(b *store.ImageBuild) { b.Kind = store.BuildBranchHead },
			"invalid build req-1: a branch-head build needs its branch"},
		{"attempt", func(b *store.ImageBuild) { b.Attempt = -1 }, "invalid build req-1: attempt -1 is negative"},
		{"result", func(b *store.ImageBuild) { b.Result = json.RawMessage("{") }, "invalid build req-1: result is not JSON"},
		{"merged id", func(b *store.ImageBuild) { b.MergedIDs = []string{"req-2", "Req_3"} },
			`invalid build req-1: merged id "Req_3" must be 1 to 30 of [a-z0-9-], starting and ending with a letter or digit`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := validBuild()
			tc.edit(&b)
			err := b.Validate()
			if !errors.Is(err, store.ErrBuildInvalid) || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestImageBuildIDsOfTheExtremeLengthsAreValid(t *testing.T) {
	for _, id := range []string{"a", "a-" + strings.Repeat("b", store.MaxBuildIDLength-2)} {
		b := validBuild()
		b.ID = id
		if err := b.Validate(); err != nil {
			t.Fatalf("Validate(%q) = %v", id, err)
		}
	}
}

func TestImageBuildStateFinished(t *testing.T) {
	for s, want := range map[store.BuildState]bool{
		store.BuildQueued: false, store.BuildWaiting: false, store.BuildRunning: false,
		store.BuildSucceeded: true, store.BuildFailed: true, store.BuildSuperseded: true,
		store.BuildDeferred: true, store.BuildCancelled: true, "paused": false,
	} {
		if got := s.Finished(); got != want {
			t.Errorf("%s.Finished() = %v, want %v", s, got, want)
		}
	}
}

func TestImageBuildValidID(t *testing.T) {
	for id, want := range map[string]bool{
		"a": true, "20261128-120000-ab12": true, strings.Repeat("a", store.MaxBuildIDLength): true,
		"": false, strings.Repeat("a", store.MaxBuildIDLength+1): false, "Req-1": false, "-a": false,
		"a-": false, "a_b": false,
	} {
		if got := store.ValidBuildID(id); got != want {
			t.Errorf("ValidBuildID(%q) = %v, want %v", id, got, want)
		}
	}
	if want := "must be 1 to 30 of [a-z0-9-], starting and ending with a letter or digit"; store.BuildIDRule != want {
		t.Errorf("BuildIDRule = %q, want %q", store.BuildIDRule, want)
	}
}
