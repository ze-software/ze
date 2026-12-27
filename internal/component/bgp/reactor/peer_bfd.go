// Design: standards/rfc/short/rfc5882.md -- BFD client contract
// RFC: standards/rfc/drafts/draft-ietf-idr-bgp-bfd-strict-mode.txt -- Sections 4 and 7
// Overview: peer.go -- Peer struct and lifecycle
// Related: peer_run.go -- FSM callback that starts/stops the BFD client
// Related: session_bfd_strict.go -- the wire half of the strict-mode draft
//
// BFD client glue for a BGP peer. When the operator opts into BFD via
// `bgp peer connection bfd { ... }`, the peer opens one BFD session and
// subscribes to its state channel. The client:
//
//  1. Calls api.GetService() to reach the in-process BFD engine. If
//     nil (BFD plugin not loaded), a non-strict peer runs without BFD
//     and logs a warning -- the BGP session is not blocked.
//  2. Builds a SessionRequest from PeerSettings and calls
//     Service.EnsureSession.
//  3. Subscribes to state changes on the returned handle.
//  4. Runs a per-peer subscriber goroutine that turns each BFD state
//     change into one of FSM events 30 to 32 and delivers it to the
//     live session (session_bfd_strict.go, handleBFDEvent). A move from
//     Up to Down in Established becomes a teardown carrying RFC 9384
//     Cease subcode 10 ("BFD Down"); the other states have the answers
//     draft-ietf-idr-bgp-bfd-strict-mode Section 8 gives them.
//
// WHEN the session opens depends on strict mode, and this is the whole
// difference draft-ietf-idr-bgp-bfd-strict-mode Section 7 asks for:
//
//   - Non-strict: on entry to Established, released on exit. BFD is a
//     failure detector for a session that is already up (RFC 5882
//     Section 10.2), so there is nothing to detect before then.
//   - Strict: before the BGP FSM starts, and held until the peer stops.
//     "Implementations SHOULD start the BFD session associated with the
//     BGP BFD strict-mode session prior to the BGP FSM starting", and
//     "implementations SHOULD NOT immediately destroy BFD sessions when
//     associated BGP connections transition to Idle."
//
// Lifecycle: the subscriber goroutine is a per-session worker (not
// per-event) per rules/goroutine-lifecycle.md. It exits when either
// releaseBFDClient closes the stop channel or the subscription channel
// closes (handle released or loop torn down). awaitBFDRelease waits on
// the done channel, on a goroutine that is never the subscriber: the
// down of Peer.runOnce after a session left Established, and
// stopBFDClient everywhere else.
package reactor

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/core/report"
)

// bfdClient holds the per-peer BFD session state. Zero value is safe
// (unused until the peer opts into BFD). The handle fields are
// protected by mu because stopBFDClient may be called concurrently
// with the subscriber goroutine draining the subscription channel.
type bfdClient struct {
	failure string // last failed start or vanished engine, under mu
	mu      sync.Mutex
	svc     api.Service
	handle  api.SessionHandle
	sub     <-chan api.StateChange
	stop    chan struct{}
	done    chan struct{}

	// starting says a call is between EnsureSession and the store below,
	// so a concurrent caller declines rather than opening a second
	// session whose subscriber nothing would ever stop.
	starting bool

	// canceled says a stopBFDClient ran while a start was in flight: the
	// start found nothing to stop, so the start MUST release the session
	// it opened instead of storing it. Written under mu.
	canceled bool

	// restart says a startBFDClient declined while a start was in flight,
	// so the start in flight MUST open again, from the opt-in as it is then,
	// when a stop canceled it. A reload stops and then starts
	// (Peer.applyBFDOptInChange): its start declines, and without this the
	// canceled start would leave the peer with no session for the new
	// opt-in. A stop clears it, since a stop with no start after it asks for
	// no session. Written under mu.
	//
	// canceled and restart are cleared only inside the critical section that
	// claims starting, or that decides another pass: a stop or a declined
	// start landing between that section and the pass, or while a canceled
	// pass releases its session, MUST reach the next pass.
	restart bool

	// afterClaim is a test seam, nil in production: startBFDClient calls it
	// after it claimed starting and before the first pass.
	afterClaim func()

	// reading is the session's state and the time it entered that state,
	// published as ONE value. It is atomic rather than under mu because the
	// OPEN rail reads it on the session's read goroutine while the
	// subscriber writes it (Peer.bfdSessionState). The two facts share one
	// pointer because two atomics tear: a reader between the subscriber's
	// two stores saw the new state beside the OLD state's entry time, and
	// Section 10's hold-down then measured an Up from before it happened.
	reading atomic.Pointer[bfdReading]

	// live says whether a BFD session is open at all. A closed session
	// and a session in Down state are different facts: the strict-mode
	// gate holds for both, but only the first means no forwarding-path
	// check is running (session_bfd_strict.go, bfdStrictHolds).
	live atomic.Bool
}

// bfdReading is one reading of a peer's BFD session. It is immutable once
// published: the subscriber replaces the pointer rather than editing the value.
type bfdReading struct {
	// state is the draft-ietf-idr-bgp-bfd-strict-mode Section 3
	// bfd.SessionState attribute.
	state api.State

	// since is when the session entered state. It is what
	// draft-ietf-idr-bgp-bfd-strict-mode Section 10 measures -- "the BFD
	// session has been Up for the desired amount of time" -- and it is a
	// property of the BFD session rather than of any one BGP connection,
	// which is why it lives on the peer: Section 7 keeps the BFD session
	// open across a teardown, so a link that has been up for a minute owes
	// no hold-down on the next attempt.
	since time.Time

	// remoteAdminDown says the neighbor's own session was AdminDown at that
	// reading (api.StateChange.RemoteAdminDown). A Down with it and a Down
	// without it have opposite answers (bfdClientState).
	remoteAdminDown bool
}

