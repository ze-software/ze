// Design: docs/architecture/api/commands.md -- the state cell and the column orders of `show bgp`.
package peer

import (
	"encoding/json"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// stateCellPeers are the live peers of the state-cell tests: two established
// peers holding 10 routes before import policy (the RIB answers 8 accepted and
// 5 sent for the first alone), an administratively disabled peer, a peer in
// `active` with no reason, and an idle peer with a reason.
func stateCellPeers() []plugin.PeerInfo {
	v4 := []family.Family{family.IPv4Unicast}
	received := plugin.SessionPrefixCounts{RoutesReceived: []plugin.FamilyRouteCount{{Family: family.IPv4Unicast, Routes: 10}}}
	return []plugin.PeerInfo{
		{
			Name: "up1", Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001),
			State: plugin.PeerStateEstablished, FSMState: fsmstate.Established, StateReason: plugin.PeerStateReasonNone,
			NegotiatedFamilies: v4, SessionMessagesMeasured: true, SessionPrefixCounts: received,
		},
		{
			Name: "up2", Address: netip.MustParseAddr("192.0.2.2"), PeerAS: rpc.RemoteASOf(65002),
			State: plugin.PeerStateEstablished, FSMState: fsmstate.Established, StateReason: plugin.PeerStateReasonNone,
			NegotiatedFamilies: v4, SessionMessagesMeasured: true, SessionPrefixCounts: received,
		},
		{
			Name: "off1", Address: netip.MustParseAddr("192.0.2.3"), PeerAS: rpc.RemoteASOf(65003),
			State: plugin.PeerStateIdleHold, FSMState: fsmstate.Idle, StateReason: plugin.PeerStateReasonOperatorShutdown,
			AdministrativeDown: true, ConfiguredFamilies: v4,
		},
		{
			Name: "act1", Address: netip.MustParseAddr("192.0.2.4"), PeerAS: rpc.RemoteASOf(65004),
			State: plugin.PeerStateConnecting, FSMState: fsmstate.Active, StateReason: plugin.PeerStateReasonNone,
			ConfiguredFamilies: v4,
		},
		{
			Name: "idle1", Address: netip.MustParseAddr("192.0.2.5"), PeerAS: rpc.RemoteASOf(65005),
			State: plugin.PeerStateStopped, FSMState: fsmstate.Idle, StateReason: plugin.PeerStateReasonNotificationReceived,
			ConfiguredFamilies: v4,
		},
	}
}

// stateCellSummaryAnswer builds the `show bgp | summary` answer the way
// buildBgpSummaryResponse does, from its producers (projectSummaryPeerRow over
// buildPeerRow and buildConfiguredOnlyPeerRow, under speakerFigures), with a
// RIB answer for the first peer alone, so the second established peer carries
// no routes-accepted.
func stateCellSummaryAnswer(t *testing.T, project bool) string {
	t.Helper()
	peers := stateCellPeers()
	rib := parseRIBSummary([]byte(`{"route-counts":[{"address":"192.0.2.1","in":8,"out":5}]}`))
	rows := make(plugin.Slice[plugin.Map], 0, len(peers)+1)
	for i := range peers {
		answered := &ribSummary{}
		if i == 0 {
			answered = &rib
		}
		row := buildPeerRow(&peers[i], answered, family.Family{})
		if project {
			row = projectSummaryPeerRow(row)
		}
		rows = append(rows, plugin.Map(row))
	}
	configured := buildConfiguredOnlyPeerRow(&plugin.AppliedPeerInfo{Name: "cfg1", Address: netip.MustParseAddr("192.0.2.6")})
	if project {
		configured = projectSummaryPeerRow(configured)
	}
	rows = append(rows, plugin.Map(configured))
	data := speakerFigures(plugin.ReactorStats{RouterID: 0xc00002fe, LocalAS: 65000})
	data[fieldPeersConfigured] = len(rows)
	data[fieldPeers] = rows
	encoded, err := json.Marshal(data)
	require.NoError(t, err)
	return string(encoded)
}

func renderBGPLine(t *testing.T, line, answer string) string {
	t.Helper()
	_, format, problem := command.ProcessPipesDefaultFormatResult(line, "")
	require.Empty(t, problem, "line %q", line)
	out, failure := format(answer)
	require.Empty(t, failure, "line %q", line)
	return out
}

// lineOf answers the rendered line that names a peer.
func lineOf(t *testing.T, out, name string) string {
	t.Helper()
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, " "+name+" ") {
			return line
		}
	}
	t.Fatalf("no line names %s in:\n%s", name, out)
	return ""
}

