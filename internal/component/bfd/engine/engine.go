// RFC: standards/rfc/short/rfc5880.md -- engine express-loop owning sessions and timers
// Design: docs/research/bfd-implementation-guide.md -- BIRD express-loop pattern
// Detail: loop.go -- express-loop goroutine and handle type
// Detail: sockets.go -- a loop whose sockets are replaced under its sessions
// Detail: discriminators.go -- the allocator all loops share
//
// Package engine implements the BFD express-loop runtime.
//
// One Loop instance owns:
//
//   - A pool of sessions keyed by api.Key.
//   - A discriminator -> session reverse index for fast Your-Discriminator
//     lookup.
//   - A goroutine ("express loop") that drains the transport's RX channel,
//     fires per-session detection and TX timers, and emits state-change
//     events to subscribers.
//
// Sessions are NOT goroutine-per-session; the BIRD model puts every
// session-level mutation on one dedicated thread, eliminating per-session
// locks and giving the engine exclusive ownership of bfd.* state. The
// trade-off is that the loop has to do its own timer scheduling rather
// than rely on Go's runtime; we use a small-integer poll interval that
// is good enough for sub-second detection times.
package engine

import (
	"errors"
	"math/bits"
	"math/rand/v2"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/auth"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/session"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// PollInterval is how often the express loop wakes up to check timers
// when no packet has arrived. 5 ms gives sub-50-ms detection-time
// resolution at modest CPU cost.
const PollInterval = 5 * time.Millisecond

// SubscribeBuffer is the per-subscriber channel depth. A subscriber that falls
// this far behind loses the oldest queued state change, and never the newest one
// or the fact that the path failed (publishLocked); the engine never blocks on a
// slow consumer.
const SubscribeBuffer = 8

// JitterMaxFraction is the upper bound on per-packet TX interval reduction
// from RFC 5880 Section 6.8.7 ("jittered on a per-packet basis by up to
// 25%"). Exclusive upper bound so the reduction never reaches exactly 25%.
const JitterMaxFraction = 0.25

// JitterMinFractionDetectMultOne is the lower bound on the reduction when
// bfd.DetectMult == 1. RFC 5880 Section 6.8.7: "If bfd.DetectMult is equal
// to 1, the interval ... MUST be no more than 90% of the negotiated
// transmission interval, and MUST be no less than 75%..." -- a reduction
// of at least 10% is required so the receiver cannot time out before the
// next packet arrives.
const JitterMinFractionDetectMultOne = 0.10

// ErrAlreadyStarted is returned by Start when the loop is already running.
var ErrAlreadyStarted = errors.New("bfd: engine already started")

// ErrForeignHandle is returned when a SessionHandle that no Loop made is
// passed to ReleaseSession or UpdateSession.
var ErrForeignHandle = errors.New("bfd: foreign SessionHandle")

// ErrDiscriminatorSpaceExhausted is returned by EnsureSession when no
// free local discriminator can be allocated. The 32-bit space minus
// zero gives 4 294 967 295 slots; this error means every one is taken.
var ErrDiscriminatorSpaceExhausted = errors.New("bfd: local discriminator space exhausted")

// ErrUnknownSession is returned when a SessionHandle method is called
// after the session has been torn down (refcount dropped to zero).
var ErrUnknownSession = errors.New("bfd: session no longer exists")

// ErrAuthMismatch is returned when a request would join a session whose
// authentication configuration differs from the request's (EnsureSession).
// One BFD session carries one authentication configuration. joinAuthCheck
// wraps it with the case it met: what differs, why that refuses the client
// (RFC 5882 Section 4.4: clients of one remote system "MUST share a single BFD
// session"), and the config change that resolves it. Every client logs that
// text as its refusal; errors.Is matches this sentinel for each case.
var ErrAuthMismatch = errors.New("BFD authentication differs from the live session's")

// MetricsHook is the Loop-level notification channel for the BFD
// plugin's Prometheus metrics. The engine calls the hook's methods
// from the express loop goroutine, except the first three, which
// any caller of the loop reaches with l.mu held. Implementations MUST
// be cheap and non-blocking; the hook runs inside the hot path.
type MetricsHook interface {
	// OnSessionAdded counts a session that the loop made, in the state it was
	// made in. A hook installed after a session was made is never told of that
	// session, so the plugin installs its hook before Start.
	OnSessionAdded(state packet.State, mode, vrf string)
	// OnSessionRemoved ends the count of a session, in the state it had last: its
	// entry was removed, or its loop was stopped.
	OnSessionRemoved(state packet.State, mode, vrf string)
	OnStateChange(from, to packet.State, diag packet.Diag, mode, vrf string)
	OnTxPacket(mode string)
	OnRxPacket(mode string)
	OnAuthFailure(mode string)
	// OnSendFailure counts one packet the transport refused to send.
	// packetKind is the label of its sendKind: "control", "echo",
	// "echo-reflect" or "control-source" (warnSendFailedLocked).
	OnSendFailure(mode, packetKind string)
	// OnFirstPacketIgnored counts one packet with Your Discriminator zero
	// dropped because another session of the neighbor sent it
	// (fromAnotherRemoteSession).
	OnFirstPacketIgnored(mode string)
	OnEchoTx(mode string)
	OnEchoRx(mode string)
	OnEchoRTT(mode string, rtt time.Duration)
}

// IssueReporter carries the warnings and error events the engine raises to
// the daemon's report bus. The bfd plugin installs one per loop
// (SetIssueReporter) that forwards through the plugin SDK, because the plugin
// may run forked, and a forked process's own internal/core/report bus is a
// copy the daemon never reads. The engine calls it from the express loop while
// l.mu is held, and from an authentication persister's writer goroutine, so an
// implementation MUST NOT block: each method queues the report and answers
// why it could not, and calls failed later, from its own goroutine, with the
// reason the daemon did not take a queued report. Implementations MUST be
// safe for concurrent use.
type IssueReporter interface {
	RaiseWarning(code, subject, message, fix string, failed func(error)) error
	RaiseError(code, subject, message, fix string, failed func(error)) error
	ClearWarning(code, subject string, failed func(error)) error
}

// errNoIssueReporter answers a raise or a clear on a loop with no
// IssueReporter installed: only a test drives a loop without the plugin.
var errNoIssueReporter = errors.New("bfd: no report-bus reporter is installed on the loop")

// issueSink holds a loop's IssueReporter. Every session entry of the loop
// points at it, so code that holds only an entry (replaceAuth, closeAuth)
// and a persister's writer goroutine reach the reporter installed now. A nil
// sink answers errNoIssueReporter. Safe for concurrent use.
type issueSink struct {
	reporter atomic.Pointer[IssueReporter]
}

func (s *issueSink) load() (IssueReporter, error) {
	if s == nil {
		return nil, errNoIssueReporter
	}
	r := s.reporter.Load()
	if r == nil {
		return nil, errNoIssueReporter
	}
	return *r, nil
}

func (s *issueSink) raiseWarning(code, subject, message, fix string, failed func(error)) error {
	r, err := s.load()
	if err != nil {
		return err
	}
	return r.RaiseWarning(code, subject, message, fix, failed)
}

func (s *issueSink) raiseError(code, subject, message, fix string, failed func(error)) error {
	r, err := s.load()
	if err != nil {
		return err
	}
	return r.RaiseError(code, subject, message, fix, failed)
}

func (s *issueSink) clearWarning(code, subject string, failed func(error)) error {
	r, err := s.load()
	if err != nil {
		return err
	}
	return r.ClearWarning(code, subject, failed)
}

// Loop is the BFD express-loop runtime. Caller MUST call Start exactly
// once and Stop exactly once. EnsureSession and ReleaseSession may be
// called from any goroutine after Start.
//
// Lock order: subsMu MUST NOT be held while acquiring mu. The lock of
// Discriminators is a leaf below mu. The reverse is
// allowed: the express loop holds mu and may call into makeNotify which
// briefly takes subsMu to fan out events. This split prevents the
// notify-callback path from re-entering mu and deadlocking.
type Loop struct {
	transport     transport.Transport
	echoTransport transport.Transport
	clk           clock.Clock

	mu sync.Mutex
	// entries holds every session of the loop, in creation order.
	entries []*sessionEntry
	// sessions finds a session by the identity its creator named
	// (sessionEntry.named). Two live sessions can carry one such identity:
	// a client that pinned an address can leave a session that a client
	// pinned elsewhere then joins, and come back for a session of its own.
	// The map then names the newer session, and entries still holds both.
	sessions map[api.Key]*sessionEntry
	byDiscr  map[uint32]*sessionEntry
	// byKey selects the session of a first packet. reindexLocked rebuilds it
	// from the indexes of every entry.
	byKey map[firstPacketKey]*sessionEntry
	// discriminators gives each session its number. The plugin gives all its loops
	// one allocator (SetDiscriminators).
	discriminators *Discriminators
	// sockets holds the two transports of a loop whose sockets can change
	// (NewReplaceableLoop), nil in a loop that keeps the ones it was made with.
	sockets *socketSet
	// whenEmpty is called when the last session is removed (SetWhenEmpty), nil for
	// no call.
	whenEmpty func()
	// profileAuth resolves a profile name in the config applied now, for
	// this loop's hop mode (SetProfileAuth), nil when none is installed.
	// Guarded by mu.
	profileAuth ProfileAuth

	subsMu      sync.Mutex
	subscribers map[*sessionEntry][]chan api.StateChange

	metricsHook atomic.Pointer[MetricsHook]

	// issues is the loop's report-bus reporter (SetIssueReporter), shared by
	// pointer with every session entry of the loop.
	issues issueSink

	rawCapture atomic.Pointer[RawCaptureRing]

	// serving is the session the express loop is changing now, nil while no
	// session is selected, and servingWork what it is doing (workControl,
	// workEcho, workTimers). The guard reads both after a contained panic to
	// name the unit and to take that session Down (endServedSession). Written
	// and read only on the express-loop goroutine, so they need no lock.
	serving     *sessionEntry
	servingWork string

	stopCh  chan struct{}
	doneCh  chan struct{}
	started atomic.Bool
	stopped atomic.Bool
}

// SetMetricsHook installs a Prometheus notification hook. Passing nil
// clears the hook. Safe for concurrent use; installed atomically.
func (l *Loop) SetMetricsHook(h MetricsHook) {
	if h == nil {
		l.metricsHook.Store(nil)
		return
	}
	l.metricsHook.Store(&h)
}

// SetDiscriminators makes the loop take its discriminators from d, which the other loops
// of this router share. The caller MUST call it before the first EnsureSession.
func (l *Loop) SetDiscriminators(d *Discriminators) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.discriminators = d
}

