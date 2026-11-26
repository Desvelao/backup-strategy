package ops

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"

	"backupmgr/internal/module"
	"backupmgr/internal/profile"
	"backupmgr/internal/render"
	"backupmgr/internal/system"
	"backupmgr/internal/units"
)

// Artifact is a file an install writes. Install and diff both work from this
// list, so they cannot disagree about what a module consists of.
type Artifact struct {
	Path    string // absolute path on the host (before any --root prefix)
	Content []byte
	Mode    os.FileMode
	Kind    string
	// Prev is what the manager generated before this change (nil if unknown).
	// A file still equal to Prev was never edited, so updating it needs no question.
	Prev []byte
	// Quiet updates the file without asking (the user asked for the change).
	Quiet bool
}

// ModuleArtifacts renders the files private to module m: its own files and
// the marker saying it is installed.
func ModuleArtifacts(m *module.Module) ([]Artifact, error) {
	var out []Artifact
	var rerr error
	r := func(s string) string {
		v, err := m.Render(s)
		if err != nil && rerr == nil {
			rerr = err
		}
		return v
	}

	for _, f := range m.Files {
		mode, err := module.ParseMode(f.Mode)
		if err != nil {
			return nil, err
		}
		dest := r(f.To)
		err = fs.WalkDir(m.FS, f.From, func(src string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, err := fs.ReadFile(m.FS, src)
			if err != nil {
				return err
			}
			rel := strings.TrimPrefix(src, f.From+"/")
			out = append(out, Artifact{
				Path: path.Join(dest, rel), Content: []byte(r(string(raw))), Mode: mode, Kind: "module file",
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	out = append(out, Artifact{
		Path: m.Layout().InstalledMarker(m.Name), Content: []byte("installed\n"), Mode: 0o600, Kind: "installed marker",
	})
	if rerr != nil {
		return nil, rerr
	}
	return out, nil
}

// SharedArtifacts renders what all installed modules share: the profile, the
// systemd units and the service dependencies. target is the module set after
// the change, prev the set before it. Nothing is rendered for an empty target.
// The restic password is not an artifact: it is random and secret.
func SharedArtifacts(env *system.Env, lay module.Layout, target, prev []*module.Module, schedule string, explicit bool) ([]Artifact, error) {
	if len(target) == 0 {
		return nil, nil
	}
	var out []Artifact
	prof, err := profile.Build(lay, target)
	if err != nil {
		return nil, err
	}
	var prevProf []byte
	if len(prev) > 0 {
		if prevProf, err = profile.Build(lay, prev); err != nil {
			return nil, err
		}
	}
	out = append(out, Artifact{Path: lay.ProfileFile(), Content: prof, Mode: 0o600, Kind: "profile", Prev: prevProf})

	rp := defaultResticprofile
	if found, err := env.Cmd.LookPath("resticprofile"); err == nil {
		rp = found
	}
	data := map[string]string{
		"resticprofile": rp, "config": lay.ProfileFile(), "profile": module.ProfileName, "calendar": schedule,
	}
	for _, unit := range []string{serviceUnit, timerUnit} {
		raw, err := fs.ReadFile(units.FS, unit)
		if err != nil {
			return nil, err
		}
		content, err := render.Render(unit, string(raw), data)
		if err != nil {
			return nil, err
		}
		a := Artifact{Path: path.Join(systemdDir, unit), Content: []byte(content), Mode: 0o644, Kind: "systemd unit"}
		if unit == timerUnit {
			a.Quiet = explicit
		}
		out = append(out, a)
	}
	if dep := dependencies(target); dep != nil {
		out = append(out, Artifact{
			Path: serviceDropIn(), Content: dep, Mode: 0o644, Kind: "systemd drop-in", Prev: dependencies(prev),
		})
	}
	return out, nil
}

// dependencies is the service drop-in requiring the units of all modules.
func dependencies(mods []*module.Module) []byte {
	var us []string
	for _, m := range mods {
		for _, u := range m.RequiresUnits {
			dup := false
			for _, e := range us {
				dup = dup || e == u
			}
			if !dup {
				us = append(us, u)
			}
		}
	}
	if len(us) == 0 {
		return nil
	}
	sort.Strings(us)
	j := strings.Join(us, " ")
	return []byte(fmt.Sprintf("[Unit]\nRequires=%s\nAfter=%s\n", j, j))
}

// CurrentSchedule is the OnCalendar of the installed timer, or the default.
func CurrentSchedule(env *system.Env) string {
	b, err := env.ReadFile(path.Join(systemdDir, timerUnit))
	if err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "OnCalendar="); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return DefaultSchedule
}

// State compares an artifact with the file currently on the host.
type State int

const (
	Missing State = iota
	Identical
	ContentDiffers
	ModeDiffers // same content, different permissions
)

// Compare returns the state and the current content (nil when missing).
func Compare(env *system.Env, a Artifact) (State, []byte, error) {
	cur, err := env.ReadFile(a.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return Missing, nil, nil
		}
		return Missing, nil, err
	}
	if string(cur) != string(a.Content) {
		return ContentDiffers, cur, nil
	}
	if st, err := os.Stat(env.Path(a.Path)); err == nil && st.Mode().Perm() != a.Mode {
		return ModeDiffers, cur, nil
	}
	return Identical, cur, nil
}
