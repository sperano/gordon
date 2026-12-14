package profile

import "fmt"

// GlobalChatProject is the reserved project of the global chat task,
// which its migration creates: no routing project may take its name, so
// no configured project's routing, board or settings reach the task.
const GlobalChatProject = "global"

// ValidateProjectNames refuses a project named GlobalChatProject.
func (c Config) ValidateProjectNames() error {
	if _, ok := c.ProjectNamed(GlobalChatProject); ok {
		return fmt.Errorf("project %q: the name is reserved for the global chat task", GlobalChatProject)
	}
	return nil
}
