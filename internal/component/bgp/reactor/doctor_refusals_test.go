package reactor

import (
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func refusalFinding(peer *Peer, code string) (diagnostic.Diagnostic, bool) {
	snapshot := doctorSnapshot{peers: []peerDoctorSnapshot{peer.doctorSnapshot()}}
	return findingNaming(bgpRuntimeFindings(&snapshot), code, peer.addrString)
}

// VALIDATES: AC-38. A real exported update whose MED handler failed reaches
// no destination and the destination records the reason for that suppression.
// PREVENTS: a reactor-wide warning concealing which peer did not get a route.
func TestBGPRuntimeForwardSuppressed(t *testing.T) {
	peer := forwardWithPanickingMED(t)
	row, found := refusalFinding(peer, "doctor-bgp-forward-suppressed")
	require.True(t, found)
	assert.Contains(t, row.Message, modifyLabelHandlerFault)
	assert.Regexp(t, `\b1\b`, row.Message)
	assert.Equal(t, "ze show bgp peer | limit ip 10.0.0.2", row.Fix)
}

// AC-38. Both a retained receipt whose original session is gone and an
// expired receipt prevent the addressed destination from receiving the route.
func TestBGPRuntimeCachedForwardSourceRefusals(t *testing.T) {
	env := reflectionFixture(t)
	destination, ok := env.r.findPeerByAddr(netip.MustParseAddr("10.0.0.2"))
	require.True(t, ok)
	sel := selector.Addr(destination.Settings().Address)
	env.cacheUpdate(t, 1001)
	require.NoError(t, env.r.RemovePeer(env.src.Settings().Address))
	require.ErrorIs(t, env.api.ForwardUpdate(sel, 1001, "", plugin.OperatorSender()), errForwardNoSource)
	require.ErrorIs(t, env.api.ForwardUpdate(sel, 2121, "", plugin.OperatorSender()), ErrUpdateExpired)
	row, found := refusalFinding(destination, codeDoctorBGPForwardSuppressed)
	require.True(t, found)
	assert.Contains(t, row.Message, "source unavailable: 1.")
	assert.Contains(t, row.Message, "cached UPDATE expired: 1.")
	assert.Empty(t, env.items())
}

// VALIDATES: AC-45. An explicit AS_PATH from an unregistered source context
// cannot safely be prepended for the external destination. Its live row names
// the skipped edit, even when the request is otherwise accepted.
// PREVENTS: inferring that the AS_PATH was rewritten from a successful send.
func TestBGPRuntimeASPathEditSkipped(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	input := selectedOriginBuildInput()
	input.attributeContext = 0 // the issuer retains the original ASN width, including unknown
	route, _ := f.issue(t, input, 1)
	answer, err := f.send(t, t.Context(), route)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 1)
	path, present := bodyPathAttr(t, bodies[0], 2)
	require.True(t, present)
	require.Equal(t, []uint32{65007}, aspathASNs(t, path, 4), "the speaker could not prepend its local AS")
	peer := f.peer

	row, found := refusalFinding(peer, "doctor-bgp-aspath-edit-skipped")
	require.True(t, found)
	assert.Contains(t, strings.ToLower(row.Message), "prepend")
	assert.Regexp(t, `\b1\b`, row.Message)
	assert.Equal(t, "ze show bgp peer | limit ip 192.0.2.80", row.Fix)
}

// VALIDATES: AC-6. Two independent classes each retain their own latest
// refusal time and count after interleaved requests for the same neighbor.
// PREVENTS: recording only the most recent class, or using doctor query time.
func TestPeerRefusalRecordCountsByClass(t *testing.T) {
	resetSendPermissionReports(t)
	allowed, _ := newAttachedPeer(t, "192.0.2.71", sendUpdateOnly("injector"))
	blocked, _ := newAttachedPeer(t, "192.0.2.72")
	adapter := newSendPermissionReactor(t, allowed, blocked)
	clock := newTestClock()
	adapter.r.clock = clock
	blocked.SetClock(clock)
	for range 5 {
		err := adapter.AnnounceNLRIBatch(t.Context(), selector.All(), testBatchOnePrefix(t), plugin.OperatorSender())
		require.ErrorIs(t, err, ErrNextHopUnset)
	}
	nextHopAt := clock.Now().UTC().Format(time.RFC3339)
	clock.Add(time.Minute)
	for range 3 {
		require.NoError(t, adapter.AnnounceEOR(selector.All(), uint16(family.AFIIPv4), uint8(family.SAFIUnicast), plugin.SenderOf(keytest.Default("injector"))))
	}
	refusedAt := clock.Now().UTC().Format(time.RFC3339)
	clock.Add(2 * time.Hour)
	route, found := refusalFinding(blocked, codeDoctorBGPRouteNotSent)
	require.True(t, found, "the originating request reached the missing next-hop check")
	assert.Regexp(t, `\b5\b`, route.Message)
	assert.Contains(t, route.Message, nextHopAt)
	permission, found := refusalFinding(blocked, "doctor-bgp-send-refused")
	require.True(t, found, "the independent UPDATE permission was refused")
	assert.Regexp(t, `\b3\b`, permission.Message)
	assert.Contains(t, permission.Message, refusedAt)
}

