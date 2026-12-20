package profile

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ValidateRunners refuses a runner whose arch_images names an empty or
// padded architecture or an empty image, or whose accounts are invalid
// (validateAccounts). Runners are checked in key order, so
// the error reported is stable.
func (c Config) ValidateRunners() error {
	for _, name := range slices.Sorted(maps.Keys(c.Runners)) {
		images := c.Runners[name].ArchImages
		for _, arch := range slices.Sorted(maps.Keys(images)) {
			if strings.TrimSpace(arch) == "" {
				return fmt.Errorf("runners: %s: arch_images contains an empty architecture", name)
			}
			if strings.TrimSpace(arch) != arch {
				return fmt.Errorf("runners: %s: arch_images architecture %q has leading or trailing whitespace", name, arch)
			}
			if strings.TrimSpace(images[arch]) == "" {
				return fmt.Errorf("runners: %s: arch_images %q has an empty image", name, arch)
			}
		}
		if err := validateAccounts(name, c.Runners[name]); err != nil {
			return err
		}
	}
	return nil
}
