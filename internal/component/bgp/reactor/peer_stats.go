// Design: docs/architecture/api/architecture.md — peer statistics for operational commands
// Overview: peer.go — Peer struct and FSM state machine

package reactor

import (
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Message-type label values, the `type` label of
// ze_peer_messages_received_total and _sent_total. msgTypeNames must list
// exactly this set, because the metric cleanup for a removed peer deletes by
// label value: a value the emitters stamp and the cleanup does not name is a
// series that outlives the peer it belongs to.
//
// Only msgTypeUpdate had a constant until 2026-09-20, and the cleanup restated
// the other five as its own literals. One of them had drifted: the emitters
// write `refresh` for a ROUTE-REFRESH and the cleanup deleted `route_refresh`,
// a series nothing ever created, so a removed peer kept its two refresh
// counters forever under a `peer` label an operator can recreate with
// different config.
// enumeration: exempt (these are allowed metric labels, including eor and refresh; the decode command's type enumeration does not define them)
const (
	msgTypeUpdate       = "update"
	msgTypeKeepalive    = "keepalive"
	msgTypeEOR          = "eor"
	msgTypeOpen         = "open"
	msgTypeNotification = "notification"
	msgTypeRefresh      = "refresh"
)

// Notification error-code names, as notificationCodeLabel renders RFC 4271
// Section 4.5 error codes for the ze_peer_notifications_*_total `code` label.
// They are a separate vocabulary from the message-type labels above: an
// operator reading code=update is reading "UPDATE Message Error", not "an
// UPDATE was seen". notifCodeNames must list exactly this set, because the
// metric cleanup for a removed peer deletes by label value.
const (
	notifCodeNameHeader    = "header"
	notifCodeNameOpen      = "open"
	notifCodeNameUpdate    = "update"
	notifCodeNameHoldTimer = "hold-timer"
	notifCodeNameFSM       = "fsm"
	notifCodeNameCease     = "cease"
	notifCodeNameOther     = "other"
)

// PeerStats holds a snapshot of per-peer counters.
// Updates = per UPDATE message (engine level, no content parsing).
// Keepalives = per KEEPALIVE message.
// EOR = End-of-RIB markers (RFC 4724) that reached the socket; see incrEORSent
// for the contract and for why the value is per-peer lifetime, not per-session.
// NLRI-level counters (announce vs withdraw) belong in the RIB plugin.
type PeerStats struct {
	UpdatesReceived    uint32
	UpdatesSent        uint32
	KeepalivesReceived uint32
	KeepalivesSent     uint32
	EORReceived        uint32
	EORSent            uint32

	OpensReceived         uint32
	OpensSent             uint32
	NotificationsReceived uint32
	NotificationsSent     uint32
	RefreshReceived       uint32
	RefreshSent           uint32

	// Lifetime counters (survive ClearStats).
	ConnectionsEstablished uint32
	ConnectionsDropped     uint32

	// ConnectRetryCounter is RFC 4271 Section 8 mandatory session attribute 2,
	// "the number of times a BGP peer has tried to establish a peer session".
	// The FSM §8.2.2 handlers own it; ClearStats does not touch it, because
	// only the RFC's own zero clauses (an operator start or stop) may reset it.
	ConnectRetryCounter uint32

	// Last notification details (survive ClearStats).
	// LastNotifDirection carries whether the record exists at all, so
	// plugin.NotifNone is the "this peer never had one" answer and
	// LastNotifTime is not read for that question.
	LastNotifCode      uint8
	LastNotifSubcode   uint8
	LastNotifDirection plugin.NotifDirection
	LastNotifTime      time.Time

	// Last close ze made by itself with no NOTIFICATION built (survives
	// ClearStats). plugin.CloseCauseNone is the "this peer never had one"
	// answer, and LastCloseCauseTime is not read for that question.
	LastCloseCause     plugin.CloseCause
	LastCloseCauseTime time.Time

	// Activity timestamps.
	LastReadTime  time.Time
	LastWriteTime time.Time
}

// peerCounters holds atomic counters for per-peer statistics.
// Embedded in Peer for lock-free increment from hot paths.
// NLRI-level counters (announce vs withdraw) are tracked by the RIB plugin.
type peerCounters struct {
	wireMessages wireMessageCounts

	updatesReceived    atomic.Uint32
	updatesSent        atomic.Uint32
	keepalivesReceived atomic.Uint32
	keepalivesSent     atomic.Uint32
	eorReceived        atomic.Uint32
	eorSent            atomic.Uint32
	establishedAt      atomic.Int64 // UnixNano; 0 = not established

	opensReceived         atomic.Uint32
	opensSent             atomic.Uint32
	notificationsReceived atomic.Uint32
	notificationsSent     atomic.Uint32
	refreshReceived       atomic.Uint32
	refreshSent           atomic.Uint32

	// Lifetime counters (not reset by ClearStats).
	connectionsEstablished atomic.Uint32
	connectionsDropped     atomic.Uint32
	lastEstablishedExit    atomic.Int64 // UnixNano; maintained across reconnects.

	// One immutable record gives the writers and the command snapshot a
	// coherent direction, code, subcode and time without shared locks.
	lastNotification atomic.Pointer[peerNotification]

	// Last close with no NOTIFICATION built (not reset by ClearStats).
	lastCloseCause     atomic.Uint32 // plugin.CloseCause stored in uint32
	lastCloseCauseTime atomic.Int64  // UnixNano

	// Activity timestamps.
	lastReadTime  atomic.Int64 // UnixNano
	lastWriteTime atomic.Int64 // UnixNano
}

type peerNotification struct {
	direction plugin.NotifDirection
	code      uint8
	subcode   uint8
	at        time.Time
}

// wireMessageCounts counts complete transport frames, regardless of their type.
type wireMessageCounts struct {
	received atomic.Uint64
	sent     atomic.Uint64
}

// sessionMessageCounts tracks per-kind complete BGP wire frames on one physical
// Session. Counts reset naturally when the session is replaced, End-of-RIB is
// counted once as an UPDATE, and late callbacks stay bound to their session.
// Safe for concurrent use.
type sessionMessageCounts struct {
	openSent             atomic.Uint64
	openReceived         atomic.Uint64
	notificationSent     atomic.Uint64
	notificationReceived atomic.Uint64
	keepaliveSent        atomic.Uint64
	keepaliveReceived    atomic.Uint64
	updateSent           atomic.Uint64
	updateReceived       atomic.Uint64
	refreshSent          atomic.Uint64
	refreshReceived      atomic.Uint64
}

func (c *sessionMessageCounts) addReceived(kind msgtype.MessageType) {
	switch kind {
	case msgtype.TypeOPEN:
		c.openReceived.Add(1)
	case msgtype.TypeUPDATE:
		c.updateReceived.Add(1)
	case msgtype.TypeNOTIFICATION:
		c.notificationReceived.Add(1)
	case msgtype.TypeKEEPALIVE:
		c.keepaliveReceived.Add(1)
	case msgtype.TypeROUTEREFRESH:
		c.refreshReceived.Add(1)
	default:
		// Open wire enum: unrecognized message types do not increment a known kind.
	}
}

func (c *sessionMessageCounts) addSent(kind msgtype.MessageType) {
	switch kind {
	case msgtype.TypeOPEN:
		c.openSent.Add(1)
	case msgtype.TypeUPDATE:
		c.updateSent.Add(1)
	case msgtype.TypeNOTIFICATION:
		c.notificationSent.Add(1)
	case msgtype.TypeKEEPALIVE:
		c.keepaliveSent.Add(1)
	case msgtype.TypeROUTEREFRESH:
		c.refreshSent.Add(1)
	default:
		// Open wire enum: unrecognized message types do not increment a known kind.
	}
}

func (c *sessionMessageCounts) snapshot() plugin.SessionMessageCounts {
	return plugin.SessionMessageCounts{
		OpenSent:             c.openSent.Load(),
		OpenReceived:         c.openReceived.Load(),
		NotificationSent:     c.notificationSent.Load(),
		NotificationReceived: c.notificationReceived.Load(),
		KeepaliveSent:        c.keepaliveSent.Load(),
		KeepaliveReceived:    c.keepaliveReceived.Load(),
		UpdateSent:           c.updateSent.Load(),
		UpdateReceived:       c.updateReceived.Load(),
		RefreshSent:          c.refreshSent.Load(),
		RefreshReceived:      c.refreshReceived.Load(),
	}
}

// sessionPrefixCounts tracks cumulative validated NLRI announcements and
// withdrawals observed on one physical Session before policy, and publishes
// each family's routes-received: the size of the session's received route set
// (prefixCounts.setLen, session_prefix_set.go). Safe for concurrent use.
type sessionPrefixCounts struct {
	received  atomic.Uint64
	withdrawn atomic.Uint64

	// routes holds one counter per family the session has published. The
	// session read goroutine is its only writer: it stores into a family's
	// existing counter, and replaces the list, copied, only to add a family it
	// has not published before, so a reader loads the list and its counters
	// with no lock and never touches the sets.
	routes atomic.Pointer[[]familyRouteCounter]
}

// familyRouteCounter is one family's published routes-received.
type familyRouteCounter struct {
	fk     uint32
	routes *atomic.Int64
}

func (c *sessionPrefixCounts) add(received, withdrawn uint64) {
	if received > 0 {
		c.received.Add(received)
	}
	if withdrawn > 0 {
		c.withdrawn.Add(withdrawn)
	}
}

// publishRoutes publishes fk's routes-received. MUST be called only from the
// session read goroutine, the list's one writer.
func (c *sessionPrefixCounts) publishRoutes(fk uint32, routes int) {
	if list := c.routes.Load(); list != nil {
		for _, counter := range *list {
			if counter.fk == fk {
				counter.routes.Store(int64(routes))
				return
			}
		}
	}
	// A family seen for the first time on this session: a cold path, once per
	// family.
	var grown []familyRouteCounter
	if list := c.routes.Load(); list != nil {
		grown = append(grown, *list...)
	}
	counter := familyRouteCounter{fk: fk, routes: new(atomic.Int64)}
	counter.routes.Store(int64(routes))
	grown = append(grown, counter)
	c.routes.Store(&grown)
}

func (c *sessionPrefixCounts) snapshot() plugin.SessionPrefixCounts {
	out := plugin.SessionPrefixCounts{
		Received:  c.received.Load(),
		Withdrawn: c.withdrawn.Load(),
	}
	list := c.routes.Load()
	if list == nil {
		return out
	}
	out.RoutesReceived = make([]plugin.FamilyRouteCount, 0, len(*list))
	for _, counter := range *list {
		out.RoutesReceived = append(out.RoutesReceived, plugin.FamilyRouteCount{
			Family: familyFromKey(counter.fk),
			Routes: uint64(counter.routes.Load()), //nolint:gosec // a set size, never negative
		})
	}
	return out
}

// Stats returns a snapshot of the peer's counters.
func (p *Peer) Stats() PeerStats {
	stats := PeerStats{
		UpdatesReceived:        p.counters.updatesReceived.Load(),
		UpdatesSent:            p.counters.updatesSent.Load(),
		KeepalivesReceived:     p.counters.keepalivesReceived.Load(),
		KeepalivesSent:         p.counters.keepalivesSent.Load(),
		EORReceived:            p.counters.eorReceived.Load(),
		EORSent:                p.counters.eorSent.Load(),
		OpensReceived:          p.counters.opensReceived.Load(),
		OpensSent:              p.counters.opensSent.Load(),
		NotificationsReceived:  p.counters.notificationsReceived.Load(),
		NotificationsSent:      p.counters.notificationsSent.Load(),
		RefreshReceived:        p.counters.refreshReceived.Load(),
		RefreshSent:            p.counters.refreshSent.Load(),
		ConnectionsEstablished: p.counters.connectionsEstablished.Load(),
		ConnectionsDropped:     p.counters.connectionsDropped.Load(),
		ConnectRetryCounter:    p.connectRetryCounter.Load(),
		LastCloseCause:         plugin.CloseCause(p.counters.lastCloseCause.Load()),
	}
	if notification := p.counters.lastNotification.Load(); notification != nil {
		stats.LastNotifCode = notification.code
		stats.LastNotifSubcode = notification.subcode
		stats.LastNotifDirection = notification.direction
		stats.LastNotifTime = notification.at
	}
	if ns := p.counters.lastCloseCauseTime.Load(); ns != 0 {
		stats.LastCloseCauseTime = time.Unix(0, ns)
	}
	if ns := p.counters.lastReadTime.Load(); ns != 0 {
		stats.LastReadTime = time.Unix(0, ns)
	}
	if ns := p.counters.lastWriteTime.Load(); ns != 0 {
		stats.LastWriteTime = time.Unix(0, ns)
	}
	return stats
}

const unknownLabel = "unknown"

// peerAddrLabel returns the peer address string for Prometheus labels.
// Uses a cached string computed at peer creation to avoid repeated
// netip.Addr.String() allocations on the hot path.
func (p *Peer) peerAddrLabel() string {
	if p.addrString == "" {
		return unknownLabel
	}
	return p.addrString
}

// incrUpdatesReceived increments the received UPDATE counter.
// Also increments the per-peer Prometheus counter with type label.
func (p *Peer) incrUpdatesReceived() {
	p.counters.updatesReceived.Add(1)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		p.reactor.rmetrics.peerMsgRecv.With(p.peerAddrLabel(), msgTypeUpdate, p.networkInstanceLabel()).Inc()
	}
}

