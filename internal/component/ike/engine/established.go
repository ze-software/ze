// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- established SA lifecycle
// RFC: standards/rfc/short/rfc7296.md -- Child SA, DPD, rekeying after IKE_AUTH

package engine

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/ze"
)

// runEstablished handles the post-IKE_AUTH lifecycle: child SA, DPD, rekey.
func (ps *PeerSession) runEstablished(
	sa *SA,
	peer ipsec.SiteToSitePeer,
	ikeGroup ipsec.IKEGroup,
	table *SATable,
	tr *transport.UDPTransport,
	bus ze.EventBus,
	log *slog.Logger,
) error {
	dp := dataplane.Get()

	// Drain any stale supersede token left by a previous cycle: it belongs to the SA
	// that just relinquished, not this one. Without this, a token signaled while the
	// prior owner loop was already exiting (e.g. DPD) would fire on THIS SA's first
	// select and tear it down with nothing to promote. maintainSA is the sole receiver
	// of ps.supersede, so a len>0 check guarantees the receive cannot block.
	// A token is not stale when the second slot holds a successor ready to adopt: it
	// completed while no owner loop ran (an `initiate` session's reconnect crossing the
	// gateway's reauthentication), and this SA is the replacement that loses to it.
	if len(ps.supersede) > 0 && !ps.successorReady() {
		<-ps.supersede
		log.Debug("ike: drained stale supersede token", "peer", ps.peerName)
	}

	// maintainSA now owns this exact SA: routeInbound hands established-SA packets to
	// the owner loop by SA identity (ownedSA == packet's SA). Cleared on return so a
	// reconnect handshake is handled inline again. RFC 7296 Section 2.4: a parallel
	// half-open SA of the same peer has a different identity and is never routed here.
	ps.ownedSA.Store(sa)
	defer ps.ownedSA.Store(nil)

	// RFC 7296 Section 2.12 MUST: an endpoint closing a connection forgets the keys and
	// everything that could recompute them. This function's return IS that close, for
	// every reason maintainSA can end (operator clear, peer Delete, DPD timeout,
	// lifetime, Message ID exhaustion, supersede), so one erase here covers them all.
	//
	// It reads ownedSA rather than the argument, because an IKE SA rekey swaps the loop
	// onto a replacement and stores it there. Erasing the argument would leave the SA
	// that actually finished the session holding its keys. The retired SA of that swap
	// is erased at the swap itself.
	//
	// Registered AFTER the store above, so it runs BEFORE it: defers unwind last-first.
	defer func() { ps.ownedSA.Load().forgetKeys() }()

	// The same close, for the two holders forgetKeys cannot reach. Both live on the
	// SESSION rather than on the SA, so erasing the SA above leaves either one behind,
	// and the session outlives the SA: ps.run loops runOnce on this same PeerSession
	// (reconcile.go), so what survives here is carried into the next reconnect cycle.
	//
	// ps.pendingRekey holds the Diffie-Hellman private value of a rekey this session
	// started and never got an answer to. It is exactly "something that could recompute
	// the keys" in Section 2.12's sense: the private half of the exchange that would
	// have derived the replacement SA's SKEYSEED.
	//
	// ps.pendingIKESwap holds a whole IKE SA, SK_* material included, built while
	// answering the peer's IKE-SA rekey and held make-before-break until the peer
	// deletes the old SA (RFC 7296 Section 2.8, inbound.go). A session that ends before
	// that Delete arrives keeps a keyed SA nobody will promote, and the next cycle then
	// promotes it: handleInformationalOwned swaps the loop onto ps.pendingIKESwap on
	// the peer's first IKE Delete, whichever cycle built it. Releasing it here forgets
	// its keys and empties the slot in the one call.
	//
	// Safe to touch here, and only here. Both fields are owned without a lock by the
	// maintainSA goroutine (reconcile.go), and this defer runs after maintainSA has
	// returned. Every path that ENDS an exchange normally already clears them
	// (inbound.go, serviceRekeyRetransmit); this covers the paths that end the
	// SESSION with an exchange still outstanding.
	defer func() {
		ps.pendingRekey.clear()
		ps.pendingRekey = nil
		ps.setPendingIKESwap(nil)
	}()

	// The IKE SA is kept whether or not IKE_AUTH built its Child SA. RFC 7296 Section
	// 2.21.2: "This failure does not automatically cause the IKE SA to be deleted."
	var child *ChildSA
	switch {
	case sa.IsInitiator && sa.IKEAuthChildless:
		log.Info("ike: IKE SA established with no Child SA", "peer", ps.peerName)
		// Only the IKE SA initiator asks for the Child SA later, so two Ze peers never
		// collide on it; a responder serves the peer's request (respondNewChild). The
		// creation request resolves the binding again (errChildBinding).
		ps.childCreate.start(time.Now())
	case sa.IsInitiator:
		// An initiator that cannot bind its first Child SA refuses that Child SA alone,
		// below, as it refuses one its dataplane cannot install. Only the initiator
		// resolves the binding here: a responder resolved it while answering IKE_AUTH
		// (selectAuthChildSA, responder.go), and a binding it could not resolve there
		// already answered IKE_AUTH with no Child SA. Resolving it again here ended the
		// responder's IKE SA for a Child SA cause, which RFC 7296 Section 2.21.2 does not
		// ask for, and told the peer nothing.
		ifID, bindErr := resolveIfID(&peer)
		var err error
		if bindErr != nil {
			err = fmt.Errorf("%w: %w", errChildBinding, bindErr)
		} else {
			child, err = initiatorFirstChildSA(sa, ifID, dp, log)
		}
		switch {
		case errors.Is(err, errChildEncapPort):
			// The peer answered IKE_AUTH and installed its half of the pair, and this
			// node has no port to encapsulate ESP to. Its half is deleted so the peer
			// holds no Child SA this node does not, and the IKE SA is kept as a
			// childless one that asks again on the creation schedule.
			// RFC 7296 Section 2.21.2: "This failure does not automatically cause the
			// IKE SA to be deleted."
			// RFC 3948 Section 2.1
			ps.sendDeleteESP(sa, tr, sa.ChildInboundSPI, log)
			log.Warn("ike: child SA refused, no UDP encapsulation port, deleting the pair and keeping the IKE SA",
				"peer", ps.peerName, "error", err, "fix", childResponseFixEncapPort,
				"code", codeDoctorIPsecChildInstallRefused)
			child = nil
			now := time.Now()
			ps.childCreate.start(now)
			ps.recordChildRefused(err, now)
		case errors.Is(err, errInnerSelectorConflict):
			// The peer answered IKE_AUTH and installed its half of the pair, and this
			// node refused to install a tunnel another peer's live tunnel overlaps.
			// The refusal is about this Child SA alone, so its peer half is deleted and
			// the IKE SA is kept as a childless one that asks again on the creation
			// schedule, by which time the other tunnel may be gone.
			// RFC 7296 Section 2.21.2: "This failure does not automatically cause the
			// IKE SA to be deleted."
			// RFC 3948 Section 5.1
			ps.sendDeleteESP(sa, tr, sa.ChildInboundSPI, log)
			log.Warn("ike: child SA refused, another peer holds an overlapping tunnel, deleting the pair and keeping the IKE SA",
				"peer", ps.peerName, "error", err, "fix", childResponseRefusedFix(err),
				"code", codeDoctorIPsecChildInstallRefused)
			child = nil
			now := time.Now()
			ps.childCreate.start(now)
			ps.recordChildRefused(err, now)
		case errors.Is(err, errChildInstall), errors.Is(err, errChildBinding):
			// The peer answered IKE_AUTH and installed its half of the pair, and this
			// node could not bind or install its own: a vti bind naming no XFRM
			// interface, a kernel without the transform, a container started without
			// /dev/net/tun for the ESP form receiver. Such a cause outlasts any one
			// attempt. Ending the IKE SA here re-ran the whole handshake once a second
			// for as long as the cause lasted, logging the same error each time:
			// runInitiator clears connectFailures when the IKE SA establishes, before
			// this install, so reconnectDelay answered reconnectBase on every cycle.
			//
			// The IKE SA is kept as a childless one instead, and its peer half is
			// deleted so the peer holds no Child SA this node does not. The creation
			// schedule asks again childCreateFirst from now, then waits twice as long
			// after each refusal, up to childCreateMax, logging one line per attempt.
			// The first attempt after the operator removed the cause installs the Child
			// SA with no restart: the dataplane retries what failed on each install (the
			// ESP form receiver reopens the TUN device on its first Watch), and success
			// stops the schedule, so the next refusal starts it over at childCreateFirst.
			// RFC 7296 Section 2.21.2: "This failure does not automatically cause the
			// IKE SA to be deleted."
			//
			// The refusal is recorded for the ipsec-child-install doctor check, which
			// reports it until a Child SA installs (setChildSA clears it), and the line
			// carries that check's code. A ze-espform cause (the TUN operator error
			// InstallSA wraps) takes the same code: the doctor-coverage gate reads a code only as a constant, and
			// this line reports this peer's refused Child SA, which that check reports and
			// clears; the device itself is reported under doctor-ipsec-esp-form-tun by
			// the apply that found it missing (recordESPFormTUN, apply.go).
			ps.sendDeleteESP(sa, tr, sa.ChildInboundSPI, log)
			child = nil
			now := time.Now()
			ps.childCreate.start(now)
			ps.recordChildRefused(err, now)
			log.Warn("ike: child SA refused, this node could not install it, deleting the pair and keeping the IKE SA",
				"peer", ps.peerName, "error", err, "retry-after", ps.childCreate.wait,
				"fix", childInstallRefusedFix(err), "code", codeDoctorIPsecChildInstallRefused)
		case errors.Is(err, errChildNoIKEKeys):
			// The one failure of the IKE SA itself: with no SK_* keys it can protect no
			// message, so it can neither delete the peer's half nor ask again, and
			// keeping it would keep an SA that cannot talk. Only a Ze defect reaches
			// it on an established SA.
			log.Warn("ike: IKE SA holds no keys to build its first Child SA, ending it",
				"peer", ps.peerName, "error", err, "code", diagnostic.CodeDoctorInternalDefect)
			return err
		case err != nil:
			// The peer answered IKE_AUTH and installed its half of the pair, and this
			// node could not build its own: no ESP proposal or an algorithm ze cannot
			// resolve (errChildProposal), a failed key derivation or SPI draw
			// (errChildKeying), unusable tunnel addresses (errChildAddress), or a peer
			// SPI never recorded. Each is a failure of this Child SA, not of the IKE SA.
			// Ending the IKE SA here had the effect the install arm above describes:
			// runInitiator had cleared connectFailures, so reconnectDelay answered
			// reconnectBase and the handshake and this line repeated every second.
			// RFC 7296 Section 2.21.2: "This failure does not automatically cause the
			// IKE SA to be deleted."
			//
			// The IKE SA is kept as a childless one on the creation schedule, as the
			// install arm keeps it. The peer's half is deleted when IKE_AUTH announced
			// this node's inbound SPI, the one the peer sends to.
			if sa.ChildInboundSPI != 0 {
				ps.sendDeleteESP(sa, tr, sa.ChildInboundSPI, log)
			}
			child = nil
			now := time.Now()
			ps.childCreate.start(now)
			ps.recordChildRefused(err, now)
			log.Warn("ike: child SA refused, this node could not build it, deleting the pair and keeping the IKE SA",
				"peer", ps.peerName, "error", err, "retry-after", ps.childCreate.wait,
				"fix", childInstallRefusedFix(err), "code", codeDoctorIPsecChildInstallRefused)
		default:
			ps.setChildSA(child)
		}
	default:
		// Responder: the first Child SA was already negotiated and installed during
		// handleAuthRequest (it had to answer with SAr2/TSr), so adopt it here rather
		// than creating a second one (spec-ipsec-14 R-6). Nil when IKE_AUTH refused it
		// (buildChildlessAuthResponse, responder.go).
		child = ps.getChildSA()
		if child == nil {
			log.Info("ike: IKE SA established with no Child SA", "peer", ps.peerName)
		}
	}

	if child != nil {
		ps.childCreate.stop()
	}

	// The Child SA lifetime starts when a Child SA is installed, never at IKE
	// establishment, so a childless SA carries none until one exists.
	var childLT *lifetimeState
	if child != nil {
		if child.TSRemote != nil {
			log.Debug("ike: tunnel route", "peer", ps.peerName, "ts_remote", child.TSRemote.String(), "bus_set", bus != nil)
		} else {
			log.Debug("ike: tunnel route nil tsRemote", "peer", ps.peerName)
		}
		emitChildUp(bus, ps.peerName, child, log)
		emitRouteAdd(bus, child, log)
		guardTunnelRoute(true, ps.peerName, child, log)
		// RFC 4301 Section 4.4.2.1
		childLT = newChildLifetimeState(ps.getESPGroup())
	}

	// RFC 9190 Section 5.4: "EAP-TLS peer implementations MUST also support
	// checking for certificate revocation after authentication completes and
	// network connectivity is available." RFC 5216 Section 5.4 asks the same with
	// no TLS version attached.
	//
	// IT STARTS HERE AND NOT EARLIER, and the ordering is the requirement rather
	// than a convenience. The check needs a network, and this Child SA is the
	// network the EAP-TLS exchange was run to obtain, so it cannot run inside the
	// handshake and it must not hold the Child SA up. Everything above has
	// installed the SA and announced its routes, so connectivity now exists.
	//
	// It answers nothing for a responder-role SA and for a password EAP method,
	// and the nil it returns then makes verdict() a nil channel that the loop
	// below selects on forever (startServerCertRecheck, postauth_revocation.go).
	//
	// It rides on the SA rather than on maintainSA's parameter list, so an IKE SA
	// rekey inside the loop carries it to the replacement SA (SA.certRecheck,
	// rekey.go). The stop is deferred on the check started HERE, which is the one
	// this call owns whatever the loop later does to sa.
	sa.certRecheck = startServerCertRecheck(sa, ocspClient(), log)
	defer sa.certRecheck.stop()

	// RFC 3948 Section 4
	if ka := ps.startNATKeepalive(sa, tr, transport.DefaultKeepaliveInterval, log); ka != nil {
		defer ka.Stop()
	}

	dpd := newDPDState(ikeGroup.DPD)
	ikeLT := newLifetimeState(ikeGroup.Lifetime)

	return ps.maintainSA(sa, dpd, childLT, ikeLT, ikeGroup, table, dp, tr, bus, log)
}

