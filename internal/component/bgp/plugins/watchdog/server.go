// Design: docs/architecture/rib-transition.md — watchdog plugin extraction
// Overview: watchdog.go — plugin main and SDK lifecycle
// Related: pool.go — route pool management
// Related: config.go — config parsing and route building
// Detail: pool_request.go — the words of announce and withdraw, and the unknown-group refusal

package watchdog

import (
	"errors"
	"fmt"
	"sync"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// watchdogServer manages watchdog route pools and command dispatch.
// Separated from SDK wiring for testability — tests inject a sendRoute
// function instead of a real SDK plugin.
type watchdogServer struct {
	// peerPools holds per-peer route pools, keyed by peer address.
	// Installed at Stage 2 and reconciled by each reload (config_tx.go).
	peerPools map[string]*poolSet

	// peerUp tracks which peers currently have an established session.
	peerUp map[string]bool

	// send sends a text command to a peer via the engine, and answers the
	// engine's refusal. In production this calls plugin.UpdateRoute; in tests
	// it's a hook. The configured pools send through sendRouteBatch, which logs
	// and raises a refusal; a given route's command answers it to the process (given.go).
	send func(peer, cmd string) error

	// sessionReady tells the engine this plugin has finished its initial
	// contribution for one peer. In production sessionReadyErr dispatches
	// `request peer <addr> plugin session ready session <token>`; in tests
	// either sessionReady or sessionReadyErr may be hooked.
	// Callers MUST pass the token captured from the peer-up event. The engine
	// credits completion only to the session whose initial routes were replayed.
	sessionReady    func(peer string, initialReplay uint64)
	sessionReadyErr func(peer string, initialReplay uint64) error

	// issues carries transient error events (AC-18, AC-56) to the daemon's
	// report bus over the plugin protocol.
	issues       *issuequeue.Queue
	endpointName string

	// owedSessionReady records peers whose session-ready report failed until
	// a later report succeeds or the peer resets (AC-18). Guarded by mu.
	owedSessionReady map[string]sessionReadyFailure

	// given holds the routes processes gave each watchdog at runtime
	// (`request bgp watchdog give`), keyed by watchdog name then givenKey.
	// givenCount is their total, bounded by givenRoutesMax (given.go).
	given      map[string]map[string]*givenRoute
	givenCount int

	mu sync.RWMutex
}

// newWatchdogServer creates a watchdog server with the given route sender and
// readiness signal. Either hook may be nil in a test that asserts neither.
func newWatchdogServer(send func(peer, cmd string) error, sessionReady func(peer string, initialReplay uint64)) *watchdogServer {
	return &watchdogServer{
		peerPools:        make(map[string]*poolSet),
		peerUp:           make(map[string]bool),
		send:             send,
		sessionReady:     sessionReady,
		endpointName:     watchdogPluginName,
		owedSessionReady: make(map[string]sessionReadyFailure),
		given:            make(map[string]map[string]*givenRoute),
	}
}

// sendPoolEntries sends announce or withdraw commands for entries and reports
// any engine refusal once per (peer, pool, action) batch.
func (s *watchdogServer) sendPoolEntries(peer, pool string, announce bool, entries []*PoolEntry) {
	action := watchdogActionAnnounce
	if !announce {
		action = watchdogActionWithdraw
	}
	var firstErr error
	failed := 0
	for _, entry := range entries {
		cmd := entry.AnnounceCmd
		if !announce {
			cmd = entry.WithdrawCmd
		}
		if err := s.send(peer, cmd); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			failed++
		}
	}
	if firstErr != nil {
		s.reportSendRefused(peer, pool, action, failed, firstErr)
	}
}

// sendRouteBatch sends pre-formatted commands for a peer and pool and reports
// any engine refusal once per batch.
func (s *watchdogServer) sendRouteBatch(peer, pool, action string, cmds []string) {
	var firstErr error
	failed := 0
	for _, cmd := range cmds {
		if err := s.send(peer, cmd); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			failed++
		}
	}
	if firstErr != nil {
		s.reportSendRefused(peer, pool, action, failed, firstErr)
	}
}

const (
	commandRequestWatchdogAnnounce = "request bgp watchdog announce"
	commandRequestWatchdogWithdraw = "request bgp watchdog withdraw"

	watchdogActionAnnounce = "announce"
	watchdogActionWithdraw = "withdraw"

	statusDone  = "done"
	statusError = "error"

	// medKeyword is the announce argument that overrides the MED. give refuses
	// it as a watchdog's name, and announce and withdraw take it as one only
	// after the keyword name.
	medKeyword = "med"
)

