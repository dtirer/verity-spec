// Package spec embeds the spec format definition shipped with the CLI.
package verity

import _ "embed"

// Conventions is CONVENTIONS.md, printed by `verity conventions`.
//
//go:embed CONVENTIONS.md
var Conventions string
