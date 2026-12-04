package durable

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/effectpayload"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func TestUploadPayloadVersions(t *testing.T) {
	data := m.Data{Part: 0, Attempt: math.MaxUint64}
	raw, err := encodePayload(data)
	if err != nil {
		t.Fatal(err)
	}
	const current = `[2,{"part":0,"attempt_id":18446744073709551615}]`
	if string(raw) != current {
		t.Fatalf("encoded %s", raw)
	}
	for _, wire := range []string{`{"Part":0,"Attempt":18446744073709551615}`, current} {
		if got, err := payloadDecoders.Decode([]byte(wire)); err != nil || got != data {
			t.Errorf("decoded %+v, %v", got, err)
		}
	}
	for _, wire := range []string{`{}`, `{"Part":0,"Attempt":null}`, `[2,{"part":0,"Attempt":1}]`, `[2,{"attempt_id":0}]`, `[2,{"part":0,"attempt_id":"1"}]`} {
		if _, err := payloadDecoders.Decode([]byte(wire)); err == nil {
			t.Errorf("accepted %s", wire)
		}
	}
}

func TestUnknownPayloadVersionStaysQueued(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outbox.db")
	s := openStore(t, path)
	const future = `[99,{"part":42,"future_attempt":7}]`
	queueFutureHead(t, s, future)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	want := []queuedEffect{{1, 0, "SendPart", future}, {2, 0, "ArmTimer", `[2,{"part":42,"attempt_id":18446744073709551615}]`}}
	for i := range 2 {
		s := openStore(t, path)
		ok, err := s.DeliverNext(t.Context(), "upload", func(context.Context, Delivery) error { t.Fatal("called handler for blocked outbox"); return nil })
		var unknown *effectpayload.UnknownVersionError
		if ok || !errors.As(err, &unknown) || unknown.Version != 99 {
			t.Fatalf("DeliverNext = %v, %v", ok, err)
		}
		if got := queuedEffects(t, s); !slices.Equal(got, want) {
			t.Fatalf("queue after attempt %d = %+v", i, got)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func queueFutureHead(t *testing.T, s *Store, future string) {
	t.Helper()
	waiting(t, s)
	if _, err := s.db.Exec("UPDATE outbox SET payload=? WHERE upload_id='upload' AND version=1", []byte(future)); err != nil {
		t.Fatal(err)
	}
}

func TestDeliverAnySkipsUndecodableHead(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "outbox.db"))
	queueFutureHead(t, s, `[99,{}]`)
	// Leave one healthy upload behind the incompatible head. An empty string
	// is a valid upload ID and DeliverNext must still scope to it.
	if err := s.Create(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.DeliverNext(t.Context(), "", func(context.Context, Delivery) error {
		t.Fatal("empty upload received another upload's action")
		return nil
	}); ok || err != nil {
		t.Fatalf("empty upload = %v, %v", ok, err)
	}
	if err := s.Apply(t.Context(), "", 0, m.InputBegin(23)); err != nil {
		t.Fatal(err)
	}
	ok, err := s.DeliverAny(t.Context(), func(_ context.Context, d Delivery) error {
		want := Delivery{ID: ActionID{UploadID: "", Version: 1}, Kind: "SendPart", Data: m.Data{Part: 23}}
		if d != want {
			t.Fatalf("discovered %+v, want %+v", d, want)
		}
		return nil
	})
	if !ok || err != nil {
		t.Fatalf("healthy delivery = %v, %v", ok, err)
	}
	ok, err = s.DeliverAny(t.Context(), func(context.Context, Delivery) error {
		t.Fatal("called handler while the first action is undecodable")
		return nil
	})
	var unknown *effectpayload.UnknownVersionError
	if ok || !errors.As(err, &unknown) || unknown.Version != 99 {
		t.Fatalf("blocked outbox = %v, %v", ok, err)
	}
}

type queuedEffect struct {
	version, index int
	kind, wire     string
}

func queuedEffects(t *testing.T, store *Store) []queuedEffect {
	t.Helper()
	rows, err := store.db.Query("SELECT version, action_index, kind, payload FROM outbox WHERE upload_id='upload' ORDER BY version, action_index")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var result []queuedEffect
	for rows.Next() {
		var r queuedEffect
		if err := rows.Scan(&r.version, &r.index, &r.kind, &r.wire); err != nil {
			t.Fatal(err)
		}
		result = append(result, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}
