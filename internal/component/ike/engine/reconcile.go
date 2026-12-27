// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- config reconciliation
// RFC: standards/rfc/short/rfc7296.md -- Section 1.4 (Delete), Section 2.4 (state sync / re-init)
// Related: apply.go -- ikeEngineState, the apply path that calls reconcilePeers
package engine

import (
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/core/eap"
	"github.com/ze-software/ze/pkg/ze"
)

// PeerSession manages a single IKE peer's goroutine lifecycle.
type PeerSession struct {
	peerName string
	peerCfg  ipsec.SiteToSitePeer
	ikeGroup ipsec.IKEGroup // retained so the responder can negotiate on inbound
	// espGroup is the esp-group the next Child SA is negotiated from. Guarded by mu:
	// read it through getESPGroup. startPeerSession writes it, and adoptESPGroup
	// replaces it on the owner loop when a reload changes only the esp-group of a
	// session whose IKE SA holds no Child SA (reconcilePeers).
	espGroup ipsec.ESPGroup
	sa       *SA

	// resumption is this peering's EAP-TLS session-resumption state. Every SA
	// this session creates carries it, so a ticket one authentication issued is
	// redeemable by the next (resumption.go). It is nil for no peer:
	// resumptionFor always answers a store, whatever the auth mode, because the
	// mode can change under a reload while the peer name does not.
	resumption *eap.Resumption

	// virtualIP is the engine's lease registry and pool generation, shared by every
	// session (SATable.virtualIP). A peer bound to a pool leases its inner address
	// through it (assignVirtualIP, cp.go); nil only in a test that built the session by
	// hand, and a bound peer then has no pool and is refused its Child SA with
	// INTERNAL_ADDRESS_FAILURE.
	virtualIP *virtualIPState

	// innerSelectors is the engine's cross-peer inner-selector registry, shared by every
	// session (SATable.innerSelectors). Every SA this session creates carries it, so no
	// two peers hold tunnels one packet could be sent into (RFC 3948 Section 5.1,
	// inner_selectors.go). nil only in a test that built the session by hand.
	innerSelectors *innerSelectorRegistry

	// responderBusy gates a `respond` peer to ONE in-flight half-open handshake --
	// its documented meaning. The shared dispatchInbound goroutine CAS-sets it true
	// when it creates a responder SA on an unsolicited IKE_SA_INIT; it is cleared
	// once that SA reaches StateEstablished (runResponder adoption, or promotion of a
	// parallel SA) or dies/is reaped. RFC 7296 Section 2.4: it is NOT held across the
	// established lifetime, so a fresh IKE_SA_INIT that arrives while an SA is up is
	// accepted in parallel (pendingSA) rather than dropped. A concurrent second
	// half-open attempt while busy is dropped (AC-6); a genuine retransmit finds the
	// SA already in the SATable and never reaches the creation path. An `initiate`
	// session uses it only for a reauthentication its gateway starts while an SA is
	// established (matchReauthenticatingPeer); adoptPeerStartedSuccessor clears it.
	responderBusy atomic.Bool

	// ownedSA is the SA maintainSA currently owns (runEstablished sets it, clears it
	// on return, and updates it on an IKE-SA rekey swap). routeInbound keys the
	// owner-loop hand-off on SA identity (ownedSA == packet's SA), not the peer name,
	// so a parallel half-open SA's handshake packets are handled inline on the
	// dispatch goroutine while the established SA's traffic goes to the owner loop
	// (spec-fixit-ipsec-clear-reestablish, coupling #1). Atomic: read on the shared
	// dispatch goroutine, written by the session goroutine.
	ownedSA atomic.Pointer[SA]

	// saEndpoint is the address and port the owned SA talks to, as sa.remoteUDPAddr
	// answers it: the authenticated endpoint once one is adopted (NAT rebinding, MOBIKE),
	// the configured remote before. Its one writer is publishSAEndpoint, on the owner loop
	// (maintainSA), which owns sa.peerEndpoint; its one reader is establishedSessionFrom,
	// on the shared dispatch goroutine, which may not read owner-loop state. Atomic for
	// that reason. Nil until the owner loop first publishes, and nil again once it
	// returns, which withdraws it.
	saEndpoint atomic.Pointer[net.UDPAddr]

	// graceful marks a session that operator `clear` is bouncing (vs a config-change
	// stop). Set by StopGraceful before Stop; the owner loop reads it in its stopCh
	// case and sends an authenticated INFORMATIONAL Delete (RFC 7296 Section 1.4) so
	// the peer tears down at once instead of waiting for DPD. Kept distinct from
	// Stop()'s meaning (R-6).
	graceful atomic.Bool

	// childLifecycleMu serializes responder installation/publication with the
	// old owner's dataplane changes and handoff. Acquire before mu; never while
	// holding mu. Publishing pendingChild transfers its shared policy templates.
	childLifecycleMu sync.Mutex

	mu         sync.Mutex
	childSA    *ChildSA
	rekeyCount uint64

	// pendingSA / pendingChild are the single explicit second slot for a parallel
	// responder handshake accepted while an established SA still owns the loop
	// (RFC 7296 Section 2.4 coexist-then-supersede-on-authentication). Guarded by mu.
	// The new SA supersedes the old only once it authenticates AND its Child SA is
	// installed (finishResponderEstablish signals supersede); the new Child SA lives in
	// pendingChild until promotion so the old owner loop's cleanupChild removes only its
	// own child (make-before-break). An authenticated successor with no Child SA stays
	// here, held, until the owner loop ends and retireHeldSuccessor deletes it.
	pendingSA    *SA
	pendingChild *ChildSA

	// inbound carries packets for an ESTABLISHED SA from the shared
	// dispatchInbound goroutine to this session's maintainSA owner loop, so
	// all post-establishment SA/childSA mutation happens on one goroutine
	// (rekey design, spec-ipsec-13). Sends are non-blocking: dispatchInbound
	// serves every peer, so it must never block on one slow owner.
	inbound chan transport.Packet

	// ike and natt are the two sockets this session sends from: the port-500 one and
	// the port-4500 NAT-T one. Either can be nil when its bind failed. Each SA the
	// session creates is bound to both, so a NAT-detected SA has a socket to float to.
	// RFC 7296 Section 2.23 MUST: an endpoint that discovers a NAT
	// "MUST send all subsequent traffic from port 4500".
	//
	// They are the SESSION's sockets, never the socket a packet arrived on. A
	// responder SA created from a datagram that reached port 4500 must still know
	// which socket is which, and the arrival socket alone cannot say.
	//
	// sockets holds them with the host of the pair they belong to, so a rebind stops
	// exactly the sessions that hold the pair it moves (stopSessionsOn). startPeerSession
	// stores it before the session goroutine starts. One other writer replaces it: a
	// rebind that keeps a MOBIKE session on the moved pair (repointSessions, apply.go)
	// stores the reopened pair, under applyMu. Every reader loads the whole value once
	// (currentSockets), so it never holds the IKE socket of one pair beside the host of
	// another. A re-point leaves natt unchanged, because the shared wildcard port-4500
	// socket is the condition of it (mobileSessionsOn), so a reader that took natt from
	// an earlier load still holds the socket of the current pair.
	sockets atomic.Pointer[sessionSockets]

	// pendingRekey and supersededChild are owned exclusively by the maintainSA
	// loop (no lock): the CREATE_CHILD_SA exchange we initiated and await a
	// response for, and (as rekey responder) the old Child SA kept installed
	// until the peer's INFORMATIONAL Delete arrives (make-before-break).
	pendingRekey    *pendingRekey
	supersededChild *ChildSA

	// crossedSuccessor is the peer-started successor (the second slot) that was already
	// admitted when the owner loop's IKE SA became a replacement Ze started: Ze's own IKE
	// SA rekey (maintainSA) or Ze's reconnect (runInitiator) completing while the peer's
	// reauthentication was in flight. When that same successor supersedes, the
	// replacement Ze started is the loser, and Ze deletes it so the peer does not keep a
	// second IKE SA for this session (relinquishToSuccessor, reauth_receive.go). nil when
	// the owner's SA crossed nothing. Owned by the session goroutine, which runs both
	// runInitiator and maintainSA, so it takes no lock.
	crossedSuccessor *SA

	// rebindRekeyOwed records that the peer's endpoint moved after establishment and the
	// current Child SA pair could not be migrated to it (rebindChildSAs), so it still sits
	// on the old ports and a Child SA rekey is owed. The owner tick raises the rekey while
	// it is set, beside the soft lifetime, so a hold defers the rekey and never drops it.
	// It clears when a rekeyed Child SA installs, either direction, because the rekeyed
	// child takes the IKE SA's ports, and when a pending child is promoted
	// (resolvePendingAfterOwnerLoop). Owned by the maintainSA loop, no lock.
	rebindRekeyOwed bool

	// deleteRequested holds every Child SA pair this node has asked the peer to close
	// and whose INFORMATIONAL response has not arrived.
	//
	// RFC 7296 Section 1.4.1's crossing case turns on this fact alone: "If a node
	// receives a delete request for SAs for which it has already issued a delete
	// request, it MUST delete the outgoing SAs while processing the request and the
	// incoming SAs while processing the response." The same paragraph then forbids a
	// Delete payload in that response. Without the record there is nothing to
	// distinguish the crossing case from a first Delete, and this node would answer a
	// pair it is already closing with a duplicate Delete.
	//
	// Owned by the maintainSA loop (no lock), like pendingRekey and supersededChild.
	deleteRequested []pendingDelete

	// childRekeyHoldUntil and ikeRekeyHoldUntil are the instants before which the
	// matching rekey is not retried. RFC 7296 Section 2.25 forbids an immediate retry
	// after a TEMPORARY_FAILURE notify. It requires the recipient to wait for the peer
	// to finish the operation that caused the condition. The checklist row
	// RFC7296-2.25-1 carries the sentence verbatim.
	//
	// A soft lifetime is a level trigger. Without a hold the one-second ticker raises
	// the same rekey again on the very next tick. The two holds are separate, so a
	// busy Child SA rekey does not stop an IKE SA rekey. They outlive the SA the refused
	// rekey was for, because the condition is the peer's (setChildSA). Owned by the
	// maintainSA loop, like pendingRekey above.
	childRekeyHoldUntil time.Time
	ikeRekeyHoldUntil   time.Time

	// childRekeyRefusedUntil and ikeRekeyRefusedUntil are the instants before which a
	// rekey is not resent once the peer has refused every configured proposal for it
	// (refuseRekey, inbound.go), or this node has refused the peer's answer
	// (handleCreateChildSAOwned, inbound.go). The wait is rekeyRefusedWait
	// (established.go). They are kept apart from the TEMPORARY_FAILURE holds above
	// because the path probe reads those as "the peer is mid-rekey" (probe.go), and a
	// refused rekey does not mean that the peer is busy. Each ends with the SA it is for:
	// setChildSA clears the first and setSA the second when a new SA is set. Owned by the
	// maintainSA loop, and by the goroutine that sets the SA while no loop runs.
	childRekeyRefusedUntil time.Time
	ikeRekeyRefusedUntil   time.Time

	// childCreate paces the Child SA creation a childless IKE SA initiator retries, and
	// childCreateRefusal records the Diffie-Hellman groups the peer refused for it
	// (create_child.go). They live on the session, not the SA, so an IKE SA rekey keeps
	// the creation scheduled. Neither touches the rekey holds above: a refused creation
	// never delays a rekey. Owned by the maintainSA loop.
	childCreate        childCreateSchedule
	childCreateRefusal rekeyRefusalRecord

	// childRefused is the last Child SA this node refused after the peer accepted it,
	// while no Child SA has been installed since (recordChildRefused, doctor_child_install.go).
	// The owner loop writes it and setChildSA clears it; the ipsec-child-install doctor
	// check reads it from the doctor callback's goroutine, so it is atomic.
	childRefused atomic.Pointer[childRefusal]

	// pendingProbe is the padded path probe that holds the request window, with the
	// channel its outcome is answered on (probe.go). Owned by the maintainSA loop,
	// like pendingRekey.
	pendingProbe *probeState

	// pendingIKESwap holds the new IKE SA we built while responding to a peer's
	// IKE-SA rekey; the owner loop swaps to it when the peer's INFORMATIONAL Delete
	// of the old IKE SA arrives (make-before-break, RFC 7296 Section 2.8). Owned by
	// the maintainSA loop.
	//
	// It MUST be empty once the owner loop that filled it has returned. The session is
	// reused across reconnect cycles, so a swap the peer never confirmed would keep its
	// SK_* material past the close of its connection (RFC 7296 Section 2.12) and would
	// be promoted onto a later cycle's tunnel. runEstablished releases it.
	pendingIKESwap *SA

	// connectFailures counts the reconnect cycles that have ended WITHOUT the SA
	// reaching StateEstablished, since the last cycle that did. reconnectDelay (fsm.go)
	// backs off on it.
	//
	// It exists because sa.RetransmitCount cannot answer that question. That counter
	// records TRANSPORT retransmissions inside one cycle, and a handshake abandoned for a
	// PROTOCOL reason spends none: handleSAInitResponse zeroes it before IKE_AUTH, and the
	// errSADead exit in runInitiator returns before the branch that raises it. An IKE_AUTH
	// the peer refuses therefore read as zero difficulty and drew reconnectBase, so ze
	// re-ran IKE_SA_INIT and a fresh Diffie-Hellman every second for as long as the refusal
	// lasted.
	//
	// Written by the session goroutine only: run increments it, and each of the two
	// establishment points clears it. reconnectDelay is called from run alone, so it needs
	// no lock.
	connectFailures int

	stopCh   chan struct{}
	done     chan struct{}
	stopOnce sync.Once

	// handshakeWake tells runInitiator's handshake wait that the dispatch goroutine
	// handled a message of the handshake, so the loop reads sa.State now rather than
	// when its retransmit timer next fires. Buffered 1: wakeHandshake drops a second
	// token, because one pending wake already makes the loop read the state.
	//
	// Without it the loop saw an IKE_AUTH response only at its retransmit time, up to
	// retransmitBase later, and in that window the SA was listed established while
	// no Child SA, XFRM state or route existed and the peer's traffic and requests
	// were dropped. A session built without the channel (a test literal) waits on
	// the timer alone, as before.
	handshakeWake chan struct{}

	// supersede signals the owner loop (maintainSA) to relinquish the established SA
	// because a parallel IKE_SA_INIT authenticated (RFC 7296 Section 2.4). Buffered 1.
	supersede chan struct{}

	// probeRequests carries a padded path probe request to the owner loop
	// (maintainSA), which is the one goroutine that builds under the SA's keys and
	// advances its message id. Unbuffered: the sender (probePeer, probe.go) waits for
	// the loop to take the request, so one request is with the loop at a time, and the
	// loop answers on the reply channel each request carries.
	probeRequests chan probeRequest

	// espReloads carries a reload's new esp-group to the owner loop (maintainSA), which
	// alone knows whether a Child SA is being created from the old one. Unbuffered, like
	// probeRequests: retargetESPGroup hands it over only to a loop that is there to take
	// it, and the loop answers on the reply channel the request carries.
	espReloads chan espReload

	// suspicious carries a message that matched no IKE SA, sent from this peer's
	// address, to the owner loop (maintainSA), which alone builds under the SA's keys
	// and advances its message id (notify_suspicious.go). Buffered suspiciousQueueDepth;
	// the dispatch goroutine never blocks on it and drops a message when it is full.
	suspicious chan transport.Packet
}

