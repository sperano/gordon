package profile

// ParallelProjects are the Vikunja ids of the projects whose chains run
// their subtasks in parallel (Project.ParallelSubtasks); none when no
// project does.
func (c Config) ParallelProjects() map[int64]bool {
	out := map[int64]bool{}
	for _, p := range c.Projects {
		if p.ParallelSubtasks {
			out[p.VikunjaID] = true
		}
	}
	return out
}
