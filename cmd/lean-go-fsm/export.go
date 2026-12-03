package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	fsm "github.com/franchb/lean-go-fsm"
)

//go:embed export.lean.tmpl
var exportDriver string

const tableSchema = "lean-go-fsm/table/v1"

type transition struct {
	Source  string   `json:"source"`
	Event   string   `json:"event"`
	Target  string   `json:"target"`
	Actions []string `json:"actions"`
}

type modelTable struct {
	Schema      string       `json:"schema"`
	Machine     string       `json:"machine"`
	Initial     string       `json:"initial"`
	States      []string     `json:"states"`
	Events      []string     `json:"events"`
	Actions     []string     `json:"actions"`
	Transitions []transition `json:"transitions"`
}

func readTable(path string) (modelTable, error) {
	var table modelTable
	data, err := os.ReadFile(path)
	if err != nil {
		return table, err
	}
	if err := json.Unmarshal(data, &table); err != nil {
		return table, fmt.Errorf("%s: %w", path, err)
	}
	if err := table.validate(); err != nil {
		return table, fmt.Errorf("%s: %w", path, err)
	}
	return table, nil
}

func exportTable(machine string) (modelTable, error) {
	var table modelTable
	machine, err := filepath.Abs(machine)
	if err != nil {
		return table, err
	}
	work, err := os.MkdirTemp("", "fsm-table-")
	if err != nil {
		return table, err
	}
	defer os.RemoveAll(work)
	c, err := stageProject(machine, work)
	if err != nil {
		return table, err
	}
	// Quote module components in Lean syntax, including components that are keywords.
	parts := strings.Split(c.Module, ".")
	for i, part := range parts {
		if part == "" || strings.ContainsAny(part, "«»\r\n") {
			return table, fmt.Errorf("invalid Lean module name %q", c.Module)
		}
		parts[i] = "«" + part + "»"
	}
	src := filepath.Join(work, c.Source)
	driverDir, err := os.MkdirTemp(work, "driver-")
	if err != nil {
		return table, err
	}
	driver := filepath.Join(driverDir, "Export.lean")
	output := filepath.Join(driverDir, "table.json")
	if err := os.WriteFile(filepath.Join(src, "lean-toolchain"), []byte(fsm.LeanToolchain), 0600); err != nil {
		return table, err
	}
	config := filepath.Join(driverDir, "lakefile.toml")
	if err := writeExportProject(src, config); err != nil {
		return table, err
	}
	if err := os.WriteFile(driver, []byte(strings.ReplaceAll(exportDriver, "@MODULE@", strings.Join(parts, "."))), 0600); err != nil {
		return table, err
	}
	cmd := exec.Command("lake", "-f", config, "lean", driver)
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "LEAN_GO_FSM_TABLE="+output)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return table, fmt.Errorf("export Lean model %s: %w", c.Module, err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		return table, err
	}
	err = json.Unmarshal(data, &table)
	table.Schema, table.Machine = tableSchema, c.Module
	return table, err
}

// List actual source modules so Lake builds user imports without shadowing Lean's
// standard library. JSON string arrays of module names are valid TOML arrays.
func writeExportProject(src, config string) error {
	var modules []string
	err := fs.WalkDir(os.DirFS(src), ".", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".lean") {
			modules = append(modules, strings.ReplaceAll(strings.TrimSuffix(path, ".lean"), "/", "."))
		}
		return err
	})
	if err != nil {
		return err
	}
	roots, err := json.Marshal(modules)
	if err != nil {
		return err
	}
	project := "name = \"modelExport\"\n[[lean_lib]]\nname = \"ModelInputs\"\nroots = " + string(roots) + "\n"
	return os.WriteFile(config, []byte(project), 0600)
}
