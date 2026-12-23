// RFC: standards/rfc/short/rfc4271.md
// Design: docs/architecture/core-design.md — BGP UPDATE sending
// Overview: peer.go — Peer struct and FSM state machine

package reactor

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"

	"github.com/ze-software/ze/internal/component/bgp/message"
)

// SendUpdate sends a BGP UPDATE message to this peer.
// Returns ErrNotConnected if no session is active.
// Returns an error if the session is not in ESTABLISHED state.
func (p *Peer) SendUpdate(update *message.Update) error {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()

	if session == nil {
		return ErrNotConnected
	}

	return session.SendUpdate(update)
}

// SendAnnounce sends a BGP UPDATE message for announcing a route.
// Eliminates large buffer allocations by writing directly to session buffer.
// Returns ErrNotConnected if no session is active.
//
// RFC 4271 Section 4.3 - UPDATE Message Format.
// RFC 4760 Section 3 - MP_REACH_NLRI for IPv6 routes.
// RFC 7911 - ADD-PATH encoding based on negotiated capabilities.
//
// RFC 2545 Section 3: the link-local half of the Next Hop field is decided here,
// because the section's condition is a property of this session and this next hop
// rather than of the route the caller describes. linkLocalNextHopFor
// (link_scope.go) answers it against the host interface table, and returns the
// zero Addr for every case that must carry the global address alone.
func (p *Peer) SendAnnounce(route bgptypes.RouteSpec, localAS uint32) error {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()

	if session == nil {
		return ErrNotConnected
	}

	isIBGP := p.IsIBGP()
	fam := family.IPv4Unicast
	if route.Prefix.Addr().Is6() {
		fam = family.IPv6Unicast
	}
	asn4 := p.asn4()
	addPath := p.addPathFor(fam)
	scopeGen := p.scopeGeneration.Load()
	linkLocal := p.linkLocalNextHopFor(session, route.NextHop.Addr, fam)

	if err := session.sendAnnounceStamped(route, linkLocal, localAS, isIBGP, asn4, addPath, scopeGen); err != nil {
		return err
	}
	return nil
}

// sendWithdraw sends a BGP UPDATE message for withdrawing a route.
// Eliminates large buffer allocations by writing directly to session buffer.
// Returns ErrNotConnected if no session is active.
//
// RFC 4271 Section 4.3 - UPDATE Message Format (Withdrawn Routes for IPv4).
// RFC 4760 Section 4 - MP_UNREACH_NLRI for IPv6 withdrawals.
// RFC 7911 - ADD-PATH encoding based on negotiated capabilities.
func (p *Peer) sendWithdraw(prefix netip.Prefix) error {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()

	if session == nil {
		return ErrNotConnected
	}

	fam := family.IPv4Unicast
	if prefix.Addr().Is6() {
		fam = family.IPv6Unicast
	}
	addPath := p.addPathFor(fam)

	if err := session.sendWithdraw(prefix, addPath); err != nil {
		return err
	}
	return nil
}

// sendRawUpdateBody sends a pre-encoded UPDATE message body (without BGP header).
// Used for zero-copy forwarding when encoding contexts match.
// Returns ErrNotConnected if no session is active.
func (p *Peer) sendRawUpdateBody(body []byte) error {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()

	if session == nil {
		return ErrNotConnected
	}

	return session.sendRawUpdateBody(body)
}

// SendRawMessage sends raw bytes to the peer.
// If msgType is 0, payload is a full BGP packet.
// If msgType is non-zero, payload is message body only.
func (p *Peer) SendRawMessage(msgType uint8, payload []byte) error {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()

	if session == nil {
		return ErrNotConnected
	}

	return session.SendRawMessage(msgType, payload)
}

