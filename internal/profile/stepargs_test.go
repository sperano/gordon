package profile

import (
	"slices"
	"strings"
	"testing"
)

// checkErr fails unless err is nil for want "" and has text want
// otherwise.
func checkErr(t *testing.T, err error, want string) {
	t.Helper()
	switch {
	case want == "" && err != nil:
		t.Errorf("error %v, want none", err)
	case want != "" && (err == nil || err.Error() != want):
		t.Errorf("error %v, want %q", err, want)
	}
}

func TestValidatePostMergeStepsArgRulesCommandAndLimits(t *testing.T) {
	recipe := func(f func(r *Recipe)) func(c *Config) {
		return func(c *Config) { f(&c.PostMergeSteps.Recipes[0]) }
	}
	steps := func(f func(s *PostMergeSteps)) func(c *Config) {
		return func(c *Config) { f(&c.PostMergeSteps) }
	}
	const prefix = `post_merge_steps: recipe "onboard": `
	cases := []struct {
		name string
		edit func(c *Config)
		want string
	}{
		{"min_args", recipe(func(r *Recipe) { r.MinArgs = 2 }), ""},
		{"min_args negative", recipe(func(r *Recipe) { r.MinArgs = -1 }), prefix + "min_args must be 0 to max_args (2)"},
		{"min_args over max_args", recipe(func(r *Recipe) { r.MinArgs = 3 }), prefix + "min_args must be 0 to max_args (2)"},
		{"rules", recipe(func(r *Recipe) { r.Args = []ArgRule{{Pattern: `env=(prod|test)`}, {Enum: []string{"a", "b"}}} }), ""},
		{"empty rule", recipe(func(r *Recipe) { r.Args = []ArgRule{{}} }), ""},
		{"more rules than max_args", recipe(func(r *Recipe) { r.Args = make([]ArgRule, 3) }),
			prefix + "args has 3 rules, more than max_args (2)"},
		{"pattern and enum", recipe(func(r *Recipe) { r.Args = []ArgRule{{Pattern: "a", Enum: []string{"a"}}} }),
			prefix + "args 1: set pattern or enum, not both"},
		{"bad pattern", recipe(func(r *Recipe) { r.Args = []ArgRule{{}, {Pattern: "("}} }),
			prefix + "args 2: pattern does not compile: error parsing regexp: missing closing ): `(`"},
		// Wrapped as ^(?:x)|(y)$ it would compile and match any argument
		// starting with x.
		{"unbalanced pattern", recipe(func(r *Recipe) { r.Args = []ArgRule{{Pattern: "x)|(y"}} }),
			prefix + "args 1: pattern does not compile: error parsing regexp: unexpected ): `x)|(y`"},
		{"long pattern", recipe(func(r *Recipe) { r.Args = []ArgRule{{Pattern: strings.Repeat("a", maxArgPattern+1)}} }),
			prefix + "args 1: pattern is longer than 1024 characters"},
		{"longest pattern", recipe(func(r *Recipe) { r.Args = []ArgRule{{Pattern: strings.Repeat("a", maxArgPattern)}} }), ""},
		{"enum under the floor", recipe(func(r *Recipe) { r.Args = []ArgRule{{Enum: []string{"ok", "-rf"}}} }),
			prefix + `args 1: enum: argument "-rf": want 1 to 200 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`},
		{"enum over the lowered length", func(c *Config) {
			c.PostMergeSteps.Limits.MaxArgLength = 3
			c.PostMergeSteps.Recipes[0].Args = []ArgRule{{Enum: []string{"long"}}}
		}, prefix + `args 1: enum: argument "long": want 1 to 3 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`},
		{"max_args over the lowered limit", steps(func(s *PostMergeSteps) { s.Limits.MaxArgs = 1 }),
			prefix + "max_args must be 0 to 1"},
		{"command", steps(func(s *PostMergeSteps) { s.Command = []string{"make", "-C", "ops"} }), ""},
		{"command blank word", steps(func(s *PostMergeSteps) { s.Command = []string{"make", "a b"} }),
			`post_merge_steps: command word "a b" is empty or holds a blank`},
		{"command empty word", steps(func(s *PostMergeSteps) { s.Command = []string{""} }),
			`post_merge_steps: command word "" is empty or holds a blank`},
		{"command too long", steps(func(s *PostMergeSteps) { s.Command = make([]string, maxCommandWords+1) }),
			"post_merge_steps: command has more than 8 words"},
		{"limits lowered", steps(func(s *PostMergeSteps) {
			s.Limits = StepLimits{MaxSteps: 1, MaxArgs: 2, MaxArgLength: 1, MaxLogBytes: MinStepLogBytes}
		}), ""},
		{"limits at the bounds", steps(func(s *PostMergeSteps) {
			s.Limits = StepLimits{MaxSteps: MaxSteps, MaxArgs: MaxStepArgs, MaxArgLength: MaxStepArgLength,
				MaxLogBytes: MaxStepLogBytes}
		}), ""},
		{"max_steps over", steps(func(s *PostMergeSteps) { s.Limits.MaxSteps = MaxSteps + 1 }),
			"post_merge_steps: limits: max_steps must be 0 (the default, 20) to 20"},
		{"max_args over", steps(func(s *PostMergeSteps) { s.Limits.MaxArgs = MaxStepArgs + 1 }),
			"post_merge_steps: limits: max_args must be 0 (the default, 16) to 16"},
		{"max_arg_length negative", steps(func(s *PostMergeSteps) { s.Limits.MaxArgLength = -1 }),
			"post_merge_steps: limits: max_arg_length must be 0 (the default, 200) to 200"},
		{"max_log_bytes under the minimum", steps(func(s *PostMergeSteps) { s.Limits.MaxLogBytes = MinStepLogBytes - 1 }),
			"post_merge_steps: limits: max_log_bytes must be 0 (the default, 65536) or 1024 to 65536"},
		{"max_log_bytes over", steps(func(s *PostMergeSteps) { s.Limits.MaxLogBytes = MaxStepLogBytes + 1 }),
			"post_merge_steps: limits: max_log_bytes must be 0 (the default, 65536) to 65536"},
	}
	for _, x := range cases {
		t.Run(x.name, func(t *testing.T) {
			c := stepConfig()
			x.edit(&c)
			checkErr(t, c.ValidatePostMergeSteps(), x.want)
		})
	}
}

