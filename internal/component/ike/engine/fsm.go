// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- IKE SA finite state machine
// RFC: standards/rfc/short/rfc7296.md -- IKE_SA_INIT and IKE_AUTH exchanges (Sections 1.2, 2.4)
// Related: sa_init_retry.go -- the corrected IKE_SA_INIT retry handleSAInitResponse calls into
package engine

import (
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/eap"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	errStopped        = errors.New("ike: stopped")
	errAuthFailed     = errors.New("ike: authentication failed")
	errTimeout        = errors.New("ike: retransmit timeout")
	errInvalidMessage = errors.New("ike: invalid message")
	// errSADead reports that the handshake was abandoned by a handler on the dispatch
	// goroutine, so the initiator loop stops retransmitting rather than resending the
	// request of an SA that no longer exists.
	errSADead = errors.New("ike: handshake abandoned")
	// errSAExpired reports a refusal to protect a message with an IKE SA whose
	// negotiated lifetime has run out (RFC 7296 Section 2.8).
	errSAExpired = errors.New("ike: security association lifetime expired")
	// errServerCertRevoked reports that the post-authentication revocation check
	// found the authenticator's certificate revoked, so the owner loop gave the SA
	// up (RFC 9190 Section 5.4, postauth_revocation.go).
	//
	// It is NON-NIL for the reason errSADeletedByPeer below is: the reconnect has
	// to come from the loop's own return. The reconnect then runs a fresh
	// authentication, which the same certificate fails inside the handshake.
	errServerCertRevoked = errors.New("ike: the authenticator certificate was revoked")
	// errSADeletedByPeer reports that the peer deleted an ESTABLISHED IKE SA, so the
	// owner loop gave it up.
	//
	// It exists to be NON-NIL. PeerSession.run (reconcile.go) reads a nil return as a
	// clean shutdown and ends the session goroutine for good, which is right for the
	// operator `clear` path: that one deletes the peer from activePeersMap and calls
	// reEstablish to build a fresh session. Nothing rebuilds after a peer's Delete, so
	// returning nil there left the tunnel down until the next config apply. Returning an
	// error takes the reconnect path the RFC 7296 Section 4 fallback already uses.
	errSADeletedByPeer = errors.New("ike: peer deleted the IKE SA")
)

const (
	nonceLen           = 32
	retransmitBase     = 500 * time.Millisecond
	retransmitMax      = 60 * time.Second
	maxRetransmissions = 7
	reconnectBase      = 1 * time.Second
	reconnectMaxDelay  = 60 * time.Second
	// responderHandshakeTimeout bounds a half-open responder handshake. A peer that
	// sends IKE_SA_INIT, receives our response, then abandons (crash/restart/partition)
	// before IKE_AUTH would otherwise pin responderBusy and the SATable entry forever,
	// wedging every future IKE_SA_INIT from that peer. The initiator self-heals via
	// maxRetransmissions; this is the responder's equivalent. RFC 7296 Section 2.4.
	responderHandshakeTimeout = 30 * time.Second
)

// afterFunc returns a channel that fires after the given duration.
var afterFunc = time.After

// reconnectDelay computes exponential backoff for peer reconnection.
//
// It backs off on how hard this peer has been to establish with, and it reads TWO measures
// of that, taking whichever is larger.
//
// ps.connectFailures counts the cycles that ended with no established SA since the last one
// that established. It is the measure that always applies. Both establishment points clear
// it, so a tunnel that came up and later went down retries at reconnectBase against a peer
// that has just proven it is reachable.
//
// sa.RetransmitCount is the second measure, and it is a FLOOR rather than the answer. It
// records the transport retransmissions the LAST cycle spent, so a peer that answered only
// after six repeats keeps the delay it earned instead of restarting the ramp. It cannot be
// the only input: handleSAInitResponse zeroes it before IKE_AUTH, and an IKE_AUTH the peer
// refuses returns through errSADead before the branch that raises it, so an authentication
// failure reads zero there. That read gave reconnectBase, and ze answered a peer that
// refuses authentication with a fresh IKE_SA_INIT and a fresh Diffie-Hellman every second,
// indefinitely, which is a denial of service ze inflicts on its own CPU and on the peer.
//
// It reads ps.sa without ps.mu, and that is safe only on its one caller's terms: run calls
// it on the session goroutine after a failed INITIATOR cycle (runResponder returns only
// once the session is stopped), and an initiator's ps.sa has no other writer. Every
// setSA for it runs on the session goroutine (runInitiator, maintainSA, the reauth
// promotion); dispatchInbound publishes only a responder's SA (tryResponderSAInit's
// default arm). A writer added on another goroutine owes getSA here.
func reconnectDelay(ps *PeerSession) time.Duration {
	attempt := ps.connectFailures
	if ps.sa != nil && ps.sa.RetransmitCount > attempt {
		attempt = ps.sa.RetransmitCount
	}
	if attempt <= 0 {
		return reconnectBase
	}
	shift := min(attempt-1, 6)
	return min(reconnectBase*time.Duration(1<<uint(shift)), reconnectMaxDelay)
}

// runOnce executes a single IKE SA lifecycle for a peer session.
func (ps *PeerSession) runOnce(
	peer ipsec.SiteToSitePeer,
	ikeGroup ipsec.IKEGroup,
	table *SATable,
	tr *transport.UDPTransport,
	bus ze.EventBus,
	log *slog.Logger,
) error {
	// Not yet owned by maintainSA (ownedSA is nil until runEstablished adopts an SA):
	// (re)handshake packets are handled inline on the dispatch goroutine, not routed
	// to the owner loop.
	if peer.ConnectionType == ipsec.ConnectionInitiate {
		return ps.runInitiator(peer, ikeGroup, table, tr, bus, log)
	}
	return ps.runResponder(peer, ikeGroup, table, tr, bus, log)
}

