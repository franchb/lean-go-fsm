// Package migration applies explicit, one-way state renames to generated v1
// control snapshots. The application owns the containing record and its storage.
package migration

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"strings"

	"github.com/franchb/lean-go-fsm/internal/modeltable"
)

// Plan is immutable and safe for concurrent use after construction with New.
type Plan struct {
	machine string
	current map[string]bool
	renames map[string]string
}

// New validates the old and new table/v1 exports and a JSON array of
// [oldID, newID] pairs, using the same rules as the diff command.
func New(oldExport, newExport, renameJSON []byte) (*Plan, error) {
	old, err := modeltable.Decode(oldExport)
	if err != nil {
		return nil, fmt.Errorf("old export: %w", err)
	}
	next, err := modeltable.Decode(newExport)
	if err != nil {
		return nil, fmt.Errorf("new export: %w", err)
	}
	renames, err := modeltable.Renames(old, next, renameJSON)
	if err != nil {
		return nil, err
	}
	return &Plan{machine: next.Machine, current: modeltable.Names(next.States), renames: renames}, nil
}

// Migrate returns a new byte slice containing the control snapshot. Only the
// renamed state string is rewritten. A current state is returned byte-for-byte,
// including on repeated calls. Errors return no output.
func (p *Plan) Migrate(control []byte) ([]byte, error) {
	c, err := parseControl(control)
	if err != nil {
		return nil, err
	}
	if p == nil || c.machine != p.machine || c.machine == "" || c.version != 1 {
		return nil, fmt.Errorf("unexpected snapshot machine %q or version %d", c.machine, c.version)
	}
	if p.current[c.state] {
		return bytes.Clone(control), nil
	}
	dest, ok := p.renames[c.state]
	if !ok {
		return nil, fmt.Errorf("unknown %s state %q", c.machine, c.state)
	}
	quoted, err := json.Marshal(dest)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.Grow(len(control) - (c.end - c.start) + len(quoted))
	out.Write(control[:c.start])
	out.Write(quoted)
	out.Write(control[c.end:])
	return out.Bytes(), nil
}

type controlEnvelope struct {
	version        int
	machine, state string
	start, end     int
}

// The decoder checks duplicate object names, including escaped spellings.
// InputOffset lets us preserve whitespace and extension fields verbatim.
func parseControl(data []byte) (controlEnvelope, error) {
	var c controlEnvelope
	d := jsontext.NewDecoder(bytes.NewReader(data))
	open, err := d.ReadToken()
	if err != nil {
		return c, err
	}
	if open.Kind() != '{' {
		return c, fmt.Errorf("expected a control snapshot object")
	}
	for d.PeekKind() == '"' {
		key, err := d.ReadToken()
		if err != nil {
			return c, err
		}
		name := key.String()
		value, err := d.ReadValue()
		if err != nil {
			return c, err
		}
		if err := c.field(name, value, int(d.InputOffset())); err != nil {
			return c, err
		}
	}
	if _, err := d.ReadToken(); err != nil {
		return c, err
	}
	if _, err := d.ReadToken(); err != io.EOF {
		return c, fmt.Errorf("unexpected data after control snapshot")
	}
	return c, nil
}

func (c *controlEnvelope) field(key string, raw []byte, end int) error {
	switch key {
	case "version":
		return json.Unmarshal(raw, &c.version)
	case "machine":
		return json.Unmarshal(raw, &c.machine)
	case "state":
		c.start, c.end = end-len(raw), end
		return json.Unmarshal(raw, &c.state)
	default:
		// The generated decoder also recognizes these fields case-insensitively.
		for _, reserved := range []string{"version", "machine", "state"} {
			if strings.EqualFold(key, reserved) {
				return fmt.Errorf("noncanonical control field %q", key)
			}
		}
		return nil
	}
}