// espReload is a reload's esp-group on its way to the owner loop, with the channel the
// loop answers on: true when the session adopted the group, false when it MUST restart.
// reply is buffered 1, so the loop never blocks on the answer.
type espReload struct {
	group ipsec.ESPGroup
	reply chan bool
}

// espReloadWait bounds how long a reload waits for an owner loop to take its esp-group.
// A responder SA can be attached before runEstablished publishes its owner. The same
// deadline covers that handoff and a loop that stops taking requests; either timeout
// restarts the session as before.
const espReloadWait = 2 * time.Second

// getESPGroup returns the esp-group the next Child SA is negotiated from. Safe for
// concurrent use.
func (ps *PeerSession) getESPGroup() ipsec.ESPGroup {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.espGroup
}

// retargetESPGroup asks the owner loop to negotiate the session's next Child SA from
// group. It reports true when the loop adopted it, and false when the session MUST be
// restarted instead: no owner loop runs, or the loop refused. Called by reconcilePeers
// only for a reload that changed the esp-group and nothing else.
func (ps *PeerSession) retargetESPGroup(group ipsec.ESPGroup) bool {
	if ps.ownedSA.Load() == nil {
		// A cold session has no owner to adopt the group. An attached SA may still be
		// entering runEstablished, so let the channel rendezvous wait for its owner.
		if ps.getSA() == nil {
			return false
		}
	}
	reload := espReload{group: group, reply: make(chan bool, 1)}
	wait := time.NewTimer(espReloadWait)
	defer wait.Stop()
	select {
	case ps.espReloads <- reload:
	case <-ps.done:
		return false
	case <-wait.C:
		return false
	}
	return <-reload.reply
}

