// Design: docs/architecture/api/commands.md — show bgp peer selection
// Detail: selector_refusal.go — the refusal of a peer selector that selects no peer

package peer

import (
	"net/netip"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// selectorRefusalViews is every view of `show bgp peer` that narrows by
// `| limit`, the bare answer included as "".
var selectorRefusalViews = []string{
	"", pipeOpSummary, pipeOpStatus, pipeOpCapabilities,
	pipeOpStatistics, pipeOpHistory, pipeOpSessionFacts,
}

// selectorRefusalPeers answers two named peers and one unnamed peer, listed
// out of order, so a refusal's peer list is proved sorted with named peers
// first.
func selectorRefusalPeers() []plugin.PeerInfo {
	established := func(address, name string, as uint32) plugin.PeerInfo {
		return plugin.PeerInfo{
			Address:             netip.MustParseAddr(address),
			Name:                name,
			PeerAS:              rpc.RemoteASOf(as),
			LocalAS:             65000,
			State:               plugin.PeerStateEstablished,
			FSMState:            fsmstate.Established,
			NegotiationComplete: true,
			NegotiatedFamilies:  []family.Family{family.IPv4Unicast},
		}
	}
	return []plugin.PeerInfo{
		established("198.51.100.3", "", 65002),
		established("192.0.2.2", "edge-2", 65001),
		established("192.0.2.1", "edge-1", 65001),
	}
}

// selectorRefusalDispatcher answers `show bgp peer` over peers the way the daemon
// does, the default-key rewrite of `show bgp peer <word>` included.
func selectorRefusalDispatcher(t *testing.T, peers []plugin.PeerInfo) (*pluginserver.Dispatcher, *pluginserver.CommandContext) {
	t.Helper()
	reactor := &mockReactor{
		peers: peers,
		stats: plugin.ReactorStats{PeerCount: len(peers)},
	}
	d := pluginserver.NewDispatcher()
	require.NoError(t, d.Register(cmdBgpPeer, handleBgpPeers, "The BGP peer rows"))
	return d, newTestContext(reactor)
}

// withView answers line followed by view, or line alone for the bare answer.
func withView(line, view string) string {
	if view == "" {
		return line
	}
	return line + " | " + view
}

// TestShowBgpRefusesAPeerNameNoPeerHolds holds `show bgp peer <name>` and
// `show bgp peer | limit name <name>` to a refusal, on every view, when no peer
// holds the name.
//
// VALIDATES: the refusal names the selector, says no peer matches it, lists
// the peers sorted with named ones first, and its fix selects the first one.
// PREVENTS: an unknown peer answered with no rows, which reads as "that peer
// has nothing to show".
func TestShowBgpRefusesAPeerNameNoPeerHolds(t *testing.T) {
	d, ctx := selectorRefusalDispatcher(t, selectorRefusalPeers())

	lines := []string{"show bgp peer ghost"}
	for _, view := range selectorRefusalViews {
		lines = append(lines, withView("show bgp peer | limit name ghost", view))
	}
	for _, line := range lines {
		t.Run(line, func(t *testing.T) {
			refusal := dispatchRefused(t, d, ctx, line)
			assert.Equal(t, `no BGP peer matches "ghost"`, refusal.Problem())
			assert.Contains(t, refusal.Why(), "no configured BGP peer that you may see matches it")
			assert.Contains(t, refusal.Why(), "The peers you may see are edge-1 (192.0.2.1), edge-2 (192.0.2.2), 198.51.100.3")
			assert.NotContains(t, refusal.Why(), " more")
			assert.Equal(t, "show bgp peer | limit name edge-1", refusal.Fix())
		})
	}
}

// TestShowBgpRefusesAnAddressNoPeerHolds holds an address selector, an AS
// selector and a glob to the same refusal when each selects no peer.
//
// VALIDATES: every selector that names peers is judged, not only a name.
// PREVENTS: `show bgp peer 192.0.2.99` answering no rows.
func TestShowBgpRefusesAnAddressNoPeerHolds(t *testing.T) {
	d, ctx := selectorRefusalDispatcher(t, selectorRefusalPeers())

	for _, tc := range []struct{ key, value string }{
		{"ip", "192.0.2.99"},
		{"name", "as65099"},
		{"asn", "65099"},
		{"ip", "203.0.113.*"},
		{"ip", "192.0.2.98,192.0.2.99"},
	} {
		for _, view := range selectorRefusalViews {
			line := withView("show bgp peer | limit "+tc.key+" "+tc.value, view)
			t.Run(line, func(t *testing.T) {
				refusal := dispatchRefused(t, d, ctx, line)
				assert.Equal(t, "no BGP peer matches "+strconv.Quote(tc.value), refusal.Problem())
				assert.Contains(t, refusal.Why(), "edge-1 (192.0.2.1)")
				assert.Equal(t, "show bgp peer | limit name edge-1", refusal.Fix())
			})
		}
	}
	refusal := dispatchRefused(t, d, ctx, "show bgp peer 192.0.2.99")
	assert.Equal(t, `no BGP peer matches "192.0.2.99"`, refusal.Problem())
}

// TestShowBgpKnownPeerSelectorsStillAnswer holds every selector that selects
// a peer, and every true empty answer, to an answer rather than a refusal.
//
// VALIDATES: a known name or address answers its peer on every view; `*` over
// no peer, an exclusion of every peer, a narrowing of two known peers with no
// peer in common, and a known peer that lacks the selected family each answer
// no rows.
// PREVENTS: the refusal reaching a selector that names a peer the caller may
// see, or an empty answer that is the true one.
func TestShowBgpKnownPeerSelectorsStillAnswer(t *testing.T) {
	d, ctx := selectorRefusalDispatcher(t, selectorRefusalPeers())

	for _, view := range selectorRefusalViews {
		for _, limit := range []string{"name edge-2", "ip 192.0.2.2", "ip 198.51.100.3"} {
			line := withView("show bgp peer | limit "+limit, view)
			t.Run(line, func(t *testing.T) {
				resp, err := d.Dispatch(ctx, line)
				require.NoError(t, err)
				require.NotNil(t, resp)
				assert.Equal(t, plugin.StatusDone, resp.Status)
			})
		}
	}
	assert.Equal(t, 1, overviewPeerCount(t, d, ctx, "show bgp peer edge-2"))
	assert.Equal(t, 1, overviewPeerCount(t, d, ctx, "show bgp peer 198.51.100.3"))
	assert.Equal(t, 2, overviewPeerCount(t, d, ctx, "show bgp peer | limit name !ghost | limit asn 65001"))
	assert.Equal(t, 0, overviewPeerCount(t, d, ctx, "show bgp peer | limit name edge-1 | limit name edge-2"),
		"two known peers with none in common answer no rows")
	assert.Equal(t, 0, overviewPeerCount(t, d, ctx, "show bgp peer | limit name edge-1 | limit family ipv6/unicast"),
		"a known peer that lacks the family answers no rows")

	only, onlyCtx := selectorRefusalDispatcher(t, selectorRefusalPeers()[2:])
	assert.Equal(t, 0, overviewPeerCount(t, only, onlyCtx, "show bgp peer | limit name !edge-1"),
		"an exclusion of the only peer answers no rows")

	none, noneCtx := selectorRefusalDispatcher(t, nil)
	assert.Equal(t, 0, overviewPeerCount(t, none, noneCtx, "show bgp peer | limit ip *"),
		"`*` over no peer answers no rows")
}

// TestShowBgpUnmatchedSelectorWithNoPeerConfigured holds the refusal's fix to
// the bare command when the caller may see no peer.
//
// VALIDATES: the why says no peer is configured and the fix is `show bgp peer`.
// PREVENTS: a fix that names a peer that does not exist.
func TestShowBgpUnmatchedSelectorWithNoPeerConfigured(t *testing.T) {
	d, ctx := selectorRefusalDispatcher(t, nil)

	for _, line := range []string{"show bgp peer ghost", "show bgp peer | limit name ghost | session-facts"} {
		refusal := dispatchRefused(t, d, ctx, line)
		assert.Equal(t, `no BGP peer matches "ghost"`, refusal.Problem(), "%q", line)
		assert.Contains(t, refusal.Why(), "no BGP peer that you may see is configured", "%q", line)
		assert.Equal(t, "show bgp peer", refusal.Fix(), "%q", line)
	}
}

// TestShowBgpUnmatchedSelectorListsABoundedNumberOfPeers holds the refusal's
// peer list to knownPeerListMax entries.
//
// VALIDATES: past the bound the why says how many peers it left out.
// PREVENTS: a refusal on a speaker with thousands of peers printing them all.
func TestShowBgpUnmatchedSelectorListsABoundedNumberOfPeers(t *testing.T) {
	const peerCount = knownPeerListMax + 4
	peers := make([]plugin.PeerInfo, 0, peerCount)
	for i := peerCount - 1; i >= 0; i-- {
		peers = append(peers, plugin.PeerInfo{
			Address: netip.AddrFrom4([4]byte{192, 0, 2, byte(10 + i)}),
			Name:    "p" + strconv.Itoa(10+i),
			PeerAS:  rpc.RemoteASOf(65001),
			State:   plugin.PeerStateEstablished,
		})
	}
	d, ctx := selectorRefusalDispatcher(t, peers)

	refusal := dispatchRefused(t, d, ctx, "show bgp peer ghost")
	lastListed := "p" + strconv.Itoa(10+knownPeerListMax-1) + " ("
	firstUnlisted := "p" + strconv.Itoa(10+knownPeerListMax) + " ("
	assert.Contains(t, refusal.Why(), "p10 (192.0.2.10)")
	assert.Contains(t, refusal.Why(), lastListed)
	assert.NotContains(t, refusal.Why(), firstUnlisted)
	assert.Contains(t, refusal.Why(), " and 4 more")
	assert.Equal(t, "show bgp peer | limit name p10", refusal.Fix())
}

// TestShowBgpUnmatchedSelectorListsOnlyGrantedPeers holds a plugin caller's
// refusal to the peers its `cli:show bgp peer` grant admits.
//
// VALIDATES: a peer the grant hides is refused exactly like a peer that does
// not exist, and neither refusal names a hidden peer, on the live views and
// on `| session-facts`.
// PREVENTS: the refusal listing a peer the caller may not see, or telling a
// hidden peer apart from a missing one.
func TestShowBgpUnmatchedSelectorListsOnlyGrantedPeers(t *testing.T) {
	sharedIP := netip.MustParseAddr("192.0.2.1")
	otherIP := netip.MustParseAddr("192.0.2.10")
	peer := func(address netip.Addr, port uint16, name string, as uint32) plugin.PeerInfo {
		return plugin.PeerInfo{
			Address:        address,
			ConfiguredPort: port,
			RemotePort:     port,
			Name:           name,
			CanonicalPath:  "/bgp/peer/" + name,
			LocalAS:        65000,
			PeerAS:         rpc.RemoteASOf(as),
			FSMState:       fsmstate.Established,
			State:          plugin.PeerStateEstablished,
		}
	}
	reactor := &inspectionMockReactor{
		peers: []plugin.PeerInfo{
			peer(sharedIP, 179, "edge-a", 65001),
			peer(sharedIP, 1179, "edge-b", 65002),
			peer(otherIP, 179, "other", 65010),
		},
	}
	liveDelivery := []pluginserver.DeliveryPeer{
		{Addr: sharedIP.String(), Name: "edge-a", Path: "/bgp/peer/edge-a"},
		{Addr: sharedIP.String(), Name: "edge-b", Path: "/bgp/peer/edge-b"},
		{Addr: otherIP.String(), Name: "other", Path: "/bgp/peer/other"},
	}
	busCfg := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"script-a": {
				Send: plugin.BusDirectionBlock{TargetsPresent: true, Targets: []string{"/bgp/peer/edge-a"}},
			},
		},
	}
	srv, procs := setupShowPeerServer(t, reactor, []string{"script-a"}, busCfg, liveDelivery)
	scriptCtx := &pluginserver.CommandContext{
		Server:              srv,
		Process:             procs["script-a"],
		Sender:              plugin.SenderOf(keytest.Default("script-a")),
		BusCLIMessage:       "cli:show bgp peer",
		BusCLIReportMessage: "cli:show bgp peer",
	}
	d := srv.Dispatcher()

	cases := []struct {
		label        string
		hiddenLimit  string
		missingLimit string
	}{
		{"name", "limit name other", "limit name ghost"},
		{"ip", "limit ip " + otherIP.String(), "limit ip 192.0.2.99"},
		{"asn_other", "limit asn 65010", "limit asn 65099"},
		{"asn_shared_ip", "limit asn 65002", "limit asn 65099"},
	}
	for _, tc := range cases {
		for _, view := range []string{"", pipeOpHistory, pipeOpSessionFacts} {
			hidden := dispatchRefused(t, d, scriptCtx, withView("show bgp peer | "+tc.hiddenLimit, view))
			missing := dispatchRefused(t, d, scriptCtx, withView("show bgp peer | "+tc.missingLimit, view))
			for _, refusal := range []string{hidden.Why(), missing.Why()} {
				assert.Contains(t, refusal, "The peers you may see are edge-a (192.0.2.1)", "%s view %q", tc.label, view)
				assert.NotContains(t, refusal, "edge-b", "%s view %q", tc.label, view)
				assert.NotContains(t, refusal, "other", "%s view %q", tc.label, view)
				assert.NotContains(t, refusal, otherIP.String(), "%s view %q", tc.label, view)
				assert.NotContains(t, refusal, "65002", "%s view %q", tc.label, view)
				assert.NotContains(t, refusal, "65010", "%s view %q", tc.label, view)
			}
			assert.Equal(t, missing.Why(), hidden.Why(), "%s view %q: a hidden peer reads as a missing one", tc.label, view)
			assert.Equal(t, "show bgp peer | limit name edge-a", hidden.Fix(), "%s view %q", tc.label, view)
			assert.Equal(t, "show bgp peer | limit name edge-a", missing.Fix(), "%s view %q", tc.label, view)
		}
	}
}
