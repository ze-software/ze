package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: a path identifier is freed only once the receive store of its
// source's network instance no longer holds the route, for a prefix and for a
// FlowSpec rule.
// PREVENTS: a route of a source in a VRF being looked for in the default
// instance, so its identifier is freed, and reused, while the route is held.
func TestPathIdentifierReleaseAsksTheSourceInstance(t *testing.T) {
	flowSpec := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	for _, instance := range []string{"", renewStaleInstance} {
		t.Run("instance "+instance, func(t *testing.T) {
			f := newBoundRelayWireFixture(t, false)
			if instance != "" {
				moveToRenewInstance(t, f.target.api.r, f.source)
			}
			record := sourceReceipts.entries[f.route.SourceReceipt]
			require.NotNil(t, record)
			wire := wireu.NewWireUpdate([]byte{0, 0, 0, 0}, f.source.recvCtxID)
			wire.SetSourceID(record.facts.source.srcID)
			origin, err := newFwdPathOrigin(&ReceivedUpdate{WireUpdate: wire, SourceReceipt: f.route.SourceReceipt, SourceOwner: f.source.sourceOwner})
			require.NoError(t, err)

			held := true
			present := func(route ribevents.ValidationRoute) bool { return held && route.NetworkInstance == instance }
			eligible := func(ribevents.ValidationRoute, uint64) bool { return true }
			ribevents.RegisterValidationLookup(eligible, present)
			ribevents.RegisterFlowSpecLookup(eligible, present, nil, nil)
			t.Cleanup(func() {
				ribevents.RegisterValidationLookup(nil, nil)
				ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil)
			})
			for fam, raw := range map[family.Family][]byte{
				family.IPv4Unicast: {24, 10, 0, 0},
				flowSpec:           {5, 1, 24, 10, 0, 0},
			} {
				held = true
				table := newFwdPathIDTable()
				key := fwdPathKey{family: fam, received: 7}
				table.generatePath(origin, &key)
				table.releasePath(origin, &key, f.source.settings.Address, raw)
				require.Contains(t, table.byPath[origin.source], key, "%s: the store still holds the route", fam)
				held = false
				table.releasePath(origin, &key, f.source.settings.Address, raw)
				require.NotContains(t, table.byPath[origin.source], key, "%s: the store let the route go", fam)
			}
		})
	}
}