// adoptESPGroup answers a reload's esp-group on the owner loop. The session adopts it
// only while no Child SA exists or is being made from the old group: an installed Child
// SA runs ESP the new policy may refuse, our own creation in
// flight offered the old proposals, and a parallel responder handshake negotiated its
// Child SA from them. Each of those refuses, and reconcilePeers restarts the session.
//
// RFC 4301 Section 4.4.2: "Since this document does not mandate that the SAD be
// selectively cleared when the SPD is changed, SAD entries can remain when the SPD
// entries that created them are changed or deleted." Ze does not keep such an entry: a
// Child SA negotiated from the old esp-group is replaced by a restart.
//
// The owner decision of 2026-10-10 keeps the IKE SA on that edit: a childless IKE SA
// carries no ESP, so the new esp-group applies when the Child SA is created.
func (ps *PeerSession) adoptESPGroup(reload espReload, log *slog.Logger) {
	if ps.getChildSA() != nil {
		reload.reply <- false
		return
	}
	if ps.getPendingSA() != nil {
		reload.reply <- false
		return
	}
	if ps.pendingRekey != nil && ps.pendingRekey.kind == rekeyCreate {
		reload.reply <- false
		return
	}
	ps.mu.Lock()
	ps.espGroup = reload.group
	ps.mu.Unlock()
	// An INVALID_KE_PAYLOAD answer named a group for the old proposals; the next attempt
	// starts from the group the new esp-group picks, and from the first wait, not the
	// one the refusals of the old proposals doubled.
	ps.childCreateRefusal = rekeyRefusalRecord{}
	ps.childCreate.restart(time.Now())
	log.Info("child-sa: esp-group reloaded on a childless IKE SA, kept the IKE SA",
		"peer", ps.peerName, "esp-group", reload.group.Name)
	reload.reply <- true
}

