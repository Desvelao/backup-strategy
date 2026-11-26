// Package diff produces unified diffs of two texts, using only the standard
// library.
package diff

import (
	"fmt"
	"strings"
)

// MaxLines is the size above which Unified gives up (the LCS table is
// quadratic).
const MaxLines = 5000

// ErrTooLarge is returned for inputs over MaxLines lines.
var ErrTooLarge = fmt.Errorf("too large to diff (more than %d lines)", MaxLines)

type op struct {
	kind byte // ' ', '-', '+'
	text string
	noNL bool // line had no trailing newline
}

func split(s string) []op {
	if s == "" {
		return nil
	}
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	out := make([]op, len(lines))
	for i, l := range lines {
		out[i] = op{text: strings.TrimSuffix(l, "\n"), noNL: !strings.HasSuffix(l, "\n")}
	}
	return out
}

// Unified returns a unified diff from a to b with the given number of context
// lines, or "" when they are equal.
func Unified(nameA, nameB, a, b string, context int) (string, error) {
	if a == b {
		return "", nil
	}
	x, y := split(a), split(b)
	if len(x) > MaxLines || len(y) > MaxLines {
		return "", ErrTooLarge
	}
	ops := script(x, y)

	var sb strings.Builder
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", nameA, nameB)

	// Line numbers (1-based) of the next line in a and b for each op.
	type pos struct{ a, b int }
	at := make([]pos, len(ops))
	pa, pb := 1, 1
	for i, o := range ops {
		at[i] = pos{pa, pb}
		if o.kind != '+' {
			pa++
		}
		if o.kind != '-' {
			pb++
		}
	}

	i := 0
	for i < len(ops) {
		// Skip unchanged lines until the next change.
		for i < len(ops) && ops[i].kind == ' ' {
			i++
		}
		if i >= len(ops) {
			break
		}
		start := i - context
		if start < 0 {
			start = 0
		}
		// Extend the hunk while changes are within 2*context of each other.
		end := i
		for j := i; j < len(ops); j++ {
			if ops[j].kind != ' ' {
				end = j
				continue
			}
			if j-end > 2*context {
				break
			}
		}
		stop := end + 1 + context
		if stop > len(ops) {
			stop = len(ops)
		}
		var na, nb int
		for _, o := range ops[start:stop] {
			if o.kind != '+' {
				na++
			}
			if o.kind != '-' {
				nb++
			}
		}
		sa, sbn := at[start].a, at[start].b
		if na == 0 {
			sa--
		}
		if nb == 0 {
			sbn--
		}
		fmt.Fprintf(&sb, "@@ -%s +%s @@\n", rng(sa, na), rng(sbn, nb))
		for _, o := range ops[start:stop] {
			fmt.Fprintf(&sb, "%c%s\n", o.kind, o.text)
			if o.noNL {
				sb.WriteString("\\ No newline at end of file\n")
			}
		}
		i = stop
	}
	return sb.String(), nil
}

func rng(start, n int) string {
	if n == 1 {
		return fmt.Sprint(start)
	}
	return fmt.Sprintf("%d,%d", start, n)
}

// script computes an edit script with a longest-common-subsequence table.
func script(x, y []op) []op {
	n, m := len(x), len(y)
	l := make([][]int, n+1)
	for i := range l {
		l[i] = make([]int, m+1)
	}
	same := func(i, j int) bool { return x[i].text == y[j].text && x[i].noNL == y[j].noNL }
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case same(i, j):
				l[i][j] = l[i+1][j+1] + 1
			case l[i+1][j] >= l[i][j+1]:
				l[i][j] = l[i+1][j]
			default:
				l[i][j] = l[i][j+1]
			}
		}
	}
	var out []op
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case same(i, j):
			out = append(out, op{' ', x[i].text, x[i].noNL})
			i++
			j++
		case l[i+1][j] >= l[i][j+1]:
			out = append(out, op{'-', x[i].text, x[i].noNL})
			i++
		default:
			out = append(out, op{'+', y[j].text, y[j].noNL})
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, op{'-', x[i].text, x[i].noNL})
	}
	for ; j < m; j++ {
		out = append(out, op{'+', y[j].text, y[j].noNL})
	}
	return out
}