// SetWhenEmpty makes the loop call f each time its last session was removed. The call comes
// from the express loop or from ReleaseSession, with the lock of the loop held, so f MUST NOT
// block and MUST NOT call the loop. The caller MUST call it before Start.
func (l *Loop) SetWhenEmpty(f func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.whenEmpty = f
}

// HasSessions reports whether the loop has a session, a released one that waits for its
// Detection Time included.
func (l *Loop) HasSessions() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries) > 0
}

// HasClients reports whether a client holds a session of the loop.
func (l *Loop) HasClients() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.ContainsFunc(l.entries, func(entry *sessionEntry) bool { return !entry.released })
}

// SetIssueReporter installs the reporter the loop raises its warnings and
// error events through. Passing nil clears it, and a loop with none logs each
// problem with the reason it reached no report bus. Safe for concurrent use;
// installed atomically.
func (l *Loop) SetIssueReporter(r IssueReporter) {
	if r == nil {
		l.issues.reporter.Store(nil)
		return
	}
	l.issues.reporter.Store(&r)
}

// sessionEntry wraps a session.Machine with engine-side bookkeeping
// (subscriber registry is held on the engine, not the entry).
//
// transitions is a bounded ring buffer of recent state changes; the
// engine overwrites the oldest entry once the ring is full. profile
// records the profile name this session inherited its timer parameters
// from at config load time; the engine never consults it but Snapshot
// surfaces it so `show bfd` can show which profile applies.
// txPackets / rxPackets are incremented inside the express loop and
// exported via Snapshot + Prometheus counters.
type sessionEntry struct {
	machine *session.Machine
	// profile names the bfd profile of the client whose timers the session
	// runs (retimeLocked), the one the snapshot shows.
	profile string
	// auth is the authentication configuration the session was built with,
	// nil for none. A live session refuses a join whose configuration differs
	// (joinAuthCheck), so every client of the session runs with this one.
	auth *api.AuthSettings
	// authFrom names the profile of the request that set auth: the one that
	// created the session, or the last to revive it (replaceAuth). It is not
	// profile, which a shared revive leaves naming the creator's. A refused
	// join reads it to tell an edited profile from a different one, and asks
	// the loop's profile lookup whether it still resolves to auth
	// (authMismatchCase, sourceCurrent).
	authFrom  string
	createdAt time.Time
	// lastChange is when the session entered lastState, or the zero time when
	// it has never left the state it was created in. It answers the snapshot's
	// When without walking the display ring.
	lastChange  time.Time
	txPackets   uint64
	rxPackets   uint64
	transitions []api.TransitionRecord
	lastState   packet.State
	// lastDiag is the diagnostic that came with lastState, kept beside it so
	// the snapshot Subscribe delivers carries the same pair a transition
	// would. Reading it back out of transitions is not equivalent: that ring
	// holds STRINGS for display, and a session that has made no transition has
	// no entry at all.
	lastDiag packet.Diag
	// clients holds one entry per live hold on the session, in the order they
	// were taken: the key each client asked with and the request it made. Its
	// length is the machine's refcount: attachClientLocked and
	// detachClientLocked are the only writers of either, and move both.
	clients []*sessionClient
	// named is the identity the creating request stated (api.NamedKey): the
	// session's map key, without a local address Canonical derived.
	named api.Key
	// joined is the identity the session answers for while its current
	// clients hold it (joinedKey). A later client naming a DIFFERENT value is
	// told apart from it and gets its own session. settleClientsLocked
	// computes it, with sources and indexes, from the clients present, so
	// what a client brought leaves with that client. A released session keeps
	// the three its last client left it.
	joined api.Key
	// sources is the local addresses the session's Control packets may leave
	// from, best first (sourceChoices), and sourceAt the one the last packet
	// that was sent left from.
	sources  []netip.Addr
	sourceAt int
	// indexes is the first-packet keys that select the session
	// (firstPacketIndexes).
	indexes []firstPacketKey
	// remoteSendsTo is the local address the last accepted packet was sent
	// to, invalid until one arrived or where the transport reports none. It
	// tells the remote session this one runs with from another the same
	// neighbor runs (fromAnotherRemoteSession).
	remoteSendsTo netip.Addr
	// released is true while the session has no client but is kept, in
	// AdminDown, for one Detection Time after its last received packet
	// (ReleaseSession). tick removes it once that time has passed, and a
	// client that asks for it again first revives it (reviveLocked).
	released bool
	// sends is what the session keeps about its refused sends, one record
	// per sendKind: it rate-limits warnSendFailedLocked to one Warn line and
	// one raise per sendWarnInterval per kind, and says which kinds hold a
	// raised SendFailedCode warning.
	sends [len(sendKinds)]sendRecord
	// authWarnAt is when a received packet of this session that failed
	// authentication was last logged at Warn, the zero time when none has
	// been since the session's authentication was installed. It rate-limits
	// warnAuthFailedLocked to one line, and one raise, per sendWarnInterval
	// per session. A packet that verifies does NOT reset it: a sender
	// interleaving bad packets with the peer's good ones would otherwise
	// earn a Warn, a raise and a clear per packet.
	authWarnAt time.Time
	// authRaisedAt is when the session's AuthFailedCode warning was raised
	// on the report bus, the zero time while none is raised. A packet that
	// verifies clears the raise and this, and leaves authWarnAt.
	authRaisedAt time.Time
	// authFailedAt is when the session's last received packet failed
	// authentication, the zero time when none has since the authentication
	// was installed. tick clears a raised warning once no packet has failed
	// for warningQuiet (expireQuietWarnings): a peer that stopped sending
	// sends no packet that could verify and clear it.
	authFailedAt time.Time
	// behindWarnAt is when a queued change of this session was last discarded
	// for a client that is behind and logged at Warn, the zero time when none
	// has been. It rate-limits warnClientBehindLocked to one line per
	// sendWarnInterval per session.
	behindWarnAt time.Time
	// issues is the loop's report-bus reporter, nil for an entry built
	// outside createSessionLocked.
	issues *issueSink
}

