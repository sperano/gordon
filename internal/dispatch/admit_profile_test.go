package dispatch_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
)

func secretVolumeTask(secret string) kelos.Task {
	return kelos.Task{Spec: kelos.Spec{Worker: &kelos.Worker{Type: "opencode", PodOverrides: &kelos.PodOverrides{
		Volumes: []json.RawMessage{json.RawMessage(`{"name":"v","secret":{"secretName":"` + secret + `"}}`)}}}}}
}

func TestAdmitProfile(t *testing.T) {
	cfg := dispatch.Config{CommonSecrets: []string{"common"},
		Profiles: map[string]dispatch.ProfileSpec{"runner": {Secrets: []string{"own"}}, "other": {Secrets: []string{"theirs"}}}}
	for name, c := range map[string]struct {
		task    kelos.Task
		profile string
		want    string
	}{
		"own secret":       {secretVolumeTask("own"), "runner", ""},
		"common secret":    {secretVolumeTask("common"), "runner", ""},
		"another's secret": {secretVolumeTask("theirs"), "runner", `profile "runner" does not grant [theirs]`},
		"unknown profile":  {secretVolumeTask("own"), "none", `unknown execution profile "none"`},
		"no worker":        {kelos.Task{}, "runner", "no spec.worker"},
	} {
		err := cfg.AdmitProfile(c.task, c.profile)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: AdmitProfile = %v, want admitted", name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: AdmitProfile = %v, want %q", name, err, c.want)
		}
	}
	if err := cfg.AdmitProfile(kelos.Task{}, "none"); !errors.Is(err, dispatch.ErrUnknownProfile) {
		t.Errorf("AdmitProfile of an unknown profile = %v, want ErrUnknownProfile", err)
	}
}
