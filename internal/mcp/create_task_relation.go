package mcp

import "github.com/sperano/gordon/internal/event"

// createTaskRelations are the relations create_task's relation takes:
// how the new task stands to the caller's task.
var createTaskRelations = []event.RelationKind{event.RelationRelated, event.RelationBlockedBy, event.RelationBlocking}

// createTaskRelationNotes tell, in create_task's answer, how the queued
// task stands to the caller's.
var createTaskRelationNotes = map[event.RelationKind]string{
	event.RelationRelated:   "related to your task",
	event.RelationBlockedBy: "blocked by your task (it waits for yours to be done)",
	event.RelationBlocking:  "blocking your task (yours waits for it to be done)",
}

// createTaskRelationProperty is create_task's relation.
var createTaskRelationProperty = map[string]any{"type": "string", "enum": createTaskRelations,
	"description": "How the new task stands to your task: related (the default), blocked_by (the new task " +
		"waits for yours to be done: Gordon never starts it while yours is open) or blocking (your task waits " +
		"for the new one)."}

// errCreateTaskRelation refuses an unknown relation; errRelationTaskless,
// one on a workstation agent's create_task without task_id, which relates
// the task to none.
const (
	errCreateTaskRelation = "relation %q is not one of %v"
	errRelationTaskless   = "relation needs task_id: without it the task is related to no task"
)

// relation is the kind the new task stands to the caller's task in:
// related when the call names none.
func (a createTaskArgs) relation() event.RelationKind {
	if a.Relation == "" {
		return event.RelationRelated
	}
	return a.Relation
}
