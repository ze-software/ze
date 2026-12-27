// Design: docs/guide/graceful-restart.md -- per-VRF GR/LLGR isolation
// Related: gr.go -- grState and grPlugin.instances
// Related: gr_capability.go -- grCapabilities, refuseUncarriedGRSections
// Related: gr_egress.go -- hasLLGRInInstance

package gr

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestGRIsolatesVRFs verifies that overlapping peer IP 192.0.2.2 in default,
// red, and blue receives per-VRF GR/LLGR CapabilityDecls, independent GR
// retention timers/verdicts, isolated LLGR egress capability lookups, and
// isolated peer-removal cleanup with zero cross-VRF bleed.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (gr per-VRF isolation).
// PREVENTS: cross-VRF bleed on GR capabilities, timers, retention, or LLGR egress.
func TestGRIsolatesVRFs(t *testing.T) {
	sections := []sdk.ConfigSection{
		{
			Root: configRootBGP,
			Data: `{"bgp":{"peer":{"192.0.2.2":{"session":{"family":{"ipv4/unicast":{}},"capability":{"graceful-restart":{"short-lived":{"restart-time":30}}}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "red",
			Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"session":{"family":{"ipv4/unicast":{}},"capability":{"graceful-restart":{"short-lived":{"restart-time":60},"long-lived":{"family":{"ipv4/unicast":{"stale-time":300}}}}}}}}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "blue",
			Data:            `{"network":{"instance":{"blue":{"bgp":{"peer":{"192.0.2.2":{"session":{"family":{"ipv4/unicast":{}},"capability":{"graceful-restart":{"short-lived":{"restart-time":90}}}}}}}}}}}`,
		},
	}

	require.NoError(t, refuseUncarriedGRSections(sections))
	decl, err := grCapabilities(sections)
	require.NoError(t, err)
	decls := decl.Capabilities
	// default: code 64; red: code 64 + code 71; blue: code 64 => 4 declarations total.
	require.Len(t, decls, 4)
	grCountByInst := make(map[string]int)
	llgrCountByInst := make(map[string]int)
	for _, d := range decls {
		switch d.Code {
		case grCapCode:
			grCountByInst[d.NetworkInstance]++
		case llgrCapCode:
			llgrCountByInst[d.NetworkInstance]++
		}
	}
	assert.Equal(t, 1, grCountByInst[""])
	assert.Equal(t, 1, grCountByInst["red"])
	assert.Equal(t, 1, grCountByInst["blue"])
	assert.Equal(t, 0, llgrCountByInst[""])
	assert.Equal(t, 1, llgrCountByInst["red"])
	assert.Equal(t, 0, llgrCountByInst["blue"])

	// Runtime GR/LLGR state isolation across overlapping peer IP 192.0.2.2.
	gp := &grPlugin{
		peerCaps:     make(map[uint64]*grPeerCap),
		peerLLGRCaps: make(map[uint64]*llgrPeerCap),
		instances:    make(map[string]*grState),
	}
	gp.wireStateCallbacks()
	t.Cleanup(gp.stopAllInstances)

	defSrc, err := newGRSourceInInstance("", "192.0.2.2", 101, 1)
	require.NoError(t, err)
	redSrc, err := newGRSourceInInstance("red", "192.0.2.2", 101, 1)
	require.NoError(t, err)
	blueSrc, err := newGRSourceInInstance("blue", "192.0.2.2", 101, 1)
	require.NoError(t, err)

	// Record sent OPENs + GR/LLGR caps: only red advertises LLGR.
	gp.recordSentLLGR(defSrc, map[family.Family]bool{})
	gp.recordSentLLGR(redSrc, map[family.Family]bool{family.IPv4Unicast: true})
	gp.recordSentLLGR(blueSrc, map[family.Family]bool{})

	gp.mu.Lock()
	gp.peerCaps[defSrc.owner] = &grPeerCap{connectionID: 1, RestartTime: 120, Families: []grCapFamily{{Family: family.IPv4Unicast, ForwardState: true}}}
	redState := gp.ensureStateForInstanceLocked("red")
	redState.peerCaps[redSrc.owner] = &grPeerCap{connectionID: 1, RestartTime: 120, Families: []grCapFamily{{Family: family.IPv4Unicast, ForwardState: true}}}
	redState.peerLLGRCaps[redSrc.owner] = &llgrPeerCap{connectionID: 1, Families: []llgrCapFamily{{Family: family.IPv4Unicast, ForwardState: true, LLST: 300}}}
	blueState := gp.ensureStateForInstanceLocked("blue")
	blueState.peerCaps[blueSrc.owner] = &grPeerCap{connectionID: 1, RestartTime: 120, Families: []grCapFamily{{Family: family.IPv4Unicast, ForwardState: true}}}
	gp.mu.Unlock()

	// LLGR egress filter state sees LLGR ONLY in red, NOT in default or blue (even with identical owner/connectionID).
	egress := &egressFilterState{mu: &gp.mu, peerLLGRCaps: gp.peerLLGRCaps, instances: &gp.instances}
	assert.False(t, egress.hasLLGRInInstance("", 101, 1))
	assert.True(t, egress.hasLLGRInInstance("red", 101, 1))
	assert.False(t, egress.hasLLGRInInstance("blue", 101, 1))

	setEgressState(egress)
	t.Cleanup(func() { setEgressState(nil) })
	var redMods, blueMods filterapi.ModAccumulator
	staleMeta := map[string]any{"stale": llgrStaleLevel}
	addr := netip.MustParseAddr("192.0.2.2")
	LLGREgressFilter(filterapi.PeerFilterInfo{}, filterapi.PeerFilterInfo{NetworkInstance: "red", Address: addr, PeerOwner: 101, ConnectionID: 1}, nil, staleMeta, &redMods)
	LLGREgressFilter(filterapi.PeerFilterInfo{}, filterapi.PeerFilterInfo{NetworkInstance: "blue", Address: addr, PeerOwner: 101, ConnectionID: 1}, nil, staleMeta, &blueMods)
	assert.False(t, redMods.IsWithdraw(), "LLGR-capable destination in red must keep stale route")
	assert.True(t, blueMods.IsWithdraw(), "non-LLGR eBGP destination in blue must withdraw stale route")

	// Session down in red retains IPv4 unicast ONLY in red; default and blue remain inactive.
	gp.handleStructuredState(redSrc, rpc.SessionStateDown, "eof")
	assert.True(t, gp.stateManagerFor("red").familyRetained(redSrc, family.IPv4Unicast))
	assert.False(t, gp.stateManagerFor("").familyRetained(defSrc, family.IPv4Unicast))
	assert.False(t, gp.stateManagerFor("blue").familyRetained(blueSrc, family.IPv4Unicast))

	// Seed per-VRF GR Prometheus series for overlapping peer 192.0.2.2 and verify
	// removing peer in red deletes ONLY red's series while keeping default and blue.
	reg := metrics.NewPrometheusRegistry()
	SetMetricsRegistry(reg)
	t.Cleanup(func() { grMetricsPtr.Store(nil) })
	if m := grMetricsPtr.Load(); m != nil {
		for _, inst := range []string{"default", "red", "blue"} {
			m.timerExpired.With("192.0.2.2", inst).Inc()
			m.staleRoutes.With("192.0.2.2", inst).Set(1)
		}
	}

	// Removing peer in red clears ONLY red's caps/state/metrics; default and blue keep theirs.
	gp.onPeerRemoved(redSrc.grPeer)
	assert.False(t, gp.stateManagerFor("red").familyRetained(redSrc, family.IPv4Unicast))
	assert.False(t, egress.hasLLGRInInstance("red", 101, 1))
	gp.mu.Lock()
	assert.NotNil(t, gp.peerCaps[defSrc.owner])
	assert.NotNil(t, gp.instances["blue"].peerCaps[blueSrc.owner])
	gp.mu.Unlock()

	scraped := scrapeMetrics(t, reg)
	assert.NotContains(t, scraped, `ze_gr_timer_expired_total{network_instance="red",peer="192.0.2.2"}`)
	assert.Contains(t, scraped, `ze_gr_timer_expired_total{network_instance="default",peer="192.0.2.2"}`)
	assert.Contains(t, scraped, `ze_gr_timer_expired_total{network_instance="blue",peer="192.0.2.2"}`)
}
