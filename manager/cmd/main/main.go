// Command main manages restic + resticprofile backup modules embedded in the
// binary. The program name shown in messages is taken from os.Args[0].
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"backupmgr/internal/module"
	"backupmgr/internal/ops"
	"backupmgr/internal/plan"
	"backupmgr/internal/system"
	"backupmgr/modules"
)

// Set at build time with -ldflags "-X main.version=..." and
// "-X main.baseDir=...". baseDir is the directory holding one subdirectory
// per module; --base-dir overrides it.
var (
	version = "dev"
	baseDir = ""
)

var prog = filepath.Base(os.Args[0])

type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func usage(w io.Writer) {
	fmt.Fprintf(w, `Usage: %[1]s <command> [options]

All installed modules share one resticprofile profile, one repository and one timer.
Installing or removing a module adds or removes its sources and its pre/post scripts.

Commands:
  list                         List modules and whether they are installed
  install <module>             Add a module (--dry-run, --force/-f, --yes/-y, --schedule CAL, --root DIR)
  uninstall <module>           Remove a module from the profile; keeps files, repository and password
                               (--yes/-y, --force/-f, --dry-run; --legacy removes old per-module timers)
  profile                      Print the profile generated from the installed modules
  enable | disable             Start/stop the timer (systemctl enable --now / disable --now)
  status                       Installed modules, last snapshot and systemd state
  run                          Run a backup and apply retention now
  restore                      Restore the latest snapshot (--target DIR, --include PATH)
  doctor                       Check the installation (commands, files, hooks, timer, containers)
  diff                         Show how installed files differ from the embedded ones (--all, --no-color)
  new-module <name>            Scaffold a module directory (--dir DIR)
  version                      Print the version

Common options:
  --modules-dir DIR            Use modules from DIR (taking precedence over the embedded ones)
  --base-dir DIR               Where modules are installed, one subdirectory each (built-in default: %[2]s)
  --root DIR                   Operate on a directory tree instead of /; system commands are skipped
`, prog, baseDir)
}

func main() {
	if len(os.Args) < 2 || os.Args[1] == "-h" || os.Args[1] == "--help" || os.Args[1] == "help" {
		usage(os.Stdout)
		return
	}
	if err := run(os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", prog, err)
		os.Exit(1)
	}
}

// parse accepts flags before and after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

type common struct {
	modulesDir string
	baseDir    string
	root       string
	dry        bool
}

func newFlags(name string, c *common, dry bool) *flag.FlagSet {
	fs := flag.NewFlagSet(prog+" "+name, flag.ContinueOnError)
	fs.StringVar(&c.modulesDir, "modules-dir", "", "extra modules directory")
	fs.StringVar(&c.baseDir, "base-dir", baseDir, "directory holding one subdirectory per installed module")
	fs.StringVar(&c.root, "root", "", "operate under this directory")
	if dry {
		fs.BoolVar(&c.dry, "dry-run", false, "show what would be done")
	}
	return fs
}

func (c *common) sources() module.Loader {
	l := module.Loader{Base: c.baseDir}
	if c.modulesDir != "" {
		l.Trees = append(l.Trees, os.DirFS(c.modulesDir))
	}
	l.Trees = append(l.Trees, modules.FS)
	return l
}

func (c *common) env() *system.Env {
	return &system.Env{
		Root: c.root,
		Out:  os.Stdout,
		Cmd:  system.ExecCommander{Stdout: os.Stdout, Stderr: os.Stderr},
	}
}

func needArgs(pos []string, n int, what string) error {
	if len(pos) != n {
		return fmt.Errorf("expected %s", what)
	}
	return nil
}

func (c *common) prompter() *ops.Prompter {
	return &ops.Prompter{In: os.Stdin, Out: os.Stdout,
		Interactive: ops.IsTerminal(os.Stdin), Color: isTerminal(os.Stdout)}
}

// apply describes the plan and, unless yes or a dry run, asks before executing it.
func (c *common) apply(p *plan.Plan, what string, yes bool, pr *ops.Prompter) (bool, error) {
	if c.dry {
		return true, p.Execute(os.Stdout, true)
	}
	fmt.Printf("\n%s will:\n", what)
	p.Describe(os.Stdout)
	if !yes {
		ok, err := pr.Confirm("\nProceed?")
		if err != nil {
			return false, err
		}
		if !ok {
			fmt.Println("Aborted, nothing was changed.")
			return false, nil
		}
	}
	return true, p.Execute(os.Stdout, false)
}