// setSA / getSA guard the ps.sa pointer for the responder handoff: the shared
// dispatchInbound goroutine publishes the responder SA it created, and runResponder
// (a different goroutine) reads it while polling for establishment. Guarding the
// pointer avoids a data race on the handoff; the SA's own fields during the
// handshake follow the same single-writer (dispatch) model the initiator uses.
func (ps *PeerSession) setSA(sa *SA) {
	ps.mu.Lock()
	ps.sa = sa
	// A refused rekey holds back the IKE SA it was for, as in setChildSA. The
	// TEMPORARY_FAILURE hold stays for the reason setChildSA gives.
	if sa != nil {
		ps.ikeRekeyRefusedUntil = time.Time{}
	}
	ps.mu.Unlock()
}

func (ps *PeerSession) getSA() *SA {
	ps.mu.Lock()
	sa := ps.sa
	ps.mu.Unlock()
	return sa
}

// setPendingSA / getPendingSA guard the second SA slot for a parallel responder
// handshake accepted while an established SA still owns the loop. Written by the
// dispatch goroutine (tryResponderSAInit), read by the session goroutine
// (runResponder promotion) and the owner loop's stale-pending reaper.
func (ps *PeerSession) setPendingSA(sa *SA) {
	ps.mu.Lock()
	ps.pendingSA = sa
	ps.mu.Unlock()
}

func (ps *PeerSession) getPendingSA() *SA {
	ps.mu.Lock()
	sa := ps.pendingSA
	ps.mu.Unlock()
	return sa
}

// setPendingChild / getPendingChild guard the parallel handshake's installed Child
// SA until the old SA is superseded and the pending SA is promoted (make-before-break).
func (ps *PeerSession) setPendingChild(c *ChildSA) {
	ps.mu.Lock()
	ps.pendingChild = c
	ps.mu.Unlock()
}

func (ps *PeerSession) getPendingChild() *ChildSA {
	ps.mu.Lock()
	c := ps.pendingChild
	ps.mu.Unlock()
	return c
}

// signalSupersede tells the owner loop that a parallel IKE_SA_INIT authenticated, so
// it should relinquish the old SA and let runResponder promote the new one. RFC 7296
// Section 2.4: this happens only on an AUTHENTICATED message (IKE_AUTH), never on the
// unauthenticated IKE_SA_INIT. Non-blocking: the channel is buffered 1 and the owner
// loop consumes at most one supersede per established SA.
func (ps *PeerSession) signalSupersede(log *slog.Logger) {
	if ps.supersede == nil {
		return
	}
	select {
	case ps.supersede <- struct{}{}:
	default:
		log.Debug("ike: supersede already pending", "peer", ps.peerName)
	}
}

// setPendingIKESwap records the new IKE SA built while responding to a peer's IKE
// rekey, clearing any prior unconfirmed pending SA's key material first so a peer
// that re-initiates before Deleting the old SA cannot leak keys (Finding 4). Owned
// by the maintainSA loop; no lock.
//
// newSA nil is the RELEASE half of the pair, and the caller that fills the slot MUST
// see it emptied on every way out: runEstablished (established.go) does that in a
// deferred call, because a swap the peer never confirmed would otherwise outlive its
// session and be promoted by the next reconnect cycle.
func (ps *PeerSession) setPendingIKESwap(newSA *SA) {
	// RFC 7296 Section 2.12: the discarded SA is closed here, so it forgets the keys
	// AND the DH private value, nonces and EAP key that could recompute them.
	ps.pendingIKESwap.forgetKeys()
	ps.pendingIKESwap = newSA
}

// wakeHandshake wakes runInitiator's handshake wait (awaitHandshake). It never blocks:
// the dispatch goroutine calls it for every handshake message it handles, and a token
// already pending wakes the loop just the same. Safe for concurrent use.
func (ps *PeerSession) wakeHandshake() {
	select {
	case ps.handshakeWake <- struct{}{}:
	default:
	}
}

