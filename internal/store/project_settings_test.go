package store_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// settingsCheckViolation is the SQLSTATE of a refused CHECK constraint.
const settingsCheckViolation = "23514"

// settingsEditor is who the tests' edits are made by.
const settingsEditor = "eric"

// gordonEdit is gordonSettings as an edit by settingsEditor.
func gordonEdit() store.ProjectSettings {
	p := gordonSettings()
	p.UpdatedBy = settingsEditor
	return p
}

func gordonSettings() store.ProjectSettings {
	return store.ProjectSettings{Project: "gordon", DefaultAgent: "claude-fable", DefaultMode: store.ModeDo,
		DefaultEffort: "high", Reviewers: []string{"pr-challenger", "idiomatic-go"}, ConcurrencySlots: 2}
}

// withoutTime is p with UpdatedAt cleared, and its cores and memory
// defaults and its chat and planning agents when it sets none (a read
// always sets them), for comparing what was stored with a write that
// gave none.
func withoutTime(p store.ProjectSettings) store.ProjectSettings {
	p.UpdatedAt = time.Time{}
	if p.Resources != nil && *p.Resources == (store.ResourceDefaults{}) {
		p.Resources = nil
	}
	if p.SessionAgents != nil && *p.SessionAgents == (store.SessionAgents{}) {
		p.SessionAgents = nil
	}
	return p
}

func TestSeedProjectSettingsNeverOverwrites(t *testing.T) {
	s, _ := storetest.Open(t)
	other := store.ProjectSettings{Project: "vigie", DefaultAgent: "claude-opus", DefaultMode: store.ModeDo}
	if n, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings(), other}); n != 2 || err != nil {
		t.Fatalf("SeedProjectSettings = %d, %v; want 2 inserted", n, err)
	}
	got, err := s.ProjectSettings(ctx, "gordon")
	if err != nil || !reflect.DeepEqual(withoutTime(got), gordonSettings()) || got.UpdatedAt.IsZero() {
		t.Fatalf("gordon settings = %+v, %v; want %+v with its update time", got, err, gordonSettings())
	}
	// nil reviewers are stored as an empty list, an empty effort as NULL.
	want := other
	want.Reviewers = []string{}
	if got, err := s.ProjectSettings(ctx, "vigie"); err != nil || !reflect.DeepEqual(withoutTime(got), want) {
		t.Fatalf("vigie settings = %+v, %v; want %+v", got, err, want)
	}
	reseed := gordonSettings()
	reseed.DefaultAgent = "claude-opus"
	if n, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{reseed}); n != 0 || err != nil {
		t.Fatalf("reseed = %d, %v; want nothing inserted", n, err)
	}
	if got, _ := s.ProjectSettings(ctx, "gordon"); got.DefaultAgent != "claude-fable" {
		t.Fatalf("reseed overwrote the agent: %q", got.DefaultAgent)
	}
	if n, err := s.SeedProjectSettings(ctx, nil); n != 0 || err != nil {
		t.Fatalf("empty seed = %d, %v", n, err)
	}
}

func TestSeedProjectSettingsIsAllOrNothing(t *testing.T) {
	s, _ := storetest.Open(t)
	bad := gordonSettings()
	bad.Project, bad.DefaultMode = "vigie", store.ModeOps
	_, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings(), bad})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != settingsCheckViolation || !strings.HasPrefix(err.Error(), "seeding project vigie: ") {
		t.Fatalf("seeding an ops default = %v, want vigie's check violation", err)
	}
	if _, err := s.ProjectSettings(ctx, "gordon"); !errors.Is(err, store.ErrNoProjectSettings) {
		t.Fatalf("gordon after a failed seed = %v, want no settings", err)
	}
}