// reports answers whether r already holds what change says.
func (r *bfdReading) reports(change api.StateChange) bool {
	return r.state == change.State && r.remoteAdminDown == change.RemoteAdminDown
}

// bfdClientState answers the BFD state BGP acts on, which is AdminDown when
// either end switched BFD off. RFC 5880 Section 6.8.6 records the neighbor's
// AdminDown as a local Down, so the state alone does not say it.
//
// RFC 5882 Section 4.1: "If the session state on either the local or remote
// system (if known) is AdminDown, BFD has been administratively disabled, and
// the establishment of a control protocol adjacency MUST be allowed."
//
// BGP answers the two AdminDowns alike: neither holds a session
// (bfdStrictHolds, bfdHoldDownPending), and BfdAdminDown releases one that
// waits and closes none.
func bfdClientState(state api.State, remoteAdminDown bool) api.State {
	if state == api.StateDown && remoteAdminDown {
		return api.StateAdminDown
	}
	return state
}

// bfdStrict reports whether this peer runs the strict-mode procedures of
// draft-ietf-idr-bgp-bfd-strict-mode. It answers the draft's BfdEnabled and
// BfdStrictEnabled session attributes (Section 3, items 16 and 17) together,
// because item 17 says "If BfdEnabled is not TRUE for this BGP session, this
// attribute has no impact".
//
// It says nothing about BfdStrictNegotiated: whether the PEER agreed is
// decided by the OPEN exchange and lives on the session's FSM.
func (p *Peer) bfdStrict() bool {
	return bfdOptInStrict(p.bfdSettings())
}

// bfdOptInStrict answers whether an opt-in runs the strict-mode procedures:
// configured, enabled, and strict. A nil or disabled opt-in is not strict,
// whatever its Strict leaf says (draft-ietf-idr-bgp-bfd-strict-mode Section 3,
// item 17).
func bfdOptInStrict(cfg *BFDSettings) bool {
	return cfg != nil && cfg.Enabled && cfg.Strict
}

// bfdSettings answers the peer's BFD opt-in under p.mu. A reload swaps a
// non-strict opt-in onto a running peer (hotSwappableSettings), so every
// reader of a running peer's opt-in MUST come through here, or through
// bfdOptIn, never through p.settings.BFD. The swap replaces the pointer and
// never writes the pointed-to struct, so the answer stays consistent after
// the lock is released. Safe for concurrent use.
func (p *Peer) bfdSettings() *BFDSettings {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.BFD
}

// bfdOptIn answers the opt-in and the session request built from it, both
// read in one p.mu section so the request is the one the opt-in describes.
// Safe for concurrent use.
func (p *Peer) bfdOptIn() (*BFDSettings, api.SessionRequest) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.BFD, bfdRequestFor(p.settings)
}

// bfdSessionState answers the draft's bfd.SessionState session attribute for
// this peer. It answers AdminDown when the neighbor switched BFD off too
// (bfdClientState). The last return is false when no BFD session is open, which
// is the fact bfdStrictHolds needs and which no api.State can carry.
func (p *Peer) bfdSessionState() (api.State, time.Time, bool) {
	if !p.bfd.live.Load() {
		return api.StateAdminDown, time.Time{}, false
	}
	// startBFDClient publishes a reading before it sets live, so a live
	// session always has one.
	reading := p.bfd.reading.Load()
	return bfdClientState(reading.state, reading.remoteAdminDown), reading.since, true
}

// bfdSubState answers the draft-ietf-idr-bgp-bfd-strict-mode Section 8.1
// sub-state of this peer's live session, as the name Section 11 asks a display
// to show: "This draft introduces sub-states in the existing BGP finite state
// machine for tracking BFD session status inputs for strict mode operation.
// Implementations SHOULD provide visibility for these sub-states in its display
// of the BGP finite state machine."
//
// It answers the empty string where there is nothing to show, which is every
// peer that is not waiting for BFD, so a display renders the sub-state only
// where one exists rather than printing NONE against every peer in the table.
// The caller MUST hold p.mu to sample the same session as the peer state.
func (p *Peer) bfdSubState() string {
	session := p.session
	if session == nil {
		return ""
	}
	sub := session.fsm.BfdSubState()
	if sub == fsm.SubStateNone {
		return ""
	}
	return sub.String()
}

