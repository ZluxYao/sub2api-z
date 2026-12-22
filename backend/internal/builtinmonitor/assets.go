package builtinmonitor

import "embed"

// embeddedUI holds the exact bundled account-monitor HTML/JS/CSS assets.
//
//go:embed ui
var embeddedUI embed.FS
