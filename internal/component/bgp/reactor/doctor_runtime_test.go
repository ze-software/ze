package reactor

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
)

// findingNaming returns the finding under code whose message names subject,
// and whether there is one. Other tests' reactors can be published while a
// test runs, so a test looks for its own subject and never counts findings.
func findingNaming(findings []diagnostic.Diagnostic, code, subject string) (diagnostic.Diagnostic, bool) {
	for i := range findings {
		if findings[i].Code == code && strings.Contains(findings[i].Message, subject) {
			return findings[i], true
		}
	}
	return diagnostic.Diagnostic{}, false
}

// TestBGPRuntimeCheckNoReactorAnswersNothing checks the guard the bgp-runtime
// check names: with no reactor published it answers no finding.
//
// VALIDATES: AC-5, doctorReactorSet.diagnostics over an empty set, and that
// withdraw empties the set again.
// PREVENTS: a finding invented for a daemon whose reactor never started, and a
// stopped reactor judged as if it still ran.
func TestBGPRuntimeCheckNoReactorAnswersNothing(t *testing.T) {
	var set doctorReactorSet
	assert.Empty(t, set.diagnostics(diagnostic.DoctorCheckContext{}), "an empty set answered a finding")

	r := New(&Config{})
	set.publish(r)
	set.publish(r)
	assert.Len(t, set.running, 1, "a reactor published twice is in the set twice")
	set.withdraw(r)
	assert.Empty(t, set.running, "a withdrawn reactor is still in the set")
	assert.Empty(t, set.diagnostics(diagnostic.DoctorCheckContext{}), "a set emptied by withdraw answered a finding")
}

// TestBGPRuntimeCheckReadsPublishedReactor checks that the registered check
// function reads the live reactor of the process it runs in.
//
// Method: a borrow-mode reactor holds a configured peer whose family has no
// decoder, so StartPeers refuses. The check function the registry holds
// (bgpRuntimeDiagnostics) MUST then answer the refusal naming that peer, with
// the delete of the family as its fix, and MUST stop answering it once the
// reactor stopped.
//
// VALIDATES: AC-5, AC-16, A-1: StartWithContext publishes the reactor,
// Reactor.doctorSnapshot carries the refusal, cleanup withdraws the reactor.
// PREVENTS: a runtime check reading an empty copy of the reactor's state.
func TestBGPRuntimeCheckReadsPublishedReactor(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0"}) // Standalone=false: borrow mode
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)
	undecodable := barrierTestPeer("127.0.0.93")
	undecodable.Name = "edge93"
	undecodable.Capabilities = []capability.Capability{&capability.Multiprotocol{AFI: 99, SAFI: 99}}
	require.NoError(t, r.AddPeer(undecodable))
	familyName := family.Family{AFI: 99, SAFI: 99}.String()

	_, before := findingNaming(bgpRuntimeDiagnostics(diagnostic.DoctorCheckContext{}), codeDoctorBGPPeersNotStarted, "127.0.0.93")
	require.False(t, before, "the check judged a reactor that was not started")

	require.NoError(t, r.StartWithContext(context.Background()))
	// Cleanups run last-in first-out: this one runs after the stop below.
	t.Cleanup(func() {
		_, after := findingNaming(bgpRuntimeDiagnostics(diagnostic.DoctorCheckContext{}), codeDoctorBGPPeersNotStarted, "127.0.0.93")
		assert.False(t, after, "the check still judges a reactor that stopped")
	})
	t.Cleanup(func() { stopAndWait(t, r) })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, srv.WaitForStartupComplete(ctx))
	require.Error(t, r.StartPeers(), "StartPeers accepted a family with no decoder")

	finding, found := findingNaming(bgpRuntimeDiagnostics(diagnostic.DoctorCheckContext{}), codeDoctorBGPPeersNotStarted, "127.0.0.93")
	require.True(t, found, "the check does not report the refused peer start of the running reactor")
	assert.Equal(t, diagnostic.SeverityError, finding.Severity)
	assert.Contains(t, finding.Message, familyName, "the finding does not name the family nothing decodes")
	assert.Equal(t, "delete bgp peer edge93 session family "+familyName, finding.Fix)

	snapshot := r.doctorSnapshot()
	require.Len(t, snapshot.listeners, 1, "the snapshot does not carry the global listener")
	assert.True(t, snapshot.listeners[0].running, "the started listener is not reported running")
	assert.Equal(t, "127.0.0.1:0", snapshot.listeners[0].endpoint)
}