// startNATKeepalive starts the NAT keepalive of an SA whose IKE_SA_INIT detected a
// NAT, and returns it running. The caller MUST Stop it when the SA ends. It returns
// nil when no keepalive runs: no NAT was detected, MOBIKE owns the keepalive
// (serviceMobike sends it from the owner tick), or the SA has no path to the peer.
//
// The keepalive holds the NAT binding open, so it MUST leave from the same port
// the SA's traffic leaves from. RFC 7296 Section 2.23 puts that at 4500. A
// keepalive from port 500 refreshes a mapping no traffic uses.
//
// The destination is the SA's stored endpoint. The keepalive is self-initiated,
// so no request corroborates any observation of its own.
func (ps *PeerSession) startNATKeepalive(sa *SA, tr *transport.UDPTransport, interval time.Duration, log *slog.Logger) *transport.Keepalive {
	// RFC 3948 Section 4: "A peer SHOULD send a NAT-keepalive packet if a need for
	// it is detected according to [RFC3947] and if no other packet to the peer has
	// been sent in M seconds." The need is the NAT that NAT detection found.
	if !sa.NATDetected {
		return nil
	}
	if sa.mobike.enabled {
		return nil
	}
	out, _ := sa.sendPath(tr)
	remote := sa.remoteUDPAddr()
	if out == nil || remote == nil {
		log.Warn("ike: NAT detected but no keepalive path, the NAT binding will expire",
			"peer", ps.peerName, "local-port", sa.localPort)
		return nil
	}
	ka := transport.NewKeepalive(out, sa.localSendAddr(out), remote, interval, log)
	go ka.Run()
	log.Info("ike: NAT keepalive started", "peer", ps.peerName, "remote", remote)
	return ka
}