// incrUpdatesSent increments the sent UPDATE counter.
// Also increments the per-peer Prometheus counter with type label.
func (p *Peer) incrUpdatesSent() {
	p.counters.updatesSent.Add(1)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		p.reactor.rmetrics.peerMsgSent.With(p.peerAddrLabel(), msgTypeUpdate, p.networkInstanceLabel()).Inc()
	}
}

// incrKeepalivesReceived increments the received KEEPALIVE counter.
// Also increments the per-peer Prometheus counter with type label.
func (p *Peer) incrKeepalivesReceived() {
	p.counters.keepalivesReceived.Add(1)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		p.reactor.rmetrics.peerMsgRecv.With(p.peerAddrLabel(), msgTypeKeepalive, p.networkInstanceLabel()).Inc()
	}
}

// incrKeepalivesSent increments the sent KEEPALIVE counter.
// Also increments the per-peer Prometheus counter with type label.
func (p *Peer) incrKeepalivesSent() {
	p.counters.keepalivesSent.Add(1)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		p.reactor.rmetrics.peerMsgSent.With(p.peerAddrLabel(), msgTypeKeepalive, p.networkInstanceLabel()).Inc()
	}
}

// incrEORReceived increments the received End-of-RIB counter.
// Also increments the per-peer Prometheus counter with type label.
func (p *Peer) incrEORReceived() {
	p.counters.eorReceived.Add(1)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		p.reactor.rmetrics.peerMsgRecv.With(p.peerAddrLabel(), msgTypeEOR, p.networkInstanceLabel()).Inc()
	}
}

