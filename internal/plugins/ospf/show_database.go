// Design: docs/architecture/ospf/ospf-13-cli-diag-interop.md -- `show ospf database | limit type <type>` filter.
// Each type token filters the LSDB snapshot to one LS Type (RFC 2328 / RFC 3101 Type 7 / RFC 5250 Opaque).
// RFC: standards/rfc/short/rfc2328.md (LSA types 1-5), standards/rfc/short/rfc3101.md (Type 7 NSSA)

package ospf

import ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"

// Canonical operator values for `show ospf database | limit type <type>`.
const (
	dbTypeRouter       = "router"
	dbTypeNetwork      = "network"
	dbTypeSummary      = "summary"
	dbTypeASBRSummary  = "asbr-summary"
	dbTypeExternal     = "external"
	dbTypeNSSAExternal = "nssa-external"
	dbTypeOpaqueLink   = "opaque-link"
	dbTypeOpaqueArea   = "opaque-area"
	dbTypeOpaqueAS     = "opaque-as"
)

// LSASnapshot.Type names (types.LSType.String()) with no `| limit type` token of
// the same spelling. Router, network and as-external reuse dbTypeRouter,
// dbTypeNetwork and extRouteNameASExternal, whose values are those names.
const (
	lsaNameSummaryNetwork  = "summary-network"
	lsaNameSummaryASBR     = "summary-asbr"
	lsaNameNSSA            = "nssa"
	lsaNameIntraAreaPrefix = "intra-area-prefix"
	lsaNameGrace           = "grace"
)

// ospfDatabaseTypeMap maps each `show ospf database | limit type <type>` value to the
// LSASnapshot.Type string it filters to (types.LSType.String()).
var ospfDatabaseTypeMap = map[string]string{
	dbTypeRouter:       dbTypeRouter,           // Type 1
	dbTypeNetwork:      dbTypeNetwork,          // Type 2
	dbTypeSummary:      lsaNameSummaryNetwork,  // Type 3
	dbTypeASBRSummary:  lsaNameSummaryASBR,     // Type 4
	dbTypeExternal:     extRouteNameASExternal, // Type 5
	dbTypeNSSAExternal: lsaNameNSSA,            // Type 7
	dbTypeOpaqueLink:   "opaque-link",          // Type 9 (RFC 5250)
	dbTypeOpaqueArea:   "opaque-area",          // Type 10 (RFC 5250)
	dbTypeOpaqueAS:     "opaque-as",            // Type 11 (RFC 5250)
}

// ospfDatabaseTypeList lists the accepted `| limit type <type>` values in RFC order for
// operator error messages.
const ospfDatabaseTypeList = "router, network, summary, asbr-summary, external, nssa-external, opaque-link, opaque-area, opaque-as"

// databaseFilteredSnapshot renders the LSDB snapshot filtered to a single LS Type
// (LSASnapshot.Type spelling). Empty slices are initialized non-nil so JSON encodes `[]`.
func (e *engine) databaseFilteredSnapshot(lsType string) ospflsdb.Snapshot {
	if e.lsdb == nil {
		return ospflsdb.Snapshot{
			Areas:      []ospflsdb.AreaSnapshot{},
			ASExternal: []ospflsdb.LSASnapshot{},
		}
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
	return ospflsdb.Snapshot{
		Areas:      areas,
		ASExternal: filterLSAsByType(full.ASExternal, lsType),
		ASOpaque:   filterLSAsByType(full.ASOpaque, lsType),
		Links:      links,
	}
}

// databaseSnapshotByType wraps databaseFilteredSnapshot in the single-element slice kept
// for internal callers.
func (e *engine) databaseSnapshotByType(lsType string) []any {
	if e.lsdb == nil {
		return nil
	}
	return []any{e.databaseFilteredSnapshot(lsType)}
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
