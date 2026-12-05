// Package renovate reads the updates a Renovate pull request proposes
// from its body's update table, and renders the Vikunja task Gordon
// creates for each major one: its title, its description (the pull
// request's link and its release notes) and the plain-text mark that
// identifies the update, package and target major version, so a
// redelivery, a later label or a rebase never creates a second task.
package renovate

import (
	"strings"
	"unicode"
)

// Update is one row of a Renovate pull request's update table.
type Update struct {
	Package string
	From    string
	To      string
}

// Major is the target's major version: its first run of digits ("26"
// for "26.04", "5" for "~> 5.0"), or the whole target when it has none.
func (u Update) Major() string {
	return majorOf(u.To)
}

// Key identifies the update across deliveries and pull requests: the
// package and its target major version. A newer patch of the same major
// keeps the key; a newer major target gets its own.
func (u Update) Key() string { return u.Package + "@" + u.Major() }

// PackageOf is the package of an update's key.
func PackageOf(key string) string {
	i := strings.LastIndex(key, "@")
	if i < 0 {
		return key
	}
	return key[:i]
}

// majorOf is a version's first run of digits, or the version when it has
// none.
func majorOf(v string) string {
	start := strings.IndexFunc(v, unicode.IsDigit)
	if start < 0 {
		return v
	}
	end := start
	for end < len(v) && v[end] >= '0' && v[end] <= '9' {
		end++
	}
	return v[start:end]
}

// Table header cells the parser keys on.
const (
	columnPackage = "Package"
	columnChange  = "Change"
	columnUpdate  = "Update"
	updateMajor   = "major"
)

// tableSeparator is in every cell of the row under a table's header.
const tableSeparator = "-"

// Updates are the major updates of the body's update table, in table
// order, each package and target major once. A row counts when its
// Update column says major or, without that column, when its target's
// major differs from its current one. A body without the table has
// none.
func Updates(body string) []Update {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for i, line := range lines {
		header := cells(line)
		pkg, change := index(header, columnPackage), index(header, columnChange)
		if pkg < 0 || change < 0 || i+1 >= len(lines) || !separator(lines[i+1]) {
			continue
		}
		return rows(lines[i+2:], pkg, change, index(header, columnUpdate))
	}
	return nil
}

// rows reads the table's rows until the first line that is no row.
func rows(lines []string, pkg, change, update int) []Update {
	var out []Update
	seen := map[string]bool{}
	for _, line := range lines {
		row := cells(line)
		if row == nil {
			break
		}
		if max(pkg, change, update) >= len(row) {
			continue
		}
		u, ok := parseRow(row, pkg, change, update)
		if ok && !seen[u.Key()] {
			seen[u.Key()] = true
			out = append(out, u)
		}
	}
	return out
}

// parseRow is the row's update, if it is a major one.
func parseRow(row []string, pkg, change, update int) (Update, bool) {
	from, to, ok := versions(row[change])
	name := packageName(row[pkg])
	switch {
	case !ok || name == "":
		return Update{}, false
	case update >= 0 && !strings.EqualFold(strings.TrimSpace(row[update]), updateMajor):
		return Update{}, false
	case update < 0 && majorOf(from) == majorOf(to):
		return Update{}, false
	}
	return Update{Package: name, From: from, To: to}, true
}

// cells splits a Markdown table row into its trimmed cells; nil for a
// line that is no row.
func cells(line string) []string {
	line = strings.TrimSpace(line)
	if len(line) < 2 || !strings.HasPrefix(line, "|") || !strings.HasSuffix(line, "|") {
		return nil
	}
	parts := strings.Split(line[1:len(line)-1], "|")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}

func index(header []string, name string) int {
	for i, h := range header {
		if h == name {
			return i
		}
	}
	return -1
}

// separator reports the row of dashes under a table's header.
func separator(line string) bool {
	row := cells(line)
	if row == nil {
		return false
	}
	for _, c := range row {
		if !strings.Contains(c, tableSeparator) || strings.Trim(c, ":-") != "" {
			return false
		}
	}
	return true
}

// packageName is a Package cell's name: the text of its first link
// ("[ubuntu](...) ([source](...))"), else the cell, without backticks.
func packageName(cell string) string {
	if strings.HasPrefix(cell, "[") {
		if end := strings.Index(cell, "]("); end > 0 {
			cell = cell[1:end]
		}
	}
	return strings.TrimSpace(strings.Trim(cell, "`"))
}

// changeArrows separate the current and the target version in a Change
// cell: Renovate writes →, older releases ->.
var changeArrows = []string{"→", "->"}

// versions are a Change cell's current and target versions, each in
// backticks: "`v1` → `v2`", possibly inside a diff link.
func versions(cell string) (from, to string, ok bool) {
	for _, arrow := range changeArrows {
		left, right, found := strings.Cut(cell, arrow)
		if !found {
			continue
		}
		from, okFrom := lastQuoted(left)
		to, okTo := firstQuoted(right)
		if okFrom && okTo {
			return from, to, true
		}
	}
	return "", "", false
}

func lastQuoted(s string) (string, bool) {
	end := strings.LastIndex(s, "`")
	if end < 0 {
		return "", false
	}
	start := strings.LastIndex(s[:end], "`")
	if start < 0 || end-start < 2 {
		return "", false
	}
	return s[start+1 : end], true
}

func firstQuoted(s string) (string, bool) {
	start := strings.Index(s, "`")
	if start < 0 {
		return "", false
	}
	end := strings.Index(s[start+1:], "`")
	if end < 1 {
		return "", false
	}
	return s[start+1 : start+1+end], true
}

// Find is the update of a key among the updates.
func Find(updates []Update, key string) (Update, bool) {
	for _, u := range updates {
		if u.Key() == key {
			return u, true
		}
	}
	return Update{}, false
}

// The body's release-notes section starts at its heading and runs to
// the next horizontal rule outside a <details> block: Renovate folds
// each package's notes into one, and a changelog's own rules stay in.
const (
	releaseNotesHeading = "### Release Notes"
	horizontalRule      = "---"
	detailsOpen         = "<details"
	detailsClose        = "</details>"
)

// ReleaseNotes is the Markdown of the body's release-notes section,
// without its heading; "" when the body has none.
func ReleaseNotes(body string) string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == releaseNotesHeading {
			return strings.TrimSpace(strings.Join(section(lines[i+1:]), "\n"))
		}
	}
	return ""
}

// section are the lines up to the first horizontal rule outside a
// <details> block.
func section(lines []string) []string {
	depth := 0
	for i, l := range lines {
		if depth <= 0 && strings.TrimSpace(l) == horizontalRule {
			return lines[:i]
		}
		depth += strings.Count(l, detailsOpen) - strings.Count(l, detailsClose)
	}
	return lines
}
