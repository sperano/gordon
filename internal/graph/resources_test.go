package graph_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// TestTaskAnswersItsChoices: a task answers its row's cores and memory
// choices by name, null for none.
func TestTaskAnswersItsChoices(t *testing.T) {
	chosen := view(1, store.StatusBacklog, 0)
	chosen.Row.Cores, chosen.Row.Memory = "cores:8", "memory:16"
	coresOnly := view(2, store.StatusBacklog, 0)
	coresOnly.Row.Cores = "cores:4"
	s := &graphtest.Store{Views: []store.TaskView{chosen, coresOnly, view(3, store.StatusBacklog, 0)}}
	wantData(t, run(t, s, `{ a: task(id: 1) { cores memory } b: task(id: 2) { cores memory } c: task(id: 3) { cores memory } }`),
		`{"a":{"cores":"cores:8","memory":"memory:16"},"b":{"cores":"cores:4","memory":null},
			"c":{"cores":null,"memory":null}}`)
}

// TestNewTaskOptionsListTheChoices: every project lists the configured
// cores choices, fewest cores first, and the memory choices, smallest
// first, ties (aliases) by name; a quantity in another unit sorts by its
// size, not its text.
func TestNewTaskOptionsListTheChoices(t *testing.T) {
	r := &graph.Resolver{Store: settingsStore(), Routing: testRouting(), Choices: graph.Choices{
		Cores:  map[string]int{"cores:16": 16, "cores:4": 4, "big": 16, "cores:2": 2},
		Memory: map[string]string{"memory:16": "16Gi", "memory:2048M": "2048Mi", "memory:2": "2Gi", "memory:512": "512Mi"}}}
	choices := `"cores":[{"name":"cores:2","cores":2},{"name":"cores:4","cores":4},{"name":"big","cores":16},
		{"name":"cores:16","cores":16}],
		"memory":[{"name":"memory:512","memory":"512Mi"},{"name":"memory:2","memory":"2Gi"},
		{"name":"memory:2048M","memory":"2048Mi"},{"name":"memory:16","memory":"16Gi"}]`
	wantData(t, runResolver(t, r, `{ newTaskOptions { project cores { name cores } memory { name memory } } }`),
		`{"newTaskOptions":[{"project":"gordon",`+choices+`},{"project":"wiki",`+choices+`}]}`)
}

// TestNewTaskOptionsWithoutChoices: a deployment that gives the web app
// no choices lists none (empty, not null).
func TestNewTaskOptionsWithoutChoices(t *testing.T) {
	wantData(t, run(t, settingsStore(), `{ newTaskOptions { cores { name } memory { name } } }`),
		`{"newTaskOptions":[{"cores":[],"memory":[]},{"cores":[],"memory":[]}]}`)
}

// TestMemoryChoicesNotQuantitiesSortLast: a limit that is no quantity
// (the configuration's validation refuses one) sorts after every
// quantity, two such by their text.
func TestMemoryChoicesNotQuantitiesSortLast(t *testing.T) {
	r := &graph.Resolver{Store: settingsStore(), Routing: testRouting(), Choices: graph.Choices{
		Memory: map[string]string{"x": "lots", "y": "1Gi", "z": "also"}}}
	wantData(t, runResolver(t, r, `{ newTaskOptions { memory { name } } }`),
		`{"newTaskOptions":[{"memory":[{"name":"y"},{"name":"z"},{"name":"x"}]},
			{"memory":[{"name":"y"},{"name":"z"},{"name":"x"}]}]}`)
}

// TestTaskChoices: a task of a configured project lists the choices
// setResources takes, sorted as newTaskOptions sorts them; one of a
// project the configuration does not name lists none.
func TestTaskChoices(t *testing.T) {
	choices := graph.Choices{Cores: map[string]int{"cores:8": 8, "cores:2": 2},
		Memory: map[string]string{"memory:16": "16Gi", "memory:512": "512Mi"}}
	for project, want := range map[string]string{
		"gordon": `{"coreChoices":[{"name":"cores:2","cores":2},{"name":"cores:8","cores":8}],` +
			`"memoryChoices":[{"name":"memory:512","memory":"512Mi"},{"name":"memory:16","memory":"16Gi"}]}`,
		"gone": `{"coreChoices":[],"memoryChoices":[]}`,
	} {
		v := view(1, store.StatusBacklog, 0)
		v.Row.Project = project
		r := &graph.Resolver{Store: &graphtest.Store{Views: []store.TaskView{v}}, Routing: testRouting(), Choices: choices}
		wantData(t, runResolver(t, r, `{ task(id: 1) { coreChoices { name cores } memoryChoices { name memory } } }`),
			`{"task":`+want+`}`)
	}
}

