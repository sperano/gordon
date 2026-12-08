package graph

//go:generate go tool gqlgen generate

// Resolver answers the schema's queries from a Store and stores its
// mutations' commands there. Its query methods (schema.resolvers.go)
// call the readers in reads.go, but for projects, which reads
// Store.TaskProjects as it is; its mutations call commands.go.
type Resolver struct {
	Store Store
	// Projects are the routing configuration's project names: the
	// projects a createTask may name.
	Projects []string
	// ParallelProjects are the names of the projects whose chains run
	// their subtasks in parallel: a task graph's schedule says so.
	ParallelProjects []string
	// FanOutProjects are the names of the projects with at least two ask
	// Sessions: a sendMessage FAN_OUT on a task of any other is refused.
	FanOutProjects []string
}
