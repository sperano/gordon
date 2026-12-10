package notice

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// AgentReply is the post-notice kind of an agent's comment (the MCP
// server's post_comment), which Gordon records on the task's thread as
// the agent's reply: the action's detail is the reply
// (AgentReplyDetail).
const AgentReply = "agent-reply"

// AgentReplyDetail is an agent-reply action's detail: the agent (an
// agent user, else UnnamedAgent) and its Markdown, as written.
type AgentReplyDetail struct {
	Agent string `json:"agent"`
	Text  string `json:"text"`
}

// NewAgentReply is agent's reply text, its agent UnnamedAgent unless
// agent is a name an agent user may have.
func NewAgentReply(agent, text string) AgentReplyDetail {
	if !agentNamePattern.MatchString(agent) {
		agent = UnnamedAgent
	}
	return AgentReplyDetail{Agent: agent, Text: text}
}

// String is the detail, JSON.
func (d AgentReplyDetail) String() string {
	b, _ := json.Marshal(d) // two strings always marshal
	return string(b)
}

// ParseAgentReply reads an agent-reply action's detail; an agent name
// no agent user may have is UnnamedAgent.
func ParseAgentReply(detail string) (AgentReplyDetail, error) {
	var d AgentReplyDetail
	if err := json.Unmarshal([]byte(detail), &d); err != nil {
		return AgentReplyDetail{}, fmt.Errorf("agent reply detail: %w", err)
	}
	return NewAgentReply(d.Agent, d.Text), nil
}

// agentMarker starts every agent reply, then its agent and agentEnd.
const (
	agentMarker = "<!-- gordon:agent-reply agent="
	agentEnd    = " -->"
	// UnnamedAgent stands for the agent of a task with no single agent
	// assignee.
	UnnamedAgent = "agent"
)

// agentNamePattern is an agent name a marker may carry, as event's agent
// names are written.
var agentNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// agentReplyPattern reads an agent reply's marker at the start of a
// comment: the agent's name, as event's agent names are written.
var agentReplyPattern = regexp.MustCompile(`^` + regexp.QuoteMeta(agentMarker) + `([A-Za-z0-9._-]{1,64})` +
	regexp.QuoteMeta(agentEnd))

// agentMarkdown renders an agent's Markdown as GitHub does (tables,
// autolinks, strikethrough), dropping its raw HTML: no agent text can
// carry a marker, a script or a fake notice.
var agentMarkdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// Markdown is an agent's Markdown as Vikunja HTML, raw HTML dropped.
func Markdown(md string) string {
	var b bytes.Buffer
	// goldmark fails only when its writer does; a buffer never does.
	_ = agentMarkdown.Convert([]byte(md), &b)
	return strings.TrimSuffix(b.String(), "\n")
}

// AgentReplyText is the comment Gordon's user posted on Vikunja for agent
// (an agent user, else UnnamedAgent) with its Markdown text, before
// Gordon recorded the replies itself: the marker naming the agent, a line
// naming it for the reader, then the text rendered. AgentReplyBy still
// reads those comments.
func AgentReplyText(agent, md string) string {
	if !agentNamePattern.MatchString(agent) {
		agent = UnnamedAgent
	}
	return agentMarker + agent + agentEnd + "<p><strong>" + escape(agent) + "</strong> (agent):</p>\n" + Markdown(md)
}

// AgentReplyBy is the agent of a comment Gordon's user posted for one,
// false for any other comment: only Gordon's user can post the marker
// first, since an agent's own text is rendered with no raw HTML.
func AgentReplyBy(author, service, body string) (string, bool) {
	if service == "" || author != service {
		return "", false
	}
	m := agentReplyPattern.FindStringSubmatch(body)
	if m == nil {
		return "", false
	}
	return m[1], true
}