// sendRefreshMarker writes a BoRR or EoRR ROUTE-REFRESH message, marker, in
// its place among the routes of the refresh it brackets, and counts it once it
// reaches the socket. The marker belongs to session, the one its caller chose:
// when the peer has left that session it answers ErrNotConnected, and the
// peer's next session neither receives the marker nor queues it. Neither does a
// next connection of session itself (Session.sendRouteRefresh).
//
// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the
// entire Adj-RIB-Out to the peer, it MUST send an EoRR message." While the
// initial sync holds the queueing gate, the refresh's routes wait in opQueue
// (shouldQueue), so a marker written at once would reach the wire before them,
// and the peer would purge those routes as stale on the EoRR. The marker joins
// the same queue instead, and the drain writes it in order. The gate is read and
// the marker appended under one p.mu hold, as the drains read and clear them, so
// no drain can finish between the two.
//
// Returns ErrOpQueueFull when the queue is at its cap and the marker was not
// queued. Safe for concurrent use.
func (p *Peer) sendRefreshMarker(marker []byte, session *Session) error {
	if session == nil {
		return ErrNotConnected
	}
	p.mu.Lock()
	if p.session != session {
		p.mu.Unlock()
		return ErrNotConnected
	}
	gateClosed := session.sendingInitialRoutes.Load() != 0
	if gateClosed || len(p.opQueue) > 0 {
		if len(p.opQueue) >= p.opQueueMax {
			size, limit := len(p.opQueue), p.opQueueMax
			p.mu.Unlock()
			routesLogger().Warn("opQueue full, dropping route refresh marker", "peer", p.settings.Address, "queueSize", size, "code", codeDoctorBGPOpQueueFull)
			p.raiseOpQueueFull(size, limit, "route-refresh marker")
			return ErrOpQueueFull
		}
		p.opQueue = append(p.opQueue, peerOp{Type: PeerOpRefreshMarker, Marker: marker, MarkerSession: session})
		p.mu.Unlock()
		return nil
	}
	p.mu.Unlock()

	return p.sendQueuedRefreshMarker(marker, session)
}

// sendQueuedRefreshMarker writes marker on session and counts it. A nil session
// is ErrNotConnected, and so is one that left Established. Called with p.mu NOT
// held: the drains release it around every send.
func (p *Peer) sendQueuedRefreshMarker(marker []byte, session *Session) error {
	if session == nil {
		return ErrNotConnected
	}
	if err := session.sendRouteRefresh(marker); err != nil {
		return err
	}
	p.incrRefreshSent()
	return nil
}

// sendUpdateWithSplit sends an UPDATE, splitting via Splitter.Split when it
// exceeds maxSize. The addPath parameter must match the encoding used to build
// the UPDATE's NLRIs. Returns nil on success, the first error encountered
// otherwise.
//
// Each chunk is handed to the session's writer (which copies synchronously through
// WriteTo) before the next chunk is built -- this satisfies the splitter's
// scratch-aliasing lifetime invariant (see Update type doc).
//
// RFC 4271 Section 4.3: Each split UPDATE is self-contained with full attributes.
// RFC 7911: Add-Path requires 4-byte path identifier before each NLRI.
// RFC 8654: Respects peer's max message size (4096 or 65535).
//
// A nil update means the builder REJECTED the build: the message did not fit its
// pooled 4096-byte slot and no bytes were produced (buildQueuedAnnounceLocked,
// buildBatchWithdrawUpdate, buildBatchAnnounceUpdate). Splitter.Split would dereference
// it, so the nil is turned into errBuildRejected here, at the single choke point
// every send passes through, rather than repeated at each builder's call site.
//
// It is the session's method, so every chunk stays on the session used to
// resolve and encode it, even if the peer installs a replacement connection
// meanwhile.
func (session *Session) sendUpdateWithSplit(ctx context.Context, update *message.Update, maxSize int, addPath bool, replay bgptypes.ReplayKind) error {
	return session.sendUpdateOwnedWithSplit(ctx, update, maxSize, addPath, replay, nil, (*Session).writeUpdate)
}

