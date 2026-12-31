package db

import (
	"fmt"
	"strings"
)

// Global sandbox egress modes stored in settings under SettingSandboxEgressMode.
const (
	SettingSandboxEgressMode = "sandbox_egress_mode"

	EgressModeAllowAll  = "allow_all"  // every public host/IP, private and metadata denied
	EgressModeScopeOnly = "scope_only" // only operator-approved scope and research sources
	EgressModeDenyAll   = "deny_all"   // refuse every target
)

// NormalizeEgressMode validates a mode string, returning "" when unknown.
func NormalizeEgressMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case EgressModeAllowAll:
		return EgressModeAllowAll
	case EgressModeScopeOnly:
		return EgressModeScopeOnly
	case EgressModeDenyAll:
		return EgressModeDenyAll
	default:
		return ""
	}
}

// EgressMode returns the global sandbox egress mode. Unset or invalid values
// read as allow_all, the default since migration 0032.
func (d *DB) EgressMode() string {
	v, ok, _ := d.GetSetting(SettingSandboxEgressMode)
	if !ok {
		return EgressModeAllowAll
	}
	if mode := NormalizeEgressMode(v); mode != "" {
		return mode
	}
	return EgressModeAllowAll
}

// SetEgressMode stores the global sandbox egress mode and syncs the per-task
// egress_allow_all switch so already-created tasks follow the new default:
// allow_all turns the switch on, scope_only and deny_all turn it off. Running
// tasks pick the change up on their next sandbox call, which recreates the
// per-task egress proxy. A per-task toggle can still override the mode until
// the global mode is changed again.
func (d *DB) SetEgressMode(raw string) error {
	mode := NormalizeEgressMode(raw)
	if mode == "" {
		return fmt.Errorf("invalid sandbox egress mode %q (want %s, %s or %s)",
			raw, EgressModeAllowAll, EgressModeScopeOnly, EgressModeDenyAll)
	}
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
INSERT INTO settings(key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, SettingSandboxEgressMode, mode); err != nil {
		return err
	}
	allowAll := mode == EgressModeAllowAll
	if _, err := tx.Exec(`UPDATE tasks SET egress_allow_all = $1 WHERE egress_allow_all <> $1`, allowAll); err != nil {
		return err
	}
	return tx.Commit()
}
