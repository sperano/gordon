package profile

import "testing"

func TestValidateProjectNamesRefusesTheGlobalChatProject(t *testing.T) {
	c := Config{Projects: []Project{{Name: "gordon"}}}
	if err := c.ValidateProjectNames(); err != nil {
		t.Fatalf("ValidateProjectNames = %v, want nil", err)
	}
	c.Projects = append(c.Projects, Project{Name: "global"})
	const want = `project "global": the name is reserved for the global chat task`
	if err := c.ValidateProjectNames(); err == nil || err.Error() != want {
		t.Fatalf("ValidateProjectNames = %v, want %q", err, want)
	}
}

func TestDefaultsTakeNoGlobalChatProject(t *testing.T) {
	if err := Defaults().ValidateProjectNames(); err != nil {
		t.Fatalf("Defaults().ValidateProjectNames = %v, want nil", err)
	}
}
