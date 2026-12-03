// Package fsm embeds the generator's exact Go module graph for standalone CLI installations.
package fsm

import "embed"

//go:embed go.mod go.sum
var Toolchain embed.FS

// LeanToolchain selects the same Lean release for standalone model export.
//
//go:embed lean-toolchain
var LeanToolchain string