// VALIDATES: AC-47. The old import policy resumed after a missing completion
// receipt. Even after the late receipt consumed its transaction error, doctor
// still tells the operator which configuration was affected and how to reconcile.
// PREVENTS: a consumed transaction error making the active config look healthy.
func TestBGPRuntimeConfigNotInEffect(t *testing.T) {
	fx := expireAbortedImportHold(t)
	r, peer := fx.r, fx.peer
	snapshot := r.doctorSnapshot()
	row, found := findingNaming(bgpRuntimeFindings(&snapshot), "doctor-bgp-config-not-in-effect", peer.addrString)
	require.True(t, found)
	assert.Equal(t, diagnostic.SeverityError, row.Severity)
	assert.Contains(t, strings.ToLower(row.Message), "import")
	assert.Contains(t, row.Fix, "show config diff")
	assert.Contains(t, row.Fix, "commit")
	written := fx.f.write(message.PackTo(message.NewKeepalive(), nil))
	require.NoError(t, fx.f.s.ReadAndProcess())
	require.NoError(t, <-written)
	retry := &rfc8212TxJournal{Journal: sdk.NewJournal(), txID: "retry-import", deadline: fx.f.clock.Now().Add(30 * time.Second)}
	require.NoError(t, fx.swap(retry))
	require.NoError(t, r.CompleteSourcePolicyTx(t.Context(), retry.txID, true))
	fx.settled(t, false)
	_, found = refusalFinding(peer, codeDoctorBGPConfigNotInEffect)
	assert.False(t, found, "receipt for a successful import transaction cleared this peer's expiry")
}

// VALIDATES: AC-39. A stopped writer leaves an exact depth in the destination
// worker's overflow queue. A different peer shares the pool and stays healthy.
// PREVENTS: presenting a pool-wide backlog as a problem on every neighbor.
func TestBGPRuntimePeerCongested(t *testing.T) {
	const code = "doctor-bgp-peer-congested"
	peer, _ := newAttachedPeer(t, "192.0.2.41")
	clean, _ := newAttachedPeer(t, "192.0.2.42")
	r := newSendPermissionReactor(t, peer, clean).r
	r.recentUpdates = newRecentUpdateCache(100)
	started := make(chan struct{})
	release := make(chan struct{})
	var first sync.Once
	r.fwdPool = newFwdPool(func(_ fwdKey, _ []fwdItem) {
		first.Do(func() { close(started) })
		<-release
	}, fwdPoolConfig{chanSize: 1, idleTimeout: time.Minute})
	t.Cleanup(func() {
		close(release)
		r.fwdPool.Stop()
	})
	key := fwdKey{peerAddr: peer.settings.PeerKey()}
	r.fwdPool.Dispatch(key, &fwdItem{})
	<-started
	r.fwdPool.Dispatch(key, &fwdItem{})
	require.False(t, r.fwdPool.TryDispatch(key, &fwdItem{}))
	for range 7 {
		require.True(t, r.fwdPool.dispatchOverflow(key, &fwdItem{}))
	}
	require.Equal(t, 7, r.fwdPool.overflowDepths()[peer.addrString])

	snapshot := r.doctorSnapshot()
	rows := bgpRuntimeFindings(&snapshot)
	row, found := findingNaming(rows, code, peer.addrString)
	require.True(t, found, "the destination has seven queued items")
	assert.Regexp(t, `\b7\b`, row.Message)
	assert.Equal(t, "ze show bgp peer | limit ip 192.0.2.41", row.Fix)
	_, found = findingNaming(rows, code, clean.addrString)
	assert.False(t, found)
}

