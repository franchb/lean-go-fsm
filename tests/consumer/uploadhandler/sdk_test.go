package uploadhandler_test

import (
	"encoding/json"
	"strings"
	"testing"

	"example.org/fsm-consumer/uploadhandler"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

type adapter = fsmtest.TypedAdapter[json.RawMessage, uploadhandler.Data, uploadhandler.Effect]

func connect(makeHandler factory, explained bool) adapter {
	var log []uploadhandler.Effect
	h := makeHandler(func(e uploadhandler.Effect) { log = append(log, e) })
	return adapter{
		Send: func(_ string, b json.RawMessage) (bool, string, error) {
			if explained {
				r, err := h.HandleExplained(b)
				return r.Accepted(), r.Reason.String(), err
			}
			ok, err := h.Handle(b)
			return ok, "", err
		},
		Observe: func() (fsmtest.TypedObservation[uploadhandler.Data, uploadhandler.Effect], error) {
			s := h.Snapshot()
			return fsmtest.TypedObservation[uploadhandler.Data, uploadhandler.Effect]{State: s.State, Data: s.Data, Effects: log}, nil
		},
	}
}

func TestUploadTypedSDK(t *testing.T) {
	for _, tc := range []struct {
		file      string
		explained bool
		counts    fsmtest.TypedCoverage
	}{
		{"upload.json", false, fsmtest.TypedCoverage{Classes: 14, Cases: 2, Steps: 16}},
		{"upload-reasons.json", true, fsmtest.TypedCoverage{Classes: 14, Reasons: 7, Cases: 3, Steps: 23}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			spec := fsmtest.LoadTyped(t, "testdata/"+tc.file, "Upload")
			if got := spec.Coverage(); got != tc.counts {
				t.Fatal(got)
			}
			options := []fsmtest.Option{fsmtest.AllTransitions(), fsmtest.RefusedCommands(), fsmtest.CheckEffects()}
			if tc.explained {
				options = append(options, fsmtest.CheckReasons())
			}
			fsmtest.CheckTyped(t, spec, func(t *testing.T) adapter {
				return connect(func(deliver func(uploadhandler.Effect)) handler { return uploadhandler.New(deliver) }, tc.explained)
			}, options...)
		})
	}
}

func TestTypedSDKDetectsDefects(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		make factory
		want string
	}{
		{"stale acknowledgement", fixtures, func(deliver func(uploadhandler.Effect)) handler {
			return usesCurrentAttempt{uploadhandler.New(deliver)}
		}, "staleAck"},
		{"effect argument", fixtures, func(deliver func(uploadhandler.Effect)) handler {
			return uploadhandler.New(func(e uploadhandler.Effect) {
				if e.Kind == "CancelTimer" && e.Payload.Attempt == 8 {
					e.Payload.Attempt = 7
				}
				deliver(e)
			})
		}, "matchingAck"},
		{"reason", reasonFixtures, func(deliver func(uploadhandler.Effect)) handler { return swappedAckReasons{uploadhandler.New(deliver)} }, "reason Upload.RejectionReason.FutureAck, want Upload.RejectionReason.StaleAck"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec, err := fsmtest.ParseTyped(tc.data, "Upload")
			if err != nil {
				t.Fatal(err)
			}
			err = fsmtest.ReplayTyped(spec, func() adapter { return connect(tc.make, tc.name == "reason") })
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted %s, got %v", tc.want, err)
			}
		})
	}
}
