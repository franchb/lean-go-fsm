package durable

import (
	"encoding/json"
	"errors"

	"github.com/franchb/lean-go-fsm/effectpayload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

// Keep the wire schema independent of the generated Data field names.
type payloadV2 struct {
	Part      *uint32 `json:"part"`
	AttemptID *uint64 `json:"attempt_id"`
}

const currentPayloadVersion = 2

func encodePayload(data machine.Data) ([]byte, error) {
	return effectpayload.Encode(currentPayloadVersion, payloadV2{&data.Part, &data.Attempt})
}

var payloadDecoders = effectpayload.Decoders[machine.Data]{
	1: func(raw json.RawMessage) (machine.Data, error) {
		var legacy struct {
			Part    *uint32
			Attempt *uint64
		}
		if err := json.Unmarshal(raw, &legacy); err != nil {
			return machine.Data{}, err
		}
		return capturedData(legacy.Part, legacy.Attempt)
	},
	currentPayloadVersion: func(raw json.RawMessage) (machine.Data, error) {
		var wire payloadV2
		if err := json.Unmarshal(raw, &wire); err != nil {
			return machine.Data{}, err
		}
		return capturedData(wire.Part, wire.AttemptID)
	},
}

func capturedData(part *uint32, attempt *uint64) (machine.Data, error) {
	if part == nil || attempt == nil {
		return machine.Data{}, errors.New("upload effect requires a part and an attempt")
	}
	return machine.Data{Part: *part, Attempt: *attempt}, nil
}
