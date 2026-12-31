// Design: docs/architecture/api/architecture.md — the reactor's startup barrier
// Overview: reactor.go — BGP reactor event loop and peer management

package reactor

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/component/plugin"
)

// DefaultAPITimeout is how long to wait for all "api ready" signals at startup.
const DefaultAPITimeout = 5 * time.Second

// peerUpBarrierTimeout bounds how long a peer's initial-sync End-of-RIB waits
// for the plugins that register it as a forward target (Peer.waitPeerUpBarrier).
//
// Two seconds because a barrier plugin that has not answered in that time is
// wedged, not slow. It once matched an API-sync wait of the same length; that
// wait is gone, because ze no longer holds its own End-of-RIB for a process
// that creates routes (owner ruling, 2026-09-18, peer_initial_sync.go).
// Reaching the bound never fails establishment -- it releases the marker and
// logs a WARN.
const peerUpBarrierTimeout = 2 * time.Second

// aPISyncState tracks API process synchronization state.
type aPISyncState struct {
	bootTimeout     atomic.Bool
	bootPluginNames []string // copied once at arming; immutable until the next start
	// processCount is the number of API processes that must send ready.
	// Accessed from multiple goroutines (startup adds, reactor reads).
	processCount atomic.Int32

	// readyCount tracks how many "api ready" signals received.
	readyCount atomic.Int32

	// apiReady is closed when all processes are ready (or timeout).
	apiReady chan struct{}

	// apiReadyOnce ensures apiReady is closed only once.
	apiReadyOnce sync.Once

	// apiTimeout is configurable for testing.
	apiTimeout time.Duration

	// startupComplete is closed when plugin startup (all phases) is done.
	startupComplete chan struct{}

	// startupCompleteOnce ensures startupComplete is closed only once.
	startupCompleteOnce sync.Once
}

// SetAPIProcessCount arms the startup barrier: it sets the number of API
// processes to wait for and creates the channels WaitForPluginStartupComplete
// and WaitForAPIReady wait on.
//
// It MUST be called before the plugin server that signals the barrier starts,
// because it writes plain fields that SignalPluginStartupComplete and
// signalAllReady read from the server's goroutines. It MUST be called before
// WaitForPluginStartupComplete and WaitForAPIReady. Not safe for concurrent use
// with any signal method. Only a standalone reactor calls it (startAPIServer);
// a borrow-mode reactor never waits on the barrier, so it never arms it.
func (r *Reactor) SetAPIProcessCount(count int) {
	r.bootTimeout.Store(false)
	r.bootPluginNames = nil
	if r.config != nil {
		for i := range r.config.Plugins {
			r.bootPluginNames = append(r.bootPluginNames, r.config.Plugins[i].Name)
		}
	}
	r.processCount.Store(int32(count))
	r.readyCount.Store(0)
	if r.apiTimeout == 0 {
		r.apiTimeout = DefaultAPITimeout
	}
	// Always create startupComplete so WaitForPluginStartupComplete blocks
	// until the server signals Phase 2 is done. This is critical for auto-load
	// configs (count==0) where plugins are discovered and started in Phase 2.
	r.startupComplete = make(chan struct{})
	r.startupCompleteOnce = sync.Once{}
	// Only create apiReady when there are explicit plugins to wait for.
	// For auto-load configs, AddAPIProcessCount creates it lazily.
	if count > 0 {
		r.apiReady = make(chan struct{})
		r.apiReadyOnce = sync.Once{}
	}
}

// AddAPIProcessCount adds to the number of API processes to wait for.
// Used for two-phase plugin startup: Phase 1 (explicit) + Phase 2 (auto-load).
// Safe to call while WaitForPluginStartupComplete is blocking on the reactor goroutine.
// Lazily creates apiReady if initial count was 0 (auto-load only configs).
func (r *Reactor) AddAPIProcessCount(count int) {
	total := r.processCount.Add(int32(count))
	// Create apiReady lazily when auto-loaded plugins arrive after SetAPIProcessCount(0).
	// startupComplete needs no lazy creation: a standalone reactor arms it in
	// SetAPIProcessCount, and a borrow-mode reactor never waits on it.
	if r.apiReady == nil && count > 0 {
		r.apiReady = make(chan struct{})
		r.apiReadyOnce = sync.Once{}
	}
	slog.Debug("added api process count", "added", count, "total", total)
	// A negative count takes back a process that will never signal (one the
	// plugin server left out of the start), possibly after every other one
	// already signaled. SignalAPIReady compares only on a signal, so the
	// comparison is owed here, or the peers wait for the API timeout.
	if count < 0 {
		if r.readyCount.Load() >= total {
			r.signalAllReady()
		}
	}
}