func (ps *PeerSession) setChildSA(c *ChildSA) {
	ps.mu.Lock()
	ps.childSA = c
	dataplaneChanged()
	// The wait after a refused rekey ends with the Child SA it was for: a new one has had
	// nothing refused, so its first rekey is not held back.
	//
	// childRekeyHoldUntil stays. RFC 7296 Section 2.25 ties TEMPORARY_FAILURE to what the
	// peer is doing and not to one Child SA: "it MUST wait so that the sender may complete
	// whatever operation caused the temporary condition." A new Child SA here says nothing
	// about whether that operation is over.
	if c != nil {
		ps.childRekeyRefusedUntil = time.Time{}
	}
	ps.mu.Unlock()
	// An installed Child SA ends the refusal the doctor reports: whichever exchange
	// installed it (a retried creation, the peer's own request, a reconnect's IKE_AUTH),
	// the peer now has one.
	if c != nil {
		ps.childRefused.Store(nil)
	}
}

func (ps *PeerSession) getChildSA() *ChildSA {
	ps.mu.Lock()
	c := ps.childSA
	ps.mu.Unlock()
	return c
}

func (ps *PeerSession) incRekeyCount() {
	ps.mu.Lock()
	ps.rekeyCount++
	ps.mu.Unlock()
}

// PeerInfo is a snapshot of a peer session's state for display.
//
// The Child SA fields describe the SA as INSTALLED, never as configured. ESPEncryption
// and ESPIntegrity name the proposal the peer accepted (ChildSA.ESPGroup holds exactly
// that one after negotiation), ChildRemoteAddr is the endpoint the SA was installed on,
// which differs from RemoteAddress behind a NAT, and ChildMode and ChildOutboundUDPEncap are
// the two facts beside the transform that decide the ESP overhead of the tunnel.
type PeerInfo struct {
	PeerName      string
	RemoteAddress string
	LocalAddress  string
	AuthMode      string
	ChildInSPI    uint32
	ChildOutSPI   uint32
	ChildIfID     uint32
	ChildInID     dataplane.SAIdentity
	ChildOutID    dataplane.SAIdentity
	// ChildRemoteAddr is the installed endpoint. It is invalid (netip.Addr{}) when
	// the Child SA carries no parseable address, which no install path produces, so a
	// reader tells "no child" (HasChild false) from "no address" without a sentinel.
	ChildRemoteAddr netip.Addr
	// ChildLocalAddr is the installed local endpoint, with the same validity rule.
	ChildLocalAddr netip.Addr
	// ChildMode is dataplane.ModeTunnel or dataplane.ModeTransport, as installed.
	ChildMode uint8
	// ChildUDPEncap is ChildSA.UDPEncap: the SA receives UDP-encapsulated ESP.
	ChildUDPEncap bool
	// ChildOutboundUDPEncap is the form installed for packets this node sends.
	ChildOutboundUDPEncap bool
	// ChildESN is ChildSA.ESN: whether the installed Child SA uses 64-bit Extended Sequence Numbers.
	ChildESN bool
	TSLocal  string
	TSRemote string
	// ESPEncryption and ESPIntegrity name the NEGOTIATED transforms for display. The
	// three typed fields beside them are the same transforms as the RFC 7296 Section
	// 3.3.2 transform ids and the key length, for a reader that derives from the
	// algorithm rather than its name (the ESP overhead of the tunnel).
	ESPEncryption   string
	ESPIntegrity    string
	ESPEncryptionID crypto.EncryptionID
	ESPKeyBits      uint16
	ESPIntegrityID  crypto.IntegrityID
	// ESPTransformErr is non-nil when the installed proposal's transforms do not
	// resolve through the crypto registry. ESPIntegrity and the three typed fields are
	// then unset, so a reader MUST check it before reading them.
	ESPTransformErr error
	Lifetime        uint32
	RekeyCount      uint64
	HasChild        bool
	childRemoving   bool
}

// Info returns a snapshot of the peer session for display.
func (ps *PeerSession) Info() PeerInfo {
	info := PeerInfo{
		PeerName:      ps.peerName,
		RemoteAddress: ps.peerCfg.RemoteAddress,
		// The address the session runs from now: a re-pointed MOBIKE session follows
		// the interface (cyclePeer), and ps.peerCfg keeps the one it started with.
		LocalAddress: ps.currentSockets().cyclePeer(ps.peerCfg).LocalAddress,
		AuthMode:     ps.peerCfg.Auth.Mode.String(),
	}
	ps.mu.Lock()
	child := ps.childSA
	info.Lifetime = ps.espGroup.Lifetime
	info.RekeyCount = ps.rekeyCount
	if child != nil {
		info.HasChild = true
		// migrateMobikePair publishes both endpoints and both ESP forms under ps.mu
		// after the dataplane moves the installed pair.
		info.ChildInID = dataplane.IdentityOf(child.InboundSPI, child.LocalAddr, protoESP, child.IfID)
		info.ChildOutID = dataplane.IdentityOf(child.OutboundSPI, child.RemoteAddr, protoESP, child.IfID)
		if addr, ok := netip.AddrFromSlice(child.RemoteAddr); ok {
			info.ChildRemoteAddr = addr.Unmap()
		}
		if addr, ok := netip.AddrFromSlice(child.LocalAddr); ok {
			info.ChildLocalAddr = addr.Unmap()
		}
		info.ChildUDPEncap = child.UDPEncap
		info.ChildOutboundUDPEncap = child.NATDetected
	}
	ps.mu.Unlock()
	if child != nil {
		dataplaneObservation.Lock()
		info.childRemoving = child.dataplaneRemoving
		dataplaneObservation.Unlock()
		info.ChildInSPI = child.InboundSPI
		info.ChildOutSPI = child.OutboundSPI
		info.ChildIfID = child.IfID
		info.ChildMode = child.Mode
		info.ChildESN = child.ESN
		if child.TSLocal != nil {
			info.TSLocal = child.TSLocal.String()
		}
		if child.TSRemote != nil {
			info.TSRemote = child.TSRemote.String()
		}
		// The child's group holds the ONE proposal the peer accepted: selectResponderESP
		// (responder.go) and the IKE_AUTH response path (fsm.go) narrow it before the
		// first Child SA is keyed, and each rekey path narrows the replacement's copy.
		// ps.espGroup is the configured list, and its first entry is not always the one
		// installed, so its proposals are never read here; only its Lifetime is, above
		// (AC-15 of spec-path-mtu-diagnostic).
		if len(child.ESPGroup.Proposals) > 0 {
			prop := child.ESPGroup.Proposals[0]
			info.ESPEncryption = prop.Encryption.String()
			// The child was keyed from this proposal, so it resolved then. A failure now
			// is a Ze defect; it is named in ESPTransformErr and the typed fields stay
			// unset rather than reading as Transform ID 0.
			enc, integ, err := resolveESPTransforms(prop)
			if err != nil {
				info.ESPTransformErr = err
				return info
			}
			// An AEAD proposal configures no hash, so its integrity is the transform's
			// AUTH_NONE ("none") rather than the config enum's zero ("unknown").
			info.ESPIntegrity = integ.ID.String()
			info.ESPEncryptionID = enc.ID
			info.ESPKeyBits = enc.KeyLength
			info.ESPIntegrityID = integ.ID
		}
	}
	return info
}

