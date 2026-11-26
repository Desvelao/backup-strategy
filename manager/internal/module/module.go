// Package module loads and validates backup module manifests.
package module

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"backupmgr/internal/render"
)

const (
	ManifestFile = "module.yaml"
	// ProfileName is the single resticprofile profile all modules contribute to.
	ProfileName = "backup"
	// SharedDirName holds what all modules share (profile, repository,
	// password). It starts with a dot so it can never collide with a module.
	SharedDirName = ".shared"
)

// Layout resolves the paths shared by all modules under a base directory.
type Layout struct{ Base string }

func (l Layout) Shared() string       { return path.Join(l.Base, SharedDirName) }
func (l Layout) Repository() string   { return path.Join(l.Shared(), "repository") }
func (l Layout) PasswordFile() string { return path.Join(l.Shared(), "password") }
func (l Layout) ProfileFile() string  { return path.Join(l.Shared(), "profiles.yaml") }
func (l Layout) ModuleDir(name string) string {
	return path.Join(l.Base, name)
}

// InstalledMarker is the file whose presence means the module is installed.
func (l Layout) InstalledMarker(name string) string {
	return path.Join(l.ModuleDir(name), ".installed")
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

type User struct {
	Name   string `yaml:"name"`
	System bool   `yaml:"system"`
}

type Dir struct {
	Path  string `yaml:"path"`
	Mode  string `yaml:"mode"`
	Owner string `yaml:"owner"`
}

type File struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
	Mode string `yaml:"mode"`
}

// Backup is what a module adds to the shared profile's backup section.
type Backup struct {
	Source    []string `yaml:"source"`
	FilesFrom []string `yaml:"files_from"` // files listing paths, read by restic at backup time
	Exclude   []string `yaml:"exclude"`
	Tag       []string `yaml:"tag"`
}

// Hook is a script run by resticprofile. Hooks of all installed modules are
// merged and sorted by Order (then by module name).
type Hook struct {
	Script string `yaml:"script"` // command line; the program must be inside the module directory
	Order  int    `yaml:"order"`
}

// Hooks maps the resticprofile backup hook names to scripts.
type Hooks struct {
	RunBefore    []Hook `yaml:"run-before"`
	RunAfter     []Hook `yaml:"run-after"`
	RunAfterFail []Hook `yaml:"run-after-fail"`
	RunFinally   []Hook `yaml:"run-finally"`
}

func (h Hooks) All() []Hook {
	var out []Hook
	for _, l := range [][]Hook{h.RunBefore, h.RunAfter, h.RunAfterFail, h.RunFinally} {
		out = append(out, l...)
	}
	return out
}

type Manifest struct {
	Name         string            `yaml:"name"`
	Description  string            `yaml:"description"`
	Vars         map[string]string `yaml:"vars"`
	Requires     []string          `yaml:"requires"`
	Preflight    []string          `yaml:"preflight"`
	User         *User             `yaml:"user"`
	Dirs         []Dir             `yaml:"dirs"`
	Files        []File            `yaml:"files"`
	Backup        Backup   `yaml:"backup"`
	Hooks         Hooks    `yaml:"hooks"`
	RequiresUnits []string `yaml:"requires_units"`
	Containers   []string          `yaml:"containers"`
	PostInstall  string            `yaml:"post_install"`
}

// Module is a manifest plus its files and fully resolved template data.
type Module struct {
	Manifest
	FS   fs.FS             // rooted at the module directory
	Data map[string]string // resolved template variables
}

// Layout returns the shared paths of the base directory this module is loaded for.
func (m *Module) Layout() Layout { return Layout{Base: m.Data["base_dir"]} }

// Render expands a templated string with the module data.
func (m *Module) Render(s string) (string, error) {
	return render.Render(m.Name, s, m.Data)
}

// ParseMode parses an octal mode such as "0750".
func ParseMode(s string) (os.FileMode, error) {
	v, err := strconv.ParseUint(s, 8, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid mode %q", s)
	}
	return os.FileMode(v), nil
}

// Loader finds modules in an ordered list of trees (first match wins) and
// resolves their paths under Base (the directory holding one subdirectory per
// installed module).
type Loader struct {
	Trees []fs.FS
	Base  string
}

