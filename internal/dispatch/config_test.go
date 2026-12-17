package dispatch_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/transcript"
)

func TestValidateRefusals(t *testing.T) {
	family := func(f dispatch.Family) func(*dispatch.Config) {
		return func(c *dispatch.Config) { c.Families[run.TaskImplement] = f }
	}
	cases := map[string]struct {
		edit func(*dispatch.Config)
		want string
	}{
		"other namespace": {func(c *dispatch.Config) { c.Namespace = "default" }, `namespace "default", want "kelos-agents"`},
		"negative transcript cap": {func(c *dispatch.Config) { c.TranscriptMaxBytes = -1 },
			"transcript_max_bytes -1 is negative"},
		"transcript cap below the note": {func(c *dispatch.Config) { c.TranscriptMaxBytes = transcript.MinMaxBytes - 1 },
			fmt.Sprintf("transcript_max_bytes %d is below the minimum %d", transcript.MinMaxBytes-1, transcript.MinMaxBytes)},
		"empty core choice": {func(c *dispatch.Config) { c.CoreChoices = map[string]int{" ": 2} },
			"core_choices contains an empty name"},
		"padded core choice": {func(c *dispatch.Config) { c.CoreChoices = map[string]int{" cores:2 ": 2} },
			`core choice " cores:2 " has leading or trailing whitespace`},
		"zero cores": {func(c *dispatch.Config) { c.CoreChoices = map[string]int{"cores:0": 0} },
			`core choice "cores:0" has 0 cores, want a positive number`},
		"negative cores": {func(c *dispatch.Config) { c.CoreChoices = map[string]int{"cores:-2": -2} },
			`core choice "cores:-2" has -2 cores, want a positive number`},
		"empty arch label": {func(c *dispatch.Config) { c.ArchLabels = map[string]string{" ": "amd64"} },
			"arch_labels contains an empty label"},
		"padded arch label": {func(c *dispatch.Config) { c.ArchLabels = map[string]string{" amd64 ": "amd64"} },
			`arch label " amd64 " has leading or trailing whitespace`},
		"empty arch": {func(c *dispatch.Config) { c.ArchLabels = map[string]string{"amd64": " "} },
			`arch label "amd64" has an empty architecture`},
		"padded arch": {func(c *dispatch.Config) { c.ArchLabels = map[string]string{"amd64": "amd64 "} },
			`arch label "amd64" has architecture "amd64 " with leading or trailing whitespace`},
		"default cores not a choice": {func(c *dispatch.Config) {
			c.CoreChoices, c.DefaultCores = map[string]int{"cores:2": 2}, "cores:4"
		}, `default_cores "cores:4" is not a core_choices choice`},
		"default memory without choices": {func(c *dispatch.Config) { c.DefaultMemory = "memory:8" },
			`default_memory "memory:8" is not a memory_choices choice`},
		"empty memory choice": {func(c *dispatch.Config) { c.MemoryChoices = map[string]string{" ": "8Gi"} },
			"memory_choices contains an empty name"},
		"padded memory choice": {func(c *dispatch.Config) { c.MemoryChoices = map[string]string{" ram:8 ": "8Gi"} },
			`memory choice " ram:8 " has leading or trailing whitespace`},
		"memory not a quantity": {func(c *dispatch.Config) { c.MemoryChoices = map[string]string{"ram:8": "8 GB"} },
			`memory choice "ram:8" has memory "8 GB", want a positive whole number of bytes as a Kubernetes quantity`},
		"empty memory": {func(c *dispatch.Config) { c.MemoryChoices = map[string]string{"ram:8": ""} },
			`memory choice "ram:8" has memory "", want a positive whole number of bytes as a Kubernetes quantity`},
		"zero memory": {func(c *dispatch.Config) { c.MemoryChoices = map[string]string{"ram:0": "0Gi"} },
			`memory choice "ram:0" has memory "0Gi", want a positive whole number of bytes as a Kubernetes quantity`},
		"milli memory": {func(c *dispatch.Config) { c.MemoryChoices = map[string]string{"ram:m": "500m"} },
			`memory choice "ram:m" has memory "500m", want a positive whole number of bytes as a Kubernetes quantity`},
		"fractional byte memory": {func(c *dispatch.Config) { c.MemoryChoices = map[string]string{"ram:half": "1.5"} },
			`memory choice "ram:half" has memory "1.5", want a positive whole number of bytes as a Kubernetes quantity`},
		"negative memory": {func(c *dispatch.Config) { c.MemoryChoices = map[string]string{"ram:-8": "-8Gi"} },
			`memory choice "ram:-8" has memory "-8Gi", want a positive whole number of bytes as a Kubernetes quantity`},
		"family without Task": {func(c *dispatch.Config) { c.Families[run.PROpen] = dispatch.Family{Prompt: "x"} },
			"family \"pr-open\" submits no Task"},
		"unknown family": {func(c *dispatch.Config) { c.Families["wiki-followup"] = dispatch.Family{Prompt: "x"} }, `family "wiki-followup"`},
		"empty prompt":   {family(dispatch.Family{Prompt: " \n"}), "family task-implement: prompt is required"},
		"reserved label": {family(dispatch.Family{Prompt: "x", Labels: map[string]string{dispatch.ModeLabel: "implement"}}), dispatch.ModeLabel + " is set by Gordon"},
		"variant label":  {family(dispatch.Family{Prompt: "x", Labels: map[string]string{dispatch.VariantLabel: "x"}}), dispatch.VariantLabel + " is set by Gordon"},
		// The removed discuss mode's label stays reserved: a template
		// setting it would mark a Task as a mode that no longer exists.
		"removed discuss label": {family(dispatch.Family{Prompt: "x", Labels: map[string]string{dispatch.DiscussLabel: "true"}}),
			dispatch.DiscussLabel + " is set by Gordon"},
		"legacy variant label": {family(dispatch.Family{Prompt: "x", Labels: map[string]string{"vikunja.spe.quebec/variant": "x"}}),
			"vikunja.spe.quebec/variant is set by Gordon"},
		"legacy discuss label": {family(dispatch.Family{Prompt: "x", Labels: map[string]string{"vikunja.spe.quebec/discuss": "true"}}),
			"vikunja.spe.quebec/discuss is set by Gordon"},
		"reserved annotation": {family(dispatch.Family{Prompt: "x", Annotations: map[string]string{dispatch.InboxAnnotation: "1"}}),
			dispatch.InboxAnnotation + " is set by Gordon"},
		"family pod label": {family(dispatch.Family{Prompt: "x", Pod: dispatch.Pod{Labels: map[string]string{"a": "b"}}}),
			"family task-implement: pod labels are granted by profiles only"},
		"workspace pod label": {func(c *dispatch.Config) {
			c.Workspaces = map[string]dispatch.Pod{"gordon": {Labels: map[string]string{"a": "b"}}}
		}, "workspace gordon: pod labels"},
		"variant pod label": {func(c *dispatch.Config) {
			c.Variants["claude-opus"] = dispatch.VariantSpec{Pod: dispatch.Pod{Labels: map[string]string{"a": "b"}}}
		}, "variant claude-opus: pod labels"},
		"profile reserved pod label": {func(c *dispatch.Config) {
			c.Profiles["default"] = dispatch.ProfileSpec{Pod: dispatch.Pod{Labels: map[string]string{dispatch.ManagedLabel: "x"}}}
		}, "profile default: " + dispatch.ManagedLabel},
		"profile pod label template": {func(c *dispatch.Config) {
			c.Profiles["default"] = dispatch.ProfileSpec{Pod: dispatch.Pod{Labels: map[string]string{"net": "{{.project}}"}}}
		}, "profile default: pod label net: templates are not rendered in pod labels"},
		"profile pod label key template": {func(c *dispatch.Config) {
			c.Profiles["default"] = dispatch.ProfileSpec{Pod: dispatch.Pod{Labels: map[string]string{"{{.project}}": "true"}}}
		}, "profile default: pod label {{.project}}: templates are not rendered"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := fixture(t)
			tc.edit(&c)
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestConfigDecodesChoicesUnderEitherName: core_choices and
// memory_choices decode under their names and their former ones,
// core_labels and memory_labels.
func TestConfigDecodesChoicesUnderEitherName(t *testing.T) {
	for name, doc := range map[string]string{
		"new names":    `{"core_choices":{"cores:2":2,"cores:8":8},"memory_choices":{"memory:8":"8Gi"}}`,
		"former names": `{"core_labels":{"cores:2":2,"cores:8":8},"memory_labels":{"memory:8":"8Gi"}}`,
		"mixed":        `{"core_choices":{"cores:2":2,"cores:8":8},"memory_labels":{"memory:8":"8Gi"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			var cfg dispatch.Config
			if err := json.Unmarshal([]byte(doc), &cfg); err != nil {
				t.Fatal(err)
			}
			if got, want := cfg.CoreChoices, map[string]int{"cores:2": 2, "cores:8": 8}; !maps.Equal(got, want) {
				t.Errorf("core choices = %v, want %v", got, want)
			}
			if got, want := cfg.MemoryChoices, map[string]string{"memory:8": "8Gi"}; !maps.Equal(got, want) {
				t.Errorf("memory choices = %v, want %v", got, want)
			}
		})
	}
}

// TestConfigRefusesBothNamesOfAChoiceField: setting a field under its
// name and its former one is refused, an empty map included.
func TestConfigRefusesBothNamesOfAChoiceField(t *testing.T) {
	for doc, want := range map[string]string{
		`{"core_choices":{"cores:2":2},"core_labels":{}}`:                      "dispatch config: core_choices and its former name core_labels are both set",
		`{"memory_choices":{},"memory_labels":{"memory:8":"8Gi"}}`:             "dispatch config: memory_choices and its former name memory_labels are both set",
		`{"core_labels":{"cores:2":2},"memory_choices":{},"memory_labels":{}}`: "dispatch config: memory_choices and its former name memory_labels are both set",
	} {
		var cfg dispatch.Config
		if err := json.Unmarshal([]byte(doc), &cfg); err == nil || err.Error() != want {
			t.Errorf("Unmarshal(%s) = %v, want %q", doc, err, want)
		}
	}
}

// TestConfigDecodeKeepsWhatTheJSONLeavesOut: like a plain decode, a
// field the JSON does not set keeps its value, the choices included.
func TestConfigDecodeKeepsWhatTheJSONLeavesOut(t *testing.T) {
	cfg := dispatch.Config{Version: "d-1", CoreChoices: map[string]int{"cores:2": 2},
		MemoryChoices: map[string]string{"memory:8": "8Gi"}}
	if err := json.Unmarshal([]byte(`{"memory_labels":{"memory:16":"16Gi"}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Version != "d-1" || !maps.Equal(cfg.CoreChoices, map[string]int{"cores:2": 2}) ||
		!maps.Equal(cfg.MemoryChoices, map[string]string{"memory:16": "16Gi"}) {
		t.Fatalf("config = %+v, want version d-1, cores:2 kept and memory:16 decoded", cfg)
	}
}

// TestConfigDecodeRefusesUnknownFields: the custom decode refuses an
// unknown field, as the configuration decoder does.
func TestConfigDecodeRefusesUnknownFields(t *testing.T) {
	var cfg dispatch.Config
	err := json.Unmarshal([]byte(`{"cpu_labels":{}}`), &cfg)
	if want := `json: unknown field "cpu_labels"`; err == nil || err.Error() != want {
		t.Fatalf("Unmarshal = %v, want %q", err, want)
	}
}

func TestProfilePodLabelsAccepted(t *testing.T) {
	c := fixture(t)
	if got := c.Profiles["puckdb"].Pod.Labels["capability.kelos.spe.quebec/puckdb-prod-readonly"]; got != "true" {
		t.Fatalf("fixture puckdb pod labels %v", c.Profiles["puckdb"].Pod.Labels)
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

// TestValidateAcceptsTheMinimumTranscriptCap: a cap equal to the
// truncation note's length is the smallest one accepted.
func TestValidateAcceptsTheMinimumTranscriptCap(t *testing.T) {
	c := fixture(t)
	c.TranscriptMaxBytes = transcript.MinMaxBytes
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestLimitsFor(t *testing.T) {
	l := dispatch.Limits{Default: 4, Variants: map[string]int{"claude-sonnet": 2, "qwen-coder": 0}}
	for variant, want := range map[string]int{"claude-sonnet": 2, "claude-opus": 4, "qwen-coder": 0} {
		if got := l.For(variant); got != want {
			t.Errorf("For(%s) = %d, want %d", variant, got, want)
		}
	}
}

func TestValidateRefusesUnreadableEntries(t *testing.T) {
	family := func(edit func(*dispatch.Family)) func(*dispatch.Config) {
		return func(c *dispatch.Config) {
			f := c.Families[run.TaskImplement]
			edit(&f)
			c.Families[run.TaskImplement] = f
		}
	}
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	cases := map[string]struct {
		edit func(*dispatch.Config)
		want string
	}{
		"no version": {func(c *dispatch.Config) { c.Version = " " }, "dispatch config: version is required"},
		"unknown limit variant": {func(c *dispatch.Config) { c.Limits.Variants = map[string]int{"claude-opsu": 1} },
			`dispatch config: limits: variant "claude-opsu" is not in variants`},
		"prompt template": {family(func(f *dispatch.Family) { f.Prompt = "{{.task" }),
			"family task-implement: prompt: template: prompt:1: unclosed action"},
		"label template": {family(func(f *dispatch.Family) { f.Labels = map[string]string{"a": "{{end}}"} }),
			"family task-implement: label a: template: label a:1: unexpected {{end}}"},
		"annotation template": {family(func(f *dispatch.Family) { f.Annotations = map[string]string{"a": "{{"} }),
			"family task-implement: annotation a: template: annotation a:1: unclosed action"},
		"agent config template": {family(func(f *dispatch.Family) { f.AgentConfigs = []string{"x-{{.y"} }),
			"family task-implement: agent config: template: agent config:1: unclosed action"},
		"pod value template": {family(func(f *dispatch.Family) {
			f.Pod.Env = []json.RawMessage{raw(`{"name":"A","value":"{{.x"}`)}
		}), "family task-implement: pod env[0]: template: pod env[0]:1: unclosed action"},
		"resources not an object": {func(c *dispatch.Config) {
			c.Workspaces = map[string]dispatch.Pod{"gordon": {Resources: raw(`["cpu"]`)}}
		}, "dispatch config: workspace gordon: pod resources: want an object"},
		"affinity null": {func(c *dispatch.Config) {
			c.Variants["claude-opus"] = dispatch.VariantSpec{Pod: dispatch.Pod{Affinity: raw(`null`)}}
		}, "dispatch config: variant claude-opus: pod affinity: want an object"},
		"variants sharing a short name": {func(c *dispatch.Config) {
			c.Variants["gpt-opus"] = dispatch.VariantSpec{}
		}, `dispatch config: variants claude-opus and gpt-opus share the run name part "opus"`},
		"short name taken by a whole variant": {func(c *dispatch.Config) {
			c.Variants["opus"] = dispatch.VariantSpec{}
		}, `dispatch config: variants claude-opus and opus share the run name part "opus"`},
		"unnamed volume": {func(c *dispatch.Config) {
			c.Profiles["default"] = dispatch.ProfileSpec{Pod: dispatch.Pod{Volumes: []json.RawMessage{raw(`{"emptyDir":{}}`)}}}
		}, "dispatch config: profile default: pod volumes[0]: want a name"},
		"init container not an object": {family(func(f *dispatch.Family) {
			f.Pod.LastInitContainers = []json.RawMessage{raw(`"pr-opener"`)}
		}), "family task-implement: pod lastInitContainers[0]: want an object"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := fixture(t)
			tc.edit(&c)
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestValidateReportsTheFirstInvalidEntryByName: with several invalid
// entries the error names the first by key, at every run.
func TestValidateReportsTheFirstInvalidEntryByName(t *testing.T) {
	const runs = 20
	bad := dispatch.Pod{Labels: map[string]string{"a": "b"}}
	for range runs {
		c := fixture(t)
		c.Workspaces = map[string]dispatch.Pod{"zeta": bad, "alpha": bad, "mu": bad}
		c.Variants["zz"], c.Variants["aa"] = dispatch.VariantSpec{Pod: bad}, dispatch.VariantSpec{Pod: bad}
		if err := c.Validate(); err == nil || err.Error() != "dispatch config: workspace alpha: pod labels are granted by profiles only" {
			t.Fatalf("Validate = %v, want workspace alpha's error", err)
		}
	}
}

func TestConfigDecodesArchLabels(t *testing.T) {
	var cfg dispatch.Config
	if err := json.Unmarshal([]byte(`{"arch_labels":{"amd64":"amd64"}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if got := cfg.ArchLabels; len(got) != 1 || got["amd64"] != "amd64" {
		t.Fatalf("arch_labels = %v, want amd64=amd64", got)
	}
}

func TestConfigDecodesAndAcceptsMemoryChoices(t *testing.T) {
	cfg := fixture(t)
	if err := json.Unmarshal([]byte(`{"memory_choices":{"ram:16":"16Gi","ram:16384":"16384Mi","ram:1.5":"1.5Gi"}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if got := cfg.MemoryChoices; len(got) != 3 || got["ram:16"] != "16Gi" || got["ram:16384"] != "16384Mi" || got["ram:1.5"] != "1.5Gi" {
		t.Fatalf("memory_choices = %v, want ram:16=16Gi, ram:16384=16384Mi and ram:1.5=1.5Gi", got)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate = %v, want nil", err)
	}
}

// TestValidateIgnoresTheRemovedCommentsSettings: comments_max_bytes is a
// removed setting a deployment may still carry, whatever its value.
func TestValidateIgnoresTheRemovedCommentsSettings(t *testing.T) {
	c := fixture(t)
	c.Comments, c.CommentsMaxBytes = true, -1
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}
