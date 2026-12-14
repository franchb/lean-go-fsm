package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/franchb/lean-go-fsm/replay"
)

func writeTypedDiff(out io.Writer, from, to string) error {
	var tables [2]replay.TypedTable
	for i, path := range []string{from, to} {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !json.Valid(raw) {
			return fmt.Errorf("invalid JSON in %s", path)
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(&tables[i]); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	report, err := replay.DiffTyped(tables[0], tables[1])
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
