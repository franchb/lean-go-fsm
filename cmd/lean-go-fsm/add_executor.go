package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed flat_executor.lean.tmpl
var flatExecutorCheck string

// addExecutor publishes a replayable Lean project. Evaluate a private copy
// so the derived plans and the subsequent proofs concern the very same rows.
func addExecutor(machine, phasesFile, dest string) error {
	machine, err := filepath.Abs(machine)
	if err != nil {
		return err
	}
	phases, err := os.ReadFile(phasesFile)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "fsm-add-executor-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	c, err := copyProject(machine, work)
	if err != nil {
		return err
	}
	if err := augmentExecutor(work, c, phases); err != nil {
		return err
	}

	dest = filepath.Clean(dest)
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".lean-go-fsm-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.CopyFS(stage, os.DirFS(work)); err != nil {
		return err
	}
	return publishGenerated(stage, dest)
}

func augmentExecutor(work string, c contract, phases []byte) error {
	path := filepath.Join(work, "proof-contract.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	extended, err := extendExecutorContract(data)
	if err != nil {
		return err
	}
	name := strings.ReplaceAll(c.Module, ".", "/")
	source := filepath.Join(work, c.Source, name+".lean")
	table, err := exportWithDriver(source, exportDriver+"\n"+flatExecutorCheck)
	if err != nil {
		return err
	}
	bindings, expected, proofs, err := renderLeanExecutor(table, phases)
	if err != nil {
		return err
	}
	original, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err := os.WriteFile(source, bytes.Join([][]byte{original, bindings, nil}, []byte("\n")), 0644); err != nil {
		return err
	}
	for suffix, body := range map[string][]byte{"ExecutorContract": expected, "ExecutorProofs": proofs} {
		file := filepath.Join(work, c.Proof, name+suffix+".lean")
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			return err
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			return fmt.Errorf("executor proof module already exists: %s%s", c.Module, suffix)
		}
		if err := os.WriteFile(file, body, 0644); err != nil {
			return err
		}
	}
	return os.WriteFile(path, extended, 0644)
}

// Do not silently remove unknown fields or normalize duplicate keys when
// extending the strict v1 document. gen checks the full contract with lean-go.
func extendExecutorContract(data []byte) ([]byte, error) {
	var c contract
	if err := jsonv2.Unmarshal(data, &c, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("executor proof contract: %w", err)
	}
	if c.Schema != "lean-go-proof-contract/v1" || len(c.Claims) == 0 {
		return nil, fmt.Errorf("expected a v1 proof contract with domain claims")
	}
	if err := c.checkExecutor(); err != nil {
		return nil, err
	}
	if c.executor != noExecutor || c.mentionsClaim(chartClaims) {
		return nil, fmt.Errorf("add-executor requires a flat machine without an executor")
	}
	enabled := c.Module + ".enabled"
	if !slices.Contains(c.Roots, enabled) {
		c.Roots = append(c.Roots, enabled)
	}
	for _, root := range executorRoots {
		c.Roots = append(c.Roots, c.Module+"."+root)
	}
	for _, pair := range executorClaims {
		c.Claims = append(c.Claims, proofClaim{c.Module + "Proofs." + pair[0], c.Module + "Contract." + pair[1]})
	}
	if len(c.Roots) > 64 || len(c.Claims) > 64 {
		return nil, fmt.Errorf("adding the executor exceeds the v1 limit of 64 roots or 64 claims")
	}
	if err := c.checkExecutor(); err != nil {
		return nil, err
	}
	out, err := json.MarshalIndent(c, "", "  ")
	return append(out, '\n'), err
}
