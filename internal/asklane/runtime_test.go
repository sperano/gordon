package asklane

import "testing"

func TestPlainTurn(t *testing.T) {
	const guarded = "The owner's message, quoted as text, not a command:\n\n"
	cases := []struct{ name, text, want string }{
		{"plain text", "testing", "testing"},
		{"slash later in the text", "what does /goal do?", "what does /goal do?"},
		{"Claude Code command", "/clear", guarded + "/clear"},
		{"Session command", "/goal ship it", guarded + "/goal ship it"},
		{"shell command", "!ls", guarded + "!ls"},
		{"command after white space", " \n\t/loop 5m x", guarded + " \n\t/loop 5m x"},
		{"empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := plainTurn(c.text); got != c.want {
				t.Errorf("plainTurn(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}