// maintainSA runs the DPD + rekey loop until stopped or peer dies.
func (ps *PeerSession) maintainSA(
	sa *SA,
	dpd *dpdState,
	childLT *lifetimeState,
	ikeLT *lifetimeState,
	ikeGroup ipsec.IKEGroup,
	table *SATable,
	dp dataplane.Dataplane,
	tr *transport.UDPTransport,
	bus ze.EventBus,
	log *slog.Logger,
) error {
	// RFC 7296 Section 2.8 forbids USING an SA whose lifetime has expired, and the send
	// path is what has to refuse. Publishing the deadline on the SA is what lets it:
	// the loop below notices expiry only on a tick, and a send can be reached between
	// two ticks. A nil ikeLT means no configured lifetime, and clears the deadline.
	if ikeLT != nil {
		sa.setHardExpiry(ikeLT.hardTime)
	} else {
		sa.setHardExpiry(time.Time{})
	}

	// A padded path probe still outstanding when this loop returns is answered
	// sa-failed on the way out, whatever took the SA: the request window's timeout
	// (serviceRequestWindow, then the StateDead arm below) or any other exit.
	defer ps.failPendingProbe(log)

	// RFC 7296 Section 2.21.4: the endpoint published at the top of each pass below
	// names the SA this loop answers for. Once the loop returns nothing answers for it,
	// so the endpoint is withdrawn on every exit: a stale one would let
	// establishedSessionFrom pick this session for an address no SA of it talks to,
	// until the next owner loop publishes its own.
	defer ps.saEndpoint.Store(nil)

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	// Re-announce routes periodically so the redistribute-orchestrator
	// (which subscribes asynchronously) catches routes that were emitted
	// before its subscription was active.
	routeReannounce := time.NewTicker(30 * time.Second)
	defer routeReannounce.Stop()

	// supersedeDeferred records a supersede signal that arrived while an IKE SA rekey Ze
	// started was outstanding (the supersede arm below). It is taken at the top of the
	// pass after that exchange ended, whatever its answer was.
	supersedeDeferred := false

	for {
		// RFC 7296 Section 2.21.4: the dispatch goroutine finds this session for a
		// suspicious message by the endpoint the SA uses now. Published at the top of
		// every pass, so an endpoint the last event moved is visible before this loop
		// waits again, and the rekey arm's swapped sa is published on the next pass.
		ps.publishSAEndpoint(sa)
		if supersedeDeferred && ps.pendingRekey == nil {
			supersedeDeferred = false
			// The peer may have deleted its successor while the rekey was answered
			// (handleHeldSuccessorInbound); this SA then keeps the session.
			if ps.successorReady() {
				ps.relinquishToSuccessor(sa, table, tr, dp, bus, log)
				return nil
			}
		}
		select {
		case <-ps.stopCh:
			// RFC 7296 Section 1.4: on an operator `clear` (graceful) say goodbye so the
			// peer tears its SA down at once instead of waiting for the DPD timeout. Built
			// and sent HERE, on the owner goroutine, because sendDeleteIKE mutates
			// sa.NextMsgID and reads sa.SKKeys -- state owned solely by maintainSA (A-5);
			// TerminateAllSAs runs on the RPC goroutine and must not touch it. Best-effort
			// UDP: a lost Delete falls back to the DPD self-heal path (R-4).
			if ps.graceful.Load() {
				ps.sayGoodbye(sa, tr, dp, log)
			}
			ps.cleanupChild(dp, bus, log)
			return nil
		case err := <-sa.certRecheck.verdict():
			// RFC 9190 Section 5.4: the post-authentication check found the
			// authenticator's certificate revoked, so the peer it authenticated is
			// no longer the peer it agreed to talk to. The tunnel comes down here
			// rather than at the next rekey.
			//
			// It takes the same exit the DPD timeout takes: cleanupChild removes
			// the Child SA and the non-nil return makes PeerSession.run reconnect,
			// which runs a fresh authentication that the same revoked certificate
			// will fail inside the handshake (checkChainRevocation). The error is
			// its own rather than errSADeletedByPeer, because no peer deleted
			// anything here and the log an operator reads names the reason.
			//
			// The field is read on every pass, so the rekey below, which swaps sa,
			// keeps the check that the replacement SA carries. An SA with nothing to
			// check carries nil, and verdict() then answers a nil channel this case
			// waits on forever (postauth_revocation.go).
			log.Warn("ike: closing the SA, the authenticator certificate is revoked",
				"peer", ps.peerName, "error", err)
			ps.cleanupChild(dp, bus, log)
			return errServerCertRevoked
		case <-ps.supersede:
			// RFC 7296 Section 2.4: a parallel IKE_SA_INIT authenticated (the new SA
			// reached IKE_AUTH) and its Child SA is installed in ps.pendingChild, the
			// only case finishResponderEstablish signals. Relinquish this old SA and let
			// the run loop promote the new one: runResponder for a `respond` peer, and
			// runInitiator's adoptPeerStartedSuccessor for an `initiate` peer whose
			// gateway reauthenticated (RFC 7296 Section 2.8.3). Remove only ours
			// (make-before-break, so traffic is not dropped before the new tunnel is up,
			// R-2).
			//
			// An IKE SA rekey Ze started is still unanswered: relinquishing now would
			// leave the peer holding the replacement its answer creates, which no loop
			// would read or delete. The supersede waits for that answer instead, bounded
			// by the rekey's own retransmit budget (serviceRekeyRetransmit), and is
			// taken at the top of the loop once the exchange ends: a replacement it
			// created is then deleted by relinquishToSuccessor, since the successor the
			// peer started wins (spec-home-cpe-22, "Simultaneous replacements").
			if p := ps.pendingRekey; p != nil && p.kind == rekeyIKE {
				supersedeDeferred = true
				log.Info("ike: superseded while an IKE SA rekey is outstanding, relinquishing once it is answered",
					"peer", ps.peerName, "msgid", p.messageID)
				continue
			}
			ps.relinquishToSuccessor(sa, table, tr, dp, bus, log)
			return nil
		case <-routeReannounce.C:
			if child := ps.getChildSA(); child != nil {
				emitRouteAdd(bus, child, log)
				guardTunnelRoute(true, ps.peerName, child, log)
			}
		case request := <-ps.probeRequests:
			// A padded path probe asked for by the MTU diagnostic through the
			// ikeprobe leaf. It is answered HERE, on the owner goroutine, for the
			// reason the stopCh arm builds its Delete here: a probe is built under
			// sa.SKKeys and takes a message id from sa.NextMsgID, state this loop
			// owns alone (probe.go).
			ps.answerProbeRequest(sa, tr, request, log)
		case reload := <-ps.espReloads:
			// A reload changed only this peer's esp-group. It is answered HERE because
			// only this loop knows whether a Child SA is being created from the old
			// group (pendingRekey), so the check and the adoption are one step.
			ps.adoptESPGroup(reload, log)
		case suspect := <-ps.suspicious:
			// A message from this peer's address that named no IKE SA. It is answered
			// HERE because the notification is built under sa.SKKeys and takes a
			// message id from sa.NextMsgID, state this loop owns alone
			// (notify_suspicious.go). RFC 7296 Section 2.21.4.
			ps.informSuspicious(sa, suspect, tr, log)
		case refusal := <-probeRefusals(sa, tr):
			// The kernel queued an EMSGSIZE for a datagram this SA's socket sent
			// with Don't Fragment. Only a path probe sends one, and a router's
			// refusal for this SA's peer sends the DF-clear copy at once (AC-11).
			ps.handleSizeRefusal(sa, tr, refusal, log)
		case pkt := <-ps.inbound:
			// A panic while this message is handled answers reestablish, so it takes
			// the exit below and the peer is sent the Delete (panic_guard.go).
			out := ps.handleOwnedInboundGuarded(sa, pkt, tr, dp, log)
			// RFC 7296 Section 4: the peer refused a rekey with NO_ADDITIONAL_SAS, so
			// the required fallback is to delete the old SA and create a new one.
			// Dropping the Child SA and ending the owner loop is that fallback: the
			// caller's reconnect path runs IKE_SA_INIT and IKE_AUTH again, and those
			// build a fresh Child SA. Returning errTimeout takes the same exit the hard
			// lifetime uses, so the backoff and the teardown are the established ones.
			//
			// The same exit serves a peer's Delete of the live Child SA (owner decision
			// Q-5: such a session reconnects rather than staying up childless), a MOBIKE
			// failure, a rebind that cannot follow the peer and CHILD_SA_NOT_FOUND. Each
			// ENDS this IKE SA while the peer still holds it, so the peer is told. A
			// silent drop left strongSwan 6.x re-creating its Child SA in place on an IKE
			// SA Ze no longer knew, and drawing an unprotected INVALID_IKE_SPI it cannot
			// authenticate (child-rekey-narrowing).
			if out.reestablish {
				// RFC 7296 Section 2.4: "Closing the IKE SA implicitly closes all
				// associated Child SAs. In this case, an IKE endpoint SHOULD send a
				// Delete payload indicating that it has closed the IKE SA unless the
				// other endpoint is no longer responding." sayGoodbye sends nothing when
				// the peer never answered our last request, or already deleted the SA.
				//
				// A request that deleted the old IKE SA to confirm a rekey also carried
				// out.newSA. The peer holds only the new SA then, so the goodbye goes out
				// under it. RFC 7296 Section 2.8: "the new IKE SA is used for all control
				// messages needed to maintain those Child SAs" and the old SA's Delete
				// "MUST be the last request sent over the old IKE SA". Nothing adopts the
				// new SA, so it forgets its keys here (Section 2.12); the deferred
				// forgetKeys above reaches only the loop's own SA.
				peerHeld := sa
				if out.newSA != nil {
					peerHeld = out.newSA
				}
				ps.sayGoodbye(peerHeld, tr, dp, log)
				if out.newSA != nil {
					out.newSA.forgetKeys()
				}
				ps.cleanupChild(dp, bus, log)
				return errTimeout
			}
			// An authenticated INFORMATIONAL response is correlated twice, against two
			// requesters that never share state: the path probe by its own id
			// (settleProbe, probe.go), and the DPD probe below. A response at the
			// path probe's id answers the diagnostic and credits no liveness.
			if out.dpdResp {
				ps.settleProbe(out.dpdRespMsgID, log)
			}
			// Clear the DPD wait on an in-window authenticated inbound (peerAlive), or
			// on an authenticated INFORMATIONAL response whose message ID matches the
			// outstanding probe (matchesProbe rejects replays / out-of-window acks).
			if out.peerAlive || (out.dpdResp && dpd.matchesProbe(out.dpdRespMsgID)) {
				// The probe is abandoned here, so the request window it holds is
				// retired with it. A peer REQUEST sets peerAlive too, and that path
				// frees no window of its own. RFC 7296 Section 2.3 forbids one request
				// answering another. Without this step the window stays held for the
				// whole requestWindowTimeout, while timedOut and shouldRetransmit are
				// both off. Read awaitingReply BEFORE handleDPDResponse clears it.
				if dpd.awaitingReply() {
					sa.retireRequest(dpd.probeMsgID)
				}
				handleDPDResponse(dpd, log, ps.peerName)
			}
			if out.newSA != nil {
				// RFC 7296 §2.8: the rekeyed IKE SA replaces the loop's SA, and the
				// retired one closes, its virtual-IP lease moved first.
				ps.adoptRekeyedIKESA(sa, out.newSA, table, log)
				// Ze is the initiator of an IKE SA its own rekey created (RFC 7296
				// Section 2.18). One that completed while a reauthentication the peer
				// started sits in the second slot is a replacement crossing it, and is
				// the one Ze deletes if that successor supersedes.
				if out.newSA.IsInitiator {
					ps.recordCrossing()
				}
				sa = out.newSA
				ikeLT = newLifetimeState(ikeGroup.Lifetime)
				ps.incRekeyCount()
			}
			// A Child SA created on a childless IKE SA starts its lifetime at install,
			// and is announced as a Child SA coming up, not as a rekey.
			if out.createdChild != nil {
				ps.childCreate.stop()
				// RFC 4301 Section 4.4.2.1
				childLT = newChildLifetimeState(ps.getESPGroup())
				emitChildUp(bus, ps.peerName, out.createdChild, log)
				emitRouteAdd(bus, out.createdChild, log)
				guardTunnelRoute(true, ps.peerName, out.createdChild, log)
			}
			if out.newChild != nil {
				// RFC 4301 Section 4.4.2.1
				childLT = newChildLifetimeState(ps.getESPGroup())
				ps.incRekeyCount()
				emitChildRekey(bus, ps.peerName, out.newChild, log)
				rekeyTunnelRoutes(bus, ps.peerName, out.retiredChild, out.newChild, log)
			}
		case now := <-ticker.C:
			// Drop a parallel half-open handshake the peer abandoned before it could
			// authenticate, so responderBusy and its SATable slot free up (AC-6 for the
			// parallel path). A pending SA that DID authenticate returns us via the
			// supersede case above, so anything still pending past the timeout is dead.
			ps.reapStalePending(now, table, dp, log)

			// RFC 7296 Section 2.2 MUST: "In the unlikely event that Message IDs grow
			// too large to fit in 32 bits, the IKE SA MUST be closed or rekeyed." The
			// rekey branch further down answers the threshold. This one answers the
			// ceiling, where no id is left to carry a rekey request, so the SA closes.
			// Without it an exhausted SA would go quiet instead: reserveRequestWindow
			// refuses every request, including the DPD probe that detects a dead peer.
			if sa.msgIDExhausted && sa.State != StateDead {
				log.Warn("ike: message id space exhausted, closing the SA",
					"peer", ps.peerName, "next-msgid", sa.NextMsgID,
					"expected-msgid", sa.ExpectedMsgID)
				sa.State = StateDead
			}

			if sa.State == StateDead {
				log.Info("ike: SA marked dead by peer", "peer", ps.peerName)
				ps.cleanupChild(dp, bus, log)
				// NON-NIL ON PURPOSE. PeerSession.run (reconcile.go) reads a nil
				// return as a clean shutdown and ends the session goroutine, so this
				// path used to leave the tunnel down until the next config apply. The
				// operator `clear` above returns nil correctly, because
				// TerminateAllSAs deletes the peer and calls reEstablish to rebuild
				// it. A peer's Delete rebuilds nothing, so the reconnect has to come
				// from here. This is the exit the Section 4 fallback already takes.
				return errSADeletedByPeer
			}

			if dpd != nil && dpd.timedOut(now) {
				log.Warn("dpd: peer dead", "peer", ps.peerName,
					"action", dpd.action, "attempts", dpd.retries+1)
				ps.cleanupChild(dp, bus, log)
				return errTimeout
			}

			ps.serviceMobike(sa, tr, now, log)
			if sa.State == StateDead {
				ps.cleanupChild(dp, bus, log)
				return errTimeout
			}
			ps.serviceRequestRetransmit(sa, dpd, tr, now, log)
			ps.serviceRequestWindow(sa, dpd, now, log)

			// RFC 7296 Section 2.4: the peer has failed only once REPEATED attempts
			// have gone unanswered for a timeout period. One lost datagram is not
			// that, so an unanswered probe is repeated inside the liveness budget
			// before the branch above ends the SA.
			if dpd != nil && dpd.shouldRetransmit(now) {
				retransmitDPD(sa, tr, dpd, now, log)
			}

			if childLT != nil {
				if childLT.hasVolumeLimits() {
					// RFC 4301 Section 4.4.2.1
					ps.sampleChildVolume(childLT, dp, log)
				}
			}

			ps.serviceChildRekeyTrigger(sa, childLT, now, tr, log)

			ps.serviceChildCreate(sa, tr, now, log)

			if ps.pendingRekey != nil {
				if err := ps.serviceRekeyRetransmit(sa, tr, now, dp, bus, log); err != nil {
					return err
				}
			}

			// RFC 7296 Section 2.8 is unconditional: once the lifetime expires the SA
			// MUST NOT be used, and an in-flight rekey does not extend it. The rekey
			// gets its room BEFORE the hard time instead -- newLifetimeState places the
			// soft trigger at least a full retransmit budget earlier -- so a rekey that
			// is still unanswered here has already exhausted that room.
			if reason := childLT.hardExpiryReason(now); reason != "" {
				log.Warn("child-sa: hard lifetime expired",
					"code", codeDoctorIPsecChildHardLifetimeExpired,
					"peer", ps.peerName, "reason", reason, "fix", fixShowIPsecSA,
					raiseChildHardLifetimeExpiredIssue(ps.peerName, reason, log))
				ps.cleanupChild(dp, bus, log)
				return errTimeout
			}

			// RFC 7296 §1.3.3: on soft-lifetime expiry, initiate an IKE SA rekey via
			// a CREATE_CHILD_SA wire exchange. Completion (new SA, table re-key, SA
			// swap) happens in the inbound case when the response arrives.
			if ikeLT != nil && ikeLT.softExpired(now) && ps.pendingRekey == nil {
				ps.startIKERekey(sa, ikeGroup, tr, log)
			}

			// RFC 7296 Section 2.2 offers two remedies for a counter that runs out.
			// The SA is "closed or rekeyed". This branch takes the second one first.
			// The counter is inside the headroom below the ceiling, so the SA is
			// rekeyed while ids remain to carry the exchange. Section 2.18 starts the
			// replacement SA at 0.
			if sa.msgIDNearExhaustion() && ps.pendingRekey == nil {
				ps.startIKERekey(sa, ikeGroup, tr, log)
			}

			// Unconditional for the same reason as the Child SA above (Section 2.8).
			if ikeLT != nil && ikeLT.hardExpired(now) {
				log.Warn("ike-sa: hard lifetime expired", "peer", ps.peerName)
				ps.cleanupChild(dp, bus, log)
				return errTimeout
			}

			// A NEW liveness probe is raised last, after every rekey this tick owed. Ze
			// holds one request window (RFC 7296 Section 2.3), and a rekey runs against a
			// hard lifetime while a new probe has no deadline. Raised first, the probe took
			// the window a link's return had just freed, the overdue rekey waited one more
			// tick, and the hard lifetime ended the SA in that tick.
			//
			// RFC 7296 Section 2.8: "SAs should be rekeyed proactively, i.e., the new SA
			// should be established before the old one expires and becomes unusable."
			//
			// A dead peer is still found. Section 2.4 has the peer failed "when repeated
			// attempts to contact it have gone unanswered for a timeout period", and an
			// unanswered rekey is repeated and ends the SA (serviceRekeyRetransmit). A rekey
			// that did not take the window, because an answer holds it back (rekeyHeld) or
			// its request could not be built, leaves the window to the probe in this tick.
			if dpd != nil && dpd.shouldSend(now) {
				sendDPD(sa, tr, dpd, log)
			}
		}
	}
}

