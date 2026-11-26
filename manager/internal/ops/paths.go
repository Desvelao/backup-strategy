package ops

import "path"

const (
	systemdDir = "/etc/systemd/system"
	unitName   = "resticprofile-backup"

	// DefaultSchedule is used when no --schedule was ever given.
	DefaultSchedule = "*-*-* 02:00:00"

	// Legacy (per-module template units, before the single profile).
	legacyEnvDir = "/etc/resticprofile"
	legacyPrefix = "resticprofile-backup@"
)

const (
	serviceUnit = unitName + ".service"
	timerUnit   = unitName + ".timer"
)

func serviceDropIn() string {
	return path.Join(systemdDir, serviceUnit+".d", "dependencies.conf")
}
