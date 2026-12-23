// Design: docs/architecture/rib/unified-locrib.md -- a policy and a Service SID re-judge a route its producer sent once
// Related: route_tables_test.go -- tablesFixture, and the distance half of AC-20

package sysrib

import (
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// shownPath is what show rib says of one stored path.
type shownPath struct{ selected, hidden bool }

// shownPaths answers what show rib says of each path of prefix in table, by
// protocol.
func (f *tablesFixture) shownPaths(t *testing.T, table uint32, prefix string) map[string]shownPath {
	t.Helper()
	shown := make(map[string]shownPath)
	for _, row := range routesOf(t, f.showTables(t,
		limitOp(ribrows.KeyTableID, strconv.FormatUint(uint64(table), 10)), limitOp(ribrows.KeyExact, prefix))) {
		protocol, isText := row["protocol"].(string)
		require.True(t, isText, "row %v names no protocol", row)
		selected, isBool := row["selected"].(bool)
		require.True(t, isBool, "row %v has no selected", row)
		hidden, isBool := row["hidden"].(bool)
		require.True(t, isBool, "row %v has no hidden", row)
		shown[protocol] = shownPath{selected: selected, hidden: hidden}
	}
	return shown
}

// VALIDATES: spec-vrf-2 AC-20 for an import policy commit: in each table show rib
// lists the rejected winner as hidden and the other protocol's path as selected,
// and that path is published. Without the policy the first winner returns. The
// producers sent their routes once.
// PREVENTS: a policy that re-judges the main table alone, which leaves a network
// instance on a path the operator rejected.
func TestSysRIBImportPolicyReachesEveryTable(t *testing.T) {
	const prefix = "198.51.100.0/24"
	tables := []uint32{mainTable, redTable}
	bgp, ospf := redistevents.RegisterProtocol("bgp"), redistevents.RegisterProtocol("ospf")
	reject := candidateChain(func(ribpolicy.Route) ribpolicy.Verdict {
		return ribpolicy.Verdict{Action: ribpolicy.ActionReject}
	})
	rejectBGP, err := ribpolicy.NewSnapshot(map[redistevents.ProtocolID]ribpolicy.Chain{bgp: reject}, nil)
	require.NoError(t, err)
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		t.Cleanup(func() { ribpolicy.Set(nil) })
		requireShown := func(want map[string]shownPath, device string) {
			t.Helper()
			for _, table := range tables {
				f.await(t, table, prefix, overDevice(device))
				waitFor(t, 5*time.Second, func() bool {
					return assert.ObjectsAreEqual(want, f.shownPaths(t, table, prefix))
				})
			}
		}
		for _, table := range tables {
			f.insert(t, table, prefix, locrib.Path{Source: bgp, Interface: "bgp0", DistanceOverride: 20, HasDistanceOverride: true})
			f.insert(t, table, prefix, locrib.Path{Source: ospf, Interface: "ospf0", DistanceOverride: 30, HasDistanceOverride: true})
		}
		bgpWins := map[string]shownPath{"bgp": {selected: true}, "ospf": {}}
		requireShown(bgpWins, "bgp0")

		// What a commit of a rib import policy does: publish it, then re-judge the set.
		ribpolicy.Set(rejectBGP)
		f.set.Reselect()
		requireShown(map[string]shownPath{"bgp": {hidden: true}, "ospf": {selected: true}}, "ospf0")

		ribpolicy.Set(nil)
		f.set.Reselect()
		requireShown(bgpWins, "bgp0")
	})
}

// VALIDATES: spec-vrf-2 AC-23 from its first state: while only the red table covers
// the Service SIDs, the route is selected and not published. A main cover of its
// SID publishes it and one of its member's SID adds the member, with no new message
// from the producers. Each cover's removal takes back what it gave. The route stays
// selected throughout. Run for a red route, and for a main route whose next hop
// names the red table.
// PREVENTS: a SID resolved in the route's or its next hop's table, and a withheld
// route that nothing publishes once its SID can be reached.
// TestSysRIBServiceSIDResolvesInMainTable starts from a published route.
func TestSysRIBServiceSIDCoverPublishesAWithheldRoute(t *testing.T) {
	const prefix, marker = "198.51.100.0/24", "203.0.113.0/24"
	const ownCover, memberCover = "2001:db8:a::/48", "2001:db8:b::/48"
	own, member := netip.MustParseAddr("2001:db8:a::1"), netip.MustParseAddr("2001:db8:b::1")
	for name, at := range map[string]struct{ table, nextHopTable uint32 }{
		"a red route": {redTable, 0},
		"a main route whose next hop names the red table": {mainTable, redTable},
	} {
		t.Run(name, func(t *testing.T) {
			forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
				requireSelected := func(when string) {
					t.Helper()
					assert.True(t, f.shownPaths(t, at.table, prefix)["bgp"].selected, "the route is not selected %s", when)
				}
				for _, cover := range []string{"192.0.2.0/24", ownCover, memberCover} {
					f.insert(t, redTable, cover, locrib.Path{Interface: "red0"})
				}
				first, second := equalCost("bgp", "192.0.2.1", at.nextHopTable), equalCost("ospf", "192.0.2.2", at.nextHopTable)
				first.SRv6SID, second.SRv6SID = own, member
				f.insert(t, at.table, prefix, first)
				f.insert(t, at.table, prefix, second)

				// The marker was sent last, so the route was judged once it is published.
				// The scan of show rib runs between two publications, so none is under way.
				f.insert(t, at.table, marker, locrib.Path{Interface: "marker0"})
				f.await(t, at.table, marker, overDevice("marker0"))
				requireSelected("while only the red table covers its SID")
				for _, entry := range f.published(at.table, prefix) {
					assert.True(t, withdrawn(&entry), "published with a SID the main table does not cover: %+v", entry)
				}

				withMembers := func(count int) func(*outgoingChange) bool {
					return func(entry *outgoingChange) bool { return !withdrawn(entry) && len(entry.ECMPPaths) == count }
				}
				f.insert(t, mainTable, ownCover, locrib.Path{Interface: "main0"})
				entry := f.await(t, at.table, prefix, withMembers(0))
				assert.Equal(t, own, entry.SRv6SID)
				requireSelected("with its SID covered")

				f.insert(t, mainTable, memberCover, locrib.Path{Interface: "main0"})
				entry = f.await(t, at.table, prefix, withMembers(1))
				assert.Equal(t, second.NextHop, entry.ECMPPaths[0].NextHop)

				f.remove(t, mainTable, memberCover)
				f.await(t, at.table, prefix, withMembers(0))
				f.remove(t, mainTable, ownCover)
				f.await(t, at.table, prefix, withdrawn)
				requireSelected("after its SID lost its cover")
			})
		})
	}
}
