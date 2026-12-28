// Design: docs/architecture/static-routes.md -- diff engine for config reload

package static

import (
	"cmp"
	"slices"
)

func routesEqual(a, b staticRoute) bool {
	if a.Table != b.Table {
		return false
	}
	// A network instance renamed with its table ID kept needs no reprogramming
	// when no next hop uses BFD. When any next hop uses BFD, the session is
	// keyed by the instance name and MUST move from the old name to the new one.
	if a.NetworkInstance != b.NetworkInstance {
		if routeHasBFD(a) {
			return false
		}
		if routeHasBFD(b) {
			return false
		}
	}
	if a.Action != b.Action {
		return false
	}
	if a.LocalInterface != b.LocalInterface {
		return false
	}
	if a.NextTable != b.NextTable {
		return false
	}
	if a.NextTableID != b.NextTableID {
		return false
	}
	if a.Metric != b.Metric {
		return false
	}
	if a.Distance != b.Distance {
		return false
	}
	if a.HasDistance != b.HasDistance {
		return false
	}
	if a.Tag != b.Tag {
		return false
	}
	if a.HasTag != b.HasTag {
		return false
	}
	if a.Description != b.Description {
		return false
	}
	if len(a.NextHops) != len(b.NextHops) {
		return false
	}
	aSorted := sortedNextHops(a.NextHops)
	bSorted := sortedNextHops(b.NextHops)
	for i := range aSorted {
		if aSorted[i] != bSorted[i] {
			return false
		}
	}
	return true
}

func routeHasBFD(r staticRoute) bool {
	for _, nh := range r.NextHops {
		if nh.BFDEnabled {
			return true
		}
	}
	return false
}

func sortedNextHops(nhs []nextHop) []nextHop {
	sorted := make([]nextHop, len(nhs))
	copy(sorted, nhs)
	slices.SortFunc(sorted, func(a, b nextHop) int {
		if c := a.Address.Compare(b.Address); c != 0 {
			return c
		}
		return cmp.Compare(a.Interface, b.Interface)
	})
	return sorted
}
