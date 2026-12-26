package gotable

import (
	"errors"
	"reflect"
	"strings"
)

// ErrReplayRequired means the new monitor needs history absent from this checkpoint.
var ErrReplayRequired = errors.New("monitor rules changed: replay required")

// MigrateMonitor validates a trusted checkpoint against the original Write
// document, then moves its memory to a compatible effective declaration.
// Direct restore remains bound to the exact declaration. Use the effective
// table returned by Upgrade so prior obligations are retained.
func MigrateMonitor(previous, effective string, checkpoint []byte) (*Monitor, error) {
	old, err := RestoreMonitor(previous, checkpoint)
	if err != nil {
		return nil, err
	}
	flags, err := migrationFlags(previous, effective, old.saved.State, old.saved.Flags)
	if err != nil {
		return nil, err
	}
	next, err := prepareMonitor(effective)
	if err != nil {
		return nil, err
	}
	next.saved.State = old.saved.State
	next.saved.Flags = flags
	return next, nil
}

func migrationFlags(previous, effective, state string, flags []bool) ([]bool, error) {
	before, err := Read(strings.NewReader(previous))
	if err != nil {
		return nil, err
	}
	after, err := Read(strings.NewReader(effective))
	if err != nil {
		return nil, err
	}
	if _, err = Upgrade(before, after); err != nil {
		return nil, err
	}
	if before.StrictCoverage && !after.StrictCoverage || !reflect.DeepEqual(before.Progress, after.Progress) {
		return nil, ErrReplayRequired
	}
	if after.InferenceLimit > 0 && len(after.Properties) > len(before.Properties) {
		inferred, err := InferMemory(before, after)
		if err != nil {
			return nil, err
		}
		if flags == nil {
			return nil, nil
		}
		return inferred.resolve(state, flags)
	}
	return mapFlags(before.Properties, after.Properties, flags)
}

// Match the full rule, including reset and revoke events. Consume each
// occurrence once so duplicates cannot hide an added or removed obligation.
func mapFlags(before, after []Property, flags []bool) ([]bool, error) {
	if len(before) != len(after) {
		return nil, ErrReplayRequired
	}
	used := make([]bool, len(before))
	mapped := make([]bool, len(after))
	for i, p := range after {
		found := false
		for j, q := range before {
			if !used[j] && reflect.DeepEqual(p, q) {
				used[j], found = true, true
				if flags != nil {
					mapped[i] = flags[j]
				}
				break
			}
		}
		if !found {
			return nil, ErrReplayRequired
		}
	}
	return mapped, nil
}