// startBFDClient opens a BFD session for this peer when the peer has
// opted in via config and the BFD plugin is running in the same
// process. Idempotent: a second call while a session is open is a
// no-op, which is what lets the strict path open the session before
// the FSM starts and the FSM callback still call it on Established.
//
// No-op if:
//
//   - PeerSettings.BFD is nil (operator did not opt in)
//   - PeerSettings.BFD.Enabled is false (opt-in suspended)
//   - api.GetService returns nil (BFD plugin not loaded)
//   - EnsureSession returns an error (logged, peer runs without BFD)
//
// For a NON-strict peer each of these lets the BGP session continue
// normally; BFD is strictly additive to the BGP hold-timer detection.
// For a STRICT peer the last two are a hard failure of what the
// operator configured, so they are logged at error and the session
// gate holds the peer out of Established (session_bfd_strict.go).
func (p *Peer) startBFDClient() {
	// The check and the store below are ONE critical section, held by
	// starting. Splitting them let two concurrent callers -- the strict
	// early start in runOnce and the FSM callback on Established -- both
	// see no handle, both call EnsureSession, and the second store orphan
	// the first subscriber goroutine with no stop channel to close it.
	p.bfd.mu.Lock()
	if p.bfd.handle != nil {
		p.bfd.mu.Unlock()
		return
	}
	if p.bfd.starting {
		p.bfd.restart = true
		p.bfd.mu.Unlock()
		return
	}
	p.bfd.starting = true
	p.bfd.canceled = false
	p.bfd.restart = false
	afterClaim := p.bfd.afterClaim
	p.bfd.mu.Unlock()
	if afterClaim != nil {
		afterClaim()
	}

	// Each pass reads the opt-in after the claim, so a reload that swapped
	// it before the pass is read here, and one that swaps it during the pass
	// stops and starts again, which cancels this pass and asks for another.
	// The loop is bounded by the reloads that land while EnsureSession runs.
	for {
		opened, again := p.openBFDSession()
		if again {
			continue
		}
		if opened == nil {
			return
		}
		p.runOpenedBFDClient(opened)
		return
	}
}

// openedBFD is what openBFDSession stored for one session: the opt-in it was
// opened for, the handle and its subscription, and the subscriber worker's
// stop and done channels.
type openedBFD struct {
	cfg    *BFDSettings
	handle api.SessionHandle
	sub    <-chan api.StateChange
	stop   chan struct{}
	done   chan struct{}
}

// openBFDSession is one pass of startBFDClient: it reads the opt-in, asks the
// BFD service for the session and subscribes, and stores all of it in one
// critical section unless a stop ran while it asked (bfdClient.canceled). A
// canceled pass releases what it opened and answers again when a start
// declined meanwhile (bfdClient.restart). It answers nil when it stored
// nothing, and clears starting then. The caller MUST have claimed starting,
// and only the claim, or a canceled pass deciding to pass again, clears
// canceled and restart.
func (p *Peer) openBFDSession() (*openedBFD, bool) {
	cfg, req := p.bfdOptIn()
	if cfg == nil {
		p.endBFDStart("")
		return nil, false
	}
	if !cfg.Enabled {
		p.endBFDStart("")
		return nil, false
	}
	svc := api.GetService()
	if svc == nil {
		p.endBFDStart("BFD plugin not loaded")
		if cfg.Strict {
			peerLogger().Error("bfd strict-mode configured but BFD plugin not loaded; peer is held down", "code", codeDoctorBGPBFDUnavailable, "fix", fixBFDUnavailable,
				"peer", p.settings.Address)
			return nil, false
		}
		peerLogger().Warn("bfd configured on peer but BFD plugin not loaded; peer runs without BFD", "code", codeDoctorBGPBFDUnavailable, "fix", fixBFDUnavailable,
			"peer", p.settings.Address)
		return nil, false
	}
	handle, err := svc.EnsureSession(req)
	opened := &openedBFD{cfg: cfg, handle: handle}
	if err == nil {
		opened.sub = handle.Subscribe()
		opened.stop = make(chan struct{})
		opened.done = make(chan struct{})
	}

	p.bfd.mu.Lock()
	if p.bfd.canceled {
		// The decision to pass again and the clearing of what asked for it
		// are one critical section: a stop during the release below sets
		// canceled for the next pass, which then releases instead of storing.
		again := p.bfd.restart
		if again {
			p.bfd.canceled = false
			p.bfd.restart = false
		} else {
			p.bfd.starting = false
		}
		p.bfd.mu.Unlock()
		if err == nil {
			handle.Unsubscribe(opened.sub)
			// RFC 5882 Section 8
			if releaseErr := svc.ReleaseSession(handle); releaseErr != nil {
				peerAddr := p.peerAddrLabel()
				peerLogger().Warn("bfd session release after canceled start failed",
					"code", codeDoctorBGPBFDUnavailable,
					"peer", peerAddr,
					"why", "a stale BFD session handle may remain active after the canceled BGP peer start",
					"fix", fixBFDUnavailable,
					"error", releaseErr)
				report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPBFDUnavailable, peerAddr,
					report.FitMessage("BGP peer "+peerAddr+" failed to release BFD session after canceled start: "+releaseErr.Error()),
					fixBFDUnavailable, wellKnownScanLogInterval)
			}
		}
		return nil, again
	}
	if err != nil {
		p.bfd.failure = err.Error()
		p.bfd.starting = false
		p.bfd.mu.Unlock()
		if cfg.Strict {
			peerLogger().Error("bfd strict-mode EnsureSession failed; peer is held down", "code", codeDoctorBGPBFDUnavailable, "fix", fixBFDUnavailable,
				"peer", p.settings.Address, "err", err)
			return nil, false
		}
		peerLogger().Warn("bfd EnsureSession failed; peer runs without BFD", "code", codeDoctorBGPBFDUnavailable, "fix", fixBFDUnavailable,
			"peer", p.settings.Address, "err", err)
		return nil, false
	}
	p.bfd.failure = ""
	p.bfd.svc = svc
	p.bfd.handle = handle
	p.bfd.sub = opened.sub
	p.bfd.stop = opened.stop
	p.bfd.done = opened.done
	p.bfd.starting = false
	p.bfd.restart = false
	p.bfd.mu.Unlock()
	return opened, false
}

