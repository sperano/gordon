package quickadd_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/quickadd"
)

func catalog() quickadd.Catalog {
	return quickadd.Catalog{
		Projects: []quickadd.Project{
			{Name: "gordon", Agent: "claude-fable", AskLane: true},
			{Name: "courge", Agent: "codex"},
		},
		Agents: map[string][]string{"claude-fable": {"low", "medium", "high", "max"}, "codex": {"low", "high"},
			"opencode": nil},
		Cores: []string{"cores:2", "cores:8"}, Memory: []string{"memory:4", "memory:16"},
		AutoMerge: true,
	}
}

func chip(kind quickadd.Kind, start, end int, text, value string) quickadd.Chip {
	return quickadd.Chip{Kind: kind, Start: start, End: end, Text: text, Value: value}
}

func bad(kind quickadd.Kind, start, end int, text, msg string) quickadd.Chip {
	return quickadd.Chip{Kind: kind, Start: start, End: end, Text: text, Error: msg}
}

func TestParseSetsEveryField(t *testing.T) {
	t.Parallel()
	line := "Add retry +courge @codex *do *local *manual !high #12 #parent:7 #blocked-by:9 to the worker"
	got := quickadd.Parse(line, "gordon", catalog())
	want := quickadd.Result{
		Title: "Add retry to the worker", Project: "courge", Agent: "codex", Mode: "do", Effort: "high",
		Local: true, ManualSteps: true,
		Relations: []quickadd.Relation{{Kind: "related", Task: 12, Chip: 6}, {Kind: "parent", Task: 7, Chip: 7},
			{Kind: "blocked", Task: 9, Chip: 8}},
		Chips: []quickadd.Chip{
			chip(quickadd.KindProject, 10, 17, "+courge", "courge"),
			chip(quickadd.KindAgent, 18, 24, "@codex", "codex"),
			chip(quickadd.KindMode, 25, 28, "*do", "do"),
			chip(quickadd.KindFlag, 29, 35, "*local", "local"),
			chip(quickadd.KindFlag, 36, 43, "*manual", "manual-steps"),
			chip(quickadd.KindEffort, 44, 49, "!high", "high"),
			chip(quickadd.KindRelation, 50, 53, "#12", "related:12"),
			chip(quickadd.KindRelation, 54, 63, "#parent:7", "parent:7"),
			chip(quickadd.KindRelation, 64, 77, "#blocked-by:9", "blocked:9"),
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse(%q)\n got %+v\nwant %+v", line, got, want)
	}
	if !got.OK() {
		t.Fatal("OK() = false for a line without error")
	}
}

// TestParsePlanAndDiscussAreUnknown: the removed plan mode and its
// former name discuss are no mode or flag, and Modes names neither.
func TestParsePlanAndDiscussAreUnknown(t *testing.T) {
	t.Parallel()
	if !reflect.DeepEqual(quickadd.Modes, []string{quickadd.ModeAsk, quickadd.ModeDo}) {
		t.Fatalf("Modes = %v, want [ask do]", quickadd.Modes)
	}
	for _, token := range []string{"*plan", "*discuss"} {
		got := quickadd.Parse("Sketch it "+token, "gordon", catalog())
		want := []quickadd.Chip{bad(quickadd.KindMode, 10, 10+len(token), token, `no mode or flag "`+token[1:]+`"`)}
		if got.OK() || got.Mode != "" || got.Title != "Sketch it" || !reflect.DeepEqual(got.Chips, want) {
			t.Errorf("Parse(%s): ok %v, mode %q, title %q, chips %+v; want a flagged chip %+v", token, got.OK(), got.Mode,
				got.Title, got.Chips, want)
		}
	}
}

func TestParseTitles(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"  plain   title  ":                   "plain title",
		`mail \@bob about \*args and \#1`:     "mail @bob about *args and #1",
		`\+1 for \!important`:                 "+1 for !important",
		`say "@home" and "*do" twice`:         "say @home and *do twice",
		`keep "these quotes" as typed`:        `keep "these quotes" as typed`,
		`nothing in "a quote @codex *do" is`:  `nothing in "a quote @codex *do" is`,
		`an open "@quote stays text`:          `an open "@quote stays text`,
		"a * b, C++, me@example.com, wow! #":  "a * b, C++, me@example.com, wow! #",
		"sigils alone @ * ! + # and ** !! @@": "sigils alone @ * ! + # and ** !! @@",
		`a \ backslash and \\@x and \n`:       `a \ backslash and \\@x and \n`,
		"tabs\tand other blanks":              "tabs and other blanks",
		`an "" empty quote`:                   `an "" empty quote`,
		`mid"quote @x`:                        `mid"quote`,
		"keep \"a  \t b\" one":                `keep "a b" one`,
		"say \"@x \t\t y\"":                   "say @x y",
		`ordinary \mem:leak and \cores:dump`:  "ordinary mem:leak and cores:dump",
		"T cores:":                            "T cores:",
		"T cores:-8":                          "T cores:-8",
	}
	for line, title := range cases {
		got := quickadd.Parse(line, "gordon", catalog())
		if got.Title != title {
			t.Errorf("Parse(%q).Title = %q, want %q", line, got.Title, title)
		}
		if line != `mid"quote @x` && len(got.Chips) != 0 {
			t.Errorf("Parse(%q) has chips %+v, want none", line, got.Chips)
		}
	}
}

