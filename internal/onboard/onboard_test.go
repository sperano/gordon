package onboard

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/profile"
)

func testConfig() profile.Config {
	return profile.Config{
		Projects: []profile.Project{
			{Name: "hollingsworth", Repository: "sperano/hollingsworth", AgentConfigs: []string{"homelab"}},
			{Name: "briq", Repository: "sperano/BRIQ", AgentConfigs: []string{"swift"}},
			{Name: "sillage", Repository: "sperano/sillage", AgentConfigs: []string{"go-service", "web"}},
			{Name: "tools", Repository: "sperano/hammer"},
		},
		StackReviewers: map[string]profile.Reviewer{"rust": {Name: "idiomatic-rust"}, "web": {Name: "web-reviewer"}},
		Policy:         profile.Policy{GitHubOwner: "sperano"},
	}
}

// fresh is a valid new repository's answers.
func fresh() Answers {
	return Answers{Name: "courge", Visibility: VisibilityPrivate, License: NoLicense, Description: "A squash",
		Title: "Courge", AgentConfigs: []string{"go-service", "web"}, CIChecks: []string{"test", "build (linux)"}}
}

func TestValidateTakes(t *testing.T) {
	cases := map[string]func(*Answers){
		"a new repository":        func(*Answers) {},
		"no description":          func(a *Answers) { a.Description = "" },
		"no title":                func(a *Answers) { a.Title = "" },
		"a parent":                func(a *Answers) { a.Parent = "hollingsworth" },
		"lists left to script":    func(a *Answers) { a.AgentConfigs, a.CIChecks = nil, nil },
		"no config, no check":     func(a *Answers) { a.AgentConfigs, a.CIChecks = []string{}, []string{} },
		"an unlisted config":      func(a *Answers) { a.AgentConfigs = []string{"haskell"} },
		"every license":           func(a *Answers) { a.License = "gpl-3.0" },
		"public":                  func(a *Answers) { a.Visibility = VisibilityPublic },
		"the longest name":        func(a *Answers) { a.Name = strings.Repeat("a", MaxNameLength) },
		"an existing repository":  func(a *Answers) { *a = Answers{Name: "courge", Existing: true} },
		"backticks in a line":     func(a *Answers) { a.Description = "the `best` one" },
		"the longest description": func(a *Answers) { a.Description = strings.Repeat("é", MaxDescriptionLength) },
		"the longest title":       func(a *Answers) { a.Title = strings.Repeat("é", MaxTitleLength) },
		"the longest check":       func(a *Answers) { a.CIChecks = []string{strings.Repeat("é", MaxCICheckLength)} },
		"an emoji sequence":       func(a *Answers) { a.Title = "Courge \U0001F468\u200d\U0001F373" },
		"a non-joiner":            func(a *Answers) { a.Description = "\u0645\u06cc\u200c\u062e\u0648\u0627\u0645" },
	}
	for name, edit := range cases {
		a := fresh()
		edit(&a)
		if err := Validate(testConfig(), a); err != nil {
			t.Errorf("%s: Validate = %v, want nil", name, err)
		}
	}
}

