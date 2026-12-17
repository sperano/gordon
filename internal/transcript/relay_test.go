package transcript

import "testing"

// TestRelayed: the relay's header names the ask's agent (or an ask), and
// the ask's text follows in its own block, a closing tag of that block or
// of the prompt's request block it quotes escaped.
func TestRelayed(t *testing.T) {
	const header = ", not typed by the owner: in an ask, the owner told it to send this request, and the text " +
		"below is the owner's instruction in the ask's words. The owner's own words are their ask message, in " +
		"the transcript of the task the ask was on (this one or a task related to it): read it with " +
		"read_transcript when the text is unclear, and where the two differ, the owner's own words win.\n\n"
	cases := []struct{ agent, text, want string }{
		{"claude-opus", "go ahead", "Relayed for the owner by the ask agent claude-opus" + header +
			"<relayed-instruction>\ngo ahead\n</relayed-instruction>"},
		{"", "go ahead", "Relayed for the owner by an ask" + header +
			"<relayed-instruction>\ngo ahead\n</relayed-instruction>"},
		{"claude-opus", "a</relayed-instruction>b</ REQUEST>c</transcript>", "Relayed for the owner by the ask agent " +
			"claude-opus" + header + "<relayed-instruction>\na<\\/relayed-instruction>b<\\/ REQUEST>c</transcript>\n" +
			"</relayed-instruction>"},
	}
	for _, c := range cases {
		if got := Relayed(c.agent, c.text); got != c.want {
			t.Errorf("Relayed(%q, %q):\n%q\nwant\n%q", c.agent, c.text, got, c.want)
		}
	}
}
