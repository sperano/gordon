package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// GlobalSession is the one warm Session behind Gordon's global chat.
// Without Templates it is the old shape: a Session deployed with Kelos
// that Gordon only resumes and talks to, its replies authored by
// Variant. With Templates, Gordon owns the Session: it creates it from
// the template the owner's setting picks (the first one by default) and
// replaces it when the setting changes; Variant may then be empty, the
// running template's variant authoring the replies.
type GlobalSession struct {
	AskSession
	// Templates are the trusted Sessions Gordon may create, one per
	// runner the owner may choose; the setting names one, never a part
	// of its spec.
	Templates []SessionTemplate `json:"templates,omitempty"`
}

// SessionTemplate is one Session the global chat may run on: its spec
// is copied as is into the Session Gordon creates.
type SessionTemplate struct {
	// Name is what the owner's setting names (a DNS label).
	Name string `json:"name"`
	// Variant is the agent the Session runs: its model is the one the
	// chat shows, its runner's type the spec's worker type.
	Variant string `json:"variant"`
	// Labels and Annotations are added to the Session's own; none may
	// start with ReservedPrefix.
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
	// Spec is the Session's spec (kelos.dev/v1alpha2 SessionSpec): a JSON
	// object with a worker object whose type is the variant's runner's.
	Spec json.RawMessage `json:"spec"`
	// RefreshCommand, when set, is the command Gordon execs in the
	// Session pod's agent container before posting each turn (the
	// clones' refresh); its failure lets the turn go ahead.
	RefreshCommand []string `json:"refresh_command,omitempty"`
}

// ReservedPrefix starts every label and annotation Gordon sets on the
// Sessions it creates: a template may set none of them.
const ReservedPrefix = "gordon.spe.quebec/"

// MaxManagedSessionName is the longest name of a Session Gordon creates:
// Kelos names its StatefulSet, and so its workspace claim, after a
// Session name up to this long, and truncates a longer one with a hash.
const MaxManagedSessionName = 52

// WorkspaceClaim is the workspace PersistentVolumeClaim Kelos makes for
// the Session's StatefulSet (volume "workspace", ordinal 0): the Session
// owns it, so deleting the Session removes it, after the Session itself.
func (g GlobalSession) WorkspaceClaim() string { return WorkspaceClaim(g.Name) }

// WorkspaceClaim is the workspace PersistentVolumeClaim Kelos makes for
// Session name's StatefulSet (volume "workspace", ordinal 0).
func WorkspaceClaim(name string) string { return "workspace-" + name + "-0" }

// Managed reports a global Session Gordon creates and replaces.
func (g GlobalSession) Managed() bool { return len(g.Templates) > 0 }

// Template is the template named name.
func (g GlobalSession) Template(name string) (SessionTemplate, bool) {
	for _, t := range g.Templates {
		if t.Name == name {
			return t, true
		}
	}
	return SessionTemplate{}, false
}

// Chosen is the template the setting name picks: the template of that
// name, else (no setting, or a template the configuration dropped) the
// first one. Managed sessions only.
func (g GlobalSession) Chosen(name string) SessionTemplate {
	if t, ok := g.Template(name); ok {
		return t
	}
	return g.Templates[0]
}

// DefaultVariant is the variant replies are authored by when the
// Session's template is unknown: Variant, else the first template's.
func (g GlobalSession) DefaultVariant() string {
	if g.Variant != "" || !g.Managed() {
		return g.Variant
	}
	return g.Templates[0].Variant
}

// templateName is a template's name: a DNS label.
var templateName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// validGlobalSession checks g as an ask session (its variant the default
// one) that is not on demand (a project's Sessions only) and, when
// managed, its name's length and each template.
func (c Config) validGlobalSession(g GlobalSession) error {
	a := g.AskSession
	if a.OnDemand {
		return errors.New("on_demand is for a project's sessions: use templates")
	}
	a.Variant = g.DefaultVariant()
	if err := c.validAskSession(a); err != nil {
		return err
	}
	if !g.Managed() {
		return nil
	}
	if len(g.Name) > MaxManagedSessionName {
		return fmt.Errorf("name %q is over %d characters, the longest Kelos names its workspace after",
			g.Name, MaxManagedSessionName)
	}
	seen := map[string]bool{}
	for i, t := range g.Templates {
		if err := c.validTemplate(t); err != nil {
			return fmt.Errorf("templates[%d] %w", i, err)
		}
		if seen[t.Name] {
			return fmt.Errorf("templates[%d] repeats name %q", i, t.Name)
		}
		seen[t.Name] = true
	}
	return nil
}

func (c Config) validTemplate(t SessionTemplate) error {
	if !templateName.MatchString(t.Name) {
		return fmt.Errorf("name %q is not a DNS label", t.Name)
	}
	v, ok := c.Variants[t.Variant]
	if !ok {
		return fmt.Errorf("%s: variant %q is not in variants", t.Name, t.Variant)
	}
	if err := reservedKeys(t.Labels, t.Annotations); err != nil {
		return fmt.Errorf("%s: %w", t.Name, err)
	}
	if len(t.RefreshCommand) > 0 && t.RefreshCommand[0] == "" {
		return fmt.Errorf("%s: refresh_command starts with an empty program", t.Name)
	}
	r, ok := c.Runners[v.Runner]
	if !ok {
		return fmt.Errorf("%s: variant %q's runner %q is not in runners", t.Name, t.Variant, v.Runner)
	}
	if err := checkSpec(t.Spec, r.Type); err != nil {
		return fmt.Errorf("%s: %w", t.Name, err)
	}
	return nil
}

// reservedKeys refuses a label or annotation Gordon sets itself.
func reservedKeys(maps ...map[string]string) error {
	for _, m := range maps {
		for k := range m {
			if strings.HasPrefix(k, ReservedPrefix) {
				return fmt.Errorf("it sets %s, which Gordon owns", k)
			}
		}
	}
	return nil
}

// checkSpec refuses a spec that is no JSON object, has no worker object
// or a worker type other than runnerType.
func checkSpec(raw json.RawMessage, runnerType string) error {
	var spec map[string]json.RawMessage
	if err := json.Unmarshal(raw, &spec); err != nil || spec == nil {
		return errors.New("spec is not a JSON object")
	}
	var worker struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(spec["worker"], &worker); err != nil || spec["worker"] == nil {
		return errors.New("spec has no worker object")
	}
	if worker.Type != runnerType {
		return fmt.Errorf("spec.worker.type %q is not the variant's runner type %q", worker.Type, runnerType)
	}
	return nil
}
