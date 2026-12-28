package kelostest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/kelos"
)

// sessionStore is the fake's Sessions and claims, under Server.mu.
type sessionStore struct {
	objects map[string]map[string]any
	claims  map[string]bool
	creates []map[string]any
	deletes []string
	// deleteUIDs are the deletes' UID preconditions, "" for none.
	deleteUIDs []string
	// failCreates answers the next Session creates with these statuses
	// (DropResponse: apply the create, then drop the connection).
	failCreates []int
	// dryRuns are the dry-run creates' bodies; failDryRuns answers the
	// next ones with these statuses, as an admission guard would.
	dryRuns     []map[string]any
	failDryRuns []int
	// holdDeletes leaves a deleted Session terminating (its
	// deletionTimestamp set) until ReapSession, as finalizers and the
	// garbage collector would.
	holdDeletes bool
	uid         int
}

// HoldSessionDeletes makes every later Session delete leave the Session
// terminating until ReapSession removes it.
func (s *Server) HoldSessionDeletes() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions.holdDeletes = true
}

// FailSessionCreates queues statuses for the next Session creates.
func (s *Server) FailSessionCreates(statuses ...int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions.failCreates = append(s.sessions.failCreates, statuses...)
}

// FailSessionDryRuns queues statuses for the next dry-run Session
// creates (dryRun=All): an admission guard refusing them.
func (s *Server) FailSessionDryRuns(statuses ...int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions.failDryRuns = append(s.sessions.failDryRuns, statuses...)
}

// SessionDryRuns are the well-formed dry-run create bodies that reached
// the server, admitted or not, in order.
func (s *Server) SessionDryRuns() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sessions.dryRuns)
}

// PutSession stores a Session as another owner (a chart) would: obj
// must have a metadata object naming it; one without a UID gets one.
func (s *Server) PutSession(obj map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.storeSession(obj)
}

// ReapSession removes a terminating Session, as the garbage collector
// does once its dependents are gone.
func (s *Server) ReapSession(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions.objects, name)
}

// Session returns a stored Session decoded as Gordon reads it, and its
// whole object.
func (s *Server) Session(name string) (kelos.Session, map[string]any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	obj, ok := s.sessions.objects[name]
	if !ok {
		return kelos.Session{}, nil, false
	}
	raw, _ := json.Marshal(obj) //nolint:errcheck // decoded from JSON
	var out kelos.Session
	_ = json.Unmarshal(raw, &out) //nolint:errcheck // a stored object always decodes
	var whole map[string]any
	_ = json.Unmarshal(raw, &whole) //nolint:errcheck // a copy the caller may change
	return out, whole, true
}

// SessionCreates are the well-formed Session create bodies that reached
// the server, accepted or not, in order.
func (s *Server) SessionCreates() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sessions.creates)
}

// SessionDeletes are the Sessions a delete was accepted for, in order.
func (s *Server) SessionDeletes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sessions.deletes)
}

// SessionDeleteUIDs are the UID preconditions of the deletes
// SessionDeletes lists ("" for a delete without one), in order.
func (s *Server) SessionDeleteUIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sessions.deleteUIDs)
}

// PutClaim adds the PersistentVolumeClaim name; RemoveClaim removes it.
func (s *Server) PutClaim(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions.claims[name] = true
}

// RemoveClaim removes the PersistentVolumeClaim name.
func (s *Server) RemoveClaim(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions.claims, name)
}

func (s *Server) storeSession(obj map[string]any) {
	meta, _ := obj["metadata"].(map[string]any) //nolint:errcheck // checked by the caller
	if meta["uid"] == nil || meta["uid"] == "" {
		s.sessions.uid++
		meta["uid"] = fmt.Sprintf("session-uid-%d", s.sessions.uid)
	}
	meta["namespace"] = s.Namespace
	obj["apiVersion"], obj["kind"] = kelos.APIVersion, kelos.KindSession
	s.sessions.objects[meta["name"].(string)] = obj //nolint:forcetypeassert // checked by the caller
}

// serveSessions answers the sessions collection and the claims; false
// for any other path.
func (s *Server) serveSessions(w http.ResponseWriter, r *http.Request) bool {
	sessions := fmt.Sprintf("/apis/%s/%s/namespaces/%s/sessions", kelos.Group, kelos.Version, s.Namespace)
	claims := fmt.Sprintf("/api/v1/namespaces/%s/persistentvolumeclaims/", s.Namespace)
	if name, ok := strings.CutPrefix(r.URL.Path, claims); ok && r.Method == http.MethodGet {
		s.getClaim(w, name)
		return true
	}
	rest, ok := strings.CutPrefix(r.URL.Path, sessions)
	switch {
	case !ok:
		return false
	case rest == "" && r.Method == http.MethodPost:
		s.createSession(w, r)
	case strings.HasPrefix(rest, "/") && r.Method == http.MethodGet:
		s.getSession(w, strings.TrimPrefix(rest, "/"))
	case strings.HasPrefix(rest, "/") && r.Method == http.MethodDelete:
		s.deleteSession(w, r, strings.TrimPrefix(rest, "/"))
	default:
		writeStatus(w, http.StatusMethodNotAllowed, "MethodNotAllowed", r.Method)
	}
	return true
}