// sendUpdateOwnedWithSplit borrows the producer through every synchronous chunk.
// The caller MUST keep owner alive; sendUpdateCounted MUST clear it under writeMu.
// A failure retains completed input chunks. If the failing callback itself
// committed output after export policy transformed it, partial says that no
// input-prefix boundary can be inferred from the completed-chunk count.
func (session *Session) sendUpdateOwnedWithSplit(ctx context.Context, update *message.Update, maxSize int, addPath bool, replay bgptypes.ReplayKind, owner *fwdItem, writeUpdate func(*Session, *message.Update) error) error {
	if update == nil {
		return errBuildRejected
	}
	if session == nil {
		return ErrNotConnected
	}
	split := func(each func(*message.Update) error) error {
		s := message.GetSplitter()
		defer message.PutSplitter(s)
		return s.Split(update, maxSize, func(family.Family) bool { return addPath }, each)
	}
	tried := 0
	completed := 0
	partial := false
	if err := split(func(chunk *message.Update) error {
		tried++
		var counts updateSendCounts
		if err := session.sendUpdateCounted(ctx, chunk, &counts, replay, owner, writeUpdate); err != nil {
			partial = counts.updates != 0
			return err
		}
		completed++
		return nil
	}); err != nil {
		session.noteUntried(owner, update, err, tried, split)
		return &splitUpdateFailure{cause: fmt.Errorf("splitting update: %w", err), completed: completed, partial: partial}
	}
	return nil
}

// splitUpdateFailure is a failed split, never a success value. Its cause MUST
// be non-nil and its completed count includes only callbacks that returned
// successfully. partial means the failing callback committed transformed output,
// so a caller MUST NOT infer an unsent source suffix from completed alone.
type splitUpdateFailure struct {
	cause     error
	completed int
	partial   bool
}

func (e *splitUpdateFailure) Error() string { return e.cause.Error() }
func (e *splitUpdateFailure) Unwrap() error { return e.cause }

// errBuildRejected reports that a builder could not encode an UPDATE into its
// pooled build buffer, so nothing was sent. The route is lost, the SESSION is not:
// the failure belongs to this one message (see isRouteScopedSendError).
var errBuildRejected = errors.New("update build rejected: message does not fit the build buffer")

// isRouteScopedSendError reports whether err condemns only the message that was
// being sent, as opposed to the connection carrying it. The queue drains skip the
// offending route and keep going for these, and tear the session down for anything
// else -- so mis-classifying a connection error as route-scoped spins the drain
// loop against a dead socket, and the reverse drops a session over one unencodable
// route.
func isRouteScopedSendError(err error) bool {
	return errors.Is(err, message.ErrAttributesTooLarge) ||
		errors.Is(err, message.ErrNLRITooLarge) ||
		errors.Is(err, message.ErrMPOverheadTooLarge) ||
		errors.Is(err, errBuildRejected) ||
		errors.Is(err, message.ErrUnicastNextHopUnusable)
}

// sendBodyOwnedWithSplit reconstructs a *message.Update from a flat UPDATE body
// (RFC 4271 Section 4.3: withdrawn-length + withdrawn + attr-length + attrs +
// NLRI) and sends it with message splitting and an explicit writer owner
// (e.g. send-scoped configStatic attribution for configured static withdrawals).
// The section slices are copied because the caller's flat body is
// pooled/transient.
func (session *Session) sendBodyOwnedWithSplit(ctx context.Context, body []byte, maxSize int, addPath bool, replay bgptypes.ReplayKind, owner *fwdItem) error {
	sec, err := wire.ParseUpdateSections(body)
	if err != nil {
		return fmt.Errorf("parse modified update body: %w", err)
	}
	u := &message.Update{
		WithdrawnRoutes: append([]byte(nil), sec.Withdrawn(body)...),
		PathAttributes:  append([]byte(nil), sec.Attrs(body)...),
		NLRI:            append([]byte(nil), sec.NLRI(body)...),
	}
	return session.sendUpdateOwnedWithSplit(ctx, u, maxSize, addPath, replay, owner, (*Session).writeUpdate)
}

// pauseReading pauses reading from this peer's session.
// If no active session exists, this is a no-op.
func (p *Peer) pauseReading() {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()

	if session == nil {
		return
	}

	session.Pause()
	peerLogger().Debug("read paused", "peer", p.settings.Address)
}

// resumeReading resumes reading from this peer's session.
// If no active session exists, this is a no-op.
func (p *Peer) resumeReading() {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()

	if session == nil {
		return
	}

	session.Resume()
	peerLogger().Debug("read resumed", "peer", p.settings.Address)
}

// isReadPaused reports whether this peer's session read loop is paused.
// Returns false if no active session exists.
func (p *Peer) isReadPaused() bool {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()

	if session == nil {
		return false
	}

	return session.IsPaused()
}