// Stop signals the peer session to shut down and waits for cleanup.
// Safe to call multiple times.
func (ps *PeerSession) Stop() {
	ps.stopOnce.Do(func() { close(ps.stopCh) })
	<-ps.done
}

// StopGraceful stops the session like Stop but first marks it graceful, so the owner
// loop sends an authenticated INFORMATIONAL Delete on its way out (RFC 7296 Section
// 1.4). Used only by the operator `clear` path (TerminateAllSAs / TerminatePeerSA) so
// the peer tears its SA down at once instead of waiting for the DPD timeout; a plain
// config-change Stop stays silent (R-6).
func (ps *PeerSession) StopGraceful() {
	ps.graceful.Store(true)
	ps.Stop()
}

// sessionSockets is where a session runs: the two sockets it sends from, the host of the
// pair they belong to (ikeEngineState.pairOf), and whether the session's local address
// is that host because `vpn ipsec interface` filled it in (planPeers) rather than because
// the operator wrote it. Either socket is nil when its bind failed. Every SA a started
// session creates is bound to both sockets, so RFC 7296 Section 2.23's "MUST send all
// subsequent traffic from port 4500" has a socket to send from.
type sessionSockets struct {
	ike, natt     *transport.UDPTransport
	host          string
	fromInterface bool
}

// peerSockets answers where a peer's session runs (sessionSockets).
type peerSockets func(name string) sessionSockets

// currentSockets answers where the session runs now. A session a unit test builds by
// hand stores none, and holds no socket and no pair host, which every sender already
// reads as a failed bind.
func (ps *PeerSession) currentSockets() sessionSockets {
	if placed := ps.sockets.Load(); placed != nil {
		return *placed
	}
	return sessionSockets{}
}

// cyclePeer is peer as a cycle on these sockets runs it. A local address the interface
// filled in follows the pair the session holds, which a re-point moves
// (repointSessions, apply.go); every other member is the configuration the session was
// started with, which ps.peerCfg keeps unchanged. The caller takes placed from one
// currentSockets load, so the address and the IKE socket it sends from are one pair.
func (placed sessionSockets) cyclePeer(peer ipsec.SiteToSitePeer) ipsec.SiteToSitePeer {
	if placed.fromInterface {
		peer.LocalAddress = placed.host
	}
	return peer
}

// reconcilePeers is reconcilePeersWith with no socket pair and no event bus, the shape
// the reconcile tests drive.
func reconcilePeers(
	newCfg *ipsec.IPsecConfig,
	active map[string]*PeerSession,
	table *SATable,
	log *slog.Logger,
) {
	onePair := func(string) sessionSockets { return sessionSockets{} }
	reconcilePeersWith(newCfg, active, table, onePair, nil, log)
}

