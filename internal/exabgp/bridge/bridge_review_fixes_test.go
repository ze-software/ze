// Design: docs/architecture/exabgp-bridge.md -- batch netting, API 6 control commands, neighbor creation, and FlowSpec next-hop mapping
// Related: bridge_batch.go, bridge_command.go, bridge_neighbor.go, bridge_flow.go

package bridge

import (
	"strings"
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

// TestGroupEnforcesAPIVersionAndPassesBareEOR verifies that group handling
// enforces API version locking on `peer ... group` and inside open groups,
// and lets bare `announce eor` pass through immediately like `peer * announce eor`.
//
// VALIDATES: v4-locked helper cannot run `peer * group ...`; v6-locked helper
// cannot buffer v4 `announce route ...` inside `group start`; bare v4
// `announce eor ipv4 unicast` inside `group start` dispatches immediately.
// PREVENTS: API version bypasses in `Group.read` and broken bare EOR inside groups.
func TestGroupEnforcesAPIVersionAndPassesBareEOR(t *testing.T) {
	t.Run("v4-helper-refuses-peer-inline-group", func(t *testing.T) {
		g := newGroupScript()
		// Lock to API v4 first.
		require.Equal(t, "done\n", g.send(t, "announce route 1.1.1.1/32 next-hop 11.11.11.11"))
		got := g.send(t, "peer * group announce route 2.2.2.2/32 next-hop 11.11.11.11")
		assert.Contains(t, got, "held to API 4")
		assert.True(t, strings.HasSuffix(got, "\nerror\n"), "got %q", got)
		assert.Len(t, g.runner.dispatched, 1)
	})

	t.Run("v6-helper-refuses-v4-announce-inside-open-group", func(t *testing.T) {
		g := newGroupScript()
		// Lock to API v6 first.
		require.Equal(t, "done\n", g.send(t, "peer * announce route 1.1.1.1/32 next-hop 11.11.11.11"))
		require.Contains(t, g.send(t, "group start"), `"group started"`)
		got := g.send(t, "announce route 2.2.2.2/32 next-hop 11.11.11.11")
		assert.Contains(t, got, "held to API 6")
		assert.True(t, strings.HasSuffix(got, "\nerror\n"), "got %q", got)
		end := g.send(t, "group end")
		assert.Contains(t, end, `"commands": 0`)
	})

	t.Run("v4-bare-announce-eor-inside-group-dispatches-immediately", func(t *testing.T) {
		g := newGroupScript()
		require.Equal(t, "group started\ndone\n", g.send(t, "group start"))
		require.Equal(t, "done\n", g.send(t, "announce route 1.1.1.1/32 next-hop 11.11.11.11"))
		require.Equal(t, "done\n", g.send(t, "announce eor ipv4 unicast"))
		require.Len(t, g.runner.dispatched, 1, "bare announce eor inside group must dispatch immediately")
		assert.Contains(t, g.runner.dispatched[0], "eor")
		got := g.send(t, "group end")
		assert.Equal(t, "group processed: 1 announced, 0 withdrawn\ndone\n", got)
	})
}

// TestNoPeersAllowsPeerIndependentCommands verifies that a receive-only
// endpoint (`Translator.NoPeers == true`) can still translate peer-independent
// commands (`shutdown`, `help`, `watchdog`, `create/delete neighbor`) while
// peer-scoped route and RIB commands remain rejected.
//
// VALIDATES: peer-independent controls do not fail with `errSelectorMatchesNoPeer`.
// PREVENTS: `send { to none; }` scripts being unable to issue `shutdown`, `help`,
// `announce watchdog`, or `create neighbor`.
func TestNoPeersAllowsPeerIndependentCommands(t *testing.T) {
	tr := Translator{NoPeers: true}

	cases := []struct {
		line string
		want string
	}{
		{"shutdown", "request shutdown"},
		{"daemon shutdown", "request shutdown"},
		{"help", "help"},
		{"announce watchdog svc", "request bgp watchdog announce if-exists name svc"},
		{"withdraw watchdog svc", "request bgp watchdog withdraw if-exists name svc"},
		{"create neighbor 192.0.2.9 local-address 192.0.2.1 local-as 65001 peer-as 65002", "create bgp peer 192.0.2.9"},
		{"delete neighbor 192.0.2.9", "delete bgp peer 192.0.2.9"},
	}
	for _, tc := range cases {
		got, err := tr.Line(tc.line)
		require.NoError(t, err, tc.line)
		require.Len(t, got.Commands, 1, tc.line)
		assert.Contains(t, got.Commands[0].Text, tc.want, tc.line)
	}
}

// TestWithdrawSRPolicyLiftsAttributesBeforeMP verifies that SR-Policy
// withdrawals lift `next-hop` and community attributes before `mp <afi>/sr-policy del`
// just like announcements do.
//
// VALIDATES: `convertWithdrawSRPolicy` places attributes before `mp`.
// PREVENTS: Ze's update-text parser rejecting attributes placed after `mp`.
func TestWithdrawSRPolicyLiftsAttributesBeforeMP(t *testing.T) {
	got, err := TranslateLine(
		"neighbor 10.0.0.1 withdraw ipv4 sr-policy distinguisher 0 color 100 endpoint 10.0.0.2 next-hop 1.2.3.4 community [ no-advertise ] extended-community [ target:10.0.0.1:0 ]",
	)
	require.NoError(t, err)
	require.Len(t, got.Commands, 1)
	assert.Equal(t,
		"send bgp 10.0.0.1 update text nhop 1.2.3.4 community [ no-advertise ] extended-community [ target:10.0.0.1:0 ] mp ipv4/sr-policy del distinguisher 0 color 100 endpoint 10.0.0.2",
		got.Commands[0].Text,
	)
}

// TestParseFlowSpecBridgeRouteQualifiesExtCommunities verifies that flat
// FlowSpec routes qualify bare `<asn>:<n>` route-target extended communities
// the same way unicast and braced FlowSpec routes do.
//
// VALIDATES: `parseFlowSpecBridgeRoute` calls `qualifyExtCommunities`.
// PREVENTS: bare `65001:100` missing `target:` qualification on flat FlowSpec.
func TestParseFlowSpecBridgeRouteQualifiesExtCommunities(t *testing.T) {
	got, err := TranslateLine(
		"announce ipv4 flow destination 10.0.0.0/24 extended-community [ 65001:100 ]",
	)
	require.NoError(t, err)
	require.Len(t, got.Commands, 1)
	assert.Contains(t, got.Commands[0].Text, "target:65001:100")
}

// TestAppendEscapedRuneSupplementaryPlane verifies that non-printable runes
// above U+FFFF are escaped with Python's `\UXXXXXXXX` 8-digit form rather than
// truncated to 16 bits with `\uXXXX`.
//
// VALIDATES: `appendEscapedRune` for supplementary-plane non-printable runes.
// PREVENTS: 16-bit truncation of runes > 0xFFFF in text event output.
func TestAppendEscapedRuneSupplementaryPlane(t *testing.T) {
	got := string(appendEscapedRune(nil, rune(0xE0001)))
	assert.Equal(t, `\U000e0001`, got)
}
