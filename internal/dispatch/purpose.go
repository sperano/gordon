package dispatch

import (
	"fmt"
	"strings"
)

// MaxPurposeBytes bounds a variant's purpose: one line an agent reads
// in list_agents' answer.
const MaxPurposeBytes = 200

// validatePurpose refuses a variant purpose that is not one line of at
// most MaxPurposeBytes; "" (no purpose) is valid.
func validatePurpose(purpose string) error {
	switch {
	case strings.ContainsAny(purpose, "\r\n"):
		return fmt.Errorf("purpose is more than one line")
	case len(purpose) > MaxPurposeBytes:
		return fmt.Errorf("purpose is %d bytes, at most %d", len(purpose), MaxPurposeBytes)
	case strings.TrimSpace(purpose) != purpose:
		return fmt.Errorf("purpose %q has leading or trailing whitespace", purpose)
	}
	return nil
}