// incrEORSent increments the sent End-of-RIB counter.
// Also increments the per-peer Prometheus counter with type label.
//
// CONTRACT: call this ONLY after the EOR send returned nil. eorSent counts
// End-of-RIB markers that reached the socket, never sends that were attempted:
// operators read it as "the peer has been told the initial RIB is complete" via
// `show bgp peer | limit name <name>`, `show bgp`, and the CLI dashboard. Compiled
// functional observers use it as an "end-of-RIB is on the wire" barrier before
// asserting the frame. Incrementing on a discarded error makes that claim false
// while looking healthy.
//
// It is a per-peer LIFETIME counter, not per-session: it is reset only by
// ClearStats, which runs when the peer object stops (peer_run.go cleanup), so
// it accumulates across session flaps. A value above the negotiated family count
// means the peer re-established, or that a second producer emitted an
// establishment EOR for a family this peer already covered.
func (p *Peer) incrEORSent() {
	p.counters.eorSent.Add(1)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		p.reactor.rmetrics.peerMsgSent.With(p.peerAddrLabel(), msgTypeEOR, p.networkInstanceLabel()).Inc()
	}
}

// notificationCodeLabel maps a BGP notification error code (RFC 4271 Section 4.5)
// to a bounded label string for Prometheus. Unknown codes map to "other" to prevent
// unbounded label cardinality from malformed or future code values.
func notificationCodeLabel(code uint8) string {
	switch code {
	case 1:
		return notifCodeNameHeader
	case 2:
		return notifCodeNameOpen
	case 3:
		return notifCodeNameUpdate
	case 4:
		return notifCodeNameHoldTimer
	case 5:
		return notifCodeNameFSM
	case 6:
		return notifCodeNameCease
	default: // Intentional: unknown/future codes bucketed to bound cardinality.
		return notifCodeNameOther
	}
}