// ErrWatchdogNotFound is returned when a watchdog group doesn't exist for a peer.
var ErrWatchdogNotFound = errors.New("watchdog group not found")

// watchdogAllResult is the command response for a wildcard (all-peers) action.
type watchdogAllResult struct {
	Watchdog string `json:"watchdog"`
	Peers    int    `json:"peers"`
	Action   string `json:"action"`
}

// watchdogPeerResult is the command response for a single-peer action.
type watchdogPeerResult struct {
	Peer     string `json:"peer"`
	Watchdog string `json:"watchdog"`
	Count    int    `json:"count"`
}

// handleCommand dispatches watchdog commands. The data return is an arbitrary
// Go value the SDK marshals once into the response (see OnExecuteCommand);
// handlers must return a struct/map, never a pre-marshaled JSON string, or the
// value is double-encoded on the wire.
// Called from OnExecuteCommand with the command name, arguments, and peer selector.
func (s *watchdogServer) handleCommand(command string, args []string, peer string) (string, any, error) {
	if command == commandRequestWatchdogAnnounce {
		return s.handlePoolAction(args, peer, true)
	}
	if command == commandRequestWatchdogWithdraw {
		return s.handlePoolAction(args, peer, false)
	}
	if command == commandRequestWatchdogGive {
		return s.handleGive(args)
	}
	if command == commandRequestWatchdogForget {
		return s.handleForget(args)
	}
	return statusError, nil, fmt.Errorf("unknown watchdog command: %s", command)
}

// handlePoolAction handles announce (announce=true) or withdraw (announce=false)
// for a named watchdog pool. Flips state even if the peer is down so
// reconnect resend picks up the correct state.
//
// Announce syntax: request bgp watchdog announce [name] <name> [med <N>] [[peer] <peer>] [if-exists]
// Withdraw takes the same words without med (readPoolRequest).
// When peer is "*", the action applies to all peers that have the named pool.
// A group no selected peer carries and no process gave a route is refused
// (answerNoGroup). A group with nothing left to move is a success.
func (s *watchdogServer) handlePoolAction(args []string, peer string, announce bool) (string, any, error) {
	req, err := readPoolRequest(args, announce)
	if err != nil {
		return statusError, nil, err
	}
	name, medOverride := req.name, req.med
	// A peer the command names overrides the one it was sent for.
	if req.peer != "" {
		peer = req.peer
	}

	// The routes a process gave this watchdog move with the configured ones
	// (given.go). Their update text is the process's own, so a MED override
	// cannot be written into it: refused rather than announced without it.
	if medOverride != nil && s.givenHolds(name) {
		return statusError, nil, opererr.New("watchdog group "+name+" cannot be announced with a MED",
			"a process gave it routes, and Ze cannot change the MED of a route it did not write",
			commandRequestWatchdogAnnounce+" "+name)
	}
	// A given route the engine refused to send is the answer, after the
	// configured pools have moved: the command did not do all it said.
	given, givenErr := s.givenAction(name, peer, announce)

	// Wildcard: dispatch to all peers with this pool.
	if peer == allPeers {
		result, configured := s.handlePoolActionAll(name, announce, medOverride)
		if givenErr != nil {
			return statusError, nil, givenErr
		}
		if !configured && given == 0 {
			return s.answerNoGroup(&req, peer, announce, result)
		}
		return statusDone, result, nil
	}

	status, data, err := s.handlePoolActionSingle(name, peer, announce, medOverride)
	if givenErr != nil {
		return statusError, nil, givenErr
	}
	if errors.Is(err, ErrWatchdogNotFound) {
		result := watchdogPeerResult{Peer: peer, Watchdog: name, Count: given}
		if given == 0 {
			return s.answerNoGroup(&req, peer, announce, result)
		}
		return statusDone, result, nil
	}
	return status, data, err
}

// handlePoolActionAll dispatches a watchdog action to all peers that have the named pool.
// A peer whose action fails is logged and left out of the count, so the
// wildcard itself has no error to answer. configured is false when no peer
// has the pool.
func (s *watchdogServer) handlePoolActionAll(name string, announce bool, medOverride *uint32) (result watchdogAllResult, configured bool) {
	s.mu.RLock()
	peers := make([]string, 0, len(s.peerPools))
	for addr := range s.peerPools {
		peers = append(peers, addr)
	}
	s.mu.RUnlock()

	total := 0
	for _, addr := range peers {
		_, _, err := s.handlePoolActionSingle(name, addr, announce, medOverride)
		if err != nil {
			if !errors.Is(err, ErrWatchdogNotFound) {
				configured = true
				logger().Warn("watchdog wildcard peer error",
					"code", codeDoctorBGPWatchdogRefused,
					"peer", addr,
					"pool", name,
					"error", err)
			}
			continue
		}
		configured = true
		total++
	}

	action := "announced"
	if !announce {
		action = "withdrawn"
	}
	return watchdogAllResult{Watchdog: name, Peers: total, Action: action}, configured
}

