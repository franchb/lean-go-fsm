// Package library contains the pinned Lean modules staged for extraction and kernel replay.
package library

import "embed"

//go:embed LeanGoFsm.lean LeanGoFsm/*.lean
var Sources embed.FS
