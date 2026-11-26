package profile

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"backupmgr/internal/module"
)

const base = "/opt/t"

func mod(t *testing.T, name, manifest string) *module.Module {
	t.Helper()
	m, err := module.Loader{Trees: []fs.FS{fstest.MapFS{name + "/module.yaml": {Data: []byte(manifest)}}}, Base: base}.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMergeAndOrder(t *testing.T) {
	a := mod(t, "a", `name: a
backup: {source: [/a, /shared], tag: [ta]}
hooks:
  run-before: [{script: "<% .module_dir %>/stop.sh", order: 10}, {script: "<% .module_dir %>/late.sh", order: 50}]
  run-finally: [{script: "<% .module_dir %>/start.sh", order: 90}]
`)
	b := mod(t, "b", `name: b
backup: {source: [/b, /shared], exclude: [/b/tmp], files_from: ["<% .module_dir %>/list"]}
hooks:
  run-before: [{script: "<% .module_dir %>/dump.sh", order: 20}]
  run-finally: [{script: "<% .module_dir %>/clean.sh", order: 10}]
`)
	lay := module.Layout{Base: base}
	out, err := Build(lay, []*module.Module{b, a}) // input order must not matter
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	again, _ := Build(lay, []*module.Module{a, b})
	if s != string(again) {
		t.Fatal("output depends on module order")
	}
	if strings.Count(s, "- /shared") != 1 {
		t.Errorf("duplicate source:\n%s", s)
	}
	idx := func(sub string) int {
		i := strings.Index(s, sub)
		if i < 0 {
			t.Fatalf("missing %q:\n%s", sub, s)
		}
		return i
	}
	if !(idx("/a/stop.sh") < idx("/b/dump.sh") && idx("/b/dump.sh") < idx("/a/late.sh")) {
		t.Errorf("run-before not sorted by order:\n%s", s)
	}
	if !(idx("/b/clean.sh") < idx("/a/start.sh")) {
		t.Errorf("run-finally not sorted by order:\n%s", s)
	}
	for _, want := range []string{"version: \"1\"", "backup:", "- /b/tmp", "files-from:", "password-file: " + lay.PasswordFile(), "- " + lay.Repository()} {
		idx(want)
	}
	if strings.Contains(s, "run-after:") {
		t.Errorf("empty hook list written:\n%s", s)
	}
}
