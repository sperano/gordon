package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// resourceDefaultSettingsMigration adds the project and global settings'
// cores and memory defaults.
const resourceDefaultSettingsMigration = "202612242242_resource_default_settings.sql"

// TestMigrateResourceDefaultSettings: a database migrated up to the
// resource defaults applies them on top: the global row and an existing
// project set none, so the dispatch file's defaults still decide.
func TestMigrateResourceDefaultSettings(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, resourceDefaultSettingsMigration); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
		VALUES ('gordon', 'claude-opus', 'do', 1)`)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	none := &store.ResourceDefaults{}
	if g, err := s.GlobalSettings(ctx); err != nil || !reflect.DeepEqual(g.Resources, none) {
		t.Fatalf("GlobalSettings = %+v, %v; want no defaults", g, err)
	}
	if p, err := s.ProjectSettings(ctx, "gordon"); err != nil || !reflect.DeepEqual(p.Resources, none) {
		t.Fatalf("ProjectSettings = %+v, %v; want no defaults", p, err)
	}
}

// setGlobalDefaults writes the global settings' cores and memory
// defaults, failing the test on an error.
func setGlobalDefaults(t *testing.T, s *store.Store, d store.ResourceDefaults) {
	t.Helper()
	if _, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: true, Resources: &d,
		UpdatedBy: settingsEditor}); err != nil {
		t.Fatal(err)
	}
}

// TestUpdateSettingsResourceDefaults: an edit with defaults writes them
// ("" storing NULL), one without keeps the stored ones, for the global
// and the project settings alike.
func TestUpdateSettingsResourceDefaults(t *testing.T) {
	s, _ := storetest.Open(t)
	set := store.ResourceDefaults{Cores: "cores:8", Memory: "memory:16"}
	setGlobalDefaults(t, s, set)
	g, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: false, UpdatedBy: settingsEditor})
	if err != nil || !reflect.DeepEqual(g.Resources, &set) || g.AutoMerge {
		t.Fatalf("edit without defaults = %+v, %v; want %+v kept, auto merge off", g, err, set)
	}
	setGlobalDefaults(t, s, store.ResourceDefaults{Memory: "memory:4"})
	if g, err := s.GlobalSettings(ctx); err != nil || !reflect.DeepEqual(g.Resources, &store.ResourceDefaults{Memory: "memory:4"}) {
		t.Fatalf("GlobalSettings = %+v, %v; want only memory:4", g, err)
	}
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	edit := gordonSettings()
	edit.UpdatedBy, edit.Resources = settingsEditor, &set
	if p, err := s.UpdateProjectSettings(ctx, edit); err != nil || !reflect.DeepEqual(p.Resources, &set) {
		t.Fatalf("UpdateProjectSettings = %+v, %v; want %+v", p, err, set)
	}
	edit.Resources, edit.ConcurrencySlots = nil, 5
	p, err := s.UpdateProjectSettingsPreservingColor(ctx, edit)
	if err != nil || !reflect.DeepEqual(p.Resources, &set) || p.ConcurrencySlots != 5 {
		t.Fatalf("edit without defaults = %+v, %v; want %+v kept, 5 slots", p, err, set)
	}
	edit.Resources = &store.ResourceDefaults{Cores: "cores:2"}
	if p, err := s.UpdateProjectSettingsIf(ctx, edit, p.UpdatedAt); err != nil || !reflect.DeepEqual(p.Resources, edit.Resources) {
		t.Fatalf("UpdateProjectSettingsIf = %+v, %v; want %+v", p, err, *edit.Resources)
	}
}

// TestResourceDefaultsResolve: a project's defaults are read at each
// level, its own settings' (none without a settings row) and the global
// ones, a project's set one not hiding the global one, so dispatch can
// skip an unlisted project default for the global one. The task and
// linked-task reads carry them with the row's choices.
func TestResourceDefaultsResolve(t *testing.T) {
	s, dbURL := storetest.Open(t)
	own := gordonSettings()
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{own}); err != nil {
		t.Fatal(err)
	}
	if d, err := s.ResourceDefaults(ctx, "gordon"); err != nil || d != (store.ResourceDefaultLevels{}) {
		t.Fatalf("ResourceDefaults(gordon) = %+v, %v; want none", d, err)
	}
	setGlobalDefaults(t, s, store.ResourceDefaults{Cores: "cores:4", Memory: "memory:8"})
	own.UpdatedBy, own.Resources = settingsEditor, &store.ResourceDefaults{Cores: "cores:8"}
	if _, err := s.UpdateProjectSettings(ctx, own); err != nil {
		t.Fatal(err)
	}
	global := store.ResourceDefaults{Cores: "cores:4", Memory: "memory:8"}
	for project, want := range map[string]store.ResourceDefaultLevels{
		"gordon": {Project: store.ResourceDefaults{Cores: "cores:8"}, Global: global},
		"vigie":  {Global: global},
	} {
		if d, err := s.ResourceDefaults(ctx, project); err != nil || d != want {
			t.Errorf("ResourceDefaults(%s) = %+v, %v; want %+v", project, d, err, want)
		}
	}
	chosen := taskRow(1, store.StatusReview)
	chosen.Cores = "cores:2"
	vigie := store.TaskRow{ID: 2, Project: "vigie", Title: "b", Status: store.StatusReview, Mode: store.ModeDo}
	syncRows(t, s, chosen, vigie)
	gordonTask, vigieTask := gordonIDOf(t, dbURL, 1), gordonIDOf(t, dbURL, 2)
	want := route.Resources{Cores: "cores:2", DefaultCores: "cores:8", GlobalDefaultCores: "cores:4",
		GlobalDefaultMemory: "memory:8"}
	if lt, err := s.LinkedTask(ctx, gordonTask, "gordon"); err != nil || lt.Resources != want {
		t.Fatalf("linked task %+v, %v; want %+v", lt.Resources, err, want)
	}
	if got := resourcesOf(t, s, gordonTask); got != want {
		t.Fatalf("TaskResources = %+v, want %+v", got, want)
	}
	// The row's project decides, not the pull request's.
	if lt, err := s.LinkedTask(ctx, vigieTask, "gordon"); err != nil ||
		lt.Resources != (route.Resources{GlobalDefaultCores: "cores:4", GlobalDefaultMemory: "memory:8"}) {
		t.Fatalf("vigie's linked task %+v, %v; want the global defaults", lt.Resources, err)
	}
	if lt, err := s.LinkedTask(ctx, 0, "gordon"); err != nil || lt.Resources != (route.Resources{}) {
		t.Fatalf("no task: %+v, %v; want none", lt.Resources, err)
	}
}

// TestGrantOnlyTheWebEditsResourceDefaults: the receiver's /v2/ edits,
// which carry no defaults, still write the project and global settings,
// but the receiver may not write the defaults; the web role may.
func TestGrantOnlyTheWebEditsResourceDefaults(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver, web := role(t, dbURL), role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver, Web: web}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SeedProjectSettings(ctx, []store.ProjectSettings{gordonSettings()}); err != nil {
		t.Fatal(err)
	}
	set := &store.ResourceDefaults{Cores: "cores:8", Memory: "memory:16"}
	for _, c := range []struct {
		name      string
		role      string
		resources *store.ResourceDefaults
		denied    bool
	}{
		{"receiver without defaults", receiver, nil, false},
		{"receiver with defaults", receiver, set, true},
		{"web with defaults", web, set, false},
	} {
		rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, c.role, rolePassword))
		if err != nil {
			t.Fatal(err)
		}
		p := gordonSettings()
		p.UpdatedBy, p.Resources = settingsEditor, c.resources
		if _, err := rs.UpdateProjectSettings(ctx, p); denied(err) != c.denied {
			t.Errorf("%s: UpdateProjectSettings = %v, want denied %v", c.name, err, c.denied)
		}
		g := store.GlobalSettings{AutoMerge: true, Resources: c.resources, UpdatedBy: settingsEditor}
		if _, err := rs.UpdateGlobalSettings(ctx, g); denied(err) != c.denied {
			t.Errorf("%s: UpdateGlobalSettings = %v, want denied %v", c.name, err, c.denied)
		}
		rs.Close()
	}
	if d, err := owner.ResourceDefaults(ctx, "gordon"); err != nil || d != (store.ResourceDefaultLevels{Project: *set, Global: *set}) {
		t.Fatalf("ResourceDefaults = %+v, %v; want the web role's %+v", d, err, *set)
	}
}
