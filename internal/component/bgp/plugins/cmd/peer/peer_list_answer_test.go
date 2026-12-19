package peer

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// threePeerStates is a speaker with one established peer, one failed peer and
// one peer an operator shut down.
func threePeerStates() []plugin.PeerInfo {
	return []plugin.PeerInfo{
		{
			Name: "up1", Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001),
			State: plugin.PeerStateEstablished, FSMState: fsmstate.Established,
			EstablishedAt: time.Now().Add(-time.Hour), Uptime: time.Hour, HasEstablished: true,
		},
		{
			Name: "failed1", Address: netip.MustParseAddr("192.0.2.2"), PeerAS: rpc.RemoteASOf(65002),
			State: plugin.PeerStateConnecting, FSMState: fsmstate.Active,
			HasEstablished: true, Downtime: 5 * time.Minute, FlapCount: 3,
			LastNotifDirection: plugin.NotifReceived, LastNotifCode: 6, LastNotifSubcode: 2,
			LastNotifTime: time.Now().Add(-5 * time.Minute),
		},
		{
			Name: "shut1", Address: netip.MustParseAddr("192.0.2.3"), PeerAS: rpc.RemoteASOf(65003),
			State: plugin.PeerStateIdleHold, AdministrativeDown: true,
		},
	}
}

func liveEntries(peers []plugin.PeerInfo) []*sessionFactEntry {
	entries := make([]*sessionFactEntry, 0, len(peers))
	for i := range peers {
		entries = append(entries, liveFactEntry(&peers[i]))
	}
	return entries
}

// VALIDATES: `show bgp peer` answers the peer rows themselves, a list, each row
// naming the configured peer under "name" beside its "address", with no
// speaker aggregate, no wrapping record and no "peer" field (AC-4, the second
// 2026-12-14 row of docs/architecture/api/commands.md).
// PREVENTS: pipes such as `| select name state` acting on a record that wraps
// the rows, and the configured name under the former "peer" key.
func TestShowBgpPeerAnswersTheRowList(t *testing.T) {
	reactor := &mockReactor{peers: threePeerStates()}
	resp, err := handleBgpPeers(newTestContext(reactor), commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	rows, ok := resp.Data.(plugin.Slice[plugin.Map])
	require.True(t, ok, "show bgp peer answers a list of rows, got %T", resp.Data)
	require.Len(t, rows, 3)
	for _, row := range rows {
		assert.NotContains(t, row, fieldPeer, "a peer row names the configured peer under name")
		assert.NotContains(t, row, fieldPeersConfigured, "a peer row holds no speaker aggregate")
		assert.Contains(t, row, fieldAddress)
		assert.Contains(t, row, fieldName)
	}
	names := []any{rows[0][fieldName], rows[1][fieldName], rows[2][fieldName]}
	assert.ElementsMatch(t, []any{"up1", "failed1", "shut1"}, names)
}

// VALIDATES: `show bgp peer failed1` (the default selector's rewrite to
// `| limit name`) answers the list holding that one peer's row.
// PREVENTS: the selection answering the whole list, or a record.
func TestShowBgpPeerSelectionAnswersOneRow(t *testing.T) {
	reactor := &mockReactor{peers: threePeerStates()}
	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{{
		Name: pipeOpLimit, Args: []string{limitKeyName, "failed1"},
	}})
	resp, err := handleBgpPeers(newTestContext(reactor), args)
	require.NoError(t, err)
	rows, ok := resp.Data.(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, rows, 1)
	assert.Equal(t, "failed1", rows[0][fieldName])
	assert.Equal(t, "192.0.2.2", rows[0][fieldAddress])
}

// VALIDATES: defect (2) of AC-4: each route count carries exactly what its name
// says. The RIB's "in" is the paths it holds from the peer, and the RIB holds
// only what the import policy accepted (the reactor dispatches no denied
// UPDATE: Reactor.notifyOneMessage, enqueueFilteredIngress), so "in" is written
// as "routes-accepted"; the count before import policy, "routes-received", is
// the peer session's (addSessionRoutesReceived), so the RIB merge writes none.
// PREVENTS: the post-policy count named as the pre-policy "routes-received",
// and the same count written under two names. Red before the fix:
// mergeRibRouteCounts wrote row["routes-received"] = c.In and
// row["routes-accepted"] = c.In.
func TestRoutesAcceptedIsNotACopyOfRoutesReceived(t *testing.T) {
	accepted, sent := 7, 4
	row := map[string]any{}
	mergeRibRouteCounts(row, "192.0.2.1", map[string]ribRouteCount{
		"192.0.2.1": {In: 10, Out: 5, AcceptedPrefixes: &accepted, SentPrefixes: &sent},
	})
	assert.Equal(t, 10, row["routes-accepted"], "the RIB's post-import-policy path count is the accepted count")
	assert.Equal(t, 5, row["routes-sent"])
	assert.Equal(t, 7, row[summaryFieldAcceptedPrefixes])
	assert.Equal(t, 4, row[summaryFieldSentPrefixes])
	assert.NotContains(t, row, "routes-received", "the RIB merge never writes the session's pre-policy count")
	assert.Len(t, row, 4, "the four counts the RIB answers, and no copy under a second name")
}

