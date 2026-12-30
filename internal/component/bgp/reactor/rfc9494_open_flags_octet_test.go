// Design: docs/guide/graceful-restart.md -- the two bits Ze sets at connection time
// RFC: standards/rfc/short/rfc9494.md -- Section 3.1, the Flags octet of each family
// Related: peer_gr_flags.go -- restartFlagsFor, which decides the F bit of an OPEN
// Related: ../grmarker/grmarker.go -- SetFBit, which writes it into the octet
// Related: forwarding_state_test.go -- plannedRestart, reactorAfter, llgr71

package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
)

// Goal: the bit that Ze sets on the way to the OPEN is the only one in its octet.
// Method: restart a router whose plane keeps IPv4 unicast alone, and read the bytes of
// code 71 for a peer with IPv4 unicast and FlowSpec.
//
// VALIDATES: RFC 9494 Section 3.1: "The remaining bits are reserved and MUST be set to
// zero by the sender and ignored by the receiver."
// PREVENTS: a reserved bit in the OPEN after a planned restart, where the configured
// value, which has every bit clear, is written once more.
//
// RFC requirement: RFC9494-3.1-2 positive -- in the code 71 capability that Ze builds for an OPEN after a planned restart, from a configured value with every Flags octet 0x00, the Flags octet of a family whose forwarding state was kept is 0x80 and that of a family whose state was not kept is 0x00, so every reserved bit is zero.
func TestRFC9494OpenFlagsOctetHasNoReservedBit(t *testing.T) {
	restart := plannedRestart{stop: planeTree("plane"), start: planeTree("plane"), families: []family.Family{family.IPv4Unicast}}
	r := reactorAfter(restart.run(t), time.Now().Add(time.Hour),
		[]plugin.InjectedCapability{llgr71(family.IPv4Unicast, flowIPv4)})
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301))
	peer.SetReactor(r)

	capabilities := peer.pluginCapabilitySnapshot().capabilities
	require.Len(t, capabilities, 1)
	wire := make([]byte, capabilities[0].Len())
	capabilities[0].WriteTo(wire, 0)

	require.Equal(t, []byte{
		71, 14,
		0, 1, 1, 0x80, 0x00, 0x0e, 0x10, // ipv4/unicast, kept
		0, 1, 133, 0x00, 0x00, 0x0e, 0x10, // ipv4/flow, not kept
	}, wire)
}
