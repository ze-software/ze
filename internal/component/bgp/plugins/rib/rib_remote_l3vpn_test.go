// Design: docs/architecture/forked-route-install.md -- one event sends its routes together
// Related: rib_remote_batch.go -- the batch these tests drive
// Related: rib_l3vpn_pe.go -- the controller that announces to peers itself
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3

package rib

import (
	"context"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	forkedVRFName  = "vrf-a"
	forkedVRFTable = uint32(1031)
	forkedVRFRT    = "65000:100"
)

// announceOrderSink takes the announcements of the L3VPN controller, and counts
// those of one network instance that name a route the engine does not hold yet.
type announceOrderSink struct {
	engine   *countingEngine
	instance string // "" is the default instance.
	prefix   string

	mu        sync.Mutex
	announced int
	early     int
}

func (s *announceOrderSink) UpdateRoute(_ context.Context, input rpc.UpdateRouteInput) error {
	if input.NetworkInstance != s.instance {
		return nil
	}
	if !strings.Contains(input.Command, " add ") {
		return nil
	}
	held := s.engine.holds(s.prefix)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.announced++
	if !held {
		s.early++
	}
	return nil
}

func (s *announceOrderSink) counts() (announced, early int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.announced, s.early
}

// forkInstance makes mgr an instance of a forked bgp-rib whose engine is engine.
// It MUST run before mgr takes its first event.
func forkInstance(t *testing.T, mgr *RIBManager, engine *countingEngine, client *sdk.Plugin) {
	t.Helper()
	mgr.SetLocRIB(nil)
	mgr.setupRemoteRIB(t.Context())
	mgr.forkRIB.client = client
	mgr.forkRIB.sink = routeinstall.NewForTable(t.Context(), engine, mgr.tableNumber())
}

func forkedVRFSections(hasBGP bool) []sdk.ConfigSection {
	return buildL3VPNTestSections(false, map[string]l3vpnTestVRFSpec{
		forkedVRFName: {tableID: forkedVRFTable, hasBGP: hasBGP, rd: "65000:1", imp: []string{forkedVRFRT}, exp: []string{forkedVRFRT}},
	})
}

// installForkedVRF installs the configuration of one VRF. Each instance is forked
// before that, because installConfig already hands it to the L3VPN controller. The
// routes of the VRF go to vrf, and those of the default instance to an engine of
// their own.
func installForkedVRF(t *testing.T, rp *ribPlugin, hasBGP bool, vrf *countingEngine, client *sdk.Plugin) {
	t.Helper()
	cfg, hasCfg, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(), forkedVRFSections(hasBGP))
	require.NoError(t, err)
	require.True(t, hasCfg)
	defaultRIB, found := rp.ribForInstance("")
	require.True(t, found)
	if defaultRIB.forkRIB == nil {
		engine, defaultClient := newCountingEngine(t)
		forkInstance(t, defaultRIB, engine, defaultClient)
	}
	if _, exists := rp.ribForInstance(forkedVRFName); hasBGP && !exists {
		created, err := rp.createInstanceManager(forkedVRFName, forkedVRFTable)
		require.NoError(t, err)
		forkInstance(t, created, vrf, client)
		rp.mu.Lock()
		rp.ribs[forkedVRFName] = created
		rp.tableToInstance[forkedVRFTable] = forkedVRFName
		rp.mu.Unlock()
	}
	require.NoError(t, rp.installConfig(cfg))
}

func newForkedVRFPlugin(t *testing.T, hasBGP bool, sink l3vpnUpdateSink, vrf *countingEngine, client *sdk.Plugin) *ribPlugin {
	t.Helper()
	previousPlugin := activePlugin.Load()
	previousManager := activeManager.Load()
	t.Cleanup(func() {
		activePlugin.Store(previousPlugin)
		activeManager.Store(previousManager)
	})
	rp := newRIBPlugin(t.Context(), nil, false)
	require.NoError(t, rp.initRuntime())
	rp.setL3VPNMPLSClient(&fakeL3VPNMPLSClient{})
	rp.setL3VPNUpdateSink(sink)
	rp.setL3VPNRouteInstallFactory(func(table uint32) (*routeinstall.Sink, error) {
		return routeinstall.NewForTable(t.Context(), vrf, table), nil
	})
	t.Cleanup(func() {
		rp.shutdownL3VPN()
		rp.shutdown()
	})
	installForkedVRF(t, rp, hasBGP, vrf, client)
	return rp
}

