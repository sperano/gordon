package kelos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Observed operations on Sessions and their pods.
const (
	opGetSession   = "get-session"
	opPatchSession = "patch-session"
	opExec         = "exec"
)

// sessionResource is the Sessions' resource name.
const sessionResource = "sessions"

// Session phases (status.phase).
const (
	SessionPending   = "Pending"
	SessionReady     = "Ready"
	SessionSuspended = "Suspended"
	SessionFailed    = "Failed"
)

// Session condition and reason the idle policy sets on a Session it
// suspended (kelos api/v1alpha2 SessionConditionReady,
// SessionReasonIdlePolicyTriggered).
const (
	SessionConditionReady    = "Ready"
	SessionReasonIdleSuspend = "IdlePolicyTriggered"
)

// Annotations of the Session controller's idle resume handshake (kelos
// internal/sessionsuspend): a client sets the request to a fresh value,
// the controller brings the pod back, and the client acknowledges the
// request once connected, which starts the next idle period.
const (
	ResumeRequestAnnotation = "kelos.dev/session-idle-resume-request"
	ResumeAckAnnotation     = "kelos.dev/session-idle-resume-acknowledgement"
	// resumeRequestTimeAnnotation and resumeAckTimeAnnotation are the
	// controller's; a new request clears them, as kelos does.
	resumeRequestTimeAnnotation = "kelos.dev/session-idle-resume-request-time"
	resumeAckTimeAnnotation     = "kelos.dev/session-idle-resume-acknowledgement-time"
)

// Session is the part of a Kelos Session Gordon reads.
type Session struct {
	Metadata Metadata `json:"metadata"`
	Spec     struct {
		Suspend *bool `json:"suspend,omitempty"`
	} `json:"spec"`
	Status struct {
		Phase      string      `json:"phase,omitempty"`
		PodName    string      `json:"podName,omitempty"`
		Message    string      `json:"message,omitempty"`
		Conditions []Condition `json:"conditions,omitempty"`
	} `json:"status"`
}

// Condition is a status condition.
type Condition struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// SuspendedBySpec reports a Session its spec suspends (its owner's
// choice): no client request resumes it.
func (s Session) SuspendedBySpec() bool { return s.Spec.Suspend != nil && *s.Spec.Suspend }

// IdleSuspended reports a Session its idle policy suspended: a resume
// request brings its pod back (kelos sessionsuspend.IsIdlePolicySuspended).
func (s Session) IdleSuspended() bool {
	if s.Status.Phase != SessionSuspended || s.SuspendedBySpec() {
		return false
	}
	for _, c := range s.Status.Conditions {
		if c.Type == SessionConditionReady {
			return c.Status == "False" && c.Reason == SessionReasonIdleSuspend
		}
	}
	return false
}

// ResumeRequest is the pending resume request's value, "" for none.
func (s Session) ResumeRequest() string { return s.Metadata.Annotations[ResumeRequestAnnotation] }

// ResumeAcknowledged reports a resume request a client acknowledged.
func (s Session) ResumeAcknowledged() bool {
	r := s.ResumeRequest()
	return r != "" && s.Metadata.Annotations[ResumeAckAnnotation] == r
}

func (c *Client) sessionURL(name string) string {
	return fmt.Sprintf("%s/apis/%s/%s/namespaces/%s/%s/%s", c.BaseURL, Group, Version, url.PathEscape(c.Namespace),
		sessionResource, url.PathEscape(name))
}

// GetSession reads the Session of that name.
func (c *Client) GetSession(ctx context.Context, name string) (Session, error) {
	var s Session
	err := c.do(ctx, opGetSession, http.MethodGet, c.sessionURL(name), nil, nil, maxObjectBytes, &s)
	return s, err
}

// annotationPatch is a merge patch of annotations, conditional on the
// resource version read (a Conflict when the Session changed since).
type annotationPatch struct {
	Metadata struct {
		ResourceVersion string             `json:"resourceVersion"`
		Annotations     map[string]*string `json:"annotations"`
	} `json:"metadata"`
}

// RequestResume asks the controller to resume the idle-suspended Session
// s as read: the request annotation set to value, the acknowledgement
// of an earlier request and the controller's times of both removed. A
// Session changed since s was read is refused with a Conflict.
func (c *Client) RequestResume(ctx context.Context, s Session, value string) error {
	return c.patchAnnotations(ctx, s, map[string]*string{ResumeRequestAnnotation: &value,
		resumeRequestTimeAnnotation: nil, ResumeAckAnnotation: nil, resumeAckTimeAnnotation: nil})
}

// AcknowledgeResume records that a client connected for the Session's
// pending resume request, which starts its next idle period.
func (c *Client) AcknowledgeResume(ctx context.Context, s Session) error {
	value := s.ResumeRequest()
	return c.patchAnnotations(ctx, s, map[string]*string{ResumeAckAnnotation: &value, resumeAckTimeAnnotation: nil})
}

func (c *Client) patchAnnotations(ctx context.Context, s Session, set map[string]*string) error {
	var p annotationPatch
	p.Metadata.ResourceVersion, p.Metadata.Annotations = s.Metadata.ResourceVersion, set
	body, err := json.Marshal(p)
	if err != nil {
		return &Error{Op: opPatchSession, Err: err}
	}
	return c.doAs(ctx, opPatchSession, http.MethodPatch, c.sessionURL(s.Metadata.Name), nil, contentMergePatch, body,
		maxObjectBytes, &json.RawMessage{})
}