// rekeyRetransmitTimeout is how long the owner loop waits for a rekey response
// before retransmitting the request. RFC 7296 §2.1 (retransmission).
const rekeyRetransmitTimeout = 3 * time.Second

// temporaryFailureBackoff is how long a rekey waits after the peer answered it with a
// TEMPORARY_FAILURE notify.
//
// RFC 7296 §2.25 states two things about that answer. The recipient MUST NOT retry
// the operation at once, and it MUST wait for the peer to finish the operation that
// caused the condition. The recipient is then free to retry over a period of several
// minutes. The checklist row RFC7296-2.25-1 carries the sentence verbatim.
//
// The RFC names no number, so this one is chosen. 60 seconds is 60 ticks of the owner
// loop rather than one tick. It also puts about five attempts inside the
// several-minute period the RFC describes.
//
// A default lifetime leaves room for it. ze-ipsec-conf.yang gives an ESP group 3600
// seconds, and lifetimeJitter takes up to 10% off the soft time. A shorter configured
// lifetime can close that gap. There hardExpired stays the backstop RFC 7296 §2.8
// already requires.
const temporaryFailureBackoff = 60 * time.Second

// rekeyRefusedWait is how long a rekey waits once the peer has refused every proposal
// the operator configured for it (refuseRekey, inbound.go), or has sent an answer this
// node refused (handleCreateChildSAOwned, inbound.go). The wait is taken less
// lifetimeJitter's up-to-10% (13.5 to 15 seconds), so two ends refused at the same
// moment do not retry in step.
//
// RFC 7296 names no wait here. Section 1.3.1 rules out the heavier answer: "A failed
// attempt to create a Child SA SHOULD NOT tear down the IKE SA: there is no reason to
// lose the work done to set up the IKE SA." So the SA the rekey would have replaced
// stays in use until its hard lifetime. strongSwan waits about as long:
// child_rekey.c schedule_delayed_rekey keeps the old Child SA and retries after
// RETRY_INTERVAL (15) less a jitter of up to 10 seconds.
//
// A refusal that leaves a configured proposal unrefused does not wait at all: the
// next tick sends it. Without any wait once all are refused, the soft lifetime, a
// level trigger, would resend the refused rekey on every one-second tick.
const rekeyRefusedWait = 15 * time.Second

