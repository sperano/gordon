package renovate

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// fixturePR is a Renovate pull request as GitHub serves it, from
// sperano/hollingsworth (the major label added).
type fixturePR struct {
	Number  int    `json:"number"`
	Title   string `json:"title"`
	HTMLURL string `json:"html_url"`
	Body    string `json:"body"`
}

func loadPR(t *testing.T, name string) fixturePR {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var pr fixturePR
	if err := json.Unmarshal(raw, &pr); err != nil {
		t.Fatal(err)
	}
	return pr
}

// TestUpdatesFromRenovatePullRequests: the real bodies' tables give the
// package, its current and its target version.
func TestUpdatesFromRenovatePullRequests(t *testing.T) {
	for name, want := range map[string]Update{
		"pr486.json": {Package: "opentofu/setup-opentofu", From: "v1", To: "v2"},
		"pr488.json": {Package: "ubuntu", From: "24.04", To: "26.04"},
	} {
		got := Updates(loadPR(t, name).Body)
		if !reflect.DeepEqual(got, []Update{want}) {
			t.Errorf("%s: Updates = %+v, want %+v", name, got, want)
		}
	}
}

func table(header, sep string, rows ...string) string {
	return "This PR contains the following updates:\n\n" + header + "\n" + sep + "\n" + strings.Join(rows, "\n") + "\n\n---\n"
}

func TestUpdatesRows(t *testing.T) {
	const withUpdate, sep4 = "| Package | Type | Update | Change |", "|---|---|---|---|"
	const noUpdate, sep2 = "| Package | Change |", "| :--- | --- |"
	cases := map[string]struct {
		body string
		want []Update
	}{
		"minor row skipped": {table(withUpdate, sep4,
			"| [a](https://x) | | minor | `1.0` → `1.1` |",
			"| [b](https://x) | | Major | `1.0` → `2.0` |"),
			[]Update{{"b", "1.0", "2.0"}}},
		"repeated key once": {table(withUpdate, sep4,
			"| b | | major | `1.0` → `2.0` |",
			"| b | | major | `1.1` → `2.1` |"),
			[]Update{{"b", "1.0", "2.0"}}},
		"no update column, majors compared": {table(noUpdate, sep2,
			"| `same` | `1.2.0` → `1.3.0` |",
			"| `bumped` | `^8.0.0` → `^9.0.0` |"),
			[]Update{{"bumped", "^8.0.0", "^9.0.0"}}},
		"legacy arrow in a diff link": {table(noUpdate, sep2,
			"| [c](https://x) ([source](https://y)) | [`v3.1.0` -> `v4.0.0`](https://renovatebot.com/diffs/npm/c/v3.1.0/v4.0.0) |"),
			[]Update{{"c", "v3.1.0", "v4.0.0"}}},
		"unreadable rows skipped": {table(withUpdate, sep4,
			"| short | row |",
			"| d | | major | 1.0 → 2.0 |",
			"| | | major | `1` → `2` |",
			"| e | | major | `1` → `2` |"),
			[]Update{{"e", "1", "2"}}},
		"table ends at the first non-row": {table(withUpdate, sep4,
			"| f | | major | `1` → `2` |", "", "| g | | major | `1` → `2` |"),
			[]Update{{"f", "1", "2"}}},
		"no separator":     {withUpdate + "\n| f | | major | `1` → `2` |\n", nil},
		"no change column": {table("| Package | Update |", "|---|---|", "| f | major |"), nil},
		"no table":         {"Just text.", nil},
		"crlf":             {strings.ReplaceAll(table(noUpdate, sep2, "| h | `1` → `2` |"), "\n", "\r\n"), []Update{{"h", "1", "2"}}},
	}
	for name, c := range cases {
		if got := Updates(c.body); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Updates = %+v, want %+v", name, got, c.want)
		}
	}
}

func TestKeys(t *testing.T) {
	for _, c := range []struct {
		u          Update
		major, key string
	}{
		{Update{"ubuntu", "24.04", "26.04"}, "26", "ubuntu@26"},
		{Update{"cloudflare", "~> 4.52", "~> 5.0"}, "5", "cloudflare@5"},
		{Update{"opentofu/setup-opentofu", "v1", "v2"}, "2", "opentofu/setup-opentofu@2"},
		{Update{"@types/node", "20.1.0", "22.0.1"}, "22", "@types/node@22"},
		{Update{"img", "stable", "latest"}, "latest", "img@latest"},
	} {
		if got := c.u.Major(); got != c.major {
			t.Errorf("%+v: Major = %q, want %q", c.u, got, c.major)
		}
		if got := c.u.Key(); got != c.key {
			t.Errorf("%+v: Key = %q, want %q", c.u, got, c.key)
		}
		if got := PackageOf(c.key); got != c.u.Package {
			t.Errorf("PackageOf(%q) = %q, want %q", c.key, got, c.u.Package)
		}
	}
	if got := PackageOf("plain"); got != "plain" {
		t.Errorf("PackageOf(plain) = %q", got)
	}
}

func TestFind(t *testing.T) {
	updates := []Update{{"a", "1", "2"}, {"b", "1.0", "3.1"}}
	if u, ok := Find(updates, "b@3"); !ok || u != updates[1] {
		t.Errorf("Find(b@3) = %+v, %v", u, ok)
	}
	if _, ok := Find(updates, "b@4"); ok {
		t.Error("Find(b@4) found a retargeted update")
	}
}

// TestReleaseNotes: the section runs from its heading to the rule after
// the last <details> block; a rule inside a changelog stays.
func TestReleaseNotes(t *testing.T) {
	notes := ReleaseNotes(loadPR(t, "pr486.json").Body)
	if !strings.HasPrefix(notes, "<details>\n<summary>opentofu/setup-opentofu</summary>\n\n### [`v2.0.2`]") ||
		!strings.HasSuffix(notes, "compare/v1...v2.0.0>\n\n</details>") {
		t.Errorf("notes start %q end %q", notes[:80], notes[len(notes)-80:])
	}
	if strings.Contains(notes, "### Configuration") {
		t.Error("notes run into the configuration section")
	}
	body := "| a |\n\n### Release Notes\n\n<details open>\n<summary>a</summary>\n\nx\n\n---\n\ny\n\n</details>\n\n---\n\n### Configuration\n"
	if got, want := ReleaseNotes(body), "<details open>\n<summary>a</summary>\n\nx\n\n---\n\ny\n\n</details>"; got != want {
		t.Errorf("notes %q, want %q", got, want)
	}
	if got := ReleaseNotes("### Release Notes\n\nlast section"); got != "last section" {
		t.Errorf("notes to the end %q", got)
	}
	if got := ReleaseNotes(loadPR(t, "pr488.json").Body); got != "" {
		t.Errorf("notes of a body without them %q", got)
	}
}