// runInitiator drives the initiator side of the IKE exchange.
func (ps *PeerSession) runInitiator(
	peer ipsec.SiteToSitePeer,
	ikeGroup ipsec.IKEGroup,
	table *SATable,
	tr *transport.UDPTransport,
	bus ze.EventBus,
	log *slog.Logger,
) error {
	// The pair this cycle runs on, measured before anything is built: the remote-address
	// resolved (it may be a DNS name) and the local address (the literal, or the
	// route-chosen source). A failure ends the cycle, and run backs off and retries, so
	// a name that does not resolve yet is tried again rather than given up on.
	// RFC 7296 Section 2.8.3: a reauthentication the gateway started before the last
	// owner loop ended is kept in the second slot across the reconnect
	// (adoptPeerStartedSuccessor). One the gateway abandoned is dropped here, since no
	// owner loop's reaper ran in between; one that completed while no owner loop ran is
	// adopted rather than dialed around, so the gateway's successor wins whichever
	// completes first.
	ps.reapStalePending(time.Now(), table, dataplane.Get(), log)
	if ps.successorReady() {
		ps.crossedSuccessor = nil
		return ps.continueOnPeerStartedSuccessors(peer, ikeGroup, table, tr, bus, log, nil)
	}
	pair, err := resolveCyclePair(ps.peerName, peer)
	if err != nil {
		// WARN, because the backoff line run writes is INFO and Ze logs at WARN: a CPE
		// whose name never resolves would otherwise retry in silence.
		log.Warn("ike: connect cycle cannot start", "peer", ps.peerName, "remote-address", peer.RemoteAddress, "error", err)
		return err
	}
	sa, err := newInitiatorSA(ps.peerName, peer, ikeGroup, ps.getESPGroup())
	if err != nil {
		return fmt.Errorf("ike: create SA: %w", err)
	}
	// Written before the SA is published (setSA, table.Insert) and never after, so every
	// reader takes them without a lock (SA.cycleRemote).
	sa.cycleRemote = pair.remote.IP
	sa.cycleLocal = pair.local
	// The peering's EAP-TLS resumption state, so a ticket an earlier
	// authentication with this peer stored is offered on this one
	// (buildPeerTLSConfig).
	sa.Resumption = ps.resumption
	// RFC 3948 Section 5.1: the SA's Child SAs are compared with every other peer's.
	sa.innerSelectors = ps.innerSelectors
	// Give the SA both sockets before anything sends. RFC 7296 Section 2.23 MUST: an
	// endpoint that discovers a NAT "MUST send all subsequent traffic from port 4500",
	// and sa.sendPath needs that socket in hand at the moment the verdict lands. tr is
	// the IKE socket run read for this cycle; natt is the same pair's, since a re-point
	// leaves natt unchanged (PeerSession.sockets).
	sa.bindSockets(tr, ps.currentSockets().natt)
	ps.setSA(sa)

	// RFC 7296 Section 2.12 MUST: a closed connection forgets its keys and
	// everything that could recompute them. Every OTHER way an SA ends reaches
	// forgetKeys already (runEstablished's defer for an adopted SA, the StateDead
	// and reap branches of runResponder for a failed responder handshake), but a
	// failed INITIATOR handshake reached none of them: errSADead, errTimeout and
	// errStopped all returned from the loop below with the partial handshake's
	// SKEYSEED inputs still on the SA. It also strands the EAP-TLS engine
	// goroutine, which closeEAPSession releases.
	//
	// Registered BEFORE the removal below so it runs AFTER it: defers unwind
	// last-first, and the SA must leave the table before its keys are erased, or
	// a packet still being dispatched would decrypt against a zeroed key.
	defer sa.forgetKeys()

	// RFC 7296 Section 2.6: initiator inserts SA with zero responder SPI initially.
	table.Insert(sa)
	// The entry lives exactly as long as this cycle. Without the removal a failed
	// cycle leaves an established-looking SA behind. Every later packet still reaches
	// it, and the IPsec metrics still count it as a live tunnel.
	//
	// The removal names the PEER, not an SPI pair. Go evaluates the arguments of a
	// deferred CALL where the defer is written. A deferred removal by SPI pair
	// therefore captures the responder SPI as the zero newInitiatorSA left. It then
	// deletes a key that handleSAInitResponse already replaced. An IKE rekey swaps
	// in a different SA under a new pair, so even a pair read at return time names
	// the wrong entry.
	//
	// This session owns every entry of its peer name. A removal by name ends the
	// cycle with nothing of its own left behind. ps.sa stays on every exit that
	// returns from the handshake loop below, because reconnectDelay reads its
	// retransmit count; the established exit clears it, and says there why.
	//
	// The one entry kept is the second slot: a reauthentication the gateway started is
	// still in flight across the reconnect, and removing it would make Ze, not the
	// gateway, decide which of the two replacements survives (RFC 7296 Section 2.8.3).
	// The closure reads the slot when the cycle ends, not when the defer is written.
	defer func() { table.removeByPeerExcept(sa.PeerName, ps.getPendingSA()) }()

	remote := pair.remote

	initMsg, err := encodeSAInitRequest(sa, ikeGroup)
	if err != nil {
		return err
	}
	sa.InitiatorSAInitMsg = initMsg
	sa.State = StateSAInitSent
	sa.LastSentMsg = initMsg

	if tr != nil {
		local := sa.localSendAddr(tr)
		if err := tr.SendFrom(initMsg, local, remote); err != nil {
			log.Warn("ike: failed to send IKE_SA_INIT from configured local-address",
				"code", codeDoctorIPsecSendFailed,
				"peer", ps.peerName,
				"local-address", pair.local,
				"remote-address", remote,
				"error", err,
				"fix", fixShowIPsecSA)
			return fmt.Errorf("ike: send sa-init from %s to %s: %w", pair.local, remote, err)
		}
	}
	log.Debug("ike: sent IKE_SA_INIT", "peer", ps.peerName)

	// Wait for responses or retransmit.
	sa.RetransmitTime = time.Now().Add(retransmitBase)
	sa.RetransmitCount = 0

	for sa.State != StateEstablished {
		if ps.stopped() {
			return errStopped
		}
		// The handshake handlers run on the dispatch goroutine and mark a failed SA
		// StateDead. Without this exit the loop kept RETRANSMITTING the request of a
		// handshake that had already been abandoned, up to maxRetransmissions times,
		// and only then gave up with errTimeout. Every one of those retransmissions is
		// a message the peer must process for an SA this node has already deleted, and
		// the delay before the reconnect attempt was the whole retransmit schedule
		// rather than the reconnect backoff.
		if sa.State == StateDead {
			return errSADead
		}

		timeout := time.Until(sa.RetransmitTime)
		if timeout <= 0 {
			if sa.RetransmitCount >= maxRetransmissions {
				return errTimeout
			}
			sa.RetransmitCount++
			// RFC 7296 Section 2.1: exponential backoff.
			delay := retransmitBackoff(sa.RetransmitCount)
			sa.RetransmitTime = time.Now().Add(delay)
			if sa.LastSentMsg != nil {
				// IKE_AUTH may have floated since IKE_SA_INIT. Its retransmit
				// keeps the same protected bytes and the SA's current socket.
				sendRaw(sa, tr, sa.LastSentMsg, log)
			}
			log.Debug("ike: retransmit", "peer", ps.peerName, "attempt", sa.RetransmitCount)
			continue
		}

		if err := ps.awaitHandshake(timeout); err != nil {
			return err
		}
	}

	// The handshake succeeded, so whatever it cost to get here is spent. reconnectDelay
	// reads both fields after the cycle ends, and neither may carry the cost of a
	// handshake that worked into the backoff of the cycle that follows it.
	sa.RetransmitCount = 0
	ps.connectFailures = 0

	log.Info("ike: SA established", "peer", ps.peerName,
		"ispi", SPIHex(sa.InitiatorSPI), "rspi", SPIHex(sa.ResponderSPI))

	// This reconnect is a replacement Ze started. A reauthentication the gateway started
	// before the previous owner loop ended may still be in flight in the second slot, and
	// when it supersedes, this SA is the one Ze deletes (relinquishToSuccessor). Recorded
	// before runEstablished so the supersede it may already have signaled is kept.
	ps.recordCrossing()

	if bus != nil {
		if _, emitErr := SAUp.Emit(bus, &SAEvent{
			PeerName:      sa.PeerName,
			InitiatorSPI:  SPIHex(sa.InitiatorSPI),
			ResponderSPI:  SPIHex(sa.ResponderSPI),
			RemoteAddress: peer.RemoteAddress,
			AuthMethod:    peer.Auth.Mode.String(),
		}); emitErr != nil {
			log.Warn("ike: emit sa-up failed", "error", emitErr)
		}
	}

	err = ps.runEstablished(sa, peer, ikeGroup, table, tr, bus, log)
	// The tunnel is down (peer Delete, DPD timeout, lifetime, operator clear, or
	// supersede), so the SAUp above gets its pair here. runResponder pairs its own
	// emit at the same point, and this path had the emit without the pair: every
	// reconnect cycle then added one SAUp that no SADown answered, and a subscriber
	// counting SAs up against SAs down drifted without bound.
	//
	// ps.sa is cleared with it, and both halves are needed. TerminatePeerSA,
	// TerminateAllSAs and reconcilePeers each emit SADown for the SA the session
	// still holds, and each reads it AFTER ps.Stop has joined this goroutine, so
	// leaving the SA in place would answer one up with two downs on every operator
	// clear. reconnectDelay reads the same answer either way: the establishment above
	// zeroed RetransmitCount, and runEstablished never writes it.
	emitSADown(bus, sa, log)
	return ps.continueOnPeerStartedSuccessors(peer, ikeGroup, table, tr, bus, log, err)
}

// awaitHandshake blocks runInitiator's handshake loop until the retransmit timeout
// passes or the dispatch goroutine handled a message of the handshake
// (handleInbound calls wakeHandshake), so an IKE_AUTH response is acted on when it
// arrives and not at the next retransmit time. It answers errStopped when the
// session stops, and nil otherwise: the caller then reads sa.State and the
// retransmit time again, so a wake for a message that changed nothing costs one
// pass of the loop.
func (ps *PeerSession) awaitHandshake(timeout time.Duration) error {
	select {
	case <-ps.stopCh:
		return errStopped
	case <-ps.handshakeWake:
		return nil
	case <-afterFunc(timeout):
		return nil
	}
}

// continueOnPeerStartedSuccessors runs the rest of an `initiate` cycle once its owner
// loop ended, or before any handshake when a successor completed while no owner loop
// ran. The gateway may have reauthenticated the SA that just ended by creating a new
// IKE SA (matchReauthenticatingPeer). The session continues on that successor rather
// than reconnecting, for as many reauthentications as the gateway runs. err is the
// answer of the owner loop that ended, nil when none ran (RFC 7296 Section 2.8.3).
func (ps *PeerSession) continueOnPeerStartedSuccessors(
	peer ipsec.SiteToSitePeer,
	ikeGroup ipsec.IKEGroup,
	table *SATable,
	tr *transport.UDPTransport,
	bus ze.EventBus,
	log *slog.Logger,
	err error,
) error {
	for {
		finished := ps.getSA()
		successor := ps.adoptPeerStartedSuccessor(table, dataplane.Get(), bus, log)
		if successor == nil {
			break
		}
		if finished != nil {
			table.Remove(finished.InitiatorSPI, finished.ResponderSPI)
		}
		if bus != nil {
			if _, emitErr := SAUp.Emit(bus, &SAEvent{
				PeerName:      successor.PeerName,
				InitiatorSPI:  SPIHex(successor.InitiatorSPI),
				ResponderSPI:  SPIHex(successor.ResponderSPI),
				RemoteAddress: peer.RemoteAddress,
				AuthMethod:    peer.Auth.Mode.String(),
			}); emitErr != nil {
				log.Warn("ike: emit sa-up failed", "error", emitErr)
			}
		}
		err = ps.runEstablished(successor, peer, ikeGroup, table, tr, bus, log)
		emitSADown(bus, successor, log)
	}
	// The last SA run here leaves the table. runInitiator's deferred removal covers the
	// SA its own handshake built, but not a successor adopted before any handshake ran.
	if finished := ps.getSA(); finished != nil {
		table.Remove(finished.InitiatorSPI, finished.ResponderSPI)
	}
	ps.setSA(nil)
	// A nil answer ends the session for good (PeerSession.run). The owner loop answers
	// nil when the operator stopped it, and when it relinquished to a successor. The
	// second case without an adopted successor is a reconnect, never an end.
	if err == nil && !ps.stopped() {
		return errSuccessorNotAdopted
	}
	return err
}

