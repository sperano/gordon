package config

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
)

// testImageCatalog is a catalogue of two images.
const testImageCatalog = `{
  "app": {"repository": "sperano/app", "environment": "prod", "branches": ["main"],
    "platforms": ["linux/amd64"], "onPush": {"branches": ["main"]}},
  "tool": {"repository": "sperano/tool", "environment": "lab", "branches": ["main"],
    "platforms": ["linux/arm64"]}
}`

func TestImageBuildsOffByDefault(t *testing.T) {
	c, err := LoadWorker(envOf(workerEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	want := ImageBuilds{TickInterval: DefaultImageBuildTickInterval, Backoff: buildqueue.DefaultBackoff,
		MaxRunning: buildqueue.DefaultMaxRunning, ReconcileInterval: DefaultImageBuildReconcileInterval}
	if c.ImageBuilds != want {
		t.Fatalf("image builds %+v, want %+v", c.ImageBuilds, want)
	}
	if s := c.String(); !strings.Contains(s, "image_builds=false image_build_tick=10s image_build_retry=1m0s..30m0s "+
		"image_build_max_running=3 image_build_reconcile=15m0s image_build_tasks=false testflight_tasks=false ") {
		t.Fatalf("String() = %q", s)
	}
}

func TestImageBuildsLoad(t *testing.T) {
	env := workerEnv(t)
	env[ImageBuildCatalogVar] = file(t, "catalog.json", testImageCatalog)
	env[ImageBuildTickIntervalVar] = "5s"
	env[ImageBuildRetryBaseDelayVar] = "2m"
	env[ImageBuildRetryMaxDelayVar] = "1h"
	env[ImageBuildMaxRunningVar] = "1"
	env[ImageBuildReconcileVar] = "2m"
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	ib := c.ImageBuilds
	if ib.Catalog == nil || !slices.Equal(ib.Catalog.Names(), []string{"app", "tool"}) {
		t.Fatalf("catalogue %v, want app and tool", ib.Catalog)
	}
	if ib.TickInterval != 5*time.Second || ib.Backoff != (buildqueue.Backoff{Base: 2 * time.Minute, Max: time.Hour}) ||
		ib.MaxRunning != 1 || ib.ReconcileInterval != 2*time.Minute {
		t.Fatalf("image builds %+v", ib)
	}
	if s := c.String(); !strings.Contains(s, "image_builds=true image_build_tick=5s image_build_retry=2m0s..1h0m0s "+
		"image_build_max_running=1 image_build_reconcile=2m0s image_build_tasks=false testflight_tasks=false ") {
		t.Fatalf("String() = %q", s)
	}
}

func TestImageBuildsRefusals(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent.json")
	cases := map[string]struct {
		set  map[string]string
		want string
	}{
		"retry window inverted": {map[string]string{ImageBuildRetryBaseDelayVar: "10m", ImageBuildRetryMaxDelayVar: "1m"},
			"GORDON_IMAGE_BUILD_RETRY_MAX_DELAY 1m0s is below GORDON_IMAGE_BUILD_RETRY_BASE_DELAY 10m0s"},
		"zero tick": {map[string]string{ImageBuildTickIntervalVar: "0s"},
			`GORDON_IMAGE_BUILD_TICK_INTERVAL="0s": want a positive duration`},
		"zero reconcile": {map[string]string{ImageBuildReconcileVar: "0s"},
			`GORDON_IMAGE_BUILD_RECONCILE_INTERVAL="0s": want a positive duration`},
		"no running build": {map[string]string{ImageBuildMaxRunningVar: "0"},
			`GORDON_IMAGE_BUILD_MAX_RUNNING="0": want an integer >= 1`},
		"catalogue unreadable": {map[string]string{ImageBuildCatalogVar: missing},
			"GORDON_IMAGE_BUILD_CATALOG_FILE: catalogue: open " + missing},
		"catalogue invalid": {map[string]string{ImageBuildCatalogVar: "CATALOG:{}"},
			"GORDON_IMAGE_BUILD_CATALOG_FILE: catalogue: no images"},
		"template unreadable": {map[string]string{ImageBuildTaskTemplateVar: missing},
			"GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE: open " + missing},
		"template invalid": {map[string]string{ImageBuildTaskTemplateVar: "TEMPLATE:" + `{"apiVersion": "v1", "kind": "Pod"}`},
			"GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE: invalid image build task template: it renders a v1 Pod"},
		"template in another namespace": {map[string]string{ImageBuildTaskTemplateVar: "TEMPLATE:" +
			strings.Replace(testBuildTemplate, `"labels"`, `"namespace": "other", "labels"`, 1)},
			`GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE: invalid image build task template: its namespace "other" is not "kelos-agents"`},
		"testflight template unreadable": {map[string]string{TestFlightTaskTemplateVar: missing},
			"GORDON_TESTFLIGHT_TASK_TEMPLATE_FILE: open " + missing},
		"testflight template invalid": {map[string]string{TestFlightTaskTemplateVar: "TEMPLATE:" + `{"apiVersion": "v1", "kind": "Pod"}`},
			"GORDON_TESTFLIGHT_TASK_TEMPLATE_FILE: invalid image build task template: it renders a v1 Pod"},
		"testflight template not admitted": {map[string]string{TestFlightTaskTemplateVar: "TEMPLATE:" + testBuildTemplate},
			`GORDON_TESTFLIGHT_TASK_TEMPLATE_FILE: image build task template not admitted: label kelos.spe.quebec/profile "image-build-runner" names no routing profile`},
		"template not admitted": {map[string]string{ImageBuildTaskTemplateVar: "TEMPLATE:" + testBuildTemplate},
			`GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE: image build task template not admitted: label kelos.spe.quebec/profile "image-build-runner" names no routing profile`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := workerEnv(t)
			for k, v := range tc.set {
				if body, ok := strings.CutPrefix(v, "CATALOG:"); ok {
					v = file(t, "catalog.json", body)
				}
				if body, ok := strings.CutPrefix(v, "TEMPLATE:"); ok {
					v = file(t, "task.json", body)
				}
				env[k] = v
			}
			if _, err := LoadWorker(envOf(env)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("LoadWorker = %v, want %q", err, tc.want)
			}
		})
	}
}

// testBuildTemplate is a build Task template of the image-build-runner
// profile, mounting the registry Secret.
const testBuildTemplate = `{"apiVersion": "kelos.dev/v1alpha2", "kind": "Task",
  "metadata": {"labels": {"kelos.spe.quebec/profile": "image-build-runner"}},
  "spec": {"prompt": "request: {{.Request}}", "worker": {"type": "opencode", "podOverrides": {
    "serviceAccountName": "image-build-runner", "activeDeadlineSeconds": 3600,
    "volumes": [{"name": "registry", "secret": {"secretName": "registry"}}]}}}}`

// runnerConfigs are dispatch and routing configurations listing the
// image-build-runner profile, granting secret.
func runnerConfigs(t *testing.T, env map[string]string, secret string) {
	env["GORDON_DISPATCH_CONFIG_FILE"] = file(t, "dispatch.json", `{"version":"d-1","namespace":"kelos-agents",`+
		`"profiles":{"image-build-runner":{"secrets":["`+secret+`"]}}}`)
	env["GORDON_ROUTING_CONFIG_FILE"] = fixtureRouting(t, `{"policy":{"pr_readiness":true},`+
		`"profiles":{"image-build-runner":{"service_account":"image-build-runner"}}}`)
}

func TestImageBuildTaskTemplateLoads(t *testing.T) {
	env := workerEnv(t)
	runnerConfigs(t, env, "registry")
	env[ImageBuildTaskTemplateVar] = file(t, "task.json", testBuildTemplate)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if tmpl := c.ImageBuilds.Templates.Image; tmpl == nil || tmpl.Deadline != time.Hour {
		t.Fatalf("template %+v, want one with a 1h deadline", tmpl)
	}
	if tf := c.ImageBuilds.Templates.TestFlight; tf != nil {
		t.Fatalf("testflight template %+v, want none", tf)
	}
	if s := c.String(); !strings.Contains(s, " image_build_tasks=true testflight_tasks=false ") {
		t.Fatalf("String() = %q", s)
	}
}

// testFlightTemplate is a TestFlight upload Task template of the
// image-build-runner profile with its own deadline.
var testFlightTemplate = strings.Replace(testBuildTemplate, `"activeDeadlineSeconds": 3600`,
	`"activeDeadlineSeconds": 2400`, 1)

func TestTestFlightTaskTemplateLoadsAlone(t *testing.T) {
	env := workerEnv(t)
	runnerConfigs(t, env, "registry")
	env[TestFlightTaskTemplateVar] = file(t, "testflight.json", testFlightTemplate)
	c, err := LoadWorker(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if tf := c.ImageBuilds.Templates.TestFlight; tf == nil || tf.Deadline != 40*time.Minute {
		t.Fatalf("testflight template %+v, want one with a 40m deadline", tf)
	}
	if img := c.ImageBuilds.Templates.Image; img != nil {
		t.Fatalf("image template %+v, want none", img)
	}
	if s := c.String(); !strings.Contains(s, " image_build_tasks=false testflight_tasks=true ") {
		t.Fatalf("String() = %q", s)
	}
}

// TestTestFlightTaskTemplateNeedsItsSecretsGranted: admitted like the
// image template, the error naming its own variable.
func TestTestFlightTaskTemplateNeedsItsSecretsGranted(t *testing.T) {
	env := workerEnv(t)
	runnerConfigs(t, env, "other")
	env[TestFlightTaskTemplateVar] = file(t, "testflight.json", testFlightTemplate)
	_, err := LoadWorker(envOf(env))
	want := `GORDON_TESTFLIGHT_TASK_TEMPLATE_FILE: image build task template not admitted: ` +
		`secret-not-granted: profile "image-build-runner" does not grant [registry]`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("LoadWorker = %v, want %q", err, want)
	}
}

// TestImageBuildTaskTemplateNeedsItsSecretsGranted: the dispatch
// configuration's profile must grant every Secret the Task mounts.
func TestImageBuildTaskTemplateNeedsItsSecretsGranted(t *testing.T) {
	env := workerEnv(t)
	runnerConfigs(t, env, "other")
	env[ImageBuildTaskTemplateVar] = file(t, "task.json", testBuildTemplate)
	_, err := LoadWorker(envOf(env))
	want := `GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE: image build task template not admitted: ` +
		`secret-not-granted: profile "image-build-runner" does not grant [registry]`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("LoadWorker = %v, want %q", err, want)
	}
}