// TestValidatePostMergeStepsUnattendedArgs: a recipe without the go
// takes no argument a rule does not bound.
func TestValidatePostMergeStepsUnattendedArgs(t *testing.T) {
	no, yes := false, true
	const prefix = `post_merge_steps: recipe "onboard": requires_go false needs a pattern or enum for each of its ` +
		`max_args arguments; `
	cases := []struct {
		name string
		edit func(r *Recipe)
		want string
	}{
		{"no rules", func(r *Recipe) { r.RequiresGo = &no }, prefix + "argument 1 has none"},
		{"a position past the rules", func(r *Recipe) { r.RequiresGo = &no; r.Args = []ArgRule{{Enum: []string{"a"}}} },
			prefix + "argument 2 has none"},
		{"an empty rule", func(r *Recipe) { r.RequiresGo = &no; r.Args = []ArgRule{{}, {Pattern: "a"}} },
			prefix + "argument 1 has none"},
		{"every position ruled", func(r *Recipe) {
			r.RequiresGo = &no
			r.Args = []ArgRule{{Pattern: "a"}, {Enum: []string{"b"}}}
		}, ""},
		{"no arguments", func(r *Recipe) { r.RequiresGo = &no; r.MaxArgs = 0 }, ""},
		{"with the go", func(r *Recipe) { r.RequiresGo = &yes }, ""},
	}
	for _, x := range cases {
		t.Run(x.name, func(t *testing.T) {
			c := stepConfig()
			x.edit(&c.PostMergeSteps.Recipes[0])
			checkErr(t, c.ValidatePostMergeSteps(), x.want)
		})
	}
}

// TestCheckStepsPastTheRules: an argument past the position rules needs
// only the floor, and the last rule is not applied to it.
func TestCheckStepsPastTheRules(t *testing.T) {
	s := stepConfig().PostMergeSteps
	s.Recipes[0].Args = []ArgRule{{Pattern: `env=(prod|test)`}}
	one := func(args ...string) []Step { return []Step{{Recipe: stepRecipe, Args: args}} }
	checkErr(t, s.CheckSteps(stepProject, one("env=prod", "apply"), false), "")
	checkErr(t, s.CheckSteps(stepProject, one("env=prod", "-x"), false),
		`step 1: argument "-x": want 1 to 200 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`)
}

