package ops

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupmgr/internal/module"
	"backupmgr/internal/system"
	"backupmgr/modules"
)

const testBase = "/opt/test/modules"

type fakeCmd struct{ missing map[string]bool }

func (f fakeCmd) Run(string, ...string) error { return nil }
func (f fakeCmd) Output(name string, args ...string) ([]byte, error) {
	if name == "id" {
		return nil, errors.New("no such user")
	}
	return nil, nil
}
func (f fakeCmd) LookPath(n string) (string, error) {
	if f.missing[n] {
		return "", errors.New("not found")
	}
	return "/usr/bin/" + n, nil
}

func loader() module.Loader { return module.Loader{Trees: []fs.FS{modules.FS}, Base: testBase} }

func load(t *testing.T, name string) *module.Module {
	t.Helper()
	m, err := loader().Load(name)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func names(t *testing.T) []string {
	n := module.Loader{Trees: []fs.FS{modules.FS}, Base: testBase}.List()
	if len(n) < 2 {
		t.Fatalf("expected embedded modules, got %v", n)
	}
	return n
}

func TestDryRunWritesNothing(t *testing.T) {
	for _, name := range names(t) {
		root := t.TempDir()
		var out bytes.Buffer
		env := &system.Env{Root: root, Cmd: fakeCmd{}, Out: &out}
		p, err := BuildInstall(env, loader(), load(t, name), InstallOptions{DryRun: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Execute(&out, true); err != nil {
			t.Fatal(err)
		}
		entries, _ := os.ReadDir(root)
		if len(entries) != 0 {
			t.Fatalf("%s: dry run created files under root: %v", name, entries)
		}
		if !strings.Contains(out.String(), "DRY-RUN") {
			t.Fatalf("%s: no dry-run output", name)
		}
	}
}

func TestInstallUnderRootIsIdempotent(t *testing.T) {
	root := t.TempDir()
	in := func(p string) string { return filepath.Join(root, p) }
	install := func(name string, quiet bool) {
		var out bytes.Buffer
		env := &system.Env{Root: root, Cmd: fakeCmd{}, Out: &out}
		p, err := BuildInstall(env, loader(), load(t, name), InstallOptions{Prompt: &Prompter{In: strings.NewReader(strings.Repeat("n\n", 50)), Out: &out, Interactive: true}})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Execute(&out, false); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out.String())
		}
		if quiet && strings.Contains(out.String(), "Overwrite") {
			t.Fatalf("%s: unexpected question:\n%s", name, out.String())
		}
	}
	lay := module.Layout{Base: testBase}
	install("docker-host", true)
	install("syncthing", true)

	pw, err := os.ReadFile(in(lay.PasswordFile()))
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(in(lay.PasswordFile()))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("password mode %v", st.Mode().Perm())
	}
	prof, err := os.ReadFile(in(lay.ProfileFile()))
	if err != nil {
		t.Fatal(err)
	}
	// One profile with both modules merged; the second install updated the
	// profile of the first without asking.
	for _, want := range []string{"backup:", lay.Repository(), "/etc", testBase + "/syncthing/data", "docker-stop-containers.sh"} {
		if !strings.Contains(string(prof), want) {
			t.Fatalf("profile lacks %q:\n%s", want, prof)
		}
	}
	if strings.Contains(string(prof), "<%") {
		t.Fatalf("placeholder left:\n%s", prof)
	}
	for _, f := range []string{
		"/etc/systemd/system/resticprofile-backup.service",
		"/etc/systemd/system/resticprofile-backup.timer",
		"/etc/systemd/system/resticprofile-backup.service.d/dependencies.conf",
		lay.InstalledMarker("docker-host"), lay.InstalledMarker("syncthing"),
	} {
		if _, err := os.Stat(in(f)); err != nil {
			t.Fatal(err)
		}
	}
	svc, _ := os.ReadFile(in("/etc/systemd/system/resticprofile-backup.service"))
	if !strings.Contains(string(svc), "ExecStart=/usr/bin/resticprofile --config "+lay.ProfileFile()+" backup.backup") {
		t.Fatalf("service unit not rendered:\n%s", svc)
	}
	tm, _ := os.ReadFile(in("/etc/systemd/system/resticprofile-backup.timer"))
	if !strings.Contains(string(tm), "OnCalendar="+DefaultSchedule) {
		t.Fatalf("timer: %s", tm)
	}

	// Reinstall keeps the password and a hand-edited profile.
	if err := os.WriteFile(in(lay.ProfileFile()), []byte("custom"), 0o600); err != nil {
		t.Fatal(err)
	}
	install("docker-host", false)
	pw2, _ := os.ReadFile(in(lay.PasswordFile()))
	prof2, _ := os.ReadFile(in(lay.ProfileFile()))
	if string(pw) != string(pw2) || string(prof2) != "custom" {
		t.Fatal("second install overwrote existing files")
	}
}

func TestScheduleIsKeptAndChangedOnRequest(t *testing.T) {
	root := t.TempDir()
	var out bytes.Buffer
	env := &system.Env{Root: root, Cmd: fakeCmd{}, Out: &out}
	install := func(name, sched string) {
		p, err := BuildInstall(env, loader(), load(t, name), InstallOptions{Schedule: sched,
			Prompt: &Prompter{In: strings.NewReader(""), Out: &out}})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Execute(&out, false); err != nil {
			t.Fatal(err)
		}
	}
	install("files", "*-*-* 05:00:00")
	install("syncthing", "") // keeps the installed schedule, without asking
	if got := CurrentSchedule(env); got != "*-*-* 05:00:00" {
		t.Fatalf("schedule = %q", got)
	}
	install("syncthing", "weekly") // explicit: changes without asking
	if got := CurrentSchedule(env); got != "weekly" {
		t.Fatalf("schedule = %q", got)
	}
}

func TestInstalledFilesHaveNoPlaceholders(t *testing.T) {
	for _, name := range names(t) {
		root := t.TempDir()
		var out bytes.Buffer
		env := &system.Env{Root: root, Cmd: fakeCmd{}, Out: &out}
		p, err := BuildInstall(env, loader(), load(t, name), InstallOptions{Force: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Execute(&out, false); err != nil {
			t.Fatal(err)
		}
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			b, _ := os.ReadFile(path)
			if strings.Contains(string(b), "<%") {
				t.Errorf("%s: unresolved placeholder in %s", name, path)
			}
			return nil
		})
	}
}

func TestMissingCommandFailsRealRunWarnsDryRun(t *testing.T) {
	m := load(t, "docker-host")
	env := &system.Env{Root: t.TempDir(), Cmd: fakeCmd{missing: map[string]bool{"restic": true}}, Out: &bytes.Buffer{}}
	p, err := BuildInstall(env, loader(), m, InstallOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := p.Execute(&out, true); err != nil {
		t.Fatalf("dry-run should only warn: %v", err)
	}
	if !strings.Contains(out.String(), "WARN") {
		t.Fatal("expected a warning")
	}
	if err := p.Execute(&out, false); err == nil {
		t.Fatal("real run must fail when restic is missing")
	}
}