func TestUpdateProjectSettings(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.UpdateProjectSettings(ctx, gordonEdit()); !errors.Is(err, store.ErrNoProjectSettings) {
		t.Fatalf("update before the seed = %v, want no settings", err)
	}
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE project_settings SET updated_at = now() - interval '1 hour'`)
	before, _ := s.ProjectSettings(ctx, "gordon")
	edit := store.ProjectSettings{Project: "gordon", Color: "blue", DefaultAgent: "claude-opus", DefaultMode: store.ModeAsk,
		ConcurrencySlots: 0, FixSuggestions: true, UpdatedAt: time.Unix(1, 0), UpdatedBy: settingsEditor}
	got, err := s.UpdateProjectSettings(ctx, edit)
	want := edit
	want.Reviewers, want.UpdatedAt = []string{}, time.Time{}
	if err != nil || !reflect.DeepEqual(withoutTime(got), want) || !got.UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("UpdateProjectSettings = %+v, %v; want %+v with a newer update time than %v", got, err, want, before.UpdatedAt)
	}
	if read, err := s.ProjectSettings(ctx, "gordon"); err != nil || !reflect.DeepEqual(read, got) {
		t.Fatalf("read back %+v, %v; want %+v", read, err, got)
	}
	edit.Color = ""
	cleared, err := s.UpdateProjectSettings(ctx, edit)
	if err != nil || cleared.Color != "" {
		t.Fatalf("clear project color = %+v, %v; want empty color", cleared, err)
	}
	if read, err := s.ProjectSettings(ctx, "gordon"); err != nil || !reflect.DeepEqual(read, cleared) {
		t.Fatalf("read cleared settings = %+v, %v; want %+v", read, err, cleared)
	}
	if _, err := s.ProjectSettings(ctx, "nope"); !errors.Is(err, store.ErrNoProjectSettings) {
		t.Fatalf("unknown project = %v, want no settings", err)
	}
}

func TestUpdateProjectSettingsPreservingColor(t *testing.T) {
	s, _ := storetest.Open(t)
	seed := gordonSettings()
	seed.Color = "green"
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{seed}); err != nil {
		t.Fatal(err)
	}
	edit := gordonEdit()
	edit.Color = "blue"
	got, err := s.UpdateProjectSettingsPreservingColor(ctx, edit)
	if err != nil || got.Color != "green" || got.DefaultAgent != edit.DefaultAgent {
		t.Fatalf("UpdateProjectSettingsPreservingColor = %+v, %v; want green and agent %q", got, err, edit.DefaultAgent)
	}
	unchanged := got.UpdatedAt
	edit.DefaultAgent = "claude-opus"
	got, err = s.UpdateProjectSettingsPreservingColorIf(ctx, edit, unchanged)
	if err != nil || got.Color != "green" || got.DefaultAgent != "claude-opus" {
		t.Fatalf("UpdateProjectSettingsPreservingColorIf = %+v, %v; want green and claude-opus", got, err)
	}
	stale := edit
	stale.DefaultAgent = "gpt-sol"
	if _, err := s.UpdateProjectSettingsPreservingColorIf(ctx, stale, unchanged); !errors.Is(err, store.ErrSettingsChanged) {
		t.Fatalf("stale UpdateProjectSettingsPreservingColorIf = %v, want ErrSettingsChanged", err)
	}
	if read, err := s.ProjectSettings(ctx, "gordon"); err != nil || !reflect.DeepEqual(read, got) {
		t.Fatalf("read after stale preserving update = %+v, %v; want %+v", read, err, got)
	}
}

func TestProjectColorConstraint(t *testing.T) {
	for _, color := range []string{"red", "#ABCDEF", "#abc", "#abcdeg", "#abcdef0", "abcdef"} {
		t.Run(color, func(t *testing.T) {
			s, _ := storetest.Open(t)
			bad := gordonSettings()
			bad.Color = color
			_, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{bad})
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != settingsCheckViolation {
				t.Fatalf("seeding color %q = %v, want check violation", color, err)
			}
		})
	}
}

// TestProjectRGBColor: an RGB color is stored and read back as written,
// by the seed and by an edit.
func TestProjectRGBColor(t *testing.T) {
	s, _ := storetest.Open(t)
	seed := gordonSettings()
	seed.Color = "#1a2b3c"
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{seed}); err != nil {
		t.Fatal(err)
	}
	if read, err := s.ProjectSettings(ctx, "gordon"); err != nil || read.Color != "#1a2b3c" {
		t.Fatalf("seeded RGB color = %q, %v; want #1a2b3c", read.Color, err)
	}
	edit := gordonEdit()
	edit.Color = "#ff00aa"
	got, err := s.UpdateProjectSettings(ctx, edit)
	if err != nil || got.Color != "#ff00aa" {
		t.Fatalf("UpdateProjectSettings RGB color = %+v, %v; want #ff00aa", got, err)
	}
	if read, err := s.ProjectSettings(ctx, "gordon"); err != nil || read.Color != "#ff00aa" {
		t.Fatalf("read back RGB color = %q, %v; want #ff00aa", read.Color, err)
	}
}

const vikunjaRunNamesV2Version = 29

func TestProjectColorMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, vikunjaRunNamesV2Version); err != nil {
		t.Fatal(err)
	}
	const hasColor = `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_name = 'project_settings' AND column_name = 'color')`
	var before, after bool
	storetest.QueryRow(t, dbURL, hasColor, nil, &before)
	if before {
		t.Fatal("project_settings.color exists before 0030")
	}
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-vikunjaRunNamesV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want %d migrations", n, err, latest.V2-vikunjaRunNamesV2Version)
	}
	storetest.QueryRow(t, dbURL, hasColor, nil, &after)
	if !after {
		t.Fatal("project_settings.color missing after 0030")
	}
}

func TestUpdateProjectSettingsRecordsEachEditor(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ProjectSettings(ctx, "gordon"); err != nil || got.UpdatedBy != "" {
		t.Fatalf("seeded row's editor = %q, %v; want none", got.UpdatedBy, err)
	}
	anonymous := gordonSettings()
	anonymous.DefaultAgent = "claude-opus"
	if _, err := s.UpdateProjectSettings(ctx, anonymous); !errors.Is(err, store.ErrNoEditor) {
		t.Fatalf("edit without an editor = %v, want ErrNoEditor", err)
	}
	if got, _ := s.ProjectSettings(ctx, "gordon"); got.DefaultAgent != "claude-fable" {
		t.Fatalf("refused edit stored its agent %q", got.DefaultAgent)
	}
	for _, editor := range []string{settingsEditor, "akadmin"} {
		edit := gordonSettings()
		edit.UpdatedBy = editor
		if got, err := s.UpdateProjectSettings(ctx, edit); err != nil || got.UpdatedBy != editor {
			t.Fatalf("edit by %s = %+v, %v; want it recorded", editor, got, err)
		}
		if got, err := s.ProjectSettings(ctx, "gordon"); err != nil || got.UpdatedBy != editor {
			t.Fatalf("read back after %s's edit: editor %q, %v", editor, got.UpdatedBy, err)
		}
	}
}

func TestProjectSettingsChecks(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*store.ProjectSettings){
		"label mode":     func(p *store.ProjectSettings) { p.DefaultMode = store.ModeAWSApply },
		"no agent":       func(p *store.ProjectSettings) { p.DefaultAgent = "" },
		"negative slots": func(p *store.ProjectSettings) { p.ConcurrencySlots = -1 },
	} {
		p := gordonEdit()
		edit(&p)
		_, err := s.UpdateProjectSettings(ctx, p)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != settingsCheckViolation {
			t.Errorf("%s: UpdateProjectSettings = %v, want a check violation", name, err)
		}
	}
}

// TestProjectSettingsRefusesEmptyEditor pins the column's CHECK: the
// store refuses an empty editor before any SQL, so only a direct write
// reaches it.
func TestProjectSettingsRefusesEmptyEditor(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `UPDATE project_settings SET updated_by = '' WHERE project = 'gordon'`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != settingsCheckViolation {
		t.Fatalf("empty updated_by = %v, want a check violation", err)
	}
}

func TestGrantProjectSettings(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	if n, err := ws.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); n != 1 || err != nil {
		t.Fatalf("worker SeedProjectSettings = %d, %v", n, err)
	}
	if n, err := ws.SeedTasks(ctx, []store.TaskRow{taskRow(1, store.StatusBacklog)}, nil); n != 1 || err != nil {
		t.Fatalf("worker SyncTasks inheriting the settings = %d, %v", n, err)
	}
	if _, err := ws.UpdateProjectSettings(ctx, gordonEdit()); !denied(err) {
		t.Fatalf("worker UpdateProjectSettings = %v, want permission denied", err)
	}
	if _, err := rs.ProjectSettings(ctx, "gordon"); err != nil {
		t.Fatalf("receiver ProjectSettings: %v", err)
	}
	edit := gordonEdit()
	edit.DefaultMode = store.ModeAsk
	if got, err := rs.UpdateProjectSettings(ctx, edit); err != nil || got.DefaultMode != store.ModeAsk ||
		got.UpdatedBy != settingsEditor {
		t.Fatalf("receiver UpdateProjectSettings = %+v, %v", got, err)
	}
	if _, err := rs.SeedProjectSettings(ctx, []store.ProjectSettings{{Project: "vigie", DefaultAgent: "a",
		DefaultMode: store.ModeDo}}); !denied(err) {
		t.Fatalf("receiver SeedProjectSettings = %v, want permission denied", err)
	}
	for who, user := range map[string]string{"worker": worker, "receiver": receiver} {
		conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, user, rolePassword))
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{`UPDATE project_settings SET project = 'other'`,
			`UPDATE project_settings SET created_at = now()`, `DELETE FROM project_settings`} {
			if _, err := conn.Exec(ctx, q); !denied(err) {
				t.Errorf("%s %s = %v, want permission denied", who, q, err)
			}
		}
		conn.Close(ctx)
	}
}

// TestUpdateProjectSettingsIf: an edit of the row as it was read is
// written; one of a row edited since, or of no row, is refused and
// writes nothing.
func TestUpdateProjectSettingsIf(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.UpdateProjectSettingsIf(ctx, gordonEdit(), time.Now()); !errors.Is(err, store.ErrNoProjectSettings) {
		t.Fatalf("conditional update before the seed = %v, want no settings", err)
	}
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	read, _ := s.ProjectSettings(ctx, "gordon")
	edit := gordonEdit()
	edit.DefaultMode = store.ModeAsk
	first, err := s.UpdateProjectSettingsIf(ctx, edit, read.UpdatedAt)
	if err != nil || first.DefaultMode != store.ModeAsk || first.UpdatedBy != settingsEditor ||
		!first.UpdatedAt.After(read.UpdatedAt) {
		t.Fatalf("conditional update of the row as read = %+v, %v", first, err)
	}
	stale := gordonEdit()
	stale.DefaultAgent = "claude-opus"
	if _, err := s.UpdateProjectSettingsIf(ctx, stale, read.UpdatedAt); !errors.Is(err, store.ErrSettingsChanged) {
		t.Fatalf("conditional update of a row edited since = %v, want ErrSettingsChanged", err)
	}
	if got, _ := s.ProjectSettings(ctx, "gordon"); !reflect.DeepEqual(got, first) {
		t.Fatalf("a refused edit changed the row: %+v, want %+v", got, first)
	}
	anonymous := gordonSettings()
	if _, err := s.UpdateProjectSettingsIf(ctx, anonymous, first.UpdatedAt); !errors.Is(err, store.ErrNoEditor) {
		t.Fatalf("conditional update without an editor = %v, want ErrNoEditor", err)
	}
}

// TestWebRoleEditsProjectSettings: the web role writes a project's
// defaults and their editor (the settings page), both ways, and creates
// no row.
func TestWebRoleEditsProjectSettings(t *testing.T) {
	owner, web, _, _ := webRole(t)
	if _, err := owner.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	edit := gordonEdit()
	edit.ConcurrencySlots = 5
	got, err := web.UpdateProjectSettings(ctx, edit)
	if err != nil || got.ConcurrencySlots != 5 || got.UpdatedBy != settingsEditor {
		t.Fatalf("web UpdateProjectSettings = %+v, %v", got, err)
	}
	edit.ConcurrencySlots = 7
	if got, err = web.UpdateProjectSettingsIf(ctx, edit, got.UpdatedAt); err != nil || got.ConcurrencySlots != 7 {
		t.Fatalf("web UpdateProjectSettingsIf = %+v, %v", got, err)
	}
	if _, err := web.SeedProjectSettings(ctx, []store.ProjectSettings{{Project: "vigie", DefaultAgent: "a",
		DefaultMode: store.ModeDo}}); !denied(err) {
		t.Fatalf("web SeedProjectSettings = %v, want permission denied", err)
	}
}