// recordTransition appends a new TransitionRecord to the ring buffer.
// When the ring is already at api.TransitionHistoryDepth entries, the
// oldest entry is discarded via slice reslice; the buffer never grows
// beyond the depth. Called from the makeNotify closure while l.mu is
// held, so no additional synchronization is required.
func (e *sessionEntry) recordTransition(from, to packet.State, diag packet.Diag, when time.Time) {
	rec := api.TransitionRecord{
		When: when,
		From: from.String(),
		To:   to.String(),
		Diag: diag.String(),
	}
	if len(e.transitions) < api.TransitionHistoryDepth {
		e.transitions = append(e.transitions, rec)
		return
	}
	// Shift left by one and write the new record at the tail.
	copy(e.transitions, e.transitions[1:])
	e.transitions[len(e.transitions)-1] = rec
}

// firstPacketKey indexes sessions for first-packet (Your-Discriminator==0)
// dispatch. RFC 5880 §6.8.6 leaves the lookup tuple to the application;
// we use (peer, local, vrf, mode, interface). Multi-hop sessions include
// the local address (RFC 5883) so two sessions to the same peer from
// different local addresses do not collide.
type firstPacketKey struct {
	peer  netip.Addr
	local netip.Addr
	vrf   string
	iface string
	mode  api.HopMode
}

// firstPacketIndex builds a firstPacketKey from a session key.
func firstPacketIndex(k api.Key) firstPacketKey {
	return firstPacketKey{
		peer:  k.Peer,
		local: k.Local,
		vrf:   k.VRF,
		iface: k.Interface,
		mode:  k.Mode,
	}.reconcileZone()
}

// firstPacketObserved builds a firstPacketKey from a received packet. It is
// the other half of firstPacketIndex, and it exists so both halves reach
// reconcileZone: a key built here and a key built there describe one session
// and must compare equal.
func firstPacketObserved(in transport.Inbound) firstPacketKey {
	return firstPacketKey{
		peer:  in.From,
		local: in.Local,
		vrf:   in.VRF,
		iface: in.Interface,
		mode:  in.Mode,
	}.reconcileZone()
}

// THE SECOND MATCHING RULE, and it is one sentence: a link named twice is held
// in the key ONCE, in iface.
//
// This is the other half of the class the rule below owns. That one is about
// UNSETNESS, a field one side left empty. This one is about two FORMS of one
// value that do not compare equal, and no relaxation reaches it because peer
// is the field a session can never leave unset.
//
// An IPv6 link-local address carries a zone, and RFC 4007 Section 6 says what
// it names: "Because the same non-global address may be in use in more than
// one zone of the same scope (e.g., the use of link-local address fe80::1 in
// two separate physical links) and a node may have interfaces attached to
// different zones of the same scope (e.g., a router normally has multiple
// interfaces attached to different links), a node requires an internal means
// to identify to which zone a non-global address belongs." The kernel reports
// one on every link-local source, and net.(*UDPConn).ReadMsgUDPAddrPort turns
// it into netip.Addr.WithZone, so in.From is fe80::1%eth0. A session's Peer is
// parsed from a config leaf an operator writes without one, so the key holds
// fe80::1. netip.Addr compares the zone, so the two are never the same key and
// no packet carrying Your Discriminator zero can select a link-local session.
//
// The zone and iface are two spellings of ONE fact, so the key keeps the
// field it already has. RFC 5881 Section 2 is why that loses nothing for a
// single-hop session: "This application of BFD can be used by any pair of
// systems communicating via IPv4 and/or IPv6 across a single IP hop that is
// associated with an incoming interface." The link IS part of the identity,
// iface is where this key states it, and two sessions to fe80::1 on two links
// stay apart there rather than in the address.
func (k firstPacketKey) reconcileZone() firstPacketKey {
	if zone := k.peer.Zone(); zone != "" {
		// Single-hop only. A multi-hop session is routed rather than put on a
		// link: Canonical clears its interface and the transport stamps none
		// on a multi-hop packet, so a zone moved into iface there would make
		// every lookup miss instead of hit.
		if k.mode == api.SingleHop && k.iface == "" {
			k.iface = zone
		}
		k.peer = k.peer.WithZone("")
	}
	// The local address reaches the two sides by different routes as well --
	// IP_PKTINFO for the packet, configuration for the session -- so it is
	// reduced to one form too. Its zone is dropped rather than moved: it names
	// the link the peer's zone and iface already name.
	k.local = k.local.WithZone("")
	return k
}

