package gofactory

import (
	"encoding/hex"
	"strings"
)

// Escape already-capitalized labels, reserved Lean tokens, and the escape prefix
// so distinct upstream labels always have distinct Lean constructors.
func PlainConstructor(name string) string {
	id := strings.ToUpper(name[:1]) + name[1:]
	if name == id || id == "Prop" || id == "Sort" || id == "Type" || strings.HasPrefix(id, "Raw_") {
		return "Raw_" + name
	}
	return id
}

// Keep readable constructor names where possible and reserve one prefix for UTF-8 bytes.
func Constructor(label string) string {
	if PlainIdentifier.MatchString(label) {
		if name := PlainConstructor(label); !strings.HasPrefix(name, "GoLabel_") {
			return name
		}
	}
	return "GoLabel_" + hex.EncodeToString([]byte(label))
}
