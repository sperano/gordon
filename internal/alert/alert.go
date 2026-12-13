// Package alert reads Alertmanager's webhook notifications and keeps only
// what Gordon may route on: each alert's status, alertname, severity,
// fingerprint, times and an allowlist of labels whose values look like
// Kubernetes names or host:port pairs. Annotations, the generator URL,
// the group's labels and every other label are dropped: alert labels can
// come from any scraped pod, and what survives here reaches a triage
// run's prompt. Nothing in this package reads a database or the network.
package alert

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Status is an alert's state in a notification.
type Status string

const (
	Firing   Status = "firing"
	Resolved Status = "resolved"
)

// Label names Gordon routes on.
const (
	LabelAlertName = "alertname"
	LabelSeverity  = "severity"
	LabelNamespace = "namespace"
	LabelPod       = "pod"
	LabelInstance  = "instance"
	LabelJob       = "job"
	LabelNode      = "node"
)

// Workload labels kube-state-metrics' alerts carry, in the order
// CauseKey prefers them.
const (
	LabelDeployment  = "deployment"
	LabelStatefulSet = "statefulset"
	LabelDaemonSet   = "daemonset"
	LabelCronJob     = "cronjob"
	LabelJobName     = "job_name"
)

// Other kept labels.
const (
	LabelContainer = "container"
	LabelService   = "service"
)

// SupportedVersion is the only webhook payload version read.
const SupportedVersion = "4"

// MaxAlerts bounds the alerts one notification may carry.
const MaxAlerts = 1000

// Length bounds of the kept values.
const (
	maxAlertNameLength = 128
	maxSeverityLength  = 16
	// maxNameLength is a DNS-1123 subdomain's.
	maxNameLength = 253
	// maxInstanceLength is a host name's, a colon and a port.
	maxInstanceLength = maxNameLength + len(":65535")
)

var (
	alertNamePattern   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	severityPattern    = regexp.MustCompile(`^[a-z]+$`)
	fingerprintPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)
	// namePattern is a Kubernetes object name (a DNS-1123 subdomain):
	// DNS-1123 labels joined by single dots.
	namePattern = regexp.MustCompile(`^` + dnsLabel + `(\.` + dnsLabel + `)*$`)
	// instancePattern is a host name or IPv4 address, with an optional
	// port (checked against maxPort by isInstance).
	instancePattern = regexp.MustCompile(`^` + hostLabel + `(\.` + hostLabel + `)*(:([0-9]{1,5}))?$`)
)

// dnsLabel and hostLabel are one label of a name: letters, digits and
// inner dashes (a host name's in either case).
const (
	dnsLabel  = `[a-z0-9]([-a-z0-9]*[a-z0-9])?`
	hostLabel = `[A-Za-z0-9]([-A-Za-z0-9]*[A-Za-z0-9])?`
)

// The range of an instance's port.
const (
	minPort = 1
	maxPort = 65535
)

// keptLabels are the labels an alert keeps, each with its value check.
var keptLabels = map[string]func(string) bool{
	LabelNamespace:   isName,
	LabelPod:         isName,
	LabelContainer:   isName,
	LabelJob:         isName,
	LabelNode:        isName,
	LabelService:     isName,
	LabelDeployment:  isName,
	LabelStatefulSet: isName,
	LabelDaemonSet:   isName,
	LabelCronJob:     isName,
	LabelJobName:     isName,
	LabelInstance:    isInstance,
}

// KeptLabels are the names of the labels an alert keeps besides its
// alertname and severity, sorted.
func KeptLabels() []string { return slices.Sorted(maps.Keys(keptLabels)) }

func isName(v string) bool { return len(v) <= maxNameLength && namePattern.MatchString(v) }

