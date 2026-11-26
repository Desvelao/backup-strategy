package ops

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// ErrAborted is returned when the user quits an interactive install. Nothing
// has been changed at that point: all questions are asked before any step runs.
var ErrAborted = errors.New("aborted, nothing was changed")

// Prompter asks whether an existing file may be overwritten.
type Prompter struct {
	In          io.Reader
	Out         io.Writer
	Interactive bool // false: asking is impossible (no terminal)
	Color       bool

	reader *bufio.Reader
	all    bool
}

// Ask returns true to overwrite a. cur is the installed content.
func (p *Prompter) Ask(a Artifact, st State, cur []byte) (bool, error) {
	if p.all {
		return true, nil
	}
	if !p.Interactive {
		return false, fmt.Errorf("%s differs from the embedded version and cannot ask (not a terminal): "+
			"run interactively or pass --force/-f to overwrite (see the diff command)", a.Path)
	}
	if p.reader == nil {
		p.reader = bufio.NewReader(p.In)
	}
	why := "differs from embedded"
	if st == ModeDiffers {
		why = fmt.Sprintf("mode differs, embedded %04o", a.Mode)
	}
	if a.Kind == "profile" {
		why += "; your own configuration"
	}
	for {
		fmt.Fprintf(p.Out, "%s %s (%s, %s)\n  [y]es / [n]o (default) / [d]iff / [a]ll remaining / [q]uit: ",
			paint(p.Color, "1;33", "Overwrite"), a.Path, a.Kind, why)
		line, err := p.reader.ReadString('\n')
		if err != nil && line == "" {
			fmt.Fprintln(p.Out)
			return false, ErrAborted
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			return true, nil
		case "", "n", "no":
			return false, nil
		case "a", "all":
			p.all = true
			return true, nil
		case "q", "quit":
			return false, ErrAborted
		case "d", "diff":
			if st == ModeDiffers {
				fmt.Fprintf(p.Out, "  same content; installed mode differs from %04o\n", a.Mode)
			} else {
				writeDiff(p.Out, a, cur, p.Color)
			}
		default:
			fmt.Fprintln(p.Out, "  please answer y, n, d, a or q")
		}
	}
}

// Confirm asks whether to proceed. Without a terminal it fails: the caller
// must pass --yes.
func (p *Prompter) Confirm(question string) (bool, error) {
	if !p.Interactive {
		return false, fmt.Errorf("cannot ask for confirmation (not a terminal): pass --yes/-y to proceed")
	}
	if p.reader == nil {
		p.reader = bufio.NewReader(p.In)
	}
	fmt.Fprintf(p.Out, "%s [y/N]: ", question)
	line, err := p.reader.ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(p.Out)
		return false, ErrAborted
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

// IsTerminal reports whether f is a terminal (not just a character device
// such as /dev/null). Linux only, like the rest of the tool.
func IsTerminal(f *os.File) bool {
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TCGETS), uintptr(unsafe.Pointer(&t)))
	return errno == 0
}