// VALIDATES: defect (3) of AC-4: every count of one answer is over one scope.
// `show bgp | status` counts every configured peer, the administratively down
// peer apart from the failed one, and is unhealthy only for the failed one.
// PREVENTS: peers-configured over every peer beside established and healthy
// counts over a selection, and an operator's shutdown counted as a failure.
// Red before the fix: buildBgpStatusResponse took peersConfigured separately
// from the rows it counted, and counted no administrative-down peers.
func TestBgpStatusCountsOneScopeAdminDownApart(t *testing.T) {
	peers := threePeerStates()
	resp := buildBgpStatusResponse(plugin.ReactorStats{LocalAS: 65000}, liveEntries(peers))
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 3, data[fieldPeersConfigured])
	assert.Equal(t, 1, data[fieldPeersEstablished])
	assert.Equal(t, 1, data[fieldPeersDown], "the failed peer alone is down")
	assert.Equal(t, 1, data[fieldPeersAdminDown], "the shut-down peer is counted apart")
	assert.Equal(t, false, data["healthy"])
	assert.Equal(t, 3, data[fieldCount])
}

// VALIDATES: an administratively down peer does not make the speaker
// unhealthy: healthy holds when no configured peer is down for another reason.
// PREVENTS: counting an operator's shutdown as a failed peer.
func TestBgpStatusHealthyWithOnlyAdminDownPeers(t *testing.T) {
	peers := threePeerStates()
	resp := buildBgpStatusResponse(plugin.ReactorStats{}, liveEntries([]plugin.PeerInfo{peers[0], peers[2]}))
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 0, data[fieldPeersDown])
	assert.Equal(t, 1, data[fieldPeersAdminDown])
	assert.Equal(t, true, data["healthy"])
}

// VALIDATES: the status rows show "up-down", the time since the session last
// went up or down, and carry the administrative-down flag, the last error and
// the configured name.
// PREVENTS: a down peer's row reading its session uptime, 0s, which says
// nothing about how long it has been down. Red before the fix: the status row
// carried "uptime" and no "up-down".
func TestBgpStatusRowShowsUpDown(t *testing.T) {
	peers := threePeerStates()
	resp := buildBgpStatusResponse(plugin.ReactorStats{}, liveEntries(peers))
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	rows, ok := data[fieldPeers].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, rows, 3)
	failed := rows[1]
	assert.Equal(t, "failed1", failed[fieldName])
	assert.Equal(t, "5m0s", failed[summaryFieldUpDown])
	assert.NotContains(t, failed, fieldUptime)
	assert.NotContains(t, failed, fieldPeer)
	assert.Equal(t, false, failed[summaryFieldAdministrativeDown])
	assert.NotEmpty(t, failed[summaryFieldLastError])
	assert.Equal(t, true, rows[2][summaryFieldAdministrativeDown])
}

// VALIDATES: the compact `show bgp | summary` row keeps its fields and gains
// the administrative-down marking, the flap count and the last error, each a
// separate field in the structured answer.
// PREVENTS: a summary table with no administrative-down marking, flap count or
// last error (the third 2026-12-14 row of docs/architecture/api/commands.md).
func TestBgpSummaryRowCarriesAdminDownFlapsAndLastError(t *testing.T) {
	peers := threePeerStates()
	rib := ribSummary{}
	row := projectSummaryPeerRow(buildPeerRow(&peers[1], &rib, family.Family{}))
	assert.Equal(t, "failed1", row[fieldName])
	assert.Equal(t, "192.0.2.2", row[fieldAddress])
	assert.EqualValues(t, 3, row[summaryFieldFlapCount])
	assert.NotEmpty(t, row[summaryFieldLastError])
	assert.Equal(t, false, row[summaryFieldAdministrativeDown])
	assert.Equal(t, fsmstate.Active.LowerString(), row[fieldState])
	assert.Contains(t, row, fieldPeerState)
	assert.Contains(t, row, fieldStateReason)
	assert.NotContains(t, row, fieldPeer)
}

