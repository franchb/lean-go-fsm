//go:build !cgo

package workflow

// The SQLite driver fails on open in a Go-only build.
func busy(error) bool { return false }
