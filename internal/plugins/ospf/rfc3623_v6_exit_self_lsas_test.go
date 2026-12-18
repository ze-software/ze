// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- actions on exiting a graceful restart
// Related: origination_v6.go -- v6OriginateSelf, which sweeps the OSPFv3 self-originated LSAs
// Related: gr_restarter.go -- exitRestart

package ospf

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	ospfiface "github.com/ze-software/ze/internal/plugins/ospf/iface"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

// TestRFC3623OSPFv3ExitFlushesAReceivedNetworkLSA restarts an OSPFv3 router that was the
// Designated Router, hands it back its pre-restart Router-LSA and Network-LSA in an LS
// Update, and ends the restart by grace expiry through the production exit path. RFC 5187
// applies the RFC 3623 exit to OSPFv3.
//
// VALIDATES: the received LSAs are untouched while the restart lasts. On exit the
// Network-LSA is flushed, as no neighbor is Full or as another router is Designated
// Router, and the Router-LSA is originated past the received sequence number.
// PREVENTS: a pre-restart OSPFv3 Network-LSA left in the routing domain until it ages out.
//
// RFC requirement: RFC3623-2.3-4 positive -- an OSPFv3 router that leaves a graceful restart by grace expiry sets the pre-restart Network-LSA it received back to LS age MaxAge, when it is the Designated Router with no Full neighbor and when another router is the Designated Router.
func TestRFC3623OSPFv3ExitFlushesAReceivedNetworkLSA(t *testing.T) {
	area := types.BackboneArea
	peer := types.RouterID{10, 0, 0, 2}
	const ifaceID = 1

	for _, tc := range []struct {
		name   string
		peerDR bool
	}{
		{"designated router with no full neighbor", false},
		{"no longer the designated router", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, self, _ := setupDrainEngine(t, true, grTestConfig())
			// A maintenance worker would originate beside the exit this test reads.
			e.neighbors.SetEventSink(nil)

			ifc := ospfiface.New(ospfiface.Config{
				Name: "eth0", AreaID: area, AreaType: types.AreaTypeNormal, RouterID: self,
				NetworkType: types.NetworkBroadcast, HelloInterval: 10, DeadInterval: 40,
				Priority: 10, IsV6: true, InterfaceID: ifaceID,
			}, nil, ospfiface.NopMetrics())
			ifc.Start()
			t.Cleanup(ifc.Stop)
			// Either Hello ends the Waiting state at once: the peer names itself Backup and
			// is not eligible, or it names itself Designated Router with no Backup.
			hello := packet.Hello{
				HelloInterval: 10, Options: types.OptionE, DeadInterval: 40,
				Neighbors: []types.RouterID{self},
			}
			wantDR := self
			if tc.peerDR {
				hello.Priority = 20
				hello.DR = [4]byte(peer)
				wantDR = peer
			} else {
				hello.BDR = [4]byte(peer)
			}
			require.Empty(t, ifc.ReceiveHello(peer, hello, time.Now()))
			require.Equal(t, wantDR, ifc.DR(), "Designated Router on eth0")
			e.mu.Lock()
			e.interfaces["eth0"] = ifc
			e.running["eth0"] = interfaceConfig{
				Name: "eth0", AreaID: area, Enabled: true, NetworkType: types.NetworkBroadcast,
				Cost: 10, HasCost: true, Priority: 10,
			}
			e.mu.Unlock()

			e.gr.enterRestart(e.gr.now().Add(120*time.Second), grReasonReload, []types.RouterID{peer})
			seq := types.InitialSequenceNumber + 7
			received := []packet.LSA{
				v6SelfLSA(ospfv3packet.LSA{
					Header: v6OriginHeader(ospfv3types.LSTypeRouter, ospfv3types.LinkStateID{}, self, seq, false),
					Router: &ospfv3packet.RouterLSA{Links: []ospfv3packet.RouterLink{{
						Type: ospfv3packet.RouterLinkTypeTransit, Metric: 10, InterfaceID: ifaceID,
						NeighborInterfaceID: ifaceID, NeighborRouterID: ospfv3types.RouterID(self),
					}}},
				}),
				v6SelfLSA(ospfv3packet.LSA{
					Header: v6OriginHeader(ospfv3types.LSTypeNetwork, ospfv3types.LinkStateID(v6SummaryLSID(ifaceID)), self, seq, false),
					Network: &ospfv3packet.NetworkLSA{
						AttachedRouters: []ospfv3types.RouterID{ospfv3types.RouterID(self), ospfv3types.RouterID(peer)},
					},
				}),
			}
			require.Empty(t, e.lsdb.ReceiveUpdate(ospflsdb.ReceiveInput{
				Interface: "eth0", AreaID: area, RouterID: peer, Src: netip.MustParseAddr("fe80::2"),
				Update: packet.LSUpdate{LSAs: received},
			}))
			e.originateSelfLSAs()
			for i := range received {
				key := received[i].Header.Key()
				got, held := e.lsdb.Lookup(area, key)
				require.True(t, held, "%v: not stored during the restart", key)
				require.False(t, got.Age.IsMaxAge(), "%v: flushed during the restart", key)
				require.Equal(t, seq, got.Sequence, "%v: replaced during the restart", key)
			}

			e.gr.exitRestart(grExitGraceExpiry)

			network, held := e.lsdb.Lookup(area, v6NetworkKey(self, ifaceID))
			require.True(t, held, "the Network-LSA left the database in silence")
			require.True(t, network.Age.IsMaxAge(), "Network-LSA after the exit = %+v, want MaxAge", network)
			router, held := e.lsdb.Lookup(area, v6RouterKey(self))
			require.True(t, held)
			require.False(t, router.Age.IsMaxAge(), "the Router-LSA was flushed")
			require.Equal(t, seq.Next(), router.Sequence, "the Router-LSA was not originated past the received copy")
			require.Empty(t, decodeV6SelfRouter(t, e, self).Links, "the Router-LSA still describes a transit link")
		})
	}
}
