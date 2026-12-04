package profile

import (
	"slices"
	"testing"
)

func pushConfig(rules ...PushTask) Config {
	c := Defaults()
	c.PushTasks = rules
	return c
}

func validPush() PushTask {
	return PushTask{Name: "agentshared", Repository: "sperano/hollingsworth", Branch: "main",
		Paths: []string{"helm/kelos/agentshared/**"}, ProjectID: 1, Title: "Sync {short_sha}",
		Labels: []string{"auto-merge"}, Agent: "claude-opus"}
}

func TestValidatePushTasksAccepts(t *testing.T) {
	if err := pushConfig().ValidatePushTasks(); err != nil {
		t.Fatalf("no rules: %v", err)
	}
	other := validPush()
	other.Name, other.Branch, other.Labels = "b", "release/v1", nil
	if err := pushConfig(validPush(), other).ValidatePushTasks(); err != nil {
		t.Fatalf("valid rules: %v", err)
	}
}

func TestValidatePushTasksRefusals(t *testing.T) {
	edit := func(f func(*PushTask)) []PushTask {
		r := validPush()
		f(&r)
		return []PushTask{r}
	}
	cases := map[string]struct {
		rules []PushTask
		want  string
	}{
		"empty name":   {edit(func(r *PushTask) { r.Name = "" }), `push_tasks: name "" must be [a-z0-9-], at most 40 characters`},
		"upper name":   {edit(func(r *PushTask) { r.Name = "Sync" }), `push_tasks: name "Sync" must be [a-z0-9-], at most 40 characters`},
		"long name":    {edit(func(r *PushTask) { r.Name = "a234567890123456789012345678901234567890x" }), `push_tasks: name "a234567890123456789012345678901234567890x" must be [a-z0-9-], at most 40 characters`},
		"twice":        {[]PushTask{validPush(), validPush()}, `push_tasks: "agentshared" is listed twice`},
		"repository":   {edit(func(r *PushTask) { r.Repository = "hollingsworth" }), `push_tasks: agentshared: repository "hollingsworth" is not owner/name`},
		"dot repo":     {edit(func(r *PushTask) { r.Repository = "sperano/.." }), `push_tasks: agentshared: repository "sperano/.." is not owner/name`},
		"glob branch":  {edit(func(r *PushTask) { r.Branch = "release/*" }), `push_tasks: agentshared: branch "release/*" is not a branch name`},
		"empty branch": {edit(func(r *PushTask) { r.Branch = "" }), `push_tasks: agentshared: branch "" is not a branch name`},
		"dot branch":   {edit(func(r *PushTask) { r.Branch = "release/../main" }), `push_tasks: agentshared: branch "release/../main" is not a branch name`},
		"slash end":    {edit(func(r *PushTask) { r.Paths = []string{"docs/"} }), `push_tasks: agentshared: path pattern "docs/" has an empty segment`},
		"slash start":  {edit(func(r *PushTask) { r.Paths = []string{"/docs/**"} }), `push_tasks: agentshared: path pattern "/docs/**" has an empty segment`},
		"slash double": {edit(func(r *PushTask) { r.Paths = []string{"docs//a.md"} }), `push_tasks: agentshared: path pattern "docs//a.md" has an empty segment`},
		"no paths":     {edit(func(r *PushTask) { r.Paths = nil }), `push_tasks: agentshared: paths are required`},
		"empty path":   {edit(func(r *PushTask) { r.Paths = []string{""} }), `push_tasks: agentshared: path pattern "" is empty or uses {a,b}`},
		"alternation":  {edit(func(r *PushTask) { r.Paths = []string{"{a,b}/**"} }), `push_tasks: agentshared: path pattern "{a,b}/**" is empty or uses {a,b}`},
		"bad pattern":  {edit(func(r *PushTask) { r.Paths = []string{"a/[/b"} }), `push_tasks: agentshared: path pattern "a/[/b": syntax error in pattern`},
		"no title":     {edit(func(r *PushTask) { r.Title = " " }), `push_tasks: agentshared: title is required`},
		"not an agent": {edit(func(r *PushTask) { r.Agent = "eric" }), `push_tasks: agentshared: agent "eric" is not in variants`},
		"project":      {edit(func(r *PushTask) { r.ProjectID = 999 }), `push_tasks: agentshared: project_id 999 is not a configured project`},
		"empty label":  {edit(func(r *PushTask) { r.Labels = []string{""} }), `push_tasks: agentshared: a label is empty`},
		"in progress":  {edit(func(r *PushTask) { r.Labels = []string{"in progress"} }), `push_tasks: agentshared: label "in progress" would keep the task from starting`},
		"no agent":     {edit(func(r *PushTask) { r.Labels = []string{Defaults().Policy.NoAgentLabel} }), `push_tasks: agentshared: label "` + Defaults().Policy.NoAgentLabel + `" would keep the task from starting`},
		"chain":        {edit(func(r *PushTask) { r.Labels = []string{Defaults().Policy.ChainLabel} }), `push_tasks: agentshared: label "` + Defaults().Policy.ChainLabel + `" would keep the task from starting`},
	}
	for name, c := range cases {
		if err := pushConfig(c.rules...).ValidatePushTasks(); err == nil || err.Error() != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
}

func TestPushTaskLookups(t *testing.T) {
	a, b := validPush(), validPush()
	b.Name, b.Repository, b.ProjectID = "b", "sperano/dotfiles", 3
	c := pushConfig(a, b)
	if got := c.PushTasksOn("sperano/hollingsworth"); len(got) != 1 || got[0].Name != "agentshared" {
		t.Errorf("PushTasksOn = %+v", got)
	}
	if got := c.PushTasksOn("sperano/none"); got != nil {
		t.Errorf("PushTasksOn(none) = %+v", got)
	}
	if r, ok := c.PushTaskNamed("b"); !ok || r.Repository != "sperano/dotfiles" {
		t.Errorf("PushTaskNamed(b) = %+v, %v", r, ok)
	}
	if _, ok := c.PushTaskNamed("gone"); ok {
		t.Error("PushTaskNamed(gone) found")
	}
	var projects []int64
	for _, id := range []int64{1, 2, 3} {
		if c.PushTaskProject(id) {
			projects = append(projects, id)
		}
	}
	if !slices.Equal(projects, []int64{1, 3}) {
		t.Errorf("rule projects %v, want [1 3]", projects)
	}
}