// VALIDATES: AC-42. An RFC 9774 set segment takes the mandated RFC 7606
// action. Three such UPDATEs in one session yield three counts and one
// incident. The next connection gets its own incident immediately.
// PREVENTS: throttling counts along with alerts, or silencing a replacement
// session behind the preceding session's rate limiter.
func TestBGPRuntimeMalformedFromPeer(t *testing.T) {
	const wantFix = "ze show bgp peer | limit ip 192.0.2.29"
	resetSendPermissionReports(t)
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.29"), 65001, 65002, 0x01020301)
	peer := NewPeer(settings)
	path := append(rfc9774Segment(rfc9774SegSequence, 2, 65002), rfc9774Segment(rfc9774SegSet, 2, 65010, 65011)...)
	body := makeUpdateBody(nil, rfc9774Attrs(path), []byte{24, 203, 0, 113})
	for sessionNo := range 2 {
		session := peer.newSession()
		peer.session = session
		for range 3 {
			_, action, err := session.enforceRFC7606(testWireUpdate(body))
			require.NoError(t, err)
			require.Equal(t, message.RFC7606ActionTreatAsWithdraw, action)
		}
		row, found := refusalFinding(peer, codeDoctorBGPMalformedFromPeer)
		require.True(t, found)
		assert.Contains(t, row.Message, message.RFC7606ActionTreatAsWithdraw.String()+": "+strconv.Itoa(3*(sessionNo+1))+".")
		assert.Equal(t, wantFix, row.Fix)
		var matched int
		for _, issue := range report.Errors(0) {
			if issue.Code == codeDoctorBGPMalformedFromPeer && strings.Contains(issue.Subject+" "+issue.Message, peer.addrString) {
				assert.Contains(t, issue.Message, message.RFC7606ActionTreatAsWithdraw.String())
				assert.Equal(t, wantFix, issue.Fix)
				matched++
			}
		}
		assert.Equal(t, sessionNo+1, matched)
	}
}

// AC-42. Discarding two forbidden transition attributes from the same
// message reports one attribute-discard and still delivers the valid route.
func TestBGPRuntimeAS4CompanionDiscards(t *testing.T) {
	resetSendPermissionReports(t)
	settings := collapseSettings()
	peer := NewPeer(settings)
	session, _ := collapseRecvSession(t, settings, true)
	session.doctorPeer = peer
	collapseEstablish(t, session)
	attrs := collapseAttr(0x40, byte(attribute.AttrOrigin), []byte{0})
	attrs = append(attrs, collapseAttr(0x40, byte(attribute.AttrASPath), collapseASPathValue(4, collapseSourceAS, collapseRealAS))...)
	attrs = append(attrs, collapseAttr(0x40, byte(attribute.AttrNextHop), []byte{1, 1, 1, 1})...)
	attrs = append(attrs, collapseAttr(0xC0, byte(attribute.AttrAggregator), collapseAggregatorValue(4, collapseSourceAS))...)
	collapseReceive(t, session, makeUpdateBody(nil, attrs, fwdTestNLRI))
	_, found := refusalFinding(peer, codeDoctorBGPMalformedFromPeer)
	require.False(t, found)
	attrs = append(attrs, collapseAttr(0xC0, byte(attribute.AttrAS4Path), collapseASPathValue(4, 65200, 65201))...)
	attrs = append(attrs, collapseAttr(0xC0, byte(attribute.AttrAS4Aggregator), collapseAggregatorValue(4, collapseRealAS))...)
	got := collapseReceive(t, session, makeUpdateBody(nil, attrs, fwdTestNLRI))
	_, hasAS4Path := collapseAttrValue(t, got, attribute.AttrAS4Path)
	_, hasAS4Aggregator := collapseAttrValue(t, got, attribute.AttrAS4Aggregator)
	require.False(t, hasAS4Path)
	require.False(t, hasAS4Aggregator)
	row, found := refusalFinding(peer, codeDoctorBGPMalformedFromPeer)
	require.True(t, found)
	assert.Contains(t, row.Message, "attribute-discard: 1.")
}