// THE MATCHING RULE, and it is one sentence: a key field the session left UNSET
// does not participate in the match.
//
// A session's key is what its client could say about it.
// api.SessionRequest.Canonical completes what a client left out where it can,
// and where it cannot -- a link-local peer on several links, an off-link peer,
// no interface backend, and every multi-hop local address, which it never
// derives -- it returns the request UNCHANGED, so the key carries a zero in
// every field the client never filled. EnsureSession joins such a request to
// a session that named the field when exactly one matches (sharedEntryLocked);
// the session keeps its own key, so the zero stays in the index. The received
// packet, meanwhile, carries a real value in every field the kernel reports. An
// exact struct match between the two can never hit, and the session stays Down
// for as long as the daemon runs.
//
// Three repairs each fixed ONE field of this key and each missed the next: the
// local address (round 8), the interface for multi-hop (round 10), the
// interface for single-hop (round 11). Each was correct in the half it was
// looking at. So this is not a list of fields to special-case: it is a property
// of the lookup. optionalKeyFields names every field a session may leave unset,
// keyRelaxations is every combination of them ordered most-specific first, and
// handleInbound walks that order. A sixth optional dimension is covered by
// naming it here, with no branch to remember at the lookup.
//
// WHAT IT COSTS, and TestFirstPacketRelaxedMatchCosts pins it: a session that
// left a field unset is matched by a packet carrying ANY value in that field.
// That costs something with no second session involved -- one such session
// alone takes the first packet from every link and every local address in its
// remaining tuple. Where a more specific session does exist, it wins for the
// values it names, and a packet carrying any other value still reaches the
// unspecific one rather than being dropped.
type keyRelaxation uint8

const (
	// relaxLocal and relaxIface are the fields a session may leave unset. Add a
	// constant here, clear it in without() below, and the lookup covers it.
	relaxLocal keyRelaxation = 1 << iota
	relaxIface

	// optionalKeyFields is every relaxable field, ORed. Deriving the walk from
	// it is what stops the next optional dimension being forgotten.
	optionalKeyFields = relaxLocal | relaxIface
)

// without returns the key with every named field cleared, which is how a probe
// is built for a session that did not set them.
func (k firstPacketKey) without(drop keyRelaxation) firstPacketKey {
	if drop&relaxLocal != 0 {
		k.local = netip.Addr{}
	}
	if drop&relaxIface != 0 {
		k.iface = ""
	}
	return k
}

// keyRelaxations is every subset of optionalKeyFields, ordered by how much it
// drops: the exact key first, then one field, then two. Most specific wins,
// which is what keeps a session that NAMED a link ahead of one that did not.
//
// Inside a tier the order is the declaration order of the flags above, and it
// decides a real case: one session naming only the link and another naming only
// the local address, on the same peer, are both one relaxation away from a
// packet that carries both. relaxLocal is declared first, so the packet is
// offered to the session that named the LINK before the one that named the
// address -- the interface is the more specific statement, because a local
// address can be shared across links while a link cannot be shared across
// packets. Reorder the constants and that answer changes, which is why the
// order is stated here rather than left to be read out of the iota.
var keyRelaxations = buildKeyRelaxations()

func buildKeyRelaxations() []keyRelaxation {
	// Counting to optionalKeyFields enumerates every subset while the flags are
	// contiguous from bit 0, which they are: they are declared with one iota
	// run. A gap would make some values of drop name a bit no field owns, and
	// without() would silently ignore it, so the walk would probe the same key
	// twice rather than cover a subset. The parity test is what catches a new
	// field that is not wired in; this comment is what stops the next author
	// leaving a hole in the middle.
	all := make([]keyRelaxation, 0, int(optionalKeyFields)+1)
	for drop := keyRelaxation(0); drop <= optionalKeyFields; drop++ {
		all = append(all, drop)
	}
	slices.SortStableFunc(all, func(a, b keyRelaxation) int {
		return bits.OnesCount8(uint8(a)) - bits.OnesCount8(uint8(b))
	})
	return all
}

// NewLoop creates a Loop bound to t. clk supplies the time source; pass
// clock.RealClock{} in production and a controllable clock in tests.
func NewLoop(t transport.Transport, clk clock.Clock) *Loop {
	if clk == nil {
		clk = clock.RealClock{}
	}
	return &Loop{
		transport:      t,
		clk:            clk,
		sessions:       make(map[api.Key]*sessionEntry),
		byDiscr:        make(map[uint32]*sessionEntry),
		byKey:          make(map[firstPacketKey]*sessionEntry),
		discriminators: NewDiscriminators(),
		subscribers:    make(map[*sessionEntry][]chan api.StateChange),
		stopCh:         make(chan struct{}),
		doneCh:         make(chan struct{}),
	}
}

// NewLoopWithEcho creates a Loop with a second transport bound to
// the RFC 5881 echo port. The echo transport is lifecycle-managed
// by the Loop: Start binds both sockets, Stop closes both. Passing
// a nil echo transport is equivalent to NewLoop.
//
// Only single-hop Loops should attach an echo transport; RFC 5883
// Section 3 prohibits multi-hop echo and the bfd plugin refuses it,
// at load for a configured session and at commit or session start
// for a client-named profile.
func NewLoopWithEcho(t, echo transport.Transport, clk clock.Clock) *Loop {
	l := NewLoop(t, clk)
	l.echoTransport = echo
	return l
}

