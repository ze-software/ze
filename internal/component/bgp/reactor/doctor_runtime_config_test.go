// Design: docs/architecture/doctor-and-health-checks.md -- agreement between saved and running BGP findings
package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a stale family already reported from the supplied tree appears
// once. A different stale family of that same peer still appears at runtime.
func TestBGPRuntimeOmitsSubjectTheConfigHalfReports(t *testing.T) {
	r := New(&Config{})
	ps := barrierTestPeer("127.0.0.25")
	ps.Name = "transit"
	ps.PrefixUpdated = map[string]string{"ipv4/unicast": "2001-01-01", "ipv6/unicast": "2002-01-01"}
	require.NoError(t, r.AddPeer(ps))
	var set doctorReactorSet
	set.publish(r)
	r.SetDoctorConfigFindings(func(ctx diagnostic.DoctorCheckContext) []ConfigFinding {
		require.Equal(t, "one stale family", ctx.Tree)
		saved := *ps
		saved.PrefixUpdated = map[string]string{"ipv4/unicast": "2000-01-01"}
		return PrefixStaleFindings(&saved, r.clock.Now())
	})
	all := set.diagnostics(diagnostic.DoctorCheckContext{})
	require.Len(t, all, 2)
	for _, row := range all {
		assert.Equal(t, CodeDoctorBGPPrefixStale, row.Code)
		assert.Equal(t, "update bgp peer 127.0.0.25 prefix", row.Fix)
	}
	rows := set.diagnostics(diagnostic.DoctorCheckContext{Tree: "one stale family"})
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Message, "ipv6/unicast")
}

// VALIDATES: the failed send of a configured default is visible with its
// family and cause, and the next successful send clears it.
func TestBGPRuntimeDefaultOriginateRefusal(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	// The route builder and the final writer both consume the negotiated
	// family and AS width. Populate them as a successful OPEN does.
	negotiateForwardTestFamilies(peer, family.IPv4Unicast)
	peer.settings.LocalAddress = netip.MustParseAddr("2001:db8::1")
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
	peer.sendDefaultOriginateRoutes(peer.testInitialSync(), peer.negotiated.Load())
	rows := bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{peer.doctorSnapshot()}})
	require.Len(t, rows, 1)
	assert.Equal(t, CodeDoctorBGPDefaultOriginateNotSent, rows[0].Code)
	assert.Contains(t, rows[0].Message, "10.0.0.2")
	assert.Contains(t, rows[0].Message, "ipv4/unicast")
	assert.Equal(t, "ze show bgp peer | limit ip 10.0.0.2", rows[0].Fix)
	assert.Empty(t, conn.written())

	peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
	peer.settings.DefaultOriginateFilter = map[string]string{"ipv4/unicast": "invalid"}
	peer.sendDefaultOriginateRoutes(peer.testInitialSync(), peer.negotiated.Load())
	rows = bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{peer.doctorSnapshot()}})
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Message, "filter invalid is not a <plugin>:<filter> reference")
	assert.Equal(t, "set bgp peer 10.0.0.2 session family ipv4/unicast default-originate-filter <plugin>:<filter>", rows[0].Fix)
	assert.Empty(t, conn.written())

	delete(peer.settings.DefaultOriginateFilter, "ipv4/unicast")
	peer.sendDefaultOriginateRoutes(peer.testInitialSync(), peer.negotiated.Load())
	frame := conn.written()
	require.Greater(t, len(frame), message.HeaderLen)
	body := frame[message.HeaderLen:]
	sections, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	assert.Empty(t, sections.Withdrawn(body))
	assert.Equal(t, []byte{0}, sections.NLRI(body), "the recovered peer must receive the IPv4 default")
	assert.Empty(t, bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{peer.doctorSnapshot()}}))
}

// VALIDATES: a saved malformed filter covers exactly that failure. A live
// next-hop error or another filter on the same family needs its own remedy.
func TestBGPRuntimeKeepsDifferentDefaultOriginateCause(t *testing.T) {
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	negotiateForwardTestFamilies(peer, family.IPv4Unicast)
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
	peer.settings.DefaultOriginateFilter = map[string]string{"ipv4/unicast": "bad"}
	saved := DefaultOriginateShapeFindings(peer.settings, nil)
	require.Len(t, saved, 1)
	read := func() []diagnostic.Diagnostic {
		peer.sendDefaultOriginateRoutes(peer.testInitialSync(), peer.negotiated.Load())
		return bgpRuntimeFindings(&doctorSnapshot{
			saved: map[doctorFindingKey]bool{saved[0].key(): true},
			peers: []peerDoctorSnapshot{peer.doctorSnapshot()},
		})
	}
	peer.settings.LocalAddress = netip.MustParseAddr("2001:db8::1")
	rows := read()
	require.Len(t, rows, 1)
	assert.Equal(t, "ze show bgp peer | limit ip 10.0.0.2", rows[0].Fix)
	peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
	assert.Empty(t, read())
	peer.settings.DefaultOriginateFilter["ipv4/unicast"] = "different"
	rows = read()
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Message, "filter different")
}

