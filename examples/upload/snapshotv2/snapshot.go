// Package snapshotv2 stores upload attempt IDs as two JSON numbers that each
// fit in 32 bits, including when the full ID exceeds JavaScript's safe integer range.
package snapshotv2

import (
	"encoding/json"
	"fmt"

	"github.com/franchb/lean-go-fsm/examples/upload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

type snapshot struct {
	Version int            `json:"version"`
	Control *machine.State `json:"control"`
	Part    *uint32        `json:"part"`
	High    *uint32        `json:"attemptHigh"`
	Low     *uint32        `json:"attemptLow"`
}

// Marshal encodes a v2 snapshot with both words present, even when zero.
func Marshal(s upload.Session) ([]byte, error) {
	high, low := uint32(s.Data.Attempt>>32), uint32(s.Data.Attempt)
	return json.Marshal(snapshot{2, &s.State, &s.Data.Part, &high, &low})
}

// Unmarshal restores a v2 session without dispatching an input or entry action.
func Unmarshal(b []byte) (upload.Session, error) {
	var wire snapshot
	if err := json.Unmarshal(b, &wire); err != nil {
		return upload.Session{}, err
	}
	if wire.Version != 2 || wire.Control == nil || wire.Part == nil || wire.High == nil || wire.Low == nil {
		return upload.Session{}, fmt.Errorf("invalid v2 upload snapshot")
	}
	attempt := uint64(*wire.High)<<32 | uint64(*wire.Low)
	return upload.Session{State: *wire.Control, Data: machine.Data{Part: *wire.Part, Attempt: attempt}}, nil
}

// Migrate converts bytes written by the original upload.Session JSON codec to v2.
func Migrate(legacy []byte) ([]byte, error) {
	var s upload.Session
	if err := json.Unmarshal(legacy, &s); err != nil {
		return nil, err
	}
	return Marshal(s)
}
