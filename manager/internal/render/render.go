// Package render expands <% %> templates. Custom delimiters keep the shell
// ${...}, Docker {{ }} and YAML syntax in module files untouched.
package render

import (
	"fmt"
	"strings"
	"text/template"
)

const (
	left  = "<%"
	right = "%>"
)

// Render executes text with data. A reference to an unknown key is an error.
func Render(name, text string, data map[string]string) (string, error) {
	t, err := template.New(name).Delims(left, right).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", fmt.Errorf("template %s: %w", name, err)
	}
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "", fmt.Errorf("template %s: %w", name, err)
	}
	return b.String(), nil
}

// Resolve returns a copy of data where values referencing other values are
// expanded. Unknown keys and reference cycles are errors.
func Resolve(data map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(data))
	for k, v := range data {
		out[k] = v
	}
	for pass := 0; pass < 10; pass++ {
		changed := false
		for k, v := range out {
			if !strings.Contains(v, left) {
				continue
			}
			r, err := Render(k, v, out)
			if err != nil {
				return nil, err
			}
			if r != v {
				out[k] = r
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	for k, v := range out {
		if strings.Contains(v, left) {
			return nil, fmt.Errorf("value %q is unresolved or part of a cycle: %s", k, v)
		}
	}
	return out, nil
}
