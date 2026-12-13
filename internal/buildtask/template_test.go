package buildtask

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// The golden image build Task sits with the dispatch goldens: the
// Tasks Hollingsworth's admission tests read.
const (
	testNamespace    = "kelos-agents"
	templateFile     = "../dispatch/testdata/image-build/task-template.json"
	goldenFile       = "../dispatch/testdata/image-build/task.json"
	templateDeadline = 14400 * time.Second
)

func loadTestTemplate(t *testing.T) *Template {
	t.Helper()
	tmpl, err := LoadTemplate(templateFile, testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

func sampleBuild() store.ImageBuild {
	return store.ImageBuild{ID: "push-0123456789ab", Image: "puckdb", Environment: "production",
		Kind: store.BuildBranchHead, Ref: "main", Branch: "main",
		SHA: "0123456789abcdef0123456789abcdef01234567", Attempt: 1}
}

func TestLoadTemplateReadsTheDeadline(t *testing.T) {
	if got := loadTestTemplate(t).Deadline; got != templateDeadline {
		t.Fatalf("Deadline = %v, want %v", got, templateDeadline)
	}
}

func TestLoadTemplateMissingFile(t *testing.T) {
	_, err := LoadTemplate(filepath.Join(t.TempDir(), "none.json"), testNamespace)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want os.ErrNotExist", err)
	}
}

func TestRenderMatchesTheGoldenTask(t *testing.T) {
	obj, name, err := loadTestTemplate(t).Render(sampleBuild())
	if err != nil {
		t.Fatal(err)
	}
	if want := "img-puckdb-push-0123456789ab-26fb7bb1"; name != want {
		t.Fatalf("name = %q, want %q", name, want)
	}
	got, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile(goldenFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(goldenFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("rendered Task differs from %s (go test -update rewrites it):\n%s", goldenFile, got)
	}
}

func labelsOf(t *testing.T, obj map[string]any, path ...string) map[string]any {
	t.Helper()
	labels, ok := object(obj, path...)
	if !ok {
		t.Fatalf("no %v in %v", path, obj)
	}
	return labels
}

func TestRenderKeepsTheTemplateLabels(t *testing.T) {
	obj, _, err := loadTestTemplate(t).Render(sampleBuild())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"kelos.spe.quebec/profile":     "image-build-runner",
		"kelos.spe.quebec/mode":        "model-free",
		"image-build.spe.quebec/image": "puckdb",
		LabelBuild:                     "push-0123456789ab",
		LabelAttempt:                   "1",
	}
	if got := labelsOf(t, obj, "metadata", "labels"); !maps.Equal(got, want) {
		t.Fatalf("labels = %v, want %v", got, want)
	}
	if pod := labelsOf(t, obj, "spec", "worker", "podOverrides", "labels"); pod["image-build.spe.quebec/runner"] != "true" {
		t.Errorf("pod labels = %v, want the runner label kept", pod)
	}
}

// TestRenderOfALaterAttempt: the attempt reaches the prompt, the
// attempt label and the name's hash.
func TestRenderOfALaterAttempt(t *testing.T) {
	b := sampleBuild()
	b.Attempt = 2
	obj, name, err := loadTestTemplate(t).Render(b)
	if err != nil {
		t.Fatal(err)
	}
	if name != "img-puckdb-push-0123456789ab-dc77a84d" {
		t.Fatalf("name = %q", name)
	}
	if got := labelsOf(t, obj, "metadata", "labels")[LabelAttempt]; got != "2" {
		t.Fatalf("attempt label = %v, want 2", got)
	}
	if p := prompt(t, obj); !strings.Contains(p, "\nattempt: 2\n") {
		t.Fatalf("prompt = %q, want attempt 2", p)
	}
}

func TestRenderUsesTheRefWithoutASHA(t *testing.T) {
	b := sampleBuild()
	b.Kind, b.SHA, b.Ref = store.BuildManual, "", "fedcba9876543210fedcba9876543210fedcba98"
	obj, _, err := loadTestTemplate(t).Render(b)
	if err != nil {
		t.Fatal(err)
	}
	if p := prompt(t, obj); !strings.Contains(p, "\nref: "+b.Ref+"\n") {
		t.Fatalf("prompt = %q, want ref %s", p, b.Ref)
	}
}

// TestRenderEscapesTheFieldsForJSON feeds the free-text fields a JSON
// injection; the request id and image must make a DNS label (TaskName).
func TestRenderEscapesTheFieldsForJSON(t *testing.T) {
	const injection = `", "injected": "x` + "\n"
	b := sampleBuild()
	b.SHA, b.Ref, b.Environment = "", "main"+injection, "production"+injection
	obj, _, err := loadTestTemplate(t).Render(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := obj["spec"].(map[string]any)["injected"]; ok {
		t.Fatal("a field injected a spec field")
	}
	p := prompt(t, obj)
	for field, v := range map[string]string{"ref": b.Ref, "environment": b.Environment} {
		if !strings.Contains(p, "\n"+field+": "+v+"\n") {
			t.Errorf("prompt = %q, want the %s verbatim", p, field)
		}
	}
}

// TestRenderWithoutMetadata: a template with no metadata gets one with
// the name, the namespace and Gordon's labels.
func TestRenderWithoutMetadata(t *testing.T) {
	tmpl, err := ParseTemplate([]byte(`{"apiVersion": "kelos.dev/v1alpha2", "kind": "Task", `+validWorker+`}`), testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	obj, name, err := tmpl.Render(sampleBuild())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(obj["metadata"])
	want := `{"labels":{"gordon.spe.quebec/image-build":"push-0123456789ab","gordon.spe.quebec/image-build-attempt":"1"},` +
		`"name":"` + name + `","namespace":"kelos-agents"}`
	if string(got) != want {
		t.Fatalf("metadata = %s, want %s", got, want)
	}
}

func prompt(t *testing.T, obj map[string]any) string {
	t.Helper()
	p, ok := obj["spec"].(map[string]any)["prompt"].(string)
	if !ok {
		t.Fatalf("no spec.prompt in %v", obj)
	}
	return p
}

const validWorker = `"spec": {"worker": {"type": "opencode", "podOverrides": {"activeDeadlineSeconds": 600}}}`

func TestParseTemplateAcceptsTheFiveFields(t *testing.T) {
	src := `{"apiVersion": "kelos.dev/v1alpha2", "kind": "Task", "metadata": {"namespace": "kelos-agents"},
	"spec": {"prompt": "{{.Request}} {{.Image}} {{.Environment}} {{.Ref}} {{.Attempt}}",
	"worker": {"type": "opencode", "podOverrides": {"activeDeadlineSeconds": 600}}}}`
	tmpl, err := ParseTemplate([]byte(src), testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	if tmpl.Deadline != 600*time.Second {
		t.Fatalf("Deadline = %v, want 10m", tmpl.Deadline)
	}
}

func TestParseTemplateAcceptsTheLargestDeadline(t *testing.T) {
	src := fmt.Sprintf(`{"apiVersion": "kelos.dev/v1alpha2", "kind": "Task", "spec": {"worker": {"podOverrides": {"activeDeadlineSeconds": %d}}}}`,
		int64(maxDeadlineSeconds))
	tmpl, err := ParseTemplate([]byte(src), testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	if limit := tmpl.Deadline + TaskGrace; limit <= 0 {
		t.Fatalf("Deadline + TaskGrace = %v, want no overflow", limit)
	}
}

func TestParseTemplateRefuses(t *testing.T) {
	const task = `"apiVersion": "kelos.dev/v1alpha2", "kind": "Task", `
	cases := map[string]struct{ src, want string }{
		"syntax":        {`{{.Request`, "unclosed action"},
		"unknown field": {`{` + task + `"x": "{{.Branch}}", ` + validWorker + `}`, "can't evaluate field Branch"},
		"not JSON":      {`{"apiVersion": `, "the rendered Task is not a JSON object"},
		"null":          {`null`, "the rendered Task is not a JSON object"},
		"not a Task":    {`{"apiVersion": "v1", "kind": "Pod", ` + validWorker + `}`, "it renders a v1 Pod, not a kelos.dev/v1alpha2 Task"},
		"old version":   {`{"apiVersion": "kelos.dev/v1alpha1", "kind": "Task", ` + validWorker + `}`, "not a kelos.dev/v1alpha2 Task"},
		"metadata":      {`{` + task + `"metadata": "x", ` + validWorker + `}`, "its metadata is not an object"},
		"labels":        {`{` + task + `"metadata": {"labels": []}, ` + validWorker + `}`, "its metadata.labels is not an object"},
		"named":         {`{` + task + `"metadata": {"name": "x"}, ` + validWorker + `}`, "it sets metadata.name or generateName"},
		"generateName":  {`{` + task + `"metadata": {"generateName": "x-"}, ` + validWorker + `}`, "it sets metadata.name or generateName"},
		"namespace":     {`{` + task + `"metadata": {"namespace": "other"}, ` + validWorker + `}`, `its namespace "other" is not "kelos-agents"`},
		"build label":   {`{` + task + `"metadata": {"labels": {"gordon.spe.quebec/image-build": "x"}}, ` + validWorker + `}`, "it sets label gordon.spe.quebec/image-build, which Gordon owns"},
		"gordon label":  {`{` + task + `"metadata": {"labels": {"gordon.spe.quebec/managed": "true"}}, ` + validWorker + `}`, "it sets label gordon.spe.quebec/managed, which Gordon owns"},
		"no worker":     {`{` + task + `"spec": {}}`, "it has no spec.worker object"},
		"no deadline":   {`{` + task + `"spec": {"worker": {"type": "opencode"}}}`, "activeDeadlineSeconds is not a positive integer"},
		"zero deadline": {`{` + task + `"spec": {"worker": {"podOverrides": {"activeDeadlineSeconds": 0}}}}`, "activeDeadlineSeconds is not a positive integer"},
		"negative":      {`{` + task + `"spec": {"worker": {"podOverrides": {"activeDeadlineSeconds": -5}}}}`, "activeDeadlineSeconds is not a positive integer"},
		"fractional":    {`{` + task + `"spec": {"worker": {"podOverrides": {"activeDeadlineSeconds": 1.5}}}}`, "activeDeadlineSeconds is not a positive integer"},
		"string":        {`{` + task + `"spec": {"worker": {"podOverrides": {"activeDeadlineSeconds": "600"}}}}`, "activeDeadlineSeconds is not a positive integer"},
		"one above max": {`{` + task + `"spec": {"worker": {"podOverrides": {"activeDeadlineSeconds": 9223371437}}}}`, "spec.worker.podOverrides.activeDeadlineSeconds 9223371437 is above 9223371436"},
		"overflowing":   {`{` + task + `"spec": {"worker": {"podOverrides": {"activeDeadlineSeconds": 10000000000}}}}`, "spec.worker.podOverrides.activeDeadlineSeconds 10000000000 is above 9223371436"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseTemplate([]byte(c.src), testNamespace)
			if !errors.Is(err, ErrTemplate) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want ErrTemplate with %q", err, c.want)
			}
		})
	}
}

func TestRenderRefusesANonDNSLabel(t *testing.T) {
	b := sampleBuild()
	b.Image = "a.b"
	_, _, err := loadTestTemplate(t).Render(b)
	if err == nil || err.Error() != `task name "img-a.b-push-0123456789ab-7a794ed9" is not a DNS label` {
		t.Fatalf("err = %v", err)
	}
}
