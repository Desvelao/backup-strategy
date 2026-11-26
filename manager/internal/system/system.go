// Package system wraps everything that touches the host: files, commands.
// All absolute paths are resolved under Env.Root, so an install can be
// rehearsed in a scratch directory.
package system

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// Commander runs external programs. Tests replace it with a fake.
type Commander interface {
	// Run executes a command, streaming its output.
	Run(name string, args ...string) error
	// Output executes a command and returns its stdout.
	Output(name string, args ...string) ([]byte, error)
	LookPath(name string) (string, error)
}

type ExecCommander struct {
	Stdout io.Writer
	Stderr io.Writer
}

func (c ExecCommander) Run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = c.Stdout, c.Stderr, os.Stdin
	return cmd.Run()
}

func (c ExecCommander) Output(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).Output()
}

func (c ExecCommander) LookPath(name string) (string, error) { return exec.LookPath(name) }

type Env struct {
	// Root prefixes every path. When set, commands that change the system
	// (useradd, chown, systemctl, restic init...) are skipped.
	Root string
	Cmd  Commander
	Out  io.Writer
}

func (e *Env) Path(p string) string {
	if e.Root == "" {
		return p
	}
	return filepath.Join(e.Root, p)
}

func (e *Env) Exists(p string) bool {
	_, err := os.Stat(e.Path(p))
	return err == nil
}

func (e *Env) MkdirAll(p string, mode os.FileMode) error {
	full := e.Path(p)
	if err := os.MkdirAll(full, mode); err != nil {
		return err
	}
	return os.Chmod(full, mode)
}

func (e *Env) WriteFile(p string, data []byte, mode os.FileMode) error {
	full := e.Path(p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(full, data, mode); err != nil {
		return err
	}
	return os.Chmod(full, mode)
}

func (e *Env) ReadFile(p string) ([]byte, error) { return os.ReadFile(e.Path(p)) }

func (e *Env) Remove(p string) error {
	err := os.RemoveAll(e.Path(p))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Exec runs a state-changing command, unless Root is set.
func (e *Env) Exec(name string, args ...string) error {
	if e.Root != "" {
		fmt.Fprintf(e.Out, "         (skipped under --root) %s %v\n", name, args)
		return nil
	}
	return e.Cmd.Run(name, args...)
}