// endBFDStart clears starting for a pass that opened nothing.
func (p *Peer) endBFDStart(failure string) {
	p.bfd.mu.Lock()
	p.bfd.failure = failure
	p.bfd.starting = false
	p.bfd.mu.Unlock()
}

// runOpenedBFDClient seeds the peer's reading from the session
// openBFDSession stored and starts the subscriber worker. It does neither when a
// stop released that session in between.
func (p *Peer) runOpenedBFDClient(opened *openedBFD) {
	cfg, handle, sub, stop, done := opened.cfg, opened.handle, opened.sub, opened.stop, opened.done

	// Seed from the engine's own snapshot rather than from an assumption.
	// api.SessionHandle.Subscribe delivers the session's current state as the
	// first value on the channel, marked Initial, so a session another client
	// already brought Up is read as Up here. EnsureSession on an existing key
	// only bumps a refcount, so without this a strict peer sharing a session
	// with a top-level `bfd { session ... }` entry read Down until the next
	// TRANSITION -- which for a stable link never comes -- and never
	// established.
	//
	// Read before live is published, so no reader can ever observe a live
	// session with no reading: api.StateAdminDown is 0, and bfdStrictHolds
	// reads AdminDown as "proceed" (ai/rules/principles.md).
	opening := bfdReading{state: api.StateDown, since: p.clock.Now()}
	openedOnFailure := false
	select {
	case snapshot := <-sub:
		opening.state = snapshot.State
		opening.remoteAdminDown = snapshot.RemoteAdminDown
		if snapshot.Initial {
			opening.since = bfdChangeTime(snapshot, opening.since)
		}
		// Without Initial, a real transition arrived first: this Service delivers
		// no snapshot, or the engine discarded it because the buffer filled before
		// this read. It is applied all the same, and the worker acts on a path
		// failure it reports. A snapshot never reports one.
		openedOnFailure = snapshot.PathFailed()
	default:
		// No snapshot at all. A Service that predates the Initial contract
		// leaves the opening state unknown, and RFC 5880 Section 6.8.1's own
		// answer -- a session starts in Down -- is the safe one: a strict peer
		// waits rather than establishing on a check nobody performed.
		peerLogger().Debug("bfd service delivered no initial state; assuming down",
			"peer", p.settings.Address)
	}
	p.bfd.mu.Lock()
	if p.bfd.handle != handle {
		// A stop released this session after openBFDSession stored it. A live
		// published now would name no session. The worker is not started, so done
		// is closed here: the stop can be waiting for it (awaitBFDRelease).
		p.bfd.mu.Unlock()
		close(done)
		return
	}
	p.bfd.reading.Store(&opening)
	p.bfd.live.Store(true)
	p.bfd.mu.Unlock()

	peerLogger().Info("bfd session opened for peer",
		"peer", p.settings.Address,
		"multi-hop", cfg.MultiHop,
		"strict", cfg.Strict,
		"profile", cfg.Profile)

	go p.runBFDClient(handle, sub, stop, done, openedOnFailure)
}

// runBFDClient is the goroutine of one open BFD client: runBFDSubscriber, until
// stop or a closed channel ends it. openedOnFailure says that the first value
// runOpenedBFDClient read was a path failure. That failure is delivered here and
// not there, because the caller there can be the FSM callback, which must not
// enter the session again.
func (p *Peer) runBFDClient(
	handle api.SessionHandle,
	sub <-chan api.StateChange,
	stop <-chan struct{},
	done chan<- struct{},
	openedOnFailure bool,
) {
	if openedOnFailure {
		// RFC 5882 Section 4.2.1
		p.deliverBFDEvent(fsm.EventBfdDown)
	}
	p.runBFDSubscriber(handle, sub, stop, done)
}

