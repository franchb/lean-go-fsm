package uploadhandler

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	a "example.org/fsm-consumer/uploadadapter"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
	w "github.com/franchb/lean-go-fsm/workflow"
)

type raceAdapter = fsmtest.TypedAdapter[json.RawMessage, Data, Effect]
type observation = fsmtest.TypedObservation[Data, Effect]

// Use the independent serial JSON handler as the reference. The raced
// implementation uses generated workflow commands and the SQL journal.
func serialUpload() raceAdapter {
	var effects []Effect
	h := New(func(e Effect) { effects = append(effects, e) })
	return raceAdapter{
		Send: func(_ string, b json.RawMessage) (bool, string, error) {
			d, err := h.HandleExplained(b)
			return d.Accepted(), d.Reason.String(), err
		},
		Observe: func() (observation, error) {
			s := h.Snapshot()
			return observation{State: s.State, Data: s.Data, Effects: effects}, nil
		},
	}
}

func durableUpload(t *testing.T) raceAdapter {
	t.Helper()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upload.db")
	s, err := w.SQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s != nil {
			s.Close()
		}
	})
	raw, start, err := a.Start(m.Data{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "u", raw, start...); err != nil {
		t.Fatal(err)
	}
	api := a.Contract("upload/test")
	send := func(id string, b json.RawMessage) (bool, string, error) {
		var r request
		if err := json.Unmarshal(b, &r); err != nil {
			return false, "", err
		}
		input, err := r.input()
		if err != nil {
			return false, "", err
		}
		wire, err := api.Command(a.Command{Input: input})
		if err != nil {
			return false, "", err
		}
		for {
			rev, _, err := w.LoadRevision(ctx, s, "u")
			if err != nil {
				return false, "", err
			}
			receipt, err := w.DispatchAt(ctx, s, "u", id, wire, rev, api.Step)
			if errors.Is(err, w.ErrStaleRevision) {
				continue
			}
			if err != nil {
				return false, "", err
			}
			reason := receipt.Reason
			if receipt.Accepted {
				reason = m.RejectionReasonNone().String()
			}
			return receipt.Accepted, reason, nil
		}
	}
	observe := func() (observation, error) {
		h, err := w.ReadHistory(ctx, s, "u")
		if err != nil {
			return observation{}, err
		}
		snapshot, err := a.Restore(h.Snapshot)
		if err != nil {
			return observation{}, err
		}
		got := observation{State: snapshot.State.String(), Data: Data(snapshot.Data)}
		for _, entry := range h.Entries {
			for _, e := range entry.Decision.Effects {
				var p a.EffectPayload
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					return observation{}, err
				}
				got.Effects = append(got.Effects, Effect{strings.TrimPrefix(e.Kind, "Upload.Action."), Data(p.Payload)})
			}
		}
		return got, nil
	}
	return raceAdapter{Send: send, Observe: observe, Reference: serialUpload, CommitCount: func() (int, error) {
		v, _, err := s.Load(ctx, "u")
		return int(v), err
	}, Restart: func() error {
		if err := s.Close(); err != nil {
			return err
		}
		var err error
		s, err = w.SQLite(ctx, path)
		return err
	}}
}

func TestTypedSQLiteRecovery(t *testing.T) {
	spec := fsmtest.LoadTyped(t, "testdata/upload-reasons.json", "Upload")
	fsmtest.CheckTyped(t, spec, durableUpload, fsmtest.RestartAndRetry(), fsmtest.ConcurrentCommands(), fsmtest.ConcurrentRetries())
}