// VALIDATES: a later plugin startup callback reports only peers actually held
// behind the barrier. Publishing a correction clears the previous refusal, and
// a failed callback after that leaves the running peers out of the finding.
func TestBGPRuntimePeerStartRefusalTracksBarrier(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)
	undecodable := barrierTestPeer("127.0.0.93")
	undecodable.Capabilities = []capability.Capability{&capability.Multiprotocol{AFI: 99, SAFI: 99}}
	require.NoError(t, r.AddPeer(undecodable))
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, srv.WaitForStartupComplete(ctx))

	early, err := prepareRefusedPeerStart(srv, ctx, nil, 1)
	require.NoError(t, err)
	assert.Nil(t, early, "a normal commit cannot release peers before plugin startup")
	require.Error(t, r.StartPeers())
	require.True(t, r.doctorSnapshot().peerStart.refused)
	unrelated, err := prepareRefusedPeerStart(srv, ctx, nil, 2)
	require.NoError(t, err)
	require.NotNil(t, unrelated)
	require.NoError(t, unrelated.Complete(ctx, true))
	assert.False(t, peerStarted(peerAt(t, r, "127.0.0.93")), "an unrelated commit released the undecodable peer")
	rejected, err := prepareRefusedPeerStart(srv, ctx, nil, 3)
	require.NoError(t, err)
	require.NotNil(t, rejected)
	require.NoError(t, r.RemovePeer(undecodable.Address))
	require.NoError(t, r.AddPeer(barrierTestPeer("127.0.0.95")))
	require.NoError(t, r.AddPeer(barrierTestPeer("127.0.0.94")))
	require.NoError(t, r.StartPeers(), "a plugin startup callback during apply must defer to the publication decision")
	snapshot := r.doctorSnapshot()
	rows := bgpRuntimeFindings(&snapshot)
	finding, found := findingNaming(rows, codeDoctorBGPPeersNotStarted, "127.0.0.94")
	require.True(t, found, "the corrected configuration left the replacement peer held")
	assert.Equal(t, "commit", finding.Fix)
	assert.NotContains(t, finding.Message, "127.0.0.93", "the original peer has been removed")
	require.NoError(t, rejected.Complete(ctx, false))
	assert.False(t, peerStarted(peerAt(t, r, "127.0.0.94")), "rejected config lifted the barrier")
	first, err := prepareRefusedPeerStart(srv, ctx, nil, 4)
	require.NoError(t, err)
	second, err := prepareRefusedPeerStart(srv, ctx, nil, 5)
	require.NoError(t, err)
	require.NoError(t, first.Complete(ctx, true))
	assert.False(t, peerStarted(peerAt(t, r, "127.0.0.94")), "older publication released a newer tentative apply")
	require.NoError(t, second.Complete(ctx, true))
	assert.True(t, peerStarted(peerAt(t, r, "127.0.0.94")))
	assert.True(t, peerStarted(peerAt(t, r, "127.0.0.95")))
	assert.False(t, r.doctorSnapshot().peerStart.refused, "a successful start left a stale refusal")

	require.NoError(t, r.AddPeer(undecodable))
	require.Error(t, r.StartPeers())
	assert.True(t, peerStarted(peerAt(t, r, "127.0.0.93")))
	assert.False(t, r.doctorSnapshot().peerStart.refused, "a rerun reported running peers as held")
}