// runBFDSubscriber is the per-peer subscriber worker. It drains the
// subscription channel until either stop is signaled or the channel
// closes (the BFD engine stopped: endVanishedBFDSession), and turns each BFD
// state change into the FSM event draft-ietf-idr-bgp-bfd-strict-mode Section 4
// names for it.
//
//	BFD Up        -> Event 32, BfdUp
//	BFD Down      -> Event 31, BfdDown
//	BFD AdminDown -> Event 30, BfdAdminDown
//	BFD Init      -> no event: the draft names none, because Init is a
//	                 handshake step rather than a verdict on the path.
//
// A Down that the neighbor's own AdminDown caused counts as AdminDown here
// (bfdClientState). A Down of a session that was not Up before has its own entry
// point, because an Established session does not act on it
// (Session.handleBFDBringUpFailure). The engine says which one it is
// (api.StateChange.PathFailed). The stored reading cannot, because it misses a
// state whose change was discarded.
//
// What each event DOES is the FSM's decision, state by state (fsm/fsm.go),
// and the NOTIFICATION each one owes is the session's (session_bfd_strict.go).
// This function decides nothing but the translation.
func (p *Peer) runBFDSubscriber(
	handle api.SessionHandle,
	sub <-chan api.StateChange,
	stop <-chan struct{},
	done chan<- struct{},
) {
	defer close(done)
	for {
		select {
		case <-stop:
			return
		case change, ok := <-sub:
			if !ok {
				p.endVanishedBFDSession(handle)
				return
			}
			// The entry time moves with the state, because Section 10
			// measures how long the session has held the state it is in.
			//
			// From change.When, the ENGINE's stamp for this change, and not
			// from this peer's clock. The snapshot's When comes from the same
			// place, so both paths answer on one clock: mixing them is
			// invisible in production, where both are real, and makes the
			// hold-down remainder nonsense the moment a test injects one.
			//
			// This goroutine is the only writer once live is set, so no other
			// store can land between the load and the store below.
			//
			// A change that entered its state is stored even when the reading
			// already names that state: the engine can discard the changes in
			// between (engine.publishLocked), and a second Up is a new entry
			// time, not a repeat of the first.
			if change.Entered() || !p.bfd.reading.Load().reports(change) {
				p.bfd.reading.Store(&bfdReading{
					state:           change.State,
					since:           bfdChangeTime(change, p.clock.Now()),
					remoteAdminDown: change.RemoteAdminDown,
				})
			}
			if change.Initial {
				// startBFDClient already consumed the snapshot in the normal
				// case; one arriving here means a Service delivered it late.
				// It is a STATE, not a transition, so it raises no FSM event.
				// The draft's events are transitions by definition -- Section
				// 4 defines Event 31 as "The BFD session ... has transitioned
				// to the Down state" -- so a snapshot raises none of them, and
				// that is what makes the suppression conformant rather than a
				// judgement about Down.
				//
				// Section 8.3.2 is the supporting reading, not the rule: its
				// normative arm ignores BfdDown in the Connect state, and its
				// explanation is that "A BFD session can transition to Down
				// from the Init state, indicating the session has failed to
				// come Up". Section 8.5.2 DOES close an OpenSent session on a
				// real BfdDown when strict is negotiated, which is why only
				// the snapshot is suppressed here.
				//
				// Recording it is the whole job; the OPEN rail reads it.
				p.bfd.reading.Store(&bfdReading{
					state:           change.State,
					since:           bfdChangeTime(change, p.clock.Now()),
					remoteAdminDown: change.RemoteAdminDown,
				})
				continue
			}
			// RFC 5882 Section 4.2: "If a BFD session transitions from Up state
			// to AdminDown, or the session transitions from Up to Down because
			// the remote system is indicating that the session is in state
			// AdminDown, clients SHOULD NOT take any control protocol action."
			//
			// The two cases are indistinguishable in the LOCAL state by design:
			// RFC 5880 Section 6.8.6 folds a received AdminDown into a local
			// Down with diag 3, and applyTransitionLocked sets that same diag
			// when an Up session receives a plain Down. So the neighbor's own
			// state is what separates a path failure from a neighbor who
			// switched BFD off, and api.StateChange carries it.
			//
			// Section 3.2 makes the SHOULD conditional on the client having
			// "independent means of liveness detection (typically, control
			// protocols)", and BGP has one: its own hold timer still runs, so a
			// path that really failed takes the session down on the hold time
			// rather than not at all.
			//
			// So the neighbor's AdminDown raises BfdAdminDown and not BfdDown.
			// Established and OpenConfirm ignore that event
			// (draft-ietf-idr-bgp-bfd-strict-mode Sections 8.7.1 and 8.6.1),
			// which is the "no action" above. A session that waits for BFD is
			// released by it, as RFC 5882 Section 4.1 requires
			// (bfdClientState): the adjacency "MUST be allowed".
			//
			// A path failure comes first, whatever state the change names: it can
			// stand for a failure this peer was too far behind to read
			// (api.StateChange.MissedPathFailure). RFC 5882 Section 4.2.1 asks for
			// an action on it, and the newest state then applies to what is left.
			if change.PathFailed() {
				peerLogger().Debug("bfd path failure",
					"peer", p.settings.Address,
					"bfd-state", change.State.String(),
					"bfd-diag", change.Diag.String(),
					"missed-earlier", change.MissedPathFailure)
				p.deliverBFDEvent(fsm.EventBfdDown)
			}
			event, mapped := bfdEventFor(bfdClientState(change.State, change.RemoteAdminDown))
			if !mapped {
				peerLogger().Debug("bfd state change with no FSM event",
					"peer", p.settings.Address,
					"bfd-state", change.State.String())
				continue
			}
			peerLogger().Debug("bfd state change",
				"peer", p.settings.Address,
				"bfd-state", change.State.String(),
				"bfd-diag", change.Diag.String(),
				"fsm-event", event.String())
			if event != fsm.EventBfdDown {
				p.deliverBFDEvent(event)
				continue
			}
			// A path failure was delivered above.
			if !change.PathFailed() {
				// RFC 5882 Section 3.3
				p.deliverToBFDSessions((*Session).handleBFDBringUpFailure)
			}
		}
	}
}

