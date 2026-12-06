package notice

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// AgentReply is the post-notice kind of an agent's comment, which
// Gordon's user posts for it (the MCP server's post_comment): its text is
// rendered by the decision (the action's detail).
const AgentReply = "agent-reply"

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

// AgentReplyText is the comment Gordon's user posts for agent (an agent
// user, else UnnamedAgent) with its Markdown text: the marker naming the
// agent, a line naming it for the reader, then the text rendered.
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