// incrOpensReceived increments the received OPEN counter.
func (p *Peer) incrOpensReceived() {
	p.counters.opensReceived.Add(1)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		p.reactor.rmetrics.peerMsgRecv.With(p.peerAddrLabel(), msgTypeOpen, p.networkInstanceLabel()).Inc()
	}
}

// incrOpensSent increments the sent OPEN counter.
func (p *Peer) incrOpensSent() {
	p.counters.opensSent.Add(1)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		p.reactor.rmetrics.peerMsgSent.With(p.peerAddrLabel(), msgTypeOpen, p.networkInstanceLabel()).Inc()
	}
}

// sessionOwnsStats keeps an independent incoming connection from replacing the
// incumbent's last-error or notification-exchanged record. With no incumbent,
// the sole connection (including standalone diagnostic sessions) owns it.
func (p *Peer) sessionOwnsStats(session *Session) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.session == nil || p.session == session
}

// attachStatsCallbacks installs every statistics hook before TCP starts. They
// stay immutable for the Session's lifetime, including candidate adoption:
// SendHold and periodic KEEPALIVE callbacks need not be stopped or rebound.
func (p *Peer) attachStatsCallbacks(session *Session) {
	session.onNotifSent = func(code, subcode uint8, delivered bool) {
		if p.sessionOwnsStats(session) {
			p.recordNotificationSend(code, subcode, delivered)
		}
	}
	session.onNotifRecv = func(code, subcode uint8) {
		if p.sessionOwnsStats(session) {
			p.incrNotificationReceived(code, subcode)
		}
	}
	session.onWriteBudgetExpired = func() {
		if p.sessionOwnsStats(session) {
			p.recordWriteBudgetClose()
		}
	}
	// OPEN counters describe all admitted wire exchanges, including losers.
	session.onOpenSent = p.incrOpensSent
	session.onOpenRecv = p.incrOpensReceived
	session.onRefreshRecv = p.incrRefreshReceived
	session.onRead = p.touchLastRead
	session.onWrite = p.touchLastWrite
	session.onNegotiated = func(holdSec, keepaliveSec uint32) {
		p.mu.RLock()
		defer p.mu.RUnlock()
		if p.session != session {
			return
		}
		p.negotiatedHoldTime.Store(holdSec)
		p.negotiatedKeepaliveTime.Store(keepaliveSec)
	}
}