// reconcilePeersWith diffs the new config against running peers and starts/stops peer
// sessions as needed, each new session on the pair sockets names for it (one pair per
// local origin, peerPlan, dynamic_wan.go). Follows the PPPoE reconciliation pattern.
//
// It is given the new configuration alone. The PREVIOUS one is not a parameter, because
// the running sessions ARE the previous configuration: each holds the peer block and the
// two resolved groups it was started with, and peerConfigChanged asks those. A second
// description of the same state is one the caller can get wrong.
func reconcilePeersWith(
	newCfg *ipsec.IPsecConfig,
	active map[string]*PeerSession,
	table *SATable,
	sockets peerSockets,
	bus ze.EventBus,
	log *slog.Logger,
) {
	desired := make(map[string]ipsec.SiteToSitePeer, len(newCfg.Peers))
	maps.Copy(desired, newCfg.Peers)

	dp := dataplane.Get()

	// Build removal list under read lock, then stop outside the lock.
	type toStop struct {
		name string
		ps   *PeerSession
	}
	var removing []toStop
	type toRetarget struct {
		name  string
		ps    *PeerSession
		group ipsec.ESPGroup
	}
	var retargeting []toRetarget

	peersMu.RLock()
	for name, ps := range active {
		newPeer, ok := desired[name]
		if !ok {
			removing = append(removing, toStop{name, ps})
			// The peer is gone from the config, so nothing will ever redeem its
			// tickets. A peer that merely CHANGED keeps its entry: resumptionFor
			// compares the auth config and replaces the store itself.
			forgetResumption(name)
			continue
		}
		// The groups are looked up here, not in the start loop alone, because a peer
		// names its groups and the running session holds the RESOLVED ones. A group
		// that is gone from the new config resolves to the zero value, which differs
		// from whatever the session is running, so the peer is stopped. That is the
		// same answer a fresh daemon gives it: the start loop below refuses to start a
		// peer whose groups do not resolve, so a reloaded daemon that kept it running
		// would disagree with a restarted one about the same file.
		newIKE := newCfg.IKEGroups[newPeer.IKEGroup]
		newESP, espResolved := newCfg.ESPGroups[newPeer.ESPGroup]
		// RFC 4555 Section 3.5
		newPeer = followedInterfaceAddress(ps, newPeer, sockets(name))
		if !peerConfigChanged(ps, newPeer, newIKE, newESP) {
			continue
		}
		// Only the esp-group changed, and it resolves: the owner loop may keep a
		// childless IKE SA and take the group for its next Child SA (adoptESPGroup).
		if espResolved && ps.peerCfg.Equal(newPeer) && ps.ikeGroup.Equal(newIKE) {
			retargeting = append(retargeting, toRetarget{name, ps, newESP})
			continue
		}
		removing = append(removing, toStop{name, ps})
	}
	peersMu.RUnlock()

	// Outside the lock: retargetESPGroup waits for the owner loop.
	for _, r := range retargeting {
		if r.ps.retargetESPGroup(r.group) {
			continue
		}
		removing = append(removing, toStop{r.name, r.ps})
	}

	for _, r := range removing {
		stopPeerSession(r.name, r.ps, active, table, dp, bus, log)
	}
	// RFC 3948 Section 5.1: a commit is the operator's own next step after a refusal, so
	// a record a failed policy removal stranded, a removed peer's included, is retried
	// here before the new peers start (innerSelectorRegistry.retryStranded).
	table.innerSelectors.retryStranded()

	// Start new or restarted peers.
	for name := range desired {
		peersMu.RLock()
		_, running := active[name]
		peersMu.RUnlock()
		if running {
			continue
		}
		peer := desired[name]
		ikeGroup, ok := newCfg.IKEGroups[peer.IKEGroup]
		if !ok {
			log.Warn("ike: peer references unknown ike-group", "peer", name, "ike-group", peer.IKEGroup)
			continue
		}
		espGroup, ok := newCfg.ESPGroups[peer.ESPGroup]
		if !ok {
			log.Warn("ike: peer references unknown esp-group", "peer", name, "esp-group", peer.ESPGroup)
			continue
		}
		ps := startPeerSession(name, peer, ikeGroup, espGroup, table, sockets(name), bus, log)
		peersMu.Lock()
		active[name] = ps
		dataplaneChanged()
		peersMu.Unlock()
		log.Info("ike: started peer", "peer", name, "connection-type", peer.ConnectionType)
	}
}

// stopPeerSession tears one running session down and removes it from the active map: the
// session goroutine stops, the Child SA leaves the dataplane, its down events go out, the
// IKE SA leaves the SATable, and a parallel responder handshake's second slot is freed.
//
// The active map is the one operator `clear` also holds (activePeersMap, register.go), so
// deleting the name here is what lets a later reconcile start a fresh session for it.
//
// Two callers reach it, and they differ only in which sessions they name: reconcilePeers
// stops the peers a reload removed or changed, and ikeEngineState.stopAllPeers (apply.go)
// stops all of them so their sockets can be rebound.
func stopPeerSession(
	name string,
	ps *PeerSession,
	active map[string]*PeerSession,
	table *SATable,
	dp dataplane.Dataplane,
	bus ze.EventBus,
	log *slog.Logger,
) {
	log.Info("ike: stopping peer", "peer", name)
	ps.Stop()
	if child := ps.getChildSA(); child != nil {
		removeChildSA(child, dp, log)
		emitChildDown(bus, name, child, log)
		emitRouteRemove(bus, child, log)
		guardTunnelRoute(false, name, child, log)
		ps.setChildSA(nil)
	}
	// getSA (mutex-guarded): a responder's ps.sa is written by the dispatch goroutine,
	// which ps.Stop() does not join, so read it under the lock (Finding 3).
	if sa := ps.getSA(); sa != nil {
		table.Remove(sa.InitiatorSPI, sa.ResponderSPI)
		emitSADown(bus, sa, log)
	}
	// A parallel responder handshake in flight at reconcile time has its own SATable
	// entry and possibly an installed Child SA in the second slot; free them too.
	ps.cleanupPendingSA(table, dp, bus, log)
	peersMu.Lock()
	delete(active, name)
	dataplaneChanged()
	peersMu.Unlock()
}