// VALIDATES: an unavailable filter prevents the default and needs repair.
// A working condition can withhold that same default without a doctor error.
func TestBGPRuntimeDefaultOriginateConditionalReject(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	negotiateForwardTestFamilies(peer, family.IPv4Unicast)
	peer.sendCtxID = defaultRouteTestWire(t).SourceCtxID()
	peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
	peer.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
	peer.settings.DefaultOriginateFilter = map[string]string{"ipv4/unicast": "test:guard"}
	transport := &guardTransport{action: rpc.FilterReject}
	peer.reactor = &Reactor{api: liveFilterServer(t), filterTransportSeam: transport}
	peer.sendDefaultOriginateRoutes(peer.testInitialSync(), peer.negotiated.Load())
	rows := bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{peer.doctorSnapshot()}})
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Message, "filter test:guard failed while evaluating the default route")
	assert.Empty(t, conn.written())

	transport.reads = map[string][]string{"guard": {"prefix"}}
	peer.sendDefaultOriginateRoutes(peer.testInitialSync(), peer.negotiated.Load())
	assert.Equal(t, 1, transport.calls)
	assert.Empty(t, conn.written())
	assert.Empty(t, bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{peer.doctorSnapshot()}}))
}

// VALIDATES: a configured IPv4 default was originated, then its filter became
// unavailable during replay. Only real renewals change its doctor finding.
// The concurrent IPv6 default refusal survives the IPv4 recovery.
func TestBGPRuntimeDefaultOriginateRenewal(t *testing.T) {
	peer, api := setupReplayTestPeer(t, false, family.IPv4Unicast)
	session := peer.currentSession()
	sent := captureReplaySentEvents(session)
	sender := boundOperatorSender(t, peer)
	peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
	peer.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true, "ipv6/unicast": true}
	peer.settings.DefaultOriginateFilter = map[string]string{"ipv4/unicast": "test:guard"}
	guard := &guardTransport{action: rpc.FilterAccept}
	guard.reads = map[string][]string{"guard": {"prefix"}}
	api.r.api, api.r.filterTransportSeam = liveFilterServer(t), guard
	peer.refreshForwardFacts()
	peer.sendDefaultOriginateRoutes(session, peer.negotiated.Load())
	require.Len(t, *sent, 1)
	body := (*sent)[0].body
	sections, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	require.Equal(t, []byte{0}, sections.NLRI(body))
	conn, ok := session.conn.(*recordingConn)
	require.True(t, ok, "the test session must capture outgoing UPDATE frames")
	// Renew restores a configured key after its prior advertisement was
	// withdrawn. The commit rechecks that the output slot is still empty.
	withdraw := func() {
		require.NoError(t, session.sendWithdraw(netip.MustParsePrefix("0.0.0.0/0"), false))
	}
	withdraw()
	read := func() []diagnostic.Diagnostic {
		return bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{peer.doctorSnapshot()}})
	}
	rows := read()
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Message, "ipv6/unicast")

	renew := func(tx uint64) *rpc.ReplayResult {
		batch := bgptypes.NLRIBatch{ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionRenew, TxID: tx, ConfiguredKey: true,
			Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: []byte{0},
		}}
		out, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, sender)
		require.NoError(t, err)
		require.NotNil(t, out.ReplayResult)
		return out.ReplayResult
	}
	commit := func(result *rpc.ReplayResult) error {
		batch := bgptypes.NLRIBatch{ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: result.TxID,
			Cut: result.Cut, HasCut: true, Digest: result.Digest, Candidate: result.Candidate,
		}}
		_, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, sender)
		return err
	}
	delete(guard.reads, "guard")
	require.Nil(t, peer.configuredRecipeForKey(session, family.IPv4Unicast, []byte{0}, false).update)
	require.Len(t, read(), 1, "a passive lookup changed the doctor state")
	require.Equal(t, rpc.ReplayPhaseCancelled, renew(1).Phase)
	rows = read()
	require.Len(t, rows, 2)
	_, found := findingNaming(rows, CodeDoctorBGPDefaultOriginateNotSent, "filter test:guard failed")
	assert.True(t, found, "the canceled default renewal needs a filter fix")

	guard.reads["guard"] = []string{"prefix"}
	require.NotNil(t, peer.configuredRecipeForKey(session, family.IPv4Unicast, []byte{0}, false).update)
	require.Len(t, read(), 2, "a passive lookup cleared the refusal")
	result := renew(2)
	require.Equal(t, rpc.ReplayPhasePrepared, result.Phase)
	assert.False(t, result.Denied)
	require.Len(t, read(), 2, "preparing a candidate cleared the refusal before sending it")
	before := len(conn.written())
	require.NoError(t, commit(result))
	frame := conn.written()[before:]
	require.Greater(t, len(frame), message.HeaderLen)
	body = frame[message.HeaderLen:]
	sections, err = wire.ParseUpdateSections(body)
	require.NoError(t, err)
	require.Empty(t, sections.Withdrawn(body))
	require.Equal(t, []byte{0}, sections.NLRI(body))
	rows = read()
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Message, "ipv6/unicast")

	withdraw()
	// The prior commit has settled. Acknowledge it before the next renewal.
	_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: 2},
	}, sender)
	require.NoError(t, err)
	result = renew(3)
	require.Equal(t, rpc.ReplayPhasePrepared, result.Phase)
	delete(guard.reads, "guard")
	require.Nil(t, peer.configuredRecipeForKey(session, family.IPv4Unicast, []byte{0}, false).update)
	require.Len(t, read(), 1)
	before = len(conn.written())
	require.ErrorIs(t, commit(result), errReplaySourceRevoked)
	require.Len(t, conn.written(), before, "the refused commit wrote an UPDATE")
	rows = read()
	require.Len(t, rows, 2)
	_, found = findingNaming(rows, CodeDoctorBGPDefaultOriginateNotSent, "filter test:guard failed")
	require.True(t, found, "the filter first became unavailable at commit")
}