// VALIDATES: AC-31. A live member whose transport cannot answer takes its
// configured on-error verdict and records the failure in both cases.
// PREVENTS: reporting only a dropped route and hiding a filter that failed open.
func TestBGPRuntimeFilterFailing(t *testing.T) {
	for _, onError := range []rpc.OnErrorPolicy{rpc.OnErrorAccept, rpc.OnErrorReject} {
		t.Run(onError.String(), func(t *testing.T) {
			r := New(&Config{})
			transport := &unavailableTransport{reads: []string{rpc.FilterFieldRaw}, onError: onError}
			r.filterTransportSeam = transport
			settings := NewPeerSettings(netip.MustParseAddr("192.0.2.19"), 65000, 65001, 0x01020304)
			settings.ImportPolicy = mixedPolicy(t, "", policychain.Member{Name: "f", Plugin: "probe"})
			peer := NewPeer(settings)
			peer.reactor = r
			r.peers[settings.PeerKey()] = peer
			body := libraryTestBody(100)
			for range 7 {
				result := r.runIngressPolicyChain(peer, settings.Address, nil, testWireUpdate(body), body)
				require.Equal(t, onError == rpc.OnErrorAccept, result.accept)
			}
			require.Equal(t, 7, transport.calls)
			row, found := refusalFinding(peer, codeDoctorBGPFilterFailing)
			require.True(t, found, "the named import filter failed on live routes")
			assert.Equal(t, diagnostic.SeverityError, row.Severity)
			assert.Contains(t, row.Message, "probe:f")
			assert.Contains(t, row.Message, directionImport)
			assert.Contains(t, row.Message, onError.String())
			assert.Regexp(t, `\b7\b`, row.Message)
			assert.Contains(t, row.Fix, "show policy test")
		})
	}
}

// VALIDATES: AC-32. An active but uncompiled import chain denies traffic.
// Clearing that active policy removes this live finding on the next read.
// PREVENTS: requiring another route to arrive before doctor reports the
// fail-closed condition, or leaving a stale error after the policy is removed.
func TestBGPRuntimeFilterNotCompiled(t *testing.T) {
	const code = "doctor-bgp-filter-not-compiled"
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.23"), 65000, 65001, 0x01020304)
	settings.Name = "west"
	policy, err := filterapi.NewPolicy(frefs("probe:sanitize"), routepolicy.FinalAccept)
	require.NoError(t, err)
	settings.ImportPolicy = policy
	peer := NewPeer(settings)
	row, found := refusalFinding(peer, code)
	require.True(t, found, "the configured chain cannot run on the next received route")
	assert.Equal(t, diagnostic.SeverityError, row.Severity)
	assert.Contains(t, row.Message, directionImport)
	assert.Contains(t, row.Message, "sanitize")
	assert.Regexp(t, `^(delete |set policy )`, row.Fix)
	assert.Contains(t, row.Fix, "sanitize")

	settings.ImportPolicy, err = filterapi.NewPolicy(nil, routepolicy.FinalReject)
	require.NoError(t, err)
	_, found = refusalFinding(peer, code)
	assert.False(t, found, "the active policy no longer contains that attachment")
}

// VALIDATES: AC-6, AC-36. Repeated originated-route failures count even when
// the warning limiter suppresses repeats. Both static serialization paths
// refuse exactly one route each time.
// PREVENTS: the report-ring warning masking the missing per-peer route count.
func TestBGPRuntimeRouteNotSent(t *testing.T) {
	resetSendPermissionReports(t)
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	negotiateForwardTestFamilies(peer, family.IPv4Unicast)
	_, found := refusalFinding(peer, codeDoctorBGPRouteNotSent)
	require.False(t, found)
	routes := []StaticRoute{{Prefix: netip.MustParsePrefix("203.0.113.0/24")}}
	for i := range 17 {
		sent := peer.sendStaticRoutes(peer.currentSession(), routes, i%2 == 0, 4096)
		require.Empty(t, sent)
	}
	require.Empty(t, conn.written())

	row, found := refusalFinding(peer, codeDoctorBGPRouteNotSent)
	require.True(t, found, "doctor must report the routes that never went on the wire")
	assert.Regexp(t, `\b17\b`, row.Message)
	assert.Contains(t, strings.ReplaceAll(strings.ToLower(row.Message), "-", " "), "next hop")
	assert.Regexp(t, `(?i)next[ -]hop|route`, row.Fix)
}