// Two undecodable peer definitions hold the first startup. Publishing one
// correction starts that neighbor and leaves the other and an unchanged
// healthy neighbor held. A dynamic member also waits for the final release.
func TestAcceptedCorrectionStartsOnlyRepairedPeers(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0", UpdateDelay: UpdateDelay{MaxDelay: time.Hour}})
	clk := updateDelayClock()
	r.SetClock(clk)
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)
	bad := func(addr, name string) *PeerSettings {
		s := barrierTestPeer(addr)
		s.Name = name
		s.Capabilities = []capability.Capability{&capability.Multiprotocol{AFI: 99, SAFI: 99}}
		return s
	}
	first, second := bad("127.0.0.81", "first"), bad("127.0.0.82", "second")
	require.NoError(t, r.AddPeer(first))
	require.NoError(t, r.AddPeer(second))
	require.NoError(t, r.AddPeer(barrierTestPeer("127.0.0.83")))
	dg := newTestDynamicGroup("waiting", []string{"127.0.0.0/8"}, 3)
	dg.Settings.Connection = ConnectionPassive
	r.SetDynamicGroups([]*DynamicGroupConfig{dg})
	require.NoError(t, r.StartWithContext(t.Context()))
	t.Cleanup(func() { stopAndWait(t, r) })
	require.NoError(t, srv.WaitForStartupComplete(t.Context()))
	member := r.tryCreateDynamicPeer(netip.MustParseAddr("127.0.0.84"))
	require.NotNil(t, member)
	require.Error(t, r.StartPeers())
	start, err := prepareRefusedPeerStart(srv, t.Context(), nil, 1)
	require.NoError(t, err)
	require.NoError(t, r.RemovePeer(first.Address))
	repaired := barrierTestPeer("127.0.0.85")
	repaired.Name = first.Name
	require.NoError(t, r.AddPeer(repaired))
	require.NoError(t, start.Complete(t.Context(), true))
	running := peerAt(t, r, "127.0.0.85")
	require.True(t, peerStarted(running))
	settle := func(peer *Peer) {
		peer.negotiated.Store(&NegotiatedCapabilities{families: map[family.Family]bool{family.IPv4Unicast: true}, GracefulRestart: &capability.GracefulRestart{RestartTime: 120}})
		require.True(t, r.updateDelay.holdInitialUpdate(peer, NewSession(peer.Settings())))
		peer.updateDelayEndOfRIB(family.IPv4Unicast)
	}
	settle(running)
	clk.Add(time.Minute)
	require.True(t, updateDelayHolding(r), "one admitted neighbor cannot declare startup converged")
	require.Equal(t, 3, r.UpdateDelayStatus().ExpectedPeers, "the static neighbors include those awaiting repair")
	assert.False(t, peerStarted(member))
	snapshot := r.doctorSnapshot()
	assert.Equal(t, []string{"127.0.0.82", "127.0.0.83", "127.0.0.84"}, snapshot.peerStart.heldPeers)
	assert.Equal(t, "delete bgp peer second session family "+(family.Family{AFI: 99, SAFI: 99}).String(), snapshot.peerStart.fix)

	last, err := prepareRefusedPeerStart(srv, t.Context(), nil, 2)
	require.NoError(t, err)
	require.NoError(t, r.RemovePeer(second.Address))
	secondFixed := barrierTestPeer("127.0.0.82")
	secondFixed.Name = second.Name
	require.NoError(t, r.AddPeer(secondFixed))
	require.NoError(t, last.Complete(t.Context(), true))
	assert.Same(t, running, peerAt(t, r, "127.0.0.85"))
	assert.True(t, peerStarted(peerAt(t, r, "127.0.0.82")))
	assert.True(t, peerStarted(peerAt(t, r, "127.0.0.83")))
	assert.True(t, peerStarted(member))
	settle(peerAt(t, r, "127.0.0.82"))
	require.True(t, updateDelayHolding(r))
	settle(peerAt(t, r, "127.0.0.83"))
	require.Equal(t, updateDelayConverged.String(), updateDelayReason(r), "the repaired peer replaces its former startup identity")
	assert.False(t, r.doctorSnapshot().peerStart.refused)
}

