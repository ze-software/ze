// Design: docs/architecture/static-routes.md -- routing table config parsing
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

const (
	// ConfigRoot is the top-level YANG container holding named routing tables
	// and standalone fwmark routing rules (`routing { table ...; rule ...; }`).
	ConfigRoot = "routing"
	// TableListKey is the YANG list key under ConfigRoot holding named tables.
	TableListKey = "table"
	// RuleListKey is the YANG list key under ConfigRoot holding routing rules.
	RuleListKey = "rule"
	// TableConfigPath is the slash-separated tree path to `routing { table }`.
	TableConfigPath = ConfigRoot + "/" + TableListKey
	// RuleConfigPath is the slash-separated tree path to `routing { rule }`.
	RuleConfigPath = ConfigRoot + "/" + RuleListKey
)

// ParseConfig parses the `routing { table <name> { ... } }` config JSON
// (map format from Tree.ToPluginMap). The tree shape is:
//
//	{"routing": {"table": {"<name>": {"id": <number>, "description": "...", "static": {...}}}, "rule": {...}}}
//
// Lists are keyed maps (list key = map key), not arrays. Empty payloads (`{}`,
// `{"routing":{}}`, `{"routing":{"table":{}}}`), sibling `rule` maps under
// `routing`, and augmented blocks inside each table entry (such as `static` and
// `description`) are tolerated cleanly. Non-map `routing` or `table` values are
// refused. The parser lives here rather than in the routing-table plugin
// because static resolves a route's table against the candidate routing section
// of the same commit, so a table and a route in it can be added in one
// transaction. It changes no state.
func ParseConfig(jsonData string) (map[string]uint32, error) {
	var tree map[string]any
	if err := json.Unmarshal([]byte(jsonData), &tree); err != nil {
		return nil, fmt.Errorf("unmarshal routing config: %w", err)
	}

	rawRouting, hasRouting := tree[ConfigRoot]
	// refuse-by-default: guards New -- an empty {} section is how a deleted routing root arrives, building a Registry with zero named tables.
	if !hasRouting {
		return map[string]uint32{}, nil
	}
	routingMap, ok := rawRouting.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("routing config: expected object, got %T", rawRouting)
	}

	rawTables, hasTables := routingMap[TableListKey]
	// refuse-by-default: guards New -- a routing container without a table list (for example rule-only or empty) builds a Registry with zero named tables.
	if !hasTables {
		return map[string]uint32{}, nil
	}
	tableMap, ok := rawTables.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("routing table config: expected object, got %T", rawTables)
	}

	tables := make(map[string]uint32, len(tableMap))
	for _, name := range slices.Sorted(maps.Keys(tableMap)) {
		value := tableMap[name]
		if name == "" {
			return nil, fmt.Errorf("routing table entry missing name")
		}
		if name == MainTableName {
			return nil, fmt.Errorf("routing table %q: name is built-in (maps to table 0)", name)
		}

		entry, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("routing table %q: invalid entry", name)
		}

		tableID, ok := configvalue.Int(entry["id"])
		if !ok {
			return nil, fmt.Errorf("routing table %q: missing or invalid id", name)
		}
		if tableID < 0 {
			return nil, fmt.Errorf("routing table %q: id %d out of uint32 range", name, tableID)
		}
		if tableID > math.MaxUint32 {
			return nil, fmt.Errorf("routing table %q: id %d out of uint32 range", name, tableID)
		}
		id := uint32(tableID)

		if _, err := ValidateTableID(id); err != nil {
			return nil, fmt.Errorf("routing table %q: %w", name, err)
		}

		tables[name] = id
	}

	return tables, nil
}
