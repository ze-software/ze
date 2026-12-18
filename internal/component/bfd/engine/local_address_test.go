// Design: docs/architecture/bfd.md -- one session per neighbor, whatever asks for it
// Related: derived_local_test.go -- the joins these build on, and onSharedLink
//
// VALIDATES: what a session shared over several local addresses owes to the
// clients that hold it NOW, whoever created it: the first packets it takes, the
// address it sends from, the clients it is told apart from, and the address
// show bfd prints. In the names below U is a client that names no local
// address, D the address derived for it, and P1 and P2 two pinned addresses.
// PREVENTS: any of them staying with the client that created the session.
// Method: an unstarted Loop over a recording transport; packets go through
// handleInbound and sendLocked.
package engine

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
)

// otherRemoteDiscr is the discriminator of a second session of the peer, beside
// the one that sends peerMyDiscr.
const otherRemoteDiscr uint32 = 0x3333

// pickyTransport refuses a packet from the local address refused, as the kernel
// refuses one the host does not hold, and records the others.
type pickyTransport struct {
	captureTransport
	refused netip.Addr
}

func (p *pickyTransport) Send(out transport.Outbound) error {
	if out.Local.IsValid() && out.Local == p.refused {
		return errSendRefused
	}
	return p.captureTransport.Send(out)
}

func addressLoop(tr transport.Transport) *Loop {
	return NewLoop(tr, &steppedClock{now: time.Unix(1_000_000, 0)})
}

func ensure(t *testing.T, l *Loop, req api.SessionRequest) api.SessionHandle {
	t.Helper()
	h, err := l.EnsureSession(req)
	if err != nil {
		t.Fatalf("EnsureSession(%+v): %v", req.Key(), err)
	}
	return h
}

func release(t *testing.T, l *Loop, h api.SessionHandle) {
	t.Helper()
	if err := l.ReleaseSession(h); err != nil {
		t.Fatalf("ReleaseSession: %v", err)
	}
}

// firstPacketFrom is a Down packet with Your Discriminator zero from the peer's
// session discr to our address local, in the VRF Canonical puts the sessions in.
func firstPacketFrom(discr uint32, local string) transport.Inbound {
	in := inboundControl(netip.MustParseAddr(derivedPeer), netip.MustParseAddr(local), derivedDevice, 0)
	in.VRF = api.DefaultVRF
	binary.BigEndian.PutUint32(in.Bytes[4:8], discr)
	return in
}

// onlyEntry answers the loop's only session.
func onlyEntry(t *testing.T, l *Loop) *sessionEntry {
	t.Helper()
	if len(l.entries) != 1 {
		t.Fatalf("loop holds %d sessions, want 1", len(l.entries))
	}
	return l.entries[0]
}

// P1 creates the session and U joins it: the peer's first packet to D selects
// it for as long as U holds it.
func TestFirstPacketToTheDerivedAddressOfAJoiningClient(t *testing.T) {
	l := addressLoop(&captureTransport{})
	ensure(t, l, onSharedLink(pinnedLocal))
	unpinned := ensure(t, l, onSharedLink(""))
	entry := onlyEntry(t, l)

	l.handleInbound(firstPacketFrom(peerMyDiscr, derivedLocal))
	if got := entry.machine.RemoteDiscriminator(); got != peerMyDiscr {
		t.Fatalf("first packet to %s: RemoteDiscriminator = %#x, want the peer's %#x", derivedLocal, got, peerMyDiscr)
	}

	release(t, l, unpinned)
	received := entry.rxPackets
	l.handleInbound(firstPacketFrom(peerMyDiscr, derivedLocal))
	if entry.rxPackets != received {
		t.Errorf("a first packet to %s still selects the session once only the client pinned to %s holds it", derivedLocal, pinnedLocal)
	}
}

// The host is renumbered while a released session waits out its Detection Time:
// the client that revives it was given another address, and the old one is gone.
func TestRevivedSessionSendsFromTheAddressDerivedNow(t *testing.T) {
	ct := &captureTransport{}
	l := addressLoop(ct)
	h := ensure(t, l, onSharedLink(""))
	l.handleInbound(firstPacketFrom(peerMyDiscr, derivedLocal))
	release(t, l, h)

	renumbered := onSharedLink("")
	renumbered.Local = netip.MustParseAddr(pinnedLocal2)
	ensure(t, l, renumbered)
	if got := sentFrom(t, l, ct); got != renumbered.Local {
		t.Errorf("packet source after the renumbering = %v, want the new derived %v", got, renumbered.Local)
	}
}

// P1 creates the session, U joins it, and P1 leaves: its address goes with it.
func TestPinnedAddressLeavesWithTheClientThatCreatedTheSession(t *testing.T) {
	ct := &captureTransport{}
	l := addressLoop(ct)
	creator := ensure(t, l, onSharedLink(pinnedLocal))
	ensure(t, l, onSharedLink(""))
	release(t, l, creator)
	if got := sentFrom(t, l, ct); got != netip.MustParseAddr(derivedLocal) {
		t.Errorf("packet source once the creator left = %v, want the derived %s", got, derivedLocal)
	}
}

