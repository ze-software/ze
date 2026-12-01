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
	assert.Empty(t, set.diagnostics(), "an empty set answered a finding")

	r := New(&Config{})
	set.publish(r)
	set.publish(r)
	assert.Len(t, set.running, 1, "a reactor published twice is in the set twice")
	set.withdraw(r)
	assert.Empty(t, set.running, "a withdrawn reactor is still in the set")
	assert.Empty(t, set.diagnostics(), "a set emptied by withdraw answered a finding")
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
	})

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

// TestBGPRuntimePeersNotStartedBoundsNamedPeers checks that the finding names
// at most heldPeersNamedMax peers and counts the rest.
//
// VALIDATES: peersNotStartedFinding's bound on the held peers it names.
// PREVENTS: a doctor row that lists every peer of a large box.
func TestBGPRuntimePeersNotStartedBoundsNamedPeers(t *testing.T) {
	held := make([]string, 0, heldPeersNamedMax+2)
	for i := range heldPeersNamedMax + 2 {
		held = append(held, netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}).String())
	}
	snapshot := doctorSnapshot{peerStart: peerStartSnapshot{
		refused: true, peer: held[0], family: "l2vpn/evpn", fix: "delete bgp peer edge1 session family l2vpn/evpn", heldPeers: held,
	}}

	findings := bgpRuntimeFindings(&snapshot)

	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, held[heldPeersNamedMax-1]+" and 2 more.")
	assert.NotContains(t, findings[0].Message, held[heldPeersNamedMax]+",")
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
		{address: "192.0.2.2", owner: "bgp peer edge2", openValidation: openValidationSnapshot{plugins: []string{"bgp-role"}, at: at}},
	}}

	findings := bgpRuntimeFindings(&snapshot)

	require.Len(t, findings, 1, "only the peer with an unanswered validation has a finding")
	finding := findings[0]
	assert.Equal(t, bgpserver.CodeDoctorBGPOpenValidationUnavailable, finding.Code)
	assert.Equal(t, diagnostic.SeverityError, finding.Severity)
	assert.Contains(t, finding.Message, "BGP peer 192.0.2.2 was refused at OPEN: plugin bgp-role")
	assert.Contains(t, finding.Message, "2026-11-30T12:00:00Z")
	assert.Equal(t, "ze show plugin list", finding.Fix)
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

	peer.recordOpenValidation(unanswered)
	recorded := peer.doctorSnapshot().openValidation
	assert.Equal(t, []string{"bgp-role"}, recorded.plugins)
	assert.False(t, recorded.at.IsZero(), "the record carries no time")

	peer.recordOpenValidation(errors.New("local OPEN capabilities: short read"))
	assert.Equal(t, []string{"bgp-role"}, peer.doctorSnapshot().openValidation.plugins,
		"an error that names no plugin erased the record")

	peer.recordOpenValidation(&bgpserver.OpenValidationError{Reason: "role mismatch"})
	assert.Empty(t, peer.doctorSnapshot().openValidation.plugins, "a plugin's rejection did not clear the record")

	peer.recordOpenValidation(unanswered)
	peer.recordOpenValidation(nil)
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
	held := NewPeer(barrierTestPeer("127.0.0.98"))
	r.mu.Lock()
	r.peerStartRefusal = &undecodedFamilyRefusal{
		address: netip.MustParseAddr("127.0.0.98"), owner: "bgp peer edge98", family: "l2vpn/evpn",
	}
	r.logPeerHeldByRefusalLocked(held)
	r.mu.Unlock()

	logged := sink.String()
	assert.Contains(t, logged, "peer=127.0.0.98")
	assert.Contains(t, logged, "code="+codeDoctorBGPPeersNotStarted)
	assert.Contains(t, logged, `fix="delete bgp peer edge98 session family l2vpn/evpn"`)
}
