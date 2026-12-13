package alert

import (
	"regexp"
	"strings"
)

// CausePrefix starts every cause key.
const CausePrefix = "alert/"

// none stands for a cause key's missing namespace or target: never a
// Kubernetes name, so it cannot collide with one.
const none = "-"

// Pod name shapes, from the most specific. Kubernetes draws a generated
// suffix (a ReplicaSet's pod-template hash, a pod's random suffix) from
// safeAlphabet; a CronJob names its Jobs <cronjob>-<scheduled minute>.
const safeAlphabet = `[bcdfghjklmnpqrstvwxz2456789]`

var (
	cronJobJobPod   = regexp.MustCompile(`^(.+)-[0-9]{8,}-` + safeAlphabet + `{5}$`)
	cronJobJob      = regexp.MustCompile(`^(.+)-[0-9]{8,}$`)
	replicaSetPod   = regexp.MustCompile(`^(.+)-` + safeAlphabet + `{6,10}-` + safeAlphabet + `{5}$`)
	statefulSetPod  = regexp.MustCompile(`^(.+)-[0-9]+$`)
	generatedSuffix = regexp.MustCompile(`^(.+)-` + safeAlphabet + `{5}$`)
)

// CauseKey is the alert's cause: alert/<alertname>/<namespace>/<workload,
// instance, job or node> (Target), "-" for a part the labels do not give. Every part is a
// checked alertname or label value, none of which holds a slash.
func CauseKey(a Alert) string {
	ns := a.Labels[LabelNamespace]
	if ns == "" {
		ns = none
	}
	return CausePrefix + a.Name + "/" + ns + "/" + Target(a.Labels)
}

// Target is what an alert is about, resolved as the cluster triage's pod
// watcher resolves a failed pod to its owner, from the labels alone (no
// API read): a workload label (a Job's to its CronJob), else the pod's
// workload from its name's generated suffixes (a ReplicaSet's pod to its
// Deployment, a StatefulSet's ordinal, a DaemonSet's or Job's suffix),
// else the instance, the scrape job or the node; "-" for none.
func Target(labels map[string]string) string {
	for _, l := range []string{LabelDeployment, LabelStatefulSet, LabelDaemonSet, LabelCronJob} {
		if v := labels[l]; v != "" {
			return v
		}
	}
	if v := labels[LabelJobName]; v != "" {
		return trimmed(cronJobJob, v)
	}
	if v := labels[LabelPod]; v != "" {
		return podWorkload(v)
	}
	for _, l := range []string{LabelInstance, LabelJob, LabelNode} {
		if v := labels[l]; v != "" {
			return v
		}
	}
	return none
}

// podWorkload is the workload a pod's name says owns it.
func podWorkload(pod string) string {
	for _, p := range []*regexp.Regexp{cronJobJobPod, replicaSetPod, statefulSetPod, generatedSuffix} {
		if m := p.FindStringSubmatch(pod); m != nil {
			return m[1]
		}
	}
	return pod
}

// trimmed is v without the suffix p matches, v when it does not.
func trimmed(p *regexp.Regexp, v string) string {
	if m := p.FindStringSubmatch(v); m != nil {
		return m[1]
	}
	return v
}

// ParseCauseKey splits a cause key into its alertname, namespace and
// target; false for a string that is not one.
func ParseCauseKey(key string) (name, namespace, target string, ok bool) {
	rest, found := strings.CutPrefix(key, CausePrefix)
	if !found {
		return "", "", "", false
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 3 || !alertNamePattern.MatchString(parts[0]) {
		return "", "", "", false
	}
	for _, p := range parts[1:] {
		if p != none && !isName(p) && !isInstance(p) {
			return "", "", "", false
		}
	}
	return parts[0], parts[1], parts[2], true
}
