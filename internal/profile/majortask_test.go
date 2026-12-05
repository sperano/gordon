package profile

import "testing"

func majorConfig(rules ...MajorTask) Config {
	c := Defaults()
	c.MajorTasks = rules
	return c
}

func validMajor() MajorTask {
	return MajorTask{Repository: "sperano/hollingsworth", ProjectID: 3, Author: RenovateAuthor, Label: RenovateMajor}
}

// TestMajorTasksDefault: Hollingsworth alone is opted in, into its own
// project, and the default validates.
func TestMajorTasksDefault(t *testing.T) {
	c := Defaults()
	if len(c.MajorTasks) != 1 || c.MajorTasks[0] != validMajor() {
		t.Fatalf("default major tasks %+v, want only %+v", c.MajorTasks, validMajor())
	}
	if p, ok := c.Project(c.MajorTasks[0].ProjectID); !ok || p.Name != "hollingsworth" {
		t.Fatalf("default project %+v, %v", p, ok)
	}
	if err := c.ValidateMajorTasks(); err != nil {
		t.Fatal(err)
	}
	if err := majorConfig().ValidateMajorTasks(); err != nil {
		t.Fatalf("no rules: %v", err)
	}
}

func TestValidateMajorTasksRefusals(t *testing.T) {
	edit := func(f func(*MajorTask)) []MajorTask {
		r := validMajor()
		f(&r)
		return []MajorTask{r}
	}
	cases := map[string]struct {
		rules []MajorTask
		want  string
	}{
		"twice":      {[]MajorTask{validMajor(), validMajor()}, `renovate_major_tasks: "sperano/hollingsworth" is listed twice`},
		"repository": {edit(func(r *MajorTask) { r.Repository = "hollingsworth" }), `renovate_major_tasks: hollingsworth: repository is not owner/name`},
		"dot repo":   {edit(func(r *MajorTask) { r.Repository = "sperano/.." }), `renovate_major_tasks: sperano/..: repository is not owner/name`},
		"no pr project": {edit(func(r *MajorTask) { r.Repository = "sperano/unknown" }),
			`renovate_major_tasks: sperano/unknown: no configured project takes the repository's pull requests`},
		"project":   {edit(func(r *MajorTask) { r.ProjectID = 999 }), `renovate_major_tasks: sperano/hollingsworth: project_id 999 is not a configured project`},
		"no author": {edit(func(r *MajorTask) { r.Author = " " }), `renovate_major_tasks: sperano/hollingsworth: author is required`},
		"no label":  {edit(func(r *MajorTask) { r.Label = "" }), `renovate_major_tasks: sperano/hollingsworth: label is required`},
	}
	for name, c := range cases {
		if err := majorConfig(c.rules...).ValidateMajorTasks(); err == nil || err.Error() != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
}

func TestMajorTaskOn(t *testing.T) {
	other := validMajor()
	other.Repository, other.ProjectID = "sperano/vigie", 103
	c := majorConfig(validMajor(), other)
	if r, ok := c.MajorTaskOn("sperano/vigie"); !ok || r.ProjectID != 103 {
		t.Errorf("MajorTaskOn(vigie) = %+v, %v", r, ok)
	}
	if _, ok := c.MajorTaskOn("sperano/none"); ok {
		t.Error("MajorTaskOn(none) found")
	}
}