// runResponder accepts remote-initiated IKE exchanges. The handshake itself is
// driven on the shared dispatch goroutine (dispatchInbound creates the responder SA
// and handleResponderInbound advances it); this goroutine polls the published SA and,
// once it reaches StateEstablished, adopts it into the owner loop (runEstablished).
// When the tunnel goes down it cleans up and waits for the next inbound. RFC 7296
// Section 1.2, spec-ipsec-14.
func (ps *PeerSession) runResponder(
	peer ipsec.SiteToSitePeer,
	ikeGroup ipsec.IKEGroup,
	table *SATable,
	tr *transport.UDPTransport,
	bus ze.EventBus,
	log *slog.Logger,
) error {
	ps.responderBusy.Store(false)
	log.Debug("ike: responder ready", "peer", ps.peerName)

	// RFC 7296 Section 2.12 MUST, for the one exit the switch below cannot reach:
	// the stopCh return abandons whatever half-open handshake is published at that
	// instant, and its SA never passes through the StateDead or reap branches that
	// erase the others. A peer parked mid-EAP when the operator reconfigures is
	// exactly that case, and it also strands the EAP-TLS engine goroutine, which
	// closeEAPSession releases.
	//
	// The SA is read inside the closure, not as a deferred receiver: a receiver
	// expression is evaluated where the defer is written, which here is before any
	// SA exists. forgetKeys is nil-safe, so a session that never accepted one is
	// a no-op.
	defer func() { ps.getSA().forgetKeys() }()

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ps.stopCh:
			return errStopped
		case <-ticker.C:
		}

		sa := ps.getSA()
		if sa == nil {
			continue
		}

		switch sa.State {
		case StateEstablished:
			log.Info("ike: responder SA established", "peer", ps.peerName,
				"ispi", SPIHex(sa.InitiatorSPI), "rspi", SPIHex(sa.ResponderSPI))
			// The second of the two establishment points reconnectDelay's counter is
			// cleared at. The first is in runInitiator.
			ps.connectFailures = 0
			if bus != nil {
				if _, emitErr := SAUp.Emit(bus, &SAEvent{
					PeerName:      sa.PeerName,
					InitiatorSPI:  SPIHex(sa.InitiatorSPI),
					ResponderSPI:  SPIHex(sa.ResponderSPI),
					RemoteAddress: peer.RemoteAddress,
					AuthMethod:    peer.Auth.Mode.String(),
				}); emitErr != nil {
					log.Warn("ike: emit sa-up failed", "error", emitErr)
				}
			}
			// This half-open handshake is now established: clear the busy gate so a
			// fresh IKE_SA_INIT can be accepted in PARALLEL during this SA's life
			// (RFC 7296 Section 2.4). runEstablished owns the SA until it goes down or
			// is superseded by a re-initiated SA that authenticated.
			ps.responderBusy.Store(false)
			err := ps.runEstablished(sa, peer, ikeGroup, table, tr, bus, log)
			// Tunnel down (peer Delete, DPD timeout, lifetime, operator clear, or
			// supersede): tear this SA down.
			table.Remove(sa.InitiatorSPI, sa.ResponderSPI)
			emitSADown(bus, sa, log)
			ps.setSA(nil)
			// Resolve any parallel (second-slot) SA. On stop it is freed (its Child SA
			// cannot be promoted-then-leaked); otherwise it is promoted into the primary
			// slot so the poll loop adopts it. Extracted so the operator-clear +
			// parallel-auth race is unit-tested at its entry point (fail-closed-guards).
			if ps.resolvePendingAfterOwnerLoop(table, dataplane.Get(), bus, log) == pendingContinue {
				continue
			}
			if ps.stopped() {
				if err != nil {
					return err
				}
				return errStopped
			}
		case StateDead:
			// Handshake failed before establishment: reset for a fresh attempt.
			table.Remove(sa.InitiatorSPI, sa.ResponderSPI)
			// RFC 7296 Section 2.12: the failed SA is closed, so it forgets whatever
			// key material the partial handshake produced.
			sa.forgetKeys()
			ps.setSA(nil)
			ps.responderBusy.Store(false)
		case StateIdle, StateSAInitSent, StateSAInitReceived, StateAuthSent, StateAuthReceived, StateEAPInProgress:
			// Handshake in progress on the dispatch goroutine. Reap it if the peer
			// abandoned it so responderBusy and the SATable slot free up (Finding 1).
			ps.reapStaleHandshake(sa, table, log)
		default:
			panic("BUG: unknown IKE SA state in responder loop")
		}
	}
}

// pendingResolution is the runResponder decision after the owner loop returns.
type pendingResolution int

const (
	pendingContinue pendingResolution = iota // a parallel SA was promoted; keep polling
	pendingReturn                            // nothing to promote; caller checks stop/loop
)

// resolvePendingAfterOwnerLoop runs after the just-owned responder SA is torn down.
// If the session is stopping it frees any parallel (second-slot) SA and its
// make-before-break Child SA -- so a Child SA installed by a parallel handshake that
// authenticated in the operator-clear race is NEVER promoted-then-leaked -- and returns
// pendingReturn. Otherwise it promotes a parallel SA into the primary slot so the poll
// loop adopts it (pendingContinue), deletes an authenticated one held with no Child SA
// (retireHeldSuccessor, pendingReturn), or, if none, clears the half-open gate
// (pendingReturn). RFC 7296 Section 2.4.
func (ps *PeerSession) resolvePendingAfterOwnerLoop(table *SATable, dp dataplane.Dataplane, bus ze.EventBus, log *slog.Logger) pendingResolution {
	if ps.stopped() {
		ps.cleanupPendingSA(table, dp, bus, log)
		return pendingReturn
	}
	ps.childLifecycleMu.Lock()
	defer ps.childLifecycleMu.Unlock()
	pending := ps.getPendingSA()
	if pending == nil {
		ps.responderBusy.Store(false)
		return pendingReturn
	}
	// An authenticated successor holding no Child SA was held beside the owner, never
	// adopted (finishResponderEstablish). The owner is gone now, so promoting it would
	// leave the session up with no tunnel, which a session never does: it takes the
	// reestablish exit instead, here by deleting the successor and waiting for the
	// peer's next IKE_SA_INIT.
	if ps.getPendingChild() == nil && pending.State == StateEstablished {
		ps.retireHeldSuccessor(pending, table, log)
		ps.responderBusy.Store(false)
		return pendingReturn
	}
	// Adopt the parallel SA (authenticated supersede, or half-open relocated because this
	// SA died independently) so the poll loop tracks it and it is not orphaned. Its Child
	// SA -- installed only once it authenticated -- moves with it (make-before-break).
	ps.promotePendingSA(pending)
	log.Info("ike: promoting re-initiated SA", "peer", ps.peerName,
		"ispi", SPIHex(pending.InitiatorSPI), "rspi", SPIHex(pending.ResponderSPI),
		"state", pending.State.String())
	return pendingContinue
}

// reapStaleHandshake tears down a responder SA whose handshake the peer abandoned
// (stuck in a pre-established state past responderHandshakeTimeout), freeing the
// responderBusy gate and the SATable entry so the peer can reconnect with a fresh
// IKE_SA_INIT. Returns true if it reaped. RFC 7296 Section 2.4.
func (ps *PeerSession) reapStaleHandshake(sa *SA, table *SATable, log *slog.Logger) bool {
	ps.childLifecycleMu.Lock()
	defer ps.childLifecycleMu.Unlock()
	if time.Since(sa.CreatedAt) <= responderHandshakeTimeout {
		return false
	}
	// The dispatch goroutine may have completed the handshake between runResponder's
	// state switch and here; never tear down an SA that just established, or we would
	// orphan the tunnel (runResponder never adopts it) and leak the installed Child
	// SA. runResponder picks it up on the next tick (review pass 2, Finding 1).
	if sa.State == StateEstablished {
		return false
	}
	log.Warn("ike: responder handshake timed out, tearing down",
		"peer", ps.peerName, "state", sa.State.String())
	table.Remove(sa.InitiatorSPI, sa.ResponderSPI)
	// RFC 7296 Section 2.12: this SA is closed here. A handshake that reached
	// IKE_SA_INIT holds the shared secret and the nonces that recompute SKEYSEED.
	sa.forgetKeys()
	ps.setSA(nil)
	ps.responderBusy.Store(false)
	return true
}

