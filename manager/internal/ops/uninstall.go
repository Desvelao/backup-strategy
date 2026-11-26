package ops

import (
	"fmt"
	"os"
	"path"
	"strings"

	"backupmgr/internal/module"
	"backupmgr/internal/plan"
	"backupmgr/internal/system"
)

// BuildUninstall returns the steps removing module m from the shared profile.
// Its hooks leave the profile; the module's files, the repository and the
// password are kept. With the last module the timer and units go too.
func BuildUninstall(env *system.Env, l module.Loader, m *module.Module, opt InstallOptions) (*plan.Plan, error) {
	p := &plan.Plan{}
	lay := m.Layout()
	installed, err := InstalledModules(env, l)
	if err != nil {
		return nil, err
	}
	if !Installed(env, m) {
		return nil, fmt.Errorf("module %s is not installed", m.Name)
	}
	rest := without(installed, m.Name)

	marker := lay.InstalledMarker(m.Name)
	p.Add("Remove "+marker+" (module files are kept)", func() error { return env.Remove(marker) })

	if len(rest) > 0 {
		arts, err := SharedArtifacts(env, lay, rest, installed, CurrentSchedule(env), false)
		if err != nil {
			return nil, err
		}
		// Only the profile and the drop-in depend on the module set.
		var changed []Artifact
		for _, a := range arts {
			if a.Kind == "profile" || a.Kind == "systemd drop-in" {
				changed = append(changed, a)
			}
		}
		if err := planArtifacts(p, env, changed, opt); err != nil {
			return nil, err
		}
		if dependencies(rest) == nil && env.Exists(serviceDropIn()) {
			p.Add("Remove "+serviceDropIn(), func() error { return removeDropIn(env) })
		}
	} else {
		p.Add("Disable and stop "+timerUnit, func() error {
			_ = env.Exec("systemctl", "disable", "--now", timerUnit) // not enabled is fine
			return nil
		})
		for _, u := range []string{path.Join(systemdDir, timerUnit), path.Join(systemdDir, serviceUnit)} {
			u := u
			p.Add("Remove "+u, func() error { return env.Remove(u) })
		}
		p.Add("Remove "+serviceDropIn(), func() error { return removeDropIn(env) })
		p.Add(fmt.Sprintf("Keep %s, %s, %s", lay.Repository(), lay.PasswordFile(), lay.ProfileFile()),
			func() error { return nil })
	}
	p.Add("Reload systemd units (systemctl daemon-reload)", func() error { return env.Exec("systemctl", "daemon-reload") })
	return p, nil
}

func removeDropIn(env *system.Env) error {
	if err := env.Remove(serviceDropIn()); err != nil {
		return err
	}
	return env.Remove(path.Dir(serviceDropIn()))
}

// BuildUninstallLegacy removes the per-module timers of the versions before
// the single profile: env files, drop-ins and template units. Repositories and
// profiles are kept.
func BuildUninstallLegacy(env *system.Env) (*plan.Plan, error) {
	p := &plan.Plan{}
	entries, err := os.ReadDir(env.Path(legacyEnvDir))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	found := false
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".env")
		if !ok {
			continue
		}
		found = true
		timer := legacyPrefix + name + ".timer"
		service := legacyPrefix + name + ".service"
		p.Add("Disable and stop "+timer, func() error {
			_ = env.Exec("systemctl", "disable", "--now", timer)
			return nil
		})
		for _, f := range []string{
			path.Join(legacyEnvDir, e.Name()),
			path.Join(systemdDir, timer+".d"), path.Join(systemdDir, service+".d"),
		} {
			f := f
			p.Add("Remove "+f, func() error { return env.Remove(f) })
		}
	}
	if !found {
		return nil, fmt.Errorf("no legacy per-module install found in %s", legacyEnvDir)
	}
	for _, u := range []string{"service", "timer"} {
		f := path.Join(systemdDir, legacyPrefix+"."+u)
		p.Add("Remove "+f, func() error { return env.Remove(f) })
	}
	p.Add("Reload systemd units (systemctl daemon-reload)", func() error { return env.Exec("systemctl", "daemon-reload") })
	return p, nil
}