// peerConfigChanged reports whether a reload handed this running session a configuration
// it is no longer serving. Three whole values decide it, each compared in full
// (ipsec.SiteToSitePeer.Equal, ipsec.IKEGroup.Equal, ipsec.ESPGroup.Equal), so no member
// is ignored by omission and a member added tomorrow forces the conservative answer until
// somebody classifies it there.
//
// The GROUPS are compared as well as the peer, because a peer names its groups and holds
// no crypto of its own. startPeerSession copies the RESOLVED ike-group and esp-group onto
// the session and nothing refreshes them, so an operator who rotates a cipher inside
// `ike-group` edits no peer block at all: the peer half compares equal, and without this
// the commit would succeed while the tunnel kept negotiating the algorithm the operator
// replaced.
//
// The conservative answer is a restart: reconcilePeers stops the session and starts a
// fresh one, and startPeerSession is the only writer of ps.peerCfg. The one exception is
// an edit of the esp-group alone on a session whose IKE SA holds no Child SA: the owner
// loop adopts the group (adoptESPGroup) and the IKE SA stays up. Every later reader
// takes the config from that field, directly or through the copy sa.PeerCfg holds
// (initiator.go, responder.go), so the restart is what carries an edit to the wire.
//
// RFC 7296 Section 2.9.2 asks for exactly that when the edit narrows the traffic
// selectors: "If the rekeyed SA would ever need to have a narrower scope than the
// currently used SA, that would mean that the policy was changed in a way such that the
// currently used SA is against the policy. In that case, the SA should have been already
// deleted after the policy change took effect." Restarting the peer deletes it.
func peerConfigChanged(ps *PeerSession, newPeer ipsec.SiteToSitePeer, newIKE ipsec.IKEGroup, newESP ipsec.ESPGroup) bool {
	return !ps.peerCfg.Equal(newPeer) ||
		!ps.ikeGroup.Equal(newIKE) ||
		!ps.getESPGroup().Equal(newESP)
}

// followedInterfaceAddress answers newPeer as peerConfigChanged compares it with the
// running session. One difference is not an edit: a local address `vpn ipsec interface`
// filled in, on both sides, for a session that already holds the pair the plan puts it
// on. That session is a MOBIKE session a rebind kept and re-pointed to the moved pair
// (repointSessions, apply.go), and its SA moves itself, so the session's own local
// address stands in for the new one and the restart that would replace the SA is not
// asked for. Every other member still decides, and so does a local address the operator
// wrote on either side.
//
// RFC 4555 Section 3.5: "Typically, triggers include information received from lower
// layers, such as changes in IP addresses or link-down indications."
func followedInterfaceAddress(ps *PeerSession, newPeer ipsec.SiteToSitePeer, planned sessionSockets) ipsec.SiteToSitePeer {
	running := ps.currentSockets()
	if !planned.fromInterface || !running.fromInterface {
		return newPeer
	}
	if running.host != planned.host {
		return newPeer
	}
	newPeer.LocalAddress = ps.peerCfg.LocalAddress
	return newPeer
}

func startPeerSession(
	name string,
	peer ipsec.SiteToSitePeer,
	ikeGroup ipsec.IKEGroup,
	espGroup ipsec.ESPGroup,
	table *SATable,
	sockets sessionSockets,
	bus ze.EventBus,
	log *slog.Logger,
) *PeerSession {
	ps := &PeerSession{
		peerName: name,
		peerCfg:  peer,
		ikeGroup: ikeGroup,
		espGroup: espGroup,
		// The EAP-TLS resumption store is looked up rather than built, so a
		// session the operator bounced with `clear vpn ipsec sa all` still redeems
		// the tickets its predecessor issued (resumptionFor, resumption.go).
		resumption: resumptionFor(name, peer.Auth),
		virtualIP:  table.virtualIP,
		// RFC 3948 Section 5.1
		innerSelectors: table.innerSelectors,
		inbound:        make(chan transport.Packet, inboundQueueDepth),
		stopCh:         make(chan struct{}),
		done:           make(chan struct{}),
		supersede:      make(chan struct{}, 1),
		handshakeWake:  make(chan struct{}, 1),
		// Unbuffered on purpose: see the field.
		probeRequests: make(chan probeRequest),
		espReloads:    make(chan espReload),
		suspicious:    make(chan transport.Packet, suspiciousQueueDepth),
	}
	// Stored before the goroutine starts, so its first cycle reads it.
	ps.sockets.Store(&sockets)
	go ps.run(peer, ikeGroup, table, bus, log)
	return ps
}

// run is the main goroutine for a peer session with reconnection on failure.
//
// Each cycle reads where the session runs when it starts (currentSockets, cyclePeer):
// a MOBIKE session a rebind kept (repointSessions, apply.go) holds the reopened pair
// from then on, so a cycle after its SA ends sends from the socket and the local
// address the interface has now, not from the closed pair it started on.
func (ps *PeerSession) run(
	peer ipsec.SiteToSitePeer,
	ikeGroup ipsec.IKEGroup,
	table *SATable,
	bus ze.EventBus,
	log *slog.Logger,
) {
	defer close(ps.done)

	for {
		placed := ps.currentSockets()
		err := ps.runOnce(placed.cyclePeer(peer), ikeGroup, table, placed.ike, bus, log)
		if err == nil || ps.stopped() {
			return
		}

		// This cycle ended without an established SA, or it established and then lost the
		// SA. Either way the next attempt is a retry, and reconnectDelay backs off on how
		// many of them have run since the last success. A cycle that DID establish cleared
		// the count on its way through, so a tunnel that came up and later went down still
		// retries at reconnectBase.
		ps.connectFailures++

		delay := reconnectDelay(ps)
		log.Info("ike: peer session ended, reconnecting",
			"peer", ps.peerName, "error", err, "delay", delay)

		select {
		case <-ps.stopCh:
			return
		case <-afterFunc(delay):
		}
	}
}

func (ps *PeerSession) stopped() bool {
	select {
	case <-ps.stopCh:
		return true
	default:
		return false
	}
}

func emitSADown(bus ze.EventBus, sa *SA, log *slog.Logger) {
	if bus == nil || sa == nil {
		return
	}
	if _, err := SADown.Emit(bus, &SAEvent{
		PeerName:      sa.PeerName,
		InitiatorSPI:  SPIHex(sa.InitiatorSPI),
		ResponderSPI:  SPIHex(sa.ResponderSPI),
		RemoteAddress: sa.PeerCfg.RemoteAddress,
		AuthMethod:    sa.PeerCfg.Auth.Mode.String(),
	}); err != nil {
		log.Warn("ike: emit sa-down failed", "error", err)
	}
}