// applyJitter returns an RFC 5880 Section 6.8.7 TX interval reduction for
// the given base interval and detect multiplier. The reduction is always
// non-negative and strictly less than base so the next-TX deadline never
// moves backwards.
//
// For DetectMult >= 2 the reduction is drawn from [0%, 25%) of base. For
// DetectMult == 1 the reduction is drawn from [10%, 25%) of base so the
// transmitted interval sits in the RFC's [75%, 90%] window.
//
// Uses the package-level math/rand/v2 source (auto-seeded ChaCha8, safe
// for concurrent use). The engine does not need a per-Loop RNG because
// jitter is purely statistical; operators do not reason about individual
// draws, only about the aggregate distribution across a session's packet
// train.
func (l *Loop) applyJitter(base time.Duration, detectMult uint8) time.Duration {
	if base <= 0 {
		return 0
	}
	var f float64
	if detectMult == 1 {
		// [JitterMinFractionDetectMultOne, JitterMaxFraction)
		span := JitterMaxFraction - JitterMinFractionDetectMultOne
		f = JitterMinFractionDetectMultOne + rand.Float64()*span //nolint:gosec // BFD TX jitter is not a security decision
	} else {
		// [0, JitterMaxFraction)
		f = rand.Float64() * JitterMaxFraction //nolint:gosec // BFD TX jitter is not a security decision
	}
	return time.Duration(float64(base) * f)
}

// Start launches the express loop and the underlying transport. Start is
// NOT idempotent; calling it twice returns ErrAlreadyStarted.
//
// If the transport fails to start, Start reverts the `started` flag so
// a subsequent Stop() does not block on a doneCh that will never close.
// Without the revert the partial-failure path would leave the Loop in a
// half-started state where Stop deadlocks on `<-l.doneCh`.
func (l *Loop) Start() error {
	if !l.started.CompareAndSwap(false, true) {
		return ErrAlreadyStarted
	}
	if err := l.transport.Start(); err != nil {
		l.started.Store(false)
		return err
	}
	if l.echoTransport != nil {
		if err := l.echoTransport.Start(); err != nil {
			// Control started successfully; roll it back so the
			// kernel sees a clean shutdown before reporting the
			// echo-bind failure upstream. A control socket that fails
			// to close is reported with the bind failure: the caller
			// holds no other record of it.
			stopErr := l.transport.Stop()
			l.started.Store(false)
			return errors.Join(err, stopErr)
		}
	}
	go l.run()
	return nil
}

// Stop signals the express loop to exit, waits for it, and stops the
// transport. Stop is idempotent. Subscribers' channels are closed.
//
// Any session still pinned at shutdown has its auth persister closed
// so the Meticulous Keyed TX sequence reaches disk before the process
// exits. ReleaseSession handles this for refcount-driven teardown;
// Stop covers the runtimeState.stopAll path where loops are torn down
// while pinned handles are still live.
func (l *Loop) Stop() error {
	if !l.stopped.CompareAndSwap(false, true) {
		return nil
	}
	close(l.stopCh)
	if l.started.Load() {
		<-l.doneCh
	}

	l.mu.Lock()
	for _, entry := range l.entries {
		closeAuth(entry)
		resetAuthWarning(entry)
		clearSendWarnings(entry)
		l.sessionRemovedLocked(entry)
		l.discriminators.giveBack(l, entry.machine.LocalDiscriminator())
	}
	// A client can hold a handle after the stop, and release it or shut it down.
	// Its session is no longer counted, so the hook hears of it no more.
	l.metricsHook.Store(nil)
	l.mu.Unlock()

	stopErr := l.transport.Stop()
	if l.echoTransport != nil {
		if err := l.echoTransport.Stop(); err != nil && stopErr == nil {
			stopErr = err
		}
	}

	l.subsMu.Lock()
	for k, subs := range l.subscribers {
		for _, ch := range subs {
			close(ch)
		}
		delete(l.subscribers, k)
	}
	l.subsMu.Unlock()
	return stopErr
}

// FlushAdminDown transitions every live session on the loop to AdminDown
// and synchronously transmits an AdminDown Control packet for each session
// permitted to send, before the loop's sockets or VRF device disappear.
//
// RFC 5880 Section 6.8.16: AdminDown signaling on administrative teardown.
func (l *Loop) FlushAdminDown(diag packet.Diag) {
	now := l.clk.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	canSend := l.hasControlSocketLocked()
	for _, entry := range l.entries {
		wasAdminDown := entry.machine.State() == packet.StateAdminDown
		entry.machine.AdminDown(diag)
		if !canSend {
			continue
		}
		next := entry.machine.NextTxDeadline()
		if next.IsZero() {
			continue
		}
		if wasAdminDown && (!entry.released || now.Before(next)) {
			continue
		}
		l.sendLocked(entry, entry.machine.Build())
		base := entry.machine.TransmitInterval()
		reduction := l.applyJitter(base, entry.machine.DetectMult())
		entry.machine.AdvanceTxWithJitter(now, reduction)
	}
}

// ForwardingPlaneReset moves every matched live session on the loop that is
// still Up or Init to Down with diagnostic 4 (Forwarding Plane Reset) and
// transmits a Control packet for each transitioned session when a control
// socket is open. Returns the number of transitioned sessions.
//
// RFC 5880 Section 6.8.15: forwarding-plane reset signaling.
func (l *Loop) ForwardingPlaneReset(match func(api.Key) bool) int {
	now := l.clk.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	canSend := l.hasControlSocketLocked()
	resetCount := 0
	for _, entry := range l.entries {
		if match != nil && !match(entry.machine.Key()) {
			continue
		}
		state := entry.machine.State()
		if state != packet.StateUp && state != packet.StateInit {
			continue
		}
		entry.machine.ForwardingPlaneReset()
		resetCount++
		if !canSend {
			continue
		}
		if entry.machine.NextTxDeadline().IsZero() {
			continue
		}
		l.sendLocked(entry, entry.machine.Build())
		base := entry.machine.TransmitInterval()
		reduction := l.applyJitter(base, entry.machine.DetectMult())
		entry.machine.AdvanceTxWithJitter(now, reduction)
	}
	return resetCount
}

// EnsureSession is the public api.Service entry point. If a session the
// request shares already exists (sharedEntryLocked), its refcount is bumped
// and the handle names the key that session was created with, which can carry
// fewer fields than the request's. A request whose authentication differs from that live session's is refused
// with ErrAuthMismatch (joinAuthCheck): one session carries one
// authentication configuration. Otherwise the
// engine creates the session, allocates a unique discriminator, and the
// express loop will begin sending packets on the next tick. A request for the
// key of a released session still inside its Detection Time revives that
// session with this request's parameters (reviveReleasedLocked), so the state
// learned from the peer survives.
func (l *Loop) EnsureSession(req api.SessionRequest) (api.SessionHandle, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	// RFC 5882 Section 4.4
	if entry, ok := l.sharedEntryLocked(req.NamedKey()); ok {
		return l.joinSessionLocked(entry, req)
	}
	discr, err := l.allocateDiscriminatorLocked()
	if err != nil {
		return nil, err
	}
	return l.createSessionLocked(req, discr)
}