func isInstance(v string) bool {
	if len(v) > maxInstanceLength {
		return false
	}
	m := instancePattern.FindStringSubmatch(v)
	if m == nil {
		return false
	}
	port := m[len(m)-1]
	if port == "" {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= minPort && n <= maxPort
}

// Alert is one sanitized alert.
type Alert struct {
	Status   Status `json:"status"`
	Name     string `json:"alertname"`
	Severity string `json:"severity,omitempty"`
	// Labels are the kept labels (keptLabels) whose values passed their
	// check; a label that failed is left out, never the alert.
	Labels      map[string]string `json:"labels,omitempty"`
	Fingerprint string            `json:"fingerprint"`
	// StartsAt names the firing, with Fingerprint: a resend of the same
	// firing carries the same pair.
	StartsAt time.Time `json:"starts_at"`
	// EndsAt is when a resolved alert ended; zero while firing.
	EndsAt time.Time `json:"ends_at,omitzero"`
}

// Notification is a sanitized webhook notification: its alerts that
// passed the checks, in the payload's order, and how many did not.
type Notification struct {
	Alerts  []Alert `json:"alerts"`
	Dropped int     `json:"dropped,omitempty"`
}

// ErrMalformed is a payload that is not an Alertmanager v4 notification.
var ErrMalformed = errors.New("malformed alertmanager notification")

// payload is the webhook body, as much of it as is read.
type payload struct {
	Version string         `json:"version"`
	Alerts  []payloadAlert `json:"alerts"`
}

type payloadAlert struct {
	Status      string            `json:"status"`
	Labels      map[string]string `json:"labels"`
	StartsAt    time.Time         `json:"startsAt"`
	EndsAt      time.Time         `json:"endsAt"`
	Fingerprint string            `json:"fingerprint"`
}

// Parse reads an Alertmanager webhook body and sanitizes its alerts. A
// body that is not a v4 notification, or carries no alerts or more than
// MaxAlerts, is ErrMalformed; an alert that fails a check is dropped and
// counted.
func Parse(body []byte) (Notification, error) {
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return Notification{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	switch {
	case p.Version != SupportedVersion:
		return Notification{}, fmt.Errorf("%w: version %q", ErrMalformed, p.Version)
	case len(p.Alerts) == 0:
		return Notification{}, fmt.Errorf("%w: no alerts", ErrMalformed)
	case len(p.Alerts) > MaxAlerts:
		return Notification{}, fmt.Errorf("%w: %d alerts, at most %d", ErrMalformed, len(p.Alerts), MaxAlerts)
	}
	n := Notification{Alerts: []Alert{}}
	for _, raw := range p.Alerts {
		a, ok := sanitize(raw)
		if !ok {
			n.Dropped++
			continue
		}
		n.Alerts = append(n.Alerts, a)
	}
	return n, nil
}

// sanitize keeps an alert's routed fields; false when one it cannot do
// without fails its check.
func sanitize(raw payloadAlert) (Alert, bool) {
	a := Alert{Status: Status(raw.Status), Name: raw.Labels[LabelAlertName], Fingerprint: raw.Fingerprint,
		StartsAt: raw.StartsAt.UTC()}
	switch {
	case a.Status != Firing && a.Status != Resolved:
		return Alert{}, false
	case len(a.Name) > maxAlertNameLength || !alertNamePattern.MatchString(a.Name):
		return Alert{}, false
	case !fingerprintPattern.MatchString(a.Fingerprint), a.StartsAt.IsZero():
		return Alert{}, false
	}
	if a.Status == Resolved {
		a.EndsAt = raw.EndsAt.UTC()
		if a.EndsAt.IsZero() || a.EndsAt.Before(a.StartsAt) {
			return Alert{}, false
		}
	}
	if s := raw.Labels[LabelSeverity]; len(s) <= maxSeverityLength && severityPattern.MatchString(s) {
		a.Severity = s
	}
	for name, ok := range keptLabels {
		if v, set := raw.Labels[name]; set && ok(v) {
			if a.Labels == nil {
				a.Labels = map[string]string{}
			}
			a.Labels[name] = v
		}
	}
	return a, true
}

// Encode is the notification's canonical JSON (map keys sorted), which
// the receiver stores in place of the payload.
func Encode(n Notification) ([]byte, error) { return json.Marshal(n) }

// Decode reads a stored notification back, checking every alert again:
// a stored body without alerts, or with one that would not pass Parse's
// checks, is ErrMalformed.
func Decode(body []byte) (Notification, error) {
	var n Notification
	if err := json.Unmarshal(body, &n); err != nil {
		return Notification{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	if len(n.Alerts) == 0 {
		return Notification{}, fmt.Errorf("%w: stored notification has no alerts", ErrMalformed)
	}
	for _, a := range n.Alerts {
		raw := payloadAlert{Status: string(a.Status), StartsAt: a.StartsAt, EndsAt: a.EndsAt,
			Fingerprint: a.Fingerprint, Labels: map[string]string{LabelAlertName: a.Name}}
		if a.Severity != "" {
			raw.Labels[LabelSeverity] = a.Severity
		}
		maps.Copy(raw.Labels, a.Labels)
		back, ok := sanitize(raw)
		if !ok || len(back.Labels) != len(a.Labels) || back.Severity != a.Severity {
			return Notification{}, fmt.Errorf("%w: stored alert %s refused", ErrMalformed, a.Fingerprint)
		}
	}
	return n, nil
}