// recordWriteBudgetClose is the session's onWriteBudgetExpired hook: it stores
// that ze closed this session because the peer accepted no data for a write
// budget, so `show bgp` answers why the session ended when no
// NOTIFICATION could say it. It stores two atomics and takes no lock, because
// the session calls it under its write lock.
func (p *Peer) recordWriteBudgetClose() {
	p.counters.lastCloseCause.Store(uint32(plugin.CloseCauseWriteBudget))
	p.counters.lastCloseCauseTime.Store(p.clock.Now().UnixNano())
}

func (p *Peer) recordNotification(code, subcode uint8, direction plugin.NotifDirection) {
	p.counters.lastNotification.Store(&peerNotification{
		direction: direction,
		code:      code,
		subcode:   subcode,
		at:        p.clock.Now(),
	})
}

// closingNotification answers the NOTIFICATION that closed this session: the
// last one recorded, when it crossed the wire. A NOTIFICATION ze built and
// could not send (NotifSendFailed) told the peer nothing, so it answers
// NotifNone rather than a direction the peer never saw.
func (p *Peer) closingNotification() plugin.CloseNotification {
	notification := p.counters.lastNotification.Load()
	if notification == nil {
		return plugin.CloseNotification{Direction: plugin.NotifNone}
	}
	if notification.direction != plugin.NotifSent && notification.direction != plugin.NotifReceived {
		return plugin.CloseNotification{Direction: plugin.NotifNone}
	}
	return plugin.CloseNotification{
		Direction: notification.direction,
		Code:      notification.code,
		Subcode:   notification.subcode,
	}
}

