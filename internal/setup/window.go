package setup

import (
	"fmt"
	"strings"
	"time"
)

// SetupWindowEnv names the variable that opens the first-run setup window (#1171).
const SetupWindowEnv = "NRCC_SETUP_WINDOW" //nolint:gosec // G101 variable name, not a credential.

// MaxWindow caps the window: a longer one would leave a fresh instance
// claimable for too long to still count as "right after the operator started it".
const MaxWindow = 24 * time.Hour

// ParseWindow parses NRCC_SETUP_WINDOW. Empty or "0" means off. Any other
// value must be a positive Go duration (for example "10m") no longer than MaxWindow.
func ParseWindow(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s=%q is not a duration such as 10m: %w", SetupWindowEnv, raw, err)
	}
	if d < time.Second || d > MaxWindow {
		return 0, fmt.Errorf("%s=%q must be between 1s and %s", SetupWindowEnv, raw, MaxWindow)
	}
	return d, nil
}