// endVanishedBFDSession is the subscriber's answer to its channel closing
// while this peer still holds handle: the BFD engine stopped, which closes
// every subscriber channel (engine.Loop.Stop), and the session is gone with
// it. The peer forgets the handle so the next startBFDClient asks the service
// again instead of returning on a handle that answers nothing, and no longer
// reports a live session. Nothing is released: the loop the handle named is
// gone, so there is no reference left to drop.
//
// When stopBFDClient or a reopen took the handle first, the peer's state
// already belongs to that caller and is left alone.
//
// The warning that the peer now runs without BFD is logged only while the
// daemon runs (daemonStopping): at daemon stop the BFD engine can stop first,
// and the peer stops right after it.
//
// The FSM is told the session went AdminDown, because a BFD engine stopping
// is BFD being disabled on this system, and draft-ietf-idr-bgp-bfd-strict-mode
// Section 4, Event 35, says: "When BFD has been disabled, the local system
// will trigger a BfdAdminDown event instead." Section 8.7.1 ignores it in
// Established, matching RFC 5882 Section 4.2: "If a BFD session transitions
// from Up state to AdminDown ... clients SHOULD NOT take any control protocol
// action", so the BGP session keeps running on its hold timer. A strict peer
// waiting in a BfdUpPending sub-state proceeds (Sections 8.3.1 to 8.5.1), and
// its next OPEN finds no live session, so bfdStrictHolds holds it exactly as
// it holds a strict peer whose BFD plugin is not running.
//
// Called only from runBFDSubscriber, the goroutine that owns handle's channel.
func (p *Peer) endVanishedBFDSession(handle api.SessionHandle) {
	stopping := p.daemonStopping()
	p.bfd.mu.Lock()
	if p.bfd.handle != handle {
		p.bfd.mu.Unlock()
		return
	}
	if !stopping {
		p.bfd.failure = "BFD engine stopped"
	}
	p.bfd.svc = nil
	p.bfd.handle = nil
	p.bfd.sub = nil
	p.bfd.stop = nil
	p.bfd.done = nil
	// RFC 5880 Section 6.8.1: a session that exists again starts in Down.
	p.bfd.reading.Store(&bfdReading{state: api.StateDown, since: p.clock.Now()})
	p.bfd.live.Store(false)
	p.bfd.mu.Unlock()

	if stopping {
		peerLogger().Debug("bfd session ended with the daemon stop",
			"peer", p.settings.Address)
	} else {
		peerLogger().Warn("bfd session ended because the BFD engine stopped; peer runs without BFD", "code", codeDoctorBGPBFDUnavailable, "fix", fixBFDUnavailable,
			"peer", p.settings.Address)
	}
	// draft-ietf-idr-bgp-bfd-strict-mode Section 4, Event 35
	p.deliverBFDEvent(fsm.EventBfdAdminDown)
}

// daemonStopping answers whether the plugin server that hosts this peer's
// reactor has begun to stop, which is the daemon stopping: a reload never stops
// it (Reactor.cleanup). endVanishedBFDSession asks, because the server stops
// every plugin at once (process.ProcessManager.Stop closes each connection with
// no order between them), so the BFD engine can stop before the reactor stops
// this peer. "Peer runs without BFD" is then false: the peer is stopping too.
//
// The answer is ordered before the close it explains. pluginserver.Server.Stop
// marks the server stopped before it closes any plugin connection, and the BFD
// engine closes this peer's subscription only after its connection closed.
//
// A peer with no reactor, or a reactor with no plugin server, answers false,
// so the warning stays for every case this cannot tell apart.
func (p *Peer) daemonStopping() bool {
	p.mu.RLock()
	r := p.reactor
	p.mu.RUnlock()
	if r == nil {
		return false
	}
	if r.api == nil {
		return false
	}
	return !r.api.Running()
}

// bfdChangeTime answers when a BFD change happened, preferring the ENGINE's own
// stamp so the snapshot path and the transition path agree on one clock.
//
// draft-ietf-idr-bgp-bfd-strict-mode Section 10 measures how long the session
// has been Up, and that subtraction is only meaningful between two readings of
// the same clock. fallback covers a Service that leaves When unset, which is
// the only case where this peer's own clock is the best available answer.
func bfdChangeTime(change api.StateChange, fallback time.Time) time.Time {
	if change.When.IsZero() {
		return fallback
	}
	return change.When
}

// bfdEventFor maps a BFD session state onto the FSM event
// draft-ietf-idr-bgp-bfd-strict-mode Section 4 defines for it. The second
// return is false for a state the draft gives no event, which is Init alone.
func bfdEventFor(state api.State) (fsm.Event, bool) {
	switch state {
	case api.StateUp:
		return fsm.EventBfdUp, true
	case api.StateDown:
		return fsm.EventBfdDown, true
	case api.StateAdminDown:
		return fsm.EventBfdAdminDown, true
	case api.StateInit:
		return 0, false
	default:
		// BFD service states form an open set; unknown values deliver no event.
		return 0, false
	}
}

// deliverBFDEvent hands one FSM event to the peer's live session. A peer with
// no session right now has nowhere to deliver it, and that is normal for a
// strict peer: its BFD session outlives every BGP connection
// (draft-ietf-idr-bgp-bfd-strict-mode Section 7), so events arrive while the
// peer is between connection attempts. The state was already stored, and the
// next OPEN reads it (bfdStrictHolds).
func (p *Peer) deliverBFDEvent(event fsm.Event) {
	p.deliverToBFDSessions(func(session *Session) error { return session.handleBFDEvent(event) })
}

// deliverToBFDSessions runs deliver on the peer's live session and on the
// incoming connection that competes with it, when there is one.
func (p *Peer) deliverToBFDSessions(deliver func(*Session) error) {
	p.mu.RLock()
	session := p.session
	var pendingSession *Session
	if candidate, ok := p.pending.(*incomingCandidate); ok {
		pendingSession = candidate.session
	}
	if candidate := inboundCandidate(p.inbound); candidate != nil {
		pendingSession = candidate.session
	}
	p.mu.RUnlock()
	if pendingSession != nil {
		if pendingSession != session {
			deliverToBFDSession(pendingSession, deliver)
		}
	}
	if session != nil {
		deliverToBFDSession(session, deliver)
	}
}

