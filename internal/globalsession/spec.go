// Package globalsession owns the global chat's Kelos Session when the
// routing configuration gives it templates: the owner picks one in
// Settings (store.SetGlobalSessionTemplate), and Gordon makes the
// Session the one created from it. A reconcile pass compares the live
// Session with the choice and queues a replace action (one per choice
// and replaced Session, so a stable idempotency key) that deletes any
// other Session of that name, waits for it and its workspace claim to
// go, and creates the template's. The Session's spec comes only from the
// trusted template: the setting names a template, nothing more.
package globalsession

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// Annotations and the label Gordon sets on the Session it creates.
const (
	// TemplateAnnotation names the template the Session was created from.
	TemplateAnnotation = profile.ReservedPrefix + "global-template"
	// HashAnnotation is that template's Hash when it was created: a
	// template the configuration changed since is replaced too.
	HashAnnotation = profile.ReservedPrefix + "global-template-hash"
	// RevisionAnnotation is the owner's choice's revision it was created
	// for (informational).
	RevisionAnnotation = profile.ReservedPrefix + "global-revision"
	// ManagedLabel marks the Session as Gordon's.
	ManagedLabel = profile.ReservedPrefix + "global-session"
)

// hashLength is the hex digits of a template's Hash kept.
const hashLength = 12

// noSession stands for "no Session seen yet" in a replace's value.
const noSession = "none"

// Spec is a replace action's Detail: the template to run and its Hash,
// for the owner's choice of revision Revision.
type Spec struct {
	Template string `json:"template"`
	Hash     string `json:"hash"`
	Revision int64  `json:"revision"`
}

// Hash identifies a template's content: its variant, labels,
// annotations, spec (compacted) and refresh command.
func Hash(t profile.SessionTemplate) string {
	var spec bytes.Buffer
	if err := json.Compact(&spec, t.Spec); err != nil {
		spec.Write(t.Spec)
	}
	b, err := json.Marshal(struct {
		Variant     string            `json:"variant"`
		Labels      map[string]string `json:"labels"`
		Annotations map[string]string `json:"annotations"`
		Spec        string            `json:"spec"`
		Refresh     []string          `json:"refresh"`
	}{t.Variant, t.Labels, t.Annotations, spec.String(), t.RefreshCommand})
	if err != nil {
		panic(err) // strings and maps of strings always marshal
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:hashLength]
}

// Desired is the Session the owner's choice in state asks for.
func Desired(g profile.GlobalSession, state store.GlobalSession) Spec {
	t := g.Chosen(state.Template)
	return Spec{Template: t.Name, Hash: Hash(t), Revision: state.Revision}
}

// Matches reports a live Session created from want's template as it is.
func Matches(s kelos.Session, want Spec) bool {
	a := s.Metadata.Annotations
	return a[TemplateAnnotation] == want.Template && a[HashAnnotation] == want.Hash
}

// RunningTemplate is the template the live Session s was created from,
// false for a Session Gordon did not create from a template it still
// has.
func RunningTemplate(g profile.GlobalSession, s kelos.Session) (profile.SessionTemplate, bool) {
	return g.Template(s.Metadata.Annotations[TemplateAnnotation])
}

// Render is the Session g.Name created from t for the choice of
// revision: the template's spec, labels and annotations, with Gordon's
// added.
func Render(g profile.GlobalSession, t profile.SessionTemplate, revision int64) (map[string]any, error) {
	// UseNumber keeps the spec's numbers as written: float64 would round
	// or reformat large ones.
	var spec map[string]any
	dec := json.NewDecoder(bytes.NewReader(t.Spec))
	dec.UseNumber()
	if err := dec.Decode(&spec); err != nil {
		return nil, fmt.Errorf("template %s spec: %w", t.Name, err)
	}
	labels := maps.Clone(t.Labels)
	if labels == nil {
		labels = map[string]string{}
	}
	labels[ManagedLabel] = "true"
	annotations := maps.Clone(t.Annotations)
	if annotations == nil {
		annotations = map[string]string{}
	}
	annotations[TemplateAnnotation] = t.Name
	annotations[HashAnnotation] = Hash(t)
	annotations[RevisionAnnotation] = strconv.FormatInt(revision, 10)
	return map[string]any{"metadata": map[string]any{"name": g.Name, "labels": labels, "annotations": annotations},
		"spec": spec}, nil
}

// Action is the replace action making the Session want, in place of the
// Session last seen running with UID previous ("" for none): its value
// carries the revision, the template, its hash and that UID, so each
// replacement is its own key.
func Action(namespace string, g profile.GlobalSession, want Spec, previous string) action.Action {
	if previous == "" {
		previous = noSession
	}
	value := fmt.Sprintf("%d/%s/%s/%s", want.Revision, want.Template, want.Hash, previous)
	a := action.New(action.ReplaceGlobalSession, action.KelosSession(namespace, g.Name), value)
	detail, err := json.Marshal(want)
	if err != nil {
		panic(err) // a plain struct always marshals
	}
	a.Detail = string(detail)
	return a
}

// Switching reports an owner's choice the Session does not run yet: no
// Session seen running, or one seen running another template. A Session
// recorded for an older revision of the same template (a choice changed
// and changed back) is the choice: its replace, if one is still queued,
// is open and holds asks on its own.
func Switching(g profile.GlobalSession, state store.GlobalSession) bool {
	return !state.Running || state.RunningTemplate != g.Chosen(state.Template).Name
}