func TestParseFlagsUnknownValues(t *testing.T) {
	t.Parallel()
	cases := map[string]quickadd.Chip{
		"t *dooo":      bad(quickadd.KindMode, 2, 7, "*dooo", `no mode or flag "dooo"`),
		"t @nobody":    bad(quickadd.KindAgent, 2, 9, "@nobody", `no agent "nobody"`),
		"t +nowhere":   bad(quickadd.KindProject, 2, 10, "+nowhere", `no project "nowhere"`),
		"t cores:huge": bad(quickadd.KindCores, 2, 12, "cores:huge", `no cores choice "huge"`),
		"t mem:tiny":   bad(quickadd.KindMemory, 2, 10, "mem:tiny", `no memory choice "tiny"`),
		"t cores:cores:2 cores:cores:8": bad(quickadd.KindCores, 16, 29, "cores:cores:8",
			"the cores choice is already cores:2"),
		"t !extreme":        bad(quickadd.KindEffort, 2, 10, "!extreme", "agent claude-fable takes low, medium, high, max"),
		"t @codex !max":     bad(quickadd.KindEffort, 9, 13, "!max", "agent codex takes low, high"),
		"t !max +courge":    bad(quickadd.KindEffort, 2, 6, "!max", "agent codex takes low, high"),
		"t @opencode !lo":   bad(quickadd.KindEffort, 12, 15, "!lo", "agent opencode takes no effort"),
		"t *ops":            bad(quickadd.KindMode, 2, 6, "*ops", "mode ops needs an ops target: pick ops and its target in the form"),
		"t *ask +courge":    bad(quickadd.KindMode, 2, 6, "*ask", "project courge has no chat lane"),
		"t #ingest":         bad(quickadd.KindRelation, 2, 9, "#ingest", "pick a task: #<id>, #parent:<id>, #blocked:<id> or #related:<id>"),
		"t #child:4":        bad(quickadd.KindRelation, 2, 10, "#child:4", "pick a task: #<id>, #parent:<id>, #blocked:<id> or #related:<id>"),
		"t #0":              bad(quickadd.KindRelation, 2, 4, "#0", "pick a task: #<id>, #parent:<id>, #blocked:<id> or #related:<id>"),
		"t *do *ask":        bad(quickadd.KindMode, 6, 10, "*ask", "the mode is already do"),
		"t *chat +courge":   bad(quickadd.KindMode, 2, 7, "*chat", "project courge has no chat lane"),
		"t *ask *do":        bad(quickadd.KindMode, 7, 10, "*do", "the mode is already chat"),
		"t *chat *ask":      bad(quickadd.KindMode, 8, 12, "*ask", "the mode is already chat"),
		"t @codex @codex":   bad(quickadd.KindAgent, 9, 15, "@codex", "the agent is already codex"),
		"t !low !high":      bad(quickadd.KindEffort, 7, 12, "!high", "the effort is already low"),
		"t #4 #parent:4":    bad(quickadd.KindRelation, 5, 14, "#parent:4", "task #4 is already related"),
		"t +gordon +courge": bad(quickadd.KindProject, 10, 17, "+courge", "the project is already gordon"),
	}
	for line, want := range cases {
		got := quickadd.Parse(line, "gordon", catalog())
		if got.OK() {
			t.Errorf("Parse(%q).OK() = true, want a flagged chip", line)
		}
		if got.Title != "t" {
			t.Errorf("Parse(%q).Title = %q: a flagged token is never title text", line, got.Title)
		}
		var flagged []quickadd.Chip
		for _, c := range got.Chips {
			if c.Error != "" {
				flagged = append(flagged, c)
			}
		}
		if !reflect.DeepEqual(flagged, []quickadd.Chip{want}) {
			t.Errorf("Parse(%q) flagged %+v, want %+v", line, flagged, want)
		}
	}
}

