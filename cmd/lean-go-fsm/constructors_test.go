package main

import (
	"bytes"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestConstructorsPreservePayloadTypes(t *testing.T) {
	src := `package native
type Input struct{}
type Header struct{ Part uint32 }
func InputAck(part uint32, attempt uint64) Input { return Input{} }
func InputFrame(h Header) Input { return Input{} }
`
	f, err := parser.ParseFile(token.NewFileSet(), "types.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var api bytes.Buffer
	if _, err := writeConstructors(&api, f, "Input", "Data"); err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{"type Header = native.Header", "InputAck(part uint32, attempt uint64) Input { return native.InputAck(part, attempt) }", "InputFrame(h Header) Input { return native.InputFrame(h) }"} {
		if !strings.Contains(api.String(), fragment) {
			t.Errorf("missing %q in %s", fragment, api.String())
		}
	}
}