// VALIDATES: defect (4) of AC-4: a configured static peer with no live session
// is a row of the peer list, state idle, with the reason it is not running.
// PREVENTS: such a peer appearing only in `| session-facts`. Red before the
// fix: the peer list was built from the live peers alone.
func TestConfiguredStaticPeerWithoutSessionIsARow(t *testing.T) {
	reactor := &inspectionMockReactor{
		peers: threePeerStates()[:1],
		appliedStatic: []plugin.AppliedPeerInfo{
			{Name: "up1", Address: netip.MustParseAddr("192.0.2.1"), CanonicalPath: "/bgp/peer/up1"},
			{Name: "cold1", Address: netip.MustParseAddr("192.0.2.9"), ConfiguredPort: 179, PeerAS: 65009, CanonicalPath: "/bgp/peer/cold1"},
		},
	}
	reactor.peers[0].ConfiguredPort = 0
	resp, err := handleBgpPeers(newTestContext(reactor), commandtest.Args())
	require.NoError(t, err)
	rows, ok := resp.Data.(plugin.Slice[plugin.Map])
	require.True(t, ok)
	var cold plugin.Map
	for _, row := range rows {
		if row[fieldName] == "cold1" {
			cold = row
		}
	}
	require.NotNil(t, cold, "the configured static peer with no session is a row: %v", rows)
	assert.Equal(t, fsmstate.Idle.LowerString(), cold[fieldState])
	assert.Equal(t, plugin.PeerStateStopped.String(), cold[fieldPeerState])
	assert.Equal(t, configuredOnlyReason, cold[fieldReasonDetail])
	assert.Equal(t, "192.0.2.9", cold[fieldAddress])
}

// VALIDATES: defect (5) of AC-4: the RIB figures of a selection are asked for
// the selected peers alone, and bare `show bgp` asks for every peer.
// PREVENTS: `show bgp peer edge1` reading the RIB figures of every peer.
// Red before the fix: fetchRIBSummary built `show rib | limit protocol bgp |
// status` with no peer narrowing whatever the selection.
func TestRIBStatusLineFollowsTheSelection(t *testing.T) {
	selected := []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::1")}
	assert.Equal(t, "show rib | limit protocol bgp | limit peer 192.0.2.1,2001:db8::1 | limit family ipv4/unicast | status",
		ribStatusLine("ipv4/unicast", selected))
	assert.Equal(t, "show rib | limit protocol bgp | status", ribStatusLine("", nil))
	assert.False(t, strings.Contains(ribStatusLine("", nil), "limit peer"))
}

// VALIDATES: defect (6) of AC-4: a session-facts row names the configured peer
// under "name" alone, live or configured-only.
// PREVENTS: the same name under both "name" and "peer". Red before the fix:
// both row builders wrote both keys.
func TestSessionFactsRowsHoldNameOnly(t *testing.T) {
	peers := threePeerStates()
	live := buildSessionFactsRow(&peers[0])
	assert.Equal(t, "up1", live[fieldName])
	assert.NotContains(t, live, fieldPeer)

	configured := buildConfiguredOnlyFactsRow(&plugin.AppliedPeerInfo{Name: "cold1", Address: netip.MustParseAddr("192.0.2.9")})
	assert.Equal(t, "cold1", configured[fieldName])
	assert.NotContains(t, configured, fieldPeer)
}

// VALIDATES: `| capabilities` and `| statistics` on `show bgp peer` are pipe
// aliases of their `| select` over the peer rows, so each answers exactly what
// its expansion answers; `show bgp peer` declares no view of BGP's own named
// summary, status or extensive, and bare `show bgp` declares `| summary` and
// `| status` and no `| limit`.
// PREVENTS: a second producer of the capabilities view, and the views placed on
// the wrong command (the third 2026-12-14 row).
func TestPeerViewsAreDeclaredWhereTheRulingPlacesThem(t *testing.T) {
	aliases := map[string]string{}
	for _, alias := range command.AliasesForCommand(cmdBgpPeer) {
		aliases[alias.Name] = alias.Expansion
	}
	assert.Equal(t, "select name address state capabilities", aliases[pipeOpCapabilities])
	assert.Equal(t, "select name address remote-as state up-down statistics", aliases[pipeOpStatistics])

	peerFilters := map[string]bool{}
	for _, filter := range command.PipeFiltersForCommand(cmdBgpPeer) {
		peerFilters[filter.Name] = true
	}
	assert.True(t, peerFilters[pipeOpHistory])
	assert.True(t, peerFilters[pipeOpSessionFacts])
	assert.True(t, peerFilters[pipeOpLimit])
	for _, absent := range []string{pipeOpSummary, pipeOpStatus, "extensive", pipeOpCapabilities, pipeOpStatistics} {
		assert.False(t, peerFilters[absent], "show bgp peer declares no %q filter of its own", absent)
	}

	bgpFilters := map[string]bool{}
	for _, filter := range command.PipeFiltersForCommand(cmdBgp) {
		bgpFilters[filter.Name] = true
	}
	assert.True(t, bgpFilters[pipeOpSummary])
	assert.True(t, bgpFilters[pipeOpStatus])
	for _, absent := range []string{pipeOpLimit, pipeOpHistory, pipeOpSessionFacts, "extensive", pipeOpCapabilities, pipeOpStatistics} {
		assert.False(t, bgpFilters[absent], "show bgp declares no %q filter", absent)
	}
}