// rekeyHeld reports whether an answer from the peer is still holding a rekey back:
// TEMPORARY_FAILURE (RFC 7296 §2.25), a refusal of every configured proposal, or an
// answer this node refused (both rekeyRefusedWait). A zero instant means no answer has
// ever held it.
func rekeyHeld(until, now time.Time) bool {
	return !until.IsZero() && now.Before(until)
}

// sampleChildVolume reads the active Child SA's inbound and outbound byte and packet
// counters from the dataplane via dp.ListSAs(child.IfID) and feeds max(out, in) into
// childLT. Each unidirectional SA carries its own cryptographic key, so taking the
// maximum across directions enforces per-SA limits without uint64 sum overflow.
//
// RFC 4301 Section 4.4.2.1: "A compliant implementation MUST support both types of
// lifetimes, and MUST support a simultaneous use of both."
func (ps *PeerSession) sampleChildVolume(childLT *lifetimeState, dp dataplane.Dataplane, log *slog.Logger) {
	if childLT == nil {
		return
	}
	if !childLT.hasVolumeLimits() {
		return
	}
	if dp == nil {
		return
	}
	child := ps.getChildSA()
	if child == nil {
		return
	}
	sas, err := dp.ListSAs(child.IfID)
	readFailed := err != nil
	if readFailed {
		if unsupported := errors.Is(err, dataplane.ErrNotSupported); unsupported {
			if !childLT.counterReadWarned {
				childLT.counterReadWarned = unsupported
				log.Warn("child-sa: dataplane does not expose SA counters for volume lifetime",
					"code", codeDoctorIPsecVolumeCounterReadFailed, "peer", ps.peerName,
					"error", err, "fix", fixShowIPsecDataplaneSA,
					raiseVolumeCounterReadIssue(ps.peerName, err, log))
			}
			return
		}
		if !childLT.counterReadFailWarned {
			childLT.counterReadFailWarned = readFailed
			log.Warn("child-sa: failed to read SA volume counters",
				"code", codeDoctorIPsecVolumeCounterReadFailed, "peer", ps.peerName,
				"error", err, "fix", fixShowIPsecDataplaneSA,
				raiseVolumeCounterReadIssue(ps.peerName, err, log))
		}
		return
	}
	childLT.counterReadFailWarned = readFailed
	outID := dataplane.IdentityOf(child.OutboundSPI, child.RemoteAddr, dataplane.ProtoESP, child.IfID)
	inID := dataplane.IdentityOf(child.InboundSPI, child.LocalAddr, dataplane.ProtoESP, child.IfID)
	var maxBytes, maxPackets uint64
	for i := range sas {
		id := dataplane.IdentityOf(sas[i].SPI, sas[i].Dst, sas[i].Proto, sas[i].IfID)
		if id != outID {
			if id != inID {
				continue
			}
		}
		maxBytes = max(maxBytes, sas[i].BytesCurrent)
		maxPackets = max(maxPackets, sas[i].PacketsCurrent)
	}
	childLT.recordVolume(maxBytes, maxPackets)
}

// serviceChildRekeyTrigger raises a Child SA rekey from the owner tick. Two level
// triggers raise it: the soft lifetime, and a rekey owed because the peer's endpoint
// moved and the Child SA could not be migrated (rebindRekeyOwed). Both stand until a
// rekeyed child installs, so a held window or a hold in startChildRekey defers the
// rekey to a later tick and never drops it.
//
// RFC 7296 §1.3.2: on soft-lifetime expiry, initiate a Child SA rekey via a
// CREATE_CHILD_SA wire exchange. Completion (key install, old-SA delete, childLT reset)
// happens in handleOwnedInbound when the response arrives; here we only start it.
func (ps *PeerSession) serviceChildRekeyTrigger(sa *SA, childLT *lifetimeState, now time.Time, tr *transport.UDPTransport, log *slog.Logger) {
	if ps.pendingRekey != nil {
		return
	}
	if ps.rebindRekeyOwed || (childLT != nil && childLT.softExpired(now)) {
		ps.startChildRekey(sa, tr, log)
	}
}

// startChildRekey begins a Child SA rekey. RFC 7296 §2.3 allows one self-initiated
// request per SA, so the window is reserved before initiateChildRekey reads
// NextMsgID. A held window defers the rekey: pendingRekey stays nil and the soft
// lifetime still stands, so the next tick raises the rekey again. RFC 7296 §1.3.2.
func (ps *PeerSession) startChildRekey(sa *SA, tr *transport.UDPTransport, log *slog.Logger) {
	old := ps.getChildSA()
	if old == nil {
		return
	}
	// RFC 7296 §2.25: the peer answered an earlier attempt with TEMPORARY_FAILURE.
	// This one waits out the hold. The soft lifetime is a level trigger and still
	// stands, so a tick after the hold raises the rekey again. That repeat is the
	// retry over several minutes the same section permits.
	if rekeyHeld(ps.childRekeyHoldUntil, time.Now()) {
		log.Debug("child-sa: rekey held, the peer answered with TEMPORARY_FAILURE",
			"peer", ps.peerName, "until", ps.childRekeyHoldUntil)
		return
	}
	// The peer refused every configured proposal, or this node refused the peer's answer
	// (rekeyRefusedWait). The old Child SA stays in use, and a tick after the hold raises
	// the rekey again.
	if rekeyHeld(ps.childRekeyRefusedUntil, time.Now()) {
		log.Debug("child-sa: rekey held, the last attempt was refused",
			"peer", ps.peerName, "until", ps.childRekeyRefusedUntil)
		return
	}
	if !sa.reserveRequestWindow() {
		log.Debug("child-sa: rekey deferred, a request is outstanding", "peer", ps.peerName)
		return
	}
	msg, pending, err := initiateChildRekey(sa, old)
	if err != nil {
		sa.releaseRequestWindow()
		log.Warn("child-sa: rekey init failed", "peer", ps.peerName, "error", err)
		return
	}
	sendRaw(sa, tr, msg, log)
	ps.pendingRekey = pending
	log.Info("child-sa: rekey initiated", "peer", ps.peerName, "msgid", pending.messageID)
}

