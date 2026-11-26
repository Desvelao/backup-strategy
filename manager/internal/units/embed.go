// Package units embeds the systemd template units shared by all modules.
package units

import "embed"

//go:embed *.service *.timer
var FS embed.FS