// A held peer with changed wire settings retries while one whose description
// changed stays held. A shared address remains unambiguous after one starts.
func TestAcceptedCorrectionDistinguishesMaterialSettings(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)
	bad := barrierTestPeer("127.0.0.87")
	bad.Capabilities = []capability.Capability{&capability.Multiprotocol{AFI: 99, SAFI: 99}}
	require.NoError(t, r.AddPeer(bad))
	first := barrierTestPeer("127.0.0.86")
	first.Name = "wire"
	second := barrierTestPeer("127.0.0.86")
	second.Name, second.Port = "label", 6002
	require.NoError(t, r.AddPeer(first))
	require.NoError(t, r.AddPeer(second))
	require.NoError(t, r.StartWithContext(t.Context()))
	t.Cleanup(func() { stopAndWait(t, r) })
	require.NoError(t, srv.WaitForStartupComplete(t.Context()))
	require.Error(t, r.StartPeers())
	r.mu.RLock()
	softPeer := r.peers[second.PeerKey()]
	r.mu.RUnlock()
	commit, err := prepareRefusedPeerStart(srv, t.Context(), nil, 1)
	require.NoError(t, err)
	soft := *second
	soft.Description = "label changed"
	require.NoError(t, softPeer.applyHotSwappableSettings(&soft, hotSwappableSettings))
	require.NoError(t, r.RemovePeer(first.Address))
	hard := *first
	hard.ReceiveHoldTime += time.Second
	require.NoError(t, r.AddPeer(&hard))
	require.NoError(t, commit.Complete(t.Context(), true))
	r.mu.RLock()
	hardPeer := r.peers[hard.PeerKey()]
	r.mu.RUnlock()
	require.True(t, peerStarted(hardPeer))
	require.False(t, peerStarted(softPeer))
	require.Equal(t, []string{"127.0.0.86:6002", "127.0.0.87"}, r.doctorSnapshot().peerStart.heldPeers)
}

// The first transaction can attach BGP after preparation. The startup
// callback judges the selected config; a stale outer receipt cannot release
// a newer pending correction.
func TestRefusedPeerStartFirstAttachment(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		t.Run(map[bool]string{false: "reject-newer", true: "accept-newer"}[accepted], func(t *testing.T) {
			r := New(&Config{ListenAddr: "127.0.0.1:0"})
			firstTree := map[string]any{"bgp": map[string]any{}}
			coord := plugin.NewCoordinator(firstTree)
			srv := newBorrowedPluginServerOver(t, coord)
			r.SetPluginServer(srv)
			first, finishFirst := srv.DeferReloadAcceptance(t.Context())
			require.NoError(t, srv.ReloadConfig(first, firstTree))
			adapter := &reactorAPIAdapter{r: r}
			adapter.SetConfigTree(firstTree)
			require.NoError(t, coord.AttachReactor(adapter))
			bad := barrierTestPeer("127.0.0.88")
			bad.Capabilities = []capability.Capability{&capability.Multiprotocol{AFI: 99, SAFI: 99}}
			require.NoError(t, r.AddPeer(bad))
			require.NoError(t, r.StartWithContext(t.Context()))
			t.Cleanup(func() { stopAndWait(t, r) })
			require.NoError(t, srv.WaitForStartupComplete(t.Context()))
			require.Error(t, r.StartPeers())

			// The generation that attached the reactor now has a decodable
			// definition. The newer candidate chooses a different wire setting.
			r.SetTreeReloadFunc(func(tree map[string]any) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
				peer := barrierTestPeer("127.0.0.88")
				if tree["revision"] == "newer" {
					peer.ReceiveHoldTime += time.Second
				}
				return []*PeerSettings{peer}, Globals{}, nil, nil
			})
			secondTree := map[string]any{"bgp": map[string]any{}, "revision": "newer"}
			second, finishSecond := srv.DeferReloadAcceptance(t.Context())
			require.NoError(t, srv.ReloadConfig(second, secondTree))
			require.NoError(t, r.StartPeers(), "a callback during tentative apply must defer")
			require.NoError(t, finishFirst(true))
			require.False(t, peerStarted(peerAt(t, r, "127.0.0.88")))
			require.NoError(t, finishSecond(accepted))
			if accepted {
				require.Equal(t, secondTree, adapter.GetConfigTree())
			} else {
				require.Equal(t, firstTree, adapter.GetConfigTree())
			}
			require.True(t, peerStarted(peerAt(t, r, "127.0.0.88")), "the final published definition is decodable")
		})
	}
}

