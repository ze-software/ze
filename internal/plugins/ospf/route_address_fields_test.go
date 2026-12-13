// Design: docs/architecture/cli/output-and-pipes.md -- address fields on nested route rows
// Related: register.go, instance_snapshots.go, virtual_link.go

package ospf

import (
	"encoding/json"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// VALIDATES: AC-1, addresses in route, repair and transit paths are declared.
// PREVENTS: empty route tables concealing missing metadata or misspelled keys.
func TestOSPFStage4RouteAddressFields(t *testing.T) {
	registerOSPFPipesForStage4Test(t)
	hop := ospfspf.NextHop{Addr: netip.MustParseAddr("192.0.2.1")}
	neighbor := netip.MustParseAddr("192.0.2.2")
	routes := []ospfspf.RouteEntry{{
		Type:     ospfspf.RouteIntraArea,
		Prefix:   netip.MustParsePrefix("203.0.113.0/24"),
		NextHops: []ospfspf.NextHop{hop},
		Backups:  []ospfspf.Backup{{Kind: ospfspf.BackupLFA, NextHop: neighbor, LinkProtect: true}},
	}}
	route := ospfspf.Snapshot(routes)[0]
	repair := ospfspf.FastRerouteSnapshot(routes)[0]
	border := ospfspf.BorderRouterSnapshot([]ospfspf.BorderRouterEntry{{
		Kind: ospfspf.BorderRouterABR, NextHops: []ospfspf.NextHop{hop},
	}})[0]
	link := virtualLinkKey{transit: types.AreaID{0, 0, 0, 1}, neighbor: types.RouterID{10, 0, 0, 2}}
	eng := &engine{virtualLinks: map[virtualLinkKey]*virtualLinkRuntime{
		link: {reachable: true, transitNextHop: hop, neighborAddr: neighbor},
	}}
	for _, tc := range []struct {
		cmd     string
		payload any
		fields  []string
	}{
		{cmdShowRoute, ospfRoutesEnvelope{Routes: []any{route}}, []string{"prefix", "next-hop"}},
		{cmdShowIPv6Route, ospfRoutesEnvelope{Routes: []any{
			afTaggedRow{addressFamily: afIPv4Unicast, instanceID: afIPv4UnicastMin, row: route},
		}}, []string{"prefix", "next-hop"}},
		{cmdShowRouteFastReroute, ospfRoutesEnvelope{Routes: []any{repair}}, []string{"prefix", "next-hop", "backup"}},
		{cmdShowBorderRouters, ospfBorderRoutersEnvelope{BorderRouters: []any{border}}, []string{"next-hop"}},
		{cmdShowVirtualLinks, ospfVirtualLinksEnvelope{VirtualLinks: eng.virtualLinkSnapshot()}, []string{"next-hop", "neighbor-address"}},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			got := command.AddressFieldsForCommand(tc.cmd)
			if !slices.Equal(got, tc.fields) {
				t.Errorf("address fields = %v, want %v", got, tc.fields)
			}
			raw, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatal(err)
			}
			commandtest.AssertCommandPayloadContract(t, tc.cmd, raw)
		})
	}
}