func TestParseResourceChoices(t *testing.T) {
	t.Parallel()
	got := quickadd.Parse("Build it cores:CORES:8 mem:memory:16", "gordon", catalog())
	want := []quickadd.Chip{
		chip(quickadd.KindCores, 9, 22, "cores:CORES:8", "cores:8"),
		chip(quickadd.KindMemory, 23, 36, "mem:memory:16", "memory:16"),
	}
	if !got.OK() || got.Title != "Build it" || got.Cores != "cores:8" || got.Memory != "memory:16" ||
		!reflect.DeepEqual(got.Chips, want) {
		t.Fatalf("Parse = %+v, want both resource choices and chips %+v", got, want)
	}
}

func TestParseAutoMerge(t *testing.T) {
	t.Parallel()
	for line, text := range map[string]string{"t *auto-merge": "*auto-merge", "t *AutoMerge": "*AutoMerge"} {
		got := quickadd.Parse(line, "gordon", catalog())
		want := []quickadd.Chip{chip(quickadd.KindFlag, 2, 2+len(text), text, quickadd.FlagAutoMerge)}
		if !got.OK() || !reflect.DeepEqual(got.AutoMerge, new(true)) || got.Title != "t" || !reflect.DeepEqual(got.Chips, want) {
			t.Errorf("Parse(%q) = %+v, want auto-merge set by chip %+v", line, got, want)
		}
	}
}

// TestParseAutoMergeUnsetByDefault: a line without an auto-merge token
// leaves it to the project's setting.
func TestParseAutoMergeUnsetByDefault(t *testing.T) {
	t.Parallel()
	got := quickadd.Parse("t", "gordon", catalog())
	if !got.OK() || got.AutoMerge != nil || len(got.Chips) != 0 {
		t.Fatalf("Parse = %+v, want auto-merge unset with no chip", got)
	}
}

func TestParseNoAutoMerge(t *testing.T) {
	t.Parallel()
	for line, text := range map[string]string{"t *no-auto-merge": "*no-auto-merge", "t *NoAutoMerge": "*NoAutoMerge"} {
		got := quickadd.Parse(line, "gordon", catalog())
		want := []quickadd.Chip{chip(quickadd.KindFlag, 2, 2+len(text), text, quickadd.FlagNoAutoMerge)}
		if !got.OK() || !reflect.DeepEqual(got.AutoMerge, new(false)) || got.Title != "t" || !reflect.DeepEqual(got.Chips, want) {
			t.Errorf("Parse(%q) = %+v, want auto-merge off by chip %+v", line, got, want)
		}
	}
}

// TestParseNoAutoMergeNotConfigured: turning off what is not configured
// is a valid flag that leaves auto-merge off.
func TestParseNoAutoMergeNotConfigured(t *testing.T) {
	t.Parallel()
	cat := catalog()
	cat.AutoMerge = false
	got := quickadd.Parse("t *no-auto-merge", "gordon", cat)
	want := []quickadd.Chip{chip(quickadd.KindFlag, 2, 16, "*no-auto-merge", quickadd.FlagNoAutoMerge)}
	if !got.OK() || !reflect.DeepEqual(got.AutoMerge, new(false)) || !reflect.DeepEqual(got.Chips, want) {
		t.Fatalf("Parse = %+v, want chips %+v and auto-merge off", got, want)
	}
}

func TestParseAutoMergeTwice(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		line string
		on   bool
		want []quickadd.Chip
	}{
		{"t *no-auto-merge *auto-merge", false, []quickadd.Chip{
			chip(quickadd.KindFlag, 2, 16, "*no-auto-merge", quickadd.FlagNoAutoMerge),
			bad(quickadd.KindFlag, 17, 28, "*auto-merge", "auto-merge is already set by *no-auto-merge")}},
		{"t *auto-merge *noautomerge", true, []quickadd.Chip{
			chip(quickadd.KindFlag, 2, 13, "*auto-merge", quickadd.FlagAutoMerge),
			bad(quickadd.KindFlag, 14, 26, "*noautomerge", "auto-merge is already set by *auto-merge")}},
	} {
		got := quickadd.Parse(tc.line, "gordon", catalog())
		if got.OK() || !reflect.DeepEqual(got.AutoMerge, &tc.on) || !reflect.DeepEqual(got.Chips, tc.want) {
			t.Errorf("Parse(%q) = %+v, want auto-merge %v and chips %+v", tc.line, got, tc.on, tc.want)
		}
	}
}

