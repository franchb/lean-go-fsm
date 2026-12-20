package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These stand-ins let a consumer test the installed CLI even when a tool is
// missing. They also reject accidental use of the caller's module or network.
const probeGo = `#!/bin/sh
set -eu
test "$GOTOOLCHAIN" = local && test "$GOWORK" = off || exit 5
test "$GOPROXY" = off && test "$GOSUMDB" = off && test "$GONOPROXY" = none || exit 6
test "$GOFLAGS" = -mod=readonly || exit 7
read -r first < go.mod
test "$first" = "module github.com/franchb/lean-go-fsm"
test -s go.sum
case "$*" in
  version) echo "go version go${TEST_GO:-1.27.4} linux/amd64" ;;
  "tool lean-go --version") echo "lean-go ${TEST_EXTRACTOR:-0.1.0-alpha.20} (v0.1.0-alpha.20) go1.27.4 pipeline 0ab58ea43c00" ;;
  *) exit 8 ;;
esac
`

const probeLean = `#!/bin/sh
test "$*" = "--version" || exit 9
echo "Lean (version ${TEST_LEAN:-4.36.0}, x86_64-unknown-linux-gnu, commit ${TEST_COMMIT:-611c117bfaf7b7ae1cfcf246ce6fba31e8f509e9}, Release)"
`

const probeLake = `#!/bin/sh
test "$*" = "--version" || exit 9
echo "Lake version 5.0.0-src+611c117 (Lean version ${TEST_LAKE:-4.36.0})"
exit "${TEST_EXIT:-0}"
`

func installProbes(t *testing.T, probes map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, script := range probes {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0755); err != nil {
			t.Fatalf("installing fake %s: %v", name, err)
		}
	}
	return dir
}

func TestPreflightCLI(t *testing.T) {
	cli := filepath.Join(t.TempDir(), "lean-go-fsm")
	if data, err := exec.Command("go", "build", "-o", cli, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}
	bin := installProbes(t, map[string]string{"go": probeGo, "lean": probeLean, "lake": probeLake})
	project := t.TempDir()
	callerFiles := []string{"go.mod", "go.sum", "go.work", "lean-toolchain"}
	for _, name := range callerFiles {
		if err := os.WriteFile(filepath.Join(project, name), []byte("unchanged"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(code int, env string, parts ...string) {
		t.Helper()
		cmd := exec.Command(cli, "preflight")
		cmd.Dir = project
		cmd.Env = []string{"PATH=" + bin, "GOTOOLCHAIN=auto", "GOPRIVATE=*", "GOFLAGS=-mod=mod"}
		if env != "" {
			cmd.Env = append(cmd.Env, env)
		}
		output, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
			t.Fatalf("%s returned %v, want exit %d\n%s", env, err, code, output)
		}
		for _, part := range parts {
			if !bytes.Contains(output, []byte(part)) {
				t.Errorf("%s missing %q\n%s", env, part, output)
			}
		}
	}
	run(0, "", "OK Go", "OK Lean", "OK Lake", "OK lean-go")
	run(1, "TEST_GO=1.27.5", "FAIL Go", "go1.27.4", "go1.27.5", "first on PATH", "OK lean-go")
	run(1, "TEST_LEAN=4.36.0-rc2", "FAIL Lean", "OK Lake")
	run(1, "TEST_COMMIT=wrong", "FAIL Lean")
	run(1, "TEST_LAKE=4.35.0", "FAIL Lake", "4.35.0")
	run(1, "TEST_EXIT=4", "FAIL Lake", "exit status 4")
	run(1, "TEST_EXTRACTOR=0.1.0-alpha.21", "FAIL lean-go", "v0.1.0-alpha.20")
	run(1, "LEAN_GO_TOOLCHAIN=4.36.0-rc2", "FAIL LEAN_GO_TOOLCHAIN")
	if err := os.Remove(filepath.Join(bin, "lean")); err != nil {
		t.Fatal(err)
	}
	run(1, "", "FAIL Lean", "unavailable", "install the pinned Lean release", "OK Lake")
	checkCallerFiles(t, project, callerFiles)
}

func checkCallerFiles(t *testing.T, project string, callerFiles []string) {
	t.Helper()
	files, err := os.ReadDir(project)
	if err != nil || len(files) != len(callerFiles) {
		t.Fatalf("changed caller directory: %v, %v", files, err)
	}
	for _, name := range callerFiles {
		if data, err := os.ReadFile(filepath.Join(project, name)); err != nil || string(data) != "unchanged" {
			t.Fatalf("changed caller file %s: %q, %v", name, data, err)
		}
	}
}

func TestPreflightColdCache(t *testing.T) {
	bin := installProbes(t, map[string]string{"lean": probeLean, "lake": probeLake})
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOMODCACHE", t.TempDir())
	t.Setenv("GOPRIVATE", "*")
	t.Setenv("LEAN_GO_TOOLCHAIN", "4.36.0")
	var out strings.Builder
	if err := preflight(&out); err == nil || !strings.Contains(out.String(), "FAIL lean-go") ||
		!strings.Contains(out.String(), "GOPROXY=off") || strings.Contains(out.String(), "downloading") ||
		!strings.Contains(out.String(), "populate the module cache") {
		t.Fatalf("cold cache: %v\n%s", err, out.String())
	}
}

func TestPreflightUsesElanWithoutInstall(t *testing.T) {
	bin := installProbes(t, map[string]string{"elan": `#!/bin/sh
test "${0##*/}" = elan || exit 10
test "$*" = "run leanprover/lean4:v4.36.0 $3 --version" || exit 11
echo "$3 already installed"
`})
	t.Setenv("PATH", bin)
	for _, name := range []string{"lean", "lake"} {
		if err := os.Link(filepath.Join(bin, "elan"), filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
		probe := versionProbe{command: []string{name, "--version"}}
		if got, err := probe.detect(t.TempDir()); err != nil || got != name+" already installed" {
			t.Fatalf("%s called via installing proxy: %q, %v", name, got, err)
		}
	}
}