// VALIDATES: AC-44. The guarded write with an AS_SET takes a withdrawal for
// each announced prefix. The runtime row names the peer and directs inspection
// to peer detail without proposing the inbound-only session as-set accept knob.
// PREVENTS: counting the single UPDATE instead of its two routes, charging
// the withdrawals to another neighbor, or recommending an inbound security
// weakening that cannot stop outbound RFC 9774 Section 3 withdrawals.
func TestBGPRuntimeASSetWithdrawn(t *testing.T) {
	const code = "doctor-bgp-as-set-withdrawn"
	peer, _ := newAnnouncePeer(t, "192.0.2.9")
	peer.settings.Name = "upstream"
	// newAnnouncePeer installs a standalone test session; bind it as the peer factory does.
	peer.session.doctorPeer = peer
	clean, _ := newAnnouncePeer(t, "192.0.2.10")
	path := append(rfc9774Segment(rfc9774SegSequence, 2, 65000), rfc9774Segment(rfc9774SegSet, 2, 65010, 65011)...)
	prefixes := []byte{24, 203, 0, 113, 24, 198, 51, 100}
	require.NoError(t, peer.session.sendRawUpdateBody(makeUpdateBody(nil, rfc9774Attrs(path), prefixes)))

	row, found := refusalFinding(peer, code)
	require.True(t, found, "the AS_SET write guard withheld both routes for this peer")
	assert.Regexp(t, `(^|[^.\d])2([^\d.]|$)`, row.Message)
	assert.Equal(t, "ze show bgp peer | limit ip 192.0.2.9", row.Fix)
	_, found = refusalFinding(clean, code)
	assert.False(t, found)
}

// VALIDATES: AC-33. The compiled graph serves one neighbor and refuses the
// same UPDATE from injector to the other. Its per-peer repair lifts the
// receive block's explicit none and grants just this message to injector.
// PREVENTS: proposing an endpoint edit when the receiving peer blocked the
// UPDATE, or putting either refusal on the neighbor that received the EOR.
func TestBGPRuntimeSendRefused(t *testing.T) {
	const code = "doctor-bgp-send-refused"
	resetSendPermissionReports(t)
	allowed, allowedConn := newAttachedPeer(t, "192.0.2.8", sendUpdateOnly("injector"))
	blocked, blockedConn := newAttachedPeer(t, "192.0.2.9")
	blocked.settings.Name = "blocked"
	adapter := newSendPermissionReactor(t, allowed, blocked)
	for range 3 {
		require.NoError(t, adapter.AnnounceEOR(selector.All(), uint16(family.AFIIPv4), uint8(family.SAFIUnicast), plugin.SenderOf(keytest.Default("injector"))))
	}
	settleForwardPool(t, adapter)
	require.NotEmpty(t, allowedConn.written())
	require.Empty(t, blockedConn.written())

	row, found := refusalFinding(blocked, code)
	require.True(t, found, "the compiled bus graph refused the injector")
	assert.Contains(t, row.Message, "injector")
	assert.Regexp(t, `\b3\b`, row.Message)
	assert.Contains(t, row.Fix, "delete bgp peer blocked bus receive allow none")
	assert.Contains(t, row.Fix, "set bgp peer blocked bus receive allow bgp:update")
	assert.Contains(t, row.Fix, "set bgp peer blocked bus receive message bgp:update from /bus/endpoint/injector")
	_, found = refusalFinding(allowed, code)
	assert.False(t, found)
}