// A failed rollback leaves a rejected replacement visible after its receipt.
// Neither an older acceptance nor a deferred plugin callback may admit it.
func TestRefusedPeerStartFailedCompensation(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)
	adapter := &reactorAPIAdapter{r: r}
	initial := map[string]any{"revision": "initial"}
	prior := map[string]any{"revision": "accepted"}
	rejected := map[string]any{"revision": "rejected"}
	restoreFailure := errors.New("previous peer definitions unavailable")
	refuseRestore := false
	r.SetTreeReloadFunc(func(tree map[string]any) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
		first := barrierTestPeer("127.0.0.89")
		second := barrierTestPeer("127.0.0.90")
		second.Name = "prior"
		missing := []capability.Capability{&capability.Multiprotocol{AFI: 99, SAFI: 99}}
		switch tree["revision"] {
		case "initial":
			first.Capabilities, second.Capabilities = missing, missing
		case "accepted":
			if refuseRestore {
				return nil, Globals{}, nil, restoreFailure
			}
			first.Capabilities = missing
		case "rejected":
			second.ReceiveHoldTime += time.Second
		default:
			t.Fatalf("unexpected tree: %v", tree)
		}
		return []*PeerSettings{first, second}, Globals{}, nil, nil
	})
	adapter.SetConfigTree(initial)
	require.NoError(t, adapter.ApplyConfigDiff(initial))
	require.NoError(t, r.StartWithContext(t.Context()))
	t.Cleanup(func() { stopAndWait(t, r) })
	require.NoError(t, srv.WaitForStartupComplete(t.Context()))
	require.Error(t, r.StartPeers())
	require.NoError(t, srv.ReloadConfig(t.Context(), prior))
	require.True(t, peerStarted(peerAt(t, r, "127.0.0.90")))
	older, finishOlder := srv.DeferReloadAcceptance(t.Context())
	require.NoError(t, srv.ReloadConfig(older, prior))
	newer, finishNewer := srv.DeferReloadAcceptance(t.Context())
	require.NoError(t, srv.ReloadConfig(newer, rejected))
	require.NoError(t, finishOlder(true))
	refuseRestore = true
	require.ErrorIs(t, finishNewer(false), restoreFailure)
	require.Equal(t, rejected, adapter.GetConfigTree(), "the rejected definition is still live")
	require.NoError(t, r.StartPeers())
	require.False(t, peerStarted(peerAt(t, r, "127.0.0.90")), "the prior admission released a different, rejected replacement")
	require.False(t, peerStarted(peerAt(t, r, "127.0.0.89")), "an accepted ancestor released the rejected repair")
	refuseRestore = false
	require.NoError(t, srv.ReloadConfig(t.Context(), prior))
	require.Equal(t, prior, adapter.GetConfigTree())
	require.True(t, peerStarted(peerAt(t, r, "127.0.0.90")), "successful restoration readmits the former definition")
	require.False(t, peerStarted(peerAt(t, r, "127.0.0.89")), "the unrelated commit started the restored invalid peer")
}

// A corrected dynamic group admits its waiting member and subsequent incoming
// members while an independent static peer still lacks a decoder.
func TestAcceptedDynamicCorrectionStartsWaitingMembers(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)
	group := newTestDynamicGroup("ix", []string{"127.0.0.0/8"}, 3)
	group.Settings.Connection = ConnectionPassive
	group.Settings.Capabilities = []capability.Capability{&capability.Multiprotocol{AFI: 99, SAFI: 99}}
	empty := newTestDynamicGroup("empty", []string{"127.1.0.0/16"}, 3)
	empty.Settings.Connection = ConnectionPassive
	empty.Settings.Capabilities = group.Settings.Capabilities
	r.SetDynamicGroups([]*DynamicGroupConfig{group, empty})
	bad := barrierTestPeer("127.0.0.77")
	bad.Capabilities = group.Settings.Capabilities
	require.NoError(t, r.AddPeer(bad))
	require.NoError(t, r.StartWithContext(t.Context()))
	t.Cleanup(func() { stopAndWait(t, r) })
	require.NoError(t, srv.WaitForStartupComplete(t.Context()))
	member := r.tryCreateDynamicPeer(netip.MustParseAddr("127.0.0.78"))
	require.NotNil(t, member)
	require.Error(t, r.StartPeers())
	older, err := prepareRefusedPeerStart(srv, t.Context(), nil, 1)
	require.NoError(t, err)
	commit, err := prepareRefusedPeerStart(srv, t.Context(), nil, 2)
	require.NoError(t, err)
	repaired := newTestDynamicGroup("ix", []string{"127.0.0.0/8"}, 3)
	repaired.Settings.Connection = ConnectionPassive
	repairedEmpty := newTestDynamicGroup("empty", []string{"127.1.0.0/16"}, 3)
	repairedEmpty.Settings.Connection = ConnectionPassive
	a := reactorAPIAdapter{r: r}
	require.NoError(t, a.reconcileDynamicGroupsJournaled([]*DynamicGroupConfig{repaired, repairedEmpty}, "test", &internalJournal{}))
	require.False(t, peerStarted(member))
	require.NoError(t, commit.Complete(t.Context(), true))
	require.True(t, peerStarted(member), "a newer publication supersedes an older pending candidate")
	require.NoError(t, older.Complete(t.Context(), false))
	next := r.tryCreateDynamicPeer(netip.MustParseAddr("127.0.0.79"))
	require.NotNil(t, next)
	assert.True(t, peerStarted(next))
	first := r.tryCreateDynamicPeer(netip.MustParseAddr("127.1.0.79"))
	require.NotNil(t, first)
	require.Equal(t, "empty", first.Settings().GroupName)
	assert.True(t, peerStarted(first), "repairing a template admits even its first later member")
	assert.False(t, peerStarted(peerAt(t, r, "127.0.0.77")))
	assert.Equal(t, []string{"127.0.0.77"}, r.doctorSnapshot().peerStart.heldPeers)
}