// deliverToBFDSession gives failed BFD release work to this connection's
// failure owner. A write failure already records and closes its socket through
// retireWrite (including a doctor event for write-budget expiry); a connection
// retired concurrently can instead return ErrNotConnected. Neither outcome
// leaves a useful KEEPALIVE to retry on this socket. Closing and delivering
// Event 18 wakes its reader/bridge and completes the ordinary down, whose
// close reason remains this error. The peer's next Session is unaffected.
func deliverToBFDSession(session *Session, deliver func(*Session) error) {
	if err := deliver(session); err != nil {
		session.setCloseReason(err)
		session.closeConn()
		session.handleConnectionClose()
	}
}

// bfdRelease is what releaseBFDClient gave up: whether a BFD session was
// open, and the subscriber goroutine's exit channel, which awaitBFDRelease
// waits on. The zero value is "nothing was open".
type bfdRelease struct {
	released bool
	done     chan struct{}
}

// stopBFDClient releases the BFD handle, waits for the subscriber
// goroutine to exit, and clears the per-peer state so a subsequent
// startBFDClient is race-free. Idempotent: a no-op when no BFD session
// is currently open.
//
// Called from Peer.cleanup, which releases a strict peer's session:
// draft-ietf-idr-bgp-bfd-strict-mode Section 7 says implementations
// "SHOULD NOT immediately destroy BFD sessions when associated BGP
// connections transition to Idle", and a strict peer that tore its BFD
// session down on every failed attempt would restart the BFD handshake
// on each retry and never converge. The FSM leave-Established arm does
// NOT call it: the subscriber goroutine can be the one draining that
// callback, and waiting there on its own exit would never return. The arm
// calls releaseBFDClient and Peer.runOnce's down waits (peer_run.go).
func (p *Peer) stopBFDClient() {
	p.awaitBFDRelease(p.releaseBFDClient())
}

// releaseBFDClient is stopBFDClient's non-waiting half: it releases the
// handle and clears the per-peer state, and returns the subscriber's exit
// channel for awaitBFDRelease. Safe to call from any goroutine, the BFD
// subscriber included, because it waits on nothing.
func (p *Peer) releaseBFDClient() bfdRelease {
	p.bfd.mu.Lock()
	if p.bfd.starting {
		// A start in flight has no handle to stop yet: it releases what it
		// opens instead (openBFDSession).
		p.bfd.canceled = true
		p.bfd.restart = false
	}
	svc := p.bfd.svc
	handle := p.bfd.handle
	sub := p.bfd.sub
	stop := p.bfd.stop
	done := p.bfd.done
	p.bfd.svc = nil
	p.bfd.handle = nil
	p.bfd.sub = nil
	p.bfd.stop = nil
	p.bfd.done = nil
	if handle != nil {
		// Under the lock, with the handle: an open that lands after the unlock
		// publishes its own live (runOpenedBFDClient), and must not lose it here.
		p.bfd.live.Store(false)
	}
	p.bfd.mu.Unlock()

	if handle == nil {
		return bfdRelease{}
	}
	if stop != nil {
		close(stop)
	}
	handle.Unsubscribe(sub)
	if svc != nil {
		if err := svc.ReleaseSession(handle); err != nil {
			peerAddr := p.peerAddrLabel()
			peerLogger().Warn("bfd session release failed",
				"code", codeDoctorBGPBFDUnavailable,
				"peer", peerAddr,
				"why", "a stale BFD session handle may remain active after BGP released the client",
				"fix", fixBFDUnavailable,
				"error", err)
			report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPBFDUnavailable, peerAddr,
				report.FitMessage("BGP peer "+peerAddr+" failed to release BFD session: "+err.Error()),
				fixBFDUnavailable, wellKnownScanLogInterval)
		}
	}
	return bfdRelease{released: true, done: done}
}

// awaitBFDRelease waits for the subscriber goroutine a release stopped to
// exit. It MUST NOT run on that subscriber goroutine, which would wait on
// its own exit.
func (p *Peer) awaitBFDRelease(release bfdRelease) {
	if !release.released {
		return
	}
	if release.done != nil {
		<-release.done
	}
	peerLogger().Info("bfd session closed for peer", "peer", p.settings.Address)
}

// bfdOptInChange is what a reload's swap did to a running peer's BFD opt-in:
// the opt-in and its session request before and after the write. Both sides
// are non-strict, or the plan restarted instead (hotSwappableSettings).
type bfdOptInChange struct {
	before, after               *BFDSettings
	requestBefore, requestAfter api.SessionRequest
}

// reopens answers whether the change moves what the BFD client asks the
// engine for: the opt-in enabled or not, and, while enabled, the request.
// HoldTime and HoldDown act only in strict mode, so a non-strict opt-in that
// differs in nothing else asks for the same session.
func (c *bfdOptInChange) reopens() bool {
	enabledBefore := c.before != nil && c.before.Enabled
	enabledAfter := c.after != nil && c.after.Enabled
	if enabledBefore != enabledAfter {
		return true
	}
	return enabledAfter && c.requestBefore != c.requestAfter
}

