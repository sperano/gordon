package storetest

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
)

// concurrentBuilders is how many sessions race to build one template.
const concurrentBuilders = 4

// testTemplate is a template name of the test's own, dropped when it ends.
func testTemplate(t *testing.T, admin string) string {
	t.Helper()
	name := templatePrefix + "test_" + Random(t)
	t.Cleanup(func() { dropNamed(t, admin, name) })
	return name
}

func dropNamed(t *testing.T, admin, name string) {
	t.Helper()
	Exec(t, admin, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
}

// databaseOID is name's OID, 0 when there is no such database.
func databaseOID(t *testing.T, admin, name string) uint32 {
	t.Helper()
	var oid uint32
	QueryRow(t, admin, "SELECT coalesce((SELECT oid FROM pg_database WHERE datname = $1), 0)", []any{name}, &oid)
	return oid
}

func ensure(t *testing.T, admin, name string) template {
	t.Helper()
	tmpl, err := ensureTemplate(context.Background(), admin, name)
	if err != nil {
		t.Fatalf("ensureTemplate: %v", err)
	}
	if tmpl.name != name {
		t.Fatalf("ensureTemplate = %q, want %q", tmpl.name, name)
	}
	return tmpl
}

// versionsOf opens a store on a copy of tmpl and returns its schema
// versions.
func versionsOf(t *testing.T, admin string, tmpl template) store.Versions {
	t.Helper()
	s, err := store.Open(context.Background(), createDatabase(t, admin, tmpl.createOptions()))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	vs, err := s.SchemaVersions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

func TestTemplateIsBuiltMigratedAndClosed(t *testing.T) {
	admin := AdminURL(t)
	tmpl := ensure(t, admin, testTemplate(t, admin))
	if vs, want := versionsOf(t, admin, tmpl), store.LatestVersions(); vs != want {
		t.Fatalf("copy of the template is at %+v, want %+v", vs, want)
	}
	var allowConn bool
	QueryRow(t, admin, "SELECT datallowconn FROM pg_database WHERE datname = $1", []any{tmpl.name}, &allowConn)
	if allowConn {
		t.Fatal("template accepts connections")
	}
	var version int
	var fsync string
	QueryRow(t, admin, "SELECT current_setting('server_version_num')::int, current_setting('fsync')", nil, &version, &fsync)
	if want := version >= minFileCopyVersion && fsync == "off"; tmpl.fileCopy != want {
		t.Fatalf("fileCopy = %v on server %d with fsync %s, want %v", tmpl.fileCopy, version, fsync, want)
	}
}

func TestTemplateIsReused(t *testing.T) {
	admin := AdminURL(t)
	name := testTemplate(t, admin)
	ensure(t, admin, name)
	first := databaseOID(t, admin, name)
	ensure(t, admin, name)
	if again := databaseOID(t, admin, name); again != first {
		t.Fatalf("template rebuilt: oid %d, then %d", first, again)
	}
}

func TestTemplateNameIsADigestPrefix(t *testing.T) {
	name := templateName()
	digest, ok := strings.CutPrefix(name, "gordon_template_")
	if !ok || !hexPrefix.MatchString(digest) || !strings.HasPrefix(store.MigrationsDigest(), digest) {
		t.Fatalf("templateName = %q, want gordon_template_ and the first 16 hex digits of %s",
			name, store.MigrationsDigest())
	}
}

// hexPrefix is the 16 hex digits of the digest a template name ends in.
var hexPrefix = regexp.MustCompile(`^[0-9a-f]{16}$`)

// TestOpenCopiesTheTemplate: a test's database is a copy of the
// template named by this build's migrations, already fully migrated.
func TestOpenCopiesTheTemplate(t *testing.T) {
	admin := AdminURL(t)
	dbURL, fromTemplate := migratedDatabase(t, admin)
	if !fromTemplate {
		t.Fatal("migratedDatabase did not use the template")
	}
	tmpl, err := sharedTemplate(context.Background(), admin)
	if err != nil || tmpl.name != templateName() {
		t.Fatalf("sharedTemplate = %+v, %v; want %q", tmpl, err, templateName())
	}
	s, err := store.Open(context.Background(), dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if applied, err := s.Migrate(context.Background()); err != nil || applied != 0 {
		t.Fatalf("Migrate on the copy applied %d, %v; want 0", applied, err)
	}
}

func TestOtherMigrationsGetAnotherTemplate(t *testing.T) {
	admin := AdminURL(t)
	// A template of other migrations (another name) is left alone and
	// a new one is built.
	stale, current := testTemplate(t, admin), testTemplate(t, admin)
	ensure(t, admin, stale)
	staleOID := databaseOID(t, admin, stale)
	ensure(t, admin, current)
	if oid := databaseOID(t, admin, current); oid == 0 || oid == staleOID {
		t.Fatalf("current template oid %d, stale %d: want a new database", oid, staleOID)
	}
	if databaseOID(t, admin, stale) != staleOID {
		t.Fatal("stale template changed")
	}
}

func TestTemplateBuildersRace(t *testing.T) {
	admin := AdminURL(t)
	name := testTemplate(t, admin)
	var wg sync.WaitGroup
	errs := make([]error, concurrentBuilders)
	for i := range concurrentBuilders {
		wg.Go(func() { _, errs[i] = ensureTemplate(context.Background(), admin, name) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatalf("concurrent ensureTemplate: %v", err)
	}
	if databaseOID(t, admin, name) == 0 {
		t.Fatal("no template after the race")
	}
	assertNoAbandonedBuilds(t, admin)
}

func assertNoAbandonedBuilds(t *testing.T, admin string) {
	t.Helper()
	var n int
	QueryRow(t, admin, "SELECT count(*) FROM ("+abandonedBuilds+") b", []any{buildPrefix}, &n)
	if n != 0 {
		t.Fatalf("%d abandoned template builds left", n)
	}
}

func TestAbandonedBuildIsDropped(t *testing.T) {
	admin := AdminURL(t)
	// No backend has PID 0: this build's builder is gone.
	abandoned := buildPrefix + "0_" + Random(t)
	Exec(t, admin, "CREATE DATABASE "+abandoned)
	t.Cleanup(func() { dropNamed(t, admin, abandoned) })
	live, err := pgx.Connect(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close(context.Background())
	building := buildPrefix + strconv.FormatUint(uint64(live.PgConn().PID()), 10) + "_" + Random(t)
	Exec(t, admin, "CREATE DATABASE "+building)
	t.Cleanup(func() { dropNamed(t, admin, building) })

	ensure(t, admin, testTemplate(t, admin))
	if databaseOID(t, admin, abandoned) != 0 {
		t.Fatal("abandoned build kept")
	}
	if databaseOID(t, admin, building) == 0 {
		t.Fatal("a live builder's build was dropped")
	}
}

// TestLostRenameIsSuccess: a builder finding the name taken when it
// renames (another builder finished first) uses that template and drops
// its own build.
func TestLostRenameIsSuccess(t *testing.T) {
	admin := AdminURL(t)
	name := testTemplate(t, admin)
	ensure(t, admin, name)
	winner := databaseOID(t, admin, name)
	conn, err := pgx.Connect(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if err := buildTemplate(context.Background(), conn, admin, name); err != nil {
		t.Fatalf("buildTemplate onto a taken name: %v", err)
	}
	if databaseOID(t, admin, name) != winner {
		t.Fatal("the first template was replaced")
	}
	var left int
	QueryRow(t, admin, "SELECT count(*) FROM pg_database WHERE starts_with(datname, $1)",
		[]any{buildPrefix + strconv.FormatUint(uint64(conn.PgConn().PID()), 10) + "_"}, &left)
	if left != 0 {
		t.Fatal("losing build not dropped")
	}
}

// TestCopiesAreIndependent: what one test writes reaches neither the
// template nor a later test's copy.
func TestCopiesAreIndependent(t *testing.T) {
	const marker = 1_000_000
	_, first := Open(t)
	Exec(t, first, "INSERT INTO schema_migrations (version) VALUES ($1)", marker)
	s, second := Open(t)
	if first == second {
		t.Fatal("two tests share a database")
	}
	vs, err := s.SchemaVersions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := store.LatestVersions(); vs != want {
		t.Fatalf("second copy at %+v, want %+v", vs, want)
	}
}

// TestOpenFallsBackWithoutTemplate: when the template cannot be built,
// Open migrates an empty database instead.
func TestOpenFallsBackWithoutTemplate(t *testing.T) {
	admin := AdminURL(t)
	templatesMu.Lock()
	saved, had := templates[admin]
	templates[admin] = templateResult{err: errors.New("test: no template")}
	templatesMu.Unlock()
	t.Cleanup(func() {
		templatesMu.Lock()
		defer templatesMu.Unlock()
		delete(templates, admin)
		if had {
			templates[admin] = saved
		}
	})
	s, _ := Open(t)
	vs, err := s.SchemaVersions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := store.LatestVersions(); vs != want {
		t.Fatalf("fallback database at %+v, want %+v", vs, want)
	}
}

func TestCreateOptions(t *testing.T) {
	cases := []struct {
		tmpl template
		want string
	}{
		{template{name: "gordon_template_ab"}, ` TEMPLATE "gordon_template_ab"`},
		{template{name: "gordon_template_ab", fileCopy: true}, ` TEMPLATE "gordon_template_ab" STRATEGY FILE_COPY`},
	}
	for _, tc := range cases {
		if got := tc.tmpl.createOptions(); got != tc.want {
			t.Errorf("createOptions(%+v) = %q, want %q", tc.tmpl, got, tc.want)
		}
	}
}
