// Package lifecycle performs the task lifecycle's writes (Gordon 06):
// the outbox executors of labels, assignments, relations and the tasks
// Gordon creates, all on Gordon's own task rows, and of the notices and
// agent replies recorded on the task's thread. Every write is preceded by
// a read of the state it changes, so a repeated or recovered action that
// already applied writes nothing twice; a notice is found again by its
// key on the thread, or, posted on Vikunja before notices were recorded,
// by its post record.
package lifecycle

// User is a user as a task names one: an assignee or a creator.
type User struct {
	Username string
}

// Label is a label on a task and who it counts as created by.
type Label struct {
	Title     string
	CreatedBy User
}

// Task is a task as the lifecycle reads it (Executor.gordonTask).
type Task struct {
	// ID is its task key; Index its Gordon id.
	ID        int64
	ProjectID int64
	Title     string
	// Description and CreatedBy identify a push task's mark.
	Description string
	CreatedBy   User
	Index       int64
	Done        bool
	Labels      []Label
	Assignees   []User
	// RelatedTasks holds the related tasks by Vikunja relation kind
	// (store.VikunjaParentTask, ...).
	RelatedTasks map[string][]Related
}

// Related is a related task.
type Related struct {
	ID    int64
	Title string
	Index int64
	Done  bool
}
