// Design: docs/architecture/ospf/ospf-13-cli-diag-interop.md -- `show ospf database <type>` subviews.
// Each subview filters the LSDB snapshot to one LS Type (RFC 2328 / RFC 3101 Type 7).
// RFC: standards/rfc/short/rfc2328.md (LSA types 1-5), standards/rfc/short/rfc3101.md (Type 7 NSSA)

package ospf

import ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"

// dbSubviewType maps a `show ospf database <type>` command to the LSASnapshot.Type
// string it filters to (types.LSType.String()).
var dbSubviewType = map[string]string{
	cmdShowDatabaseRouter:       "router",          // Type 1
	cmdShowDatabaseNetwork:      "network",         // Type 2
	cmdShowDatabaseSummary:      "summary-network", // Type 3
	cmdShowDatabaseASBRSummary:  "summary-asbr",    // Type 4
	cmdShowDatabaseExternal:     "as-external",     // Type 5
	cmdShowDatabaseNSSAExternal: "nssa",            // Type 7
	cmdShowDatabaseOpaqueLink:   "opaque-link",     // Type 9 (RFC 5250)
	cmdShowDatabaseOpaqueArea:   "opaque-area",     // Type 10 (RFC 5250)
	cmdShowDatabaseOpaqueAS:     "opaque-as",       // Type 11 (RFC 5250)
}

// databaseSnapshotByType renders the LSDB snapshot filtered to a single LS Type. It
// filters the per-area store (router/network/summary/asbr-summary/nssa and the Type-10
// opaque-area LSAs), the AS-wide Type-5 store (as-external), the AS-wide Type-11 opaque
// store (opaque-as), and the per-interface link store (Type-9 opaque-link), mirroring
// databaseSnapshot's single-element wrapping.
func (e *engine) databaseSnapshotByType(lsType string) []any {
	if e.lsdb == nil {
		return nil
	}
	full := e.lsdb.Snapshot()
	areas := make([]ospflsdb.AreaSnapshot, 0, len(full.Areas))
	for _, area := range full.Areas {
		if kept := filterLSAsByType(area.LSAs, lsType); len(kept) > 0 {
			areas = append(areas, ospflsdb.AreaSnapshot{Area: area.Area, LSAs: kept})
		}
	}
	links := make([]ospflsdb.LinkSnapshot, 0, len(full.Links))
	for _, link := range full.Links {
		if kept := filterLSAsByType(link.LSAs, lsType); len(kept) > 0 {
			links = append(links, ospflsdb.LinkSnapshot{Interface: link.Interface, LSAs: kept})
		}
	}
	return []any{ospflsdb.Snapshot{
		Areas:      areas,
		ASExternal: filterLSAsByType(full.ASExternal, lsType),
		ASOpaque:   filterLSAsByType(full.ASOpaque, lsType),
		Links:      links,
	}}
}

func filterLSAsByType(lsas []ospflsdb.LSASnapshot, lsType string) []ospflsdb.LSASnapshot {
	out := make([]ospflsdb.LSASnapshot, 0, len(lsas))
	for i := range lsas {
		if lsas[i].Type == lsType {
			out = append(out, lsas[i])
		}
	}
	return out
}