// TestBGPRuntimeSnapshotCarriesReactorState checks what a snapshot copies from
// a reactor: each peer with its configured name and state, the neighbor watch
// state and the cache occupancy, and no refusal while none happened.
//
// VALIDATES: AC-5, Reactor.doctorSnapshot and Peer.doctorSnapshot.
// PREVENTS: a snapshot that leaves out the state a later problem class reads.
func TestBGPRuntimeSnapshotCarriesReactorState(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	second := barrierTestPeer("127.0.0.96")
	second.Name = "edge96"
	require.NoError(t, r.AddPeer(second))
	require.NoError(t, r.AddPeer(barrierTestPeer("127.0.0.95")))
	peerAt(t, r, "127.0.0.96").recordOpenValidation(&bgpserver.OpenValidationUnavailableError{
		Peer: "edge96", Plugins: []string{"bgp-role"},
	}, 17, false)

	snapshot := r.doctorSnapshot()

	assert.False(t, snapshot.peerStart.refused, "a reactor that refused nothing reports a refusal")
	require.Len(t, snapshot.peers, 2)
	assert.Equal(t, "127.0.0.95", snapshot.peers[0].address, "the peers are not sorted by address")
	assert.Equal(t, "bgp peer 127.0.0.95", snapshot.peers[0].owner)
	assert.Equal(t, peerAt(t, r, "127.0.0.95").State(), snapshot.peers[0].state)
	assert.Empty(t, snapshot.peers[0].openValidation.plugins)
	assert.Equal(t, "bgp peer edge96", snapshot.peers[1].owner)
	assert.Equal(t, []string{"bgp-role"}, snapshot.peers[1].openValidation.plugins)
	assert.Equal(t, neighborWatchNotStarted, snapshot.neighborWatch.status)
	assert.Empty(t, snapshot.listeners, "a reactor that was not started reports a listener")
	entries, softLimit := r.recentUpdates.occupancy()
	assert.Equal(t, cacheSnapshot{entries: entries, softLimit: softLimit}, snapshot.cache)

	findings := bgpRuntimeFindings(&snapshot)
	require.Len(t, findings, 1, "the snapshot's one unanswered OPEN validation is not the one finding")
	assert.Equal(t, bgpserver.CodeDoctorBGPOpenValidationUnavailable, findings[0].Code)
}

