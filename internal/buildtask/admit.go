package buildtask

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
)

// ErrNotAdmitted refuses a template whose Task admission would refuse.
var ErrNotAdmitted = errors.New("image build task template not admitted")

// Admit refuses a template whose Task Hollingsworth's execution-profile
// admission would refuse, as far as Gordon's configurations tell: its
// kelos.spe.quebec/profile label names a profile the routing
// configuration's profiles list, its pod runs as that profile's
// ServiceAccount, and every Secret it references is granted by the
// dispatch configuration's common secrets or that profile's. Checked at
// startup, so a template no build could run fails the worker there.
func (t *Template) Admit(d dispatch.Config, profiles map[string]profile.Profile) error {
	obj, err := t.execute(SampleFields)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotAdmitted, err)
	}
	var task kelos.Task
	if err := json.Unmarshal(raw, &task); err != nil {
		return fmt.Errorf("%w: %v", ErrNotAdmitted, err)
	}
	name := task.Metadata.Labels[dispatch.ProfileLabel]
	prof, ok := profiles[name]
	if !ok {
		return fmt.Errorf("%w: label %s %q names no routing profile", ErrNotAdmitted, dispatch.ProfileLabel, name)
	}
	var account string
	if task.Spec.Worker != nil && task.Spec.Worker.PodOverrides != nil {
		account = task.Spec.Worker.PodOverrides.ServiceAccountName
	}
	if account != prof.ServiceAccount {
		return fmt.Errorf("%w: it runs as ServiceAccount %q, profile %s's is %q", ErrNotAdmitted, account, name,
			prof.ServiceAccount)
	}
	if err := d.AdmitProfile(task, name); err != nil {
		return fmt.Errorf("%w: %w", ErrNotAdmitted, err)
	}
	return nil
}
