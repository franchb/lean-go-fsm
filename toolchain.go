// Package fsm embeds the generator's exact Go module graph for standalone CLI installations.
package fsm

import "embed"

//go:embed go.mod go.sum
var Toolchain embed.FS
