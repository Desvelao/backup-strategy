package module

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"backupmgr/modules"
)

const testBase = "/opt/test/modules"

func loader(trees ...fs.FS) Loader { return Loader{Trees: trees, Base: testBase} }

func TestEmbeddedModulesAreValid(t *testing.T) {
	s := loader(modules.FS)
	names := s.List()
	if len(names) < 2 {
		t.Fatalf("expected at least 2 modules, got %v", names)
	}
	for _, n := range names {
		m, err := s.Load(n)
		if err != nil {
			t.Errorf("%s: %v", n, err)
			continue
		}
		lay := Layout{Base: testBase}
		if m.Data["password_file"] != lay.PasswordFile() || m.Data["profile_file"] != lay.ProfileFile() ||
			m.Data["repository"] != lay.Repository() || m.Data["profile"] != ProfileName {
			t.Errorf("%s: shared paths not resolved: %v", n, m.Data)
		}
		if want := testBase + "/" + n; m.Data["module_dir"] != want {
			t.Errorf("%s: module_dir = %q, want %q", n, m.Data["module_dir"], want)
		}
	}
}

// Everything a module creates, writes or points at must live in its own
// directory, except a few well-known host locations.
func TestModulesStayInTheirDirectory(t *testing.T) {
	s := loader(modules.FS)
	for _, n := range s.List() {
		m, err := s.Load(n)
		if err != nil {
			t.Fatal(err)
		}
		dir := m.Data["module_dir"]
		var paths []string
		for _, d := range m.Dirs {
			p, _ := m.Render(d.Path)
			paths = append(paths, p)
		}
		for _, f := range m.Files {
			p, _ := m.Render(f.To)
			paths = append(paths, p)
		}
		for _, h := range m.Hooks.All() {
			p, _ := m.Render(h.Script)
			paths = append(paths, strings.Fields(p)[0])
		}
		for _, p := range paths {
			if p != dir && !strings.HasPrefix(p, dir+"/") {
				t.Errorf("%s: %s is outside %s", n, p, dir)
			}
		}
	}
}

// Modules are generic: no module may be tied to one use case.
func TestModulesAreGeneric(t *testing.T) {
	err := fs.WalkDir(modules.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		low := strings.ToLower(p)
		if d.IsDir() {
			for _, w := range []string{"android", "phone", "aegis"} {
				if strings.Contains(low, w) {
					t.Errorf("%s: use-case specific name", p)
				}
			}
			return nil
		}
		b, err := fs.ReadFile(modules.FS, p)
		if err != nil {
			return err
		}
		for _, w := range []string{"android", "phone", "aegis"} {
			if strings.Contains(low, w) || strings.Contains(strings.ToLower(string(b)), w) {
				t.Errorf("%s mentions %q", p, w)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBaseDirMustBeAbsolute(t *testing.T) {
	for _, base := range []string{"", "relative/dir"} {
		l := Loader{Trees: []fs.FS{modules.FS}, Base: base}
		if _, err := l.Load("docker-host"); err == nil {
			t.Errorf("base %q: expected error", base)
		}
	}
}

func TestInvalidManifests(t *testing.T) {
	cases := map[string]string{
		"unknown field":   "name: x\nbogus: 1\n",
		"name mismatch":   "name: y\n",
		"old schedule":    "name: x\nschedule: {on_calendar: daily}\n",
		"bad var":         "name: x\nbackup: {source: [\"<% .nope %>\"]}\n",
		"bad mode":        "name: x\ndirs: [{path: /d, mode: \"9\"}]\n",
		"hook outside":    "name: x\nhooks: {run-before: [{script: /usr/bin/true}]}\n",
		"hook sibling":    "name: x\nhooks: {run-before: [{script: \"<% .base_dir %>/other/a.sh\"}]}\n",
		"reserved var":    "name: x\nvars: {repository: /r}\n",
	}
	for name, manifest := range cases {
		fsys := fstest.MapFS{"x/module.yaml": {Data: []byte(manifest)}}
		if _, err := loader(fsys).Load("x"); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestSourceOrder(t *testing.T) {
	mk := func(tag string) fstest.MapFS {
		return fstest.MapFS{"x/module.yaml": {Data: []byte("name: x\nbackup: {tag: [" + tag + "]}\n")}}
	}
	m, err := loader(mk("first"), mk("second")).Load("x")
	if err != nil || m.Backup.Tag[0] != "first" {
		t.Fatalf("got %v %v", m, err)
	}
}

func TestHookInsideModuleIsValid(t *testing.T) {
	fsys := fstest.MapFS{"x/module.yaml": {Data: []byte(
		"name: x\nhooks: {run-finally: [{script: \"<% .module_dir %>/a.sh --flag\", order: 5}]}\n")}}
	if _, err := loader(fsys).Load("x"); err != nil {
		t.Fatal(err)
	}
}