// TestStateCellFilterDataWait renders a peer that an import filter holds back.
//
// VALIDATES: the summary cell reads idle (filter-data-wait).
// PREVENTS: a reason the cell does not know showing as a bare idle.
func TestStateCellFilterDataWait(t *testing.T) {
	require.NoError(t, command.RegisterCommandPath(cmdBgp))
	row := projectSummaryPeerRow(buildPeerRow(&plugin.PeerInfo{
		Name: "wait1", Address: netip.MustParseAddr("192.0.2.9"), PeerAS: rpc.RemoteASOf(65009),
		State: plugin.PeerStateIdleHold, FSMState: fsmstate.Idle,
		StateReason: plugin.PeerStateReasonFilterDataWait, ReasonDetail: "no list; fix: fetch it",
	}, &ribSummary{}, family.Family{}))
	data := speakerFigures(plugin.ReactorStats{RouterID: 0xc00002fe, LocalAS: 65000})
	data[fieldPeersConfigured] = 1
	data[fieldPeers] = plugin.Slice[plugin.Map]{plugin.Map(row)}
	answer, err := json.Marshal(data)
	require.NoError(t, err)
	assert.Contains(t, renderBGPLine(t, cmdBgp+" | summary | table", string(answer)), "idle (filter-data-wait)")
}

// TestStateCellAddressWait renders a peer whose local address is on no interface.
//
// VALIDATES: the summary cell reads idle (address-wait).
// PREVENTS: a peer that waits for its address showing as a bare idle.
//
// MUTATION: answer another word for PeerStateReasonAddressWait in
// PeerStateReason.String, and the cell shows that word.
func TestStateCellAddressWait(t *testing.T) {
	require.NoError(t, command.RegisterCommandPath(cmdBgp))
	row := projectSummaryPeerRow(buildPeerRow(&plugin.PeerInfo{
		Name: "wait1", Address: netip.MustParseAddr("192.0.2.9"), PeerAS: rpc.RemoteASOf(65009),
		State: plugin.PeerStateIdleHold, FSMState: fsmstate.Idle,
		StateReason:  plugin.PeerStateReasonAddressWait,
		ReasonDetail: "no interface has the local address 192.0.2.1; the peer starts when it is there",
	}, &ribSummary{}, family.Family{}))
	data := speakerFigures(plugin.ReactorStats{RouterID: 0xc00002fe, LocalAS: 65000})
	data[fieldPeersConfigured] = 1
	data[fieldPeers] = plugin.Slice[plugin.Map]{plugin.Map(row)}
	answer, err := json.Marshal(data)
	require.NoError(t, err)
	assert.Contains(t, renderBGPLine(t, cmdBgp+" | summary | table", string(answer)), "idle (address-wait)")
}

func peerHeading(key string) string {
	return key
}