// A pin the host does not hold keeps its warning and does not take the session
// from the clients that did not pin it. The refused address comes back into use
// on its own, and that clears the warning.
func TestRefusedPinFallsBackToTheAddressOfAnotherClient(t *testing.T) {
	captureEngineLog(t)
	pinned := netip.MustParseAddr(pinnedLocal)
	tr := &pickyTransport{refused: pinned}
	l := addressLoop(tr)
	reporter := &fakeReporter{}
	l.SetIssueReporter(reporter)
	ensure(t, l, onSharedLink(""))
	ensure(t, l, onSharedLink(pinnedLocal))

	for range 2 {
		if got := sentFrom(t, l, &tr.captureTransport); got != netip.MustParseAddr(derivedLocal) {
			t.Fatalf("packet source while %s is refused = %v, want %s", pinnedLocal, got, derivedLocal)
		}
	}
	if got := l.Snapshot()[0].Local; got != derivedLocal {
		t.Errorf("snapshot local = %s while packets leave from %s", got, derivedLocal)
	}
	warned, _, cleared := reporter.counts()
	if warned != 1 || cleared != 0 {
		t.Fatalf("%d warnings and %d clears after two packets that fell back, want 1 and 0", warned, cleared)
	}
	raised := reporter.warnings[0]
	if !strings.Contains(raised.subject, "packet control-source") || !strings.Contains(raised.message, pinnedLocal) {
		t.Errorf("warning %+v does not name the control-source kind and the refused %s", raised, pinnedLocal)
	}
	// A BGP client's address is derived, and the operator finds it in no config.
	if !strings.Contains(raised.message, "a client named or ze derived") {
		t.Errorf("warning %q blames a client for an address ze may have derived", raised.message)
	}

	tr.refused = netip.Addr{}
	if got := sentFrom(t, l, &tr.captureTransport); got != pinned {
		t.Errorf("packet source once %s is accepted = %v, want it", pinnedLocal, got)
	}
	if _, _, cleared := reporter.counts(); cleared != 1 {
		t.Errorf("%d clears once the pin is accepted, want 1", cleared)
	}
}

// Every client pinned the refused address, so there is no other to send from:
// the peer could take the packet for another session's.
func TestRefusedPinOfEveryClientIsNotReplaced(t *testing.T) {
	captureEngineLog(t)
	tr := &pickyTransport{refused: netip.MustParseAddr(pinnedLocal)}
	l := addressLoop(tr)
	reporter := &fakeReporter{}
	l.SetIssueReporter(reporter)
	ensure(t, l, onSharedLink(pinnedLocal))
	entry := onlyEntry(t, l)
	l.mu.Lock()
	l.sendLocked(entry, entry.machine.Build())
	l.mu.Unlock()
	if tr.sent {
		t.Errorf("packet left from %v, want none sent", tr.last.Local)
	}
	if len(reporter.warnings) != 1 || !strings.HasSuffix(reporter.warnings[0].subject, "packet control") {
		t.Errorf("warnings %+v, want one of the control kind", reporter.warnings)
	}
}

// The peer runs one session per address of ours, as FRR and BIRD do. The
// session is Up with the one that sends to D when P1 joins, so the first packet
// of the one that sends to P1 is not for it. The same discriminator sent to D
// is a peer that restarted, and takes the session Down (RFC 5880 Section
// 6.8.6).
func TestUpSessionIgnoresTheFirstPacketOfAnotherSessionOfThePeer(t *testing.T) {
	l := addressLoop(&captureTransport{})
	ensure(t, l, onSharedLink(""))
	entry := onlyEntry(t, l)
	m := entry.machine
	peer := netip.MustParseAddr(derivedPeer)
	l.handleInbound(firstPacketFrom(peerMyDiscr, derivedLocal))
	l.handleInbound(inboundControlState(peer, netip.MustParseAddr(derivedLocal), derivedDevice, m.LocalDiscriminator(), packet.StateInit))
	if got := m.State(); got != packet.StateUp {
		t.Fatalf("setup: state = %v, want Up", got)
	}
	ensure(t, l, onSharedLink(pinnedLocal))
	hook := newFailureHook()
	l.SetMetricsHook(hook)

	l.handleInbound(firstPacketFrom(otherRemoteDiscr, pinnedLocal))
	if got := m.State(); got != packet.StateUp {
		t.Fatalf("state after a first packet of the peer's other session = %v, want Up", got)
	}
	if got := m.RemoteDiscriminator(); got != peerMyDiscr {
		t.Errorf("RemoteDiscriminator = %#x, want %#x kept", got, peerMyDiscr)
	}
	if hook.firstIgnored != 1 {
		t.Errorf("%d first packets counted as ignored, want 1", hook.firstIgnored)
	}

	l.handleInbound(firstPacketFrom(otherRemoteDiscr, derivedLocal))
	if got := m.State(); got != packet.StateDown {
		t.Errorf("state after the first packet of a restarted peer = %v, want Down", got)
	}
}

