// Package modules embeds the backup modules shipped with the binary.
// Each subdirectory is one module (module.yaml + profile.yaml.tmpl + files).
package modules

import "embed"

//go:embed all:*
var FS embed.FS
