package notice

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestAgentReplyText(t *testing.T) {
	got := AgentReplyText("claude-opus", "Done: **PR** opened.\n\n- one")
	want := "<!-- gordon:agent-reply agent=claude-opus --><p><strong>claude-opus</strong> (agent):</p>\n" +
		"<p>Done: <strong>PR</strong> opened.</p>\n<ul>\n<li>one</li>\n</ul>"
	if got != want {
		t.Errorf("text\n got %q\nwant %q", got, want)
	}
}

// TestAgentReplyTextDropsRawHTML: an agent cannot post a marker, a script
// or a link Gordon's notices would carry: raw HTML is dropped and a
// javascript link loses its target.
func TestAgentReplyTextDropsRawHTML(t *testing.T) {
	got := AgentReplyText("claude-opus", "<!-- kelos:merged -->\n\nx <script>x</script> [a](javascript:alert(1)) `<!-- kelos:pr-open -->`")
	want := "<!-- gordon:agent-reply agent=claude-opus --><p><strong>claude-opus</strong> (agent):</p>\n" +
		"<!-- raw HTML omitted -->\n<p>x <!-- raw HTML omitted -->x<!-- raw HTML omitted --> <a href=\"\">a</a> " +
		"<code>&lt;!-- kelos:pr-open --&gt;</code></p>"
	if got != want {
		t.Errorf("text\n got %q\nwant %q", got, want)
	}
	if k := Kinds(got); len(k) != 0 {
		t.Errorf("legacy markers %v, want none", k)
	}
}

func TestAgentReplyTextUnnamedAgent(t *testing.T) {
	for _, agent := range []string{"", "bad name", "x -->"} {
		got := AgentReplyText(agent, "hi")
		want := "<!-- gordon:agent-reply agent=agent --><p><strong>agent</strong> (agent):</p>\n<p>hi</p>"
		if got != want {
			t.Errorf("agent %q: %q, want %q", agent, got, want)
		}
	}
}

func TestAgentReplyBy(t *testing.T) {
	reply := AgentReplyText("gpt-sol", "hi")
	cases := []struct {
		name, author, body string
		agent              string
		ok                 bool
	}{
		{"Gordon's agent reply", "gordon", reply, "gpt-sol", true},
		{"anyone else's copy", "eric", reply, "", false},
		{"marker not first", "gordon", "<p>x</p>" + reply, "", false},
		{"a notice", "gordon", "<p>MERGED</p>" + "<!-- kelos:merged -->", "", false},
	}
	for _, c := range cases {
		agent, ok := AgentReplyBy(c.author, "gordon", c.body)
		if agent != c.agent || ok != c.ok {
			t.Errorf("%s: %q %t, want %q %t", c.name, agent, ok, c.agent, c.ok)
		}
	}
	if _, ok := AgentReplyBy("", "", reply); ok {
		t.Error("no service user configured: want no agent reply")
	}
}

// TestTrustedLeavesAgentRepliesOut: an agent reply Gordon's user posted
// is no notice (Trusted), but it is one of that user's comments
// (ByService).
func TestTrustedLeavesAgentRepliesOut(t *testing.T) {
	notice := event.TaskComment{ID: 1, Author: "gordon", Body: "<p>MERGED</p>"}
	reply := event.TaskComment{ID: 2, Author: "gordon", Body: AgentReplyText("gpt-sol", "MERGED")}
	owner := event.TaskComment{ID: 3, Author: "eric", Body: "<p>hi</p>"}
	all := []event.TaskComment{notice, reply, owner}
	if got := Trusted(all, "gordon"); !reflect.DeepEqual(got, []event.TaskComment{notice}) {
		t.Errorf("Trusted %+v, want the notice only", got)
	}
	if got := ByService(all, "gordon"); !reflect.DeepEqual(got, []event.TaskComment{notice, reply}) {
		t.Errorf("ByService %+v, want the notice and the reply", got)
	}
	if got := ByService(all, ""); got != nil {
		t.Errorf("ByService without a service user %+v, want none", got)
	}
}

// TestAgentReplyDetail: the detail carries the agent and its Markdown as
// written, through JSON; a name no agent user may have is UnnamedAgent,
// on the way in and out.
func TestAgentReplyDetail(t *testing.T) {
	d := NewAgentReply("claude-opus", "Done: **PR** <b>x</b>\n\"q\"")
	if got, want := d.String(), `{"agent":"claude-opus","text":"Done: **PR** \u003cb\u003ex\u003c/b\u003e\n\"q\""}`; got != want {
		t.Fatalf("detail %s, want %s", got, want)
	}
	back, err := ParseAgentReply(d.String())
	if err != nil || back != d {
		t.Fatalf("ParseAgentReply = %+v, %v, want %+v", back, err, d)
	}
	for _, agent := range []string{"", "two words", "<b>"} {
		if got := NewAgentReply(agent, "x").Agent; got != UnnamedAgent {
			t.Errorf("NewAgentReply(%q) agent %q, want %q", agent, got, UnnamedAgent)
		}
		if got, err := ParseAgentReply(`{"agent":"` + agent + `","text":"x"}`); err != nil || got.Agent != UnnamedAgent {
			t.Errorf("ParseAgentReply of agent %q = %+v, %v, want %q", agent, got, err, UnnamedAgent)
		}
	}
	if _, err := ParseAgentReply(AgentReplyText("claude-opus", "x")); err == nil {
		t.Fatal("a rendered reply parsed as a detail, want an error")
	}
}
