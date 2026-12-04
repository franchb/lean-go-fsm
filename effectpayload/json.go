// Package effectpayload dispatches persisted JSON effect arguments to application-defined decoders.
package effectpayload

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Encode writes a [version, arguments] envelope. Versions are positive integers.
// Readers that expect an unversioned JSON object will reject the array.
func Encode(version uint32, arguments any) ([]byte, error) {
	if version == 0 {
		return nil, fmt.Errorf("effect payload version must be positive")
	}
	return json.Marshal([2]any{version, arguments})
}

// UnknownVersionError identifies a well-formed envelope with no registered decoder.
type UnknownVersionError struct{ Version uint32 }

func (e *UnknownVersionError) Error() string {
	return fmt.Sprintf("unknown effect payload version %d", e.Version)
}

// Decoders maps wire versions to functions that produce the application's current value.
// An unwrapped JSON object is version 1, the legacy outbox format.
type Decoders[T any] map[uint32]func(json.RawMessage) (T, error)

// Decode selects exactly one decoder. An unknown or invalid version returns an error.
func (d Decoders[T]) Decode(raw []byte) (T, error) {
	var zero T
	raw = bytes.TrimSpace(raw)
	var version uint32
	if len(raw) > 0 && raw[0] == '{' {
		version = 1
		if !json.Valid(raw) {
			return zero, fmt.Errorf("invalid legacy effect payload")
		}
	} else {
		var fields []json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return zero, fmt.Errorf("invalid effect payload envelope: %w", err)
		}
		if len(fields) != 2 {
			return zero, fmt.Errorf("expected [version, arguments] effect payload")
		}
		if err := json.Unmarshal(fields[0], &version); err != nil {
			return zero, fmt.Errorf("invalid effect payload version: %w", err)
		}
		if version == 0 {
			return zero, fmt.Errorf("effect payload version must be positive")
		}
		raw = fields[1]
	}
	decode := d[version]
	if decode == nil {
		return zero, &UnknownVersionError{version}
	}
	return decode(raw)
}