// D, pinned, is as far from P1 as any other address, though it is the one
// derived for the client that opened the session P1 joined.
func TestPinOfTheDerivedAddressIsToldApartFromAnotherPin(t *testing.T) {
	l := addressLoop(&captureTransport{})
	snap := ensureAll(t, l, onSharedLink(""), onSharedLink(pinnedLocal), onSharedLink(derivedLocal))
	if len(snap) != 2 {
		t.Fatalf("U, P1, D: %d sessions, want 2 (refcounts %v)", len(snap), refcounts(snap))
	}
	if got := l.entries[1].localInUse(); got != netip.MustParseAddr(derivedLocal) {
		t.Errorf("the session pinned to %s sends from %v", derivedLocal, got)
	}
}

// P1 creates the session, U joins, P1 leaves: the session answers for no pinned
// address, so P2 shares it, or is refused where its authentication differs. P1
// then comes back to a session of its own, under the identity the first session
// was created with, and the two stay apart to the end.
func TestNextPinSharesTheSessionItsCreatorLeft(t *testing.T) {
	l := addressLoop(&captureTransport{})
	creator := ensure(t, l, onSharedLink(pinnedLocal))
	unpinned := ensure(t, l, onSharedLink(""))
	release(t, l, creator)

	elsewhere := onSharedLink(pinnedLocal2)
	elsewhere.Auth = &api.AuthSettings{Type: packet.AuthTypeKeyedSHA1, KeyID: 7, Secret: []byte("JOIN-SECRET")}
	if _, err := l.EnsureSession(elsewhere); !errors.Is(err, ErrAuthMismatch) {
		t.Fatalf("EnsureSession(P2, other authentication): err = %v, want ErrAuthMismatch", err)
	}
	elsewhere.Auth = nil
	next := ensure(t, l, elsewhere)
	first := onlyEntry(t, l)

	back := ensure(t, l, onSharedLink(pinnedLocal))
	if len(l.entries) != 2 {
		t.Fatalf("P1 back beside P2: %d sessions, want 2", len(l.entries))
	}
	release(t, l, back)
	if got := onlyEntry(t, l); got != first {
		t.Fatal("releasing the returned client removed the session of the others")
	}
	release(t, l, next)
	release(t, l, unpinned)
	if len(l.entries) != 0 || len(l.sessions) != 0 || len(l.byKey) != 0 {
		t.Errorf("%d sessions, %d keys and %d first-packet indexes left, want none", len(l.entries), len(l.sessions), len(l.byKey))
	}
}

// Two clients that name no address never run on two sessions, though the second
// could mean either of the two that are live when it asks.
func TestSecondUnpinnedClientJoinsTheFirst(t *testing.T) {
	snap := ensureAll(t, addressLoop(&captureTransport{}),
		onSharedLink(pinnedLocal), onSharedLink(""), onSharedLink(pinnedLocal2), onSharedLink(""))
	if len(snap) != 2 {
		t.Fatalf("P1, U, P2, U: %d sessions, want 2 (refcounts %v)", len(snap), refcounts(snap))
	}
	if snap[0].Refcount+snap[1].Refcount != 4 || snap[0].Refcount == snap[1].Refcount {
		t.Errorf("refcounts %v, want 3 on the session of P1 and 1 on P2's", refcounts(snap))
	}
}

func TestSnapshotNamesTheAddressPacketsLeaveFrom(t *testing.T) {
	snap := ensureAll(t, addressLoop(&captureTransport{}), onSharedLink(""), onSharedLink(pinnedLocal))
	if len(snap) != 1 || snap[0].Local != pinnedLocal {
		t.Errorf("snapshot %+v, want one session with local %s", snap, pinnedLocal)
	}
}

// U pins D under the same key while P1 holds the session: the edit names
// another session, and changes nothing here.
func TestEditThatPinsAgainstAnotherPinMoves(t *testing.T) {
	l := addressLoop(&captureTransport{})
	edited := ensure(t, l, onSharedLink(""))
	ensure(t, l, onSharedLink(pinnedLocal))
	if err := l.UpdateSession(edited, onSharedLink(derivedLocal)); !errors.Is(err, ErrSessionMoves) {
		t.Fatalf("UpdateSession: err = %v, want ErrSessionMoves", err)
	}
	if entry := onlyEntry(t, l); len(entry.clients) != 2 || entry.localInUse() != netip.MustParseAddr(pinnedLocal) {
		t.Errorf("the refused edit left %d clients sending from %v, want 2 from %s", len(entry.clients), entry.localInUse(), pinnedLocal)
	}
}
