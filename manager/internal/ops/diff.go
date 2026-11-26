package ops

import (
	"fmt"
	"io"
	"strings"

	"backupmgr/internal/diff"
	"backupmgr/internal/module"
	"backupmgr/internal/system"
)

// DiffOptions control the diff output.
type DiffOptions struct {
	All   bool // also list identical files
	Color bool
}

// DiffResult counts the artifacts by state.
type DiffResult struct {
	Identical, Differ, Missing int
}

// Clean reports whether the host matches the embedded module exactly.
func (r DiffResult) Clean() bool { return r.Differ == 0 && r.Missing == 0 }

// Diff compares every file the installed modules consist of with the file
// on the host and prints the differences as unified diffs.
func Diff(env *system.Env, lay module.Layout, mods []*module.Module, opt DiffOptions) (DiffResult, error) {
	var res DiffResult
	out := env.Out
	if len(mods) == 0 {
		fmt.Fprintln(out, "no module installed")
		return res, nil
	}
	var arts []Artifact
	for _, m := range mods {
		a, err := ModuleArtifacts(m)
		if err != nil {
			return res, err
		}
		arts = append(arts, a...)
	}
	shared, err := SharedArtifacts(env, lay, mods, nil, CurrentSchedule(env), false)
	if err != nil {
		return res, err
	}
	arts = append(arts, shared...)
	paint := func(code, s string) string { return paint(opt.Color, code, s) }

	fmt.Fprintln(out, "== embedded vs installed")
	for _, a := range arts {
		st, cur, err := Compare(env, a)
		if err != nil {
			return res, err
		}
		switch st {
		case Identical:
			res.Identical++
			if opt.All {
				fmt.Fprintf(out, "%s %s (%s)\n", paint("32", "identical"), a.Path, a.Kind)
			}
		case Missing:
			res.Missing++
			fmt.Fprintf(out, "%s    %s (%s, not installed)\n", paint("33", "missing"), a.Path, a.Kind)
		case ModeDiffers:
			res.Differ++
			fmt.Fprintf(out, "%s  %s (%s): same content, mode differs, embedded %04o\n",
				paint("31", "differs"), a.Path, a.Kind, a.Mode)
		case ContentDiffers:
			res.Differ++
			fmt.Fprintf(out, "%s  %s (%s)\n", paint("31", "differs"), a.Path, a.Kind)
			writeDiff(out, a, cur, opt.Color)
		}
	}
	fmt.Fprintf(out, "%d differ, %d missing, %d identical\n", res.Differ, res.Missing, res.Identical)
	return res, nil
}

func paint(color bool, code, s string) string {
	if !color {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

// writeDiff prints a unified diff of the installed content against the
// embedded artifact.
func writeDiff(out io.Writer, a Artifact, cur []byte, color bool) {
	text, err := diff.Unified(a.Path+" (installed)", a.Path+" (embedded)", string(cur), string(a.Content), 3)
	if err != nil {
		fmt.Fprintf(out, "  %v\n", err)
		return
	}
	for _, line := range strings.SplitAfter(text, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
			fmt.Fprint(out, paint(color, "1", line))
		case strings.HasPrefix(line, "+"):
			fmt.Fprint(out, paint(color, "32", line))
		case strings.HasPrefix(line, "-"):
			fmt.Fprint(out, paint(color, "31", line))
		case strings.HasPrefix(line, "@@"):
			fmt.Fprint(out, paint(color, "36", line))
		default:
			fmt.Fprint(out, line)
		}
	}
}