// VALIDATES: AC-7 and AC-12: `show bgp | summary`, its shorthand and its
// `| table` show one state cell per peer in the Junos form under the heading
// state: the counts of an established peer (`-/10/8/0`, and `-/10/-/0` where
// the RIB answered no accepted count), `disabled`, `active`, `idle (<reason>)`
// and a configured peer's `idle`, with no peer-state, state-reason or
// administrative-down column and the route counts their own columns; the
// structured formats keep the fields apart; bare `show bgp`, `| status` and
// `show bgp peer` keep the separate columns; `| where state == active` selects
// the peer whose cell reads active; `| match disabled` keeps the disabled peer
// alone and `| exclude disabled` drops it.
// PREVENTS: the four separate state columns in the summary, a count shown as
// 0 that no producer answered, and a word the operator reads that `| match`
// cannot find.
// Red before: the four separate columns, and `| match disabled` answered no peer.
func TestShowBGPSummaryStateCellTextAndTable(t *testing.T) {
	// The formatter judges the line by the commands this process knows, so
	// both paths are recorded as the dispatcher records them.
	require.NoError(t, command.RegisterCommandPath(cmdBgp))
	require.NoError(t, command.RegisterCommandPath(cmdBgpPeer))
	answer := stateCellSummaryAnswer(t, true)

	text := renderBGPLine(t, cmdBgp+" | summary", answer)
	for _, out := range []string{text, renderBGPLine(t, cmdBgp+" | summary | table", answer)} {
		assert.Contains(t, lineOf(t, out, "up1"), "-/10/8/0")
		assert.Contains(t, lineOf(t, out, "up2"), "-/10/-/0", "a count the RIB did not answer reads -")
		assert.Contains(t, lineOf(t, out, "off1"), "disabled")
		active := lineOf(t, out, "act1")
		assert.Contains(t, active, " active ")
		assert.NotContains(t, active, "connecting", "the peer state is not shown")
		assert.Contains(t, lineOf(t, out, "idle1"), "idle (notification-received)")
		configured := lineOf(t, out, "cfg1")
		assert.Contains(t, configured, "idle")
		assert.NotContains(t, configured, "(", "a peer with no session has no reason")
		assert.Contains(t, out, fieldState)
		for _, gone := range []string{fieldPeerState, fieldStateReason, summaryFieldAdministrativeDown} {
			assert.NotContains(t, out, gone)
		}
		for _, kept := range []string{fieldRoutesReceived, fieldRoutesAccepted, fieldRoutesSent} {
			assert.Contains(t, out, peerHeading(kept), "the route counts stay their own columns")
		}
	}
	assert.Equal(t, text, renderBGPLine(t, cmdBgp+" summary", answer), "the shorthand renders as its pipe")

	for _, format := range []string{"json", "yaml"} {
		out := renderBGPLine(t, cmdBgp+" | summary | "+format, answer)
		assert.NotContains(t, out, "-/10/8/0", "| %s carries no cell", format)
		assert.NotContains(t, out, "disabled", "| %s carries no cell", format)
		assert.Contains(t, out, fieldPeerState)
		assert.Contains(t, out, summaryFieldAdministrativeDown)
	}

	for _, line := range []string{cmdBgp, cmdBgp + " | status"} {
		out := renderBGPLine(t, line, answer)
		assert.Contains(t, out, fieldPeerState, "%s keeps the separate columns", line)
		assert.NotContains(t, out, "-/10/8/0", "%s draws no summary cell", line)
	}
	var rowsOnly struct {
		Peers []map[string]any `json:"peers"`
	}
	require.NoError(t, json.Unmarshal([]byte(answer), &rowsOnly))
	peerRows, err := json.Marshal(rowsOnly.Peers)
	require.NoError(t, err)
	peerOut := renderBGPLine(t, cmdBgpPeer, string(peerRows))
	assert.Contains(t, peerOut, fieldPeerState, "show bgp peer keeps the separate columns")
	assert.NotContains(t, peerOut, "-/10/8/0")

	where := renderBGPLine(t, cmdBgp+" | summary | where state == active", answer)
	assert.Contains(t, where, "act1")
	assert.Contains(t, where, "active")
	assert.NotContains(t, where, "up1")

	matched := renderBGPLine(t, cmdBgp+" | summary | match disabled", answer)
	assert.Contains(t, matched, "off1")
	for _, other := range []string{"up1", "up2", "act1", "idle1", "cfg1"} {
		assert.NotContains(t, matched, other, "| match disabled keeps the disabled peer alone")
	}
	excluded := renderBGPLine(t, cmdBgp+" | summary | exclude disabled", answer)
	assert.NotContains(t, excluded, "off1")
	assert.Contains(t, excluded, "up1")
}

// VALIDATES: AC-7 through the dispatcher: `show bgp summary` and
// `show bgp | summary` answer the same text, holding the state cells.
// PREVENTS: the view-word shorthand losing the view the cell is declared on.
func TestShowBGPSummaryStateCellThroughTheDispatcher(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{peers: stateCellPeers()})
	render := func(line string) string {
		t.Helper()
		resp, err := ctx.Server.Dispatcher().Dispatch(ctx, line)
		require.NoError(t, err)
		encoded, err := json.Marshal(resp.Data)
		require.NoError(t, err)
		var out string
		require.NoError(t, json.Unmarshal(encoded, &out))
		return out
	}
	piped := render(cmdBgp + " | summary | text")
	assert.Contains(t, piped, "-/10/-/0", "no RIB is loaded, so no accepted count")
	assert.Contains(t, piped, "disabled")
	assert.NotContains(t, piped, summaryFieldAdministrativeDown)
	assert.Equal(t, piped, render(cmdBgp+" summary | text"))
}

// headingsOf answers the column headings of the table line that holds
// address, split on the box drawing or the plain-text column gap.
func headingsOf(t *testing.T, out string) []string {
	t.Helper()
	gap := regexp.MustCompile(`\s*│\s*|\s{2,}`)
	for line := range strings.SplitSeq(out, "\n") {
		if !strings.Contains(line, peerHeading(fieldAddress)) {
			continue
		}
		var headings []string
		for _, part := range gap.Split(strings.TrimSpace(line), -1) {
			if part != "" {
				headings = append(headings, part)
			}
		}
		return headings
	}
	t.Fatalf("no heading line in:\n%s", out)
	return nil
}

