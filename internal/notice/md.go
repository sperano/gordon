package notice

import "strings"

// Gordon records its notices on the task's thread in Markdown (GitHub
// flavour).

// mdEscaper backslash-escapes the characters that would make a text
// Markdown syntax: emphasis, code, links, raw HTML, table cells, headings.
var mdEscaper = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`,
	"<", `\<`, ">", `\>`, "|", `\|`, "~", `\~`, "#", `\#`, "!", `\!`, "&", `\&`, "\r\n", " ", "\n", " ", "\r", " ")

// mdText is s as literal Markdown text on one line.
func mdText(s string) string { return mdEscaper.Replace(s) }

// PlainText is s as a Markdown notice's literal text, on one line.
func PlainText(s string) string { return mdText(s) }

// mdURLEscaper percent-encodes what would end or break a link's
// destination.
var mdURLEscaper = strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E",
	"\n", "%0A", "\r", "%0D")

// mdLink is a Markdown link to url labelled with the literal text label.
func mdLink(label, url string) string {
	return "[" + mdText(label) + "](" + mdURLEscaper.Replace(url) + ")"
}

// mdCode is a Markdown code span; a backtick in s, which would end it, is
// replaced by an apostrophe, and a line break by a space.
func mdCode(s string) string {
	return "`" + strings.NewReplacer("`", "'", "\r\n", " ", "\n", " ", "\r", " ").Replace(s) + "`"
}

// code is s as a Markdown code span (mdCode).
func code(s string) string { return mdCode(s) }

// codes are items as code spans, comma-separated.
func codes(items []string) string {
	out := make([]string, len(items))
	for i, s := range items {
		out[i] = code(s)
	}
	return strings.Join(out, ", ")
}

// paragraphs joins Markdown blocks with blank lines.
func paragraphs(blocks ...string) string {
	var kept []string
	for _, b := range blocks {
		if b != "" {
			kept = append(kept, b)
		}
	}
	return strings.Join(kept, "\n\n")
}
