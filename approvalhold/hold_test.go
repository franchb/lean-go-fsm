package approvalhold

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func TestLastAttemptSurvivesRestoreAndCannotWrap(t *testing.T) {
	hold := New[*string](0)
	hold.data.Attempt = math.MaxUint64 - 1
	held, token, err := hold.Prepare(nil)
	if err != nil || token != (Token{0, math.MaxUint64}) {
		t.Fatalf("last token = %v, %v", token, err)
	}
	for _, pending := range []bool{true, false} {
		b, err := json.Marshal(held)
		if err != nil {
			t.Fatal(err)
		}
		var restored Hold[*string]
		if err := json.Unmarshal(b, &restored); err != nil || restored != held {
			t.Fatalf("restore = %v, %v", restored, err)
		}
		wantErr := ErrExhausted
		if pending {
			wantErr = ErrBusy
		}
		if next, _, err := restored.Prepare(nil); !errors.Is(err, wantErr) || next != restored {
			t.Fatalf("prepare with final attempt = %v, %v", next, err)
		}
		if pending {
			after, command, ok := restored.Approve(token)
			if !ok || command != nil {
				t.Fatal("lost pending nil command")
			}
			held = after
		}
	}
}

func TestRejectIncompleteDecisionAndSnapshot(t *testing.T) {
	held, token, err := New[int](0).Prepare(9)
	if err != nil {
		t.Fatal(err)
	}
	for _, broken := range []string{`{"attempt":1}`, `{"owner":0}`, `{"owner":0,"attempt":0}`} {
		got := token
		if err := json.Unmarshal([]byte(broken), &got); err == nil || got != token {
			t.Fatalf("invalid decision %s changed %v", broken, got)
		}
	}
	for _, field := range []string{"phase", "owner", "attempt", "command"} {
		data, err := json.Marshal(held)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		delete(fields, field)
		broken, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		got := held
		if err := json.Unmarshal(broken, &got); err == nil || got != held {
			t.Fatalf("missing %s changed %v", field, got)
		}
	}
}
