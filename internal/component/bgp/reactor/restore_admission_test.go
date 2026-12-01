// Design: docs/architecture/behavior/peer-lifecycle.md -- bounded receive and forwarding admission.
// Related: source_policy_reload.go -- the writer barrier after the receive frontier.

package reactor

import (
	"bufio"
	"bytes"
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: A canceled cutover can leave a busy destination's writer barrier.
// PREVENTS: Consuming the source session's keepalive budget after cancellation.
func TestRestoreAdmissionJoinsWritersWithinContext(t *testing.T) {
	session := newFlowSession()
	dst := NewPeer(session.settings)
	dst.session = session
	dst.setState(PeerStateEstablished)
	reactor := &Reactor{peers: map[netip.AddrPort]*Peer{dst.settings.PeerKey(): dst}}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	result := make(chan error, 1)
	var waiter sync.WaitGroup
	defer waiter.Wait()
	session.writeMu.Lock()
	defer session.writeMu.Unlock()
	waiter.Go(func() {
		result <- reactor.joinSourceWriters(ctx, nil)
	})

	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	select {
	case err := <-result:
		require.ErrorIs(t, err, context.Canceled)
	case <-deadline.C:
		t.Fatal("the cutover still waits for a destination writer after cancellation")
	}
}

// VALIDATES: An unresolved restore refuses UPDATEs from replacement sessions
// of an affected old peer and new members of an affected candidate group.
// PREVENTS: Reconnects or newly admitted dynamic peers bypassing the cutover,
// and unrelated peers losing permission to receive UPDATEs.
func TestRestoreImportHoldFollowsReplacementAndDynamicSessions(t *testing.T) {
	const owner = "restore-owner"
	const group = "new-group"
	oldSettings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	oldSettings.Name = "old-peer"
	policy, err := filterapi.NewPolicy([]routepolicy.Ref{{Name: owner + ":import"}}, routepolicy.FinalAccept)
	require.NoError(t, err)
	oldSettings.ImportPolicy = policy
	old := NewPeer(oldSettings)
	groupSettings := &PeerSettings{ImportPolicy: policy}
	otherSettings := NewPeerSettings(netip.MustParseAddr("192.0.2.3"), 65001, 65002, 0x01020301)
	otherSettings.ImportPolicy, err = filterapi.NewPolicy(
		[]routepolicy.Ref{{Name: owner + ":import", Inactive: true}}, routepolicy.FinalAccept)
	require.NoError(t, err)
	r := &Reactor{
		peers: map[netip.AddrPort]*Peer{
			oldSettings.PeerKey():   old,
			otherSettings.PeerKey(): NewPeer(otherSettings),
		},
		treeReloadFunc: func(map[string]any) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
			return nil, Globals{}, []*DynamicGroupConfig{{GroupName: group, Settings: groupSettings}}, nil
		},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	hold, err := (&reactorAPIAdapter{r: r}).HoldRestoreImports(ctx, map[string]any{}, []string{owner})
	require.NoError(t, err)
	defer hold.Release()

	replacementSettings := *oldSettings
	replacementSettings.ImportPolicy = filterapi.Policy{}
	replacement := restoreAdmissionSession(t, r, &replacementSettings)
	newMemberSettings := NewPeerSettings(netip.MustParseAddr("198.51.100.4"), 65001, 65002, 0x01020301)
	newMemberSettings.IsDynamic = true
	newMemberSettings.GroupName = group
	newMember := restoreAdmissionSession(t, r, newMemberSettings)
	other := restoreAdmissionSession(t, r, otherSettings)

	require.NoError(t, replacement.dispatchFrame(restoreAdmissionFrame(message.NewKeepalive())))
	require.NoError(t, newMember.dispatchFrame(restoreAdmissionFrame(message.NewKeepalive())))
	eor := message.BuildEOR(family.IPv4Unicast)
	blocked := make(chan error, 1)
	var reader sync.WaitGroup
	t.Cleanup(reader.Wait)
	reader.Go(func() { blocked <- replacement.dispatchFrame(restoreAdmissionFrame(eor)) })
	require.Eventually(t, func() bool {
		replacement.pauseMu.Lock()
		defer replacement.pauseMu.Unlock()
		return replacement.resumeCh != nil && replacement.admissionActive == 0
	}, time.Second, time.Millisecond, "replacement UPDATE must be held before admission")
	require.NoError(t, other.dispatchFrame(restoreAdmissionFrame(eor)))

	hold.FailClosed()
	select {
	case err := <-blocked:
		require.ErrorIs(t, err, errRestoreImportUnavailable)
	case <-ctx.Done():
		t.Fatal("an UPDATE already waiting on the restore did not wake to refuse")
	}
	coalesced := bufio.NewReader(bytes.NewReader(message.PackTo(eor, nil)))
	require.ErrorIs(t, newMember.readAndProcessCoalesced(newMember.Conn(), coalesced), errRestoreImportUnavailable)
	require.NoError(t, other.dispatchFrame(restoreAdmissionFrame(eor)))

	hold.Release()
	recovered := restoreAdmissionSession(t, r, &replacementSettings)
	require.NoError(t, recovered.dispatchFrame(restoreAdmissionFrame(eor)))
}

// VALIDATES: Canceling acquisition while earlier admitted work is still
// at its receive frontier releases the captured claim and the identity gate.
// PREVENTS: An abandoned cutover leaving the affected session paused.
func TestRestoreImportHoldCancellationReleasesIncumbent(t *testing.T) {
	r, session, owner := restoreAdmissionIncumbent(t)
	peer := session.doctorPeer
	publication := peer.acceptedReceive(1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	type acquisition struct {
		hold pluginserver.RestoreImportHold
		err  error
	}
	result := make(chan acquisition, 1)
	var coordinator sync.WaitGroup
	t.Cleanup(coordinator.Wait)
	coordinator.Go(func() {
		hold, err := (&reactorAPIAdapter{r: r}).HoldRestoreImports(ctx, map[string]any{}, []string{owner})
		result <- acquisition{hold: hold, err: err}
	})
	require.Eventually(t, publication.waiting.Load, time.Second, time.Millisecond,
		"the acquired pause must remain while the downstream frontier is unfinished")
	require.True(t, session.paused.Load())
	cancel()
	select {
	case outcome := <-result:
		require.ErrorIs(t, outcome.err, context.Canceled)
		require.Nil(t, outcome.hold)
	case <-time.After(time.Second):
		t.Fatal("the canceled cutover did not return the captured admission claim")
	}
	require.Nil(t, r.restoreImports.Load())
	require.False(t, session.paused.Load())
	require.NoError(t, session.dispatchFrame(restoreAdmissionFrame(message.BuildEOR(family.IPv4Unicast))))
}

// VALIDATES: The restore uses an affected incumbent's armed HoldTimer when
// it ends before the transaction deadline. Known completion preserves the session.
// PREVENTS: A nominal request budget extending the admission freeze past the
// captured BGP time reserve, or a successful cutover forcing a reconnect.
func TestRestoreImportHoldUsesIncumbentDeadline(t *testing.T) {
	r, session, owner := restoreAdmissionIncumbent(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	hold, err := (&reactorAPIAdapter{r: r}).HoldRestoreImports(ctx, map[string]any{}, []string{owner})
	require.NoError(t, err)
	defer hold.Release()
	budget := session.HoldBudget()
	require.Equal(t, budget.Expires, hold.CompletionDeadline())
	require.Equal(t, budget.Expires.Add(-sourcePolicyReserve), hold.Deadline())
	require.True(t, session.paused.Load())

	hold.Release()
	require.NoError(t, session.dispatchFrame(restoreAdmissionFrame(message.BuildEOR(family.IPv4Unicast))))
	require.Same(t, session, session.doctorPeer.establishedSession.Load())
}

// VALIDATES: An unresolved restore stops an existing session even if it has
// no incoming UPDATE waiting on the restore gate.
// PREVENTS: Leaving the original affected connection Established after the
// coordinator determines that the selected policy is unknown.
func TestRestoreImportHoldFailClosedStopsIncumbent(t *testing.T) {
	r, session, owner := restoreAdmissionIncumbent(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	hold, err := (&reactorAPIAdapter{r: r}).HoldRestoreImports(ctx, map[string]any{}, []string{owner})
	require.NoError(t, err)
	defer hold.Release()

	result := make(chan error, 1)
	var reader sync.WaitGroup
	t.Cleanup(reader.Wait)
	reader.Go(func() { result <- session.Run(ctx) })
	hold.FailClosed()
	select {
	case err := <-result:
		require.ErrorIs(t, err, errRestoreImportUnavailable)
	case <-ctx.Done():
		t.Fatal("the silent affected session did not stop when restore failed closed")
	}
	require.Nil(t, session.Conn())
}

func restoreAdmissionIncumbent(t *testing.T) (*Reactor, *Session, string) {
	t.Helper()
	const owner = "restore-owner"
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	chain, err := filterapi.NewPolicy([]routepolicy.Ref{{Name: owner + ":import"}}, routepolicy.FinalAccept)
	require.NoError(t, err)
	settings.ImportPolicy = chain
	r := &Reactor{
		peers: make(map[netip.AddrPort]*Peer),
		treeReloadFunc: func(map[string]any) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
			return nil, Globals{}, nil, nil
		},
	}
	session := restoreAdmissionSession(t, r, settings)
	r.peers[settings.PeerKey()] = session.doctorPeer
	return r, session, owner
}

func restoreAdmissionSession(t *testing.T, r *Reactor, settings *PeerSettings) *Session {
	t.Helper()
	session, _ := newEstablishedFakeClockSession(t, 9*time.Second)
	peer := NewPeer(settings)
	peer.reactor = r
	peer.session = session
	peer.establishedSession.Store(session)
	peer.setState(PeerStateEstablished)
	session.doctorPeer = peer
	return session
}

func restoreAdmissionFrame(msg message.Message) receivedFrame {
	wire := message.PackTo(msg, nil)
	return receivedFrame{
		header: message.Header{Type: msg.Type(), Length: uint16(len(wire))},
		buffer: BufHandle{ID: noPoolBufID, Buf: wire},
	}
}
