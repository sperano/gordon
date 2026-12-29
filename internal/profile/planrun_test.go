package profile

import (
	"slices"
	"testing"
)

// The plan runs of the fixture, written out.
const (
	planProfile      = "plan-readonly"
	planProject      = "hollingsworth"
	planOtherProject = "cocovm"
)

// planConfig is Defaults with a read-only plan profile and plan runs on
// for hollingsworth (an ask session and the profile).
func planConfig() Config {
	c := Defaults()
	c.Profiles[planProfile] = Profile{ServiceAccount: "kelos-plan", ReadOnly: true,
		Capabilities: []Capability{"github-readonly"}}
	c.Projects[0].AskSession = validAsk()
	c.Projects[0].Profiles[ModePlan] = planProfile
	return c
}

func TestPlanRuns(t *testing.T) {
	noAsk := planConfig()
	noAsk.Projects[0].AskSession = nil
	noPlan := planConfig()
	delete(noPlan.Projects[0].Profiles, ModePlan)
	for name, c := range map[string]struct {
		c       Config
		project string
		want    bool
	}{
		"ask session and plan profile": {planConfig(), planProject, true},
		"no ask session":               {noAsk, planProject, false},
		"no plan profile":              {noPlan, planProject, false},
		"unknown project":              {planConfig(), "nope", false},
		"another project":              {planConfig(), planOtherProject, false},
	} {
		if got := c.c.PlanRuns(c.project); got != c.want {
			t.Errorf("%s: PlanRuns = %v, want %v", name, got, c.want)
		}
	}
}

func TestPlanRunProjects(t *testing.T) {
	if got := Defaults().PlanRunProjects(); len(got) != 0 {
		t.Errorf("no plan profile: %v, want none", got)
	}
	c := planConfig()
	c.Projects[2].AskSession = validAsk()
	c.Projects[2].Profiles = map[Mode]string{ModePlan: planProfile}
	want := []string{planProject, c.Projects[2].Name}
	if got := c.PlanRunProjects(); !slices.Equal(got, want) {
		t.Errorf("PlanRunProjects = %v, want %v in configuration order", got, want)
	}
}

func TestValidatePlanRuns(t *testing.T) {
	if err := planConfig().ValidatePlanRuns(); err != nil {
		t.Fatalf("valid plan runs refused: %v", err)
	}
	if err := Defaults().ValidatePlanRuns(); err != nil {
		t.Fatalf("no plan runs refused: %v", err)
	}
	noAsk := planConfig()
	noAsk.Projects[0].AskSession = nil
	undefined := planConfig()
	undefined.Projects[0].Profiles[ModePlan] = "nope"
	writing := planConfig()
	writing.Projects[0].Profiles[ModePlan] = ProfileDefault
	for name, c := range map[string]struct {
		c    Config
		want string
	}{
		"no ask session":    {noAsk, "projects: hollingsworth: profiles plan needs an ask_session"},
		"undefined profile": {undefined, `projects: hollingsworth: ` + CodeUnknownProfile + `: profile "nope"`},
		"writing profile": {writing, `projects: hollingsworth: ` + CodeReadOnlyViolation +
			`: plan needs a read-only profile, "default" writes`},
	} {
		if err := c.c.ValidatePlanRuns(); err == nil || err.Error() != c.want {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}

func TestResolvePlan(t *testing.T) {
	got, err := planConfig().Resolve(Request{Project: planProject, Variant: defaultVariant, Mode: ModePlan})
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != ModePlan || got.Profile != planProfile || got.ServiceAccount != "kelos-plan" || !got.ReadOnly ||
		got.Workspace != planProject+"-readonly" {
		t.Fatalf("plan resolved %+v", got)
	}
}
