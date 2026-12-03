package modeltable

import (
	"encoding/json"
	"fmt"
)

// Renames validates a complete, one-to-one map from removed IDs to new IDs.
// Both arguments must be validated v1 tables.
func ReNames(old, next Table, document []byte) (map[string]string, error) {
	if old.Machine != next.Machine {
		return nil, fmt.Errorf("cannot rename states across machines %q and %q", old.Machine, next.Machine)
	}
	var pairs [][]string
	if err := json.Unmarshal(document, &pairs); err != nil {
		return nil, fmt.Errorf("read state renames: %w", err)
	}
	if pairs == nil {
		return nil, fmt.Errorf("expected a JSON array of state rename pairs")
	}
	before, after := Names(old.States), Names(next.States)
	result, err := collectPairs(before, after, pairs)
	if err != nil {
		return nil, err
	}
	for _, id := range old.States {
		if !after[id] && result[id] == "" {
			return nil, fmt.Errorf("missing rename for removed state %q", id)
		}
	}
	return result, nil
}

func collectPairs(before, after map[string]bool, pairs [][]string) (map[string]string, error) {
	result := make(map[string]string, len(pairs))
	used := make(map[string]bool, len(pairs))
	for _, pair := range pairs {
		if len(pair) != 2 {
			return nil, fmt.Errorf("expected [oldID, newID], got %q", pair)
		}
		from, to := pair[0], pair[1]
		if !before[from] || after[from] {
			return nil, fmt.Errorf("rename source %q must be a removed state", from)
		}
		if before[to] || !after[to] {
			return nil, fmt.Errorf("rename target %q must be a newly added state", to)
		}
		if result[from] != "" || used[to] {
			return nil, fmt.Errorf("duplicate rename source or target in %q", pair)
		}
		result[from], used[to] = to, true
	}
	return result, nil
}

func Names(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}
