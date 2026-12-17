package mcp

import (
	"context"
	"encoding/json"
	"maps"
)

// workstationCreateTaskID is a workstation agent's create_task's
// optional task_id.
var workstationCreateTaskID = map[string]any{"type": "integer", "minimum": 1,
	"description": "Gordon id of a task to relate the new task to (\"your task\"); omitted: none, and " +
		"project is required."}

// workstationCreateTaskDescription is create_task's description for a
// workstation agent, which has no task of its own.
const workstationCreateTaskDescription = "File a standalone task (not a subtask) in a configured project: work " +
	"the owner asked for, a follow-up or a bug you found. With task_id, Gordon relates it to that task; without, " +
	"to no task. It is left in the backlog: nothing starts it but the owner. " + randomRequestIDNote

// workstationCreateTask is create_task t for a workstation agent:
// task_id optional, project required.
func workstationCreateTask(t tool) tool {
	schema := maps.Clone(t.InputSchema)
	props := maps.Clone(schema["properties"].(map[string]any))
	props["task_id"] = workstationCreateTaskID
	project := maps.Clone(props["project"].(map[string]any))
	project["description"] = "Gordon project name."
	props["project"] = project
	schema["properties"] = props
	required, _ := schema["required"].([]string)
	schema["required"] = append([]string{"project"}, required...)
	t.InputSchema = schema
	t.Description = workstationCreateTaskDescription
	return t
}

// createTaskOf is a workstation agent's create_task: related to the task
// its task_id named, or, without (task tasklessTask), to no task.
func (s *Server) createTaskOf(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	if task == tasklessTask {
		return s.createUnrelatedTask(ctx, raw)
	}
	return s.createTask(ctx, task, raw)
}

// tasklessTask is the task key workstationTask answers for a
// create_task without task_id: no task key is 0.
const tasklessTask int64 = 0
