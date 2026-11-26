package ops

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupmgr/internal/system"
)

// installed returns an env with docker-host installed and two files changed:
// a hook and the profile.
func installedAndEdited(t *testing.T) (*system.Env, string, string, string) {
	t.Helper()
	m := load(t, "docker-host")
	env, root := installUnderRoot(t, "docker-host")
	hook := m.Data["module_dir"] + "/scripts/cleanup.sh"
	prof := m.Data["profile_file"]
	for p, c := range map[string]string{hook: "#!/bin/sh\necho mine\n", prof: "custom: true\n"} {
		if err := os.WriteFile(filepath.Join(root, p), []byte(c), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return env, root, hook, prof
}

func runInstall(t *testing.T, env *system.Env, opt InstallOptions) (string, error) {
	t.Helper()
	m := load(t, "docker-host")
	var out bytes.Buffer
	env.Out = &out
	p, err := BuildInstall(env, loader(), m, opt)
	if err != nil {
		return out.String(), err
	}
	if err := p.Execute(&out, opt.DryRun); err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

func prompter(answers string, out *bytes.Buffer) *Prompter {
	return &Prompter{In: strings.NewReader(answers), Out: out, Interactive: true}
}

func read(t *testing.T, root, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, p))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallAnswersNoKeepsFiles(t *testing.T) {
	env, root, hook, prof := installedAndEdited(t)
	var q bytes.Buffer
	out, err := runInstall(t, env, InstallOptions{Prompt: prompter("n\n\n", &q)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, root, hook), "echo mine") || read(t, root, prof) != "custom: true\n" {
		t.Fatal("declined files were modified")
	}
	if !strings.Contains(q.String(), "Overwrite "+hook) || !strings.Contains(q.String(), "Overwrite "+prof) {
		t.Fatalf("prompt should name both files:\n%s", q.String())
	}
	if !strings.Contains(out, "Keep existing "+hook) || !strings.Contains(out, "declined") {
		t.Fatalf("output:\n%s", out)
	}
}

func TestInstallAnswersYes(t *testing.T) {
	env, root, hook, prof := installedAndEdited(t)
	var q bytes.Buffer
	if _, err := runInstall(t, env, InstallOptions{Prompt: prompter("y\nn\n", &q)}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read(t, root, hook), "echo mine") {
		t.Fatal("hook should have been overwritten")
	}
	if read(t, root, prof) != "custom: true\n" {
		t.Fatal("profile should have been kept")
	}
}

func TestInstallDiffThenAnswer(t *testing.T) {
	env, root, hook, _ := installedAndEdited(t)
	var q bytes.Buffer
	// d (show diff), y for the hook, n for the profile.
	if _, err := runInstall(t, env, InstallOptions{Prompt: prompter("d\ny\nn\n", &q)}); err != nil {
		t.Fatal(err)
	}
	got := q.String()
	for _, want := range []string{"--- " + hook + " (installed)", "-echo mine", "+echo \"==> Cleanup completed.\""} {
		if !strings.Contains(got, want) {
			t.Errorf("diff output lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(read(t, root, hook), "echo mine") {
		t.Fatal("hook should have been overwritten after the diff")
	}
}

func TestInstallAllRemaining(t *testing.T) {
	env, root, hook, prof := installedAndEdited(t)
	var q bytes.Buffer
	if _, err := runInstall(t, env, InstallOptions{Prompt: prompter("a\n", &q)}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read(t, root, hook), "echo mine") || read(t, root, prof) == "custom: true\n" {
		t.Fatal("'a' should overwrite every remaining file")
	}
	if strings.Count(q.String(), "[y]es") != 1 {
		t.Fatalf("asked more than once:\n%s", q.String())
	}
}

func TestInstallQuitChangesNothing(t *testing.T) {
	env, root, hook, prof := installedAndEdited(t)
	var q bytes.Buffer
	_, err := runInstall(t, env, InstallOptions{Prompt: prompter("q\n", &q)})
	if err != ErrAborted {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(read(t, root, hook), "echo mine") || read(t, root, prof) != "custom: true\n" {
		t.Fatal("quit must not change anything")
	}
}

func TestInstallEOFAborts(t *testing.T) {
	env, _, _, _ := installedAndEdited(t)
	var q bytes.Buffer
	if _, err := runInstall(t, env, InstallOptions{Prompt: prompter("", &q)}); err != ErrAborted {
		t.Fatalf("err = %v", err)
	}
}

func TestInstallInvalidAnswerAsksAgain(t *testing.T) {
	env, _, _, _ := installedAndEdited(t)
	var q bytes.Buffer
	if _, err := runInstall(t, env, InstallOptions{Prompt: prompter("what\nn\nn\n", &q)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(q.String(), "please answer") {
		t.Fatalf("no re-ask:\n%s", q.String())
	}
}

func TestInstallNonInteractiveNeedsForce(t *testing.T) {
	env, root, hook, _ := installedAndEdited(t)
	var q bytes.Buffer
	_, err := runInstall(t, env, InstallOptions{Prompt: &Prompter{In: strings.NewReader("y\n"), Out: &q, Interactive: false}})
	if err == nil || !strings.Contains(err.Error(), "--force") || !strings.Contains(err.Error(), "/opt/") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(read(t, root, hook), "echo mine") {
		t.Fatal("nothing may change when asking is impossible")
	}
	if _, err := runInstall(t, env, InstallOptions{}); err == nil {
		t.Fatal("no prompter and no force must fail")
	}
}

func TestInstallForceOverwritesWithoutAsking(t *testing.T) {
	env, root, hook, prof := installedAndEdited(t)
	var q bytes.Buffer
	out, err := runInstall(t, env, InstallOptions{Force: true, Prompt: prompter("", &q)})
	if err != nil {
		t.Fatal(err)
	}
	if q.Len() != 0 {
		t.Fatalf("--force must not ask:\n%s", q.String())
	}
	if strings.Contains(read(t, root, hook), "echo mine") || read(t, root, prof) == "custom: true\n" {
		t.Fatal("--force should overwrite the hook and the profile")
	}
	if !strings.Contains(out, "Overwrite "+hook) || !strings.Contains(out, "[--force]") {
		t.Fatalf("output:\n%s", out)
	}
}

func TestForceNeverTouchesPassword(t *testing.T) {
	m := load(t, "docker-host")
	env, root, _, _ := installedAndEdited(t)
	before := read(t, root, m.Data["password_file"])
	if _, err := runInstall(t, env, InstallOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if read(t, root, m.Data["password_file"]) != before {
		t.Fatal("password changed")
	}
}

func TestDryRunNeverAsks(t *testing.T) {
	env, root, hook, _ := installedAndEdited(t)
	var q bytes.Buffer
	out, err := runInstall(t, env, InstallOptions{DryRun: true, Prompt: prompter("", &q)})
	if err != nil {
		t.Fatal(err)
	}
	if q.Len() != 0 {
		t.Fatal("dry run asked a question")
	}
	if !strings.Contains(out, "Overwrite "+hook) || !strings.Contains(out, "asks first") {
		t.Fatalf("output:\n%s", out)
	}
	if !strings.Contains(read(t, root, hook), "echo mine") {
		t.Fatal("dry run changed a file")
	}
}

func TestModeOnlyDifferenceIsAsked(t *testing.T) {
	m := load(t, "docker-host")
	env, root := installUnderRoot(t, "docker-host")
	hook := m.Data["module_dir"] + "/scripts/cleanup.sh"
	if err := os.Chmod(filepath.Join(root, hook), 0o755); err != nil {
		t.Fatal(err)
	}
	var q bytes.Buffer
	if _, err := runInstall(t, env, InstallOptions{Prompt: prompter("d\ny\n", &q)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(q.String(), "mode differs") {
		t.Fatalf("prompt:\n%s", q.String())
	}
	st, _ := os.Stat(filepath.Join(root, hook))
	if st.Mode().Perm() != 0o700 {
		t.Fatalf("mode = %v", st.Mode().Perm())
	}
}

func TestNoQuestionWhenNothingDiffers(t *testing.T) {
	env, _ := installUnderRoot(t, "docker-host")
	var q bytes.Buffer
	if _, err := runInstall(t, env, InstallOptions{Prompt: &Prompter{In: strings.NewReader(""), Out: &q}}); err != nil {
		t.Fatalf("a second identical install must not need answers: %v", err)
	}
	if q.Len() != 0 {
		t.Fatalf("unexpected question:\n%s", q.String())
	}
}