// joinSessionLocked gives the client making req a hold on entry, the session
// it shares (sharedEntryLocked), reviving a released one first. The caller
// MUST hold l.mu.
func (l *Loop) joinSessionLocked(entry *sessionEntry, req api.SessionRequest) (api.SessionHandle, error) {
	sessionKey := entry.machine.Key()
	if entry.released && entry.named == req.NamedKey() {
		return l.reviveReleasedLocked(req, sessionKey, entry)
	}
	if err := l.sharedAuthLocked(entry, req, sessionKey); err != nil {
		return nil, err
	}
	l.reviveLocked(entry)
	h := l.attachClientLocked(entry, sessionKey, req)
	if key := req.Key(); key != sessionKey {
		engineLog().Info("bfd session shared",
			"peer", key.Peer.String(),
			"mode", key.Mode.String(),
			"network-instance", key.VRF,
			"request-local", key.Local.String(),
			"session-local", entry.localInUse().String())
	}
	return h, nil
}

// reviveReleasedLocked answers a request naming the identity a released
// session (ReleaseSession) was created with, while tick has not yet removed
// it. The session is revived, as the shared-join path revives one, and takes
// the new request's parameters. key is the key the session was created with.
//
// RFC 5880 Section 6.8.1: "This preserves timing parameters in case the
// session flaps." A new session in its place would discard bfd.RemoteDiscr and
// the remote timing the section keeps the entry for.
//
// The authentication pair is built before anything changes, so a request that
// fails leaves the released session to wait out its Detection Time. The caller
// MUST hold l.mu.
func (l *Loop) reviveReleasedLocked(req api.SessionRequest, key api.Key, released *sessionEntry) (api.SessionHandle, error) {
	if err := replaceAuth(released, req, key); err != nil {
		return nil, err
	}
	l.reviveLocked(released)
	released.machine.Reconfigure(req)
	return l.attachClientLocked(released, key, req), nil
}

// createSessionLocked builds the session for req on discriminator discr and
// installs it in the loop's list and every lookup index. The session map then
// names it for req's identity, whatever session it named before. Nothing is
// installed when the authentication pair cannot be built, and discr is free
// again. The caller MUST hold l.mu.
func (l *Loop) createSessionLocked(req api.SessionRequest, discr uint32) (api.SessionHandle, error) {
	key := req.Key()
	m := &session.Machine{}
	entry := &sessionEntry{
		machine:   m,
		profile:   req.Profile,
		authFrom:  req.Profile,
		createdAt: l.clk.Now(),
		lastState: packet.StateDown,
		named:     req.NamedKey(),
		issues:    &l.issues,
	}
	notify := l.makeNotify(key, entry)
	m.Init(req, discr, l.clk, notify)

	// RFC 5880 §6.7: install the authentication pair before the
	// session sees any packets. Build signer + verifier from the
	// request's AuthSettings and, for Meticulous variants that opted
	// into persistence (PersistDir non-empty; see buildAuthPair),
	// attach a SeqPersister so the TX sequence survives a restart.
	if req.Auth != nil {
		pair, pairErr := buildAuthPair(req, key, entry.issues)
		if pairErr != nil {
			l.discriminators.giveBack(l, discr)
			return nil, pairErr
		}
		m.SetAuth(pair)
		entry.auth = cloneAuth(req.Auth)
	}

	l.entries = append(l.entries, entry)
	l.sessions[entry.named] = entry
	l.byDiscr[discr] = entry
	if hook := l.metricsHook.Load(); hook != nil {
		(*hook).OnSessionAdded(entry.lastState, key.Mode.String(), key.VRF)
	}
	return l.addClientLocked(entry, key, req), nil
}

// sessionRemovedLocked tells the metrics hook that the loop no longer runs the
// session of entry. The caller MUST hold l.mu.
func (l *Loop) sessionRemovedLocked(entry *sessionEntry) {
	if hook := l.metricsHook.Load(); hook != nil {
		key := entry.machine.Key()
		(*hook).OnSessionRemoved(entry.lastState, key.Mode.String(), key.VRF)
	}
}

// buildAuthPair converts api.AuthSettings into a session.AuthPair,
// including an optional SeqPersister for Meticulous variants. The
// caller owns the pair and MUST close it through closeAuth on session
// teardown. The persister reports a failed write of the sequence number
// through issues (reportSeqUnsaved).
func buildAuthPair(req api.SessionRequest, key api.Key, issues *issueSink) (*session.AuthPair, error) {
	cfg := auth.Settings{
		Type:       req.Auth.Type,
		KeyID:      req.Auth.KeyID,
		Secret:     req.Auth.Secret,
		Meticulous: req.Auth.Meticulous,
	}
	signer, err := auth.NewSigner(cfg)
	if err != nil {
		return nil, err
	}
	verifier, err := auth.NewVerifier(cfg)
	if err != nil {
		return nil, err
	}
	pair := &session.AuthPair{Signer: signer, Verifier: verifier}
	// PersistDir is now a vestigial back-compat opt-in flag: its value no
	// longer names a directory (persistence routes to the shared zefs store
	// via internal/core/statestore), but a non-empty value still enables
	// sequence persistence for the session. See ai/rules/architecture.md
	// and the persist-dir leaf in yang/ze-bfd-conf.yang (flagged for later
	// YANG deprecation).
	if req.Auth.Meticulous && req.PersistDir != "" {
		var tb textbuf.Buffer
		keyStr := tb.Addr(key.Peer).Byte('-').Str(key.VRF).Byte('-').Str(key.Mode.String()).String()
		p, perr := auth.NewSeqPersister(keyStr, func(err error) {
			reportSeqUnsaved(issues, key, seqWriteFailedProblem, err)
		})
		if perr != nil {
			return nil, perr
		}
		pair.Persister = p
		// Surface a restored (non-zero) TX sequence so operators -- and the
		// bfd-auth-meticulous-persist functional test -- can confirm the sequence
		// survived a process restart via the shared zefs state store.
		if s := p.Start(); s > 0 {
			engineLog().Debug("bfd auth sequence restored", "session", keyStr, "seq", s)
		}
	}
	return pair, nil
}

// allocateDiscriminatorLocked takes the next free local discriminator of this router, or
// answers ErrDiscriminatorSpaceExhausted. The number stays in use until removeEntryLocked or
// Stop gives it back. The caller MUST hold l.mu.
func (l *Loop) allocateDiscriminatorLocked() (uint32, error) {
	return l.discriminators.take(l)
}