func TestParseAutoMergeNotConfigured(t *testing.T) {
	t.Parallel()
	cat := catalog()
	cat.AutoMerge = false
	got := quickadd.Parse("t *auto-merge", "gordon", cat)
	want := []quickadd.Chip{bad(quickadd.KindFlag, 2, 13, "*auto-merge", "auto-merge is not configured")}
	if got.OK() || got.AutoMerge != nil || got.Title != "t" || !reflect.DeepEqual(got.Chips, want) {
		t.Fatalf("Parse = %+v, want chips %+v and auto-merge unset", got, want)
	}
}

func TestParseFlaggedTokenSetsNothing(t *testing.T) {
	t.Parallel()
	got := quickadd.Parse("t !extreme *ask +courge #x cores:none mem:none", "", catalog())
	if got.Effort != "" || got.Mode != "" || got.Cores != "" || got.Memory != "" || len(got.Relations) != 0 {
		t.Fatalf("flagged tokens set fields: %+v", got)
	}
}

func TestParseIsCaseInsensitive(t *testing.T) {
	t.Parallel()
	got := quickadd.Parse("t +GORDON @Claude-Fable *ASK !High #Parent:3", "", catalog())
	if !got.OK() || got.Project != "gordon" || got.Agent != "claude-fable" || got.Mode != "ask" || got.Effort != "high" ||
		!reflect.DeepEqual(got.Relations, []quickadd.Relation{{Kind: "parent", Task: 3, Chip: 4}}) {
		t.Fatalf("Parse = %+v", got)
	}
}

func TestParseProblems(t *testing.T) {
	t.Parallel()
	cases := []struct {
		line, project string
		want          []string
	}{
		{"a title", "", []string{"name a project: +project"}},
		{"a title", "retired", []string{"name a project: +project"}},
		{"a title +nowhere", "", nil}, // the chip says it
		{"@codex *do", "gordon", []string{"the title is empty"}},
		{"", "", []string{"name a project: +project", "the title is empty"}},
		{strings.Repeat("é", 126), "gordon", []string{"the title is over 250 bytes"}},
		{strings.Repeat("x", quickadd.MaxLineBytes+1), "gordon",
			[]string{"the line must be valid text of at most 2048 bytes"}},
		{"bad \xff text", "gordon", []string{"the line must be valid text of at most 2048 bytes"}},
	}
	for _, c := range cases {
		got := quickadd.Parse(c.line, c.project, catalog())
		if !reflect.DeepEqual(got.Problems, c.want) {
			t.Errorf("Parse(%.20q, %q).Problems = %q, want %q", c.line, c.project, got.Problems, c.want)
		}
		if got.OK() {
			t.Errorf("Parse(%.20q, %q).OK() = true", c.line, c.project)
		}
	}
}

func TestParseCountsUTF16Units(t *testing.T) {
	t.Parallel()
	// "é" is one unit, "😀" two: the chip's bounds index a JavaScript string.
	got := quickadd.Parse("é😀 @codex 😀", "gordon", catalog())
	want := []quickadd.Chip{chip(quickadd.KindAgent, 4, 10, "@codex", "codex")}
	if !reflect.DeepEqual(got.Chips, want) || got.Title != "é😀 😀" {
		t.Fatalf("Parse = %+v, want chips %+v", got, want)
	}
}

func TestParseEffortWithoutAnAgentTakesAnyAgents(t *testing.T) {
	t.Parallel()
	got := quickadd.Parse("t !max", "", catalog())
	if got.Effort != "max" || got.Chips[0].Error != "" {
		t.Fatalf("Parse = %+v, want effort max unflagged", got)
	}
	got = quickadd.Parse("t !never", "", catalog())
	if got.Chips[0].Error != `no effort "never"` {
		t.Fatalf("Parse = %+v", got)
	}
}

func TestRelationValue(t *testing.T) {
	t.Parallel()
	if got := quickadd.RelationValue(quickadd.RelationBlockedBy, 42); got != "blocked:42" {
		t.Fatalf("RelationValue = %q", got)
	}
}

func TestParseChatTokenSetsTheAskMode(t *testing.T) {
	t.Parallel()
	got := quickadd.Parse("t *Chat", "gordon", catalog())
	want := []quickadd.Chip{{Kind: quickadd.KindMode, Start: 2, End: 7, Text: "*Chat", Value: "ask"}}
	if !got.OK() || got.Mode != quickadd.ModeAsk || got.Title != "t" || !reflect.DeepEqual(got.Chips, want) {
		t.Fatalf("Parse = %+v, want mode ask and chips %+v", got, want)
	}
}