// startIKERekey begins an IKE SA rekey under the same RFC 7296 §2.3 window as
// startChildRekey. A held window defers it to a later tick. RFC 7296 §1.3.3.
func (ps *PeerSession) startIKERekey(sa *SA, ikeGroup ipsec.IKEGroup, tr *transport.UDPTransport, log *slog.Logger) {
	// RFC 7296 §2.25, as in startChildRekey. The two holds are separate, so a peer busy
	// with a Child SA rekey does not stop an IKE SA rekey and the reverse.
	if rekeyHeld(ps.ikeRekeyHoldUntil, time.Now()) {
		log.Debug("ike-sa: rekey held, the peer answered with TEMPORARY_FAILURE",
			"peer", ps.peerName, "until", ps.ikeRekeyHoldUntil)
		return
	}
	// An earlier attempt was refused, by either end, as in startChildRekey.
	if rekeyHeld(ps.ikeRekeyRefusedUntil, time.Now()) {
		log.Debug("ike-sa: rekey held, the last attempt was refused",
			"peer", ps.peerName, "until", ps.ikeRekeyRefusedUntil)
		return
	}
	if !sa.reserveRequestWindow() {
		log.Debug("ike-sa: rekey deferred, a request is outstanding", "peer", ps.peerName)
		return
	}
	msg, pending, err := initiateIKERekey(sa, ikeGroup)
	if err != nil {
		sa.releaseRequestWindow()
		log.Warn("ike-sa: rekey init failed", "peer", ps.peerName, "error", err)
		return
	}
	sendRaw(sa, tr, msg, log)
	ps.pendingRekey = pending
	log.Info("ike-sa: rekey initiated", "peer", ps.peerName, "msgid", pending.messageID)
}

// serviceRequestRetransmit repeats the request that holds the window, when that request
// kept a copy of itself. It runs BEFORE serviceRequestWindow, so a repeat is made while
// the window still stands.
//
// RFC 7296 Section 2.1: a retransmission carries the Message ID of the request it
// repeats. A repeat therefore spends no further id.
//
// Only a request with no retransmission machine of its own arms the slot. That is the
// INVALID_MESSAGE_ID notify, every Delete (writeDelete, delete.go) and the padded path
// probe (answerProbeRequest, probe.go). The rekey and the DPD probe keep their own
// copies, and the guard below excludes both, so neither is repeated twice.
//
// A path probe's repeat is the same bytes with the IP header's Don't Fragment bit
// clear, which RFC 7296 Section 2.1 allows: "A retransmission from the initiator MUST
// be bitwise identical to the original request. That is, everything starting from the
// IKE header (the IKE SA initiator's SPI onwards) must be bitwise identical; items
// before it (such as the IP and UDP headers) do not have to be identical." The bytes
// are sa.requestMsg either way; sendProbeDFClear (probe.go) changes the IP header only.
func (ps *PeerSession) serviceRequestRetransmit(sa *SA, dpd *dpdState, tr *transport.UDPTransport, now time.Time, log *slog.Logger) {
	if ps.pendingRekey != nil || dpd.awaitingReply() {
		return
	}
	if !sa.shouldRetransmitRequest(now) {
		return
	}
	if ps.pendingProbe != nil {
		ps.sendProbeDFClear(sa, tr, now, log)
		return
	}
	sendRaw(sa, tr, sa.requestMsg, log)
	sa.noteRequestRetransmit(now)
	log.Debug("ike: repeated the outstanding request", "peer", ps.peerName,
		"msgid", sa.requestMsgID, "attempt", sa.requestAttempts)
}

// serviceRequestWindow ends an SA whose outstanding request was never answered, once
// every repeat of it has gone out and requestWindowTimeout has passed.
//
// RFC 7296 Section 2.1 MUST: "IKE is a reliable protocol: the initiator MUST retransmit
// a request until it either receives a corresponding response or deems the IKE SA to
// have failed. In the latter case, the initiator discards all state associated with the
// IKE SA and any Child SAs that were negotiated using that IKE SA." The section offers
// two exits and no third. Freeing the window and carrying on was that third exit: the
// request was forgotten while the SA it belonged to kept running.
//
// StateDead is how this loop discards that state. Its own branch runs at the top of the
// next tick, calls cleanupChild, and returns errSADeletedByPeer, so the session
// reconnects rather than going quiet.
//
// A rekey and a DPD probe each end their own hold. The first uses its retransmit
// budget, and the second uses the liveness budget. Both already fail the SA when they
// run out, so the guard below leaves them to it. What reaches here is a Delete, the
// INVALID_MESSAGE_ID notify, or a padded path probe: the probe is an ordinary request
// under Section 2.1 and takes the same two exits, so it gains no branch here, no window
// is released without a response and no message id is rewound (owner ruling (a),
// 2026-09-16, spec-ike-padded-path-probe; the ruling is recorded on
// docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md, "The padded path probe").
func (ps *PeerSession) serviceRequestWindow(sa *SA, dpd *dpdState, now time.Time, log *slog.Logger) {
	if ps.pendingRekey != nil || dpd.awaitingReply() {
		return
	}
	if !sa.requestWindowStale(now) {
		return
	}
	log.Warn("ike: the peer never answered our request, failing the SA",
		"peer", ps.peerName, "msgid", sa.requestMsgID, "attempts", sa.requestAttempts)
	sa.releaseRequestWindow()
	sa.State = StateDead
}

// goodbyeWindowWait bounds how long sayGoodbye waits for the answer to a request that
// is already outstanding, before it gives up on saying goodbye. Two exits of the owner
// loop wait on it: an operator `clear` (graceful stop), and the reestablish exit, which
// closes the IKE SA after a refused rekey, a peer Delete of the live Child SA, a
// failed MOBIKE update or a rebind that cannot follow the peer.
//
// A wait is needed at all because RFC 7296 Section 2.3 MUST: "An IKE endpoint MUST wait
// for a response to each of its messages before sending a subsequent message". Ze
// declares a window of one, so the goodbye Delete cannot ride out beside an unanswered
// liveness probe. Abandoning the probe locally does not change what the endpoint has
// received, so it does not make the second request legal.
//
// It is SHORT because StopGraceful (reconcile.go) blocks the operator's command on this
// loop's return, and the reestablish exit holds the reconnect back for as long. An
// answer to a probe on a live peer arrives in one round trip. A peer
// that has not answered in two seconds is the case dead-peer detection exists for, and
// a Delete it cannot answer is worth nothing.
const goodbyeWindowWait = 2 * time.Second

// sayGoodbye tells the peer this SA is being destroyed (RFC 7296 Section 1.4), and
// waits first when Section 2.3's one request window is still held.
//
// This is the only Delete sender that can meet a held window. The two others run on the
// rekey response that freed it (inbound.go). A queue does not serve this one. The owner
// loop returns on the statement after this call, so no later tick can drain a queue.
//
// An SA the peer deleted gets no goodbye, checked again after the wait, which reads
// inbound datagrams and can process that Delete. The peer closed it at both ends, so a
// Delete names nothing the peer holds, and its keys are the ones the peer discarded. A
// datagram queued behind the peer's IKE SA Delete can still raise the reestablish exit
// before the next tick ends the loop.
func (ps *PeerSession) sayGoodbye(sa *SA, tr *transport.UDPTransport, dp dataplane.Dataplane, log *slog.Logger) {
	if sa.peerDeletedIKE {
		log.Debug("ike: goodbye not sent, the peer already deleted the IKE SA", "peer", ps.peerName)
		return
	}
	if sa.requestOutstanding {
		log.Debug("ike: waiting for the outstanding request before saying goodbye",
			"peer", ps.peerName, "msgid", sa.requestMsgID, "bound", goodbyeWindowWait)
		ps.waitForRequestWindow(sa, tr, dp, log)
	}
	if sa.peerDeletedIKE {
		log.Debug("ike: goodbye not sent, the peer deleted the IKE SA while it was awaited", "peer", ps.peerName)
		return
	}
	if sa.requestOutstanding {
		log.Info("ike: goodbye not sent, the peer never answered our last request",
			"peer", ps.peerName, "msgid", sa.requestMsgID)
		return
	}
	ps.sendDeleteIKE(sa, tr, log)
}

// waitForRequestWindow reads inbound datagrams until the outstanding request is
// answered or goodbyeWindowWait passes. Only an AUTHENTICATED answer frees the window
// (answerAuthenticatedResponse, msgid.go), so a forged datagram cannot end the wait.
//
// It runs on the owner goroutine, the only reader of ps.inbound, so the normal loop's
// exclusive access to the SA still holds.
//
// The session is being destroyed, so an exchange that completes during the wait
// produces state nothing will use. An IKE SA from a rekey response is forgotten here
// rather than adopted. The caller's cleanupChild removes whatever Child SA is current.
func (ps *PeerSession) waitForRequestWindow(sa *SA, tr *transport.UDPTransport, dp dataplane.Dataplane, log *slog.Logger) {
	deadline := time.NewTimer(goodbyeWindowWait)
	defer deadline.Stop()
	for {
		select {
		case pkt := <-ps.inbound:
			// The session is already being destroyed, so a contained panic here
			// changes nothing: the wait goes on until the window frees or the deadline.
			out := ps.handleOwnedInboundGuarded(sa, pkt, tr, dp, log)
			if out.newSA != nil {
				// RFC 7296 Section 2.12: an SA nobody will adopt still holds SK_*
				// and the material that recomputes them.
				out.newSA.forgetKeys()
			}
			if !sa.requestOutstanding {
				return
			}
		case <-deadline.C:
			return
		}
	}
}

