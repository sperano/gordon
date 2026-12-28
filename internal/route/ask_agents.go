package route

// AskAgents are the chat and planning agent settings of a task's
// project, which pick the Session an ask goes to
// (profile.Project.AskSessionFor): Chat answers a task's asks and the
// project chat, Plan a plan-now and an ask-first ask. Each holds its
// levels in the order they are tried, the project's setting then the
// global one ("" for none).
type AskAgents struct {
	Chat []string `json:"chat,omitempty"`
	Plan []string `json:"plan,omitempty"`
}

// chat are the chat agent's levels; none when unread.
func (a *AskAgents) chat() []string {
	if a == nil {
		return nil
	}
	return a.Chat
}

// plan are the planning agent's levels; none when unread.
func (a *AskAgents) plan() []string {
	if a == nil {
		return nil
	}
	return a.Plan
}