// VALIDATES: concurrent failures of different kinds retain their exact reason
// count and a coherent last reason, subject and timestamp in every snapshot.
func TestConcurrentPeerRefusalRecord(t *testing.T) {
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.28"), 65000, 65001, 1))
	clock := newTestClock()
	peer.SetClock(clock)
	const writers, updates = 8, 300
	start := make(chan struct{})
	var wg sync.WaitGroup
	for n := range writers {
		reason := routeNextHopFailed
		if n%2 == 1 {
			reason = routeSizeExceeded
		}
		wg.Go(func() {
			<-start
			for range updates {
				peer.recordRefusal(reason, 1, refusalDetail{subject: refusalReasons[reason].name})
			}
		})
	}
	close(start)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	check := func() refusalSnapshot {
		peer.refusals.mu.Lock()
		defer peer.refusals.mu.Unlock()
		if peer.refusals.data == nil {
			return refusalSnapshot{}
		}
		snapshot := *peer.refusals.data
		last := snapshot.latest[refusedOrigin]
		assert.Equal(t, snapshot.counts[routeNextHopFailed]+snapshot.counts[routeSizeExceeded], last.total)
		assert.Equal(t, refusalReasons[last.reason].name, last.detail.subject)
		assert.Equal(t, clock.Now(), last.at)
		return snapshot
	}
	for {
		select {
		case <-done:
			snapshot := check()
			assert.EqualValues(t, writers*updates/2, snapshot.counts[routeNextHopFailed])
			assert.EqualValues(t, writers*updates/2, snapshot.counts[routeSizeExceeded])
			return
		default:
			check()
		}
	}
}

type doctorUndefinedTemplate struct{ closed filterapi.LibraryChain }

func (c doctorUndefinedTemplate) CompileResolved(p filterapi.Policy, _ filterapi.PeerFilterInfo) (filterapi.Policy, error) {
	return p.WithFailedMember(p.Filters()[0].Name).WithLibrary(c.closed), errNoTreeReload
}

// VALIDATES: the resolved member is named, while the command removes the
// source group's variable reference. A successful group reload clears the row.
func TestBGPRuntimeDynamicFilterCompilationRecovery(t *testing.T) {
	addr := netip.MustParseAddr("185.1.69.42")
	r, peer := newDynamicReloadReactor(t, templatedGroup(t, "policy:in-$remote_as", false), addr, nil)
	establishDynamicPeer(t, r, peer)
	require.Equal(t, compiledMarker{first: "policy:in-65010"}, peer.ImportPolicy().Library())
	group := templatedGroup(t, "policy:in-$remote_as", false)
	closed, err := policychain.Compile(libraryTestMixed, nil, nil, routepolicy.FinalReject, policychain.Bases{})
	require.NoError(t, err)
	group.Settings.ExportPolicy = mustPolicy(t, frefs("ALLOW-$remote_as"), routepolicy.FinalAccept).WithTemplated(doctorUndefinedTemplate{closed})
	reloadDynamicGroups(t, r, group)
	row, found := refusalFinding(peer, codeDoctorBGPFilterNotCompiled)
	require.True(t, found)
	assert.Contains(t, row.Message, "ALLOW-65010")
	assert.Equal(t, "delete bgp group "+group.GroupName+" filter export filters ALLOW-$remote_as", row.Fix)

	healthy := templatedGroup(t, "policy:in-$remote_as", false)
	healthy.Settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalReject).WithLibrary(closed)
	reloadDynamicGroups(t, r, healthy)
	_, found = refusalFinding(peer, codeDoctorBGPFilterNotCompiled)
	assert.False(t, found, "an intentional final reject is a compiled policy")
}

// VALIDATES: the full config reload and a declaration-triggered rebuild keep
// separate failures; a successful retry clears only its affected operation.
func TestBGPRuntimeRebuildAndReloadRecovery(t *testing.T) {
	r := New(&Config{})
	api := &reactorAPIAdapter{r: r}
	require.Error(t, api.ApplyConfigDiff(nil))
	require.Error(t, r.RebuildRunningPeers())
	find := func(subject string) bool {
		snapshot := r.doctorSnapshot()
		_, found := findingNaming(bgpRuntimeFindings(&snapshot), codeDoctorBGPConfigNotInEffect, subject)
		return found
	}
	require.True(t, find("reload"))
	require.True(t, find("filter insertions"))
	r.SetTreeReloadFunc(testTreeReload(t))
	require.NoError(t, r.RebuildRunningPeers())
	require.False(t, find("filter insertions"))
	require.True(t, find("reload"))
	require.NoError(t, api.ApplyConfigDiff(nil))
	require.False(t, find("reload"))
}