// TestChoicesMarkTheDefaults: the configured default_cores and
// default_memory choices answer default true, every other false, both on
// newTaskOptions and on a task.
func TestChoicesMarkTheDefaults(t *testing.T) {
	r := &graph.Resolver{Store: settingsStore(), Routing: testRouting(), Choices: graph.Choices{
		Cores: map[string]int{"cores:2": 2, "cores:8": 8}, Memory: map[string]string{"memory:4": "4Gi", "memory:16": "16Gi"},
		DefaultCores: "cores:2", DefaultMemory: "memory:16"}}
	wantData(t, runResolver(t, r, `{ newTaskOptions { cores { name default } memory { name default } } }`),
		`{"newTaskOptions":[`+markedDefaults+`,`+markedDefaults+`]}`)
	r.Store = &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0)}}
	wantData(t, runResolver(t, r, `{ task(id: 1) { coreChoices { name default } memoryChoices { name default } } }`),
		strings.NewReplacer(`"cores":`, `"coreChoices":`, `"memory":`, `"memoryChoices":`).Replace(`{"task":`+markedDefaults+`}`))
}

// markedDefaults are TestChoicesMarkTheDefaults' choices, the defaults
// marked.
const markedDefaults = `{"cores":[{"name":"cores:2","default":true},{"name":"cores:8","default":false}],
	"memory":[{"name":"memory:4","default":false},{"name":"memory:16","default":true}]}`

// TestTaskLabelChoices: a task's labelChoices name the configured
// choices its labels select, aliases of one memory limit agreeing (the
// first by name answered); none for labels that select no choice, and
// none with the conflict marked for labels that select different cores
// or memory limits, as dispatch refuses them.
func TestTaskLabelChoices(t *testing.T) {
	choices := graph.Choices{Cores: map[string]int{"cores:2": 2, "cores:8": 8, "eight": 8},
		Memory: map[string]string{"mem:1g": "1Gi", "mem:1024m": "1024Mi", "mem:16": "16Gi"}}
	for name, tc := range map[string]struct {
		labels []string
		want   string
	}{
		"selected":        {[]string{"cores:8", "local", "mem:16"}, `{"cores":"cores:8","memory":"mem:16","coresConflict":false,"memoryConflict":false}`},
		"aliases":         {[]string{"cores:8", "eight", "mem:1024m", "mem:1g"}, `{"cores":"cores:8","memory":"mem:1024m","coresConflict":false,"memoryConflict":false}`},
		"conflicts":       {[]string{"cores:2", "cores:8", "mem:16", "mem:1g"}, `{"cores":null,"memory":null,"coresConflict":true,"memoryConflict":true}`},
		"cores conflict":  {[]string{"cores:2", "cores:8", "mem:16"}, `{"cores":null,"memory":"mem:16","coresConflict":true,"memoryConflict":false}`},
		"memory conflict": {[]string{"cores:8", "mem:16", "mem:1g"}, `{"cores":"cores:8","memory":null,"coresConflict":false,"memoryConflict":true}`},
		"none":            {[]string{"local", "discuss"}, `{"cores":null,"memory":null,"coresConflict":false,"memoryConflict":false}`},
	} {
		t.Run(name, func(t *testing.T) {
			s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0)},
				Labels: map[int64][]string{1: tc.labels}}
			r := &graph.Resolver{Store: s, Routing: testRouting(), Choices: choices}
			wantData(t, runResolver(t, r, `{ task(id: 1) { labelChoices { cores memory coresConflict memoryConflict } } }`),
				`{"task":{"labelChoices":`+tc.want+`}}`)
		})
	}
}

// TestTaskLabelChoicesReadError: a failed label read fails the field.
func TestTaskLabelChoicesReadError(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0)},
		Fail: map[string]error{"TaskLabelTitles": errors.New("boom")}}
	r := &graph.Resolver{Store: s, Routing: testRouting()}
	wantError(t, runResolver(t, r, `{ task(id: 1) { labelChoices { cores } } }`), "boom", `{"task":null}`)
}
