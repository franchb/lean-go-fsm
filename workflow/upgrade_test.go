package workflow

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"
)

func TestUpgradeChain(t *testing.T) {
	ctx := t.Context()
	store, err := SQLite(ctx, filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Create(ctx, "run", []byte("v1")); err != nil {
		t.Fatal(err)
	}
	plan := func(old, next string) UpgradePlan {
		return UpgradePlan{Name: next, Convert: func(raw []byte) ([]byte, error) {
			// A converter can reuse its private buffer.
			copy(raw, next)
			return raw, nil
		}, Check: func(before, after []byte) error {
			if string(before) != old || string(after) != next {
				return errors.New("unexpected format")
			}
			return nil
		}}
	}
	second, third := plan("v1", "v2"), plan("v2", "v3")
	if err := UpgradeRun(ctx, store, "run", 0, []byte("v1"), second); err != nil {
		t.Fatal(err)
	}
	if err := UpgradeRun(ctx, store, "run", 0, []byte("v1"), third); !errors.Is(err, ErrStaleUpgrade) {
		t.Fatal(err)
	}
	if err := UpgradeRun(ctx, store, "run", 0, []byte("v2"), second); !errors.Is(err, ErrStaleUpgrade) {
		t.Fatal(err)
	}
	if err := UpgradeRun(ctx, store, "run", 0, []byte("v2"), third); err != nil {
		t.Fatal(err)
	}
	h, err := ReadHistory(ctx, store, "run")
	if err != nil || len(h.Upgrades) != 2 || h.Version != 0 {
		t.Fatal(h, err)
	}
	step := func([]byte, string) (Decision, error) {
		t.Fatal("upgrade dispatched a command")
		return Decision{}, nil
	}
	if got, err := h.Replay(step, third, second); err != nil || !bytes.Equal(got, []byte("v3")) {
		t.Fatal(string(got), err)
	}
	if _, err := h.Replay(step, second, second); !errors.Is(err, ErrDiverged) {
		t.Fatal(err)
	}
	h.Upgrades[1].After[0] = '!'
	if _, err := h.Replay(step, second, third); !errors.Is(err, ErrDiverged) {
		t.Fatal(err)
	}
}