// recordNotificationSend is the session's onNotifSent hook. The session calls
// it after every NOTIFICATION write, delivered or not, and the two outcomes
// are different states rather than one state and a silence.
//
// RFC 9384 Section 4: "When there is a total loss of connectivity between two
// BGP speakers, it may not have been possible for the Cease NOTIFICATION
// message to have been sent.  Even so, BGP speakers SHOULD provide this reason
// as part of their operational state."
// So a NOTIFICATION that never left counts as a reason and not as a message.
func (p *Peer) recordNotificationSend(code, subcode uint8, delivered bool) {
	if delivered {
		p.incrNotificationSent(code, subcode)
		return
	}
	p.recordNotificationUnsent(code, subcode)
}

// recordNotificationUnsent records a NOTIFICATION ze built and could not put
// on the wire, so `show bgp` answers WHY the session ended instead of
// answering what a healthy peer answers.
//
// It counts no message: notificationsSent counts octets that left, the
// notification-sent report says ze told the peer, and neither happened. It
// leaves notificationExchanged false, so the FSM Established->Idle handler
// still raises session-dropped -- the wire really did go away, and that event
// is the one an operator watches for it.
func (p *Peer) recordNotificationUnsent(code, subcode uint8) {
	p.recordNotification(code, subcode, plugin.NotifSendFailed)
}

// incrNotificationSent increments the sent NOTIFICATION counter with code/subcode
// labels and pushes a notification-sent error event onto the report bus.
// Sets p.notificationExchanged so the FSM Established->Idle transition handler
// in peer_run.go can suppress the duplicate session-dropped error.
func (p *Peer) incrNotificationSent(code, subcode uint8) {
	p.counters.notificationsSent.Add(1)
	p.recordNotification(code, subcode, plugin.NotifSent)
	p.notificationExchanged.Store(true)
	raiseNotificationError("sent", p.peerAddrLabel(), code, subcode)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		instLabel := p.networkInstanceLabel()
		p.reactor.rmetrics.notifSent.With(
			p.peerAddrLabel(),
			notificationCodeLabel(code),
			textbuf.StringUint8(subcode),
			instLabel,
		).Inc()
		p.reactor.rmetrics.peerMsgSent.With(p.peerAddrLabel(), msgTypeNotification, instLabel).Inc()
	}
}

// incrNotificationReceived increments the received NOTIFICATION counter with
// code/subcode labels and pushes a notification-received error event onto the
// report bus. Sets p.notificationExchanged so the FSM Established->Idle
// transition handler in peer_run.go can suppress the duplicate session-dropped
// error.
func (p *Peer) incrNotificationReceived(code, subcode uint8) {
	p.counters.notificationsReceived.Add(1)
	p.recordNotification(code, subcode, plugin.NotifReceived)
	p.notificationExchanged.Store(true)
	raiseNotificationError("received", p.peerAddrLabel(), code, subcode)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		instLabel := p.networkInstanceLabel()
		p.reactor.rmetrics.notifRecv.With(
			p.peerAddrLabel(),
			notificationCodeLabel(code),
			textbuf.StringUint8(subcode),
			instLabel,
		).Inc()
		p.reactor.rmetrics.peerMsgRecv.With(p.peerAddrLabel(), msgTypeNotification, instLabel).Inc()
	}
}

// incrRefreshReceived increments the received ROUTE-REFRESH counter.
func (p *Peer) incrRefreshReceived() {
	p.counters.refreshReceived.Add(1)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		p.reactor.rmetrics.peerMsgRecv.With(p.peerAddrLabel(), msgTypeRefresh, p.networkInstanceLabel()).Inc()
	}
}

// incrRefreshSent increments the sent ROUTE-REFRESH counter.
func (p *Peer) incrRefreshSent() {
	p.counters.refreshSent.Add(1)
	if p.reactor != nil && p.reactor.rmetrics != nil {
		p.reactor.rmetrics.peerMsgSent.With(p.peerAddrLabel(), msgTypeRefresh, p.networkInstanceLabel()).Inc()
	}
}

// incrConnectionsEstablished increments the lifetime connections-established counter.
func (p *Peer) incrConnectionsEstablished() {
	p.counters.connectionsEstablished.Add(1)
}

