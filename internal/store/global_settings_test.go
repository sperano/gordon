package store_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// autoMergeSettingsMigration adds the global settings and the projects'
// auto-merge setting.
const autoMergeSettingsMigration = "202612240425_auto_merge_settings.sql"

// TestMigrateAutoMergeSettings: a database migrated up to the auto-merge
// settings applies them on top: the global row is seeded on and never
// edited, and an existing project follows it.
func TestMigrateAutoMergeSettings(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, autoMergeSettingsMigration); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
		VALUES ('gordon', 'claude-opus', 'do', 1)`)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	g, err := s.GlobalSettings(ctx)
	if err != nil || !g.AutoMerge || g.UpdatedBy != "" || g.UpdatedAt.IsZero() {
		t.Fatalf("GlobalSettings = %+v, %v; want auto merge on, never edited", g, err)
	}
	p, err := s.ProjectSettings(ctx, "gordon")
	if err != nil || p.AutoMerge != nil {
		t.Fatalf("ProjectSettings = %+v, %v; want auto merge following the global setting", p, err)
	}
}

func TestUpdateGlobalSettings(t *testing.T) {
	s, _ := storetest.Open(t)
	before, err := s.GlobalSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: false, UpdatedBy: settingsEditor})
	if err != nil || got.AutoMerge || got.UpdatedBy != settingsEditor || got.UpdatedAt.Before(before.UpdatedAt) {
		t.Fatalf("UpdateGlobalSettings = %+v, %v; want auto merge off by %s", got, err, settingsEditor)
	}
	if read, err := s.GlobalSettings(ctx); err != nil || !reflect.DeepEqual(read, got) {
		t.Fatalf("read back %+v, %v; want %+v", read, err, got)
	}
	if _, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: true}); !errors.Is(err, store.ErrNoEditor) {
		t.Fatalf("edit without an editor = %v, want ErrNoEditor", err)
	}
	if read, _ := s.GlobalSettings(ctx); read.AutoMerge {
		t.Fatalf("a refused edit was written: %+v", read)
	}
}

// TestAutoMergeDefault: a project's own setting wins, a project that
// sets none or has no settings takes the global one.
func TestAutoMergeDefault(t *testing.T) {
	s, _ := storetest.Open(t)
	own := gordonSettings()
	own.AutoMerge = new(false)
	follows := gordonSettings()
	follows.Project = "vigie"
	if _, err := s.SeedProjectSettings(ctx, []store.ProjectSettings{own, follows}); err != nil {
		t.Fatal(err)
	}
	if p, err := s.ProjectSettings(ctx, "gordon"); err != nil || p.AutoMerge == nil || *p.AutoMerge {
		t.Fatalf("seeded gordon = %+v, %v; want its own auto merge off", p, err)
	}
	for _, global := range []bool{true, false} {
		if _, err := s.UpdateGlobalSettings(ctx, store.GlobalSettings{AutoMerge: global, UpdatedBy: settingsEditor}); err != nil {
			t.Fatal(err)
		}
		for project, want := range map[string]bool{"gordon": false, "vigie": global, "nowhere": global} {
			if got, err := s.AutoMergeDefault(ctx, project); err != nil || got != want {
				t.Errorf("global %t: AutoMergeDefault(%s) = %t, %v; want %t", global, project, got, err, want)
			}
		}
	}
	edit := gordonEdit()
	edit.AutoMerge = new(true)
	if got, err := s.UpdateProjectSettings(ctx, edit); err != nil || got.AutoMerge == nil || !*got.AutoMerge {
		t.Fatalf("UpdateProjectSettings = %+v, %v; want auto merge on", got, err)
	}
	if got, err := s.AutoMergeDefault(ctx, "gordon"); err != nil || !got {
		t.Fatalf("AutoMergeDefault(gordon) after its edit = %t, %v; want on", got, err)
	}
	edit.AutoMerge = nil
	if got, err := s.UpdateProjectSettings(ctx, edit); err != nil || got.AutoMerge != nil {
		t.Fatalf("UpdateProjectSettings = %+v, %v; want auto merge following the global setting", got, err)
	}
	if got, err := s.AutoMergeDefault(ctx, "gordon"); err != nil || got {
		t.Fatalf("AutoMergeDefault(gordon) following the global setting = %t, %v; want off", got, err)
	}
}

// TestGlobalSettingsGrants: the worker reads the global settings, the
// receiver and the web role read and edit them; none deletes the row or
// adds one.
func TestGlobalSettingsGrants(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver, web := role(t, dbURL), role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver, Web: web}); err != nil {
		t.Fatal(err)
	}
	stores := map[string]*store.Store{}
	for who, user := range map[string]string{"worker": worker, "receiver": receiver, "web": web} {
		s, err := store.Open(ctx, storetest.WithUser(t, dbURL, user, rolePassword))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		stores[who] = s
		if _, err := s.GlobalSettings(ctx); err != nil {
			t.Errorf("%s GlobalSettings: %v", who, err)
		}
		if _, err := s.AutoMergeDefault(ctx, "gordon"); err != nil {
			t.Errorf("%s AutoMergeDefault: %v", who, err)
		}
		conn := roleConn(t, dbURL, user)
		for _, q := range []string{`UPDATE global_settings SET id = true`, `DELETE FROM global_settings`,
			`INSERT INTO global_settings DEFAULT VALUES`} {
			if _, err := conn.Exec(ctx, q); !denied(err) {
				t.Errorf("%s %s = %v, want permission denied", who, q, err)
			}
		}
	}
	edit := store.GlobalSettings{AutoMerge: false, UpdatedBy: settingsEditor}
	if _, err := stores["worker"].UpdateGlobalSettings(ctx, edit); !denied(err) {
		t.Fatalf("worker UpdateGlobalSettings = %v, want permission denied", err)
	}
	for _, who := range []string{"receiver", "web"} {
		edit.AutoMerge = !edit.AutoMerge
		if got, err := stores[who].UpdateGlobalSettings(ctx, edit); err != nil || got.AutoMerge != edit.AutoMerge {
			t.Fatalf("%s UpdateGlobalSettings = %+v, %v", who, got, err)
		}
	}
}