func assertBefore(t *testing.T, headings []string, first, second string) {
	t.Helper()
	i, j := slices.Index(headings, first), slices.Index(headings, second)
	require.NotEqual(t, -1, i, "no %q heading in %v", first, headings)
	require.NotEqual(t, -1, j, "no %q heading in %v", second, headings)
	assert.Less(t, i, j, "%q before %q in %v", first, second, headings)
}

// VALIDATES: AC-11: `show bgp | summary` renders its compact rows, which carry
// routes-received, routes-accepted and routes-sent, in bgpSummaryPeerFields
// order (the BGP version before the state, the counts received, accepted,
// sent, before the last error), and bare `show bgp` renders its peer rows in
// the overview order (the state before the BGP version).
// PREVENTS: the summary drawn in the overview order, which ties it on hits.
// Red before: the summary lost the tie to the overview order, declared first.
func TestShowBGPSummaryColumnOrderUsesSummaryOrder(t *testing.T) {
	require.NoError(t, command.RegisterCommandPath(cmdBgp))
	summary := headingsOf(t, renderBGPLine(t, cmdBgp+" | summary", stateCellSummaryAnswer(t, true)))
	assertBefore(t, summary, peerHeading(summaryFieldBGPVersion), peerHeading(fieldState))
	assertBefore(t, summary, peerHeading(fieldRoutesReceived), peerHeading(fieldRoutesAccepted))
	assertBefore(t, summary, peerHeading(fieldRoutesAccepted), peerHeading(fieldRoutesSent))

	overview := headingsOf(t, renderBGPLine(t, cmdBgp, stateCellSummaryAnswer(t, false)))
	assertBefore(t, overview, peerHeading(fieldState), peerHeading(summaryFieldBGPVersion))
}

// statusHeadings renders `show bgp | status | table` over entries and answers
// its peer-table headings and the headings the overview order gives the keys
// the rows carry, in that order.
func statusHeadings(t *testing.T, entries []*sessionFactEntry) (got, want []string) {
	t.Helper()
	resp := buildBgpStatusResponse(plugin.ReactorStats{RouterID: 0xc00002fe, LocalAS: 65000}, entries)
	encoded, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	var decoded struct {
		Peers []map[string]any `json:"peers"`
	}
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	carried := make(map[string]bool)
	for _, row := range decoded.Peers {
		for key := range row {
			carried[key] = true
		}
	}
	for _, key := range bgpOverviewPeerRowColumns {
		if carried[key] {
			want = append(want, peerHeading(key))
			delete(carried, key)
		}
	}
	require.Empty(t, carried, "every key a health row carries is in the overview order")
	return headingsOf(t, renderBGPLine(t, cmdBgp+" | status | table", string(encoded))), want
}

// VALIDATES: AC-11 (c): `show bgp | status | table` renders its health rows in
// the overview order's columns whether no row carries reason-detail or
// next-retry, one row carries reason-detail, or a configured static peer with
// no session (carrying group and local-as) is among the rows.
// PREVENTS: a layout that flips with the data under the tighter-fit rule.
// No red before: the layout is unchanged; the three cases split if another
// order won one of them.
func TestShowBGPStatusColumnOrderStable(t *testing.T) {
	require.NoError(t, command.RegisterCommandPath(cmdBgp))
	peers := stateCellPeers()
	plain := []*sessionFactEntry{{live: true, peer: &peers[0]}, {live: true, peer: &peers[3]}}
	got, want := statusHeadings(t, plain)
	assert.Equal(t, want, got, "no reason-detail")

	detailed := peers[4]
	detailed.ReasonDetail = "hold timer expired"
	got, want = statusHeadings(t, []*sessionFactEntry{{live: true, peer: &peers[0]}, {live: true, peer: &detailed}})
	assert.Equal(t, want, got, "one row carries reason-detail")
	assert.Contains(t, got, fieldReasonDetail)

	configured := &plugin.AppliedPeerInfo{
		Name: "cfg1", GroupName: "edge", Address: netip.MustParseAddr("192.0.2.6"), LocalAS: 65000, PeerAS: 65006,
	}
	got, want = statusHeadings(t, append(plain, &sessionFactEntry{live: false, applied: configured}))
	assert.Equal(t, want, got, "a configured peer with no session")
	assert.Contains(t, got, peerHeading(fieldGroup))
	assert.Contains(t, got, peerHeading(fieldLocalAS))
}
