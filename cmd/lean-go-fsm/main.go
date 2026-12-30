// Command lean-go-fsm extracts a machine and checks its proof contract.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/franchb/lean-go-fsm"
	library "github.com/franchb/lean-go-fsm/Lean"
)

const usage = `usage: lean-go-fsm gen [--snapshot=none] <machine.lean> -o <dir>
       lean-go-fsm preflight
       lean-go-fsm workflow <machine-dir> -o <adapter-dir>
       lean-go-fsm coverage [--strict] <table.json|->
       lean-go-fsm counterexample <table.json|-> -o <diagnostic-dir>
       lean-go-fsm upgrade-go <prior.json> <candidate.json> -o <model-dir>
       lean-go-fsm import-go <table.json|-> -o <model-dir>
       lean-go-fsm add-executor <machine.lean> <phases.json> -o <model-dir>
       lean-go-fsm import-looplab <file.go> <factory> -o <model-dir>
       lean-go-fsm guard-fixtures <file.go> <factory>
       lean-go-fsm import-stateless <file.go> <factory> -o <model-dir>
       lean-go-fsm export <machine.lean>
       lean-go-fsm fixtures [--complete | --two-commands | --outcomes [--two-commands] | --lifecycle [--two-commands] | --typed [--reasons]] <machine.lean>
       lean-go-fsm graph <machine.lean|table.json>
       ` + diffUsage