// sendRaw sends already-built wire bytes on the SA's OWN send path.
//
// Requests use the SA's current endpoint. Responses instead use the tuple of the
// request being handled, without adopting it for future sends (RFC 7296 Section 2.11).
// The owner queue retains Packet.NATT, not the arrival transport: its caller's tr
// is the original IKE socket even when this request arrived on NAT-T.
//
// The source port follows sa.sendPath. RFC 7296 Section 2.23 MUST: an endpoint that
// discovers a NAT "MUST send all subsequent traffic from port 4500". This is the one
// site every post-establishment sender shares. Floating it here therefore floats the
// DPD probe, both rekey exchanges, the Delete, each error notify, and each cached
// replay. Before this, only the IKE_AUTH senders framed themselves for a NAT.
func sendRaw(sa *SA, tr *transport.UDPTransport, msg []byte, log *slog.Logger) {
	out, natT := sa.sendPath(tr)
	remote := sa.remoteUDPAddr()
	local := sa.localSendAddr(out)
	if len(msg) >= wire.HeaderLen && msg[19]&wire.FlagResponse != 0 && sa.replyRemote != nil {
		natT = sa.replyNATT
		out = sa.ikeSocket
		if natT {
			out = sa.nattSocket
		}
		if out == nil && tr != nil && tr.IsNATT() == natT {
			out = tr
		}
		remote = sa.replyRemote
		local = sa.replyLocal
	}
	if out == nil {
		log.Warn("ike: no send path for the SA, message dropped",
			"peer", sa.PeerName, "local-port", sa.localPort)
		return
	}
	if remote == nil {
		return
	}
	if natT {
		// RFC 3948 Section 2.2: IKE on port 4500 carries the four-octet non-ESP marker.
		msg = transport.AddNonESPMarker(msg)
	}
	if err := out.SendFrom(msg, local, remote); err != nil {
		countSendFailure(sa.PeerName, sendFailureKindIKE)
		if first, reportAttr := recordIKESendFailure(sa, sendFailureKindIKE, remote, err, log); first {
			log.Warn("ike: failed to send IKE datagram to peer; DPD liveness checks, rekeys, and Deletes cannot reach the peer until UDP sends recover",
				"code", codeDoctorIPsecSendFailed,
				"peer", sa.PeerName,
				"remote", remote,
				"error", err,
				"fix", fixShowIPsecSA,
				reportAttr)
		}
		return
	}
	clearIKESendFailure(sa, sendFailureKindIKE)
}

// serviceRekeyRetransmit retransmits an outstanding rekey request whose response
// has not arrived, and tears the SA down once retransmissions are exhausted so a
// stalled rekey cannot leave the tunnel running on soon-to-expire keys (AC-8).
func (ps *PeerSession) serviceRekeyRetransmit(sa *SA, tr *transport.UDPTransport, now time.Time, dp dataplane.Dataplane, bus ze.EventBus, log *slog.Logger) error {
	p := ps.pendingRekey
	if now.Sub(p.sentAt) < rekeyRetransmitTimeout {
		return nil
	}
	if p.retransmits >= maxRetransmissions {
		log.Warn("ike: rekey unanswered, tearing down", "peer", ps.peerName)
		// The exchange is over, so free the request window it held (RFC 7296 §2.3).
		sa.releaseRequestWindow()
		// RFC 7296 Section 2.12: an abandoned IKE rekey still holds the DH private
		// value it generated for the request. Dropping the pointer leaves it in
		// memory for the garbage collector to move around; clear() zeroes it, which
		// is what every other path that ends a pendingRekey does (inbound.go).
		p.clear()
		ps.pendingRekey = nil
		ps.cleanupChild(dp, bus, log)
		return errTimeout
	}
	p.retransmits++
	p.sentAt = now
	sendRaw(sa, tr, p.sentMsg, log)
	log.Debug("ike: rekey retransmit", "peer", ps.peerName, "attempt", p.retransmits)
	return nil
}

// reapStalePending drops a parallel responder handshake (pendingSA) that the peer
// abandoned before authenticating -- stuck past responderHandshakeTimeout -- so
// responderBusy and the SATable slot free up for a future re-initiation. It reads
// only pendingSA.CreatedAt (immutable) and never pendingSA.State: a pending SA that
// authenticated would have returned the owner loop via the supersede case before this
// runs, so a pending still present past the timeout is dead. Runs on the session
// goroutine: in the owner loop, and at the top of each `initiate` cycle (runInitiator).
// RFC 7296 Section 2.4.
func (ps *PeerSession) reapStalePending(now time.Time, table *SATable, dp dataplane.Dataplane, log *slog.Logger) {
	ps.childLifecycleMu.Lock()
	defer ps.childLifecycleMu.Unlock()
	pending := ps.getPendingSA()
	if pending == nil || now.Sub(pending.CreatedAt) <= responderHandshakeTimeout {
		return
	}
	// The dispatch goroutine may have authenticated this handshake between the select
	// picking the ticker and here (finishResponderEstablish sets State=Established +
	// pendingChild + signals supersede, but select is random when both ticker and
	// supersede are ready). Never reap an established pending: that would destroy the
	// freshly installed make-before-break child and, with the supersede token still
	// buffered, tear the old SA down too with nothing to promote. Mirrors
	// reapStaleHandshake (fsm.go). The supersede case adopts it on the next cycle.
	if pending.State == StateEstablished {
		return
	}
	log.Warn("ike: parallel responder handshake timed out, dropping", "peer", ps.peerName)
	if table != nil {
		table.Remove(pending.InitiatorSPI, pending.ResponderSPI)
	}
	// RFC 7296 Section 2.12: a half-open SA that reached IKE_SA_INIT already holds a
	// shared secret and the nonces behind it, so an abandoned handshake forgets them
	// exactly as a closed connection does.
	pending.forgetKeys()
	ps.setPendingSA(nil)
	if pc := ps.getPendingChild(); pc != nil {
		// The LIVE Child SA answers to the same policies whenever the parallel
		// handshake negotiated the same selector, which the ordinary 0.0.0.0/0
		// site-to-site selector always does. Dropping them here would blackhole the
		// tunnel that is still up, so they are kept for the survivor.
		removeChildSAExcept(pc, firstSharingSelector(pc, ps.getChildSA()), dp, log)
		ps.setPendingChild(nil)
	}
	ps.responderBusy.Store(false)
}

// cleanupPendingSA removes a parallel second-slot SA (and its make-before-break Child
// SA) from the SATable and dataplane when the whole session is torn down (operator
// clear / config change), so it is not leaked. Called after Stop() has joined the
// owner goroutine, so no goroutine is still advancing pendingSA.
func (ps *PeerSession) cleanupPendingSA(table *SATable, dp dataplane.Dataplane, bus ze.EventBus, log *slog.Logger) {
	ps.childLifecycleMu.Lock()
	defer ps.childLifecycleMu.Unlock()
	if pending := ps.getPendingSA(); pending != nil {
		if table != nil {
			table.Remove(pending.InitiatorSPI, pending.ResponderSPI)
		}
		emitSADown(bus, pending, log)
		// RFC 7296 Section 2.12, as in reapStalePending above.
		pending.forgetKeys()
		ps.setPendingSA(nil)
	}
	if pc := ps.getPendingChild(); pc != nil {
		removeChildSA(pc, dp, log)
		ps.setPendingChild(nil)
	}
}

