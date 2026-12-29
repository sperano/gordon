package settings

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

func testConfig() profile.Config {
	return profile.Config{
		DefaultVariant: "claude-opus",
		Runners: map[string]profile.Runner{
			"claude-code": {Efforts: []string{"low", "medium", "high"}},
			"opencode":    {Efforts: []string{""}},
		},
		Variants: map[string]profile.Variant{
			"claude-opus":  {Runner: "claude-code", Effort: "medium"},
			"claude-fable": {Runner: "claude-code", Effort: "high"},
			"deepseek":     {Runner: "opencode"},
		},
		CommonReviewer: []profile.Reviewer{{Name: "pr-challenger"}},
		StackReviewers: map[string]profile.Reviewer{
			"go-service": {Name: "idiomatic-go"},
			"web":        {Name: "idiomatic-typescript"},
			// A stack whose reviewer is also a common one is named once.
			"dup": {Name: "pr-challenger"},
		},
		Projects: []profile.Project{
			{Name: "gordon", AgentConfigs: []string{"homelab", "go-service", "dup", "web"}},
			{Name: "fable", AutoAssignVariant: "claude-fable"},
			{Name: "ds", AutoAssignVariant: "deepseek"},
			{Name: "gordon", AutoAssignVariant: "claude-fable"},
		},
	}
}

func TestSeeds(t *testing.T) {
	limits := dispatch.Limits{Default: 3, Variants: map[string]int{"claude-fable": 1, "deepseek": -1}}
	want := []store.ProjectSettings{
		{Project: "gordon", DefaultAgent: "claude-opus", DefaultMode: store.ModeAsk, DefaultEffort: "medium",
			Reviewers: []string{"pr-challenger", "idiomatic-go", "idiomatic-typescript"}, ConcurrencySlots: 3, FixSuggestions: true},
		{Project: "fable", DefaultAgent: "claude-fable", DefaultMode: store.ModeAsk, DefaultEffort: "high",
			Reviewers: []string{"pr-challenger"}, ConcurrencySlots: 1, FixSuggestions: true},
		{Project: "ds", DefaultAgent: "deepseek", DefaultMode: store.ModeAsk, DefaultEffort: "",
			Reviewers: []string{"pr-challenger"}, ConcurrencySlots: 0, FixSuggestions: true},
	}
	if got := Seeds(testConfig(), limits, ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("Seeds =\n%+v\nwant\n%+v", got, want)
	}
}

func TestSeedsWithoutReviewersIsAnEmptyList(t *testing.T) {
	cfg := profile.Config{DefaultVariant: "a", Projects: []profile.Project{{Name: "p"}}}
	got := Seeds(cfg, dispatch.Limits{}, "")
	if len(got) != 1 || got[0].Reviewers == nil || len(got[0].Reviewers) != 0 {
		t.Fatalf("Seeds = %+v, want one project with an empty, non-nil reviewer list", got)
	}
}

func valid() store.ProjectSettings {
	return store.ProjectSettings{Project: "gordon", DefaultAgent: "claude-fable", DefaultMode: store.ModeDo,
		DefaultEffort: "low", Reviewers: []string{"idiomatic-go", "pr-challenger"}, ConcurrencySlots: MaxConcurrencySlots}
}

func TestValidateAccepts(t *testing.T) {
	cases := map[string]func(*store.ProjectSettings){
		"full":                        func(*store.ProjectSettings) {},
		"named project color":         func(s *store.ProjectSettings) { s.Color = "blue" },
		"rgb project color":           func(s *store.ProjectSettings) { s.Color = "#0a1b2c" },
		"agent's own effort":          func(s *store.ProjectSettings) { s.DefaultEffort = "" },
		"no reviewers":                func(s *store.ProjectSettings) { s.Reviewers = nil },
		"unbounded slots":             func(s *store.ProjectSettings) { s.ConcurrencySlots = 0 },
		"ask mode":                    func(s *store.ProjectSettings) { s.DefaultMode = store.ModeAsk },
		"do mode":                     func(s *store.ProjectSettings) { s.DefaultMode = store.ModeDo },
		"effortless agent, no effort": func(s *store.ProjectSettings) { s.DefaultAgent, s.DefaultEffort = "deepseek", "" },
	}
	for name, edit := range cases {
		s := valid()
		edit(&s)
		if err := Validate(testConfig(), s); err != nil {
			t.Errorf("%s: Validate = %v, want nil", name, err)
		}
	}
}

func TestColorPresetsAreValidAndDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range ColorPresets {
		if !ValidColor(c) || seen[c] {
			t.Errorf("preset %q: valid %v, seen before %v", c, ValidColor(c), seen[c])
		}
		seen[c] = true
	}
}

