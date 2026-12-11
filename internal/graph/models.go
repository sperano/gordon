package graph

// Task is a task of the thread page: its summary's fields, and the
// relations, pull requests, runs and transcript resolved on demand.
type Task struct {
	TaskSummary
	Description       *string
	DescriptionFormat DescriptionFormat
	// MessageModes are the responders a message to the task may be sent
	// to (messageModes).
	MessageModes []MessageMode
	// Agents are the agents setAgent takes (taskAgents).
	Agents []string
	// MoveProjects are the projects moveTask takes (moveProjects).
	MoveProjects []string
	// Cores and Memory are the names of the task's cores and memory
	// choices; nil for none.
	Cores  *string
	Memory *string
	// CoreChoices and MemoryChoices are the choices setResources takes
	// (taskChoices).
	CoreChoices   []CoreChoice
	MemoryChoices []MemoryChoice
}
