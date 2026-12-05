// Design: docs/architecture/exabgp-bridge.md -- batch netting, API 6 control commands, neighbor creation, and FlowSpec next-hop mapping
// Related: bridge_batch.go, bridge_command.go, bridge_neighbor.go, bridge_flow.go

package bridge

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBridgeBatchNettingIsolatesDistinctPeers verifies that batch netting keeps
// route commands for different peers independent.
//
// VALIDATES: announcing a route to peer A and withdrawing the same prefix on
// peer B in one batch keeps both commands; withdrawing the same prefix on two
// distinct peers keeps both withdrawals; a wide announce followed by a narrow
// withdrawal preserves announce-before-withdraw order; a watchdog announce is
// not canceled by a plain withdrawal of the same prefix.
// PREVENTS: silent cross-peer route drops where a withdrawal for one peer
// cancels an announcement or withdrawal aimed at a different peer in the same
// write.
func TestBridgeBatchNettingIsolatesDistinctPeers(t *testing.T) {
	t.Run("announce peer A and withdraw peer B both survive", func(t *testing.T) {
		netted := Net(batchOf(t,
			"neighbor 10.0.0.1 announce route 192.0.2.0/24 next-hop 10.0.0.254",
			"neighbor 10.0.0.2 withdraw route 192.0.2.0/24 next-hop 10.0.0.254",
		))
		require.Len(t, netted, 2, "disjoint peers must not cancel each other")
		texts := dispatchedText(netted)
		assert.Contains(t, texts[0], "send bgp 10.0.0.2 ")
		assert.Contains(t, texts[0], "del 192.0.2.0/24")
		assert.Contains(t, texts[1], "send bgp 10.0.0.1 ")
		assert.Contains(t, texts[1], "add 192.0.2.0/24")
	})

	t.Run("withdraw on two distinct peers keeps both withdrawals", func(t *testing.T) {
		netted := Net(batchOf(t,
			"neighbor 10.0.0.1 withdraw route 192.0.2.0/24 next-hop 10.0.0.254",
			"neighbor 10.0.0.2 withdraw route 192.0.2.0/24 next-hop 10.0.0.254",
		))
		require.Len(t, netted, 2, "withdrawals for distinct peers must both dispatch")
		texts := dispatchedText(netted)
		assert.Contains(t, texts[0], "send bgp 10.0.0.1 ")
		assert.Contains(t, texts[1], "send bgp 10.0.0.2 ")
	})

	t.Run("wide announce then narrow withdraw keeps write order", func(t *testing.T) {
		netted := Net(batchOf(t,
			"neighbor * announce route 192.0.2.0/24 next-hop 10.0.0.254",
			"neighbor 10.0.0.1 withdraw route 192.0.2.0/24 next-hop 10.0.0.254",
		))
		require.Len(t, netted, 2, "both wide announce and narrow withdraw must dispatch")
		texts := dispatchedText(netted)
		assert.Contains(t, texts[0], "send bgp * ")
		assert.Contains(t, texts[0], "add 192.0.2.0/24")
		assert.Contains(t, texts[1], "send bgp 10.0.0.1 ")
		assert.Contains(t, texts[1], "del 192.0.2.0/24")
	})

	t.Run("narrow announce then wide withdraw cancels announce", func(t *testing.T) {
		netted := Net(batchOf(t,
			"neighbor 10.0.0.1 announce route 192.0.2.0/24 next-hop 10.0.0.254",
			"neighbor * withdraw route 192.0.2.0/24 next-hop 10.0.0.254",
		))
		require.Len(t, netted, 1, "wide withdraw covers narrow announce")
		assert.Contains(t, netted[0].Command.Text, "send bgp * ")
		assert.Contains(t, netted[0].Command.Text, "del 192.0.2.0/24")
	})

	t.Run("watchdog announce is not canceled by plain withdraw", func(t *testing.T) {
		netted := Net(batchOf(t,
			"announce route 192.0.2.0/24 next-hop 10.0.0.254 watchdog wd1",
			"withdraw route 192.0.2.0/24 next-hop 10.0.0.254",
		))
		require.Len(t, netted, 2, "watchdog announce and plain withdraw are distinct")
	})
}

