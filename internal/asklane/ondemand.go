package asklane

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile"
)

// TemplatesConfigMap is the ConfigMap of the Kelos namespace holding the
// on-demand Sessions' templates: one key per Session name, its value
// the JSON object {labels, spec} (Hollingsworth's helm/kelos renders it).
const TemplatesConfigMap = "ask-session-templates"

// OnDemandLabel marks a Session Gordon created on demand.
const OnDemandLabel = profile.ReservedPrefix + "on-demand-session"

// Errors an ask to an on-demand Session is deferred with.
var (
	errCreated = errors.New("session created on demand, not ready yet")
	errClaim   = errors.New("the previous session's workspace claim is still there")
	errGoing   = errors.New("session being deleted")
)

// OnDemand creates the projects' on-demand Sessions (profile.AskSession
// OnDemand) when an ask finds none: from their template in
// TemplatesConfigMap, with its spec as is, its labels and OnDemandLabel,
// and no owner or finalizer (the only create Kelos's admission guard
// admits). Kelos deletes such a Session, and its workspace claim, once
// idle; the next ask creates it again.
type OnDemand struct {
	// Sessions are the on-demand Sessions' names.
	Sessions map[string]bool
	Kelos    OnDemandKelos
}

// OnDemandKelos reads the templates and a workspace claim, and creates
// a Session.
type OnDemandKelos interface {
	ConfigMapData(ctx context.Context, name string) (map[string]string, error)
	ClaimExists(ctx context.Context, name string) (bool, error)
	CreateSession(ctx context.Context, obj map[string]any) (kelos.Session, error)
}

// sessionTemplate is one Session's template in TemplatesConfigMap.
type sessionTemplate struct {
	Labels map[string]string `json:"labels"`
	Spec   map[string]any    `json:"spec"`
}

// onDemand reports an ask to an on-demand Session.
func (e *Executor) onDemand(q ask) bool {
	return !q.global && e.OnDemand != nil && e.OnDemand.Sessions[q.session]
}

// going holds an ask to Session s while it is deleted (Kelos deleting
// an idle on-demand one, say): its pod is going, and a turn posted there
// would be lost.
func (e *Executor) going(name string, s kelos.Session) error {
	if s.Metadata.DeletionTimestamp == "" {
		return nil
	}
	return held(outcome.Deferred(errGoing, LimitSession, e.BusyDelay),
		"Session %s is being deleted: the ask waits for it to go.", name)
}

// create makes q's missing on-demand Session from its template, once
// the workspace claim of the one Kelos deleted before it is gone (Kelos
// would refuse a claim another Session owns), and defers the ask until
// it is ready. A Session created meanwhile (AlreadyExists) is waited for
// the same way.
func (e *Executor) create(ctx context.Context, q ask) error {
	obj, err := e.render(ctx, q.session)
	if err != nil {
		return err
	}
	claim := profile.WorkspaceClaim(q.session)
	exists, err := e.OnDemand.Kelos.ClaimExists(ctx, claim)
	switch {
	case err != nil:
		return fmt.Errorf("reading claim %s: %w", claim, err)
	case exists:
		return held(outcome.Deferred(errClaim, LimitSession, e.BusyDelay),
			"Session %s does not exist: Gordon creates it once its previous workspace claim %s is gone.",
			q.session, claim)
	}
	_, err = e.OnDemand.Kelos.CreateSession(ctx, obj)
	switch {
	case err == nil || kelos.IsAlreadyExists(err):
		return held(outcome.Deferred(errCreated, LimitSession, e.BusyDelay),
			"Session %s did not exist: Gordon created it on demand, and the ask waits for it to be ready.",
			q.session)
	case kelos.IsRefused(err):
		return held(fmt.Errorf("creating session %s: %w", q.session, err),
			"Gordon could not create Session %s on demand (%s).", q.session, cut(err.Error()))
	}
	return fmt.Errorf("creating session %s: %w", q.session, err)
}

// render is Session name's object from its template: a template that
// cannot be read, missing or malformed holds the ask (a failed attempt,
// retried).
func (e *Executor) render(ctx context.Context, name string) (map[string]any, error) {
	data, err := e.OnDemand.Kelos.ConfigMapData(ctx, TemplatesConfigMap)
	switch {
	case kelos.IsNotFound(err) || kelos.IsRefused(err):
		return nil, held(fmt.Errorf("reading configmap %s: %w", TemplatesConfigMap, err),
			"Gordon could not read ConfigMap %s, which holds Session %s's template (%s).", TemplatesConfigMap, name,
			cut(err.Error()))
	case err != nil:
		return nil, fmt.Errorf("reading configmap %s: %w", TemplatesConfigMap, err)
	}
	raw, ok := data[name]
	if !ok {
		return nil, held(fmt.Errorf("configmap %s has no template for session %s", TemplatesConfigMap, name),
			"ConfigMap %s has no template for Session %s: Gordon cannot create it on demand.", TemplatesConfigMap, name)
	}
	t, err := parseTemplate(raw)
	if err != nil {
		return nil, held(fmt.Errorf("session %s template: %w", name, err),
			"Session %s's template in ConfigMap %s is not a JSON object {labels, spec} (%s): Gordon cannot create it "+
				"on demand.", name, TemplatesConfigMap, cut(err.Error()))
	}
	labels := maps.Clone(t.Labels)
	if labels == nil {
		labels = map[string]string{}
	}
	labels[OnDemandLabel] = "true"
	return map[string]any{"metadata": map[string]any{"name": name, "labels": labels}, "spec": t.Spec}, nil
}

// errTrailing refuses a template with more than one JSON value.
var errTrailing = errors.New("content after the JSON object")

// parseTemplate decodes a template, its numbers kept as written
// (float64 would round or reformat large ones, and the admission guard
// compares the spec exactly); one without a spec object, or with
// anything but white space after it, is refused.
func parseTemplate(raw string) (sessionTemplate, error) {
	var t sessionTemplate
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.UseNumber()
	if err := dec.Decode(&t); err != nil {
		return t, err
	}
	if err := dec.Decode(&json.RawMessage{}); err != io.EOF {
		return t, errTrailing
	}
	if t.Spec == nil {
		return t, errors.New("no spec object")
	}
	return t, nil
}
