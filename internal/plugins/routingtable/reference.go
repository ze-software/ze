// Design: docs/architecture/static-routes.md -- ze:reference source for configured routing-table names
// Related: register.go -- registers routingTableReference as the "routing-table" reference source

package routingtable

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/configvalue"
	rt "github.com/ze-software/ze/internal/core/routingtable"
)

// ReferenceSourceName names the ze:reference source for configured named
// routing tables (`ze:reference "routing-table"`). Editor completion offers
// these names and commit refuses any name not declared in `routing { table }`.
const ReferenceSourceName = pluginName

// routingTableReference answers the configured named routing table entries
// from `routing { table ... }` in Tree.ToPluginMap form.
func routingTableReference(root map[string]any, _ []string) yang.ReferenceAnswer {
	routingMap, _ := root[rt.ConfigRoot].(map[string]any)
	entries := configvalue.ListEntries(routingMap[rt.TableListKey])
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Key == "" {
			continue
		}
		if entry.Key == rt.MainTableName {
			continue
		}
		names = append(names, entry.Key)
	}
	slices.Sort(names)
	return yang.ReferenceAnswer{Names: names}
}
