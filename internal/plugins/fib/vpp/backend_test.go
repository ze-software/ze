package fibvpp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip_types"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
)

// VALIDATES: AC-1, AC-3, AC-4 -- fib-vpp emits a VPP FibPath with SwIfIndex=~0,
// TableID=targetVPPTable (mapping route-table 254 -> fib vpp table-id and
// named instances 1000..1999 directly), Weight>=1, and Type=FIB_API_PATH_TYPE_NORMAL
// for both IPv4 and IPv6 unicast next-table routes (via direct addRichRoute,
// replaceRichRoute, and full fibVPP.processEvent/vppChangeOf), while still
// refusing targetless routes whose NextHopTableID matches the owning table.
// PREVENTS: addRichRoute dropping next-table routes with "no paths for prefix"
// or sending TableID=254 to VPP when fib vpp table-id is 0 or 7.
func TestFIBVPPNextTableFibPath(t *testing.T) {
	t.Run("surfprotect table 1001 next-table default maps 254 to b.tableID", func(t *testing.T) {
		for _, configuredMain := range []uint32{0, 7} {
			ch := &testChannel{}
			backend := newGovppBackend(ch, configuredMain, testRouteSource(ch))
			prefix := netip.MustParsePrefix("192.0.2.0/24")

			require.NoError(t, backend.addRichRoute(vppRichRoute{
				Prefix:         prefix,
				TableID:        testInstanceOne,
				NextHopTableID: testMainTable,
				RouteType:      sysribevents.RouteTypeUnicast,
				Weight:         5,
			}))
			require.NoError(t, backend.replaceRichRoute(vppRichRoute{
				Prefix:         prefix,
				TableID:        testInstanceOne,
				NextHopTableID: testMainTable,
				RouteType:      sysribevents.RouteTypeUnicast,
			}))

			reqs := ipRouteRequests(ch, 0)
			require.Len(t, reqs, 2)
			for i, wantWeight := range []uint8{5, 1} {
				assert.True(t, reqs[i].IsAdd)
				assert.Equal(t, uint32(testInstanceOne), reqs[i].Route.TableID)
				require.Len(t, reqs[i].Route.Paths, 1)
				p := reqs[i].Route.Paths[0]
				assert.Equal(t, noInterface, p.SwIfIndex)
				assert.Equal(t, configuredMain, p.TableID)
				assert.Equal(t, wantWeight, p.Weight)
				assert.Equal(t, fib_types.FIB_API_PATH_TYPE_NORMAL, p.Type)
				assert.Equal(t, fib_types.FIB_API_PATH_NH_PROTO_IP4, p.Proto)
				assert.Equal(t, ip_types.IP4Address{}, p.Nh.Address.GetIP4())
			}
		}
	})

	t.Run("processEvent lowers next-table across default and instance tables", func(t *testing.T) {
		for _, configuredMain := range []uint32{0, 7} {
			ch := &testChannel{}
			f := newTableWriter(ch, configuredMain)

			f.processEvent(makeBatch(
				incomingChange{
					Action:         routeaction.Add,
					Prefix:         netip.MustParsePrefix("10.1.0.0/24"),
					TableID:        testMainTable,
					NextHopTableID: testInstanceOne,
					RouteType:      sysribevents.RouteTypeUnicast,
				},
				incomingChange{
					Action:         routeaction.Add,
					Prefix:         netip.MustParsePrefix("2001:db8:1::/48"),
					TableID:        testInstanceOne,
					NextHopTableID: testMainTable,
					RouteType:      sysribevents.RouteTypeUnicast,
				},
			))

			reqs := ipRouteRequests(ch, 0)
			require.Len(t, reqs, 2)

			assert.Equal(t, configuredMain, reqs[0].Route.TableID)
			require.Len(t, reqs[0].Route.Paths, 1)
			assert.Equal(t, noInterface, reqs[0].Route.Paths[0].SwIfIndex)
			assert.Equal(t, uint32(testInstanceOne), reqs[0].Route.Paths[0].TableID)
			assert.Equal(t, fib_types.FIB_API_PATH_TYPE_NORMAL, reqs[0].Route.Paths[0].Type)
			assert.Equal(t, fib_types.FIB_API_PATH_NH_PROTO_IP4, reqs[0].Route.Paths[0].Proto)

			assert.Equal(t, uint32(testInstanceOne), reqs[1].Route.TableID)
			require.Len(t, reqs[1].Route.Paths, 1)
			assert.Equal(t, noInterface, reqs[1].Route.Paths[0].SwIfIndex)
			assert.Equal(t, configuredMain, reqs[1].Route.Paths[0].TableID)
			assert.Equal(t, fib_types.FIB_API_PATH_TYPE_NORMAL, reqs[1].Route.Paths[0].Type)
			assert.Equal(t, fib_types.FIB_API_PATH_NH_PROTO_IP6, reqs[1].Route.Paths[0].Proto)
		}
	})

	t.Run("targetless route with NextHopTableID matching own table still refused", func(t *testing.T) {
		ch := &testChannel{}
		backend := newGovppBackend(ch, 0, testRouteSource(ch))
		err := backend.addRichRoute(vppRichRoute{
			Prefix:    netip.MustParsePrefix("10.1.0.0/24"),
			TableID:   0,
			RouteType: sysribevents.RouteTypeUnicast,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no paths for prefix")
	})
}