// VALIDATES: a process-side block is repaired where it was written. Adding
// UPDATE to its allow list preserves its existing permission and the peer.
func TestBGPRuntimeSendRefusedEndpointGrant(t *testing.T) {
	peer, conn := newAttachedPeer(t, "192.0.2.26", sendUpdateOnly("injector"))
	a := newSendPermissionReactor(t, peer)
	endpoint := testBusEndpointAll("injector")
	endpoint.BusSideSource = "bus > endpoint injector"
	endpoint.BusSideBlock.Send = plugin.BusDirectionBlock{AllowPresent: true, Allow: []string{"bgp:refresh"}}
	publishTestBusGraph(t, a.r, endpoint)
	err := a.AnnounceEOR(selector.All(), uint16(family.AFIIPv4), uint8(family.SAFIUnicast), plugin.SenderOf(keytest.Default("injector")))
	require.Error(t, err)
	settleForwardPool(t, a)
	require.Empty(t, conn.written())
	row, found := refusalFinding(peer, codeDoctorBGPSendRefused)
	require.True(t, found)
	require.Equal(t, "set bus endpoint injector send allow bgp:update", row.Fix)
	endpoint.BusSideBlock.Send.Allow = append(endpoint.BusSideBlock.Send.Allow, "bgp:update")
	graph := publishTestBusGraph(t, a.r, endpoint)
	require.True(t, graph.Compiled().Filter(endpoint.Path).SendRules["bgp:refresh"].Allowed)
	require.NoError(t, a.AnnounceEOR(selector.All(), uint16(family.AFIIPv4), uint8(family.SAFIUnicast), plugin.SenderOf(keytest.Default("injector"))))
	settleForwardPool(t, a)
	require.NotEmpty(t, conn.written())
}

// AC-33. A block-wide 'to none' stays in force for other messages. A
// message's own 'to none' must be removed before adding the destination.
func TestBGPRuntimeSendRefusedTargetNone(t *testing.T) {
	for _, messageNone := range []bool{false, true} {
		t.Run(strconv.FormatBool(messageNone), func(t *testing.T) {
			peer, conn := newAttachedPeer(t, "192.0.2.26", sendUpdateOnly("injector"))
			a := newSendPermissionReactor(t, peer)
			endpoint := testBusEndpointAll("injector")
			endpoint.BusSideSource = "bus > endpoint injector"
			send := &endpoint.BusSideBlock.Send
			send.TargetsPresent, send.TargetsNone = true, true
			send.Messages = map[string]*plugin.BusMessageRule{}
			if messageNone {
				send.Messages[bgpUpdateBusMessage] = &plugin.BusMessageRule{TargetsPresent: true, TargetsNone: true}
			}
			graph := publishTestBusGraph(t, a.r, endpoint)
			peerPath := graph.ParticipantPathForAddr(peer.addrString)
			require.Error(t, a.AnnounceEOR(selector.All(), uint16(family.AFIIPv4), uint8(family.SAFIUnicast), plugin.SenderOf(keytest.Default("injector"))))
			settleForwardPool(t, a)
			require.Empty(t, conn.written())
			row, found := refusalFinding(peer, codeDoctorBGPSendRefused)
			require.True(t, found)
			const path = "bus endpoint injector send message bgp:update to"
			want := "set " + path + " " + peerPath
			if messageNone {
				want = "delete " + path + " none\n" + want
			}
			require.Equal(t, want, row.Fix)
			send.Messages[bgpUpdateBusMessage] = &plugin.BusMessageRule{TargetsPresent: true, Targets: []string{peerPath}}
			graph = publishTestBusGraph(t, a.r, endpoint)
			require.True(t, graph.Compiled().Filter(endpoint.Path).SendRules["bgp:refresh"].ToNone)
			require.NoError(t, a.AnnounceEOR(selector.All(), uint16(family.AFIIPv4), uint8(family.SAFIUnicast), plugin.SenderOf(keytest.Default("injector"))))
			settleForwardPool(t, a)
			require.NotEmpty(t, conn.written())
		})
	}
}