// handlePoolActionSingle handles announce/withdraw for a single peer.
// When medOverride is non-nil, the announce path clones each entry's Route,
// sets the overridden MED, and calls FormatAnnounceCommand for a one-off
// command. The MED path bypasses the announced boolean dedup because the
// pool tracks announced/withdrawn state, not command content.
func (s *watchdogServer) handlePoolActionSingle(name, peer string, announce bool, medOverride *uint32) (string, any, error) {
	s.mu.RLock()
	pools := s.peerPools[peer]
	isUp := s.peerUp[peer]
	s.mu.RUnlock()

	if pools == nil {
		return statusError, nil, fmt.Errorf("%w: %s", ErrWatchdogNotFound, name)
	}

	pool := pools.getPool(name)
	if pool == nil {
		return statusError, nil, fmt.Errorf("%w: %s", ErrWatchdogNotFound, name)
	}

	if announce && medOverride != nil {
		// MED override path: bypass dedup, always dispatch.
		return s.handleMEDOverride(pool, peer, isUp, name, medOverride)
	}

	// Standard path: use pool announce/withdraw with dedup.
	// Pool existence already verified above. A nil/empty result means
	// all routes are already in the target state (dedup), not "not found."
	var entries []*PoolEntry
	if announce {
		entries = pools.AnnouncePool(name, peer)
	} else {
		entries = pools.withdrawPool(name, peer)
	}

	// Only send if peer is up
	if isUp {
		s.sendPoolEntries(peer, name, announce, entries)
		if m := watchdogMetricsPtr.Load(); m != nil {
			if announce {
				m.routeAnnouncements.Add(float64(len(entries)))
			} else {
				m.routeWithdrawals.Add(float64(len(entries)))
			}
		}
	}

	action := "announced"
	if !announce {
		action = "withdrawn"
	}
	logger().Debug("watchdog "+action, "peer", peer, "pool", name, "count", len(entries), "up", isUp)
	return statusDone, watchdogPeerResult{Peer: peer, Watchdog: name, Count: len(entries)}, nil
}

// handleMEDOverride dispatches announce commands with an overridden MED value.
// For each entry in the pool: clone Route, set MED, format a one-off command.
// Bypasses the announced boolean dedup -- always dispatches when peer is up.
// Sets announced[peer]=true so subsequent non-MED announces are deduped.
//
// When the peer session is NOT yet up, the MED is stashed in
// PoolEntry.pendingMED and announced[peer] is still flipped to true.
// handleStateUp consumes pendingMED on session establishment so the
// first UPDATE carries the override instead of the config default.
// This covers the healthcheck race where probe success fires before
// BGP finishes its OPEN handshake (regression surfaced by
// test/plugin/healthcheck-cycle.ci with debounce=true).
func (s *watchdogServer) handleMEDOverride(pool *routePool, peer string, isUp bool, name string, med *uint32) (string, any, error) {
	// Clone routes and build commands under lock (#17: Route read must be under lock).
	pool.mu.Lock()
	var cmds []string
	for _, e := range pool.routes {
		e.announced[peer] = true
		if isUp {
			delete(e.pendingMED, peer)
			clone := e.Route
			clone.MED = med
			cmds = append(cmds, bgp.FormatAnnounceCommand(&clone))
			continue
		}
		// Peer not yet up — defer the dispatch by stashing the override.
		e.pendingMED[peer] = med
	}
	count := len(pool.routes)
	pool.mu.Unlock()

	s.sendRouteBatch(peer, name, watchdogActionAnnounce, cmds)
	if len(cmds) > 0 {
		if m := watchdogMetricsPtr.Load(); m != nil {
			m.routeAnnouncements.Add(float64(len(cmds)))
		}
	}

	if med != nil {
		logger().Debug("watchdog announced (med override)", "peer", peer, "pool", name, "med", *med, "count", count, "up", isUp)
	}
	return statusDone, watchdogPeerResult{Peer: peer, Watchdog: name, Count: count}, nil
}

