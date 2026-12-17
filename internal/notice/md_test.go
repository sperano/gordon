package notice

import "testing"

func TestMarkdownHelpers(t *testing.T) {
	cases := []struct{ name, got, want string }{
		{"text", mdText("#3 *a* _b_ `c` [d] <e> f|g ~h !i &j \\k\nl"),
			`\#3 \*a\* \_b\_ ` + "\\`c\\`" + ` \[d\] \<e\> f\|g \~h \!i \&j \\k l`},
		{"link", mdLink("o/r#1 [x]", "https://h/a b(c)<d>"), `[o/r\#1 \[x\]](https://h/a%20b%28c%29%3Cd%3E)`},
		{"text line breaks", mdText("a\r\nb\rc"), "a b c"},
		{"link line breaks", mdLink("x", "https://h/a\nb\rc"), "[x](https://h/a%0Ab%0Dc)"},
		{"code", mdCode("a`b\nc"), "`a'b c`"},
		{"code line breaks", mdCode("a\r\nb\rc"), "`a b c`"},
		{"codes", codes([]string{"a", "b"}), "`a`, `b`"},
		{"paragraphs", paragraphs("a", "", "b"), "a\n\nb"},
		{"fence", fenced("x"), "```\nx\n```"},
		{"longer fence", fenced("a ```` b"), "`````\na ```` b\n`````"},
		{"table cell", tableCell("`a|b`"), "`a\\|b`"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, c.got, c.want)
		}
	}
}