// TestBridgePeerScopedV6RIBCommands verifies that peer-scoped ExaBGP 6.0 RIB
// control commands translate to their Ze clear bgp rib counterparts.
//
// VALIDATES: `peer <sel> rib clear out`, `peer <sel> rib clear in`, and
// `peer <sel> rib flush out` translate with the addressed selector.
// PREVENTS: peer-scoped API 6 RIB commands failing with ErrLineNotTranslated
// because v4ControlSpelling ran only before selector stripping.
func TestBridgePeerScopedV6RIBCommands(t *testing.T) {
	cases := []struct {
		line       string
		wantCmd    string
		wantSel    string
		wantAdjOut bool
	}{
		{
			line:       "peer 10.0.0.1 rib clear out",
			wantCmd:    "clear bgp rib advertised 10.0.0.1",
			wantSel:    "10.0.0.1",
			wantAdjOut: true,
		},
		{
			line:    "peer * rib flush out",
			wantCmd: "clear bgp rib out *",
			wantSel: "*",
		},
		{
			line:    "peer 10.0.0.1 rib clear in",
			wantCmd: "clear bgp rib in 10.0.0.1",
			wantSel: "10.0.0.1",
		},
	}

	translator := Translator{}
	for _, tc := range cases {
		got, err := translator.Line(tc.line)
		require.NoError(t, err, tc.line)
		require.Len(t, got.Commands, 1, tc.line)
		assert.Equal(t, tc.wantCmd, got.Commands[0].Text, tc.line)
		assert.Equal(t, tc.wantSel, got.Selector, tc.line)
		assert.Equal(t, tc.wantAdjOut, got.Commands[0].WithdrawsAdjRIBOut, tc.line)
	}
}

// TestNeighborCreateAcceptsHyphenatedSAFIs verifies that `create neighbor`
// translates hyphenated ExaBGP SAFIs and maps ExaBGP SAFI aliases to Ze names.
//
// VALIDATES: ipv4-mpls-vpn, ipv4-nlri-mpls, ipv4-flow-vpn, ipv4-sr-policy,
// ipv6-mcast-vpn, and bgp-ls-bgp-ls each translate to their Ze family names.
// PREVENTS: neighborFamilies rejecting valid hyphenated SAFIs on the second
// hyphen.
func TestNeighborCreateAcceptsHyphenatedSAFIs(t *testing.T) {
	translator := Translator{}
	line := "create neighbor 10.0.0.2 local-address 10.0.0.1 local-as 65001 peer-as 65002 " +
		"family-allowed ipv4-mpls-vpn/ipv4-nlri-mpls/ipv4-flow-vpn/ipv4-sr-policy/ipv6-mcast-vpn/bgp-ls-bgp-ls"
	got, err := translator.Line(line)
	require.NoError(t, err)
	require.Len(t, got.Commands, 1)
	assert.Contains(t, got.Commands[0].Text,
		"family ipv4/mpls-vpn,ipv4/mpls-label,ipv4/flow-vpn,ipv4/sr-policy,ipv6/mvpn,bgp-ls/bgp-ls")
}

// TestBridgeFlowSpecMapsIPv4NextHopOnIPv6 verifies that IPv4 next hops on IPv6
// FlowSpec routes are mapped to IPv4-mapped IPv6 addresses.
//
// VALIDATES: both braced `flow route` (including `redirect-simpson`) and flat
// `announce ipv6 flow` map an IPv4 next hop to `::ffff:<ipv4>`.
// PREVENTS: IPv6 FlowSpec routes carrying raw 4-octet IPv4 next hops in
// violation of RFC 2545 Section 3 and docs/architecture/exabgp-bridge.md.
func TestBridgeFlowSpecMapsIPv4NextHopOnIPv6(t *testing.T) {
	translator := Translator{}

	braced, err := translator.Line(
		"announce flow route { match { destination 2001:db8::/32; } then { redirect-simpson 192.0.2.1; } }",
	)
	require.NoError(t, err)
	require.Len(t, braced.Commands, 1)
	assert.Contains(t, braced.Commands[0].Text, "nhop ::ffff:192.0.2.1")

	flat, err := translator.Line(
		"announce ipv6 flow destination 2001:db8::/32 next-hop 192.0.2.1",
	)
	require.NoError(t, err)
	require.Len(t, flat.Commands, 1)
	assert.Contains(t, flat.Commands[0].Text, "nhop ::ffff:192.0.2.1")
}
