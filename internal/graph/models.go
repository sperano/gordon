package graph

// Task is a task of the thread page: its summary's fields, and the
// relations, pull requests, runs and transcript resolved on demand.
type Task struct {
	TaskSummary
	Description *string
}