// WaitForAPIReady blocks until all API processes signal readiness or timeout.
// Called after spawning API processes but before starting peer connections.
//
// Thread-safe: can be called multiple times (subsequent calls return immediately).
func (r *Reactor) WaitForAPIReady() {
	// No processes = no wait
	if r.processCount.Load() == 0 {
		return
	}

	// Already ready - return immediately
	select {
	case <-r.apiReady:
		return
	default:
	}

	// Wait for all ready signals, timeout, or context cancellation.
	// Context check prevents infinite hang when using a virtual clock
	// that is not being advanced (e.g., plugin startup failed).
	// A nil ctx (reactor not started) yields a nil channel that blocks forever in select.
	var ctxDone <-chan struct{}
	if r.ctx != nil {
		ctxDone = r.ctx.Done()
	}

	select {
	case <-r.apiReady:
		return
	case <-r.clock.After(r.apiTimeout):
		r.bootTimeout.Store(true)
		slog.Warn("api timeout", "code", bgpserver.CodeDoctorBGPPluginsNotReady, "fix", bgpserver.PluginEventsUndeliveredFix, "ready", r.readyCount.Load(), "expected", r.processCount.Load())
		r.signalAllReady()
	case <-ctxDone:
		slog.Debug("api wait canceled", "ready", r.readyCount.Load(), "expected", r.processCount.Load())
		r.signalAllReady()
	}
}

// SignalAPIReady is called when "plugin session ready" is received.
// When all processes have signaled, unblocks WaitForAPIReady.
func (r *Reactor) SignalAPIReady() {
	count := r.readyCount.Add(1)
	expected := r.processCount.Load()
	slog.Debug("api ready signal", "count", count, "expected", expected)
	if count >= expected {
		r.signalAllReady()
	}
}

// signalAllReady closes the apiReady channel safely.
// Handles nil apiReady (when no explicit plugins were configured but auto-loaded plugins signal ready).
func (r *Reactor) signalAllReady() {
	r.apiReadyOnce.Do(func() {
		if r.apiReady != nil {
			close(r.apiReady)
		}
	})
}

// SignalPluginStartupComplete signals that all plugin phases are done.
// Called by Server after Phase 1 + Phase 2 complete, and again after an
// auto-load reload, where the sync.Once makes the second call a no-op.
//
// Safe to call from the server's goroutine once SetAPIProcessCount has run, or
// at any time when it never runs (borrow mode): with no channel armed the call
// closes nothing.
func (r *Reactor) SignalPluginStartupComplete() {
	r.startupCompleteOnce.Do(func() {
		if r.startupComplete != nil {
			close(r.startupComplete)
		}
	})
}

// WaitForPluginStartupComplete blocks until plugin startup is complete or timeout.
// This waits for both Phase 1 (explicit) and Phase 2 (auto-load) to finish.
// Uses 3x the API timeout since it covers multiple plugin phases.
func (r *Reactor) WaitForPluginStartupComplete() {
	if r.startupComplete == nil {
		return
	}

	// Use longer timeout for startup complete (covers Phase 1 + Phase 2)
	startupTimeout := 3 * r.apiTimeout
	if startupTimeout == 0 {
		startupTimeout = 3 * DefaultAPITimeout
	}

	var ctxDone <-chan struct{}
	if r.ctx != nil {
		ctxDone = r.ctx.Done()
	}

	select {
	case <-r.startupComplete:
		return
	case <-r.clock.After(startupTimeout):
		r.bootTimeout.Store(true)
		slog.Warn("plugin startup timeout", "code", bgpserver.CodeDoctorBGPPluginsNotReady, "fix", bgpserver.PluginEventsUndeliveredFix, "timeout", startupTimeout)
	case <-ctxDone:
		slog.Debug("plugin startup wait canceled")
	}
}

// SignalPeerAPIReady signals that a peer-specific API initialization is complete.
// Called when "peer <addr> plugin session ready" is received (e.g., after route replay).
// Routes the signal to the specified peer.
// The peerAddr string is parsed as "ip:port" or bare IP.
//
// A bare IP cannot be turned into a map key on its own: parsePeerAddrToKey has to
// assume DefaultBGPPort, and a peer configured on a non-standard port is stored
// under a different key. Emitters send a bare IP (bgp-rib's replay dispatches
// "request peer <addr> plugin session ready" with the peer's address only), so
// the direct map read misses for every non-179 peer. findPeerByAddr exists for
// exactly this and keeps the default-port fast path.
//
// The miss must be loud. Nothing downstream can see it: the caller
// (cmd/peer/session.go handlePeerSessionReady) still answers "peer ready
// acknowledged", and the report is credited to nothing, so the replay fence it
// would have lowered (Peer.initialUpdateOwed) is not lowered by it. See
// ai/rules/evidence.md ("or say something").
//
// sender names the process that reported. The peer's session-ready
// expectation set is a SET of route-pushing process names, so a report is
// credited to the one that sent it
// and to nothing else (Peer.SignalAPIReady).
func (r *Reactor) SignalPeerAPIReady(ctx context.Context, peerAddr string, sender plugin.Sender, initialReplay uint64) error {
	return r.SignalPeerAPIReadyInInstance(ctx, "", peerAddr, sender, initialReplay)
}

