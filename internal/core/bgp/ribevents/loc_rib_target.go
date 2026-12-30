// Design: docs/architecture/plugin/rib-storage-design.md -- where the routes of a BGP family are in the Loc-RIB
// Related: ribevents.go -- FamilySelectionCompleteEvent, whose family LocRIBReleaseTargets reads

package ribevents

import "github.com/ze-software/ze/internal/core/family"

// The Loc-RIB path instances bgp-rib stores its routes under. All of them are
// paths of source "bgp", so one prefix can hold one of each. The daemon reads
// them too: it puts retained routes back under the instance that a fresh route
// of bgp-rib replaces, and it sweeps the ones a release leaves behind.
const (
	// LocRIBInstanceBest holds the one best path bgp-rib elects for a prefix.
	LocRIBInstanceBest uint32 = 0
	// LocRIBInstanceAggregate holds a route this router made by aggregation.
	LocRIBInstanceAggregate uint32 = 1
	// LocRIBInstanceLabeled holds a labeled unicast route (RFC 8277).
	LocRIBInstanceLabeled uint32 = 2
	// LocRIBInstanceVPNImport holds a route a network instance imported from a
	// VPN family (RFC 4364).
	LocRIBInstanceVPNImport uint32 = 3
)

// LocRIBTarget returns the Loc-RIB family and path instance the best paths of
// BGP family fam are stored under. Labeled unicast shares the forwarding table
// of unicast, so both are in one Loc-RIB family and differ by instance.
func LocRIBTarget(fam family.Family) (family.Family, uint32) {
	if fam.SAFI == family.SAFIMPLSLabel {
		return family.Family{AFI: fam.AFI, SAFI: family.SAFIUnicast}, LocRIBInstanceLabeled
	}
	return fam, LocRIBInstanceBest
}

// LocRIBReleaseTargets returns the Loc-RIB family and the path instances that
// the end of route selection for BGP family fam settles. An aggregate follows
// the family of its contributors. A VPN import belongs to neither: it settles
// with the last family of its network instance (SelectionComplete).
func LocRIBReleaseTargets(fam family.Family) (family.Family, []uint32) {
	locFamily, instance := LocRIBTarget(fam)
	if instance == LocRIBInstanceBest {
		return locFamily, []uint32{LocRIBInstanceBest, LocRIBInstanceAggregate}
	}
	return locFamily, []uint32{instance}
}
