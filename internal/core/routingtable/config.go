// Design: docs/architecture/static-routes.md -- routing-table config parsing
// Related: registry.go -- the Registry a parsed config builds

package routingtable

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/ze-software/ze/internal/core/configvalue"
)

// ConfigRoot is the config root that defines the named routing tables.
const ConfigRoot = "routing-table"

// ParseConfig parses the top-level `list routing-table` config JSON
// (map format from Tree.ToPluginMap). The tree shape is:
//
//	{"routing-table": {"<name>": {"id": <number>, "description": "...", "static": {...}}}}
//
// Lists are keyed maps (list key = map key), not arrays. Augmented sibling
// blocks inside each table entry (such as `static`) and optional leaves (such
// as `description`) are tolerated. The parser lives here rather than in the
// routing-table plugin because static resolves a route's table against the
// candidate routing-table section of the same commit, so a table and a route
// in it can be added in one transaction. It changes no state.
func ParseConfig(jsonData string) (map[string]uint32, error) {
	var tree map[string]any
	if err := json.Unmarshal([]byte(jsonData), &tree); err != nil {
		return nil, fmt.Errorf("unmarshal routing-table config: %w", err)
	}

	rtTree, ok := tree[ConfigRoot].(map[string]any)
	if !ok {
		return map[string]uint32{}, nil
	}

	tables := make(map[string]uint32, len(rtTree))
	for _, name := range slices.Sorted(maps.Keys(rtTree)) {
		value := rtTree[name]
		if name == "" {
			return nil, fmt.Errorf("routing-table entry missing name")
		}
		if name == MainTableName {
			return nil, fmt.Errorf("routing-table %q: name is built-in (maps to table 0)", name)
		}

		entry, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("routing-table %q: invalid entry", name)
		}

		tableID, ok := configvalue.Int(entry["id"])
		if !ok {
			return nil, fmt.Errorf("routing-table %q: missing or invalid id", name)
		}
		if tableID < 0 {
			return nil, fmt.Errorf("routing-table %q: id %d out of uint32 range", name, tableID)
		}
		if tableID > math.MaxUint32 {
			return nil, fmt.Errorf("routing-table %q: id %d out of uint32 range", name, tableID)
		}
		id := uint32(tableID)

		if _, err := ValidateTableID(id); err != nil {
			return nil, fmt.Errorf("routing-table %q: %w", name, err)
		}

		tables[name] = id
	}

	return tables, nil
}
