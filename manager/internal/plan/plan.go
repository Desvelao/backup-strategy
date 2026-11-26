// Package plan is an ordered list of steps that can be described (dry run)
// or applied.
package plan

import (
	"fmt"
	"io"
)

type Step struct {
	Desc  string
	Check bool // read-only check: also run in dry-run mode, failures only warn there
	Do    func() error
}

type Plan struct {
	Steps []Step
}

// Add appends a step that changes the system.
func (p *Plan) Add(desc string, do func() error) {
	p.Steps = append(p.Steps, Step{Desc: desc, Do: do})
}

// Check appends a read-only verification.
func (p *Plan) Check(desc string, do func() error) {
	p.Steps = append(p.Steps, Step{Desc: desc, Check: true, Do: do})
}

// Execute prints (dry) or applies every step in order.
func (p *Plan) Execute(out io.Writer, dry bool) error {
	for _, s := range p.Steps {
		switch {
		case s.Check:
			if err := s.Do(); err != nil {
				if !dry {
					return fmt.Errorf("%s: %w", s.Desc, err)
				}
				fmt.Fprintf(out, "\033[1;33m[WARN]\033[0m %s: %v\n", s.Desc, err)
				continue
			}
			fmt.Fprintf(out, "\033[1;34m[INFO]\033[0m %s\n", s.Desc)
		case dry:
			fmt.Fprintf(out, "\033[0;36m[DRY-RUN]\033[0m %s\n", s.Desc)
		default:
			fmt.Fprintf(out, "\033[1;34m[INFO]\033[0m %s\n", s.Desc)
			if err := s.Do(); err != nil {
				return fmt.Errorf("%s: %w", s.Desc, err)
			}
		}
	}
	return nil
}

// Describe prints the steps that change the system, one per line.
func (p *Plan) Describe(out io.Writer) {
	for _, s := range p.Steps {
		if !s.Check {
			fmt.Fprintf(out, "  - %s\n", s.Desc)
		}
	}
}