// VALIDATES: the actual accept refusal contributes a count, the last error and
// the corresponding command even when the saved config contains no problem.
func TestBGPRuntimeDynamicGroupRefusals(t *testing.T) {
	r := New(&Config{})
	endIdleTimesAtCleanup(t, r)
	group := newTestDynamicGroup("ix", []string{"127.0.0.0/8"}, 1)
	group.Settings.Connection = ConnectionPassive
	r.SetDynamicGroups([]*DynamicGroupConfig{group})
	require.NotNil(t, r.tryCreateDynamicPeer(netip.MustParseAddr("127.0.0.4")))
	require.Nil(t, r.tryCreateDynamicPeer(netip.MustParseAddr("127.0.0.5")))
	require.Nil(t, r.tryCreateDynamicPeer(netip.MustParseAddr("127.0.0.6")))
	snapshot := r.doctorSnapshot()
	rows := bgpRuntimeFindings(&snapshot)
	require.Len(t, rows, 1)
	assert.Equal(t, CodeDoctorBGPDynamicPeerRefused, rows[0].Code)
	assert.Contains(t, rows[0].Message, "2")
	assert.Contains(t, rows[0].Message, ErrDynamicMaxPeers.Error())
	assert.Equal(t, "set bgp group ix connection remote max-peers <n>", rows[0].Fix)
}

// VALIDATES: a dynamic member's OPEN resolves its remote AS before RFC 8212
// is judged. The fix names the group that owns the member's missing policy.
func TestBGPRuntimeDynamicPolicyAbsence(t *testing.T) {
	ps := barrierTestPeer("127.0.0.7")
	ps.IsDynamic = true
	ps.GroupName = "ix"
	ps.PeerAS = 0
	peer := NewPeer(ps)
	peer.state.Store(int32(PeerStateEstablished))
	read := func() []diagnostic.Diagnostic {
		return bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{peer.doctorSnapshot()}})
	}
	assert.Empty(t, read())
	ps.PeerAS = ps.LocalAS
	assert.Empty(t, read())
	ps.PeerAS++
	rows := read()
	require.Len(t, rows, 2)
	for _, row := range rows {
		assert.Equal(t, CodeDoctorBGPRFC8212NoPolicy, row.Code)
		assert.Contains(t, row.Message, "127.0.0.7")
		assert.Contains(t, row.Fix, "set bgp group ix filter ")
	}
}
