// Design: standards/rfc/short/rfc5880.md -- packet reception and timer firing
// Overview: engine.go -- Loop struct, lifecycle, and session registry
//
// Express-loop goroutine logic. Drains the transport's RX channel,
// dispatches incoming packets to sessions by Your Discriminator (or by
// session key for first packets), fires per-session timers on a fixed
// poll interval, and writes outgoing packets back to the transport.
package engine

import (
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// engineLog is the lazy logger for the BFD engine express-loop. Send
// failures and detection-time events log here so operators can correlate
// session flaps with the underlying transport state.
var engineLog = slogutil.LazyLoggerWithDesc("bfd.engine", "BFD control and echo session engine")

// run is the express-loop goroutine. It owns the session map for the
// duration of its execution; mutations from EnsureSession/ReleaseSession
// must be made under l.mu but are observed safely between iterations.
//
// The loop alternates between draining one batch of received packets and
// running one timer-tick pass. The poll interval is PollInterval; ticker
// fires drive both the detection-time check and the periodic-TX check.
//
// The draining itself is the express task (serve), entered again after a
// contained panic: a Ze defect met while serving one session takes that
// session Down and never the loop, so every other session keeps running.
func (l *Loop) run() {
	defer close(l.doneCh)
	rx := l.transport.RX()
	var echoRx <-chan transport.Inbound
	if l.echoTransport != nil {
		echoRx = l.echoTransport.RX()
	}
	ticker := l.clk.NewTicker(PollInterval)
	defer ticker.Stop()

	for l.serve(rx, &echoRx, ticker) {
		// The pass ended on a contained panic; the next one serves on.
	}
}

// The work the express loop names in a contained panic's message-type field.
const (
	workControl = "control"
	workEcho    = "echo"
	workTimers  = "timers"
)

// serve is the express task: it drains received packets and fires timers until
// the loop stops, answering false, or until a panic ends the pass, answering
// true. The guard then takes the session being served Down (endServedSession).
// echoRx is the caller's, so a closed echo half stays closed across passes. A
// loop with no bound of its own: it runs for the life of the Loop.
func (l *Loop) serve(rx <-chan transport.Inbound, echoRx *<-chan transport.Inbound, ticker clock.Ticker) (again bool) { //nolint:gocritic // ptrToRefParam: serve nils the caller's echo channel when it closes, so a closed echo half stays closed in the next pass, after a panic too
	defer expressGuard.Task(taskExpress, expressRestart).Contain(l.describeExpress, func(*taskguard.Panic) {
		l.endServedSession()
		again = true
	})

	for {
		select {
		case <-l.stopCh:
			return false
		case in, ok := <-rx:
			if !ok {
				return false
			}
			l.serving, l.servingWork = nil, workControl
			l.handleInbound(in)
		case in, ok := <-*echoRx:
			if !ok {
				// A nil channel blocks forever so this
				// branch only fires when the echo transport
				// has actively closed its RX. Treat it as a
				// clean shutdown of the echo half without
				// disturbing the Control path.
				*echoRx = nil
				continue
			}
			l.serving, l.servingWork = nil, workEcho
			l.handleEchoInbound(in)
		case <-ticker.C():
			l.serving, l.servingWork = nil, workTimers
			l.tick()
		}
	}
}

// handleInbound parses one received packet, looks up the session, and
// drives the FSM. Inbound buffers are released back to the transport
// pool before this function returns.
func (l *Loop) handleInbound(in transport.Inbound) {
	defer in.Release()

	l.captureRx(in.Bytes)

	c, _, err := packet.ParseControl(in.Bytes)
	if err != nil {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	var entry *sessionEntry
	if c.YourDiscriminator == 0 {
		// RFC 5880 Section 6.8.6: "If the Your Discriminator field
		// is zero, the session MUST be selected based on some
		// combination of other fields". The section names source
		// addressing information, the My Discriminator field and
		// the ingress interface as candidates, and leaves the exact
		// combination to the application.
		//
		// Ze uses (peer, local, vrf, iface, mode). That covers the
		// source addressing information and the ingress interface.
		// It keys the byKey index, so the first packet costs one
		// O(1) lookup.
		// A link the packet names as a zone and the session names as an
		// interface is one link, and firstPacketObserved reduces both forms to
		// the iface field (engine.go, reconcileZone).
		index := firstPacketObserved(in)
		// A key field the session left UNSET does not participate in the match
		// (engine.go, keyRelaxation). The walk is ordered most-specific first,
		// so the exact key is tried before any relaxation and a session that
		// named a link always beats one that did not for packets on that link.
		// One such session needs no sibling to show the cost: alone, it takes
		// the first packet from every link and every local address in its
		// remaining tuple.
		for _, drop := range keyRelaxations {
			if entry = l.byKey[index.without(drop)]; entry != nil {
				break
			}
		}
	} else {
		entry = l.byDiscr[c.YourDiscriminator]
	}
	if entry == nil {
		return
	}
	l.serving = entry

	// Apply RFC 5881 Section 5's single-hop gate and the local multi-hop
	// MinTTL policy before feeding packets to the FSM. The check runs after
	// the session lookup because multi-hop MinTTL is per-session.
	if !passesTTLGate(in, entry.machine.MinTTL()) {
		engineLog().Debug("ttl gate drop",
			"mode", in.Mode.String(),
			"ttl", in.TTL,
			"peer", in.From,
			"min-ttl", entry.machine.MinTTL())
		return
	}

	if c.YourDiscriminator == 0 {
		if entry.fromAnotherRemoteSession(in.Local, c.MyDiscriminator) {
			engineLog().Debug("bfd dropped a first packet of another session of the peer, this one is Up with a different one",
				"peer", in.From, "local", in.Local, "remote-discriminator", c.MyDiscriminator)
			if hook := l.metricsHook.Load(); hook != nil {
				(*hook).OnFirstPacketIgnored(in.Mode.String())
			}
			return
		}
	}

	entry.rxPackets++
	if hook := l.metricsHook.Load(); hook != nil {
		(*hook).OnRxPacket(in.Mode.String())
	}

	// RFC 5880 §6.8.6: authenticate before the reception procedure
	// runs. A mismatch or short auth section drops the packet
	// entirely and increments the auth-failures counter. Sessions
	// without an installed signer/verifier skip this branch and
	// fall through to Receive, which enforces the A-bit match.
	if c.Auth && entry.machine.HasAuth() {
		if err := entry.machine.Verify(in.Bytes, c); err != nil {
			l.warnAuthFailedLocked(entry, in, err)
			return
		}
		clearAuthWarning(entry)
	}

	stateBefore, remoteBefore := entry.machine.State(), entry.machine.RemoteState()
	if err := entry.machine.Receive(c); err != nil {
		return
	}
	entry.remoteSendsTo = in.Local
	// From Init or Up, a neighbor's AdminDown is a change to Down, and Receive
	// published it with the same answer (makeNotify).
	if stateBefore == packet.StateDown && c.State == packet.StateAdminDown {
		if remoteBefore != packet.StateAdminDown {
			l.publishRemoteAdminDownLocked(entry)
		}
	}

	// RFC 5880 Section 6.8.6: respond to a Poll with a Final immediately.
	if c.Poll {
		l.sendLocked(entry, entry.machine.BuildFinal())
	}
}

// passesTTLGate enforces the RFC 5881 Section 5 single-hop GTSM rule and
// the session's local multi-hop minimum-TTL policy.
//
// Single-hop BFD requires the received IP TTL / IPv6 Hop Limit to be
// exactly 255. Any other value means the packet traversed at least one
// router and therefore cannot be a legitimate single-hop Control packet.
// A transport that cannot extract the real TTL leaves in.TTL = 0, which
// fails this check -- fail-closed is the intended behavior when the
// kernel does not expose the cmsg.
//
// For multi-hop BFD, operators set a local acceptance floor with MinTTL
// (default 254). Packets below that floor are discarded. RFC 5883 Section 5
// specifies UDP destination port 4784, not this local minimum-TTL policy.
func passesTTLGate(in transport.Inbound, minTTL uint8) bool {
	switch in.Mode {
	case api.SingleHop:
		// RFC 5881 Section 5: "The TTL or Hop Limit of the received
		// packet MUST be 255."
		return in.TTL == 255
	case api.MultiHop:
		// Local policy is inclusive: TTL == MinTTL passes.
		return in.TTL >= minTTL
	default:
		// Transport modes are open input; an unknown mode fails the gate.
		return false
	}
}

// tick runs the timer-driven half of the express loop. For every active
// session it: (1) checks the detection-time deadline; (2) forgets the sequence
// number of a peer that has been silent for twice the Detection Time;
// (3) decides whether the periodic-TX timer is due and sends a packet if so.
//
// RFC 5880 Section 6.8.7: the next transmission deadline is set with a
// per-packet jitter reduction via applyJitter. The reduction is drawn
// once per TX and applied through Machine.AdvanceTxWithJitter so the
// session's nextTxAt moves forward by TransmitInterval - jitter.
func (l *Loop) tick() {
	now := l.clk.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	// Rebuilding the first-packet index costs as much as the loop has sessions,
	// so a tick that removes many of them rebuilds it once, at the end. It is
	// deferred because a panic later in the pass is contained (serve), and the
	// index would go on naming the sessions already removed.
	retired := false
	defer func() {
		if retired {
			l.reindexLocked()
		}
	}()

	// Newest first, so retireReleasedLocked can remove the entry being served
	// without moving one still to come.
	for _, entry := range slices.Backward(l.entries) {
		l.serving = entry
		if entry.released {
			// A released session waits out its Detection Time
			// (ReleaseSession, RFC 5880 Section 6.8.1) and, in AdminDown,
			// keeps transmitting below until its peer has been told.
			if l.retireReleasedLocked(entry, now) {
				retired = true
				continue
			}
		}
		entry.machine.CheckDetection(now)
		// RFC 5880 Section 6.8.1: bfd.AuthSeqKnown MUST be set to zero after
		// twice the Detection Time with no packet received.
		entry.machine.ForgetSilentPeer(now)
		expireQuietWarnings(entry, now)

		if entry.machine.State() == packet.StateAdminDown {
			// RFC 5880 Section 6.8.16: "BFD Control packets SHOULD be
			// transmitted for at least a Detection Time after transitioning
			// to AdminDown state in order to ensure that the remote system is
			// aware of the state change." Ze sends for three Detection
			// Times, the length AdminDownTransmitEnd holds, and then falls
			// silent: of the Section's MAY to go on indefinitely it takes
			// only that bounded extension.
			if !now.Before(entry.machine.AdminDownTransmitEnd()) {
				continue
			}
		}
		next := entry.machine.NextTxDeadline()
		if next.IsZero() {
			continue
		}
		if !now.Before(next) {
			l.sendLocked(entry, entry.machine.Build())
			base := entry.machine.TransmitInterval()
			reduction := l.applyJitter(base, entry.machine.DetectMult())
			entry.machine.AdvanceTxWithJitter(now, reduction)
		}
	}
	l.serving = nil

	l.echoTickLocked(now)
}

// sendLocked encodes the Control packet via the packet pool and pushes it
// to the transport. Caller MUST hold l.mu.
//
// A loop with no socket sends nothing, so it signs nothing either: the sequence
// number of an authenticated session stays the one that follows its last packet.
//
// The VRF and Interface fields come from the session key so the transport
// layer can bind to the correct interface (SO_BINDTODEVICE on Linux) and
// tag inbound replies with the matching tuple. A peer's reply then matches
// the byKey index on (peer, vrf, mode, interface) exactly. transmitLocked
// chooses the local address the packet leaves from.
func (l *Loop) sendLocked(entry *sessionEntry, c packet.Control) {
	if !l.hasControlSocketLocked() {
		return
	}
	pb := packet.Acquire()
	defer packet.Release(pb)
	buf := pb.Data()

	n := c.WriteTo(buf, 0)
	// RFC 5880 §6.7: append the authentication section immediately
	// after the mandatory bytes when the session is authenticated.
	// Machine.Sign writes Type/Len/KeyID/Seq/Digest using the
	// current bfd.XmitAuthSeq; AdvanceAuthSeq bumps and persists
	// the counter for the next TX.
	if entry.machine.HasAuth() && c.Auth {
		n += entry.machine.Sign(buf, n)
		entry.machine.AdvanceAuthSeq()
	}

	key := entry.machine.Key()
	out := transport.Outbound{
		To:        entry.machine.PeerAddr(),
		VRF:       key.VRF,
		Interface: key.Interface,
		Mode:      key.Mode,
		Bytes:     buf[:n],
	}
	l.captureTx(out.Bytes)
	if err := l.transmitLocked(entry, out); err != nil {
		l.warnSendFailedLocked(entry, sendKindControl, err)
		return
	}
	clearSendWarning(entry, sendKindControl)
	entry.txPackets++
	if hook := l.metricsHook.Load(); hook != nil {
		(*hook).OnTxPacket(key.Mode.String())
	}
}

// sendWarnInterval bounds how often one session's failed transmissions, and
// its packets that fail authentication, are logged at Warn and raised. A
// failure that does not clear repeats on every transmit interval, up to 300
// times a second; one line a minute names the cause without burying the log.
// It bounds the Warn for a client that is behind in the same way
// (warnClientBehindLocked).
const sendWarnInterval = time.Minute

// warningQuiet is how long a session's raised send or authentication warning
// outlives its last failed packet when nothing clears it sooner: two Warn
// windows, so a failure that goes on is still refreshed by its next Warn
// before tick withdraws it (expireQuietWarnings).
const warningQuiet = 2 * sendWarnInterval

// handle is the engine's implementation of api.SessionHandle. key is the key
// the session was created with and entry the session; client is the hold
// EnsureSession gave this caller, which ReleaseSession removes. A handle built
// without an entry and a client (the tests' direct Shutdown and Enable calls)
// finds the session by key and holds nothing: releasing it releases nothing.
type handle struct {
	loop   *Loop
	key    api.Key
	entry  *sessionEntry
	client *sessionClient
}

// sessionLocked answers the session h names, nil once the loop has removed it.
// The caller MUST hold the loop's mu.
func (h *handle) sessionLocked() *sessionEntry {
	entry := h.entry
	if entry == nil {
		entry = h.loop.sessions[h.key]
	}
	// refuse-by-default: guards ReleaseSession -- nil is the removed session every caller checks for.
	if entry == nil {
		return nil
	}
	if h.loop.byDiscr[entry.machine.LocalDiscriminator()] != entry {
		return nil
	}
	return entry
}

// Key returns the key the session was created with. Clients that joined since
// can have named another local address, so it says which session this is, and
// not where its packets leave from (sessionEntry.localInUse).
func (h *handle) Key() api.Key { return h.key }

// Subscribe registers a buffered channel for state-change notifications, and
// delivers the session's CURRENT state on it as the first value, marked
// api.StateChange.Initial.
//
// The snapshot is what makes the seam total. EnsureSession on an existing key
// only bumps a refcount, so a client that subscribes to a session another
// client already brought Up would otherwise wait for a transition that never
// comes, and could only guess at the state meanwhile. A BGP peer running
// draft-ietf-idr-bgp-bfd-strict-mode against a neighbor that also has a
// top-level `bfd { session ... }` entry is exactly that client, and its guess
// held it out of Established for the life of the process.
//
// The alternative, a State() accessor, leaves the race in every caller: a
// transition between the read and the subscription is either missed or seen
// twice, and each caller has to order the two calls correctly. Delivering it on
// the channel means the first value a subscriber reads is a state the session
// really held, and one place can be wrong instead of three. A subscriber that
// lets its buffer fill before it reads can lose the snapshot (publishLocked).
// What it reads first is then a later transition.
//
// Loop.subscribe takes the snapshot and registers the channel as ONE critical
// section, in makeNotify's own lock order, so no transition can land in the gap
// and reach a subscriber list this channel is not yet in. Callers MUST branch
// on Initial: a session that has not come up yet sits in Down, and a client
// that treats that snapshot as a failure tears down an adjacency it just opened
// (api.StateChange.Initial).
func (h *handle) Subscribe() <-chan api.StateChange {
	return h.loop.subscribe(h)
}

// Unsubscribe removes ch from the subscriber list so the express loop
// no longer delivers state changes to it. The channel is NOT closed
// here: the express loop may still hold a snapshot of the list (taken
// under subsMu in makeNotify) and attempt a send after Unsubscribe
// returns. Closing here would race with that send. Loop.Stop is
// responsible for closing every subscriber channel after the express
// loop has exited.
func (h *handle) Unsubscribe(ch <-chan api.StateChange) {
	h.loop.subsMu.Lock()
	defer h.loop.subsMu.Unlock()
	subs := h.loop.subscribers[h.entry]
	for i, c := range subs {
		if c == ch {
			h.loop.subscribers[h.entry] = append(subs[:i], subs[i+1:]...)
			return
		}
	}
}

// Shutdown forces the session into AdminDown via session.Machine.AdminDown
// (RFC 5880 §6.8.16). Returns an error only when the session has been torn
// down between handle creation and the call. Safe for concurrent use.
func (h *handle) Shutdown() error {
	h.loop.mu.Lock()
	defer h.loop.mu.Unlock()
	entry := h.sessionLocked()
	if entry == nil {
		return ErrUnknownSession
	}
	entry.machine.AdminDown(packet.DiagAdminDown)
	return nil
}

// Enable transitions the session out of AdminDown back to Down so the
// handshake can resume. No-op if the session is not currently AdminDown.
func (h *handle) Enable() error {
	h.loop.mu.Lock()
	defer h.loop.mu.Unlock()
	entry := h.sessionLocked()
	if entry == nil {
		return ErrUnknownSession
	}
	entry.machine.AdminEnable()
	return nil
}