// TestBGPRuntimePeersNotStarted checks the finding of a refused peer start.
//
// VALIDATES: AC-16, AC-61: bgpRuntimeFindings answers doctor-bgp-peers-not-started
// as an error naming the refusal and every held peer, its fix the delete of
// the family; with no refusal it answers nothing.
// PREVENTS: peers held behind a refused start with no doctor row.
func TestBGPRuntimePeersNotStarted(t *testing.T) {
	refusal := &undecodedFamilyRefusal{
		address: netip.MustParseAddr("192.0.2.1"), owner: "bgp peer edge1",
		family: "l2vpn/evpn", available: []string{"ipv4/flow", "ipv6/flow"},
	}
	assert.Equal(t, "peer 192.0.2.1: family l2vpn/evpn has no decoder plugin\n  available: [ipv4/flow ipv6/flow]", refusal.Error())
	snapshot := doctorSnapshot{peerStart: peerStartSnapshot{
		refused: true, peer: "192.0.2.1", family: "l2vpn/evpn", fix: refusal.fix(),
		heldPeers: []string{"192.0.2.1", "192.0.2.2"},
	}}

	findings := bgpRuntimeFindings(&snapshot)

	require.Len(t, findings, 1)
	finding := findings[0]
	assert.Equal(t, codeDoctorBGPPeersNotStarted, finding.Code)
	assert.Equal(t, diagnostic.SeverityError, finding.Severity)
	assert.Contains(t, finding.Message, "peer 192.0.2.1 is configured with family l2vpn/evpn")
	assert.Contains(t, finding.Message, "Peers not started: 192.0.2.1, 192.0.2.2.")
	assert.Equal(t, "delete bgp peer edge1 session family l2vpn/evpn", finding.Fix)

	assert.Empty(t, bgpRuntimeFindings(&doctorSnapshot{}), "a reactor that refused nothing has a finding")
}

// TestBGPRuntimePeersNotStartedBoundsNamedPeers checks that each finding names
// at most eight held peers and the report names them all.
//
// VALIDATES: AC-16, bgpRuntimeFindings names every held peer in bounded rows
// that each carry the refusal and the repair.
// PREVENTS: omitting held peers or showing an unbounded list in one row.
func TestBGPRuntimePeersNotStartedBoundsNamedPeers(t *testing.T) {
	held := make([]string, 0, 18)
	for i := range 18 {
		held = append(held, netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}).String())
	}
	const fix = "delete bgp peer edge1 session family l2vpn/evpn"
	snapshot := doctorSnapshot{peerStart: peerStartSnapshot{
		refused: true, peer: held[0], family: "l2vpn/evpn", fix: fix, heldPeers: held,
	}}

	findings := bgpRuntimeFindings(&snapshot)

	require.Len(t, findings, 3)
	for i, peers := range [][]string{held[:8], held[8:16], held[16:]} {
		finding := findings[i]
		assert.Equal(t, codeDoctorBGPPeersNotStarted, finding.Code)
		assert.Equal(t, diagnostic.SeverityError, finding.Severity)
		assert.Equal(t, fix, finding.Fix)
		assert.Contains(t, finding.Message,
			"peer 192.0.2.1 is configured with family l2vpn/evpn, and no loaded plugin decodes that family")
		assert.True(t, strings.HasSuffix(finding.Message, "Peers not started: "+strings.Join(peers, ", ")+"."), finding.Message)
	}
}

// TestBGPRuntimeOpenValidationUnavailable checks the finding of a peer whose
// OPEN was refused because its validation plugin did not answer.
//
// VALIDATES: AC-12, AC-61: bgpRuntimeFindings answers
// doctor-bgp-open-validation-unavailable as an error naming the plugin and the
// peer, its fix the command that lists the plugins; a peer whose validation
// was answered has no finding.
// PREVENTS: a peer refused at every OPEN with only a log line to say why.
func TestBGPRuntimeOpenValidationUnavailable(t *testing.T) {
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	snapshot := doctorSnapshot{peers: []peerDoctorSnapshot{
		{address: "192.0.2.1", owner: "bgp peer edge1"},
		{address: "192.0.2.2", owner: "bgp peer edge2", openValidation: openValidationSnapshot{plugins: []string{"bgp-role"}, connectionID: 27, at: at}},
	}}

	findings := bgpRuntimeFindings(&snapshot)

	require.Len(t, findings, 1, "only the peer with an unanswered validation has a finding")
	finding := findings[0]
	assert.Equal(t, bgpserver.CodeDoctorBGPOpenValidationUnavailable, finding.Code)
	assert.Equal(t, diagnostic.SeverityError, finding.Severity)
	assert.Contains(t, finding.Message, "BGP refused the OPEN for peer 192.0.2.2 on connection 27")
	assert.Contains(t, finding.Message, "No validation answer from bgp-role")
	assert.Contains(t, finding.Message, "2026-11-30T12:00:00Z")
	assert.Equal(t, "ze show system subsystem list", finding.Fix)
	assert.NotNil(t, diagnostic.Lookup(finding.Code), "ze show diagnostic does not know the code")
}