func main() {
	if err := runCommand(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runCommand(args []string) error {
	outputs := map[string]func(string, string) error{
		"gen": generate, "workflow": generateWorkflow, "import-go": importGo, "counterexample": counterexample,
	}
	threeArgs := map[string]func(string, string, string) error{
		"gen": generateWithOption, "add-executor": addExecutor, "upgrade-go": upgradeGo, "import-looplab": importLooplab, "import-stateless": importStateless,
	}
	var err error
	flat, isFlat := flatFixtureArgs(args)
	switch {
	case len(args) == 1 && args[0] == "preflight":
		err = preflight(os.Stdout)
	case len(args) == 4 && args[2] == "-o" && outputs[args[0]] != nil:
		err = outputs[args[0]](args[1], args[3])
	case len(args) == 5 && args[3] == "-o" && threeArgs[args[0]] != nil:
		err = threeArgs[args[0]](args[1], args[2], args[4])
	case len(args) == 3 && args[0] == "guard-fixtures":
		err = guardFixtures(os.Stdout, args[1], args[2])
	case isCoverage(args):
		err = reportCoverage(args[len(args)-1], len(args) == 3, os.Stdout)
	case len(args) == 2 && args[0] == "export":
		var table modelTable
		table, err = exportTable(args[1])
		if err == nil {
			out := json.NewEncoder(os.Stdout)
			out.SetIndent("", "  ")
			err = out.Encode(table)
		}
	case len(args) > 0 && args[0] == "diff":
		os.Exit(runDiff(args[1:], os.Stdout, os.Stderr))
	case isFlat:
		err = writeFixtureTemplate(os.Stdout, args[len(args)-1], flatFixtureDriver, flat)
	case len(args) == 3 && args[0] == "fixtures" && args[1] == "--typed":
		err = writeFixtureTemplate(os.Stdout, args[2], typedFixtureDriver, false)
	case len(args) == 4 && args[0] == "fixtures" && args[1] == "--typed" && args[2] == "--reasons":
		err = writeFixtureTemplate(os.Stdout, args[3], typedFixtureDriver, true)
	case len(args) == 2 && args[0] == "graph":
		err = writeGraph(os.Stdout, args[1])
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	return err
}

type proofClaim struct {
	Theorem  string `json:"theorem"`
	Expected string `json:"expected"`
}

type contract struct {
	executor executorMode // Derived during validation. Never read from contract JSON.
	Schema   string       `json:"schema"`
	Claims   []proofClaim `json:"claims"`
	Module   string       `json:"module"`
	Roots    []string     `json:"roots"`
	Source   string       `json:"source_dir"`
	Proof    string       `json:"proof_dir"`
}

func stageProject(machine, work string) (contract, error) {
	c, err := copyProject(machine, work)
	if err != nil {
		return c, err
	}
	return c, os.CopyFS(filepath.Join(work, c.Source), library.Sources)
}

// copyProject snapshots only the user's Lean modules. The embedded library
// belongs in a temporary build workspace, never in a generated input project.
func copyProject(machine, work string) (contract, error) {
	var c contract
	if filepath.Ext(machine) != ".lean" {
		return c, fmt.Errorf("expected a .lean module: %s", machine)
	}
	for dir := filepath.Dir(machine); ; dir = filepath.Dir(dir) {
		data, err := os.ReadFile(filepath.Join(dir, "proof-contract.json"))
		if err == nil {
			if err := json.Unmarshal(data, &c); err != nil {
				return c, err
			}
			if !fs.ValidPath(c.Source) || !fs.ValidPath(c.Proof) || c.Source == "." || c.Proof == "." ||
				!filepath.IsLocal(c.Source) || !filepath.IsLocal(c.Proof) {
				return c, fmt.Errorf("expected local source_dir and proof_dir in %s", dir)
			}
			source := filepath.Join(dir, c.Source)
			expected := filepath.Join(source, strings.ReplaceAll(c.Module, ".", "/")+".lean")
			if machine != expected || !slices.Contains(c.Roots, c.Module+".stepResult") {
				return c, fmt.Errorf("contract must select the given machine module and include its stepResult root")
			}
			if err := c.checkExecutor(); err != nil {
				return c, err
			}
			if slices.Contains(c.Roots, c.Module+".outcomeFor") && (!slices.Contains(c.Roots, c.Module+".enabled") || !slices.Contains(c.Roots, c.Module+".outcomeBytes")) {
				return c, fmt.Errorf("outcomeFor requires enabled and outcomeBytes roots")
			}
			if slices.Contains(c.Roots, c.Module+".vetoDecision") && !slices.Contains(c.Roots, c.Module+".vetoStep") {
				return c, fmt.Errorf("vetoDecision requires the vetoStep root to report state and ordered actions")
			}
			if slices.Contains(c.Roots, c.Module+".explainInput") && !slices.Contains(c.Roots, c.Module+".bindEffect") {
				return c, fmt.Errorf("explainInput requires the bindEffect root to report ordered effects")
			}
			for _, sub := range []string{c.Source, c.Proof} {
				if err := copyLean(filepath.Join(dir, sub), filepath.Join(work, sub)); err != nil {
					return c, err
				}
			}
			return c, os.WriteFile(filepath.Join(work, "proof-contract.json"), data, 0644)
		}
		if !os.IsNotExist(err) {
			return c, err
		}
		if filepath.Dir(dir) == dir {
			return c, fmt.Errorf("no proof-contract.json above %s", machine)
		}
	}
}

func copyLean(source, dest string) error {
	tree := os.DirFS(source)
	return fs.WalkDir(tree, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out := filepath.Join(dest, filepath.FromSlash(name))
		if entry.IsDir() {
			return os.MkdirAll(out, 0755)
		}
		if !strings.HasSuffix(name, ".lean") {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("expected regular Lean source: %s", name)
		}
		b, err := fs.ReadFile(tree, name)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0644)
	})
}

func runExtractor(toolDir string, args ...string) error {
	cmd := exec.Command("go", append([]string{"tool", "lean-go"}, args...)...)
	cmd.Dir = toolDir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func generate(machine, dest string) error {
	return generatePackage(machine, dest, true)
}

func generateWithOption(option, machine, dest string) error {
	if option != "--snapshot=none" {
		return fmt.Errorf("unknown gen option %q, expected --snapshot=none", option)
	}
	return generatePackage(machine, dest, false)
}

func generatePackage(machine, dest string, snapshots bool) error {
	machine, err := filepath.Abs(machine)
	if err != nil {
		return err
	}
	dest, err = filepath.Abs(dest)
	if err != nil {
		return err
	}
	info, err := os.Stat(machine)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected regular file: %s", machine)
	}
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	// Publish only a finished tree. A failed proof cannot replace a working package.
	stage, err := os.MkdirTemp(parent, ".lean-go-fsm-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	work, err := os.MkdirTemp("", "fsm-proof-project-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	toolDir := filepath.Join(work, ".toolchain")
	if err := os.CopyFS(toolDir, fsm.Toolchain); err != nil {
		return err
	}
	c, err := stageProject(machine, work)
	if err != nil {
		return err
	}
	if c.executor == flatExecutor || c.executor == callExecutor {
		driver := strings.ReplaceAll(checkFlatSource, "@COMPOSED@", fmt.Sprint(c.executor == callExecutor))
		if _, err := runModelDriver(work, c, driver); err != nil {
			return err
		}
	}
	native := filepath.Join(stage, "internal", "native")
	if err := os.MkdirAll(filepath.Dir(native), 0755); err != nil {
		return err
	}
	ir := filepath.Join(stage, "machine.ir.json")
	report := filepath.Join(stage, "machine.validation.json")
	args := []string{"generate", "--mode", "native", "--strict-go", "--source-dir", filepath.Join(work, c.Source), "--module", c.Module, "--out", native, "--ir-output", ir, "--validate", "require"}
	for _, root := range c.Roots {
		args = append(args, "--root", root)
	}
	if err := runExtractor(toolDir, args...); err != nil {
		return err
	}
	if err := runExtractor(toolDir, "check-proofs", "--contract", filepath.Join(work, "proof-contract.json"),
		"--manifest", filepath.Join(native, "manifest.json"), "--require-validation", report, "--revalidate",
		"--output", filepath.Join(stage, "proof-evidence.json")); err != nil {
		return err
	}
	if err := writeAPI(stage, dest, c, snapshots); err != nil {
		return err
	}
	return publishGenerated(stage, dest)
}

func publishGenerated(stage, dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return verifyExisting(stage, dest)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Chmod(stage, 0755); err != nil {
		return err
	}
	return os.Rename(stage, dest)
}

// Compare both inventories so user files and stale generated files are preserved.
func verifyExisting(stage, dest string) error {
	for _, pair := range [][2]string{{stage, dest}, {dest, stage}} {
		err := fs.WalkDir(os.DirFS(pair[0]), ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			target := filepath.Join(pair[1], name)
			info, err := os.Lstat(target)
			if err != nil || info.IsDir() != d.IsDir() || (!info.IsDir() && !info.Mode().IsRegular()) {
				return fmt.Errorf("existing output differs at %s; generate into a fresh directory", name)
			}
			if d.IsDir() {
				return nil
			}
			a, err := fs.ReadFile(os.DirFS(pair[0]), name)
			if err != nil {
				return err
			}
			b, err := os.ReadFile(target)
			if err != nil {
				return err
			}
			if !bytes.Equal(a, b) {
				return fmt.Errorf("existing output differs at %s; generate into a fresh directory", name)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
