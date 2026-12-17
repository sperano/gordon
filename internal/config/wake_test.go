package config

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/run"
)

// wakeWorker is a worker whose dispatch has the given families' prompts.
func wakeWorker(prompts map[run.Family]string) Worker {
	fams := map[run.Family]dispatch.Family{}
	for fam, prompt := range prompts {
		fams[fam] = dispatch.Family{Prompt: prompt}
	}
	return Worker{Kelos: &Kelos{Dispatch: dispatch.Config{Families: fams}}}
}

func TestCheckWakeAcceptsAQuotedWake(t *testing.T) {
	for _, prompt := range []string{"<subtasks>\n{{.wake}}</subtasks>", "{{ .wake }}", "{{.wake_id}}: {{.wake}}",
		"{{range $.wake}}"} {
		var r reader
		r.checkWake(wakeWorker(map[run.Family]string{run.TaskWake: prompt}))
		if err := r.err(); err != nil {
			t.Errorf("prompt %q: %v, want accepted", prompt, err)
		}
	}
}

func TestCheckWakeRefusesAPromptWithoutTheWake(t *testing.T) {
	for _, prompt := range []string{"wake {{.wake_id}}", "{{.wakeup}}", "{{.wakes}}", "no data"} {
		var r reader
		r.checkWake(wakeWorker(map[run.Family]string{run.TaskWake: prompt}))
		want := "GORDON_DISPATCH_CONFIG_FILE: the task-wake template's prompt must quote {{.wake}}"
		if err := r.err(); err == nil || err.Error() != want {
			t.Errorf("prompt %q: err %v, want %q", prompt, err, want)
		}
	}
}

func TestCheckWakeAcceptsNoTemplate(t *testing.T) {
	var r reader
	r.checkWake(wakeWorker(nil))
	r.checkWake(Worker{})
	if err := r.err(); err != nil {
		t.Fatal(err)
	}
}

func TestMissingWakeTemplates(t *testing.T) {
	if got := wakeWorker(map[run.Family]string{run.TaskWake: "{{.wake}}"}).MissingWakeTemplates(); got != nil {
		t.Errorf("with the template: missing %v, want nil", got)
	}
	got := wakeWorker(map[run.Family]string{}).MissingWakeTemplates()
	if want := []run.Family{run.TaskWake}; !slices.Equal(got, want) {
		t.Errorf("missing %v, want %v", got, want)
	}
	if got := (Worker{}).MissingWakeTemplates(); got != nil {
		t.Errorf("without Kelos: missing %v, want nil", got)
	}
}