func forkedPeerUp(instance string, owner uint64, peer netip.Addr, internal bool) *rpc.StructuredEvent {
	return &rpc.StructuredEvent{NetworkInstance: instance, EventType: rpc.EventKindState, PeerOwner: owner,
		DestinationSession: 200 + owner, PeerAddress: peer.String(), IsIBGP: internal, State: rpc.SessionStateUp}
}

// RFC 4271 Section 9.1.3: "A route SHALL NOT be installed in the Adj-Rib-Out
// unless the destination, and NEXT_HOP described by this route, may be forwarded
// appropriately by the Routing Table."
//
// VALIDATES: a forked bgp-rib announces a VRF route to its peers only when the
// engine holds that route: a customer route toward the other PEs, and an imported
// VPN route toward the customer.
// PREVENTS: the L3VPN controller, which sends without the selected output, from
// announcing a route that the batch of the same event still holds back.
func TestForkedL3VPNAnnouncesAfterItsInstall(t *testing.T) {
	prefix := netip.MustParsePrefix("10.91.0.0/24")
	for _, tc := range []struct {
		name     string
		instance string // Whose peers are told.
		receive  func(t *testing.T, rp *ribPlugin)
	}{
		{name: "customer route to the provider", receive: func(t *testing.T, rp *ribPlugin) {
			ce := netip.MustParseAddr("198.51.100.2")
			rp.dispatchStructured(forkedPeerUp(forkedVRFName, 21, ce, false))
			rp.dispatchStructured(vrfLeakUpdateEvent(t, forkedVRFName, 21, 1, ce, ce, prefix))
		}},
		{name: "provider route to the customer", instance: forkedVRFName, receive: func(t *testing.T, rp *ribPlugin) {
			pe := netip.MustParseAddr("192.0.2.10")
			rp.dispatchStructured(forkedPeerUp("", 10, pe, true))
			rp.dispatchStructured(vpnUpdateEvent(t, 10, 1, pe, pe, "65001:1", 100, prefix, 100, []string{forkedVRFRT}))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vrf, client := newCountingEngine(t)
			sink := &announceOrderSink{engine: vrf, instance: tc.instance, prefix: prefix.String()}
			rp := newForkedVRFPlugin(t, true, sink, vrf, client)

			tc.receive(t, rp)

			announced, early := sink.counts()
			require.Equal(t, 1, announced, "the route must be announced once")
			require.Zero(t, early, "announced before the engine held the route")
			require.True(t, vrf.holds(prefix.String()))
		})
	}
}

// VALIDATES: a VRF that gets a bgp block keeps the VPN routes it imported, also
// when another batch is open during the change.
// PREVENTS: the withdrawal of the old owner of the route, held back by that batch,
// from leaving after the install of the new owner and removing the route for good.
func TestForkedVRFKeepsItsImportsWhenItStartsBGP(t *testing.T) {
	prefix := netip.MustParsePrefix("10.92.0.0/24")
	pe := netip.MustParseAddr("192.0.2.10")
	vrf, client := newCountingEngine(t)
	rp := newForkedVRFPlugin(t, false, &recordingL3VPNUpdateSink{}, vrf, client)
	rp.dispatchStructured(forkedPeerUp("", 10, pe, true))
	rp.dispatchStructured(vpnUpdateEvent(t, 10, 1, pe, pe, "65001:1", 100, prefix, 100, []string{forkedVRFRT}))
	require.True(t, vrf.holds(prefix.String()), "the VRF without BGP must import the route")

	defaultRIB, ok := rp.ribForInstance("")
	require.True(t, ok)
	other := defaultRIB.beginForkedBatch()
	require.NotNil(t, other)
	_, installsBefore, _ := vrf.counts()
	installForkedVRF(t, rp, true, vrf, client)
	other.end()

	_, installsAfter, _ := vrf.counts()
	require.Greater(t, installsAfter, installsBefore, "control: the new owner must install the route itself")
	require.NotZero(t, vrf.removeCount(), "control: the old owner must withdraw the route")

	require.True(t, vrf.holds(prefix.String()), "the route must survive the end of the other batch")
}
