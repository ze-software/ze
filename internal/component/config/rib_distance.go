// Design: docs/architecture/rib/unified-locrib.md -- administrative distance resolution
// Related: schema_defaults.go -- ApplyDefaults reads YANG default leaves
// Related: ../sysrib/yang/ze-rib-conf.yang -- single source of rib/distance defaults

package config

import (
	"fmt"
	"math"
	"strconv"
)

const ribDistanceSchemaPath = "rib/distance"

// ResolveRIBDistances reads administrative distances from tree["rib"]["distance"]
// and populates any omitted leaves from schema's rib/distance YANG defaults via
// ApplyDefaults. Every uint8 leaf under rib/distance is discovered from schema,
// including any external YANG augments, with no hardcoded protocol list.
//
// When schema is nil, YANGSchema() is loaded. When rib/distance is absent from
// schema (for example, in a minimal build without ze-rib-conf), ResolveRIBDistances
// returns an empty map and a nil error so callers can enforce fail-closed behavior
// if multiple routing protocols are configured.
//
// The input tree is never mutated.
func ResolveRIBDistances(tree map[string]any, schema *Schema) (map[string]uint8, error) {
	if schema == nil {
		var err error
		schema, err = YANGSchema()
		if err != nil {
			return nil, fmt.Errorf("rib distance: load schema: %w", err)
		}
	}

	node := schema.LookupTokenPath([]string{"rib", "distance"})
	if node == nil {
		// refuse-by-default: guards ApplyDefaults -- ze-rib-conf may be compiled out in minimal builds; empty map signals absent schema so callers fail closed when >1 routing protocol is configured
		return map[string]uint8{}, nil
	}
	distNode, ok := node.(*ContainerNode)
	if !ok {
		return nil, fmt.Errorf("rib distance: schema node %s is %T, want *ContainerNode", ribDistanceSchemaPath, node)
	}

	declared := make(map[string]any)
	if ribRaw, present := tree["rib"]; present && ribRaw != nil {
		ribMap, ok := ribRaw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("rib distance: rib section holds %T, not an object", ribRaw)
		}
		if distRaw, present := ribMap["distance"]; present && distRaw != nil {
			distMap, ok := distRaw.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("rib distance: distance section holds %T, not an object", distRaw)
			}
			for proto, v := range distMap {
				if proto == inactiveMembersKey {
					continue
				}
				declared[proto] = v
			}
		}
	}

	ApplyDefaults(declared, distNode)

	result := make(map[string]uint8, len(declared))
	for proto, v := range declared {
		num, err := parseRIBDistanceUint8(v)
		if err != nil {
			return nil, fmt.Errorf("rib distance %s: %w", proto, err)
		}
		result[proto] = num
	}

	return result, nil
}

// parseRIBDistanceUint8 decodes a distance value arriving from JSON (float64),
// direct config tree delivery (int/int64/uint8/uint64), or YANG defaults (string).
func parseRIBDistanceUint8(v any) (uint8, error) {
	switch n := v.(type) {
	case uint8:
		return n, nil
	case int:
		return int64ToRIBDistanceUint8(int64(n))
	case int64:
		return int64ToRIBDistanceUint8(n)
	case uint64:
		if n > math.MaxUint8 {
			return 0, fmt.Errorf("distance %d out of uint8 range 0..255", n)
		}
		return uint8(n), nil
	case float64:
		if math.IsNaN(n) {
			return 0, fmt.Errorf("expected integer distance, got %v", n)
		}
		if math.IsInf(n, 0) {
			return 0, fmt.Errorf("expected integer distance, got %v", n)
		}
		if math.Trunc(n) != n {
			return 0, fmt.Errorf("expected integer distance, got %v", n)
		}
		if n < 0 {
			return 0, fmt.Errorf("distance %v out of uint8 range 0..255", n)
		}
		if n > math.MaxUint8 {
			return 0, fmt.Errorf("distance %v out of uint8 range 0..255", n)
		}
		return uint8(n), nil
	case string:
		parsed, err := strconv.ParseUint(n, 10, 8)
		if err != nil {
			return 0, fmt.Errorf("expected uint8 distance, got %q", n)
		}
		return uint8(parsed), nil
	default:
		return 0, fmt.Errorf("expected uint8 distance, got %T", v)
	}
}

func int64ToRIBDistanceUint8(n int64) (uint8, error) {
	if n < 0 {
		return 0, fmt.Errorf("distance %d out of uint8 range 0..255", n)
	}
	if n > math.MaxUint8 {
		return 0, fmt.Errorf("distance %d out of uint8 range 0..255", n)
	}
	return uint8(n), nil
}
