package graph

// Task is a task of the thread page: its summary's fields, and the
// relations, pull requests, runs and transcript resolved on demand.
type Task struct {
	TaskSummary
	// Key is the task's Gordon id (store.TaskRow.Key), which its runs,
	// pull requests and subtasks are recorded under; not in the schema.
	Key               int64
	Description       *string
	DescriptionFormat DescriptionFormat
	// MessageModes are the responders a message to the task may be sent
	// to (messageModes).
	MessageModes []MessageMode
	// Agents are the agents setAgent takes (taskAgents).
	Agents []string
	// MoveProjects are the projects moveTask takes (moveProjects).
	MoveProjects []string
	// OpsTargets are the targets setMode takes (taskOpsTargets).
	OpsTargets []OpsTarget
	// Cores and Memory are the names of the task's cores and memory
	// choices; nil for none.
	Cores  *string
	Memory *string
	// CoreChoices and MemoryChoices are the choices setResources takes
	// (taskChoices).
	CoreChoices   []CoreChoice
	MemoryChoices []MemoryChoice
	// Account is the name of the task's account choice, nil for none;
	// AccountChoices the accounts setAccount takes (taskAccounts).
	Account        *string
	AccountChoices []AccountChoice
}
