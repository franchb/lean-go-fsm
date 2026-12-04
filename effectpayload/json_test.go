package effectpayload_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/franchb/lean-go-fsm/effectpayload"
)

func TestDecodeDispatch(t *testing.T) {
	decoders := effectpayload.Decoders[string]{
		1: func(raw json.RawMessage) (string, error) { return "old " + string(raw), nil },
		2: func(raw json.RawMessage) (string, error) { return "new " + string(raw), nil },
	}
	for _, tc := range []struct{ raw, want string }{
		{"  {\"n\":0}\n", "old {\"n\":0}"},
		{"[1,{}]", "old {}"},
		{"[2,18446744073709551615]", "new 18446744073709551615"},
	} {
		if got, err := decoders.Decode([]byte(tc.raw)); err != nil || got != tc.want {
			t.Errorf("Decode(%s) = %q, %v", tc.raw, got, err)
		}
	}
}

func TestInvalidEnvelope(t *testing.T) {
	if _, err := effectpayload.Encode(0, struct{}{}); err == nil {
		t.Fatal("encoded version zero")
	}
	decoders := effectpayload.Decoders[int]{1: func(json.RawMessage) (int, error) { t.Fatal("invalid envelope reached decoder"); return 0, nil }}
	for _, raw := range []string{"", "{", "null", "[]", "[1]", "[1,{},0]", "[0,{}]", "[null,{}]", "[-1,{}]", "[1.5,{}]", "[4294967296,{}]", "[\"1\",{}]", "[1,{}] {}"} {
		_, err := decoders.Decode([]byte(raw))
		var unknown *effectpayload.UnknownVersionError
		if err == nil || errors.As(err, &unknown) {
			t.Errorf("Decode(%q) = %v, want malformed payload error", raw, err)
		}
	}
	_, err := decoders.Decode([]byte("[4294967295,null]"))
	var unknown *effectpayload.UnknownVersionError
	if !errors.As(err, &unknown) || unknown.Version != 4294967295 {
		t.Fatalf("unknown version = %v", err)
	}
}
