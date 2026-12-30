// Design: docs/guide/graceful-restart.md -- F-bit stays 0 after a VPP restart (AC-23)
// Related: peer_gr_flags.go -- restartFlagsFor

package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: spec-vpp-failure-lifecycle Phase 6 (AC-23, finding 6) -- an OPEN
// sent after a VPP restart (or when the forwarding plane does not preserve routes
// across restarts) carries F=0 for every Graceful Restart address family, while
// an OPEN inside a ze signal restart window with a forwarding-preserving plane
// continues to carry F=1.
// PREVENTS: a VPP restart (which loses VPP forwarding state) causing Ze to
// advertise Forwarding State (F=1) and make BGP peers retain stale routes, or
// disturbing kernel-backed planned-restart F-bit signaling.
func TestRestartOpenCarriesFBitZero(t *testing.T) {
	buildOpenGR := func(t *testing.T, prepare func(r *Reactor)) *capability.GracefulRestart {
		t.Helper()
		settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
		r := &Reactor{
			config: &Config{},
			pluginCapabilitySeam: func(_ ...string) []plugin.InjectedCapability {
				// Restart flags 0, Restart Time 120; IPv4 unicast + IPv6 unicast tuples with F=0.
				return []plugin.InjectedCapability{{
					Code:   64,
					Value:  []byte{0x00, 0x78, 0x00, 0x01, 0x01, 0x00, 0x00, 0x02, 0x01, 0x00},
					Plugin: "bgp-gr",
				}}
			},
		}
		prepare(r)
		peer := NewPeer(settings)
		peer.SetReactor(r)
		session := NewSession(settings)
		session.setPluginCapabilityGetter(peer.getPluginCapabilities)

		open, err := session.buildOpen(settings, settings.Capabilities)
		require.NoError(t, err)
		caps, err := capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
		require.NoError(t, err)
		var sent []*capability.GracefulRestart
		for _, c := range caps {
			if gr, ok := c.(*capability.GracefulRestart); ok {
				sent = append(sent, gr)
			}
		}
		require.Len(t, sent, 1, "OPEN must carry exactly one Graceful Restart capability")
		return sent[0]
	}

	wantFamilies := func(t *testing.T, gr *capability.GracefulRestart, wantF bool) {
		t.Helper()
		assert.Equal(t, []capability.GracefulRestartFamily{
			{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast, ForwardingState: wantF},
			{AFI: capability.AFIIPv6, SAFI: capability.SAFIUnicast, ForwardingState: wantF},
		}, gr.Families)
	}

	t.Run("VPP restart without Ze restart window", func(t *testing.T) {
		gr := buildOpenGR(t, func(r *Reactor) {
			r.SetForwardingPreserved(false)
		})
		assert.False(t, gr.RestartState, "without Ze restart, R must be 0")
		wantFamilies(t, gr, false)
	})

	// restarted gives r a planned restart whose stop recorded the routes of both
	// families and whose plane still holds them. Only what runs at the start differs.
	restarted := func(t *testing.T, r *Reactor, running map[string]any, preserves bool) {
		t.Helper()
		restart := plannedRestart{
			stop: planeTree("plane"), start: running,
			families: []family.Family{family.IPv4Unicast, family.IPv6Unicast},
		}
		start := restart.run(t)
		require.Equal(t, preserves, start.ForwardingPreserved(), "the plane that runs")
		r.SetRestartStart(start)
		r.SetRestartUntil(time.Now().Add(time.Hour))
		r.SetForwardingPreserved(start.ForwardingPreserved())
	}

	t.Run("VPP non-preserving forwarding plane inside restart window", func(t *testing.T) {
		gr := buildOpenGR(t, func(r *Reactor) {
			restarted(t, r, planeTree("plane", "flush"), false)
		})
		assert.True(t, gr.RestartState, "restarting Ze sets R=1")
		wantFamilies(t, gr, false)
	})

	t.Run("kernel preserving forwarding plane inside restart window unchanged", func(t *testing.T) {
		gr := buildOpenGR(t, func(r *Reactor) {
			restarted(t, r, planeTree("plane"), true)
		})
		assert.True(t, gr.RestartState, "restarting Ze sets R=1")
		wantFamilies(t, gr, true)
	})
}