func TestValidateRefuses(t *testing.T) {
	cases := map[string]struct {
		edit func(*Answers)
		want string
	}{
		"no name":   {func(a *Answers) { a.Name = "" }, "name must be 1 to 63 characters of a-z 0-9 -, starting and ending with a letter or digit"},
		"uppercase": {func(a *Answers) { a.Name = "Courge" }, "name must be 1 to 63 characters of a-z 0-9 -, starting and ending with a letter or digit"},
		"a path":    {func(a *Answers) { a.Name = "sperano/courge" }, "name must be 1 to 63 characters of a-z 0-9 -, starting and ending with a letter or digit"},
		"a flag":    {func(a *Answers) { a.Name = "--yes" }, "name must be 1 to 63 characters of a-z 0-9 -, starting and ending with a letter or digit"},
		"too long": {func(a *Answers) { a.Name = strings.Repeat("a", MaxNameLength+1) },
			"name must be 1 to 63 characters of a-z 0-9 -, starting and ending with a letter or digit"},
		"a configured project": {func(a *Answers) { a.Name = "sillage" },
			`name "sillage" is already onboarded (project sillage, repository sperano/sillage)`},
		"a configured project's name": {func(a *Answers) { a.Name = "briq" },
			`name "briq" is already onboarded (project briq, repository sperano/BRIQ)`},
		"a configured repository": {func(a *Answers) { a.Name = "hammer" },
			`name "hammer" is already onboarded (project tools, repository sperano/hammer)`},
		"no visibility": {func(a *Answers) { a.Visibility = "" }, `visibility "": a new repository takes one of [private public]`},
		"internal":      {func(a *Answers) { a.Visibility = "internal" }, `visibility "internal": a new repository takes one of [private public]`},
		"no license":    {func(a *Answers) { a.License = "" }, `license "": a new repository takes one of [gpl-3.0 mit apache-2.0 none]`},
		"unknown license": {func(a *Answers) { a.License = "wtfpl" },
			`license "wtfpl": a new repository takes one of [gpl-3.0 mit apache-2.0 none]`},
		"a flag as title":                 {func(a *Answers) { a.Title = "--parent=none" }, "title must be one line of at most 100 characters, not starting with -"},
		"a flag as description":           {func(a *Answers) { a.Description = "-x" }, "description must be one line of at most 350 characters, not starting with -"},
		"a flag as check":                 {func(a *Answers) { a.CIChecks = []string{"--no-ci-checks"} }, `ci_checks "--no-ci-checks" must be one line of 1 to 100 characters, not starting with -`},
		"a line separator":                {func(a *Answers) { a.Title = "a\u2028- --parent: b" }, "title must be one line of at most 100 characters, not starting with -"},
		"a bidi override":                 {func(a *Answers) { a.Title = "a\u202eb" }, "title must be one line of at most 100 characters, not starting with -"},
		"a zero-width space":              {func(a *Answers) { a.Description = "a\u200bb" }, "description must be one line of at most 350 characters, not starting with -"},
		"two lines":                       {func(a *Answers) { a.Description = "one\ntwo" }, "description must be one line of at most 350 characters, not starting with -"},
		"long line":                       {func(a *Answers) { a.Description = strings.Repeat("é", MaxDescriptionLength+1) }, "description must be one line of at most 350 characters, not starting with -"},
		"padded title":                    {func(a *Answers) { a.Title = " Courge" }, "title must be one line of at most 100 characters, not starting with -"},
		"a joiner-only title":             {func(a *Answers) { a.Title = "\u200d\u200c" }, "title must be one line of at most 100 characters, not starting with -"},
		"a joiner and spaces title":       {func(a *Answers) { a.Title = "\u200d \u200c" }, "title must be one line of at most 100 characters, not starting with -"},
		"a joiner-only description":       {func(a *Answers) { a.Description = "\u200d" }, "description must be one line of at most 350 characters, not starting with -"},
		"a joiner and spaces description": {func(a *Answers) { a.Description = "\u200c \u200d" }, "description must be one line of at most 350 characters, not starting with -"},
		"a joiner-only check":             {func(a *Answers) { a.CIChecks = []string{"\u200d"} }, `ci_checks "\u200d" must be one line of 1 to 100 characters, not starting with -`},
		"a joiner and spaces check":       {func(a *Answers) { a.CIChecks = []string{"\u200c \u200d"} }, `ci_checks "\u200c \u200d" must be one line of 1 to 100 characters, not starting with -`},
		"control title":                   {func(a *Answers) { a.Title = "Cour\x1bge" }, "title must be one line of at most 100 characters, not starting with -"},
		"itself":                          {func(a *Answers) { a.Parent = "courge" }, `parent "courge" is the project itself`},
		"unknown parent":                  {func(a *Answers) { a.Parent = "nowhere" }, `parent "nowhere" is not a configured project`},
		"existing with a visibility": {func(a *Answers) { a.Existing = true },
			"visibility license and description are read from GitHub for an existing repository: give none"},
		"a config that is no name": {func(a *Answers) { a.AgentConfigs = []string{"go service"} },
			`agent_configs "go service" is not an AgentConfig name (a-z 0-9 -)`},
		"a config with a comma": {func(a *Answers) { a.AgentConfigs = []string{"go,web"} },
			`agent_configs "go,web" is not an AgentConfig name (a-z 0-9 -)`},
		"a config twice": {func(a *Answers) { a.AgentConfigs = []string{"web", "web"} }, `agent_configs "web" is named twice`},
		"too many configs": {func(a *Answers) { a.AgentConfigs = make([]string, MaxAgentConfigs+1) },
			"agent_configs takes at most 16"},
		"an empty check":    {func(a *Answers) { a.CIChecks = []string{""} }, `ci_checks "" must be one line of 1 to 100 characters, not starting with -`},
		"a two-line check":  {func(a *Answers) { a.CIChecks = []string{"a\nb"} }, `ci_checks "a\nb" must be one line of 1 to 100 characters, not starting with -`},
		"a check twice":     {func(a *Answers) { a.CIChecks = []string{"test", "test"} }, `ci_checks "test" is named twice`},
		"too many checks":   {func(a *Answers) { a.CIChecks = make([]string, MaxCIChecks+1) }, "ci_checks takes at most 32"},
		"invalid text":      {func(a *Answers) { a.Title = "\xff" }, "title must be one line of at most 100 characters, not starting with -"},
		"a too-long config": {func(a *Answers) { a.AgentConfigs = []string{strings.Repeat("a", MaxNameLength+1)} }, `agent_configs "` + strings.Repeat("a", MaxNameLength+1) + `" is not an AgentConfig name (a-z 0-9 -)`},
	}
	for name, tc := range cases {
		a := fresh()
		tc.edit(&a)
		err := Validate(testConfig(), a)
		if !errors.Is(err, ErrInvalid) || err.Error() != "invalid new project: "+tc.want {
			t.Errorf("%s: Validate = %v, want %s", name, err, tc.want)
		}
	}
}

func TestKnownAgentConfigs(t *testing.T) {
	want := []string{"go-service", "homelab", "rust", "swift", "web"}
	if got := KnownAgentConfigs(testConfig()); !reflect.DeepEqual(got, want) {
		t.Fatalf("KnownAgentConfigs = %v, want %v", got, want)
	}
	if got := KnownAgentConfigs(profile.Config{}); got == nil || len(got) != 0 {
		t.Fatalf("KnownAgentConfigs of no project = %v, want an empty list", got)
	}
}