// handlePeerUp routes a peer-up event. An up carrying reason
// rpc.ReasonAttached is a reload attaching this plugin to a session already
// established, or this plugin started again during one: the peer's initial
// routing update was sent without this plugin, so it is not this plugin's to
// resend, and such an up carries no initial-replay receipt to report ready
// against. Every other up resends the announced routes.
func (s *watchdogServer) handlePeerUp(peerAddr, reason string, initialReplay uint64) {
	if reason == rpc.ReasonAttached {
		s.markPeerUp(peerAddr)
		s.clearSessionReadyFailure(peerAddr)
		return
	}
	s.handleStateUp(peerAddr, initialReplay)
}

// markPeerUp records the peer as up and returns its pools, nil when the
// configuration gives it none.
func (s *watchdogServer) markPeerUp(peerAddr string) *poolSet {
	s.mu.Lock()
	wasUp := s.peerUp[peerAddr]
	s.peerUp[peerAddr] = true
	pools := s.peerPools[peerAddr]
	s.mu.Unlock()

	if !wasUp {
		if m := watchdogMetricsPtr.Load(); m != nil {
			m.peersUp.Inc()
		}
	}
	return pools
}

// handleStateUp handles a peer coming up (session established).
// Sends all announced routes for the peer, and initializes state for
// initially-announced routes that haven't been seen before.
// Callers MUST pass the token captured from the peer-up event.
func (s *watchdogServer) handleStateUp(peerAddr string, initialReplay uint64) {
	pools := s.markPeerUp(peerAddr)
	if pools == nil {
		s.signalReady(peerAddr, initialReplay)
		return
	}

	// For each pool, initialize state for initially-announced routes
	// and send all routes that are in announced state.
	for _, poolName := range pools.poolNames() {
		pool := pools.getPool(poolName)
		if pool == nil {
			continue
		}

		// First pass: mark only initiallyAnnounced routes as announced for this peer.
		// Routes with initiallyAnnounced=false (withdraw=true in config) are left
		// untouched — they require an explicit "request bgp watchdog announce" command.
		pools.AnnounceInitial(poolName, peerAddr)

		// Second pass: send all announced routes. When an earlier
		// handleMEDOverride deferred its dispatch because the peer was
		// not yet up, the override MED sits in pendingMED[peerAddr];
		// consume it here so the replayed UPDATE carries the same MED
		// the healthcheck asked for.
		announced := pools.AnnouncedForPeer(poolName, peerAddr)
		cmds := make([]string, 0, len(announced))
		for _, entry := range announced {
			pool.mu.Lock()
			med, hasPending := entry.pendingMED[peerAddr]
			if hasPending {
				delete(entry.pendingMED, peerAddr)
			}
			pool.mu.Unlock()
			if hasPending {
				clone := entry.Route
				clone.MED = med
				cmds = append(cmds, bgp.FormatAnnounceCommand(&clone))
				continue
			}
			cmds = append(cmds, entry.AnnounceCmd)
		}
		s.sendRouteBatch(peerAddr, poolName, watchdogActionAnnounce, cmds)

		if len(announced) > 0 {
			if m := watchdogMetricsPtr.Load(); m != nil {
				m.routeAnnouncements.Add(float64(len(announced)))
			}
			logger().Debug("watchdog resent on reconnect", "peer", peerAddr, "pool", poolName, "count", len(announced))
		}
	}

	s.signalReady(peerAddr, initialReplay)
}

// signalReady reports completion of the initial routing contribution.
// Callers MUST pass their peer-up event's captured token.
// Every peer-up with a token reports, including peers with no announced routes.
func (s *watchdogServer) signalReady(peerAddr string, initialReplay uint64) {
	if initialReplay == 0 {
		return
	}
	if s.sessionReadyErr != nil {
		if err := s.sessionReadyErr(peerAddr, initialReplay); err != nil {
			s.recordSessionReadyFailure(peerAddr, initialReplay, err)
			return
		}
		s.clearSessionReadyFailure(peerAddr)
		return
	}
	if s.sessionReady != nil {
		s.sessionReady(peerAddr, initialReplay)
		s.clearSessionReadyFailure(peerAddr)
	}
}

// handleStateDown handles a peer going down.
func (s *watchdogServer) handleStateDown(peerAddr string) {
	s.mu.Lock()
	wasUp := s.peerUp[peerAddr]
	s.peerUp[peerAddr] = false
	delete(s.owedSessionReady, peerAddr)
	s.mu.Unlock()

	if wasUp {
		if m := watchdogMetricsPtr.Load(); m != nil {
			m.peersUp.Dec()
		}
	}
}