func (ps *PeerSession) cleanupChild(dp dataplane.Dataplane, bus ze.EventBus, log *slog.Logger) {
	ps.childLifecycleMu.Lock()
	defer ps.childLifecycleMu.Unlock()
	// The session is going away, so no INFORMATIONAL response will ever complete an
	// outstanding Delete. The records are dropped BEFORE the removals below, so nothing
	// names a pair these two calls have already freed.
	ps.abandonOwnDeletes()
	// Two Child SAs can outlive this one on the SAME pair of kernel policies, and the
	// removals below must keep the policies for either of them.
	//
	// The first is a rekey this session responded to, which leaves the retired pair
	// installed until the peer's Delete arrives (make-before-break).
	//
	// The second is a parallel RE-INITIATION, where finishResponderEstablish
	// (responder.go) has installed the new handshake's Child SA in the pending slot. It
	// UPSERTS the same selector, so the kernel holds one policy per direction shared by
	// both pairs. Removing the live pair's policy here left resolvePendingAfterOwnerLoop
	// (fsm.go) promoting a Child SA with states and NO policy: outbound traffic then left
	// the box in the clear and inbound ESP was dropped.
	//
	// THIS FUNCTION IS NOT THE SUPERSEDE ARM'S ALONE. maintainSA calls it from eight
	// exits -- operator clear, supersede, the Section 4 reestablish fallback, the SA
	// marked dead, DPD timeout, both hard lifetimes, and an unanswered IKE rekey -- and a
	// pending child can be installed on any of them. An earlier version of this comment
	// named only the supersede arm, which read as a guarantee that the OTHER seven could
	// not meet a shared policy. That reading is what let the peer-Delete path
	// (closeDesignatedChildSAs, delete.go) reach the reestablish exit having already
	// removed both shared policies, which this function cannot repair: it reinstalls
	// nothing, and by then there is nothing left to keep.
	pending := ps.getPendingChild()
	live := ps.getChildSA()
	if old := ps.supersededChild; old != nil {
		ps.supersededChild = nil
		// Each policy a survivor installs as well stays, and is removed by that survivor's
		// own teardown -- once, in total. Both survivors are named, because each can need
		// a policy the other does not have.
		removeChildSAKeeping(old, dp, log, live, pending)
	}
	if live != nil {
		removeChildSAExcept(live, firstSharingSelector(live, pending), dp, log)
		emitChildDown(bus, ps.peerName, live, log)
		emitRouteRemove(bus, live, log)
		guardTunnelRoute(false, ps.peerName, live, log)
		log.Info("ike: tunnel routes withdrawn", "peer", ps.peerName)
		ps.setChildSA(nil)
	}
}

// xfrmIfIDOf answers the if_id of the XFRM interface an operator named under
// `vti bind`, through the iface component (GetXFRMInfo reads IFLA_XFRM_IF_ID
// off the link). It is a variable so a test stands a fixed answer in its
// place without an interface backend.
//
//nolint:gochecknoglobals // Injection seam, replaced only by tests.
var xfrmIfIDOf = func(name string) (uint32, error) {
	info, err := iface.GetXFRMInfo(name)
	if err != nil {
		return 0, err
	}
	return info.IfID, nil
}

// resolveIfID answers the XFRM if_id the Child SA is installed with: the
// if_id of the interface named under the peer's `vti bind`, which is what
// makes the kernel route the SA's traffic through that interface, and 0 for
// a peer with no binding, whose SA is policy-based. A binding that names no
// XFRM interface is an error rather than 0: an SA installed with if_id 0
// under a bound interface carries nothing and reports nothing, which is the
// zero-value trap plan/journal/silent-fall-through.md records for this leaf.
func resolveIfID(peer *ipsec.SiteToSitePeer) (uint32, error) {
	if peer.VTIBind == "" {
		return 0, nil
	}
	ifID, err := boundInterfaceIfID(peer.VTIBind)
	if err != nil {
		return 0, fmt.Errorf("ike: peer %s binds vti %s: %w", peer.Name, peer.VTIBind, err)
	}
	return ifID, nil
}

// boundInterfaceIfID answers the if_id of the XFRM interface name, refusing 0. It is
// the one resolution both the Child SA policies (resolveIfID) and the interface's SPD
// catch-all (readXFRMInterface) use, so the catch-all and the Child SAs sit in one SPD.
// An if_id of 0 is refused rather than returned: it is the node-wide SPD, and an entry
// built there for an interface would act on every packet of the node.
func boundInterfaceIfID(name string) (uint32, error) {
	ifID, err := xfrmIfIDOf(name)
	if err != nil {
		return 0, fmt.Errorf("%s is not an XFRM interface: %w", name, err)
	}
	if ifID == 0 {
		return 0, fmt.Errorf("the if_id of %s is 0, which is the node-wide SPD and cannot carry a bound SA", name)
	}
	return ifID, nil
}

func emitChildUp(bus ze.EventBus, peerName string, child *ChildSA, log *slog.Logger) {
	if bus == nil || child == nil {
		return
	}
	evt := &ChildSAEvent{
		PeerName:    peerName,
		InboundSPI:  child.InboundSPI,
		OutboundSPI: child.OutboundSPI,
		IfID:        child.IfID,
	}
	if child.TSLocal != nil {
		evt.TSLocal = child.TSLocal.String()
	}
	if child.TSRemote != nil {
		evt.TSRemote = child.TSRemote.String()
	}
	if _, err := ChildUp.Emit(bus, evt); err != nil {
		reportAttr := raiseEventEmitIssue(peerName, "child-up", child, err, log)
		log.Warn("ike: failed to emit child-up lifecycle event; bus subscribers missed the Child SA activation",
			"code", codeDoctorIPsecEventEmitFailed,
			"peer", peerName,
			"event", "child-up",
			"in-spi", child.InboundSPI,
			"out-spi", child.OutboundSPI,
			"error", err,
			"fix", fixShowIPsecSA,
			reportAttr)
	}
}

func emitChildDown(bus ze.EventBus, peerName string, child *ChildSA, log *slog.Logger) {
	if bus == nil || child == nil {
		return
	}
	evt := &ChildSAEvent{
		PeerName:    peerName,
		InboundSPI:  child.InboundSPI,
		OutboundSPI: child.OutboundSPI,
		IfID:        child.IfID,
	}
	if child.TSLocal != nil {
		evt.TSLocal = child.TSLocal.String()
	}
	if child.TSRemote != nil {
		evt.TSRemote = child.TSRemote.String()
	}
	if _, err := ChildDown.Emit(bus, evt); err != nil {
		reportAttr := raiseEventEmitIssue(peerName, "child-down", child, err, log)
		log.Warn("ike: failed to emit child-down lifecycle event; bus subscribers missed the Child SA teardown",
			"code", codeDoctorIPsecEventEmitFailed,
			"peer", peerName,
			"event", "child-down",
			"in-spi", child.InboundSPI,
			"out-spi", child.OutboundSPI,
			"error", err,
			"fix", fixShowIPsecSA,
			reportAttr)
	}
}

func emitChildRekey(bus ze.EventBus, peerName string, child *ChildSA, log *slog.Logger) {
	if bus == nil || child == nil {
		return
	}
	evt := &ChildSAEvent{
		PeerName:    peerName,
		InboundSPI:  child.InboundSPI,
		OutboundSPI: child.OutboundSPI,
		IfID:        child.IfID,
	}
	if child.TSLocal != nil {
		evt.TSLocal = child.TSLocal.String()
	}
	if child.TSRemote != nil {
		evt.TSRemote = child.TSRemote.String()
	}
	if _, err := ChildRekey.Emit(bus, evt); err != nil {
		reportAttr := raiseEventEmitIssue(peerName, "child-rekey", child, err, log)
		log.Warn("ike: failed to emit child-rekey lifecycle event; bus subscribers missed the Child SA rekey",
			"code", codeDoctorIPsecEventEmitFailed,
			"peer", peerName,
			"event", "child-rekey",
			"in-spi", child.InboundSPI,
			"out-spi", child.OutboundSPI,
			"error", err,
			"fix", fixShowIPsecSA,
			reportAttr)
	}
}

// adoptRekeyedIKESA makes successor the session's IKE SA and closes retired, at the one
// swap site both IKE SA rekey directions reach: Ze's own rekey (applyIKERekeyResponse)
// and the peer's, confirmed by its Delete of the old SA (ps.pendingIKESwap). It runs on
// the owner goroutine; the caller then reads successor as its SA.
func (ps *PeerSession) adoptRekeyedIKESA(retired, successor *SA, table *SATable, log *slog.Logger) {
	// RFC 7296 Section 2.8: the rekeyed IKE SA has new SPIs. Routing points at the new
	// SA BEFORE it is discoverable in the table, so a packet for it is never briefly
	// handled inline instead of on the owner loop.
	ps.ownedSA.Store(successor)
	// A path probe that left on the retired SA can no longer be answered or
	// retransmitted: answer it now, before the swap forgets the window it held.
	ps.retirePendingProbe(log)
	// The session pointer follows the swap too. TerminatePeerSA and TerminateAllSAs
	// remove the SA that ps.getSA returns. A pointer left on the retired SA deletes a
	// key that is already gone, and leaves the live tunnel in the table.
	ps.setSA(successor)
	table.Insert(successor)
	table.Remove(retired.InitiatorSPI, retired.ResponderSPI)
	// RFC 7296 Section 3.15.1: "The requested address is valid as long as this IKE SA
	// (or its rekeyed successors) requesting the address is valid." The virtual-IP
	// lease is not the retired SA's to release: it moves to the successor first.
	moveVirtualIP(retired, successor)
	// RFC 7296 Section 2.12: the retired SA is closed here, so it forgets its keys AND
	// the DH private value, nonces and EAP key that could recompute them. Clearing
	// SKKeys alone left SK_d's own inputs behind.
	retired.forgetKeys()
}