// TestPeerRecordsOpenValidationVerdict checks which validation verdicts set
// and clear the peer's record.
//
// VALIDATES: AC-12, Peer.recordOpenValidation: an unanswered policy is
// recorded with its plugins; an accepted or a rejected OPEN clears it; an
// error that says nothing about the plugins leaves it.
// PREVENTS: a row that outlives the plugin's recovery, and a row erased by an
// error that proves nothing about the plugin.
func TestPeerRecordsOpenValidationVerdict(t *testing.T) {
	peer := NewPeer(barrierTestPeer("127.0.0.97"))
	unanswered := &bgpserver.OpenValidationUnavailableError{Peer: "127.0.0.97", Plugins: []string{"bgp-role"}}

	peer.recordOpenValidation(unanswered, 19, true)
	peer.state.Store(int32(PeerStateEstablished))
	snapshot := peer.doctorSnapshot()
	recorded := snapshot.openValidation
	finding := openValidationUnavailableFinding(&snapshot)
	assert.Contains(t, finding.Message, "provisional connection 19")
	assert.Contains(t, finding.Message, "Current peer state: established")
	assert.Equal(t, []string{"bgp-role"}, recorded.plugins)
	assert.False(t, recorded.at.IsZero(), "the record carries no time")

	peer.recordOpenValidation(errors.New("local OPEN capabilities: short read"), 20, false)
	assert.Equal(t, []string{"bgp-role"}, peer.doctorSnapshot().openValidation.plugins,
		"an error that names no plugin erased the record")

	peer.recordOpenValidation(&bgpserver.OpenValidationError{Reason: "role mismatch"}, 20, false)
	assert.Empty(t, peer.doctorSnapshot().openValidation.plugins, "a plugin's rejection did not clear the record")

	peer.recordOpenValidation(unanswered, 19, true)
	peer.recordOpenValidation(nil, 20, false)
	assert.Empty(t, peer.doctorSnapshot().openValidation.plugins, "an accepted OPEN did not clear the record")
}

// TestPeerHeldByRefusalLogNamesDoctorCode checks that the error line naming a
// peer held behind a refused start carries the doctor code and the fix.
//
// VALIDATES: logPeerHeldByRefusalLocked logs under doctor-bgp-peers-not-started
// with the delete of the family as its fix.
// PREVENTS: an Error line the doctor-coverage gate cannot resolve to a check.
func TestPeerHeldByRefusalLogNamesDoctorCode(t *testing.T) {
	var sink syncBuffer
	prev := reactorLogger
	reactorLogger = func() *slog.Logger {
		return slog.New(slog.NewTextHandler(&sink, &slog.HandlerOptions{Level: slog.LevelError}))
	}
	t.Cleanup(func() { reactorLogger = prev })

	r := New(&Config{})
	settings := barrierTestPeer("127.0.0.98")
	settings.Name = "edge98"
	settings.Capabilities = []capability.Capability{&capability.Multiprotocol{AFI: 99, SAFI: 99}}
	require.NoError(t, r.AddPeer(settings))
	held := peerAt(t, r, "127.0.0.98")
	r.mu.Lock()
	r.peerStartRefusal = r.validatePeerFamiliesByKey(r.peersOfEveryInstanceLocked())
	r.logPeerHeldByRefusalLocked(held)
	r.mu.Unlock()

	logged := sink.String()
	assert.Contains(t, logged, "peer=127.0.0.98")
	assert.Contains(t, logged, "code="+codeDoctorBGPPeersNotStarted)
	fam := family.Family{AFI: 99, SAFI: 99}
	assert.Contains(t, logged, `fix="delete bgp peer edge98 session family `+fam.String()+`"`)
	require.NoError(t, r.RemovePeer(settings.Address))
	replacement := barrierTestPeer("127.0.0.99")
	require.NoError(t, r.AddPeer(replacement))
	held = peerAt(t, r, "127.0.0.99")
	r.mu.Lock()
	r.logPeerHeldByRefusalLocked(held)
	r.mu.Unlock()
	assert.Contains(t, sink.String(), `peer=127.0.0.99 code=`+codeDoctorBGPPeersNotStarted+` fix=commit`)
}