// VALIDATES: AC-31. An engine step that panics rejects its two-route UPDATE
// and records the affected peer, step and outcome without exposing panic text.
func TestBGPRuntimeIngressPanicRefusesRoutes(t *testing.T) {
	r := New(&Config{RecentUpdateMax: 32})
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.5"), 65000, 65001, 0x01010101))
	r.peers[peer.settings.PeerKey()] = peer
	r.setMessageReceiver(&testDeliveryReceiver{consumerCount: 1})
	r.orderedIngressSteps = []orderedIngressStep{{name: "engine-step", inproc: func(filterapi.PeerFilterInfo, []byte, map[string]any) (bool, []byte) {
		panic("private plugin detail")
	}}}
	body := append(policyChainAdvertisingBody(), 24, 10, 0, 1)
	wire := wireu.NewWireUpdate(body, bgpctx.APIContextID)
	wire.SetSourceID(peer.SourceID())
	r.notifyMessageReceiver(peer.settings.Address, msgtype.TypeUPDATE, body, wire, bgpctx.APIContextID, rpc.DirectionReceived, BufHandle{}, nil, "", 0)
	row, found := refusalFinding(peer, codeDoctorBGPFilterFailing)
	require.True(t, found)
	assert.Contains(t, row.Message, "filter member failed: 2")
	assert.Contains(t, row.Message, "import engine-step reject")
	assert.NotContains(t, row.Message, "private plugin detail")
}

// VALIDATES: AC-45. Both edits requested by the export policy are skipped
// on a malformed AS_PATH and the recipient retains the unmodified path.
func TestBGPRuntimePolicyASPathEdits(t *testing.T) {
	r := &Reactor{attrModHandlers: attrModHandlersWithDefaults()}
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.5"), 131072, 65002, 0x01010101))
	previous := libraryIntentEval
	t.Cleanup(func() { libraryIntentEval = previous })
	libraryIntentEval = func(_ *policyview.View, sets *policychain.Sets) error {
		if err := sets.RemovePrivateAS(policychain.RemovePrivateStrip); err != nil {
			return err
		}
		return sets.PrependASPath(1)
	}
	_, received := prependFixture([]byte{byte(attribute.ASSequence), 5, 0xfb, 0xf0}, nil)
	policy := libraryPolicy(t, libraryIntentExport, libraryTypeIntents, routepolicy.FinalAccept)
	out := r.runEgressPolicyChainASN4ForPeer(peer, policy, peer.addrString, 65002, 131072, false,
		explicitExportTestSession(true), testWireUpdate(received), false)
	require.True(t, out.accept)
	if out.wireOverride != nil {
		assert.Equal(t, attrValues(t, received)[byte(attribute.AttrASPath)], attrValues(t, out.wireOverride.Payload())[byte(attribute.AttrASPath)])
	}
	row, found := refusalFinding(peer, codeDoctorBGPASPathEditSkipped)
	require.True(t, found)
	assert.Contains(t, row.Message, "prepend: 1")
	assert.Contains(t, row.Message, "remove-private-as: 1")
}

// VALIDATES: AC-39. The real GR-aware and Cease/OutOfResources shutdowns
// retain a congestion finding when the abandoned writer's queue is empty.
func TestBGPRuntimeCongestionTeardown(t *testing.T) {
	for _, tc := range []struct {
		name string
		gr   bool
	}{{"graceful-restart", true}, {"out-of-resources", false}} {
		t.Run(tc.name, func(t *testing.T) {
			link := startMPLinkNeighbor(t)
			peer := link.peer
			teardown := congestionTeardownPeer(func(netip.AddrPort) *Peer { return peer })
			teardown(peer.settings.PeerKey(), tc.gr)
			awaitClose(t, link)
			var pool *fwdPool
			row, found := pool.forwardCongestionFinding(peer.settings.PeerKey(), peer)
			require.True(t, found)
			assert.Contains(t, row.Message, "closed because forwarding was congested")
			assert.Contains(t, row.Message, "depth: 0")
		})
	}
}

// VALIDATES: AC-6, AC-33. A single refused batch counts all three NLRIs
// even though the bus admission gate makes one destination decision.
func TestBGPRuntimeSendRefusedCountsRoutes(t *testing.T) {
	resetSendPermissionReports(t)
	blocked, conn := newAttachedPeer(t, "192.0.2.32")
	adapter := newSendPermissionReactor(t, blocked)
	batch := testBatchOnePrefix(t)
	batch.NLRIs = append(batch.NLRIs,
		nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), 0, false),
		nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("203.0.113.0/24"), 0, false))
	require.ErrorIs(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.SenderOf(keytest.Default("injector"))), errSendNotPermitted)
	require.Empty(t, conn.written())
	row, found := refusalFinding(blocked, codeDoctorBGPSendRefused)
	require.True(t, found)
	assert.Contains(t, row.Message, "bgp:update permission denied: 3")
}
