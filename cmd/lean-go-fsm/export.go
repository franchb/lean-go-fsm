package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"

	fsm "github.com/franchb/lean-go-fsm"
	"github.com/franchb/lean-go-fsm/internal/modeltable"
)

//go:embed export.lean.tmpl
var exportDriver string

//go:embed fixtures.lean.tmpl
var flatFixtureTemplate string

type flatFixtureMode struct {
	Version        string
	IncludeRefused bool
	TwoCommands    bool
	Outcomes       bool
	Lifecycle      bool
}

var (
	lifecyclePairs     = flatFixtureMode{Version: "v5", IncludeRefused: true, TwoCommands: true, Lifecycle: true}
	lifecycleFixtures  = flatFixtureMode{Version: "v5", IncludeRefused: true, Lifecycle: true}
	outcomePairs       = flatFixtureMode{Version: "v4", IncludeRefused: true, TwoCommands: true, Outcomes: true}
	outcomeFixtures    = flatFixtureMode{Version: "v4", IncludeRefused: true, Outcomes: true}
	handledFixtures    = flatFixtureMode{Version: "v1"}
	completeFixtures   = flatFixtureMode{Version: "v2", IncludeRefused: true}
	twoCommandFixtures = flatFixtureMode{Version: "v3", IncludeRefused: true, TwoCommands: true}
	flatFixtureDriver  = template.Must(template.New("flat-fixtures").Parse(flatFixtureTemplate))
)

// flatFixtureArgs accepts only the supported command shapes. The last
// argument is always the model path, even when it contains spaces.
func flatFixtureArgs(args []string) (flatFixtureMode, bool) {
	if len(args) < 2 || args[0] != "fixtures" {
		return flatFixtureMode{}, false
	}
	switch len(args) {
	case 2:
		return handledFixtures, true
	case 3:
		switch args[1] {
		case "--complete":
			return completeFixtures, true
		case "--two-commands":
			return twoCommandFixtures, true
		case "--lifecycle":
			return lifecycleFixtures, true
		case "--outcomes":
			return outcomeFixtures, true
		}
	case 4:
		if args[2] == "--two-commands" {
			switch args[1] {
			case "--lifecycle":
				return lifecyclePairs, true
			case "--outcomes":
				return outcomePairs, true
			}
		}
	}
	return flatFixtureMode{}, false
}

//go:embed typed-fixtures.lean.tmpl
var typedFixtureTemplate string

var typedFixtureDriver = template.Must(template.New("typed-fixtures").Parse(typedFixtureTemplate))

func writeFixtureTemplate(out io.Writer, machine string, tmpl *template.Template, options any) error {
	var driver strings.Builder
	if err := tmpl.Execute(&driver, options); err != nil {
		return err
	}
	return writeFixtures(out, machine, driver.String())
}

const tableSchema = modeltable.Schema

type modelTable = modeltable.Table
type transition = modeltable.Transition

func readTable(path string) (modelTable, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return modelTable{}, err
	}
	table, err := modeltable.Decode(data)
	if err != nil {
		return modelTable{}, fmt.Errorf("%s: %w", path, err)
	}
	return table, nil
}

func exportTable(machine string) (modelTable, error) {
	return exportWithDriver(machine, exportDriver)
}

func exportWithDriver(machine, driver string) (modelTable, error) {
	data, module, err := evaluateModel(machine, driver)
	var table modelTable
	if err == nil {
		err = json.Unmarshal(data, &table)
		table.Schema, table.Machine = tableSchema, module
	}
	return table, err
}

func writeFixtures(out io.Writer, machine, driver string) error {
	data, _, err := evaluateModel(machine, driver)
	if err == nil {
		_, err = out.Write(data)
	}
	return err
}

func evaluateModel(machine, driverTemplate string) ([]byte, string, error) {
	machine, err := filepath.Abs(machine)
	if err != nil {
		return nil, "", err
	}
	work, err := os.MkdirTemp("", "fsm-table-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(work)
	c, err := stageProject(machine, work)
	if err != nil {
		return nil, "", err
	}
	output, err := runModelDriver(work, c, driverTemplate)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(output)
	return data, c.Module, err
}

// Run a Lean driver against the exact sources staged for this operation.
// Driver files and build products stay outside the extraction source tree.
func runModelDriver(work string, c contract, driverTemplate string) (string, error) {
	// Quote module components in Lean syntax, including components that are keywords.
	parts := strings.Split(c.Module, ".")
	for i, part := range parts {
		if part == "" || strings.ContainsAny(part, "«»\r\n") {
			return "", fmt.Errorf("invalid Lean module name %q", c.Module)
		}
		parts[i] = "«" + part + "»"
	}
	src := filepath.Join(work, c.Source)
	driverDir, err := os.MkdirTemp(work, "driver-")
	if err != nil {
		return "", err
	}
	driver := filepath.Join(driverDir, "Export.lean")
	output := filepath.Join(driverDir, "table.json")
	if err := os.WriteFile(filepath.Join(work, "lean-toolchain"), []byte(fsm.LeanToolchain), 0600); err != nil {
		return "", err
	}
	config := filepath.Join(driverDir, "lakefile.toml")
	if err := writeExportProject(src, config); err != nil {
		return "", err
	}
	if err := os.WriteFile(driver, []byte(strings.ReplaceAll(driverTemplate, "@MODULE@", strings.Join(parts, "."))), 0600); err != nil {
		return "", err
	}
	cmd := exec.Command("lake", "-f", config, "lean", driver)
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "LEAN_GO_FSM_TABLE="+output)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("evaluate Lean model %s: %w", c.Module, err)
	}
	return output, nil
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