// incrConnectionsDropped increments the lifetime connections-dropped counter.
func (p *Peer) incrConnectionsDropped() {
	p.counters.lastEstablishedExit.Store(p.clock.Now().UnixNano())
	p.counters.connectionsDropped.Add(1)
}

// touchLastRead records the current time as the last message read time.
func (p *Peer) touchLastRead() {
	p.counters.lastReadTime.Store(p.clock.Now().UnixNano())
}

// touchLastWrite records the current time as the last message write time.
func (p *Peer) touchLastWrite() {
	p.counters.lastWriteTime.Store(p.clock.Now().UnixNano())
}

// setEstablishedNow records the current time as session establishment time
// and increments the lifetime connections-established counter.
func (p *Peer) setEstablishedNow() {
	p.counters.establishedAt.Store(p.clock.Now().UnixNano())
	p.incrConnectionsEstablished()
}

// EstablishedAt returns the time the session was established.
// Returns zero time if not established.
func (p *Peer) EstablishedAt() time.Time {
	ns := p.counters.establishedAt.Load()
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, ns)
}

// ClearStats resets per-session counters and the established timestamp.
// Called on session teardown to start fresh for the next session.
// Lifetime counters (wire messages, connections, flaps, last notification) are preserved.
func (p *Peer) ClearStats() {
	p.counters.updatesReceived.Store(0)
	p.counters.updatesSent.Store(0)
	p.counters.keepalivesReceived.Store(0)
	p.counters.keepalivesSent.Store(0)
	p.counters.eorReceived.Store(0)
	p.counters.eorSent.Store(0)
	p.counters.establishedAt.Store(0)
	p.counters.opensReceived.Store(0)
	p.counters.opensSent.Store(0)
	p.counters.notificationsReceived.Store(0)
	p.counters.notificationsSent.Store(0)
	p.counters.refreshReceived.Store(0)
	p.counters.refreshSent.Store(0)
	p.counters.lastReadTime.Store(0)
	p.counters.lastWriteTime.Store(0)
}

// peerStateNames lists all PeerState.String() values for metric label cleanup.
var peerStateNames = []string{
	peerStateNameStopped, peerStateNameConnecting, peerStateNamePassive,
	peerStateNameEstablished, peerStateNameIdleHold,
}

// msgTypeNames lists every message-type label value the emitters stamp on
// ze_peer_messages_received_total and _sent_total. Used for metric cleanup
// when a peer is removed, which is the only reader that has to know the whole
// set rather than one member of it.
var msgTypeNames = []string{
	msgTypeUpdate, msgTypeKeepalive, msgTypeEOR,
	msgTypeOpen, msgTypeNotification, msgTypeRefresh,
}

// notifCodeNames lists all notification code label values produced by
// notificationCodeLabel. Used for metric cleanup when a peer is removed.
var notifCodeNames = []string{
	notifCodeNameHeader, notifCodeNameOpen, notifCodeNameUpdate, notifCodeNameHoldTimer,
	notifCodeNameFSM, notifCodeNameCease, notifCodeNameOther,
}

// notifSubcodeNames lists common subcodes for metric cleanup.
// Covers 0-14, which spans all standard subcodes across all error codes.
var notifSubcodeNames = []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14"}

// updatePeerStateMetric updates the ze_peer_state Prometheus gauge and
// increments session lifecycle counters (transitions, established, flaps).
func (p *Peer) updatePeerStateMetric(oldState, newState PeerState) {
	if p.reactor == nil || p.reactor.rmetrics == nil {
		return
	}
	m := p.reactor.rmetrics
	addr := p.peerAddrLabel()
	instLabel := p.networkInstanceLabel()

	m.peerState.With(addr, instLabel).Set(float64(newState))
	m.stateTransitions.With(addr, oldState.String(), newState.String(), instLabel).Inc()

	if newState == PeerStateEstablished {
		m.sessionsEstablished.With(addr, instLabel).Inc()
	}
	if oldState == PeerStateEstablished && newState != PeerStateEstablished {
		m.sessionFlaps.With(addr, instLabel).Inc()
		m.sessionDuration.With(addr, instLabel).Set(0)
	}
}