// ReleaseSession removes the hold h carries from its session, and tears the
// session down when no hold is left. Releasing a handle a second time
// releases nothing: the hold is gone, and a later client's hold on the same
// session is not this caller's to drop.
func (l *Loop) ReleaseSession(h api.SessionHandle) error {
	hh, ok := h.(*handle)
	if !ok {
		return ErrForeignHandle
	}
	if hh.loop != l {
		// The loop of h was stopped, and l runs in its place. The session of h was
		// never one of l.
		return hh.loop.ReleaseSession(h)
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	entry := hh.sessionLocked()
	if entry == nil {
		return nil
	}
	// RFC 5882 Section 4.4
	left, held := l.detachClientLocked(entry, hh.client)
	if !held {
		return nil
	}
	if left > 0 {
		return nil
	}
	l.closeSubscribersLocked(entry)
	if entry.machine.LastReceived().IsZero() {
		// Nothing has arrived from the remote end, so RFC 5880 Section 6.8.1
		// asks nothing of this session and it goes at once.
		l.removeEntryLocked(entry.named, entry)
		l.reindexLocked()
		return nil
	}
	// RFC 5880 Section 6.8.1: "Once session state is created, and at least
	// one BFD Control packet is received from the remote end, it MUST be
	// preserved for at least one Detection Time (see section 6.8.4)
	// subsequent to the receipt of the last BFD Control packet, regardless of
	// the session state." The entry stays in every index, in AdminDown with no
	// subscriber, and tick removes it once that Detection Time has passed.
	entry.released = true
	// A live session comes first for a packet both could take.
	l.reindexLocked()
	entry.machine.AdminDown(packet.DiagAdminDown)
	return nil
}

// retireReleasedLocked removes a released entry once one Detection Time has
// passed since the last Control packet it received (RFC 5880 Section 6.8.1),
// and not before its AdminDown Control packets are due to stop (Section
// 6.8.16), so a released session still tells its peer it went AdminDown. The
// deadline is read at each tick, so a packet that still arrives restarts it.
// It reports whether the entry was removed, and the caller then owes the
// reindexLocked of removeEntryLocked. The caller MUST hold l.mu.
func (l *Loop) retireReleasedLocked(entry *sessionEntry, now time.Time) bool {
	// RFC 5880 Section 6.8.1
	deadline := entry.machine.LastReceived().Add(entry.machine.DetectionInterval())
	if now.Before(deadline) {
		return false
	}
	// RFC 5880 Section 6.8.16
	if now.Before(entry.machine.AdminDownTransmitEnd()) {
		return false
	}
	l.removeEntryLocked(entry.named, entry)
	return true
}

// removeEntryLocked drops entry from the loop's list, the session map, where
// it is found under key, and the discriminator index, gives its discriminator
// back, closes its authentication persister and any subscriber still registered,
// and withdraws the warnings it raised. It calls whenEmpty after the last one.
// The first-packet index still names entry afterwards, so one rebuild can serve
// every entry removed under one hold of l.mu: the caller MUST hold l.mu, and
// MUST call reindexLocked before it releases it.
func (l *Loop) removeEntryLocked(key api.Key, entry *sessionEntry) {
	closeAuth(entry)
	resetAuthWarning(entry)
	clearSendWarnings(entry)
	if l.sessions[key] == entry {
		delete(l.sessions, key)
	}
	l.entries = slices.DeleteFunc(l.entries, func(held *sessionEntry) bool { return held == entry })
	delete(l.byDiscr, entry.machine.LocalDiscriminator())
	l.discriminators.giveBack(l, entry.machine.LocalDiscriminator())
	l.sessionRemovedLocked(entry)
	l.closeSubscribersLocked(entry)
	if len(l.entries) > 0 {
		return
	}
	if l.whenEmpty != nil {
		l.whenEmpty()
	}
}

// closeSubscribersLocked closes and forgets every subscriber channel of entry.
// The caller MUST hold l.mu, which is taken before subsMu (makeNotify's order).
func (l *Loop) closeSubscribersLocked(entry *sessionEntry) {
	l.subsMu.Lock()
	defer l.subsMu.Unlock()
	for _, ch := range l.subscribers[entry] {
		close(ch)
	}
	delete(l.subscribers, entry)
}

// subscribe registers a channel for the session h names and seeds it with that
// session's current state, as ONE critical section.
//
// The two steps cannot be split. makeNotify copies the entry's subscribers under
// subsMu and moves entry.lastState, both under l.mu, so a transition that lands
// between a released snapshot and the append is written to a subscriber list
// that does not yet hold this channel: the subscriber keeps a stale snapshot
// and never learns it was superseded. For a BGP peer running
// draft-ietf-idr-bgp-bfd-strict-mode the handle outlives every connection
// retry, so a missed Up is not re-read until BFD next flaps.
//
// The lock ORDER is makeNotify's: l.mu first, then subsMu. Taking them the
// other way here would trade a lost update for a deadlock.
//
// The entry time is the last transition's, or the session's creation time when
// it has made none: a session that has never left Down entered Down when it was
// created. It is a real fact rather than "now", because
// draft-ietf-idr-bgp-bfd-strict-mode Section 10 measures how long a session has
// been Up, and answering "now" would restart every hold-down interval on each
// new subscription.
//
// A removed session gets a registered channel and NO snapshot: there is no
// state to report, and inventing one would be a value a caller cannot tell from
// a fact (ai/rules/principles.md).
func (l *Loop) subscribe(h *handle) chan api.StateChange {
	ch := make(chan api.StateChange, SubscribeBuffer)

	l.mu.Lock()
	defer l.mu.Unlock()
	l.subsMu.Lock()
	defer l.subsMu.Unlock()

	if entry := h.sessionLocked(); entry != nil {
		when := entry.lastChange
		if when.IsZero() {
			when = entry.createdAt
		}
		// Buffered and unpublished, so this send cannot block and no
		// transition can precede it: makeNotify cannot reach this channel
		// until the append below, and it cannot run at all while l.mu is held.
		ch <- api.StateChange{
			Key:             h.key,
			State:           entry.lastState,
			Diag:            entry.lastDiag,
			When:            when,
			Initial:         true,
			RemoteAdminDown: entry.machine.RemoteState() == packet.StateAdminDown,
		}
	}

	l.subscribers[h.entry] = append(l.subscribers[h.entry], ch)
	return ch
}

// makeNotify returns a notify callback bound to a session key and its
// engine-side bookkeeping entry. The callback runs while l.mu is held, on the
// express loop goroutine or on that of a caller of Shutdown, Enable,
// ReleaseSession or EnsureSession. It publishes the change (publishLocked),
// appends a TransitionRecord to the entry's ring buffer, and forwards the event
// to any metrics hook.
//
// The order matters when one of those steps panics. entry.lastState moves only
// after the change was published, so a lastState that differs from the machine's
// state means that the clients were not told, and endServedSession tells them.
// The metrics hook is code from outside the engine and runs last.
func (l *Loop) makeNotify(key api.Key, entry *sessionEntry) func(packet.State, packet.Diag) {
	return func(state packet.State, diag packet.Diag) {
		now := l.clk.Now()
		from := entry.lastState

		// RFC 5880 Section 6.8.6: "Set bfd.RemoteState to the value of the
		// State (Sta) field." Receive does that before it runs the transition
		// table, so the machine already holds the state that CAUSED this
		// change, and the local Down the neighbor's AdminDown produced is
		// still separable from the Down a dead path produced
		// (api.StateChange.RemoteAdminDown). The read is safe here for the
		// same reason entry.lastState is: this callback runs with l.mu held,
		// and so does every write of the machine.
		change := api.StateChange{
			Key:             key,
			State:           state,
			Diag:            diag,
			When:            now,
			RemoteAdminDown: entry.machine.RemoteState() == packet.StateAdminDown,
			Previous:        api.PreviousStateOf(from),
		}
		l.publishLocked(entry, change)
		// Directly after the publication: a panic in between would make
		// endServedSession publish the same change again.
		entry.lastState = state

		entry.recordTransition(from, state, diag, now)
		entry.lastDiag = diag
		entry.lastChange = now

		if hook := l.metricsHook.Load(); hook != nil {
			(*hook).OnStateChange(from, state, diag, key.Mode.String(), key.VRF)
		}
	}
}

// publishLocked sends change to every subscriber of entry, and never waits for
// one. The caller MUST hold l.mu. Several goroutines publish: the express loop,
// and the callers of Shutdown, Enable, ReleaseSession and EnsureSession. l.mu
// makes them one writer at a time, which keeps the changes in order and the
// capacity check of trySendStateChange true.
//
// A subscriber that is SubscribeBuffer changes behind loses the oldest queued
// one (discardOldest), and never the newest: the machine reports each state
// once, so a client that missed the last change would act on a wrong state until
// the next one.
func (l *Loop) publishLocked(entry *sessionEntry, change api.StateChange) {
	l.subsMu.Lock()
	subs := append([]chan api.StateChange(nil), l.subscribers[entry]...)
	l.subsMu.Unlock()
	for _, ch := range subs {
		// Each subscriber gets its own copy: one may have missed a failure that
		// another one read.
		own := change
		if len(ch) == cap(ch) {
			own.MissedPathFailure = discardOldest(ch)
			l.warnClientBehindLocked(entry, change.Key)
		}
		if !trySendStateChange(ch, own) {
			engineLog().Warn("bfd state change not delivered to a client", "code", ClientBehindCode,
				"key", change.Key, "state", change.State.String(), "fix", clientBehindFix(change.Key))
		}
	}
}

// warnClientBehindLocked reports that a client of entry is behind and lost its
// oldest queued change. The neighbor's packets drive the changes, so the first
// one of a session, and the first after each sendWarnInterval, is logged at Warn
// and raised as an error event under ClientBehindCode, and the rest go to Debug: a
// neighbor must not set the rate of the log. The
// caller MUST hold l.mu.
func (l *Loop) warnClientBehindLocked(entry *sessionEntry, key api.Key) {
	const message = "bfd client is behind, its oldest queued state change was discarded"
	now := l.clk.Now()
	if !entry.behindWarnAt.IsZero() {
		if now.Sub(entry.behindWarnAt) < sendWarnInterval {
			engineLog().Debug(message, "key", key)
			return
		}
	}
	entry.behindWarnAt = now
	subject := sessionSubject(entry)
	fix := clientBehindFix(key)
	raiseErr := entry.issues.raiseError(ClientBehindCode, subject, message, fix, clientBehindReportFailed(subject))
	engineLog().Warn(message, "code", ClientBehindCode, "key", key, "fix", fix, reportOutcome(raiseErr))
}

// discardOldest takes the oldest change out of ch and reports whether it was a
// path failure. The caller MUST hold l.mu, so nothing else sends on ch, and MUST
// put the answer on the change it sends next (StateChange.MissedPathFailure).
//
// RFC 5882 Section 4.2.1: "Therefore, when a BFD session transitions from Up to
// Down, action SHOULD be taken in the control protocol to signal the lack of
// connectivity for the path over which BFD is running." No later change says
// that a path failed before it, so the fact moves to the newest one. PathFailed
// is then true for that one too, so discarding it moves the fact again.
//
// Nothing is ever put back: the subscriber can read at the same time, and would
// then get the changes out of order. When it emptied ch first there is nothing
// to discard and there is room.
func discardOldest(ch chan api.StateChange) bool {
	select {
	case oldest := <-ch:
		return oldest.PathFailed()
	default:
		return false
	}
}

// publishRemoteAdminDownLocked tells the subscribers that the neighbor went to
// AdminDown while this session was already Down. The local state does not move
// then, so makeNotify does not run: RFC 5880 Section 6.8.6 changes the state on
// a received AdminDown only "If bfd.SessionState is not Down".
//
// RFC 5882 Section 4.1: "If the session state on either the local or remote
// system (if known) is AdminDown, BFD has been administratively disabled, and
// the establishment of a control protocol adjacency MUST be allowed." A client
// that holds its adjacency because the session is Down has to learn of it.
//
// It is no transition: the state, the diagnostic and When are those of the last
// one, and neither the history nor the metrics count it. The opposite change is
// never published this way, because a client reads a Down without
// RemoteAdminDown as a path failure when nothing says what it left. The caller
// MUST hold l.mu.
func (l *Loop) publishRemoteAdminDownLocked(entry *sessionEntry) {
	when := entry.lastChange
	if when.IsZero() {
		when = entry.createdAt
	}
	l.publishLocked(entry, api.StateChange{
		Key:             entry.machine.Key(),
		State:           entry.lastState,
		Diag:            entry.lastDiag,
		When:            when,
		RemoteAdminDown: true,
		Previous:        api.PreviousStateOf(entry.lastState),
	})
}

// trySendStateChange attempts a non-blocking send onto ch and returns
// true on success, false when the channel is full or closed. The
// capacity check is not racy for the full-channel case because every
// sender holds l.mu.
//
// The recover guard handles Loop.Stop closing the channel between the
// publishLocked snapshot (taken under subsMu) and this send (running
// outside subsMu): Stop closes the channels without l.mu. Without the
// guard a Shutdown or Enable that runs during Stop would panic on
// send-to-closed-channel. Unsubscribe closes nothing, and
// closeSubscribersLocked runs under l.mu, so neither can race this send.
func trySendStateChange(ch chan api.StateChange, change api.StateChange) (sent bool) {
	defer func() {
		if r := recover(); r != nil {
			sent = false
		}
	}()
	if cap(ch)-len(ch) == 0 {
		return false
	}
	ch <- change
	return true
}
