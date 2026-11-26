package ops

import (
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"backupmgr/internal/module"
	"backupmgr/internal/profile"
	"backupmgr/internal/restic"
	"backupmgr/internal/system"
)

// Profile returns the profile generated from the installed modules.
func Profile(lay module.Layout, mods []*module.Module) ([]byte, error) {
	return profile.Build(lay, mods)
}

// Run performs a backup followed by retention, like the systemd service does.
func Run(env *system.Env, lay module.Layout) error {
	cfg := lay.ProfileFile()
	if !env.Exists(cfg) {
		return fmt.Errorf("%s not found: install a module first", cfg)
	}
	fmt.Fprintf(env.Out, "Config: %s  profile: %s  repository: %s\n", cfg, module.ProfileName, lay.Repository())
	if err := env.Cmd.Run("resticprofile", "--config", cfg, module.ProfileName+".backup"); err != nil {
		return err
	}
	return env.Cmd.Run("resticprofile", "--config", cfg, module.ProfileName+".forget")
}

// Restore restores the latest snapshot (optionally only some paths).
func Restore(env *system.Env, lay module.Layout, target string, include []string) error {
	fmt.Fprintf(env.Out, "Repository: %s  password file: %s  target: %s\n",
		lay.Repository(), lay.PasswordFile(), target)
	for _, inc := range include {
		fmt.Fprintf(env.Out, "Include: %s\n", inc)
	}
	args := append(restic.RepoArgs(lay.Repository(), lay.PasswordFile()),
		"restore", "latest", "--target", target)
	for _, inc := range include {
		args = append(args, "--include", inc)
	}
	return env.Cmd.Run("restic", args...)
}

// Status prints the installed modules, the last snapshot and the timer state.
func Status(env *system.Env, lay module.Layout, mods []*module.Module) error {
	out := env.Out
	if len(mods) == 0 {
		fmt.Fprintln(out, "no module installed")
		return nil
	}
	names := make([]string, len(mods))
	for i, m := range mods {
		names[i] = m.Name
	}
	fmt.Fprintf(out, "modules:    %s\n  config:     %s\n  repository: %s\n",
		strings.Join(names, ", "), lay.ProfileFile(), lay.Repository())
	snaps, err := restic.Snapshots(env.Cmd, lay.Repository(), lay.PasswordFile())
	switch {
	case err != nil:
		fmt.Fprintf(out, "  snapshots: error: %v\n", err)
	case len(snaps) == 0:
		fmt.Fprintln(out, "  snapshots: none yet")
	default:
		last := snaps[len(snaps)-1]
		fmt.Fprintf(out, "  snapshots: %d, last %s (%s ago) id %s paths %s\n", len(snaps),
			last.Time.Local().Format("2006-01-02 15:04"), time.Since(last.Time).Round(time.Minute),
			last.ID, strings.Join(last.Paths, ","))
	}
	show := func(unit string, props ...string) {
		args := []string{"show", unit}
		for _, p := range props {
			args = append(args, "-p", p)
		}
		b, err := env.Cmd.Output("systemctl", args...)
		if err != nil {
			fmt.Fprintf(out, "  %s: unavailable (%v)\n", unit, err)
			return
		}
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			fmt.Fprintf(out, "  %s: %s\n", unit, line)
		}
	}
	show(timerUnit, "ActiveState", "NextElapseUSecRealtime")
	show(serviceUnit, "Result", "ExecMainExitTimestamp")
	return nil
}

// Doctor checks the installation. It returns an error if a check fails.
func Doctor(env *system.Env, lay module.Layout, mods []*module.Module) error {
	out := env.Out
	failed := 0
	check := func(desc string, err error) {
		if err != nil {
			failed++
			fmt.Fprintf(out, "  \033[1;31mFAIL\033[0m %s: %v\n", desc, err)
			return
		}
		fmt.Fprintf(out, "  \033[1;32m ok \033[0m %s\n", desc)
	}
	if len(mods) == 0 {
		fmt.Fprintln(out, "no module installed")
		return nil
	}

	cmds := []string{"restic", "resticprofile"}
	for _, m := range mods {
		for _, c := range m.Requires {
			c, _ = m.Render(c)
			cmds = append(cmds, c)
		}
	}
	seen := map[string]bool{}
	for _, c := range cmds {
		if seen[c] {
			continue
		}
		seen[c] = true
		_, err := env.Cmd.LookPath(c)
		check("command "+c, err)
	}
	pw := lay.PasswordFile()
	if st, err := os.Stat(env.Path(pw)); err != nil {
		check("password file "+pw, err)
	} else if st.Mode().Perm()&0o077 != 0 {
		check("password file "+pw, fmt.Errorf("mode %04o, expected 0600", st.Mode().Perm()))
	} else {
		check("password file "+pw, nil)
	}
	for _, f := range []string{lay.ProfileFile(), path.Join(lay.Repository(), "config"), path.Join(systemdDir, timerUnit)} {
		var err error
		if !env.Exists(f) {
			err = fmt.Errorf("missing")
		}
		check(f, err)
	}
	if _, err := env.Cmd.Output("systemctl", "is-enabled", timerUnit); err != nil {
		check("timer "+timerUnit+" enabled", fmt.Errorf("not enabled (enable it with the enable command)"))
	} else {
		check("timer "+timerUnit+" enabled", nil)
	}
	for _, m := range mods {
		for _, h := range m.Hooks.All() {
			s, _ := m.Render(h.Script)
			f := strings.Fields(s)[0]
			var err error
			if st, serr := os.Stat(env.Path(f)); serr != nil {
				err = serr
			} else if st.Mode().Perm()&0o100 == 0 {
				err = fmt.Errorf("not executable")
			}
			check(m.Name+" hook "+f, err)
		}
		for _, c := range m.Containers {
			b, err := env.Cmd.Output("docker", "inspect", "-f", "{{.State.Running}}", c)
			if err == nil && strings.TrimSpace(string(b)) != "true" {
				err = fmt.Errorf("container %s is not running", c)
			}
			check(m.Name+" container "+c, err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d check(s) failed", failed)
	}
	return nil
}

// Enable starts the timer and enables it at boot; Disable undoes it.
func Enable(env *system.Env) error  { return env.Exec("systemctl", "enable", "--now", timerUnit) }
func Disable(env *system.Env) error { return env.Exec("systemctl", "disable", "--now", timerUnit) }
