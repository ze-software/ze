// Design: docs/architecture/plugin/rib-storage-design.md -- where the routes of a BGP family are in the Loc-RIB
// Related: loc_rib_target.go -- LocRIBTarget, LocRIBReleaseTargets

package ribevents

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: the end of a family's route selection settles the path instances
// bgp-rib stores that family under, and no other: the best paths and the
// aggregates for unicast, the labeled paths alone for labeled unicast.
// PREVENTS: the end of unicast removing a labeled route BGP still waits for,
// because both are in one Loc-RIB family.
func TestLocRIBReleaseTargets(t *testing.T) {
	labeled := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIMPLSLabel}
	for _, tc := range []struct {
		released  family.Family
		want      family.Family
		instances []uint32
	}{
		{family.IPv4Unicast, family.IPv4Unicast, []uint32{0, 1}},
		{labeled, family.IPv6Unicast, []uint32{2}},
	} {
		fam, instances := LocRIBReleaseTargets(tc.released)
		if fam != tc.want || !slices.Equal(instances, tc.instances) {
			t.Errorf("%s settles %s %v, want %s %v", tc.released, fam, instances, tc.want, tc.instances)
		}
		target, instance := LocRIBTarget(tc.released)
		if target != fam || !slices.Contains(instances, instance) {
			t.Errorf("%s is stored under %s %d, which its end does not settle", tc.released, target, instance)
		}
	}
}
