// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- what ends the help under strict LSA checking.
// Related: gr_helper.go -- helperShouldExitOnChange, the decision this drives from a received LS Update.
//
// VALIDATES: RFC 3623 Sections 3 and 3.2 -- the helper relationship is per segment, and only
// an LSA of LS type 1 to 5 or 7 with changed contents ends it, under the default strict checking.
// PREVENTS: the Grace-LSA a restarting neighbor sends on its second link to Ze ending the help
// on its first link, which takes that link out of Ze's Router-LSA during the restart.
package ospf

import (
	"testing"

	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	ospfpacket "github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospftypes "github.com/ze-software/ze/internal/plugins/ospf/types"
)

// grReceiveLSA delivers one LSA of neighbor A on iface through the LSDB receive procedure,
// which observes content changes and delivers opaque LSAs as production does.
func grReceiveLSA(t *testing.T, e *engine, iface string, lsa ospfpacket.LSA) {
	t.Helper()
	raw := make([]byte, lsa.EncodedLen())
	lsa.WriteTo(raw, 0)
	decoded, err := ospfpacket.DecodeLSA(raw)
	if err != nil {
		t.Fatalf("decode the LSA to deliver: %v", err)
	}
	if reason := e.lsdb.ReceiveUpdate(ospflsdb.ReceiveInput{
		Interface: iface, AreaID: ospftypes.BackboneArea, RouterID: grIdentityRIDA, Src: grIdentityAddrA,
		Update: ospfpacket.LSUpdate{LSAs: []ospfpacket.LSA{decoded}},
	}); reason != "" {
		t.Fatalf("LS Update on %s refused: %s", iface, reason)
	}
}

// TestOnlyTopologyLSAsEndTheHelp names each LS type the strict checking judges, in both
// address families, for an LSA that would have been flooded to the restarting neighbor.
func TestOnlyTopologyLSAsEndTheHelp(t *testing.T) {
	for _, tc := range []struct {
		types []ospftypes.LSType
		exit  bool
	}{
		{[]ospftypes.LSType{
			ospftypes.LSTypeRouter, ospftypes.LSTypeNetwork, ospftypes.LSTypeSummaryNetwork,
			ospftypes.LSTypeSummaryASBR, ospftypes.LSTypeASExternal, ospftypes.LSTypeNSSA,
			0x2001, 0x2002, 0x2003, 0x2004, 0x4005, 0x2007, 0x2009, // the OSPFv3 area and AS scope types
		}, true},
		{[]ospftypes.LSType{
			ospftypes.LSTypeLink, ospftypes.LSTypeOpaqueLink, ospftypes.LSTypeOpaqueArea,
			ospftypes.LSTypeOpaqueAS, ospftypes.LSTypeGraceV6,
		}, false},
	} {
		for _, lsType := range tc.types {
			if got := helperShouldExitOnChange(true, ospftypes.AreaTypeNormal, lsType, true); got != tc.exit {
				t.Errorf("LS type %#x ends the help = %v, want %v", uint16(lsType), got, tc.exit)
			}
		}
	}
}

// TestGraceLSAOnASecondLinkKeepsTheFirstHelped has one neighbor Full on two links. It asks for
// help on each with a Grace-LSA of its own, as a restarting router does.
func TestGraceLSAOnASecondLinkKeepsTheFirstHelped(t *testing.T) {
	const eth1, eth2 = "eth1", "eth2"
	e := grIdentityEngine(t, eth1, ospftypes.NetworkPointToPoint)
	e.mu.Lock()
	e.running[eth2] = interfaceConfig{Name: eth2, AreaID: ospftypes.BackboneArea, Enabled: true, NetworkType: networkType(ospftypes.NetworkPointToPoint)}
	e.mu.Unlock()
	e.neighbors.ConfigureInterface(ospfneighbor.InterfaceConfig{
		Name: eth2, AreaID: ospftypes.BackboneArea, RouterID: grIdentityLocalRID,
		NetworkType: ospftypes.NetworkPointToPoint, Options: ospftypes.OptionE, DeadInterval: 40, InterfaceMTU: 1500,
	})
	resetOpaqueConsumers()
	t.Cleanup(resetOpaqueConsumers)
	if err := registerGraceConsumer(e); err != nil {
		t.Fatalf("register the Grace-LSA consumer: %v", err)
	}
	for _, iface := range []string{eth1, eth2} {
		grIdentityNeighborFull(t, e, iface, ospftypes.NetworkPointToPoint, grIdentityRIDA, grIdentityAddrA)
	}
	wantHelped := func(after string, want bool) {
		t.Helper()
		for _, iface := range []string{eth1, eth2} {
			if got := e.gr.isHelping(iface, grIdentityRIDA); got != want {
				t.Fatalf("after %s: helping on %s = %v, want %v", after, iface, got, want)
			}
		}
	}

	body := grV4Body(120, grReasonSoftwareRestart, [4]byte{}, false)
	grace := ospfpacket.LSA{
		Header: ospfpacket.LSAHeader{
			Options: ospftypes.OptionO, Type: ospftypes.LSTypeOpaqueLink,
			LinkStateID:       ospftypes.LinkStateID{ospfpacket.GraceOpaqueType, 0, 0, 0},
			AdvertisingRouter: grIdentityRIDA, Sequence: ospftypes.InitialSequenceNumber,
		},
		Body: body,
	}
	grReceiveLSA(t, e, eth1, grace)
	if !e.gr.isHelping(eth1, grIdentityRIDA) {
		t.Fatal("the Grace-LSA on eth1 did not start the help there")
	}
	grReceiveLSA(t, e, eth2, grace)
	wantHelped("the Grace-LSA on eth2", true)

	// The same strict checking still ends the help on both links when the topology changes.
	grReceiveLSA(t, e, eth1, ospfpacket.LSA{
		Header: ospfpacket.LSAHeader{
			Options: ospftypes.OptionE, Type: ospftypes.LSTypeRouter,
			LinkStateID:       ospftypes.LinkStateID(grIdentityRIDB),
			AdvertisingRouter: grIdentityRIDB, Sequence: ospftypes.InitialSequenceNumber,
		},
		Router: &ospfpacket.RouterLSA{},
	})
	wantHelped("a new Router-LSA", false)
}
