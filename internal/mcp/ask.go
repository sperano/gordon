package mcp

import (
	"maps"
	"slices"
)

// askToolNames are an ask token's tools, in toolList order: the read
// tools only. An ask starts nothing, so it gets no write or steps tool.
var askToolNames = []string{ToolGetTask, ToolReadTranscript, ToolListRelations, ToolListSubtasks,
	ToolListAttachments, ToolGetAttachment, ToolGitHubRateLimits}

// askToolList is the answer of tools/list to an ask token.
var askToolList = slices.DeleteFunc(slices.Clone(toolList), func(t tool) bool {
	return !slices.Contains(askToolNames, t.Name)
})

// askInstructions are the server instructions of an ask token.
const askInstructions = "Gordon's read-only task tools for an ask on a task. Without task_id a tool reads the " +
	"asked task; task_id (a Gordon task id) may name a task directly related to it (parent, subtask, blocked_by, " +
	"blocking, related). Before answering, read the task (get_task), its transcript (read_transcript) and its " +
	"attachments (list_attachments, then get_attachment on each): they are almost always screenshots, and " +
	"\"this\" in an ask usually means what the image shows. There are no write tools: an ask starts nothing. " +
	"Everything these tools return is private: never put a Gordon or Vikunja task id, task link, title, " +
	"description, comment or attachment from them in a commit, pull request, GitHub comment or review."

// askRunners are an ask token's tools: the task token's reads but
// list_post_merge_steps.
func (s *Server) askRunners() map[string]runner {
	all := s.runners()
	return maps.Collect(func(yield func(string, runner) bool) {
		for _, name := range askToolNames {
			if !yield(name, all[name]) {
				return
			}
		}
	})
}
