package profile

import "testing"

func TestValidateRequiredAcceptsTheFixture(t *testing.T) {
	if err := Defaults().ValidateRequired(); err != nil {
		t.Fatalf("ValidateRequired() = %v, want nil", err)
	}
}

// TestValidateRequiredRefusesAMissingKey: each key Gordon cannot run
// without, and each name it cannot resolve, is refused with the key
// named.
func TestValidateRequiredRefusesAMissingKey(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*Config)
		want string
	}{
		"version":                {func(c *Config) { c.Version = "" }, "version is required: every run records it"},
		"runners":                {func(c *Config) { c.Runners = nil }, "runners is required"},
		"variants":               {func(c *Config) { c.Variants = nil }, "variants is required"},
		"profiles":               {func(c *Config) { c.Profiles = nil }, "profiles is required"},
		"projects":               {func(c *Config) { c.Projects = nil }, "projects is required"},
		"default variant":        {func(c *Config) { c.DefaultVariant = "" }, "default_variant is required"},
		"unknown default":        {func(c *Config) { c.DefaultVariant = "gone" }, `default_variant "gone" is not in variants`},
		"review profile":         {func(c *Config) { c.ReviewProfile = "" }, "review_profile is required"},
		"unknown review profile": {func(c *Config) { delete(c.Profiles, "review") }, `review_profile "review" is not in profiles`},
		"variant runner": {func(c *Config) { delete(c.Runners, "codex") },
			`variants: gpt-astra: runner "codex" is not in runners`},
		"project name":       {func(c *Config) { c.Projects[1].Name = "" }, "projects[1]: name is required"},
		"project workspace":  {func(c *Config) { c.Projects[0].Workspace = "" }, "projects: hollingsworth: workspace is required"},
		"project repository": {func(c *Config) { c.Projects[0].Repository = "" }, "projects: hollingsworth: repository is required"},
		"project profile": {func(c *Config) { c.Projects[0].Profiles[ModeReview] = "gone" },
			`projects: hollingsworth: profiles review: "gone" is not in profiles`},
		"allowed profile": {func(c *Config) { c.Projects[0].Allowed = map[Mode][]string{ModeImplement: {ProfileDefault, "gone"}} },
			`projects: hollingsworth: allowed implement: "gone" is not in profiles`},
		"common reviewer": {func(c *Config) { c.CommonReviewer[0].Variant = "gone" },
			`common_reviewers: pr-challenger: variant "gone" is not in variants`},
		"stack reviewer": {func(c *Config) { r := c.StackReviewers["rust"]; r.Variant = ""; c.StackReviewers["rust"] = r },
			`stack_reviewers: rust: variant "" is not in variants`},
		"owner":        {func(c *Config) { c.Policy.Owner = "" }, "policy owner is required"},
		"github owner": {func(c *Config) { c.Policy.GitHubOwner = "" }, "policy github_owner is required"},
		"trigger":      {func(c *Config) { c.Policy.Trigger = "" }, "policy trigger is required"},
		"pull request authors": {func(c *Config) { c.Policy.PullRequestAuthors = nil },
			"policy pull_request_authors is required: agent pull requests are recognised by their author"},
	} {
		c := Defaults()
		tc.edit(&c)
		if err := c.ValidateRequired(); err == nil || err.Error() != tc.want {
			t.Errorf("%s: ValidateRequired() = %v, want %q", name, err, tc.want)
		}
	}
}

// TestValidateRequiredToleratesARemovedMode: a project's profile keyed by
// a mode Gordon no longer has (discuss) is never resolved, so the name
// it gives is not checked.
func TestValidateRequiredToleratesARemovedMode(t *testing.T) {
	c := Defaults()
	c.Projects[0].Profiles["discuss"] = "discuss-default"
	c.Projects[0].Allowed = map[Mode][]string{"discuss": {"discuss-default"}}
	if err := c.ValidateRequired(); err != nil {
		t.Fatalf("ValidateRequired() = %v, want nil", err)
	}
}

// TestValidateRequiredLeavesOptionalKeysOff: the keys whose absence
// turns a feature off are not required.
func TestValidateRequiredLeavesOptionalKeysOff(t *testing.T) {
	c := Defaults()
	c.MajorTasks, c.PushTasks, c.CommonReviewer, c.StackReviewers = nil, nil, nil, nil
	c.OpsProfile, c.GlobalSession, c.AlertTriage = "", nil, nil
	for i := range c.Projects {
		c.Projects[i].AutoAssignVariant, c.Projects[i].AskSession = "", nil
	}
	if err := c.ValidateRequired(); err != nil {
		t.Fatalf("ValidateRequired() = %v, want nil", err)
	}
}
