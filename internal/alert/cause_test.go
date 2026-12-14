package alert

import "testing"

func TestCauseKey(t *testing.T) {
	for _, c := range []struct {
		name   string
		labels map[string]string
		want   string
	}{
		{"deployment label wins over pod", map[string]string{"namespace": "ns", "deployment": "web", "pod": "other-0"},
			"alert/A/ns/web"},
		{"statefulset label", map[string]string{"namespace": "ns", "statefulset": "db"}, "alert/A/ns/db"},
		{"daemonset label", map[string]string{"namespace": "ns", "daemonset": "agent"}, "alert/A/ns/agent"},
		{"cronjob label", map[string]string{"namespace": "ns", "cronjob": "backup"}, "alert/A/ns/backup"},
		{"cronjob's job", map[string]string{"namespace": "ns", "job_name": "backup-29012345"}, "alert/A/ns/backup"},
		{"plain job", map[string]string{"namespace": "ns", "job_name": "migrate"}, "alert/A/ns/migrate"},
		{"replicaset pod", map[string]string{"namespace": "ns", "pod": "web-7d9c5b6f4-x2k9p"}, "alert/A/ns/web"},
		{"cronjob job's pod", map[string]string{"namespace": "ns", "pod": "backup-29012345-x2k9p"}, "alert/A/ns/backup"},
		{"statefulset pod", map[string]string{"namespace": "ns", "pod": "db-12"}, "alert/A/ns/db"},
		{"daemonset or job pod", map[string]string{"namespace": "ns", "pod": "agent-x2k9p"}, "alert/A/ns/agent"},
		{"pod without a generated suffix", map[string]string{"namespace": "ns", "pod": "static"}, "alert/A/ns/static"},
		{"suffix outside the safe alphabet", map[string]string{"namespace": "ns", "pod": "web-aeiou"}, "alert/A/ns/web-aeiou"},
		{"instance", map[string]string{"instance": "macmini0:9100", "job": "node-exporter"}, "alert/A/-/macmini0:9100"},
		{"scrape job", map[string]string{"namespace": "ns", "job": "gordon"}, "alert/A/ns/gordon"},
		{"node", map[string]string{"node": "macmini0"}, "alert/A/-/macmini0"},
		{"nothing", nil, "alert/A/-/-"},
	} {
		if got := CauseKey(Alert{Name: "A", Labels: c.labels}); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseCauseKey(t *testing.T) {
	name, ns, target, ok := ParseCauseKey("alert/HostDown/-/macmini0:9100")
	if !ok || name != "HostDown" || ns != "-" || target != "macmini0:9100" {
		t.Errorf("got %q %q %q %v", name, ns, target, ok)
	}
	for _, bad := range []string{"", "alert/", "pod/A/ns/x", "alert/A/ns", "alert/A/ns/x/y", "alert/A b/ns/x",
		"alert/A/Bad NS/x", "alert/A/ns/x`y"} {
		if _, _, _, ok := ParseCauseKey(bad); ok {
			t.Errorf("%q parsed, want refused", bad)
		}
	}
}