func TestValidateRefuses(t *testing.T) {
	cases := map[string]struct {
		edit func(*store.ProjectSettings)
		want string
	}{
		"unknown agent": {func(s *store.ProjectSettings) { s.DefaultAgent = "gpt" },
			`invalid project settings: default_agent "gpt" is not a configured agent`},
		"unknown color": {func(s *store.ProjectSettings) { s.Color = "red" },
			`invalid project settings: color "red": want a lowercase #rrggbb or one of ["violet" "teal" "orange" "pink" "blue" "green"]`},
		"uppercase rgb color": {func(s *store.ProjectSettings) { s.Color = "#0A1B2C" },
			`invalid project settings: color "#0A1B2C": want a lowercase #rrggbb or one of ["violet" "teal" "orange" "pink" "blue" "green"]`},
		"short rgb color": {func(s *store.ProjectSettings) { s.Color = "#abc" },
			`invalid project settings: color "#abc": want a lowercase #rrggbb or one of ["violet" "teal" "orange" "pink" "blue" "green"]`},
		"rgb color with trailing text": {func(s *store.ProjectSettings) { s.Color = "#0a1b2c;x" },
			`invalid project settings: color "#0a1b2c;x": want a lowercase #rrggbb or one of ["violet" "teal" "orange" "pink" "blue" "green"]`},
		"label mode": {func(s *store.ProjectSettings) { s.DefaultMode = store.ModeOps },
			`invalid project settings: default_mode "ops": want one of [ask do]`},
		"removed discuss mode": {func(s *store.ProjectSettings) { s.DefaultMode = "discuss" },
			`invalid project settings: default_mode "discuss": want one of [ask do]`},
		"effort the runner lacks": {func(s *store.ProjectSettings) { s.DefaultEffort = "max" },
			`invalid project settings: default_effort "max": agent claude-fable takes ["low" "medium" "high"]`},
		"effort on an effortless agent": {func(s *store.ProjectSettings) { s.DefaultAgent = "deepseek" },
			`invalid project settings: default_effort "low": agent deepseek takes [""]`},
		"unknown reviewer": {func(s *store.ProjectSettings) { s.Reviewers = []string{"pr-challenger", "nobody"} },
			`invalid project settings: reviewer "nobody" is not a configured reviewer`},
		"empty reviewer": {func(s *store.ProjectSettings) { s.Reviewers = []string{""} },
			`invalid project settings: reviewer "" is not a configured reviewer`},
		"reviewer twice": {func(s *store.ProjectSettings) { s.Reviewers = []string{"idiomatic-go", "idiomatic-go"} },
			`invalid project settings: reviewer "idiomatic-go" is named twice`},
		"negative slots": {func(s *store.ProjectSettings) { s.ConcurrencySlots = -1 },
			`invalid project settings: concurrency_slots -1: want 0 (unbounded) to 100`},
		"too many slots": {func(s *store.ProjectSettings) { s.ConcurrencySlots = MaxConcurrencySlots + 1 },
			`invalid project settings: concurrency_slots 101: want 0 (unbounded) to 100`},
	}
	for name, tc := range cases {
		s := valid()
		tc.edit(&s)
		err := Validate(testConfig(), s)
		if !errors.Is(err, ErrInvalid) || err.Error() != tc.want {
			t.Errorf("%s: Validate = %v, want %s", name, err, tc.want)
		}
	}
}

// TestApplyWritesOnlyAValidEdit: an edit is written once Validate takes
// it, as the update returns it; a refused one never reaches the update.
func TestApplyWritesOnlyAValidEdit(t *testing.T) {
	var wrote []store.ProjectSettings
	update := func(_ context.Context, p store.ProjectSettings) (store.ProjectSettings, error) {
		wrote = append(wrote, p)
		p.UpdatedBy = "stored"
		return p, nil
	}
	got, err := Apply(context.Background(), testConfig(), valid(), update)
	if err != nil || got.UpdatedBy != "stored" || len(wrote) != 1 || !reflect.DeepEqual(wrote[0], valid()) {
		t.Fatalf("Apply = %+v, %v after writing %+v", got, err, wrote)
	}
	bad := valid()
	bad.DefaultAgent = "gpt"
	if _, err := Apply(context.Background(), testConfig(), bad, update); !errors.Is(err, ErrInvalid) || len(wrote) != 1 {
		t.Fatalf("Apply of an unknown agent = %v after %d writes, want ErrInvalid and no write", err, len(wrote))
	}
	failed := errors.New("down")
	_, err = Apply(context.Background(), testConfig(), valid(), func(context.Context, store.ProjectSettings) (store.ProjectSettings, error) {
		return store.ProjectSettings{}, failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("Apply with a failed write = %v, want the write's error", err)
	}
}

// TestColorPresetsAreACopyOfTheStores: settings' presets equal the
// store's but share no array with them, so a write to one leaves the
// tags' default palette as it is.
func TestColorPresetsAreACopyOfTheStores(t *testing.T) {
	if !slices.Equal(ColorPresets, store.ColorPresets) {
		t.Fatalf("ColorPresets %v, want the store's %v", ColorPresets, store.ColorPresets)
	}
	saved := store.ColorPresets[0]
	ColorPresets[0] = "#ffffff"
	t.Cleanup(func() { ColorPresets[0] = saved })
	if store.ColorPresets[0] != saved {
		t.Fatalf("store.ColorPresets[0] = %q after writing settings' copy, want %q", store.ColorPresets[0], saved)
	}
}
