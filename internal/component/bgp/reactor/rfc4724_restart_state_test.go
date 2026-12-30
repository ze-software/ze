// Design: docs/guide/graceful-restart.md -- what Ze advertises in the GR capability
// RFC: standards/rfc/short/rfc4724.md -- Sections 4.1 and 4.2, the Restart State bit in the OPEN
// Overview: peer.go -- pluginCapabilitySnapshot, the plugin capabilities the OPEN carries
// Related: peer_gr_flags.go -- restartFlagsFor, the edit of the two restart bits
// Related: restart_start.go -- owesRestartState, which decides the Restart State bit

package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// rfc4724SentGR builds the OPEN through the production capability snapshot,
// reached through the test-only wire view Peer.getPluginCapabilities, while the bgp-gr plugin
// declares Restart Time 120 for IPv4 unicast with every flag clear, and returns the
// Graceful Restart Capability that OPEN carries. prepare puts the reactor in the state
// under test before the OPEN is built.
func rfc4724SentGR(t *testing.T, prepare func(r *Reactor, settings *PeerSettings)) *capability.GracefulRestart {
	t.Helper()
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	r := &Reactor{
		config: &Config{},
		pluginCapabilitySeam: func(_ ...string) []plugin.InjectedCapability {
			// Restart flags 0, Restart Time 120; AFI 1, SAFI 1, Flags for Address Family 0.
			return []plugin.InjectedCapability{{Code: 64, Value: []byte{0x00, 0x78, 0x00, 0x01, 0x01, 0x00}, Plugin: "bgp-gr"}}
		},
	}
	prepare(r, settings)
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
	require.Len(t, sent, 1, "the OPEN carries the plugin's Graceful Restart Capability once")
	return sent[0]
}

// TestRFC4724OpenInsideTheRestartWindowSetsRestartState builds the OPEN a session sends
// after BGP restarted, with the window of a planned restart open, passed and absent.
//
// VALIDATES: RFC 4724 Section 4.1 -- "To re-establish the session with its peer, the
// Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of
// the OPEN message." getPluginCapabilities sets R on the code 64 value a plugin declared
// with R clear, and leaves the Restart Time and the family tuple as declared.
// PREVENTS: an OPEN from a restarting Ze that tells the peer nothing restarted, so the peer
// keeps waiting for routes Ze will not re-advertise in the form it expects. That includes a
// peer that comes back after the window, and a restart that nobody planned.
//
// RFC requirement: RFC4724-4.1-4 positive -- after a restart, with the restart window open, passed or absent, the OPEN built through Peer.getPluginCapabilities carries the plugin's Graceful Restart Capability with the Restart State bit set, Restart Time 120 and the IPv4 unicast tuple unchanged.
// RFC requirement: RFC4724-4.2-6 negative -- the exception the MUST NOT allows: the speaker has restarted, and the same OPEN carries the Restart State bit set.
func TestRFC4724OpenInsideTheRestartWindowSetsRestartState(t *testing.T) {
	cases := []struct {
		name         string
		restartUntil time.Time
	}{
		{"window open", time.Now().Add(time.Hour)},
		{"window passed", time.Now().Add(-time.Second)},
		{"no window", time.Time{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gr := rfc4724SentGR(t, func(r *Reactor, _ *PeerSettings) {
				r.SetRestartStart(restartedStart(t))
				r.SetRestartUntil(tc.restartUntil)
			})

			assert.True(t, gr.RestartState, "a restarting speaker sets the Restart State bit")
			assert.Equal(t, uint16(120), gr.RestartTime, "the Restart Time is the plugin's")
			assert.Equal(t, []capability.GracefulRestartFamily{{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast}},
				gr.Families, "the family tuple is the plugin's, F clear: no forwarding plane preserved")
		})
	}
}

// TestRFC4724OpenOutsideTheRestartWindowClearsRestartState builds the OPEN of a speaker that
// owes no Restart State bit: one that did not restart, and one whose peer is back.
//
// VALIDATES: RFC 4724 Section 4.2 -- "In re-establishing the session, the "Restart State"
// bit in the Graceful Restart Capability of the OPEN message sent by the Receiving Speaker
// MUST NOT be set unless the Receiving Speaker has restarted."
// RFC 4724 does not say what a speaker sends when a session is lost again after it was
// re-established following a restart. Ze's reading: Section 4.1 asks for the bit "To
// re-establish the session with its peer", so the duty ends for that peer once the session is
// Established. A later loss is no restart of Ze, and getPluginCapabilities leaves R clear
// although the restart window is still open. TestRestartStateBitEndsAtFirstEstablished proves
// over TCP that Established ends the duty, for that peer alone, and that a failed attempt does not.
// PREVENTS: a Restart State bit set on every OPEN, which makes the peer treat each
// re-establishment as a restart of Ze and defer its own End-of-RIB handling.
//
// RFC requirement: RFC4724-4.2-6 positive -- on a cold start, with a passed deadline and no restart, and, by Ze's reading, once endRestartState ran for the peer after a restart, the OPEN built through Peer.getPluginCapabilities carries the Graceful Restart Capability with the Restart State bit clear and Restart Time 120.
// RFC requirement: RFC4724-4.1-4 negative -- the Restart State bit is not set blanket: the same production path leaves it clear when the speaker is not restarting.
func TestRFC4724OpenOutsideTheRestartWindowClearsRestartState(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(r *Reactor, settings *PeerSettings)
	}{
		{"cold start", func(r *Reactor, _ *PeerSettings) { r.SetRestartUntil(time.Time{}) }},
		{"deadline passed, no restart", func(r *Reactor, _ *PeerSettings) { r.SetRestartUntil(time.Now().Add(-time.Second)) }},
		{"peer is back after a restart", func(r *Reactor, settings *PeerSettings) {
			r.SetRestartStart(restartedStart(t))
			r.SetRestartUntil(time.Now().Add(time.Hour))
			r.endRestartState(settings)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gr := rfc4724SentGR(t, tc.prepare)

			assert.False(t, gr.RestartState, "a speaker that owes no Restart State leaves the bit clear")
			assert.Equal(t, uint16(120), gr.RestartTime, "the Restart Time is the plugin's")
		})
	}
}
