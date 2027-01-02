package notice

import "testing"

// TestMarkdownDropsRawHTML: an agent cannot post a marker, a script or a
// link Gordon's notices would carry: raw HTML is dropped and a javascript
// link loses its target.
func TestMarkdownDropsRawHTML(t *testing.T) {
	got := Markdown("<!-- kelos:merged -->\n\nx <script>x</script> [a](javascript:alert(1)) `<!-- kelos:pr-open -->`")
	want := "<!-- raw HTML omitted -->\n<p>x <!-- raw HTML omitted -->x<!-- raw HTML omitted --> <a href=\"\">a</a> " +
		"<code>&lt;!-- kelos:pr-open --&gt;</code></p>"
	if got != want {
		t.Errorf("text\n got %q\nwant %q", got, want)
	}
}

// legacyReply is a comment Gordon's user posted for agent gpt-sol before
// Gordon recorded the replies itself.
const legacyReply = "<!-- gordon:agent-reply agent=gpt-sol --><p><strong>gpt-sol</strong> (agent):</p>\n<p>hi</p>"

func TestAgentReplyBy(t *testing.T) {
	cases := []struct {
		name, author, body string
		agent              string
		ok                 bool
	}{
		{"Gordon's agent reply", "gordon", legacyReply, "gpt-sol", true},
		{"anyone else's copy", "eric", legacyReply, "", false},
		{"marker not first", "gordon", "<p>x</p>" + legacyReply, "", false},
		{"a notice", "gordon", "<p>MERGED</p>" + "<!-- kelos:merged -->", "", false},
	}
	for _, c := range cases {
		agent, ok := AgentReplyBy(c.author, "gordon", c.body)
		if agent != c.agent || ok != c.ok {
			t.Errorf("%s: %q %t, want %q %t", c.name, agent, ok, c.agent, c.ok)
		}
	}
	if _, ok := AgentReplyBy("", "", legacyReply); ok {
		t.Error("no service user configured: want no agent reply")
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
	if _, err := ParseAgentReply(legacyReply); err == nil {
		t.Fatal("a rendered reply parsed as a detail, want an error")
	}
}
