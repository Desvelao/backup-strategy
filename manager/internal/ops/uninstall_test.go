package ops

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupmgr/internal/module"
	"backupmgr/internal/system"
)

func uninstall(t *testing.T, env *system.Env, name string) {
	t.Helper()
	p, err := BuildUninstall(env, loader(), load(t, name), InstallOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Execute(&bytes.Buffer{}, false); err != nil {
		t.Fatal(err)
	}
}

func TestUninstallRemovesOnlyThatModulesContribution(t *testing.T) {
	root := t.TempDir()
	env := &system.Env{Root: root, Cmd: fakeCmd{}, Out: &bytes.Buffer{}}
	for _, n := range []string{"docker-host", "syncthing"} {
		p, err := BuildInstall(env, loader(), load(t, n), InstallOptions{Force: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Execute(&bytes.Buffer{}, false); err != nil {
			t.Fatal(err)
		}
	}
	lay := module.Layout{Base: testBase}
	uninstall(t, env, "docker-host")

	prof := profileOf(t, root)
	if strings.Contains(prof, "docker-stop-containers.sh") || strings.Contains(prof, "- /etc") {
		t.Errorf("docker-host contribution left:\n%s", prof)
	}
	if !strings.Contains(prof, testBase+"/syncthing/data") {
		t.Errorf("syncthing contribution lost:\n%s", prof)
	}
	if _, err := os.Stat(filepath.Join(root, lay.InstalledMarker("docker-host"))); err == nil {
		t.Error("marker kept")
	}
	if _, err := os.Stat(filepath.Join(root, "/etc/systemd/system/resticprofile-backup.service.d")); err == nil {
		t.Error("docker.service dependency kept although no module needs it")
	}
	if _, err := os.Stat(filepath.Join(root, "/etc/systemd/system/resticprofile-backup.timer")); err != nil {
		t.Error("timer removed while a module remains")
	}
	// Module files stay.
	if _, err := os.Stat(filepath.Join(root, testBase+"/docker-host/scripts/cleanup.sh")); err != nil {
		t.Error("module files must be kept")
	}

	uninstall(t, env, "syncthing")
	for _, f := range []string{"/etc/systemd/system/resticprofile-backup.timer", "/etc/systemd/system/resticprofile-backup.service"} {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			t.Errorf("%s kept after the last module", f)
		}
	}
	if _, err := os.Stat(filepath.Join(root, lay.PasswordFile())); err != nil {
		t.Error("password must be kept")
	}
	if _, err := BuildUninstall(env, loader(), load(t, "syncthing"), InstallOptions{}); err == nil {
		t.Error("uninstalling a module twice must fail")
	}
}

func TestConfirm(t *testing.T) {
	ask := func(in string, interactive bool) (bool, error) {
		return (&Prompter{In: strings.NewReader(in), Out: &bytes.Buffer{}, Interactive: interactive}).Confirm("Proceed?")
	}
	for in, want := range map[string]bool{"y\n": true, "yes\n": true, "\n": false, "n\n": false, "what\n": false} {
		if got, err := ask(in, true); err != nil || got != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	if _, err := ask("", true); err != ErrAborted {
		t.Errorf("EOF: %v", err)
	}
	if _, err := ask("y\n", false); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("non-interactive: %v", err)
	}
}
