package workflow

import (
	"bytes"
	"fmt"
)

// UpgradeRecord identifies a snapshot change between two command commits.
type UpgradeRecord struct {
	Ordinal, Version int64
	Name             string
	Before, After    []byte
}

type boundaries struct {
	pending []UpgradeRecord
	plans   map[string]UpgradePlan
}

func newBoundaries(base int64, records []UpgradeRecord, plans []UpgradePlan) (boundaries, error) {
	b := boundaries{pending: records, plans: make(map[string]UpgradePlan)}
	for _, plan := range plans {
		if _, ok := b.plans[plan.Name]; ok {
			return boundaries{}, fmt.Errorf("%w: duplicate upgrade plan %q", ErrDiverged, plan.Name)
		}
		b.plans[plan.Name] = plan
	}
	for i, u := range records {
		if u.Ordinal != base+int64(i)+1 {
			return boundaries{}, fmt.Errorf("%w: upgrade ordinal %d", ErrDiverged, u.Ordinal)
		}
	}
	return b, nil
}

func (b *boundaries) apply(version int64, raw []byte) ([]byte, error) {
	for len(b.pending) > 0 && b.pending[0].Version == version {
		u := b.pending[0]
		p, ok := b.plans[u.Name]
		if !ok || !bytes.Equal(u.Before, raw) {
			return nil, fmt.Errorf("%w: missing plan or unexpected input for %q at version %d", ErrDiverged, u.Name, version)
		}
		next, err := p.convert(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrDiverged, err)
		}
		if !bytes.Equal(u.After, next) {
			return nil, fmt.Errorf("%w: upgrade %q at version %d", ErrDiverged, u.Name, version)
		}
		delete(b.plans, u.Name)
		b.pending = b.pending[1:]
		raw = next
	}
	return raw, nil
}
