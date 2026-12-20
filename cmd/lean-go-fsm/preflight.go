package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/franchb/lean-go-fsm"
)

// The extractor checks the release commit as well as the version number.
// Lake has its own version number in the pinned Lean distribution.
const leanCommit = "611c117bfaf7b7ae1cfcf246ce6fba31e8f509e9"

type versionProbe struct {
	name, required, pattern, remedy string
	command                         []string
}

func versionProbes() ([]versionProbe, error) {
	mod, err := fsm.Toolchain.ReadFile("go.mod")
	if err != nil {
		return nil, err
	}
	goPin := regexp.MustCompile(`(?m)^go[ \t]+(\S+)`).FindSubmatch(mod)
	extractorPin := regexp.MustCompile(`(?m)^[ \t]*(?:require[ \t]+)?github\.com/franchb/lean-go[ \t]+(v\S+)`).FindSubmatch(mod)
	lean, ok := strings.CutPrefix(strings.TrimSpace(fsm.LeanToolchain), "leanprover/lean4:v")
	if goPin == nil || extractorPin == nil || !ok || lean == "" {
		return nil, fmt.Errorf("missing Go, lean-go or Lean pin in embedded toolchain")
	}
	goVersion, extractor := "go"+string(goPin[1]), string(extractorPin[1])
	lakeVersion := "5.0.0-src+" + leanCommit[:7]
	quote := regexp.QuoteMeta
	return []versionProbe{
		{"Go", goVersion, `^go version ` + quote(goVersion) + ` \S+$`,
			"put the required Go release first on PATH", []string{"go", "version"}},
		{"Lean", lean + " commit " + leanCommit, `^Lean \(version ` + quote(lean) + `, [^,]+, commit ` + leanCommit + `, Release\)$`,
			"install the pinned Lean release and put its bin directory on PATH", []string{"lean", "--version"}},
		{"Lake", lakeVersion + " (Lean " + lean + ")", `^Lake version ` + quote(lakeVersion) + ` \(Lean version ` + quote(lean) + `\)$`,
			"use Lake bundled with the pinned Lean release", []string{"lake", "--version"}},
		{"lean-go", extractor + " built with " + goVersion,
			`^lean-go ` + quote(strings.TrimPrefix(extractor, "v")) + ` \(` + quote(extractor) + `\) ` + quote(goVersion) + ` pipeline \S+$`,
			"check Go and populate the module cache for github.com/franchb/lean-go@" + extractor + " before running offline", []string{"go", "tool", "lean-go", "--version"}},
	}, nil
}

// Invoking an elan proxy directly can install a missing toolchain. The
// explicit "elan run" form only installs when given --install.
func leanProbeCommand(path string, args []string) []string {
	tool, err := os.Stat(path)
	if err != nil {
		return args
	}
	elan, _ := exec.LookPath("elan")
	for _, proxy := range []string{filepath.Join(filepath.Dir(path), "elan"), elan} {
		if info, err := os.Stat(proxy); err == nil && os.SameFile(tool, info) {
			return append([]string{proxy, "run", strings.TrimSpace(fsm.LeanToolchain)}, args...)
		}
	}
	return args
}

func (p versionProbe) detect(dir string) (string, error) {
	args := p.command
	path, err := exec.LookPath(args[0])
	if err != nil {
		return "", err
	}
	if args[0] == "lean" || args[0] == "lake" {
		args = leanProbeCommand(path, args)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly",
		"GOPROXY=off", "GONOPROXY=none", "GOSUMDB=off", "GOVCS=*:off",
		"ELAN_NO_UPDATE_CHECK=1", "ELAN_TOOLCHAIN="+strings.TrimSpace(fsm.LeanToolchain))
	data, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return strings.TrimSpace(string(data)), err
}

func (p versionProbe) check(w io.Writer, dir string) bool {
	got, err := p.detect(dir)
	ok := err == nil && regexp.MustCompile(p.pattern).MatchString(got)
	status := "OK"
	if !ok {
		status = "FAIL"
	}
	if got == "" {
		got = "unavailable"
	}
	// Go prints "downloading" before it checks GOPROXY, even when offline.
	if err != nil && strings.Contains(got, "module lookup disabled by GOPROXY=off") {
		got = "missing from the local module cache (GOPROXY=off)"
	}
	fmt.Fprintf(w, "%s %s  required %s  detected %s\n", status, p.name, p.required, got)
	if err != nil {
		fmt.Fprintf(w, "  %v\n", err)
	}
	if !ok {
		fmt.Fprintf(w, "  %s\n", p.remedy)
	}
	return ok
}

func preflight(w io.Writer) error {
	probes, err := versionProbes()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "lean-go-fsm-preflight-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.CopyFS(dir, fsm.Toolchain); err != nil {
		return err
	}
	ok := true
	for _, p := range probes {
		if !p.check(w, dir) {
			ok = false
		}
	}
	if version, set := os.LookupEnv("LEAN_GO_TOOLCHAIN"); set && "leanprover/lean4:v"+version != strings.TrimSpace(fsm.LeanToolchain) {
		fmt.Fprintf(w, "FAIL LEAN_GO_TOOLCHAIN=%q overrides the extractor's compiler, unset it before generation\n", version)
		ok = false
	}
	if !ok {
		return fmt.Errorf("toolchain preflight failed")
	}
	return nil
}
