// Package systemd centralizes systemctl interactions used by both the CLI and
// TUI. All callers should go through this package so that mode detection,
// argument construction, and error formatting stay consistent.
package systemd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const Unit = "mihomo"

// Mode describes which systemd instance hosts the mihomo unit.
type Mode int

const (
	ModeUnknown Mode = iota
	ModeUser
	ModeSystem
)

func (m Mode) String() string {
	switch m {
	case ModeUser:
		return "user"
	case ModeSystem:
		return "system"
	default:
		return "unknown"
	}
}

// IsUser reports whether the mode is user; ModeUnknown returns false.
func (m Mode) IsUser() bool { return m == ModeUser }

// SystemUnitPath is the path of the system-mode unit file.
const SystemUnitPath = "/etc/systemd/system/mihomo.service"

// UserUnitPath returns the path of the user-mode unit file for the current user.
func UserUnitPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "systemd", "user", "mihomo.service")
}

// UserUnitDir returns the directory holding the user-mode unit file.
func UserUnitDir() string {
	return filepath.Dir(UserUnitPath())
}

// UnitPath returns the unit file path for the given mode.
func UnitPath(m Mode) string {
	if m.IsUser() {
		return UserUnitPath()
	}
	return SystemUnitPath
}

// UnitExists reports whether a unit file is on disk for the given mode.
func UnitExists(m Mode) bool {
	if m == ModeUnknown {
		return false
	}
	_, err := os.Stat(UnitPath(m))
	return err == nil
}

// Available reports whether systemctl is on PATH.
func Available() bool {
	_, err := exec.LookPath("systemctl")
	return err == nil
}

// Args returns systemctl arguments with --user prepended for user mode.
func Args(m Mode, args ...string) []string {
	if m.IsUser() {
		return append([]string{"--user"}, args...)
	}
	return args
}

// IsActive reports whether the mihomo unit is active in the given mode.
// Returns false if systemctl exit code is non-zero.
func IsActive(m Mode) bool {
	if m == ModeUnknown {
		return false
	}
	return exec.Command("systemctl", Args(m, "is-active", Unit)...).Run() == nil
}

// ActiveStatus runs `systemctl is-active`, returning the literal status string
// reported on stdout (e.g. "active", "inactive", "failed"). The bool tells
// whether a unit file exists for the mode (so an empty status from a missing
// unit can be distinguished from a real "inactive").
func ActiveStatus(m Mode) (status string, unitOK bool) {
	if !UnitExists(m) {
		return "", false
	}
	out, _ := exec.Command("systemctl", Args(m, "is-active", Unit)...).Output()
	return strings.TrimSpace(string(out)), true
}

// IsEnabled reports whether the mihomo unit is enabled in the given mode.
func IsEnabled(m Mode) bool {
	if m == ModeUnknown {
		return false
	}
	out, _ := exec.Command("systemctl", Args(m, "is-enabled", Unit)...).Output()
	return strings.TrimSpace(string(out)) == "enabled"
}

// EnabledStatus returns the verbatim is-enabled output for the mode.
func EnabledStatus(m Mode) (status string, err error) {
	out, e := exec.Command("systemctl", Args(m, "is-enabled", Unit)...).Output()
	return strings.TrimSpace(string(out)), e
}

// DetectMode picks the active mode by preference:
//  1. whichever instance reports the unit as active
//  2. whichever has a unit file on disk
//  3. fallback (typically the user's config preference)
//
// fallback is consulted only when neither file exists or both do.
func DetectMode(fallback Mode) Mode {
	if IsActive(ModeUser) {
		return ModeUser
	}
	if IsActive(ModeSystem) {
		return ModeSystem
	}
	userExists := UnitExists(ModeUser)
	systemExists := UnitExists(ModeSystem)
	switch {
	case userExists && !systemExists:
		return ModeUser
	case systemExists && !userExists:
		return ModeSystem
	}
	if fallback == ModeUnknown {
		return ModeUser
	}
	return fallback
}

// ActiveMode returns the mode currently running, or ModeUnknown if neither
// instance reports active.
func ActiveMode() Mode {
	if IsActive(ModeUser) {
		return ModeUser
	}
	if IsActive(ModeSystem) {
		return ModeSystem
	}
	return ModeUnknown
}

// Run executes `systemctl [--user] <action> mihomo` and returns a formatted
// error containing systemctl's stderr on failure.
func Run(m Mode, action string) error {
	out, err := exec.Command("systemctl", Args(m, action, Unit)...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("systemctl %s: %w", action, err)
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

// RestartActive restarts mihomo in whichever mode is currently active.
// Returns (false, nil) if neither instance is active.
func RestartActive() (restarted bool, err error) {
	m := ActiveMode()
	if m == ModeUnknown {
		return false, nil
	}
	if err := Run(m, "restart"); err != nil {
		return true, err
	}
	return true, nil
}

// DaemonReload runs `systemctl [--user] daemon-reload`.
func DaemonReload(m Mode) error {
	out, err := exec.Command("systemctl", Args(m, "daemon-reload")...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("daemon-reload: %w", err)
		}
		return fmt.Errorf("daemon-reload: %s", msg)
	}
	return nil
}