func (s *Server) getClaim(w http.ResponseWriter, name string) {
	s.mu.Lock()
	ok := s.sessions.claims[name]
	s.mu.Unlock()
	if !ok {
		writeStatus(w, http.StatusNotFound, kelos.ReasonNotFound, "persistentvolumeclaims \""+name+"\" not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"kind":"PersistentVolumeClaim","metadata":{"name":%q}}`, name)
}

func (s *Server) getSession(w http.ResponseWriter, name string) {
	_, obj, ok := s.Session(name)
	if !ok {
		writeStatus(w, http.StatusNotFound, kelos.ReasonNotFound, "sessions.kelos.dev \""+name+"\" not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(obj) //nolint:errcheck,errchkjson // test server
}

// sessionName is a create body's metadata.name, "" when it has none or
// names another namespace.
func (s *Server) sessionName(obj map[string]any) string {
	meta, _ := obj["metadata"].(map[string]any) //nolint:errcheck // no metadata: no name
	name, _ := meta["name"].(string)            //nolint:errcheck // no name: ""
	if ns, _ := meta["namespace"].(string); ns != "" && ns != s.Namespace {
		return ""
	}
	return name
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var obj map[string]any
	body, err := io.ReadAll(r.Body)
	if err == nil {
		err = json.Unmarshal(body, &obj)
	}
	if err != nil || s.sessionName(obj) == "" {
		writeStatus(w, http.StatusBadRequest, "BadRequest", "invalid Session")
		return
	}
	name := s.sessionName(obj)
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.URL.Query().Get("dryRun") == "All" {
		s.dryRunSession(w, obj, name)
		return
	}
	s.sessions.creates = append(s.sessions.creates, obj)
	fail, injected := -1, len(s.sessions.failCreates) > 0
	if injected {
		fail, s.sessions.failCreates = s.sessions.failCreates[0], s.sessions.failCreates[1:]
	}
	if injected && fail != DropResponse {
		writeStatus(w, fail, reasonFor(fail), "injected failure")
		return
	}
	if _, taken := s.sessions.objects[name]; taken {
		writeStatus(w, http.StatusConflict, kelos.ReasonAlreadyExists, "sessions.kelos.dev \""+name+"\" already exists")
		return
	}
	var stored map[string]any
	_ = json.Unmarshal(body, &stored)                //nolint:errcheck // decoded above
	stored["metadata"].(map[string]any)["uid"] = nil //nolint:forcetypeassert // the API server assigns it
	s.storeSession(stored)
	if injected {
		hijack(w)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(stored) //nolint:errcheck,errchkjson // test server
}

// dryRunSession answers a dry-run create as the API server does,
// storing nothing: an injected refusal first (admission runs before
// storage), then a name taken, else the object back.
func (s *Server) dryRunSession(w http.ResponseWriter, obj map[string]any, name string) {
	s.sessions.dryRuns = append(s.sessions.dryRuns, obj)
	if len(s.sessions.failDryRuns) > 0 {
		fail := s.sessions.failDryRuns[0]
		s.sessions.failDryRuns = s.sessions.failDryRuns[1:]
		writeStatus(w, fail, reasonFor(fail), "injected dry-run refusal")
		return
	}
	if _, taken := s.sessions.objects[name]; taken {
		writeStatus(w, http.StatusConflict, kelos.ReasonAlreadyExists, "sessions.kelos.dev \""+name+"\" already exists")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(obj) //nolint:errcheck,errchkjson // test server
}

// terminatingAt is the deletionTimestamp the fake sets.
const terminatingAt = "2026-01-01T00:00:00Z"

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request, name string) {
	var opts struct {
		Preconditions struct {
			UID string `json:"uid"`
		} `json:"preconditions"`
	}
	if body, err := io.ReadAll(r.Body); err != nil || len(body) > 0 && json.Unmarshal(body, &opts) != nil {
		writeStatus(w, http.StatusBadRequest, "BadRequest", "invalid DeleteOptions")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	obj, ok := s.sessions.objects[name]
	if !ok {
		writeStatus(w, http.StatusNotFound, kelos.ReasonNotFound, "sessions.kelos.dev \""+name+"\" not found")
		return
	}
	meta, _ := obj["metadata"].(map[string]any) //nolint:errcheck // stored with one
	if uid := opts.Preconditions.UID; uid != "" && uid != meta["uid"] {
		writeStatus(w, http.StatusConflict, ReasonConflict, fmt.Sprintf(
			"Precondition failed: UID in precondition: %s, UID in object meta: %v", uid, meta["uid"]))
		return
	}
	s.sessions.deletes = append(s.sessions.deletes, name)
	s.sessions.deleteUIDs = append(s.sessions.deleteUIDs, opts.Preconditions.UID)
	if s.sessions.holdDeletes {
		meta["deletionTimestamp"] = terminatingAt
	} else {
		delete(s.sessions.objects, name)
	}
	writeJSONStatus(w, http.StatusOK, statusSuccess, "", "deleted")
}
