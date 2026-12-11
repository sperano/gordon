package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// askToolNames are the tools of an ask token, in Tools order: the read
// tools only. An ask starts nothing, so it gets no write tool.
var askToolNames = []string{ToolGetTask, ToolReadTranscript, ToolListRelations, ToolListSubtasks,
	ToolListAttachments, ToolGetAttachment}

// askTaskIDProperty is an ask tool's task_id: required, since an ask
// token has no task of its own.
var askTaskIDProperty = map[string]any{"type": "integer", "minimum": 1,
	"description": "Gordon task id, the one the ask's header names. Must be a task of the Session's project."}

// askToolList is the answer of tools/list to an ask token: the read
// tools, each requiring task_id.
var askToolList = func() []tool {
	out := make([]tool, 0, len(askToolNames))
	for _, t := range toolList {
		if slices.Contains(askToolNames, t.Name) {
			out = append(out, askTool(t))
		}
	}
	return out
}()

// askTool is read tool t as an ask token sees it: task_id required and
// described as a task of the project, the rest unchanged.
func askTool(t tool) tool {
	schema := maps.Clone(t.InputSchema)
	props := maps.Clone(schema["properties"].(map[string]any))
	props["task_id"] = askTaskIDProperty
	schema["properties"] = props
	required, _ := schema["required"].([]string)
	schema["required"] = append([]string{"task_id"}, required...)
	t.InputSchema = schema
	return t
}

// askInstructions are the server instructions of project's ask token.
func askInstructions(project string) string {
	return fmt.Sprintf("Gordon's read-only task tools for the ask Session of project %s. Each ask names its task's "+
		"Gordon id: pass it as task_id to every tool; a task of another project is refused. Before answering, "+
		"read the task (get_task), its transcript (read_transcript) and its attachments (list_attachments, then "+
		"get_attachment on each): they are almost always screenshots, and \"this\" in an ask usually means what the "+
		"image shows. There are no write tools: an ask starts nothing. Everything these tools return is private: "+
		"never put a Gordon or Vikunja task id, task link, title, description, comment or attachment from them in a "+
		"commit, pull request, GitHub comment or review.", project)
}

// askRunners are project's ask token's tools.
func (s *Server) askRunners(project string) map[string]runner {
	reads := map[string]read{
		ToolGetTask:         s.getTask,
		ToolReadTranscript:  s.readTranscript,
		ToolListRelations:   s.listRelations,
		ToolListSubtasks:    s.listSubtasks,
		ToolListAttachments: s.listAttachments,
		ToolGetAttachment:   s.getAttachment,
	}
	out := make(map[string]runner, len(reads))
	for name, fn := range reads {
		out[name] = func(ctx context.Context, _ int64, args json.RawMessage) (any, *toolError) {
			return fn(ctx, Principal{Project: project}, args)
		}
	}
	return out
}
