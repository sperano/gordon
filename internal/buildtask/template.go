package buildtask

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"text/template"
	"time"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
)

// TaskGrace is how long past the template's activeDeadlineSeconds a Task
// may still run (the pod's own deadline, then Kelos reporting it) before
// its build fails with ReasonDeadline and the Task is deleted.
const TaskGrace = 10 * time.Minute

// maxDeadlineSeconds is the largest activeDeadlineSeconds accepted: the
// Deadline plus TaskGrace must still fit a time.Duration.
const maxDeadlineSeconds = float64((math.MaxInt64 - TaskGrace) / time.Second)

// ErrTemplate refuses a Task template.
var ErrTemplate = errors.New("invalid image build task template")

// Fields are what a template may use: {{.Request}}, {{.Image}},
// {{.Environment}}, {{.Ref}} and {{.Attempt}}. The strings are escaped
// for a JSON string, so a template places them between quotes.
type Fields struct {
	Request     string
	Image       string
	Environment string
	Ref         string
	Attempt     int
}

// SampleFields render the template once at load.
var SampleFields = Fields{Request: "sample-request", Image: "sample", Environment: "production",
	Ref: "0123456789abcdef0123456789abcdef01234567", Attempt: 1}

// Template is a loaded Task template.
type Template struct {
	tmpl      *template.Template
	namespace string
	// Deadline is the pod's activeDeadlineSeconds, as rendered.
	Deadline time.Duration
}

// LoadTemplate reads the template at path
// (GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE) for the Tasks of namespace.
func LoadTemplate(path, namespace string) (*Template, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseTemplate(data, namespace)
}

// ParseTemplate parses a Task template and checks a sample render: a
// JSON kelos.dev/v1alpha2 Task with a spec.worker object and a positive
// whole spec.worker.podOverrides.activeDeadlineSeconds, no name or
// generateName, no namespace other than namespace and no gordon.spe.quebec/
// label (Gordon sets them).
func ParseTemplate(data []byte, namespace string) (*Template, error) {
	tmpl, err := template.New("task").Option("missingkey=error").Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTemplate, err)
	}
	t := &Template{tmpl: tmpl, namespace: namespace}
	obj, err := t.execute(SampleFields)
	if err != nil {
		return nil, err
	}
	if t.Deadline, err = checkTask(obj, namespace); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTemplate, err)
	}
	return t, nil
}

func (t *Template) execute(f Fields) (map[string]any, error) {
	esc := Fields{Request: jsonEscape(f.Request), Image: jsonEscape(f.Image),
		Environment: jsonEscape(f.Environment), Ref: jsonEscape(f.Ref), Attempt: f.Attempt}
	var buf bytes.Buffer
	if err := t.tmpl.Execute(&buf, esc); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTemplate, err)
	}
	var obj map[string]any
	if err := json.Unmarshal(buf.Bytes(), &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("%w: the rendered Task is not a JSON object", ErrTemplate)
	}
	return obj, nil
}

// jsonEscape returns s as the inside of a JSON string.
func jsonEscape(s string) string {
	b, _ := json.Marshal(s) //nolint:errcheck // a string always marshals
	return string(b[1 : len(b)-1])
}

// object is the JSON object at path in obj, false when any step is no
// object.
func object(obj map[string]any, path ...string) (map[string]any, bool) {
	for _, k := range path {
		next, ok := obj[k].(map[string]any)
		if !ok {
			return nil, false
		}
		obj = next
	}
	return obj, true
}

// metaString is metadata.<key> as a string, "" when unset.
func metaString(obj map[string]any, key string) string {
	meta, _ := object(obj, "metadata")
	s, _ := meta[key].(string) //nolint:errcheck // a missing or non-string field reads ""
	return s
}

func checkTask(obj map[string]any, namespace string) (time.Duration, error) {
	if obj["apiVersion"] != kelos.APIVersion || obj["kind"] != kelos.KindTask {
		return 0, fmt.Errorf("it renders a %v %v, not a %s %s", obj["apiVersion"], obj["kind"], kelos.APIVersion, kelos.KindTask)
	}
	if err := checkObjects(obj); err != nil {
		return 0, err
	}
	if metaString(obj, "name") != "" || metaString(obj, "generateName") != "" {
		return 0, errors.New("it sets metadata.name or generateName, which Gordon chooses")
	}
	if ns := metaString(obj, "namespace"); ns != "" && ns != namespace {
		return 0, fmt.Errorf("its namespace %q is not %q", ns, namespace)
	}
	labels, _ := object(obj, "metadata", "labels")
	for k := range labels {
		if strings.HasPrefix(k, reservedPrefix) {
			return 0, fmt.Errorf("it sets label %s, which Gordon owns", k)
		}
	}
	if _, ok := object(obj, "spec", "worker"); !ok {
		return 0, errors.New("it has no spec.worker object")
	}
	return deadline(obj)
}

// checkObjects refuses a metadata or metadata.labels that is set but no
// JSON object: Render would replace it.
func checkObjects(obj map[string]any) error {
	if v, set := obj["metadata"]; set {
		meta, ok := v.(map[string]any)
		if !ok {
			return errors.New("its metadata is not an object")
		}
		if l, set := meta["labels"]; set {
			if _, ok := l.(map[string]any); !ok {
				return errors.New("its metadata.labels is not an object")
			}
		}
	}
	return nil
}

// deadline reads spec.worker.podOverrides.activeDeadlineSeconds: a
// positive whole number up to maxDeadlineSeconds.
func deadline(obj map[string]any) (time.Duration, error) {
	pod, _ := object(obj, "spec", "worker", "podOverrides")
	n, ok := pod["activeDeadlineSeconds"].(float64)
	if !ok || n <= 0 || n != math.Trunc(n) {
		return 0, errors.New("spec.worker.podOverrides.activeDeadlineSeconds is not a positive integer")
	}
	if n > maxDeadlineSeconds {
		return 0, fmt.Errorf("spec.worker.podOverrides.activeDeadlineSeconds %.0f is above %.0f", n, maxDeadlineSeconds)
	}
	return time.Duration(n) * time.Second, nil
}

// Render returns the Task of b and its name: the template filled with
// b's fields, named by TaskName, in the template's namespace, with
// Gordon's labels added to the template's.
func (t *Template) Render(b store.ImageBuild) (map[string]any, string, error) {
	name, err := TaskName(b)
	if err != nil {
		return nil, "", err
	}
	obj, err := t.execute(Fields{Request: b.ID, Image: b.Image, Environment: b.Environment, Ref: Ref(b),
		Attempt: max(b.Attempt, 1)})
	if err != nil {
		return nil, "", err
	}
	meta, ok := object(obj, "metadata")
	if !ok {
		meta = map[string]any{}
		obj["metadata"] = meta
	}
	meta["name"], meta["namespace"] = name, t.namespace
	labels, _ := object(meta, "labels")
	if labels == nil {
		labels = map[string]any{}
	}
	for k, v := range (Owner{BuildID: b.ID, Attempt: max(b.Attempt, 1)}).Labels() {
		labels[k] = v
	}
	meta["labels"] = labels
	return obj, name, nil
}

// Ref is what the runner builds: the SHA when the build has one (a
// branch head resolved by the queue), else the ref it was asked for.
func Ref(b store.ImageBuild) string {
	if b.SHA != "" {
		return b.SHA
	}
	return b.Ref
}
