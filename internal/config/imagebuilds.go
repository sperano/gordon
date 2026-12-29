package config

import (
	"time"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/route"
)

// ImageBuilds is the image build scheduler's configuration (fonderie's
// queue in the worker): off while the catalogue is unset.
type ImageBuilds struct {
	// Catalog is the image catalogue (helm/kelos catalog.json); nil when
	// GORDON_IMAGE_BUILD_CATALOG_FILE is unset: image builds are off.
	Catalog *buildcatalog.Catalog
	// TickInterval paces the scheduler's tick.
	TickInterval time.Duration
	// Backoff is the wait before a failed branch-head build's next
	// attempt.
	Backoff buildqueue.Backoff
	// MaxRunning caps the builds running at once, across every key.
	MaxRunning int
	// ReconcileInterval paces the reconcile ticker's branch head reads.
	ReconcileInterval time.Duration
	// Templates are the build Task templates: Image from
	// GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE, TestFlight from
	// GORDON_TESTFLIGHT_TASK_TEMPLATE_FILE, each nil when its variable
	// is unset: no Task is created for that artifact's builds, which go
	// back to queued once claimed.
	Templates buildtask.Templates
}

// The image build settings, named after fonderie's.
const (
	ImageBuildCatalogVar        = "GORDON_IMAGE_BUILD_CATALOG_FILE"
	ImageBuildTickIntervalVar   = "GORDON_IMAGE_BUILD_TICK_INTERVAL"
	ImageBuildRetryBaseDelayVar = "GORDON_IMAGE_BUILD_RETRY_BASE_DELAY"
	ImageBuildRetryMaxDelayVar  = "GORDON_IMAGE_BUILD_RETRY_MAX_DELAY"
	ImageBuildMaxRunningVar     = "GORDON_IMAGE_BUILD_MAX_RUNNING"
	ImageBuildReconcileVar      = "GORDON_IMAGE_BUILD_RECONCILE_INTERVAL"
	ImageBuildTaskTemplateVar   = "GORDON_IMAGE_BUILD_TASK_TEMPLATE_FILE"
	// TestFlightTaskTemplateVar is the Task template of the catalogue's
	// testflight entries' builds.
	TestFlightTaskTemplateVar = "GORDON_TESTFLIGHT_TASK_TEMPLATE_FILE"
)

// DefaultImageBuildTickInterval is fonderie's FONDERIE_TICK_INTERVAL
// default.
const DefaultImageBuildTickInterval = 10 * time.Second

// DefaultImageBuildReconcileInterval is fonderie's
// FONDERIE_RECONCILE_INTERVAL default.
const DefaultImageBuildReconcileInterval = 15 * time.Minute

func (r *reader) imageBuilds() ImageBuilds {
	c := ImageBuilds{TickInterval: r.duration(ImageBuildTickIntervalVar, DefaultImageBuildTickInterval),
		Backoff: buildqueue.Backoff{
			Base: r.duration(ImageBuildRetryBaseDelayVar, buildqueue.DefaultRetryBaseDelay),
			Max:  r.duration(ImageBuildRetryMaxDelayVar, buildqueue.DefaultRetryMaxDelay)},
		MaxRunning:        r.integer(ImageBuildMaxRunningVar, buildqueue.DefaultMaxRunning, 1),
		ReconcileInterval: r.duration(ImageBuildReconcileVar, DefaultImageBuildReconcileInterval)}
	if c.Backoff.Max < c.Backoff.Base {
		r.fail("%s %s is below %s %s", ImageBuildRetryMaxDelayVar, c.Backoff.Max,
			ImageBuildRetryBaseDelayVar, c.Backoff.Base)
	}
	if path := r.str(ImageBuildCatalogVar, ""); path != "" {
		cat, err := buildcatalog.LoadFile(path)
		if err != nil {
			r.fail("%s: %v", ImageBuildCatalogVar, err)
		}
		c.Catalog = cat
	}
	c.Templates.Image = r.taskTemplate(ImageBuildTaskTemplateVar)
	c.Templates.TestFlight = r.taskTemplate(TestFlightTaskTemplateVar)
	return c
}

// taskTemplate loads the build Task template the variable name points
// at; nil when it is unset.
func (r *reader) taskTemplate(name string) *buildtask.Template {
	path := r.str(name, "")
	if path == "" {
		return nil
	}
	tmpl, err := buildtask.LoadTemplate(path, route.KelosNamespace)
	if err != nil {
		r.fail("%s: %v", name, err)
	}
	return tmpl
}

// checkImageBuildTemplate refuses a build Task template admission would
// refuse (buildtask.Template.Admit) under the dispatch and routing
// configurations.
func (r *reader) checkImageBuildTemplate(c Worker) {
	if c.Kelos == nil {
		return
	}
	for _, t := range []struct {
		name string
		tmpl *buildtask.Template
	}{{ImageBuildTaskTemplateVar, c.ImageBuilds.Templates.Image},
		{TestFlightTaskTemplateVar, c.ImageBuilds.Templates.TestFlight}} {
		if t.tmpl == nil {
			continue
		}
		if err := t.tmpl.Admit(c.Kelos.Dispatch, c.Routing.Profiles); err != nil {
			r.fail("%s: %v", t.name, err)
		}
	}
}
