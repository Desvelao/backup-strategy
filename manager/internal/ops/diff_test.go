package ops

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"backupmgr/internal/module"
	"backupmgr/internal/system"
)

func installUnderRoot(t *testing.T, name string) (*system.Env, string) {
	t.Helper()
	root := t.TempDir()
	var out bytes.Buffer
	env := &system.Env{Root: root, Cmd: fakeCmd{}, Out: &out}
	p, err := BuildInstall(env, loader(), load(t, name), InstallOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Execute(&out, false); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return env, root
}

func TestArtifacts(t *testing.T) {
	for _, name := range names(t) {
		m := load(t, name)
		env := &system.Env{Root: t.TempDir(), Cmd: fakeCmd{}, Out: &bytes.Buffer{}}
		arts, err := ModuleArtifacts(m)
		if err != nil {
			t.Fatal(err)
		}
		shared, err := SharedArtifacts(env, m.Layout(), []*module.Module{m}, nil, DefaultSchedule, false)
		if err != nil {
			t.Fatal(err)
		}
		profiles, dropins := 0, 0
		for _, a := range append(arts, shared...) {
			if !strings.HasPrefix(a.Path, "/") {
				t.Errorf("%s: path not absolute: %s", name, a.Path)
			}
			if strings.Contains(string(a.Content), "<%") {
				t.Errorf("%s: unresolved placeholder in %s", name, a.Path)
			}
			switch a.Kind {
			case "profile":
				profiles++
			case "systemd drop-in":
				dropins++
			}
		}
		want := 0
		if len(m.RequiresUnits) > 0 {
			want = 1
		}
		if profiles != 1 || dropins != want {
			t.Errorf("%s: %d profiles, %d drop-ins, want 1 and %d", name, profiles, dropins, want)
		}
	}
}

func TestDiffBeforeAndAfterInstall(t *testing.T) {
	m := load(t, "docker-host")
	var out bytes.Buffer
	env := &system.Env{Root: t.TempDir(), Cmd: fakeCmd{}, Out: &out}
	res, err := Diff(env, m.Layout(), []*module.Module{m}, DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Missing == 0 || res.Identical != 0 || res.Clean() {
		t.Fatalf("not installed: %+v", res)
	}
	if !strings.Contains(out.String(), "not installed") {
		t.Fatalf("output:\n%s", out.String())
	}

	env, _ = installUnderRoot(t, "docker-host")
	out.Reset()
	env.Out = &out
	res, err = Diff(env, m.Layout(), []*module.Module{m}, DiffOptions{All: true})
	if err != nil || !res.Clean() || res.Identical == 0 {
		t.Fatalf("after install: %+v %v\n%s", res, err, out.String())
	}
	if !strings.Contains(out.String(), "identical /opt/") {
		t.Fatalf("--all should list identical files:\n%s", out.String())
	}
}

func TestDiffShowsChanges(t *testing.T) {
	m := load(t, "docker-host")
	env, root := installUnderRoot(t, "docker-host")
	hook := m.Data["module_dir"] + "/scripts/cleanup.sh"
	prof := m.Data["profile_file"]
	hostHook := filepath.Join(root, hook)

	b, _ := os.ReadFile(hostHook)
	if err := os.WriteFile(hostHook, []byte(strings.Replace(string(b), "Cleanup completed", "Cleanup finished", 1)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, prof), []byte("custom: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "/etc/systemd/system/resticprofile-backup.timer")); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	env.Out = &out
	res, err := Diff(env, m.Layout(), []*module.Module{m}, DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Differ != 2 || res.Missing != 1 {
		t.Fatalf("%+v\n%s", res, out.String())
	}
	got := out.String()
	for _, want := range []string{
		"--- " + hook + " (installed)", "+++ " + hook + " (embedded)",
		"-echo \"==> Cleanup finished.\"", "+echo \"==> Cleanup completed.\"",
		"--- " + prof + " (installed)", "-custom: true",
		"missing    /etc/systemd/system/resticprofile-backup.timer",
		"2 differ, 1 missing,",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\033[") {
		t.Error("color used although disabled")
	}
}

func TestDiffModeOnly(t *testing.T) {
	m := load(t, "docker-host")
	env, root := installUnderRoot(t, "docker-host")
	if err := os.Chmod(filepath.Join(root, m.Data["module_dir"], "scripts/cleanup.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env.Out = &out
	res, _ := Diff(env, m.Layout(), []*module.Module{m}, DiffOptions{})
	if res.Differ != 1 || !strings.Contains(out.String(), "mode differs") {
		t.Fatalf("%+v\n%s", res, out.String())
	}
}

func TestInstallStateLabels(t *testing.T) {
	m := load(t, "docker-host")
	env, root := installUnderRoot(t, "docker-host")
	hook := m.Data["module_dir"] + "/scripts/cleanup.sh"
	if err := os.WriteFile(filepath.Join(root, hook), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, m.Data["profile_file"]), []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env.Out = &out
	p, err := BuildInstall(env, loader(), m, InstallOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Execute(&out, true); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"Overwrite " + hook,
		"Unchanged " + m.Data["module_dir"] + "/scripts/dump-databases.sh",
		"Overwrite " + m.Data["profile_file"],
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// A fresh install says Create.
	out.Reset()
	fresh := &system.Env{Root: t.TempDir(), Cmd: fakeCmd{}, Out: &out}
	p, _ = BuildInstall(fresh, loader(), m, InstallOptions{DryRun: true})
	_ = p.Execute(&out, true)
	if !strings.Contains(out.String(), "Create "+hook) {
		t.Errorf("fresh install should create %s:\n%s", hook, out.String())
	}
}

// Every plan step that talks about a file, repository or configuration must
// show an absolute path, in dry runs and real runs alike (same description).
func TestPlanStepsShowPaths(t *testing.T) {
	topic := regexp.MustCompile(`(?i)password|profile|repository|configuration|unit|environment|drop-in|systemd`)
	abs := regexp.MustCompile(`(^|[ (:])/[A-Za-z0-9_.@-]+`)
	for _, name := range names(t) {
		env := &system.Env{Root: t.TempDir(), Cmd: fakeCmd{}, Out: &bytes.Buffer{}}
		p, err := BuildInstall(env, loader(), load(t, name), InstallOptions{DryRun: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range p.Steps {
			if topic.MatchString(s.Desc) && !abs.MatchString(s.Desc) {
				t.Errorf("%s: step without a path: %q", name, s.Desc)
			}
		}
	}
}

func TestCommandsShowPaths(t *testing.T) {
	m := load(t, "syncthing")
	var out bytes.Buffer
	env := &system.Env{Root: t.TempDir(), Cmd: fakeCmd{}, Out: &out}

	lay := m.Layout()
	if err := os.MkdirAll(filepath.Join(env.Root, lay.Shared()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.Root, lay.ProfileFile()), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Run(env, lay); err != nil {
		t.Fatal(err)
	}
	if err := Restore(env, lay, "/restore/here", []string{"/some/path"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		lay.ProfileFile(), lay.Repository(), lay.PasswordFile(), "/restore/here", "/some/path",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	out.Reset()
	_ = Status(env, lay, nil)
	if !strings.Contains(out.String(), "no module installed") {
		t.Errorf("status: %s", out.String())
	}
}