// handleInbound processes an inbound packet for an existing SA.
func handleInbound(sa *SA, pkt transport.Packet, table *SATable, tr *transport.UDPTransport, log *slog.Logger) {
	var msg wire.Message
	// refuse-by-default: guards deliverDatagram -- malformed untrusted wire frames are counted and dropped without altering SA state (RFC 7296 Section 2.4)
	if err := msg.ReadFrom(pkt.Data); err != nil {
		countMalformedInbound()
		log.Debug("ike: parse error", "error", err)
		return
	}

	// Responder handshake: the SA was created by dispatchInbound and is advanced on
	// this goroutine until it establishes and runResponder adopts it (spec-ipsec-14).
	if !sa.IsInitiator {
		ps := lookupPeerSession(sa.PeerName)
		if ps == nil {
			log.Debug("ike: no session for responder SA", "peer", sa.PeerName)
			return
		}
		// A successor held beside the owner without a Child SA is established and
		// answers the peer's requests before the session adopts it (held_successor.go).
		if ps.handleHeldSuccessorInbound(sa, &msg, pkt, table, tr, log) {
			return
		}
		ps.handleResponderInbound(sa, &msg, pkt, tr, log)
		return
	}

	// runInitiator's handshake loop waits on its retransmit timer. The switch below
	// may move the handshake on (an IKE_AUTH response establishes the SA, a refusal
	// kills it), so the loop is woken to read the state now (awaitHandshake). The
	// wake is deferred so it follows the state the handler wrote.
	if ps := lookupPeerSession(sa.PeerName); ps != nil {
		defer ps.wakeHandshake()
	}

	switch sa.State {
	case StateSAInitSent:
		if msg.Header.ExchangeType == wire.ExchangeIKESAInit &&
			msg.Header.Flags&wire.FlagResponse != 0 {
			handleSAInitResponse(sa, &msg, pkt.Data, table, tr, pkt.RemoteAddr, log)
		}
	case StateAuthSent:
		if msg.Header.ExchangeType == wire.ExchangeIKEAuth &&
			msg.Header.Flags&wire.FlagResponse != 0 {
			handleAuthResponse(sa, &msg, pkt.Data, table, tr, log)
			// StateEstablished is reached only after verifyRemoteAuth accepted the
			// responder's AUTH, so this observation is corroborated by an
			// authenticated message. RFC 7296 Section 2.23 names that trigger: a
			// packet "whose integrity protection validates". It is the initiator's
			// first authenticated sight of where the peer really answers from, which
			// under a NAT is neither the configured address nor port.
			//
			// The state IS the authentication signal here. That coupling is
			// deliberate. handleAuthResponse establishes the SA at exactly one place,
			// and only after the AUTH check. Moving the establish out of that path
			// breaks this, so keep the two together.
			if sa.State == StateEstablished {
				sa.adoptAuthenticatedEndpoint(pkt.RemoteAddr, pkt.NATT, log)
				sa.recordMobikeLocal(pkt.LocalAddr)
			}
		}
	case StateEAPInProgress:
		// RFC 7296 Section 2.16: EAP exchange rounds within IKE_AUTH.
		if msg.Header.ExchangeType == wire.ExchangeIKEAuth &&
			msg.Header.Flags&wire.FlagResponse != 0 {
			handleEAPResponse(sa, &msg, pkt.Data, tr, log)
		}
	case StateEstablished:
		// handleOwnedInbound processes every post-establishment message on the owner
		// loop, and nothing else does. That loop owns sa.SKKeys and the cached
		// response, so a handler here would write owner state from the shared
		// dispatch goroutine. This arm is reached only before maintainSA adopts the
		// SA. RFC 7296 Section 2.1 makes the peer retransmit, and the retransmission
		// reaches the owner loop.
		log.Debug("ike: established-SA packet arrived before the owner loop adopted it, dropping",
			"peer", sa.PeerName, "exchange", msg.Header.ExchangeType)
	case StateIdle, StateSAInitReceived, StateAuthReceived, StateDead:
		log.Debug("ike: message in unexpected state", "state", sa.State)
	default:
		panic("BUG: unknown IKE SA state in inbound dispatch")
	}
}