func run(cmd string, args []string) error {
	var c common
	var yes, force bool
	rootCheck := func(what string) error {
		if !c.dry && c.root == "" && os.Geteuid() != 0 {
			return fmt.Errorf("%s must be run as root (or use --dry-run / --root)", what)
		}
		return nil
	}
	switch cmd {
	case "version":
		fmt.Println(version)
		return nil

	case "list":
		fs := newFlags(cmd, &c, false)
		if _, err := parse(fs, args); err != nil {
			return err
		}
		env := c.env()
		for _, name := range c.sources().List() {
			m, err := c.sources().Load(name)
			if err != nil {
				fmt.Printf("%-20s invalid: %v\n", name, err)
				continue
			}
			state := "not installed"
			if ops.Installed(env, m) {
				state = "installed"
			}
			fmt.Printf("%-20s %-14s %s\n", name, state, m.Description)
		}
		return nil

	case "install", "uninstall":
		var schedule string
		var legacy bool
		fs := newFlags(cmd, &c, true)
		fs.BoolVar(&force, "force", false, "overwrite existing files that differ without asking")
		fs.BoolVar(&force, "f", false, "shorthand for --force")
		fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
		fs.BoolVar(&yes, "y", false, "shorthand for --yes")
		if cmd == "install" {
			fs.StringVar(&schedule, "schedule", "", "timer OnCalendar (default: keep the installed one, else "+ops.DefaultSchedule+")")
		} else {
			fs.BoolVar(&legacy, "legacy", false, "remove per-module timers of older versions instead of a module")
		}
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := rootCheck(cmd); err != nil {
			return err
		}
		env := c.env()
		pr := c.prompter()
		opt := ops.InstallOptions{Force: force, DryRun: c.dry, Schedule: schedule}
		if !force && !c.dry {
			opt.Prompt = pr
		}
		if legacy {
			p, err := ops.BuildUninstallLegacy(env)
			if err != nil {
				return err
			}
			_, err = c.apply(p, "Removing the legacy install", yes, pr)
			return err
		}
		if err := needArgs(pos, 1, "<module>"); err != nil {
			return err
		}
		m, err := c.sources().Load(pos[0])
		if err != nil {
			return err
		}
		var p *plan.Plan
		if cmd == "install" {
			p, err = ops.BuildInstall(env, c.sources(), m, opt)
		} else {
			p, err = ops.BuildUninstall(env, c.sources(), m, opt)
		}
		if err != nil {
			return err
		}
		done, err := c.apply(p, strings.ToUpper(cmd[:1])+cmd[1:]+"ing "+m.Name, yes, pr)
		if err != nil || !done {
			return err
		}
		if c.dry {
			fmt.Println("\nDRY-RUN completed. No changes were made.")
			return nil
		}
		if cmd == "install" {
			s, err := ops.Summary(m, prog)
			if err != nil {
				return err
			}
			fmt.Print(s)
		}
		return nil

	case "new-module":
		var dir string
		fs := newFlags(cmd, &c, false)
		fs.StringVar(&dir, "dir", ".", "parent directory of the new module")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := needArgs(pos, 1, "<name>"); err != nil {
			return err
		}
		return scaffold(dir, pos[0])
	}

	// Commands on the installed set.
	var target string
	var include stringList
	var all, noColor bool
	fs := newFlags(cmd, &c, false)
	if cmd == "diff" {
		fs.BoolVar(&all, "all", false, "also list identical files")
		fs.BoolVar(&noColor, "no-color", false, "never colorize output")
	}
	if cmd == "restore" {
		fs.StringVar(&target, "target", "/var/tmp/backup-restore", "restore directory")
		fs.Var(&include, "include", "only restore this path (repeatable)")
	}
	switch cmd {
	case "status", "run", "restore", "doctor", "diff", "profile", "enable", "disable":
	default:
		usage(os.Stderr)
		return fmt.Errorf("unknown command %q", cmd)
	}
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := needArgs(pos, 0, "no arguments"); err != nil {
		return err
	}
	env := c.env()
	src := c.sources()
	lay := module.Layout{Base: c.baseDir}
	mods, err := ops.InstalledModules(env, src)
	if err != nil {
		return err
	}
	switch cmd {
	case "status":
		return ops.Status(env, lay, mods)
	case "doctor":
		return ops.Doctor(env, lay, mods)
	case "run":
		return ops.Run(env, lay)
	case "restore":
		return ops.Restore(env, lay, target, include)
	case "enable":
		return ops.Enable(env)
	case "disable":
		return ops.Disable(env)
	case "profile":
		b, err := ops.Profile(lay, mods)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(b)
		return err
	case "diff":
		res, err := ops.Diff(env, lay, mods, ops.DiffOptions{All: all, Color: !noColor && isTerminal(os.Stdout)})
		if err == nil && !res.Clean() {
			err = errors.New("installed files differ from the embedded modules")
		}
		return err
	}
	return nil
}

func scaffold(dir, name string) error {
	m := filepath.Join(dir, name)
	if _, err := os.Stat(m); err == nil {
		return fmt.Errorf("%s already exists", m)
	}
	if err := os.MkdirAll(m, 0o755); err != nil {
		return err
	}
	manifest := fmt.Sprintf(`name: %[1]s
description: TODO what this module backs up.

# Extra variables usable as <%% .name %%> in this file and in templates.
# Always available: name, base_dir, module_dir, shared_dir, profile, repository,
# password_file, profile_file.
vars: {}

requires: []
preflight: []

dirs:
  - {path: "<%% .module_dir %%>", mode: "0700"}

# files:
#   - {from: hooks, to: "<%% .module_dir %%>/scripts", mode: "0700"}

# What this module adds to the shared profile's backup section.
backup:
  source:
    - "/path/to/back/up"
  # exclude: []
  # tag: [%[1]s]

# Scripts run by resticprofile around the backup, sorted by order across all
# modules. Each must run a script inside <%% .module_dir %%>.
# hooks:
#   run-before:  [{script: "<%% .module_dir %%>/scripts/before.sh", order: 20}]
#   run-after:   []
#   run-after-fail: []
#   run-finally: [{script: "<%% .module_dir %%>/scripts/after.sh", order: 20}]

# systemd units that must run first (merged across modules).
# requires_units: [docker.service]

post_install: |
  TODO notes printed after install.
`, name)
	if err := os.WriteFile(filepath.Join(m, module.ManifestFile), []byte(manifest), 0o644); err != nil {
		return err
	}
	fmt.Printf("Created %s (use it with --modules-dir %s)\n", m, dir)
	return nil
}

func isTerminal(f *os.File) bool { return ops.IsTerminal(f) }