// SignalPeerAPIReadyInInstance routes a peer-specific API readiness signal to
// the peer in networkInstance.
func (r *Reactor) SignalPeerAPIReadyInInstance(ctx context.Context, networkInstance, peerAddr string, sender plugin.Sender, initialReplay uint64) error {
	inst := canonicalInstance(networkInstance)
	owner, session := sender.Destination()
	if owner != 0 {
		r.mu.RLock()
		defer r.mu.RUnlock()
		for _, peer := range r.peerMapLocked(inst) {
			if peer.sourceOwner != owner {
				continue
			}
			if parsePeerAddrToKey(peerAddr).Addr() != peer.settings.Address {
				return errAdjOutSession
			}
			if session == 0 {
				return errAdjOutSession
			}
			return peer.signalAPIReadyContext(ctx, sender, initialReplay)
		}
		return ErrPeerNotFound
	}
	peer, ok := r.lookupPeerInInstance(inst, peerAddr)
	if !ok {
		reportUncreditedReadiness(peerAddr, "Replay ready signal arrived for an unknown peer")
		slog.Warn("Replay ready signal arrived for an unknown peer", "code", codeDoctorBGPReadinessUncredited, "fix", exampleShowBGPPeerList,
			"network_instance", metricInstanceLabel(inst), "peer", peerAddr, "process", sender.String())
		return ErrPeerNotFound
	}

	slog.Debug("peer api ready signal", "network_instance", metricInstanceLabel(inst), "peer", peerAddr, "process", sender.String())
	return peer.signalAPIReadyContext(ctx, sender, initialReplay)
}

// SetPeerUpBarrier declares how many barrier-declaring plugins the peer-up
// event for peerAddr is being delivered to. See Peer.SetPeerUpBarrier.
//
// A miss is loud for the same reason SignalPeerAPIReady's is: silently skipping
// the barrier would publish an End-of-RIB that no longer means what the peer
// reads it to mean, and no downstream layer can tell.
func (r *Reactor) SetPeerUpBarrier(peerAddr string, expected int) {
	r.SetPeerUpBarrierInInstance("", peerAddr, expected)
}

// SetPeerUpBarrierInInstance declares the peer-up barrier count for peerAddr in
// networkInstance.
func (r *Reactor) SetPeerUpBarrierInInstance(networkInstance, peerAddr string, expected int) {
	inst := canonicalInstance(networkInstance)
	peer, ok := r.lookupPeerInInstance(inst, peerAddr)
	if !ok {
		reportUncreditedReadiness(peerAddr, "Peer-up barrier registration arrived for an unknown peer")
		slog.Warn("Peer-up barrier registration arrived for an unknown peer", "code", codeDoctorBGPReadinessUncredited, "fix", exampleShowBGPPeerList,
			"network_instance", metricInstanceLabel(inst), "peer", peerAddr, "expected", expected)
		return
	}
	peer.SetPeerUpBarrier(expected)
}

// SignalPeerUpBarrier records that one barrier plugin has taken delivery of the
// peer-up event for peerAddr. See Peer.SignalPeerUpBarrier.
func (r *Reactor) SignalPeerUpBarrier(peerAddr string) {
	r.SignalPeerUpBarrierInInstance("", peerAddr)
}

// SignalPeerUpBarrierInInstance records one barrier acknowledgement for
// peerAddr in networkInstance.
func (r *Reactor) SignalPeerUpBarrierInInstance(networkInstance, peerAddr string) {
	inst := canonicalInstance(networkInstance)
	peer, ok := r.lookupPeerInInstance(inst, peerAddr)
	if !ok {
		reportUncreditedReadiness(peerAddr, "Peer-up acknowledgement arrived for an unknown peer")
		slog.Warn("Peer-up acknowledgement arrived for an unknown peer", "code", codeDoctorBGPReadinessUncredited, "fix", exampleShowBGPPeerList,
			"network_instance", metricInstanceLabel(inst), "peer", peerAddr)
		return
	}
	peer.SignalPeerUpBarrier()
}

// lookupPeer resolves an "ip:port" or bare-IP peer address in the default
// instance to its Peer.
func (r *Reactor) lookupPeer(peerAddr string) (*Peer, bool) {
	return r.lookupPeerInInstance("", peerAddr)
}

// lookupPeerInInstance resolves an "ip:port" or bare-IP peer address strictly
// within instance.
func (r *Reactor) lookupPeerInInstance(instance, peerAddr string) (*Peer, bool) {
	inst := canonicalInstance(instance)
	key := parsePeerAddrToKey(peerAddr)

	r.mu.RLock()
	pm := r.peerMapLocked(inst)
	var peer *Peer
	var ok bool
	if pm != nil {
		peer, ok = pm[key]
	}
	if !ok {
		peer, ok = r.findPeerByAddrInInstance(inst, key.Addr())
	}
	r.mu.RUnlock()

	if !ok {
		return nil, false
	}
	if peer == nil {
		return nil, false
	}
	return peer, true
}
