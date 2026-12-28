// Design: docs/architecture/config/syntax.md -- route-target both expansion
// Related: editor_commit.go -- commit-time ephemeral input stripping
// Related: editor_delta.go -- delta-commit ephemeral input stripping

package cli

import "github.com/ze-software/ze/internal/component/config"

func (e *Editor) expandRouteTargetBoth(tree *config.Tree) (bool, error) {
	if e == nil {
		return false, nil
	}
	return config.ExpandRouteTargetBoth(tree, e.schema)
}

// dropEphemeralRouteTargetBothEntries removes SessionEntry records for
// ephemeral `route-target/both` leaf-lists so commit metadata never records
// annotations for a node removed by ExpandRouteTargetBoth.
func dropEphemeralRouteTargetBothEntries(entries []config.SessionEntry, schema *config.Schema) []config.SessionEntry {
	out := make([]config.SessionEntry, 0, len(entries))
	for _, se := range entries {
		if isEphemeralRouteTargetEntryPath(se.Path, schema) {
			continue
		}
		out = append(out, se)
	}
	return out
}

func isEphemeralRouteTargetEntryPath(parts []string, schema *config.Schema) bool {
	if len(parts) < 2 {
		return false
	}
	if schema != nil {
		if node := schema.LookupTokenPath(parts); node != nil {
			switch n := node.(type) {
			case *config.ValueOrArrayNode:
				return n.Ephemeral
			case *config.BracketLeafListNode:
				return n.Ephemeral
			}
		}
	}
	return parts[len(parts)-2] == "route-target" && parts[len(parts)-1] == "both"
}