// handleSAInitResponse processes an IKE_SA_INIT response for an initiator.
func handleSAInitResponse(
	sa *SA,
	msg *wire.Message,
	rawMsg []byte,
	table *SATable,
	tr *transport.UDPTransport,
	// The observed source of the IKE_SA_INIT response is deliberately NOT read. That
	// message is UNAUTHENTICATED, and RFC 7296 Section 2.23 lets an endpoint move only
	// on a packet "whose integrity protection validates". The initiator adopts an
	// endpoint one exchange later, from the IKE_AUTH response (handleInbound).
	_ *net.UDPAddr,
	log *slog.Logger,
) {
	copy(sa.ResponderSPI[:], msg.Header.ResponderSPI[:])
	sa.ResponderSAInitMsg = make([]byte, len(rawMsg))
	copy(sa.ResponderSAInitMsg, rawMsg)

	// Update table key now that we know the responder SPI.
	table.UpdateKey([8]byte{}, sa.ResponderSPI, sa)

	var remoteSA *wire.PayloadSA
	var remoteKE *wire.PayloadKE
	var remoteNonce *wire.PayloadNonce

	// A retry cause is RECORDED here and acted on after the loop, never inside it. A
	// message may legally carry several notifies, and acting mid-loop would let payload
	// order decide which cause wins. RFC 7296 Section 2.6.1's shorter exchange shows
	// COOKIE and INVALID_KE_PAYLOAD in the same exchange, so the precedence has to be
	// explicit: COOKIE first, because a cookie challenge means the responder committed
	// no state and never evaluated the KE payload at all.
	retryFor := retryCauseNone
	var retryData []byte

	for _, pe := range msg.Payloads {
		switch p := pe.Payload.(type) {
		case *wire.PayloadSA:
			remoteSA = p
		case *wire.PayloadKE:
			remoteKE = p
		case *wire.PayloadNonce:
			remoteNonce = p
		case *wire.PayloadNotify:
			if p.NotifyMsgType == wire.NotifyNoProposalChosen {
				log.Warn("ike: remote sent NO_PROPOSAL_CHOSEN", "peer", sa.PeerName)
				sa.State = StateDead
				return
			}
			// RFC 7296 Section 2.6 MUST: "If the IKE_SA_INIT response includes the
			// COOKIE notification, the initiator MUST then retry the IKE_SA_INIT
			// request, and include the COOKIE notification containing the received
			// data as the first payload, and all other payloads unchanged."
			if p.NotifyMsgType == wire.NotifyCookie {
				retryFor = retryCookie
				retryData = p.NotificationData
			}
			// RFC 7296 Section 1.2 MUST: "If the initiator guesses wrong, the
			// responder will respond with a Notify payload of type
			// INVALID_KE_PAYLOAD indicating the selected group. In this case, the
			// initiator MUST retry the IKE_SA_INIT with the corrected Diffie-Hellman
			// group."
			if p.NotifyMsgType == wire.NotifyInvalidKEPayload && retryFor == retryCauseNone {
				retryFor = retryInvalidKE
				retryData = p.NotificationData
			}
			if p.NotifyMsgType == wire.NotifySignatureHashAlgorithms {
				sa.RemoteHashAlgos = parseHashAlgoNotify(p.NotificationData)
			}
			// RFC 4739 Section 2.1: the responder announces support in its IKE_SA_INIT
			// response, and buildAuthRequest asks for a second local round only when it
			// did. Section 3.1's zero Protocol ID, SPI Size and data bind the sender, so
			// the fields are not judged here, as strongSwan does not judge them.
			if p.NotifyMsgType == wire.NotifyMultipleAuthSupported {
				sa.peerMultipleAuth = true
			}
			// RFC 7296 Section 2.23: check NAT detection notify payloads.
			// SOURCE_IP from responder: hash of responder's own address.
			// Mismatch means responder is behind NAT.
			// RFC 7296 Section 2.23 MUST: the initiator, on a mismatch,
			// "MUST tunnel all future IKE and ESP packets associated with this IKE SA over UDP port 4500".
			// floatToNATTPort takes that decision once. Every later sender reads it
			// through sa.sendPath, so the IKE_AUTH below and the whole established
			// lifetime leave from 4500.
			if p.NotifyMsgType == wire.NotifyNATDetectionSourceIP {
				// The address this cycle dialed, resolved from a name when the
				// remote-address leaf holds one (cycleRemoteAddress).
				remoteIP := cycleRemoteAddress(sa)
				if remoteIP != nil {
					expected := transport.NATDetectionHash(sa.InitiatorSPI, sa.ResponderSPI, remoteIP, transport.IKEPort)
					if !natHashEqual(p.NotificationData, expected) {
						sa.NATDetected = true
						// The hash the RESPONDER computed over its own address does not
						// match the address this node dials, so the responder's address was
						// translated on the way here: the PEER is behind the NAT. RFC 7296
						// Section 2.23.1 needs that side separately from NATDetected: "If
						// the server is behind a NAT, substitute the IP address in the TSr
						// entries with the remote address of the IKE SA."
						sa.PeerBehindNAT = true
						sa.floatToNATTPort()
					}
				}
			}
			// DESTINATION_IP from responder: hash of us as the responder sees us.
			// Mismatch means our address was translated (we are behind NAT). RFC 7296
			// Section 2.23.1 reads this side on its own too: "If the client is behind a
			// NAT, substitute the IP address in the TSi entries with the local address of
			// the IKE SA."
			if p.NotifyMsgType == wire.NotifyNATDetectionDestIP {
				localIP := cycleLocalAddress(sa)
				if localIP != nil {
					expected := transport.NATDetectionHash(sa.InitiatorSPI, sa.ResponderSPI, localIP, transport.IKEPort)
					if !natHashEqual(p.NotificationData, expected) {
						sa.NATDetected = true
						sa.BehindNAT = true
						sa.floatToNATTPort()
					}
				}
			}
		}
	}

	// The retry runs BEFORE the completeness gate below, because a notify-only response
	// carries no SA, KE or Nonce by design. RFC 7296 Section 2.21.1 names both notifies
	// as ones that "may lead to a subsequent successful exchange", and retrySAInit
	// bounds how many times this node acts on an unauthenticated one.
	if retryFor != retryCauseNone {
		retrySAInit(sa, retryFor, retryData, table, tr, log)
		return
	}

	if remoteSA == nil || remoteKE == nil || remoteNonce == nil {
		log.Warn("ike: incomplete IKE_SA_INIT response", "peer", sa.PeerName)
		sa.State = StateDead
		return
	}

	// RFC 7296 Section 3.3.1: an IKE_SA_INIT response belongs to the initial IKE SA
	// negotiation, so its proposals MUST carry an SPI Size of zero. The exchange is what
	// makes the rule apply, and the parse layer never sees the exchange.
	if err := remoteSA.ValidateInitialSPISize(); err != nil {
		log.Warn("ike: IKE_SA_INIT response carries an SPI in its proposals",
			"peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	// RFC 7296 Section 3.3.6: "If there are multiple proposals, the responder MUST choose a
	// single proposal." An answer with several names no choice. Taking the first that
	// matches would key this SA from a suite the responder may not have picked, and the
	// exchange would then fail at IKE_AUTH with no cause to read.
	//
	// For the operator this and the offer check below are one event, an answer that selects
	// nothing ze offered, so they share one warning and the error says which.
	rejectOffer := func(err error) {
		log.Warn("ike: IKE_SA_INIT accepted offer rejected", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
	}
	if n := len(remoteSA.Proposals); n != 1 {
		rejectOffer(fmt.Errorf("%w: it carries %d", errAnswerProposalCount, n))
		return
	}

	// RFC 7296 Section 3.4: the Diffie-Hellman Group Num of the KE payload "MUST match
	// a Diffie-Hellman group specified in a proposal in the SA payload that is sent in
	// the same message", and where no proposal specifies a group "the KE payload MUST
	// NOT be present". The responder's SAr1 carries the one proposal it accepted, so a
	// KEr in any other group is a responder that answered in a group it never named.
	// Deriving a shared secret from it would key the SA under a group this node never
	// agreed to, so the exchange stops here.
	if err := remoteSA.ValidateKEGroup(remoteKE); err != nil {
		log.Warn("ike: IKE_SA_INIT response KE group disagrees with its SA payload",
			"peer", sa.PeerName, "ke-group", remoteKE.DHGroup, "error", err)
		sa.State = StateDead
		return
	}

	// RFC 7296 Section 3.3.6: the initiator checks the accepted offer against its own
	// proposals. It stops the exchange when the two disagree.
	offer, err := verifyAcceptedOffer(remoteSA, sa.IKEGroup, sa.ESPGroup)
	if err != nil {
		rejectOffer(err)
		return
	}
	chosen := offer.IKE
	sa.Proposal = chosen

	// Process DH exchange.
	sa.RemoteNonce = remoteNonce.NonceData
	sa.RemoteDHPub = remoteKE.KeyExchangeData

	sharedSecret, err := sa.LocalDH.SharedSecret(sa.RemoteDHPub)
	if err != nil {
		log.Warn("ike: DH shared secret failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	// Derive keys.
	skeyseed, err := crypto.DeriveSKEYSEED(chosen.PRF.ID, sa.LocalNonce, sa.RemoteNonce, sharedSecret)
	clear(sharedSecret)
	if err != nil {
		log.Warn("ike: SKEYSEED derivation failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	skKeys, err := crypto.DeriveSKKeys(
		chosen.PRF.ID, skeyseed,
		sa.LocalNonce, sa.RemoteNonce,
		sa.InitiatorSPI[:], sa.ResponderSPI[:],
		chosen.Encryption, chosen.Integrity,
	)
	clear(skeyseed)
	if err != nil {
		log.Warn("ike: SK key derivation failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	sa.SKKeys = skKeys
	sa.LocalDH.Clear()

	// Build and send IKE_AUTH request.
	// RFC 7296 Section 2.2: first IKE_AUTH uses message ID 1.
	sa.NextMsgID = 1
	authReq, err := buildAuthRequest(sa)
	if err != nil {
		log.Warn("ike: build IKE_AUTH failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	sa.State = StateAuthSent
	sa.LastSentMsg = authReq
	sa.RetransmitTime = time.Now().Add(retransmitBase)
	sa.RetransmitCount = 0

	// The IKE_AUTH is a REQUEST this node raises, not an answer to one, so it goes on
	// the SA's own send path. RFC 7296 Section 2.23 MUST: an initiator whose
	// NAT_DETECTION payloads did not match the outer packet
	// "MUST tunnel all future IKE and ESP packets associated with this IKE SA over UDP port 4500".
	// The payload walk above took that verdict and called floatToNATTPort, so sendRaw
	// reads the float here.
	sendRaw(sa, tr, authReq, log)
	log.Debug("ike: sent IKE_AUTH", "peer", sa.PeerName)
}

// handleAuthResponse processes an IKE_AUTH response for an initiator.
// RFC 7296 Section 2.16: if the response contains an EAP payload, the responder
// is requesting EAP authentication. The initiator verifies the server's AUTH first,
// then enters the EAP exchange loop.
func handleAuthResponse(sa *SA, msg *wire.Message, rawMsg []byte, _ *SATable, tr *transport.UDPTransport, log *slog.Logger) {
	// In the RFC 4739 second exchange only the answer to the request outstanding counts.
	// A late copy of the first response, drawn by a retransmission of the first
	// request, would otherwise be read as the answer to the second. It is dropped before
	// any decrypt and not counted: it is a known message, not a forgery.
	if sa.secondAuthExchange && msg.Header.MessageID != sa.NextMsgID {
		log.Debug("ike: IKE_AUTH response at an unexpected message id, dropped",
			"peer", sa.PeerName, "msgid", msg.Header.MessageID, "expected", sa.NextMsgID)
		return
	}

	// RFC 7296 Section 2.4: a response that does not decrypt ends nothing. The SA keeps
	// its state and its retransmission, which draws the peer's real answer again.
	innerPayloads, dropped, err := openProtected(sa, msg, rawMsg, suppressedUnauthenticatedHandshake, log)
	if dropped {
		return
	}
	// RFC 3748 Section 4: the first EAP Request is discarded, so the SA stays in
	// StateAuthSent and its IKE_AUTH retransmission draws the response again.
	if eapMessageDiscarded(err) {
		log.Warn("ike: EAP packet discarded", "peer", sa.PeerName, "error", err)
		return
	}
	// An authenticated response whose Padding, Pad Length or block alignment is wrong.
	// The second exchange keeps the SA on it and lets the retransmission of the second
	// request draw the answer again; the first exchange ends. No RFC sentence decides
	// between the two, and both are kept as they were. Only the kept SA counts the
	// message for the ipsec-peer-malformed-message check, which says the SA was kept;
	// in the first exchange the SA ends, and its WARN line is the record.
	if err != nil && !errors.Is(err, errInnerChain) {
		log.Warn("ike: AUTH response decryption failed", "peer", sa.PeerName, "error", err,
			"code", codeDoctorIPsecPeerMalformedMessage)
		if sa.secondAuthExchange {
			sa.countPeerMalformedMessage()
			return
		}
		sa.State = StateDead
		return
	}
	if err != nil {
		log.Warn("ike: AUTH response inner payload parse failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	if sa.PeerCfg.ProhibitNAT && sa.NATDetected {
		log.Warn("ike: NAT traversal is prohibited for this peer", "peer", sa.PeerName)
		sa.State = StateDead
		return
	}
	if notifyOf(innerPayloads, wire.NotifyUnexpectedNATDetected) != nil {
		// RFC 4555 Section 3.9 retries from IKE_SA_INIT, not by accepting
		// other successful payloads beside the path rejection.
		log.Warn("ike: peer rejected NAT on the authentication path", "peer", sa.PeerName)
		sa.State = StateDead
		return
	}

	// RFC 7296 Section 3.10.1 MUST: an error notify type this implementation does not
	// recognize, arriving in a response, means "the corresponding request has failed
	// entirely". The IKE_AUTH request is that request, so the exchange ends here rather
	// than continuing into an AUTH verification the response was never going to satisfy.
	if err := failIfUnrecognizedErrorNotify(innerPayloads, sa.PeerName, log); err != nil {
		sa.State = StateDead
		return
	}
	// RFC 7296 Section 3.10.1: every other unrecognized notify is ignored, and logged.
	logIgnoredNotifies(innerPayloads, sa.PeerName, true, log)

	// RFC 7296 Section 2.5 says: implementations MUST NOT reject as invalid a message
	// with those payloads in any other order.
	// Section 1.7 removed the earlier allowance to do so.
	// The walk below therefore only COLLECTS.
	// AUTH verification reads the identification and certificate payloads.
	// A verification call inside the walk refuses a peer that sent AUTH before IDr.
	// handleAuthRequest (responder.go) has the same shape for the same reason.
	var authPayload *wire.PayloadAUTH
	var eapPayload *wire.PayloadEAP
	var childOffer *wire.PayloadSA
	var certPayloads []*wire.PayloadCERT
	var setWindowSize *wire.PayloadNotify
	var respTSi, respTSr *wire.PayloadTS
	var idr *wire.PayloadID
	transportAccepted := false
	for _, pe := range innerPayloads {
		switch p := pe.Payload.(type) {
		case *wire.PayloadNotify:
			if p.NotifyMsgType == wire.NotifyAuthenticationFailed {
				log.Warn("ike: remote sent AUTHENTICATION_FAILED", "peer", sa.PeerName)
				sa.State = StateDead
				return
			}
			// RFC 7296 Section 1.3.1 MUST: a responder that accepts a transport-mode
			// request answers with USE_TRANSPORT_MODE. Its ABSENCE is the decline, and
			// recordInitiatorTransportMode below decides what a decline costs.
			if p.NotifyMsgType == wire.NotifyUseTransportMode {
				transportAccepted = true
			}
			// RFC 7296 Section 2.3: the peer states how many outstanding requests it
			// keeps. IKE_AUTH is the read point, because "The window size is always one
			// until the initial exchanges complete".
			if p.NotifyMsgType == wire.NotifySetWindowSize {
				setWindowSize = p
			}
		case *wire.PayloadID:
			if p.IDPayloadType == wire.PayloadTypeIDr {
				idr = p
			}
		case *wire.PayloadAUTH:
			authPayload = p
		case *wire.PayloadCERT:
			if acceptedCertEncoding(sa, p) {
				certPayloads = append(certPayloads, p)
			}
		case *wire.PayloadEAP:
			eapPayload = p
		case *wire.PayloadSA:
			childOffer = p
		case *wire.PayloadTS:
			switch p.TSPayloadType {
			case wire.PayloadTypeTSi:
				respTSi = p
			case wire.PayloadTypeTSr:
				respTSr = p
			}
		}
	}
	if err := storeRemoteCerts(sa, certPayloads, log); err != nil {
		if errors.Is(err, errCertURLPending) {
			// The lookup runs on a worker, not on this goroutine. This one is the shared
			// dispatch goroutine while no owner loop has adopted the handshake yet
			// (certurl.go).
			//
			// The response is dropped and the SA is left ALIVE. The retransmit loop in
			// runInitiator sends the IKE_AUTH request again, and its answer finds the
			// object cached.
			log.Debug("ike: hash-and-url lookup pending, dropping the AUTH response",
				"peer", sa.PeerName)
			return
		}
		log.Warn("ike: peer certificate chain refused", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	if err := recordPeerWindowSize(sa, setWindowSize); err != nil {
		log.Warn("ike: peer SET_WINDOW_SIZE refused", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	announced := notifyOf(innerPayloads, wire.NotifyAnotherAuthFollows) != nil
	if sa.secondAuthExchange {
		// RFC 7296 Section 2.21.2: the responder's first round verified, so an error
		// found now goes out in a separate INFORMATIONAL before the SA ends.
		if err := verifySecondExchangeRound(sa, idr, authPayload, announced, log); err != nil {
			log.Warn("ike: second IKE_AUTH response refused", "peer", sa.PeerName, "error", err)
			sendIKESATeardown(sa, tr, wire.NotifyAuthenticationFailed, log)
			sa.State = StateDead
			return
		}
	} else {
		if idr != nil {
			sa.RemoteIDPayload = idr
		}
		if authPayload == nil {
			log.Warn("ike: AUTH response missing AUTH payload", "peer", sa.PeerName)
			sa.State = StateDead
			return
		}
		if err := verifyRemoteAuth(sa, authPayload); err != nil {
			log.Warn("ike: remote AUTH verification failed", "peer", sa.PeerName, "error", err)
			sa.State = StateDead
			return
		}
		// RFC 4739 Section 2.1: "The IKE_AUTH phase is considered successful only if
		// all the individual authentication exchanges complete successfully." The
		// responder's round verified, and the notification says whether it has another.
		if err := sa.settleAnotherAuth(announced); err != nil {
			log.Warn("ike: IKE_AUTH response refused", "peer", sa.PeerName, "error", err)
			sendIKESATeardown(sa, tr, wire.NotifyAuthenticationFailed, log)
			sa.State = StateDead
			return
		}
		// A second exchange follows: the responder announced a round, or this side
		// runs one. Its final response answers the Child SA, so nothing below runs yet.
		if eapPayload == nil && sa.moreAuthRounds() {
			continueInitiatorAuth(sa, tr, log)
			return
		}
	}

	// The AUTH verified, so the response is an authentication success even when it
	// carries no Child SA, and the SA establishes below with none. runEstablished then
	// keeps it and creates the Child SA later with CREATE_CHILD_SA. An EAP round carries
	// no SAr2 by design, so it is judged only on a response without an EAP payload. A
	// response with neither SAr2 nor an error notify is read the same way.
	//
	// RFC 7296 Section 2.21.2: "If authentication has succeeded in the IKE_AUTH exchange,
	// the IKE SA is established; however, establishing the Child SA or requesting
	// configuration information may still fail. This failure does not automatically
	// cause the IKE SA to be deleted." And: "the initiator MUST NOT fail the
	// authentication because of this."
	if eapPayload == nil && childOffer == nil {
		sa.IKEAuthChildless = true
		if refusal := firstErrorNotify(innerPayloads); refusal != nil {
			log.Warn("ike: peer authenticated and refused the Child SA, keeping the IKE SA",
				"peer", sa.PeerName, "notify", wire.NotifyTypeName(refusal.NotifyMsgType),
				"retry-after", childCreateFirst, "fix", childRefusedFixInitiator)
		} else {
			log.Warn("ike: peer authenticated and answered with no Child SA, keeping the IKE SA",
				"peer", sa.PeerName, "retry-after", childCreateFirst, "fix", childRefusedFixInitiator)
		}
	}

	// The mode and the selectors the responder answered with are adopted HERE, after
	// verifyRemoteAuth, so an unauthenticated message can neither tear this SA down nor
	// choose the traffic it protects (transport_mode.go).
	//
	// The AUTH above has already verified, so this SA is AUTHENTICATED and RFC 7296
	// Section 2.21.2 applies: an error the initiator finds while processing the response
	// is reported in a separate INFORMATIONAL, and neither error below is in the closed
	// set that deletes an SA without a Delete payload. Both therefore SEND before dying.
	if ok, notify := adoptAuthResponseNegotiation(sa, transportAccepted, childOffer != nil, respTSi, respTSr, log); !ok {
		sendIKESATeardown(sa, tr, notify, log)
		sa.State = StateDead
		return
	}

	// RFC 7296 Section 3.3.6: the initiator checks the accepted Child SA offer against
	// the ESP proposals it sent. It stops the exchange when the two disagree. An EAP
	// round carries no SAr2, so the check runs on the response that holds one.
	if childOffer != nil {
		offer, err := verifyAcceptedOffer(childOffer, sa.IKEGroup, sa.ESPGroup)
		// ze offers no Diffie-Hellman group in IKE_AUTH, so an answer that names one is
		// not consistent with any of its proposals. RFC 7296 Section 3.3.6
		if err == nil {
			err = checkAnsweredDHGroup(childOffer, dhGroupNone)
		}
		if err != nil {
			log.Warn("ike: IKE_AUTH accepted offer rejected", "peer", sa.PeerName, "error", err)
			// Same Section 2.21.2 obligation as the negotiation teardown above. The
			// responder accepted an offer ze never made, so NO_PROPOSAL_CHOSEN names it.
			sendIKESATeardown(sa, tr, wire.NotifyNoProposalChosen, log)
			sa.State = StateDead
			return
		}
		// The accepted proposal keys the Child SA, so the SA's ESP group narrows to it
		// here. RFC 7296 Section 3.3.6 lets the responder "select a single complete set
		// of parameters from the offers". wireESPOffer put EVERY configured
		// proposal on the wire, so the set it selected is not always the first.
		//
		// Without this, the check above passes for a peer that accepted the second
		// proposal. initiatorFirstChildSA (child.go) then keys from the first. The
		// tunnel comes up, and the peer drops every ESP packet it carries.
		//
		// selectResponderESP (responder.go) narrows the same field on the responder
		// side. Three sites read the narrowed group after this. They are the first
		// Child SA, the CREATE_CHILD_SA offer of each later rekey, and the
		// accepted-offer check of its response.
		sa.ESPGroup.Proposals = []ipsec.ESPProposal{offer.ESPConfig}
		// RFC 4303 Section 2.2.1: negotiated ESN derives strictly from the verified SAr2.
		sa.ChildESN = offer.ESPESN

		// RFC 4303 Section 2.1: "The SPI value of zero (0) is reserved for local,
		// implementation-specific use and MUST NOT be sent on the wire."
		// SAr2's SPI is the one every ESP packet ze sends on this Child SA carries,
		// so a 0 there is refused. Replacing it with a number of ze's own would key
		// an outbound SA the peer never allocated.
		//
		// The answer names one proposal (RFC 7296 Section 3.3.6), so its SPI is the SPI
		// of the proposal checked above.
		outSPI, err := answeredESPSPI(childOffer)
		if err != nil {
			log.Warn("ike: IKE_AUTH SAr2 refused", "peer", sa.PeerName, "error", err)
			sendIKESATeardown(sa, tr, wire.NotifyInvalidSyntax, log)
			sa.State = StateDead
			return
		}
		if outSPI == 0 {
			log.Warn("ike: IKE_AUTH SAr2 refused: ESP SPI 0 is reserved", "peer", sa.PeerName)
			sendIKESATeardown(sa, tr, wire.NotifyInvalidSyntax, log)
			sa.State = StateDead
			return
		}
		sa.ChildOutboundSPI = outSPI
	}
	if childOffer != nil {
		sa.acceptMobikeOffer(innerPayloads)
	}

	// RFC 7296 Section 2.16: EAP payload present means the responder requests EAP.
	if eapPayload != nil {
		startEAPExchange(sa, eapPayload, tr, log)
		return
	}

	sa.State = StateEstablished
	sa.EstablishedAt = time.Now()
	// RFC 7296 §2.2: advance past the IKE_AUTH (or final EAP) message ID so the
	// first post-establishment exchange (rekey, DPD, Delete) uses the next free
	// ID. Until now NextMsgID held the last-used value; without this the first
	// CREATE_CHILD_SA reused the IKE_AUTH ID and the peer rejected it
	// (INVALID_MESSAGE_ID / "expected N, ignored").
	sa.advanceMsgID()
}

// startEAPExchange initializes the EAP peer session and processes the first EAP request.
// RFC 7296 Section 2.16: server AUTH is already verified before this is called.
func startEAPExchange(sa *SA, eapPayload *wire.PayloadEAP, tr *transport.UDPTransport, log *slog.Logger) {
	identity := sa.PeerCfg.Auth.LocalID
	if identity == "" {
		identity = sa.PeerName
	}

	// eapMethodType (eap_auth.go) is the one declaration of which method a mode
	// selects, and ipsec.IsEAPPasswordMode (ipsec/validate.go) is the one
	// declaration of which modes carry a password. The first arm below asks the
	// METHOD, because EAP-TLS is the one method that needs its own constructor: it
	// carries a TLS configuration the other methods have no field for.
	methodType, isEAP := eapMethodType(sa.PeerCfg.Auth.Mode)
	if !isEAP {
		log.Warn("ike: server sent EAP but auth mode is not EAP", "peer", sa.PeerName)
		sa.State = StateDead
		return
	}

	var ps *eap.PeerSession
	switch {
	case methodType == eap.TypeTLS:
		tlsCfg := buildPeerTLSConfig(sa, log)
		if tlsCfg == nil {
			sa.State = StateDead
			return
		}
		ps = eap.NewPeerSessionTLS(identity, tlsCfg)
	case ipsec.IsEAPPasswordMode(sa.PeerCfg.Auth.Mode):
		// A password method takes the one shared secret the operator configured.
		ps = eap.NewPeerSession(methodType, identity, sa.PeerCfg.Auth.PSK)
	default:
		// Unreachable while eapMethodType and ipsec.IsEAPPasswordMode answer for
		// the same modes. It is written rather than folded into the password arm
		// so that a method added to eapMethodType alone fails loudly here, instead
		// of being handed to a constructor that cannot carry what it needs.
		log.Warn("ike: no EAP peer session exists for the configured method",
			"peer", sa.PeerName, "mode", sa.PeerCfg.Auth.Mode.String(), "type", methodType)
		sa.State = StateDead
		return
	}
	sa.EAPSession = ps

	parsed := wireEAPToPacket(eapPayload)
	result := ps.Process(parsed)
	if result.Err != nil {
		log.Warn("ike: EAP process failed", "peer", sa.PeerName, "error", result.Err)
		sa.State = StateDead
		return
	}

	// RFC 3748 Section 4.2 makes the peer drop a Success the method conversation
	// does not permit yet, and the first packet of an EAP exchange never permits
	// one. The exchange proceeds as if the packet had not arrived, so the SA goes
	// to StateEAPInProgress below and waits for the authenticator's next packet.
	if result.Discarded {
		log.Warn("ike: EAP packet discarded", "peer", sa.PeerName, "code", parsed.Code, "type", parsed.Type)
	}

	if result.Response != nil {
		sa.advanceMsgID()
		sendEAPResponsePacket(sa, result.Response, tr, log)
	}

	sa.State = StateEAPInProgress
	sa.RetransmitTime = time.Now().Add(retransmitMax)
	sa.RetransmitCount = 0
	log.Debug("ike: EAP exchange started", "peer", sa.PeerName)
}

// handleEAPResponse processes an IKE_AUTH response during an active EAP exchange.
func handleEAPResponse(sa *SA, msg *wire.Message, rawMsg []byte, tr *transport.UDPTransport, log *slog.Logger) {
	// RFC 7296 Section 2.4: an EAP round that does not decrypt ends nothing, so the
	// authenticator's genuine round still finds the exchange where it left it.
	innerPayloads, dropped, err := openProtected(sa, msg, rawMsg, suppressedUnauthenticatedHandshake, log)
	if dropped {
		return
	}
	// RFC 3748 Section 4: the EAP Request is discarded, so the SA stays in
	// StateEAPInProgress and waits for the authenticator's next packet.
	if eapMessageDiscarded(err) {
		log.Warn("ike: EAP packet discarded", "peer", sa.PeerName, "error", err)
		return
	}
	// Authenticated, so the payloads are the peer's own and the handshake ends, on a
	// wrong Padding or Pad Length as on a chain that does not parse.
	if err != nil {
		log.Warn("ike: EAP response inner parse failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	var eapPayload *wire.PayloadEAP
	for _, pe := range innerPayloads {
		if p, ok := pe.Payload.(*wire.PayloadEAP); ok {
			eapPayload = p
		}
	}
	if eapPayload == nil {
		log.Warn("ike: EAP response missing EAP payload", "peer", sa.PeerName)
		sa.State = StateDead
		return
	}

	ps, ok := sa.EAPSession.(*eap.PeerSession)
	if !ok || ps == nil {
		log.Warn("ike: no EAP peer session", "peer", sa.PeerName)
		sa.State = StateDead
		return
	}

	parsed := wireEAPToPacket(eapPayload)
	log.Debug("ike: EAP received", "peer", sa.PeerName, "code", parsed.Code, "type", parsed.Type, "id", parsed.Identifier)
	result := ps.Process(parsed)
	if result.Err != nil {
		log.Warn("ike: EAP failed", "peer", sa.PeerName, "error", result.Err)
		sa.State = StateDead
		return
	}

	if result.Done {
		// RFC 7296 Section 2.16: EAP succeeded, send AUTH derived from MSK.
		sa.EAPMSK = result.MSK
		recordEAPTLSAuthentication(sa, ps.Resumed(), ps.ServerID(), log)
		sa.advanceMsgID()
		authMsg, err := buildEAPAuthMessage(sa)
		if err != nil {
			log.Warn("ike: build EAP AUTH failed", "peer", sa.PeerName, "error", err)
			sa.State = StateDead
			return
		}
		sa.LastSentMsg = authMsg
		sa.State = StateAuthSent
		sa.RetransmitTime = time.Now().Add(retransmitBase)
		sa.RetransmitCount = 0

		// A request this node raises, so it uses the SA's own send path.
		sendRaw(sa, tr, authMsg, log)
		log.Debug("ike: EAP success, sent AUTH from MSK", "peer", sa.PeerName)
		return
	}

	// A packet RFC 3748 Section 4.2 or Section 4 made the peer drop. It is named
	// here and nowhere else: the silence the RFC asks for is silence toward the
	// authenticator, and an operator whose peer is being fed forged EAP-Success
	// packets learns it from this line. The SA is left alone, so it stays in
	// StateEAPInProgress and waits for the authenticator's next packet.
	// RFC 3748 Section 4: "Since EAP only defines Codes 1-4, EAP packets with other codes
	// MUST be silently discarded by both authenticators and peers."
	if result.Discarded {
		log.Warn("ike: EAP packet discarded", "peer", sa.PeerName, "code", parsed.Code, "type", parsed.Type, "id", parsed.Identifier)
		return
	}

	// RFC 3748 Section 5.2: "The peer SHOULD display this message to the user or
	// log it if it cannot be displayed." A daemon has no user to display it to,
	// so the log line IS the display, and it is written once for each
	// Notification Request. The Notification Response goes out below on the same
	// round, because Section 5.2 owes both.
	//
	// The message is unauthenticated and chosen by whoever sent the packet, which
	// is why it is passed as a slog VALUE: it is never built into the format
	// string, a path or a command.
	if result.Notified {
		log.Info("ike: EAP notification from the authenticator", "peer", sa.PeerName, "message", result.Notification)
	}

	// RFC 9190 Section 2.5: an EAP-TLS 1.3 authenticator sends an encrypted TLS
	// record carrying application data 0x00 as its protected success result
	// indication. Ze REQUIRES it on TLS 1.3, and the refusal arrives as an Err
	// rather than here (PeerSession.requireSuccessIndication,
	// internal/core/eap/peer_indication.go), so this line reports the octets an
	// accepted exchange carried. The octets are chosen by the authenticator, so
	// they are logged as a value.
	if len(result.Indication) > 0 {
		log.Debug("ike: EAP-TLS protected success indication received",
			"peer", sa.PeerName, "data", hex.EncodeToString(result.Indication))
	}

	if result.Response != nil {
		sa.advanceMsgID()
		sendEAPResponsePacket(sa, result.Response, tr, log)
	}

	sa.RetransmitTime = time.Now().Add(retransmitMax)
	sa.RetransmitCount = 0
}

// sendEAPResponsePacket builds and sends an encrypted IKE_AUTH message containing an EAP response.
func sendEAPResponsePacket(sa *SA, resp *eap.Packet, tr *transport.UDPTransport, log *slog.Logger) {
	eapData := resp.Encode()
	log.Debug("ike: sending EAP response", "peer", sa.PeerName, "code", resp.Code, "type", resp.Type, "msgID", sa.NextMsgID)
	msg, err := buildEAPResponse(sa, eapData)
	if err != nil {
		log.Warn("ike: build EAP response failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	sa.LastSentMsg = msg
	// An EAP response is carried in an IKE_AUTH REQUEST the initiator raises, so it
	// uses the SA's own send path (RFC 7296 Section 2.16).
	sendRaw(sa, tr, msg, log)
}

// retransmitBackoff computes the delay for retransmission attempt n.
// RFC 7296 Section 2.1: exponential backoff capped at retransmitMax.
func retransmitBackoff(attempt int) time.Duration {
	if attempt <= 0 {
		return retransmitBase
	}
	shift := min(attempt-1, 7)
	d := retransmitBase * time.Duration(1<<uint(shift))
	if d > retransmitMax {
		return retransmitMax
	}
	return d
}

// buildPeerTLSConfig loads client certificate material from the PKI store for EAP-TLS.
func buildPeerTLSConfig(sa *SA, log *slog.Logger) *eap.PeerTLSConfig {
	certName := sa.PeerCfg.Auth.Certificate
	if certName == "" {
		log.Warn("ike: EAP-TLS requires a client certificate", "peer", sa.PeerName)
		return nil
	}
	entry := pki.GetCertificate(certName)
	if entry == nil {
		log.Warn("ike: client certificate not found in PKI store", "peer", sa.PeerName, "cert", certName)
		return nil
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: entry.Raw})
	if entry.PrivateKey == nil {
		log.Warn("ike: client certificate has no private key", "peer", sa.PeerName, "cert", certName)
		return nil
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(entry.PrivateKey)
	if err != nil {
		log.Warn("ike: marshal client private key failed", "peer", sa.PeerName, "error", err)
		return nil
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})

	cfg := &eap.PeerTLSConfig{
		CertPEM: certPEM,
		KeyPEM:  keyPEM,
	}

	// RFC 5216 Section 5.3: "The EAP-TLS peer SHOULD support validating the
	// server certificate using RFC 3280 [RFC3280] compliant path validation."
	// Ze makes that validation mandatory, and EAP carries no server hostname,
	// so the configured CA is the peer's ONLY way
	// to validate the authenticator. Without it the TLS client would accept any
	// certificate (peer.go startTLSClient attaches VerifyPeerCertificate only when
	// a trust anchor is present), so a missing or unresolvable CA fails the session
	// here rather than silently downgrading to no verification.
	caName := sa.PeerCfg.Auth.CACertificate
	if caName == "" {
		log.Warn("ike: EAP-TLS requires a ca-certificate to validate the authenticator", "peer", sa.PeerName)
		return nil
	}
	ca := pki.GetCA(caName)
	if ca == nil {
		log.Warn("ike: EAP-TLS ca-certificate not found in PKI store", "peer", sa.PeerName, "ca", caName)
		return nil
	}
	cfg.CACertPEM = pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: ca.Raw})

	// RFC 9190 Section 5.4 binds the EAP-TLS peer as well as the server, so the
	// lists this CA published are what the peer checks the authenticator's chain
	// against. A CA holding none leaves the answer nil, and the peer then
	// refuses a TLS 1.3 authenticator rather than trusting a chain whose
	// revocation status nobody read (eap.checkChainRevocation).
	cfg.CRLPEM = ca.CRLPEM()

	// RFC 9190 Section 5.4 makes a peer that USES Certificate Status Requests
	// refuse any CertificateEntry except the trust anchor that carries no valid
	// CertificateStatus. The operator's certificate-status-request leaf is what
	// makes ze such a peer, so the leaf decides whether that MUST binds here
	// (eap.checkStapledChainStatus).
	cfg.CertificateStatusRequest = sa.PeerCfg.Auth.CertificateStatusRequest

	// RFC 9190 Section 2.1.3: "It is up to the EAP-TLS peer to use resumption."
	// The store carries the operator's answer and the tickets this peering has
	// been issued, so a ticket an earlier authentication stored is offered here
	// (eap.PeerTLSConfig.Resumption).
	//
	// An SA that reached here with no store is a wiring defect, never an
	// operator error. It is refused rather than silently running a full
	// handshake forever, which is the shape a feature loses when nothing tells
	// the operator it is off (ai/rules/principles.md).
	if sa.Resumption == nil {
		log.Warn("ike: EAP-TLS peer has no session resumption state", "peer", sa.PeerName)
		return nil
	}
	cfg.Resumption = sa.Resumption
	// RFC 5216 Section 5.3 / RFC 2818 Section 3.1: an EAP-TLS peer MUST verify
	// the server certificate identity against the configured server-identity or
	// an unambiguous multi-label FQDN remote-address. Config validation refuses
	// an unconstrained peer at commit, validate, and reload; this check is the
	// runtime fail-closed backstop for a daemon started from an unvalidated file.
	serverID := sa.PeerCfg.EffectiveEAPTLSServerIdentity()
	if serverID == "" {
		log.Warn("ike: EAP-TLS peer has no server-identity or unambiguous FQDN remote-address; refusing handshake (RFC 5216 Section 5.3)",
			"peer", sa.PeerName,
			"code", codeDoctorIPsecEAPTLSIdentity,
			"fix", "set vpn ipsec site-to-site peer "+sa.PeerName+" authentication server-identity <hostname-or-ip>",
		)
		return nil
	}
	cfg.ServerIdentity = serverID

	return cfg
}

// wireEAPToPacket converts a wire.PayloadEAP to an eap.Packet without allocation.
func wireEAPToPacket(p *wire.PayloadEAP) *eap.Packet {
	pkt := &eap.Packet{
		Code:       p.Code,
		Identifier: p.Identifier,
	}
	if len(p.EAPData) > 0 {
		pkt.Type = p.EAPData[0]
		if len(p.EAPData) > 1 {
			pkt.TypeData = p.EAPData[1:]
		}
	}
	return pkt
}
