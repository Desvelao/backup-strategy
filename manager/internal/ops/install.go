// Package ops implements the commands: install, uninstall, status, run...
package ops

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path"
	"strings"

	"backupmgr/internal/module"
	"backupmgr/internal/plan"
	"backupmgr/internal/system"
)

const defaultResticprofile = "/usr/local/bin/resticprofile"

// InstallOptions control how existing files are treated.
type InstallOptions struct {
	// Force overwrites existing files that differ without asking, including
	// the profile. The password and the repository are never touched.
	Force bool
	// DryRun never asks: the plan only says that it would.
	DryRun bool
	// Prompt asks about each file that differs (unless Force or DryRun).
	Prompt *Prompter
	// Schedule is the timer's OnCalendar. Empty keeps the installed one.
	Schedule string
}

// InstalledModules loads the modules that are installed on this host.
func InstalledModules(env *system.Env, l module.Loader) ([]*module.Module, error) {
	var out []*module.Module
	lay := module.Layout{Base: l.Base}
	for _, name := range l.List() {
		if !env.Exists(lay.InstalledMarker(name)) {
			continue
		}
		m, err := l.Load(name)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// Installed reports whether a module has been installed on this host.
func Installed(env *system.Env, m *module.Module) bool {
	return env.Exists(m.Layout().InstalledMarker(m.Name))
}

func without(mods []*module.Module, name string) []*module.Module {
	var out []*module.Module
	for _, m := range mods {
		if m.Name != name {
			out = append(out, m)
		}
	}
	return out
}

// BuildInstall returns the ordered steps that install module m into the
// shared profile. All questions about existing files are asked here, before
// anything is changed; nothing else changes until the plan is executed.
func BuildInstall(env *system.Env, l module.Loader, m *module.Module, opt InstallOptions) (*plan.Plan, error) {
	p := &plan.Plan{}
	cmd := env.Cmd
	lay := m.Layout()

	installed, err := InstalledModules(env, l)
	if err != nil {
		return nil, err
	}
	target := append(without(installed, m.Name), m)

	var rerr error
	r := func(s string) string {
		out, err := m.Render(s)
		if err != nil && rerr == nil {
			rerr = err
		}
		return out
	}

	warnLegacy(env)

	// Preflight.
	for _, c := range append([]string{"restic", "resticprofile"}, m.Requires...) {
		c := r(c)
		found, lerr := cmd.LookPath(c)
		desc := "Found: " + c
		if lerr == nil {
			desc += " (" + found + ")"
		}
		p.Check(desc, func() error {
			if lerr != nil {
				return fmt.Errorf("required command not found: %s", c)
			}
			return nil
		})
	}
	for _, pre := range m.Preflight {
		pre := r(pre)
		p.Check("Preflight: "+pre, func() error {
			f := strings.Fields(pre)
			if len(f) == 0 {
				return nil
			}
			if _, err := cmd.Output(f[0], f[1:]...); err != nil {
				return fmt.Errorf("%q failed: %w", pre, err)
			}
			return nil
		})
	}

	// System user.
	if m.User != nil {
		name := r(m.User.Name)
		if _, err := cmd.Output("id", name); err == nil {
			p.Check("User "+name+" already exists", func() error { return nil })
		} else {
			args := []string{"--user-group", "--no-create-home", "--shell", "/usr/sbin/nologin", name}
			if m.User.System {
				args = append([]string{"--system"}, args...)
			}
			p.Add("Create user "+name, func() error { return env.Exec("useradd", args...) })
		}
	}

	// Directories. The module root is created 0700 unless the manifest lists it.
	root := m.Data["module_dir"]
	listed := false
	for _, d := range m.Dirs {
		if r(d.Path) == root {
			listed = true
		}
	}
	if !listed {
		p.Add(fmt.Sprintf("Create %s (0700)", root), func() error { return env.MkdirAll(root, 0o700) })
	}
	for _, d := range m.Dirs {
		dir, owner := r(d.Path), r(d.Owner)
		mode, err := module.ParseMode(d.Mode)
		if err != nil {
			return nil, err
		}
		p.Add(fmt.Sprintf("Create %s (%04o)", dir, mode), func() error { return env.MkdirAll(dir, mode) })
		if owner != "" {
			p.Add(fmt.Sprintf("Chown %s to %s", dir, owner), func() error {
				return env.Exec("chown", owner+":"+owner, dir)
			})
		}
	}
	repo, pw := lay.Repository(), lay.PasswordFile()
	for _, d := range []string{lay.Shared(), repo} {
		d := d
		p.Add(fmt.Sprintf("Create %s (0700)", d), func() error { return env.MkdirAll(d, 0o700) })
	}

	// Password.
	if env.Exists(pw) {
		p.Check("Restic password exists: "+pw, func() error { return nil })
	} else {
		p.Add("Generate restic password "+pw, func() error {
			buf := make([]byte, 48)
			if _, err := rand.Read(buf); err != nil {
				return err
			}
			if err := env.WriteFile(pw, []byte(base64.StdEncoding.EncodeToString(buf)+"\n"), 0o600); err != nil {
				return err
			}
			fmt.Fprintf(env.Out, "\033[1;33m[WARN]\033[0m Back up %s securely, off this host.\n", pw)
			return nil
		})
	}

	// Files: module files, profile, systemd units. The state is computed now,
	// so a dry run shows exactly what a real run does.
	arts, err := ModuleArtifacts(m)
	if err != nil {
		return nil, err
	}
	schedule := opt.Schedule
	if schedule == "" {
		schedule = CurrentSchedule(env)
	}
	shared, err := SharedArtifacts(env, lay, target, installed, schedule, opt.Schedule != "")
	if err != nil {
		return nil, err
	}
	if err := planArtifacts(p, env, append(arts, shared...), opt); err != nil {
		return nil, err
	}

	// Repository.
	if env.Exists(path.Join(repo, "config")) {
		p.Check("Restic repository already initialized: "+repo, func() error { return nil })
	} else {
		p.Add("Initialize restic repository "+repo, func() error {
			return env.Exec("restic", "--repo", repo, "--password-file", pw, "init")
		})
	}
	p.Add(fmt.Sprintf("Validate resticprofile configuration %s (%s.show)", lay.ProfileFile(), module.ProfileName), func() error {
		return env.Exec("resticprofile", "--config", lay.ProfileFile(), module.ProfileName+".show")
	})

	// systemd.
	p.Add("Reload systemd units in "+systemdDir+" (systemctl daemon-reload)", func() error { return env.Exec("systemctl", "daemon-reload") })

	if rerr != nil {
		return nil, rerr
	}
	return p, nil
}

// planArtifacts adds the steps writing arts. A file that differs is only
// overwritten after asking (or with Force), unless it is still exactly what the
// manager generated before: then the change is the expected update.
func planArtifacts(p *plan.Plan, env *system.Env, arts []Artifact, opt InstallOptions) error {
	for _, a := range arts {
		a := a
		st, cur, err := Compare(env, a)
		if err != nil {
			return err
		}
		write := func() error { return env.WriteFile(a.Path, a.Content, a.Mode) }
		switch {
		case st == Identical:
			p.Check(fmt.Sprintf("Unchanged %s (%s)", a.Path, a.Kind), func() error { return nil })
		case st == Missing:
			p.Add(fmt.Sprintf("Create %s (%s, %04o)", a.Path, a.Kind, a.Mode), write)
		case st == ContentDiffers && (a.Quiet || (a.Prev != nil && string(cur) == string(a.Prev))):
			p.Add(fmt.Sprintf("Update %s (%s)", a.Path, a.Kind), write)
		default:
			what := "differs from embedded"
			if st == ModeDiffers {
				what = fmt.Sprintf("mode -> %04o", a.Mode)
			}
			desc := fmt.Sprintf("Overwrite %s (%s, %s)", a.Path, a.Kind, what)
			switch {
			case opt.Force:
				p.Add(desc+" [--force]", write)
			case opt.DryRun:
				p.Add(desc+" [asks first, or pass --force]", write)
			case opt.Prompt == nil:
				return fmt.Errorf("%s differs from the embedded version: pass --force/-f to overwrite", a.Path)
			default:
				yes, err := opt.Prompt.Ask(a, st, cur)
				if err != nil {
					return err
				}
				if yes {
					p.Add(desc, write)
				} else {
					p.Check(fmt.Sprintf("Keep existing %s (%s, %s; declined, see the diff command)", a.Path, a.Kind, what),
						func() error { return nil })
				}
			}
		}
	}
	return nil
}

// warnLegacy mentions installs made before the single profile existed.
func warnLegacy(env *system.Env) {
	entries, err := os.ReadDir(env.Path(legacyEnvDir))
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".env") {
			fmt.Fprintf(env.Out, "\033[1;33m[WARN]\033[0m Per-module timers from an older version found in %s: "+
				"remove them with 'uninstall --legacy' (repositories are kept).\n", legacyEnvDir)
			return
		}
	}
}

// Summary is the text printed after a successful install.
func Summary(m *module.Module, bin string) (string, error) {
	notes, err := m.Render(m.PostInstall)
	if err != nil {
		return "", err
	}
	lay := m.Layout()
	return fmt.Sprintf(`
Setup complete for module: %[1]s

Configuration:  %[2]s
Repository:     %[3]s
Password:       %[4]s   (copy it off this host!)

Show the profile:      sudo %[6]s profile
Run a backup now:      sudo %[6]s run
Show status:           sudo %[6]s status
Enable the schedule:   sudo %[6]s enable      (timer %[5]s)

%[7]s`, m.Name, lay.ProfileFile(), lay.Repository(), lay.PasswordFile(), timerUnit, bin, notes), nil
}