func TestCheckStepsArgRules(t *testing.T) {
	s := stepConfig().PostMergeSteps
	s.Recipes[0].MinArgs = 1
	s.Recipes[0].Args = []ArgRule{{Pattern: `env=(prod|test)`}, {Enum: []string{"plan", "apply"}}}
	one := func(args ...string) []Step { return []Step{{Recipe: stepRecipe, Args: args}} }
	cases := []struct {
		name  string
		steps []Step
		want  string
	}{
		{"both rules", one("env=prod", "apply"), ""},
		{"first rule only", one("env=test"), ""},
		{"too few", one(), `step 1: recipe "onboard" takes at least 1 arguments`},
		{"pattern is anchored at the end", one("env=prodx"),
			`step 1: argument 1 "env=prodx" does not match recipe "onboard"'s pattern env=(prod|test)`},
		{"pattern is anchored at the start", one("xenv=prod"),
			`step 1: argument 1 "xenv=prod" does not match recipe "onboard"'s pattern env=(prod|test)`},
		{"enum", one("env=prod", "destroy"), `step 1: argument 2 "destroy": recipe "onboard" takes one of plan, apply`},
		{"floor before the rule", one("env=prod", "-x"),
			`step 1: argument "-x": want 1 to 200 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`},
	}
	for _, x := range cases {
		t.Run(x.name, func(t *testing.T) { checkErr(t, s.CheckSteps(stepProject, x.steps, false), x.want) })
	}
}

// TestCheckStepsFloorUnderAPermissivePattern: a pattern admitting more
// than the floor still gets only what the floor admits.
func TestCheckStepsFloorUnderAPermissivePattern(t *testing.T) {
	s := stepConfig().PostMergeSteps
	s.Recipes[0].Args = []ArgRule{{Pattern: `.*`}}
	err := s.CheckSteps(stepProject, []Step{{Recipe: stepRecipe, Args: []string{"a;rm"}}}, false)
	checkErr(t, err, `step 1: argument "a;rm": want 1 to 200 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`)
}

func TestCheckStepsLoweredLimits(t *testing.T) {
	s := stepConfig().PostMergeSteps
	s.Limits = StepLimits{MaxSteps: 1, MaxArgLength: 3}
	two := []Step{{Recipe: stepRecipe}, {Recipe: stepRecipe}}
	checkErr(t, s.CheckSteps(stepProject, two, false), "at most 1 steps")
	checkErr(t, s.CheckSteps(stepProject, two[:1], false), "")
	long := []Step{{Recipe: stepRecipe, Args: []string{"abcd"}}}
	checkErr(t, s.CheckSteps(stepProject, long, false),
		`step 1: argument "abcd": want 1 to 3 characters of A-Z a-z 0-9 . _ : / = @ + , - not starting with -`)
}

func TestStepLimitsDefaults(t *testing.T) {
	var l StepLimits
	if l.Steps() != MaxSteps || l.Args() != MaxStepArgs || l.ArgLength() != MaxStepArgLength ||
		l.LogBytes() != MaxStepLogBytes {
		t.Errorf("default limits %d %d %d %d", l.Steps(), l.Args(), l.ArgLength(), l.LogBytes())
	}
	l = StepLimits{MaxSteps: 1, MaxArgs: 2, MaxArgLength: 3, MaxLogBytes: 4}
	if l.Steps() != 1 || l.Args() != 2 || l.ArgLength() != 3 || l.LogBytes() != 4 {
		t.Errorf("set limits %d %d %d %d", l.Steps(), l.Args(), l.ArgLength(), l.LogBytes())
	}
}

func TestCommandLine(t *testing.T) {
	st := Step{Recipe: "dns", Args: []string{"zone=a"}}
	var s PostMergeSteps
	if got := s.CommandLine(st); !slices.Equal(got, []string{"just", "dns", "zone=a"}) {
		t.Errorf("default command line %v", got)
	}
	s.Command = []string{"make", "-C", "ops"}
	if got := s.CommandLine(st); !slices.Equal(got, []string{"make", "-C", "ops", "dns", "zone=a"}) {
		t.Errorf("command line %v", got)
	}
	got := s.CommandWords()
	got[0] = "changed"
	if s.Command[0] != "make" || DefaultStepCommand[0] != "just" {
		t.Error("CommandWords shares its slice")
	}
}

func TestNeedsGo(t *testing.T) {
	no, yes := false, true
	s := PostMergeSteps{Recipes: []Recipe{{Name: "unset"}, {Name: "off", RequiresGo: &no}, {Name: "on", RequiresGo: &yes}}}
	for recipe, want := range map[string]bool{"unset": true, "off": false, "on": true, "gone": true} {
		if got := s.NeedsGo(recipe); got != want {
			t.Errorf("NeedsGo(%q) = %v, want %v", recipe, got, want)
		}
	}
}