func (l Loader) List() []string {
	seen := map[string]bool{}
	for _, src := range l.Trees {
		entries, err := fs.ReadDir(src, ".")
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if _, err := fs.Stat(src, path.Join(e.Name(), ManifestFile)); err == nil {
				seen[e.Name()] = true
			}
		}
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (l Loader) Load(name string) (*Module, error) {
	if !nameRe.MatchString(name) {
		return nil, fmt.Errorf("invalid module name %q", name)
	}
	if l.Base == "" || !path.IsAbs(l.Base) {
		return nil, fmt.Errorf("base directory %q must be an absolute path (build with BASE_DIR or pass --base-dir)", l.Base)
	}
	for _, src := range l.Trees {
		raw, err := fs.ReadFile(src, path.Join(name, ManifestFile))
		if err != nil {
			continue
		}
		sub, err := fs.Sub(src, name)
		if err != nil {
			return nil, err
		}
		return parse(name, l.Base, raw, sub)
	}
	return nil, fmt.Errorf("module %q not found (available: %v)", name, l.List())
}

func parse(name, base string, raw []byte, fsys fs.FS) (*Module, error) {
	var mf Manifest
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&mf); err != nil {
		return nil, fmt.Errorf("module %s: %w", name, err)
	}
	if mf.Name != name {
		return nil, fmt.Errorf("module %s: name %q does not match its directory", name, mf.Name)
	}

	lay := Layout{Base: path.Clean(base)}
	data := map[string]string{
		"name":          mf.Name,
		"base_dir":      lay.Base,
		"module_dir":    lay.ModuleDir(mf.Name),
		"shared_dir":    lay.Shared(),
		"profile":       ProfileName,
		"repository":    lay.Repository(),
		"password_file": lay.PasswordFile(),
		"profile_file":  lay.ProfileFile(),
	}
	for k, v := range mf.Vars {
		if _, dup := data[k]; dup {
			return nil, fmt.Errorf("module %s: var %q is reserved", name, k)
		}
		data[k] = v
	}
	resolved, err := render.Resolve(data)
	if err != nil {
		return nil, fmt.Errorf("module %s: %w", name, err)
	}
	m := &Module{Manifest: mf, FS: fsys, Data: resolved}
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("module %s: %w", name, err)
	}
	return m, nil
}

// validate renders every templated field, so errors surface at load time.
func (m *Module) validate() error {
	strs := []string{m.PostInstall}
	strs = append(strs, m.Requires...)
	strs = append(strs, m.Preflight...)
	if m.User != nil {
		if m.User.Name == "" {
			return fmt.Errorf("user.name is required")
		}
		strs = append(strs, m.User.Name)
	}
	for _, d := range m.Dirs {
		if _, err := ParseMode(d.Mode); err != nil {
			return fmt.Errorf("dir %s: %w", d.Path, err)
		}
		strs = append(strs, d.Path, d.Owner)
	}
	for _, f := range m.Files {
		if _, err := ParseMode(f.Mode); err != nil {
			return fmt.Errorf("files %s: %w", f.From, err)
		}
		if st, err := fs.Stat(m.FS, f.From); err != nil || !st.IsDir() {
			return fmt.Errorf("files: %q is not a directory of the module", f.From)
		}
		strs = append(strs, f.To)
	}
	for _, s := range strs {
		if _, err := m.Render(s); err != nil {
			return err
		}
	}
	return m.validateContribution()
}

// validateContribution renders the profile contribution and checks that hook
// programs live inside the module directory.
func (m *Module) validateContribution() error {
	for _, l := range [][]string{m.Backup.Source, m.Backup.FilesFrom, m.Backup.Exclude, m.Backup.Tag, m.RequiresUnits} {
		for _, s := range l {
			if _, err := m.Render(s); err != nil {
				return err
			}
		}
	}
	dir := m.Data["module_dir"] + "/"
	for _, h := range m.Hooks.All() {
		s, err := m.Render(h.Script)
		if err != nil {
			return err
		}
		f := strings.Fields(s)
		if len(f) == 0 || !strings.HasPrefix(f[0], dir) {
			return fmt.Errorf("hook %q must run a script inside %s", h.Script, dir)
		}
	}
	return nil
}
