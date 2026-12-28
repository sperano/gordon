package graph_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// autoMergeStore is settingsStore with gordon's own auto-merge setting
// (nil follows the global one) and the global setting.
func autoMergeStore(project *bool, global bool) *graphtest.Store {
	s := settingsStore()
	p := s.Settings["gordon"]
	p.AutoMerge = project
	s.Settings["gordon"] = p
	s.GlobalSettingsRow = &store.GlobalSettings{AutoMerge: global}
	return s
}

// TestNewTaskOptionsDefaultAutoMergeFollowsTheSettings: a project's own
// auto-merge setting wins over the global one, which a project without
// its own (or without settings: wiki) takes.
func TestNewTaskOptionsDefaultAutoMergeFollowsTheSettings(t *testing.T) {
	const query = `{ newTaskOptions { project defaultAutoMerge } }`
	cases := []struct {
		name         string
		project      *bool
		global       bool
		gordon, wiki bool
	}{
		{"project on, global off", new(true), false, true, false},
		{"project off, global on", new(false), true, false, true},
		{"project follows global off", nil, false, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := struct {
				NewTaskOptions []struct {
					Project          string
					DefaultAutoMerge bool
				}
			}{}
			decode(t, run(t, autoMergeStore(c.project, c.global), query), &got)
			if len(got.NewTaskOptions) != 2 || got.NewTaskOptions[0].DefaultAutoMerge != c.gordon ||
				got.NewTaskOptions[1].DefaultAutoMerge != c.wiki {
				t.Fatalf("options %+v, want gordon %t and wiki %t", got.NewTaskOptions, c.gordon, c.wiki)
			}
		})
	}
}

// TestParseQuickAddAutoMergeFollowsTheSettings: a line without an
// auto-merge token takes its project's setting; a token wins over it.
func TestParseQuickAddAutoMergeFollowsTheSettings(t *testing.T) {
	const fields = `{ autoMerge ok } }`
	s := autoMergeStore(new(false), true)
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T", project: "gordon") `+fields),
		`{"parseQuickAdd":{"autoMerge":false,"ok":true}}`)
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T *auto-merge", project: "gordon") `+fields),
		`{"parseQuickAdd":{"autoMerge":true,"ok":true}}`)
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T", project: "wiki") `+fields),
		`{"parseQuickAdd":{"autoMerge":true,"ok":true}}`)
}

// TestCreateTaskStoresAnExplicitAutoMergeOff: false is the owner's
// choice, stored as such, not left to the project's setting.
func TestCreateTaskStoresAnExplicitAutoMergeOff(t *testing.T) {
	s := settingsStore()
	run(t, s, `mutation { createTask(project: "gordon", key: "n", title: "T", fields: {autoMerge: false}) { duplicate } }`)
	if len(s.Commands) != 1 || !reflect.DeepEqual(*s.Commands[0].NewTask, event.CommandNewTask{Title: "T", AutoMerge: new(false)}) {
		t.Fatalf("commands %+v, want a task with auto-merge off", s.Commands)
	}
}

// TestProjectSettingsAutoMerge: the settings answer the project's own
// auto-merge setting, and an edit sets it or (null) clears it.
func TestProjectSettingsAutoMerge(t *testing.T) {
	s := editStore()
	wantData(t, run(t, s, `{ projectSettings(project: "gordon") { settings { autoMerge } } }`),
		`{"projectSettings":{"settings":{"autoMerge":null}}}`)
	wantData(t, asOwner(t, s, strings.TrimSuffix(editGordon, "}")+`, autoMerge: true}) { autoMerge } }`), `{"updateProjectSettings":{"autoMerge":true}}`)
	if got := s.Settings["gordon"].AutoMerge; !reflect.DeepEqual(got, new(true)) {
		t.Fatalf("stored auto-merge %v, want on", got)
	}
	wantData(t, asOwner(t, s, strings.TrimSuffix(editGordon, "}")+`, autoMerge: null}) { autoMerge } }`), `{"updateProjectSettings":{"autoMerge":null}}`)
	if got := s.Settings["gordon"].AutoMerge; got != nil {
		t.Fatalf("stored auto-merge %v, want it following the global setting", *got)
	}
}

// TestGlobalSettings: the row as never edited, then the owner's edit, recorded
// as theirs; autoMergeConfigured is the policy's.
func TestGlobalSettings(t *testing.T) {
	s := editStore()
	s.GlobalSettingsRow = &store.GlobalSettings{AutoMerge: true, UpdatedAt: settingsRead}
	const fields = `{ autoMerge autoMergeConfigured updatedAt updatedBy }`
	wantData(t, run(t, s, `{ globalSettings `+fields+` }`),
		`{"globalSettings":{"autoMerge":true,"autoMergeConfigured":true,"updatedAt":"2026-12-07T10:00:00.123456Z","updatedBy":null}}`)
	wantData(t, asOwner(t, s, `mutation { updateGlobalSettings(settings: {autoMerge: false}) `+fields+` }`),
		`{"updateGlobalSettings":{"autoMerge":false,"autoMergeConfigured":true,"updatedAt":"2026-12-07T11:00:00Z","updatedBy":"eric"}}`)
	want := store.GlobalSettings{AutoMerge: false, Resources: &store.ResourceDefaults{}, Accounts: route.AccountSettings{},
		Agents: &store.AgentDefaults{}, UpdatedAt: settingsWritten, UpdatedBy: "eric"}
	if !reflect.DeepEqual(*s.GlobalSettingsRow, want) {
		t.Fatalf("stored %+v, want %+v", *s.GlobalSettingsRow, want)
	}
	off := testRouting()
	off.Policy.AutoMergeLabel = ""
	wantData(t, runResolver(t, &graph.Resolver{Store: s, Routing: off}, `{ globalSettings { autoMergeConfigured } }`),
		`{"globalSettings":{"autoMergeConfigured":false}}`)
}

// TestUpdateGlobalSettingsWithoutAnOwnerWritesNothing: a resolver that
// names no owner cannot record an editor, so the store refuses the edit.
func TestUpdateGlobalSettingsWithoutAnOwnerWritesNothing(t *testing.T) {
	s := editStore()
	s.GlobalSettingsRow = &store.GlobalSettings{AutoMerge: true, UpdatedAt: settingsRead}
	wantError(t, run(t, s, `mutation { updateGlobalSettings(settings: {autoMerge: false}) { autoMerge } }`),
		"settings edit without its editor", `null`)
	if !s.GlobalSettingsRow.AutoMerge {
		t.Fatalf("stored %+v, want no write", *s.GlobalSettingsRow)
	}
}