// applyBFDOptInChange moves the running peer's BFD client to the opt-in a
// reload's swap just wrote, with no lock held: the release and the ensure
// each wait on the BFD service, and stopBFDClient waits on the subscriber.
// It opens and closes through startBFDClient and stopBFDClient, the same
// functions the FSM callback uses, and adds no third way.
//
// A non-strict peer runs its BFD client while Established, so the client is
// opened only on an Established peer; a peer that is not there yet opens it
// on entry, reading the opt-in written here. An edit releases and opens
// again, because the engine resolves the profile when a client asks
// (pluginService.EnsureSession). A start that lost a race with the exit
// from Established is undone, since the exit's stop may already have run.
func (p *Peer) applyBFDOptInChange(change *bfdOptInChange) {
	if !change.reopens() {
		return
	}
	// RFC 5882 Section 8
	p.stopBFDClient()
	if p.State() != PeerStateEstablished {
		return
	}
	p.startBFDClient()
	if p.State() != PeerStateEstablished {
		p.stopBFDClient()
	}
}

// bfdRequestFor builds an api.SessionRequest from PeerSettings. The
// peer's Address and LocalAddress supply the session tuple; the BFD
// block supplies mode, min-TTL, and the optional egress interface.
// Timer fields are left zero and the profile name is carried instead:
// the BFD plugin resolves it into timers, role and authentication in
// EnsureSession, and refuses a name its config does not define.
func bfdRequestFor(s *PeerSettings) api.SessionRequest {
	mode := api.SingleHop
	if s.BFD != nil && s.BFD.MultiHop {
		mode = api.MultiHop
	}
	req := api.SessionRequest{
		Peer:  s.Address,
		Local: s.LocalAddress,
		Mode:  mode,
	}
	applyBFDRequestVRF(&req, s)
	if s.BFD != nil {
		req.Interface = s.BFD.Interface
		req.MinTTL = s.BFD.MinTTL
		req.Profile = s.BFD.Profile
	}
	return req
}

// checkPeerBFDOptIns refuses a candidate in which a peer opts into BFD (a
// `connection bfd` container whose enabled leaf is true, the gate
// startBFDClient applies) while the candidate bfd section is absent or sets
// `enabled false`. The refusal names every such peer, so the operator removes
// the opt-ins before BFD: a strict peer then restarts and a non-strict one
// stays up, by the per-peer rule, rather than BFD vanishing under it.
func checkPeerBFDOptIns(peers []*PeerSettings, bfdData string) error {
	var optIns []string
	for _, s := range peers {
		if s.BFD == nil {
			continue
		}
		if !s.BFD.Enabled {
			continue
		}
		optIns = append(optIns, "peer "+s.Address.String())
	}
	return api.CheckOptIns(bfdData, optIns)
}

// VerifyPeerBFDProfiles is the commit check for BGP's config verify, reached
// through registry.BGPReactorHandle (verifyPeerBFDProfiles).
func (r *Reactor) VerifyPeerBFDProfiles(bgpTree map[string]any, bfdData string) error {
	if loaded, held, err := r.operationCandidate.fromTree(""); held {
		if err != nil {
			return err
		}
		return checkPeerBFDProfiles(loaded.peers, bfdData)
	}
	return verifyPeerBFDProfiles(bgpTree, bfdData)
}

// verifyPeerBFDProfiles is the commit check for every peer's
// `connection bfd { profile ... }`: bfdData is the candidate bfd section BGP
// reads (empty when the candidate has none). A profile the candidate does not
// define, or one the peer's hop mode may not use, is refused here, because
// EnsureSession would refuse it at session start and a non-strict peer would
// then run with no BFD and a log line as the only trace. The request is built
// by bfdRequestFor, so the mode checked is the mode the session would use.
//
// An EBGP peer whose BFD session runs unauthenticated is accepted with one Warn
// per check naming the peer (RFC 5882 Section 10.2), the profile when it names
// one, and in its fix attribute the auth block that resolves it. A peer that names no profile runs unauthenticated: bfdRequestFor
// sets no Auth, and resolveProfile in the bfd plugin applies no profile, so no
// auth block reaches the session.
func verifyPeerBFDProfiles(bgpTree map[string]any, bfdData string) error {
	peers, err := PeersFromTree(bgpTree)
	if err != nil {
		return err
	}
	return checkPeerBFDProfiles(peers, bfdData)
}

func checkPeerBFDProfiles(peers []*PeerSettings, bfdData string) error {
	if err := checkPeerBFDOptIns(peers, bfdData); err != nil {
		return err
	}
	for _, s := range peers {
		// The gate startBFDClient applies: no session, so no profile to check.
		if s.BFD == nil {
			continue
		}
		if !s.BFD.Enabled {
			continue
		}
		req := bfdRequestFor(s)
		authenticated := false
		if req.Profile != "" {
			var err error
			authenticated, err = api.CheckProfile(bfdData, req.Profile, req.Mode)
			if err != nil {
				return fmt.Errorf("peer %s: connection bfd: %w", s.Address, err)
			}
		}
		// Share the doctor's EBGP and authentication decision and its editor
		// commands. api.CheckProfile has already verified the named profile.
		finding, missing := BFDEBGPNoAuthFinding(s, func(string) bool { return authenticated })
		if !missing {
			continue
		}
		if req.Profile == "" {
			peerLogger().Warn("bfd session of an EBGP peer names no profile, so it has no authentication; RFC 5882 Section 10.2 recommends BFD authentication",
				"code", CodeDoctorBGPBFDEBGPNoAuth, "peer", s.Address, "fix", finding.Fix)
			continue
		}
		peerLogger().Warn("bfd profile of an EBGP peer has no authentication; RFC 5882 Section 10.2 recommends BFD authentication",
			"code", CodeDoctorBGPBFDEBGPNoAuth, "peer", s.Address, "profile", req.Profile, "fix", finding.Fix)
	}
	return nil
}
