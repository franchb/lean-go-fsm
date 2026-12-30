package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const domainSpec = `{
  "schema":"lean-go-proof-contract/v1",
  "source_dir":"src",
  "proof_dir":"requirements",
  "module":"Access",
  "roots":["Access.stepResult","Access.inState"],
  "claims":[{"theorem":"Domain.unique","expected":"Rules.unique"}]
}`

func TestExtendExecutorContract(t *testing.T) {
	for _, input := range []string{domainSpec, strings.Replace(domainSpec, `"Access.inState"`, `"Access.inState","Access.enabled"`, 1)} {
		data, err := extendExecutorContract([]byte(input))
		if err != nil {
			t.Fatal(err)
		}
		var got contract
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.Module != "Access" || got.Source != "src" || got.Proof != "requirements" ||
			len(got.Claims) != 20 || got.Claims[0] != (proofClaim{"Domain.unique", "Rules.unique"}) {
			t.Fatalf("lost original contract: %s", data)
		}
		if !slices.Equal(got.Roots, []string{"Access.stepResult", "Access.inState", "Access.enabled",
			"Access.handlerFor", "Access.transactionalActions", "Access.externalActions", "Access.releaseActions"}) {
			t.Fatalf("unexpected roots: %v", got.Roots)
		}
		if _, err := extendExecutorContract(data); err == nil {
			t.Fatal("added a second executor")
		}
	}
}

func TestExecutorExtensionRejectsInvalidContract(t *testing.T) {
	for _, edit := range [][2]string{
		{`"schema":`, `"mode":"chart","schema":`},
		{`"module":`, `"module":"Other","module":`},
		{`"theorem":`, `"weak":true,"theorem":`},
		{`"expected":`, `"expected":"Other.weak","expected":`},
		{`"claims":`, `"Claims":`},
		{`contract/v1`, `contract/v2`},
		{`"Access.inState"`, `"Access.openResult"`},
		{`"Domain.unique"`, `"AccessProofs.validChart"`},
	} {
		input := strings.Replace(domainSpec, edit[0], edit[1], 1)
		if _, err := extendExecutorContract([]byte(input)); err == nil {
			t.Fatalf("invalid contract accepted: %s", input)
		}
	}
}
