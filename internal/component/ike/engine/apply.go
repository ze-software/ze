// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- config reconciliation
// RFC: standards/rfc/short/rfc7296.md -- COOKIE threshold (Section 2.6), NAT traversal (Section 2.23)
// RFC: standards/rfc/short/rfc3948.md -- UDP encapsulation of ESP on port 4500 (Section 2.1)
// Related: takeover.go -- the rules of an earlier ze, taken over between the bind and the peers
// Related: register.go -- runEngine, which owns the one ikeEngineState and feeds it both deliveries
// Related: reconcile.go -- reconcilePeers and stopPeerSession, the peer half of an apply
// Related: engine_end.go -- which ends leave the rules in force, asked by shutdown
// Related: final_entry_retry.go -- the timer that serves the refused final entries recorded here
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ikeListeners is one pair of UDP sockets the engine receives IKE on, with the host it
// was bound for. The engine holds one pair per local origin (peerPlan, dynamic_wan.go):
// the primary pair, and under `interface` one pair per distinct literal local-address.
//
// The host is recorded because a bound socket cannot be re-addressed in place. An
// operator who edits `vpn ipsec interface`, or an interface address that moves, asks for
// a different socket, and the only way to give one is to close this pair and open
// another. Comparing the host is how a rebind tells that move from every other change.
//
// A nil member beside a non-empty host is a bind that FAILED and was reported. The host
// still records what the pair was asked for, so a later rebind at the same address
// retries the failed half instead of reading the working half as the whole answer.
//
// nattShared marks a NAT-T member that is the engine's one wildcard port-4500 socket
// (ikeEngineState.sharedNATT), which every pair shares when live XFRM migration is
// available. closeSockets leaves that socket open: no interface event moves it.
type ikeListeners struct {
	host       string
	ike        *transport.UDPTransport
	natt       *transport.UDPTransport
	nattShared bool
}

// boundElsewhere reports whether a socket is open at an address the configuration no
// longer asks for. Nothing open means nothing to rebind: openPair then binds at the
// new host, which is what the daemon's first apply does.
func (l *ikeListeners) boundElsewhere(host string) bool {
	if l.ike == nil && l.natt == nil {
		return false
	}
	return l.host != host
}

// natTraversalMobile reports whether the NAT-T socket listens on the wildcard: MOBIKE
// changes the destination of an established IKE SA, packet-info records the concrete
// destination and SendFrom preserves the chosen reply source. Under the test port every
// socket follows its host, so two local daemons can share one port knob.
func natTraversalMobile() bool {
	_, mobile := dataplane.Get().(dataplane.TunnelMigrator)
	return mobile && ikeTestPortFn() == ""
}

// shareNATTFn is natTraversalMobile, the decision openPair reads. A unit test swaps it
// and restores it in t.Cleanup: it runs under the test port, where natTraversalMobile
// answers false, and the MOBIKE re-point it proves exists only on the shared socket.
var shareNATTFn = natTraversalMobile

// ikeEngineState is the running state one IKE engine owns across the configurations it
// is given: the two sockets, the peer sessions, the SA table, the operator's SPD
// entries and the remote-access address pool.
//
// Two goroutines write it: the SDK dispatch goroutine (applyConfig, from OnConfigure and
// OnConfigApply, and OnAllPluginsReady) and the address worker (followAddress,
// dynamic_wan.go, and retryRefusedFinalEntries, final_entry_retry.go). Each holds applyMu
// for its whole step, so the members need no lock of their own. The peers map is the
// exception, and it is guarded by peersMu because the shared dispatch goroutine reads it
// too.
//
// peers is the SAME map object as activePeersMap, which operator `clear` relies on:
// TerminateAllSAs deletes from that map and calls reEstablishFn, and the reconcile then
// sees the peer absent and starts a fresh session (TestTerminateAllSAsReinitiates).
type ikeEngineState struct {
	// issueRaiser reaches the daemon report bus in either plugin process mode.
	issueRaiser espFormIssueRaiser
	table       *SATable
	peers       map[string]*PeerSession
	metrics     *IPsecMetrics
	log         *slog.Logger

	// applyMu serializes every writer of this state: an apply, a live backend
	// switch, the deferred startup reconcile, the address worker's re-plan and its timed
	// retry of a refused final entry.
	applyMu sync.Mutex

	// loadedBackend records the dataplane backend name currently owned by
	// runEngine, or empty when no backend is loaded. Guarded by applyMu once
	// initialized.
	loadedBackend string

	// listeners is the primary pair: the interface's address under `interface`, else
	// the one pair every peer holds (peerPlan).
	listeners ikeListeners

	// literalPairs are the pairs of peers whose own local-address differs from the
	// interface's current address, keyed by that address. An interface address event
	// never touches them (AC-5).
	literalPairs map[string]*ikeListeners

	// sharedNATT is the one wildcard port-4500 socket every pair holds when live XFRM
	// migration is available (openPair). Nil otherwise, and before the first bind.
	sharedNATT *transport.UDPTransport

	// applied is the configuration as the operator wrote it, before the interface
	// address was filled in. The address worker re-plans from it (planPeers).
	applied *ipsec.IPsecConfig

	// ifAddr is the interface address the current plan was derived for, empty when the
	// interface has none or does not exist.
	ifAddr string

	// ifMissing records that the last read found the configured interface absent
	// (iface.ErrInterfaceNotFound), so readInterfaceAddr logs an absence once, when it
	// begins. Written under applyMu.
	ifMissing bool

	// plan is the current plan, the one the running sessions follow.
	plan *peerPlan

	// worker follows interface addresses and refreshes `respond` names. Nil in a unit
	// test that starts none; kickAddressWorker then does nothing.
	worker *addressWorker

	// installedSPD is the operator's SPD entries as currently installed. It is tracked
	// rather than re-derived from the live configuration because the removal half needs
	// the PREVIOUS selectors: the kernel identifies a policy by its selector alone, so
	// an entry whose prefix was edited can only be removed under the prefix it was
	// installed with (reconcileSPDPolicies, spd_policy.go). An entry the start could not
	// install is absent from it, so the next reload installs that entry afresh.
	installedSPD map[string]ipsec.SPDPolicy

	// spdForward is the dataplane's fragment-gathering answer installedSPD was derived
	// with (spdForwardAnswer). Every install, replacement, removal and doctor answer over
	// installedSPD pins this answer, and a reload that reads a different one moves the
	// installed entries to it first (moveSPDForwardAnswer), so a read that failed at the
	// start never leaves a port-scoped bypass without the forward entries a later answer
	// owes it.
	spdForward spdForwardAnswer

	// spdRefused is each operator SPD entry of the running configuration that the
	// dataplane refused at the start, by entry name, with the refusal; nil when there is
	// none (installSPDPoliciesAtStart). A refused reload never adds one, because it is
	// refused whole, and an accepted reload clears it. A retry that puts an entry in takes
	// it out, and one that is refused again keeps the latest refusal
	// (retryRefusedSPDPolicies). The ipsec-spd-install doctor check reads it under applyMu
	// (doctor_spd_install.go), and the address worker keeps its final entry timer armed
	// while it holds an entry (finalEntryRetryDue).
	spdRefused map[string]*opererr.Error

	// spdDiverged is each selector at which the dataplane disagrees with the running
	// configuration's operator entries because a reconcile step failed (spdDivergence,
	// spd_policy.go), keyed by selector; nil when there is none. recordSPDReconcile
	// folds each reconcile in, and the ipsec-spd-install doctor check reads it under
	// applyMu (doctor_spd_install.go).
	spdDiverged map[spdSelector]spdDivergence

	// policyInterfaceRefused is the WAN SPD policy-interface bind refusal the
	// start or dynamic WAN retry last hit (applyPolicyInterface, retryPolicyInterface),
	// beside its registered doctor code; nil when the binding succeeded or the
	// loaded dataplane needs no WAN interface. Read by ipsec-spd-install under applyMu.
	policyInterfaceRefused     *opererr.Error
	policyInterfaceRefusalCode string

	// takeoverRefused is why the rules that an earlier ze left are not taken over yet, and
	// nil when they are, or when there were none (holdOldTunnels, removeOldPassesAtStart). While
	// it is set no peer starts, and the timer goes on with the takeover. What may go in
	// meanwhile is the answer of the dataplane (dataplane.TunnelTakeover).
	// oldRules is the outcome of the last settlement, with what is left (settleOldRules).
	// holdsSince is when this ze took them over, and its holds went in. The ipsec-takeover
	// doctor check reads all three under applyMu (doctor_takeover.go).
	takeoverRefused *opererr.Error
	oldRules        dataplane.OldRules
	holdsSince      time.Time

	// txOpen says that a commit was applied here and that another plugin can still refuse it.
	// The interface that it leaves keeps its rules until then (endApply). releaseRefused is
	// why VPP did not release that interface, and the timer tries it again.
	txOpen         bool
	releaseRefused error

	// pluginsReady says that OnAllPluginsReady ran, so that the peers may start (startPeers), and
	// that this engine is in service (rulesAtEnd). deferStartupRelease stays true from a startup
	// apply until OnAllPluginsReady (or a reload) clears it so ReleaseOldInterfaces never tears
	// down an earlier engine's interface bindings before this engine is in service.
	pluginsReady        bool
	deferStartupRelease bool

	// end is what the daemon said about the end of this engine, and oldRulesFound says that this
	// engine found rules of an earlier one, or could not tell (noteOldRules). Together with
	// pluginsReady they decide whether the rules stay at the end (rulesAtEnd, engine_end.go).
	end           engineEnd
	oldRulesFound bool

	// entriesWait says that the final entry and the operator entries of the running configuration
	// can be out because the takeover waits (noteOldRules). That is no refusal: the old rules are
	// in force, and takeoverRefused says why. The pass that ends the wait puts them in.
	entriesWait bool

	// unmatchedRefused is why the catch-all is not in force: the start, or a retry since,
	// could not install it whole (unmatchedStartRefusal), or the timed retry holds it back
	// (unmatchedHeldRefusal); nil when the running catch-all is in force. A retry or a
	// reload whose catch-all goes in clears it, and a refused reload leaves it as it was.
	// It is also the refusal last logged (recordUnmatchedRefusal). The ipsec-spd-install
	// doctor check reads it under applyMu (doctor_spd_install.go), and the address worker
	// keeps its final entry timer armed while it is set (finalEntryRetryDue).
	unmatchedRefused *opererr.Error

	// unmatchedAction records the last catch-all action passed to assertUnmatched so
	// releaseSPD and empty-config teardown remove the exact disposition installed.
	unmatchedAction dataplane.SPAction

	// interfaceCatchAllRefused is each bound XFRM interface whose SPD catch-all the start, a
	// timed retry or an address event could not install, by interface name, with the refusal
	// last logged; nil or empty when there is none (recordInterfaceCatchAllRefusals). An
	// interface leaves it when an install pass puts its whole catch-all in
	// (placeXFRMInterfaceFinalEntries), or when an adopted configuration no longer binds it
	// (forgetUnboundXFRMInterfaces). The ipsec-spd-install doctor check reads it under
	// applyMu, and the address worker keeps its final entry timer armed while it holds an
	// interface (finalEntryRetryDue).
	interfaceCatchAllRefused map[string]*opererr.Error

	// interfaceReadFailed is the cause of the last failed read of each bound XFRM interface,
	// by interface name, so one cause makes one Warn line (readBoundXFRMInterface). A read
	// that answers clears it, and so does the end of an apply, refused or accepted, that
	// leaves the running configuration not binding the interface
	// (forgetUnboundReadFailures). Guarded by applyMu.
	interfaceReadFailed map[string]string

	// interfaceExemptionRefused is each bound XFRM interface with an if_id 0 exemption the
	// backend refused on the last full install pass, start, reload or address event alike,
	// by interface name, with the first refusal (placeXFRMInterfaceEntries). Each full pass
	// replaces it, since each one retries every exemption it does not hold. A timed retry
	// that installs no interface catch-all leaves it (retryInterfaceFinalEntries). The
	// ipsec-spd-install doctor check reads it under applyMu.
	interfaceExemptionRefused map[string]*opererr.Error

	// xfrmEntries is the SPD entries of the bound XFRM interfaces as currently
	// installed, keyed by selector (unmatched_xfrm_interface.go): each interface SPD's
	// own catch-all and the if_id 0 exemptions above the node catch-all. Nil until the
	// first install fills it. Tracked for the reason installedSPD is: an address the
	// interface lost is removed under the selector it was installed with.
	xfrmEntries map[spdSelector]*xfrmInterfaceEntry

	// holds is each entry that drops the traffic of a configured tunnel while that is down,
	// as currently installed (tunnel_hold.go). holdRefused is each one the dataplane
	// refused at the start, and that no later apply or retry has installed.
	holds       map[holdKey]*installedHold
	holdRefused map[holdKey]*opererr.Error

	// spdApplied records whether this engine reached the SPD writers of its first
	// apply, the catch-all first (applyConfig). Ze's SPD appears there and
	// is released as one unit on exit (releaseSPD), or stays as one (leaveSPD), so an engine that never applied a
	// configuration holds no SPD entry, and an early SDK startup failure removes no
	// policy it never managed.
	spdApplied bool

	// discardInForce is true once an apply or a retry installed a DISCARD catch-all, and
	// false after one installed a BYPASS. The commit check reads it on the SDK's verify path
	// (refuseImplicitDiscard, unmatched.go), so it is atomic.
	discardInForce atomic.Bool

	// startupCfg carries the daemon's first plan across to OnAllPluginsReady, which is
	// where its peers start. It is nil once those peers run, and it stays nil for every
	// reload. An address that moves before then re-plans it in place (adoptPlan).
	//
	// The sessions are what the running peers were started from (reconcilePeers); plan
	// above is the derivation they were started by, which the next re-plan replaces.
	startupCfg *peerPlan

	// reCtx is read by the operator `clear` path on another goroutine, so it is atomic
	// where the members above are not.
	reCtx atomic.Pointer[reEstablishCtx]

	// espFormTUN is the outcome of the last apply's attempt to open the TUN clone device
	// the dual-form receiver needs, nil when that apply made none (recordESPFormTUN). The
	// ipsec-esp-form-fast-path doctor check reads it from the doctor callback's goroutine,
	// so it is atomic.
	espFormTUN atomic.Pointer[espFormTUNRecord]

	// espFormFastPath is the outcome of the last apply's readiness probe of the ESP form
	// fast path, nil when that apply made none (recordESPFormFastPath). The same doctor
	// check reads it from the doctor callback's goroutine, so it is atomic.
	espFormFastPath atomic.Pointer[espFormFastPathRecord]

	// vppRecovery carries the latest catch-all recovery outcome from vppRecovered until
	// retryPolicyInterface consumes it under applyMu.
	vppRecovery atomic.Pointer[dataplane.VPPRecoveryCatchAllEvent]
}

// vppRecovered follows a VPP that came back. The backend replayed its entries, and the
// address worker reconciles engine state with the recovery outcome (retryPolicyInterface).
// It takes no lock. Safe for concurrent use.
func (s *ikeEngineState) vppRecovered(ev dataplane.VPPRecoveryCatchAllEvent) {
	if ev.Err != nil {
		s.discardInForce.Store(false)
	}
	s.vppRecovery.Store(&ev)
	s.kickAddressWorker()
}

// openPair binds whichever socket of l is absent and starts its receive loop. The IKE
// listener follows host. The NAT-T listener follows host too, unless it is mobile, when
// the pair takes the engine's one wildcard socket. Closing existing listeners is a
// separate ordered decision (rebindListeners).
//
// A failed bind is reported and leaves that member nil. The engine keeps running,
// because the other socket can still carry a tunnel.
func (s *ikeEngineState) openPair(l *ikeListeners, host string) {
	l.host = host

	if l.ike == nil {
		tr, err := transport.NewUDPTransport(ikeAddr(host), s.log)
		if err != nil {
			s.log.Warn("ike: failed to start UDP transport", "address", host, "error", err)
		} else {
			l.ike = tr
			go tr.Run()
			go dispatchInbound(tr, s.table, s.log)
		}
	}

	if l.natt != nil {
		return
	}
	if shareNATTFn() {
		if s.sharedNATT == nil {
			s.sharedNATT = openNATT("0.0.0.0", s.table, s.log)
		}
		l.natt = s.sharedNATT
		l.nattShared = l.natt != nil
		return
	}
	l.natt = openNATT(host, s.table, s.log)
	l.nattShared = false
}

// openNATT binds the port-4500 socket at host, enables UDP encapsulation on it and starts
// its receive loop, or reports the failure and answers nil.
func openNATT(host string, table *SATable, log *slog.Logger) *transport.UDPTransport {
	// RFC 3948 Section 2.1: the NAT-T listener on port 4500 carries UDP-encapsulated
	// IKE and ESP.
	natt, err := transport.NewNATTTransport(nattAddr(host), log)
	if err != nil {
		// Recorded, not only logged. Without the socket ze receives no
		// UDP-encapsulated ESP at all, which is a stronger failure than the UDP_ENCAP
		// one below, and the doctor check read an unset state as "no NAT-T listener
		// was ever asked for" and said nothing. A guard that goes quiet on the worse
		// failure fails open (ai/rules/evidence.md).
		setUDPEncapFailure(err)
		countUDPEncapFailure()
		log.Warn("ike: failed to start NAT-T transport", "address", host, "error", err)
		return nil
	}

	// RFC 7296 Section 2.23 MUST: "all devices MUST be able to receive and process
	// both UDP-encapsulated ESP and non-UDP-encapsulated ESP packets at any time."
	//
	// Ze holds port 4500. The kernel decapsulates ESP that arrives there only while
	// this option is set. Without it, every encapsulated ESP datagram reaches
	// dispatchNATTInbound, which reads an ESP SPI in place of the non-ESP marker and
	// drops it. The installed XFRM state then matches nothing.
	//
	// It runs BEFORE natt.Run, so no datagram is read on an unprepared socket.
	//
	// The failure is reported rather than swallowed. It separates a working tunnel
	// from one that carries no traffic. Doctor check ipsec-udp-encap reads the same
	// state, so an operator sees it first (ai/rules/repo-maintenance.md).
	if err := transport.EnableESPInUDP(natt.Conn()); err != nil {
		setUDPEncapFailure(err)
		log.Warn("ike: udp encapsulation not enabled on port 4500, encapsulated ESP will be dropped",
			"port", transport.NATTPort, "syscall", "setsockopt UDP_ENCAP", "error", err)
		countUDPEncapFailure()
	} else {
		setUDPEncapFailure(nil)
	}
	go natt.Run()
	go dispatchNATTInbound(natt, table, log)
	return natt
}

// closeSockets shuts both sockets and empties the pair, which ends the two receive
// loops openPair started. A shared NAT-T member is dropped from the pair and left open:
// ikeEngineState.closeAllListeners closes it at exit.
//
// The caller MUST have stopped every peer session that holds them first, or kept it to
// re-point once the new pair opens (repointSessions). A session that outlives this call
// on neither route keeps a closed file descriptor and every message it sends is refused.
func (l *ikeListeners) closeSockets(log *slog.Logger) {
	if l.ike != nil {
		if err := l.ike.Close(); err != nil {
			log.Warn("ike: transport close error", "error", err)
		}
		l.ike = nil
	}
	if l.natt != nil && !l.nattShared {
		if err := l.natt.Close(); err != nil {
			log.Warn("ike: NAT-T transport close error", "error", err)
		}
	}
	l.natt = nil
	l.nattShared = false
}

// reEstablishCtx is what operator `clear` needs to start the peers again: the
// configuration the engine is running and the socket pair each peer runs on. It is
// republished by every apply and every address move, so a `clear` after either
// re-initiates against the sockets now bound rather than the ones the daemon started
// with. sockets is a frozen snapshot (socketSnapshot), because `clear` runs on another
// goroutine than the one that moves the pairs.
type reEstablishCtx struct {
	cfg     *ipsec.IPsecConfig
	sockets peerSockets
}

// applyConfig is the ONE place a parsed configuration becomes running state, and both
// delivery paths reach it: OnConfigure carries the configuration the daemon starts with,
// and OnConfigApply carries every reload after that.
//
// On the reload phase it refuses a configuration whose peers depend on `interface` for
// their local address when that interface cannot supply one, and one with an operator
// SPD entry the dataplane refused to install (reconcileSPDPolicies). The start applies
// both and says so: see applyPhase and unbindablePeers for why the two deliveries
// answer the first differently, and installSPDPoliciesAtStart for the second. The
// reload also refuses an SPD catch-all that could not be installed, which the start
// installs as far as it can and reports (assertUnmatched), and so it does for an XFRM
// interface's final entry (recordInterfaceCatchAllAtStart). Both phases refuse an
// application override guard that could not be put in place, and a catch-all with no
// dataplane to hold it.
//
// The order of the steps below is load-bearing, and each one states why it sits where it
// does.
//
// It is the apply that no transaction can take back, as at the start, so it ends with
// endApply. A reload goes through applyReloadWithBackendSwitch.
func (s *ikeEngineState) applyConfig(cfg *ipsec.IPsecConfig, phase applyPhase) error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	if err := s.applyConfigLocked(cfg, phase); err != nil {
		return err
	}
	s.endApply()
	return nil
}

// awaitRulesSignFn is dataplane.AwaitRulesSign. A test replaces it to see when an engine waits.
var awaitRulesSignFn = dataplane.AwaitRulesSign

// loadBackend makes the named backend the active one for this engine, and gives it sign, which
// says to the host that an engine uses the rules. sign is what awaitRulesSignFn answered for
// name, before the first rule goes in. When another process had the sign, it goes on trying for
// it by itself. The close of the backend ends it.
//
// OSPFv3 loads a backend without this, because its entries are not those of IPsec.
func loadBackend(name string, sign *dataplane.RulesSign) error {
	if err := dataplane.Load(name); err != nil {
		sign.Close()
		return err
	}
	signer, ok := dataplane.Get().(dataplane.RulesSigner)
	if !ok {
		sign.Close()
		return nil
	}
	signer.SignRules(sign)
	return nil
}

// loadedBackendName returns the backend name currently owned by this engine
// state, or empty when no backend has been loaded yet.
func (s *ikeEngineState) loadedBackendName() string {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	return s.loadedBackend
}

// applyReloadWithBackendSwitch applies a reload configuration, switching the
// active IPsec dataplane backend cleanly whenever wantName differs from the
// backend currently loaded. On a backend switch it stops all peers, closes
// listeners, releases the old backend's SPD, closes the old backend, loads
// wantName, resets SPD state, and applies cfg. If loading wantName or applying
// cfg fails, it reloads the previous backend and re-applies the previous
// configuration so live tunnels and SPD state are not left stranded.
//
// The transaction is open after it: the caller MUST call endTransaction once it is
// committed, or rolled back by a second call of this function.
func (s *ikeEngineState) applyReloadWithBackendSwitch(cfg *ipsec.IPsecConfig, wantName string) error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	if s.loadedBackend != "" && s.loadedBackend == wantName {
		if err := s.applyConfigLocked(cfg, applyReload); err != nil {
			return err
		}
		// refuse-by-default: guards releaseOldInterfaces -- the apply was accepted here, so the transaction is open until endTransaction
		s.txOpen = true
		return nil
	}

	prevBackend := s.loadedBackend
	prevCfg := s.applied

	// The wait for the sign is over before the old rules go, because nothing stands in their
	// place until the new ones are in.
	sign := awaitRulesSignFn(wantName, dataplane.RulesSignWait)
	s.teardownForBackendSwitchLocked()
	if s.loadedBackend != "" {
		if err := dataplane.CloseBackend(); err != nil {
			s.log.Warn("ike: dataplane close error during backend switch",
				"code", codeDoctorIPsecSPDUndoIncomplete, "backend", prevBackend, "error", err)
		}
		s.loadedBackend = ""
	}

	if err := loadBackend(wantName, sign); err != nil {
		switchErr := fmt.Errorf("ike: switch dataplane backend to %q: %w", wantName, err)
		if restoreErr := s.restoreBackendLocked(prevBackend, prevCfg); restoreErr != nil {
			return errors.Join(switchErr, restoreErr)
		}
		return switchErr
	}
	s.loadedBackend = wantName

	// The running configuration was never on this backend, so a refusal undoes nothing of it
	// here.
	s.applied = nil
	if err := s.applyConfigLocked(cfg, applyReload); err != nil {
		s.applied = prevCfg
		s.teardownForBackendSwitchLocked()
		if closeErr := dataplane.CloseBackend(); closeErr != nil {
			s.log.Warn("ike: dataplane close error rolling back failed backend switch",
				"code", codeDoctorIPsecSPDUndoIncomplete, "backend", wantName, "error", closeErr)
		}
		s.loadedBackend = ""
		if restoreErr := s.restoreBackendLocked(prevBackend, prevCfg); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		return err
	}

	// refuse-by-default: guards releaseOldInterfaces -- the apply was accepted here, so the transaction is open until endTransaction
	s.txOpen = true
	s.log.Info("ike: switched dataplane backend", "from", prevBackend, "to", wantName)
	return nil
}

// teardownForBackendSwitchLocked stops every running peer, closes listeners,
// releases the SPD from the currently active backend, and clears per-backend
// SPD tracking so the incoming backend starts from a clean slate. Caller holds
// applyMu.
func (s *ikeEngineState) teardownForBackendSwitchLocked() {
	s.reCtx.Store(nil)
	s.startupCfg = nil
	s.stopAllPeers()
	s.closeAllListeners(s.log)
	s.releaseSPD(dataplane.Get(), s.log)
	// refuse-by-default: guards applyConfigLocked -- releaseSPD tore down the outgoing backend's SPD, so the incoming backend must take the first-apply SPD path.
	s.spdApplied = false
	s.installedSPD = map[string]ipsec.SPDPolicy{}
	s.spdForward = spdForwardAnswer{}
	s.spdRefused = nil
	s.spdDiverged = nil
	s.policyInterfaceRefused = nil
	s.policyInterfaceRefusalCode = ""
	s.takeoverRefused = nil
	s.oldRules = dataplane.OldRules{}
	s.releaseRefused = nil
	s.unmatchedRefused = nil
	s.unmatchedAction = 0
	s.interfaceCatchAllRefused = nil
	s.interfaceReadFailed = nil
	s.interfaceExemptionRefused = nil
	s.xfrmEntries = nil
	s.holds = nil
	s.holdRefused = nil
	s.discardInForce.Store(false)
	s.espFormTUN.Store(nil)
	s.espFormFastPath.Store(nil)
}

// restoreBackendLocked reloads prevBackend and re-applies prevCfg after a
// failed reload backend switch. It does not wait for the sign, because no rule is in force
// until it is done: the sign goes on trying meanwhile. Caller holds applyMu.
func (s *ikeEngineState) restoreBackendLocked(prevBackend string, prevCfg *ipsec.IPsecConfig) error {
	if prevBackend == "" {
		return nil
	}
	if err := loadBackend(prevBackend, awaitRulesSignFn(prevBackend, 0)); err != nil {
		s.log.Error("ike: rollback reload of previous dataplane backend failed",
			"code", codeDoctorIPsecSPDUndoIncomplete, "backend", prevBackend, "error", err)
		return fmt.Errorf("restore previous dataplane backend %q: %w", prevBackend, err)
	}
	s.loadedBackend = prevBackend
	if prevCfg != nil {
		err := s.applyConfigLocked(prevCfg, applyReload)
		if takeoverWaits(err) {
			// Nobody commits this configuration again, so it waits as at a start: the timer puts
			// the rules in, and starts the peers after them.
			err = s.applyConfigLocked(prevCfg, applyStartup)
		}
		if err != nil {
			s.log.Error("ike: rollback reapply on previous dataplane backend failed",
				"code", codeDoctorIPsecSPDUndoIncomplete, "backend", prevBackend, "error", err)
			return fmt.Errorf("reapply previous config on backend %q: %w", prevBackend, err)
		}
	}
	return nil
}

func (s *ikeEngineState) applyConfigLocked(cfg *ipsec.IPsecConfig, phase applyPhase) (refusal error) {
	// A refused apply may have read an interface only cfg binds (planXFRMInterfaceEntries).
	// Its failed read is forgotten with cfg, so the next commit that binds the interface
	// warns again.
	// Its holds are those of cfg, and go back to the running configuration. heldFor says that
	// it came that far. A takeover that waited before this apply waits on, because the
	// operator entries of the running configuration are not in yet.
	// An SPD that it bound to another interface leaves that one again (movedOn). The one of the
	// running configuration was bound all the time.
	// A refused rollback of a commit that deleted `vpn ipsec` undoes none of it: the rules of
	// before that commit are all still in force, and have to stay.
	// refuse-by-default: guards releaseOldInterfaces -- startup apply holds old interface bindings until OnAllPluginsReady or a reload
	s.deferStartupRelease = phase == applyStartup && !s.pluginsReady

	var movedOn, heldFor dataplane.Dataplane
	waiting := s.takeoverRefused
	holdsRefusedBefore := s.holdRefused
	defer func() {
		if refusal != nil {
			s.undoHolds(dataplane.Get(), holdsRefusedBefore)
			s.forgetUnboundReadFailures(s.applied)
			deleting := s.deletionOpen()
			if movedOn != nil && !deleting {
				s.restorePolicyInterface(movedOn)
			}
			switch {
			case heldFor == nil:
			case waiting != nil:
				s.takeoverRefused = waiting
			case deleting:
			default:
				s.restoreHolds(heldFor)
			}
			if movedOn != nil {
				s.releaseOldInterfaces(movedOn)
			}
		}
	}()

	// The interface lookup and the refusal it can raise run FIRST, before anything
	// about the running engine changes. A refused reload rolls the transaction back,
	// and a mutation made ahead of the refusal survives that rollback: the operator is
	// told the commit failed and the box keeps a cookie threshold and a set of SPD
	// entries from the configuration that was rejected. Both used to be applied above
	// this check.
	ifIP := ""
	var ifErr error
	if cfg.Interface != "" {
		ifIP, ifErr = resolveInterfaceAddrFn(cfg.Interface)
	}

	switch {
	case cfg.Interface == "":
		// No interface is configured, so no peer takes its local address from one.
	case ifErr != nil, ifIP == "":
		// The lookup failed (the interface is absent, or the read did not answer), or
		// the interface has no IPv4 address. Every peer that named no local-address of
		// its own is now unbindable.
		//
		// A RELOAD refuses that, because of what it would otherwise do. The peers keep
		// the empty LocalAddress the parser gave them, peerConfigChanged compares that
		// against the address the running sessions resolved successfully at startup,
		// and every one of them is stopped and restarted into a state that cannot
		// bind. A transient interface read would take down every working tunnel.
		//
		// STARTUP applies the configuration anyway and says so. There is no previous
		// configuration to fall back to and no running tunnel to protect, so a refusal
		// would start no peer, no IKE socket and no NAT-T socket at all, including for
		// the peers that carry their own local-address and are unaffected. An interface
		// that comes up after the daemon does is ordinary at boot: the peers that need
		// its address wait (planPeers) and the address worker starts them when it
		// appears (followAddress, dynamic_wan.go).
		switch unbindable := unbindablePeers(cfg, ifErr); {
		case unbindable != nil && phase == applyReload:
			return unbindable
		case unbindable != nil:
			s.log.Warn("ike: peers with local-address auto wait for the interface address", "error", unbindable, "code", codeDoctorIPsecInterfaceAddress)
		case ifErr != nil:
			s.log.Warn("ike: cannot read interface addresses", "interface", cfg.Interface, "error", ifErr)
		default:
			s.log.Warn("ike: no IPv4 address on interface", "interface", cfg.Interface)
		}
	default:
		// The interface has an address. planPeers below fills it into every peer that
		// names no local-address of its own.
	}

	// Bind or rebind the dataplane's WAN policy interface before any SPD entry is
	// written. On reload a bind failure (absent interface, wrong iface backend, or
	// an interface already holding another SPD) refuses the apply before mutating
	// running tunnels; at startup it logs at Error and records a doctor finding
	// without blocking ze start (dynamic_wan.go retries when the interface appears).
	dp, dpName := dataplane.GetNamed()
	// A configuration without `vpn ipsec` binds nothing. The interface that it leaves keeps its
	// rules until nothing can refuse the commit any more (endApply).
	//
	// On the Linux kernel a takeover can wait with no rule of this engine in (entriesWait). A
	// commit that deletes `vpn ipsec` goes through then, and so does its rollback: both change no
	// rule, and the takeover waits on with the configuration that is applied here.
	waitsOn := dp != nil && !dp.RequiresPolicyInterface() && phase == applyReload &&
		s.takeoverRefused != nil && s.entriesWait && (isEmptyIPsecConfig(cfg) || s.deletionOpen())
	rulesUntouched := waitsOn || (dp != nil && dp.RequiresPolicyInterface() && isEmptyIPsecConfig(cfg))
	var catchAllInForce bool
	var err error
	if !rulesUntouched {
		if s.applied != nil && s.applied.Interface != cfg.Interface && dp != nil && dp.RequiresPolicyInterface() {
			// Before the bind, which can be refused after VPP took the new interface.
			movedOn = dp
		}
		catchAllInForce, err = s.applyPolicyInterface(dp, dpName, cfg, phase)
		if err != nil {
			return err
		}
	}

	// The traffic of each tunnel that an earlier ze had is dropped from here on, until that
	// tunnel is back. It comes before every operator entry, because a new bypass could rank
	// before the old tunnel entry. Without it the takeover waits: the dataplane refuses the
	// operator entries below, and the timer tries again (retryRefusedFinalEntries). On the Linux
	// kernel the old tunnel entries stay in force until the holds below replace them.
	if !rulesUntouched {
		if err := s.holdOldTunnels(dp, cfg); err != nil {
			if phase == applyReload {
				return err
			}
			s.recordTakeoverRefusal(cfg.Interface, err)
		} else {
			s.takeoverRefused = nil
			heldFor = dp
		}
	}

	// RFC 4301 Section 4.4.1 gives the SPD three dispositions, and the operator writes
	// the two that no negotiation produces. They are reconciled BEFORE the peers: an
	// entry that discards traffic must be in force before the tunnels that traffic
	// could otherwise take are built. They also outrank a peer's entries by default, so
	// installing them second would leave a window in which the lower-ranked entry is
	// the only match (reconcileSPDPolicies, spd_policy.go).
	//
	// On the first apply the catch-all goes in first, ahead of the operator's entries and
	// the cookie threshold, and it is the first step that can refuse the
	// configuration after the interface check above. A catch-all that
	// could not be installed, DISCARD or BYPASS, leaves an inbound packet meeting no
	// SPD-I entry at all, so a reload fails and the configuration is not reported
	// applied (installUnmatched, unmatched.go). The start is never refused: it installs
	// every catch-all entry the dataplane accepts, logs the rest at Error, records them
	// for `ze doctor` and goes on, with no discard in force (assertUnmatched; owner
	// decision 2026-11-20, 5c). Only a missing dataplane still refuses the start, since
	// nothing can be installed. A refusal on the first apply therefore leaves the
	// operator's entries and the cookie threshold unchanged. On a reload the operator's
	// entries were reconciled before it (below), so a refusal leaves the cookie threshold
	// and the peers unchanged, and not those entries. The entries a
	// partial install did place carry the configured disposition: under DISCARD they
	// drop what they match, under BYPASS they pass it in the clear, which is what the
	// packet would meet with no entry at all, so neither opens anything the refused apply
	// did not already leave open. spdApplied is set first, so releaseSPD removes them on
	// exit. The catch-all is
	// re-asserted on every apply, because the backend upserts a template-free policy, so
	// a changed disposition replaces the entry in place.
	//
	// Ze's SPD comes into being here, on the first apply, and is released as one unit
	// on exit (releaseSPD). The catch-all is the FIRST entry in and the LAST out, so at
	// no instant does Ze hold an SPD entry without the final entry beneath it, and
	// outside [first apply, exit] Ze holds no SPD entry and no SA after an announced stop on
	// the Linux kernel and after a deleted `vpn ipsec` (unless a removal at
	// exit failed, when releaseSPD keeps the catch-all beneath what is left and says so):
	// it is not acting as
	// an IPsec implementation then, and no packet is looked up in an SPD-I of Ze's
	// (owner decision 2026-10-20, Q6 B; docs/guide/ipsec.md, "Traffic no entry
	// matches"). After every other exit the entries stay, so that the traffic of a tunnel is
	// dropped and not sent in the clear until the next engine has its own in (rulesAtEnd). Ze's own IKE traffic is exempt through its sockets, not through an SPD
	// entry: every IKE socket carries a per-socket BYPASS policy in and out from the
	// moment it opens (dataplane.BypassIKESocket), which the kernel
	// consults before any SPD entry, so a DISCARD catch-all drops no IKE exchange and no
	// node-wide port 500 or 4500 entry exempts a protected host's transit datagram (RFC
	// 4301 Section 5.2).
	//
	// Each XFRM interface a peer binds is an SPD of its own, at its if_id, and gets its
	// own final entry (RFC 4301 Section 4.4.1, Section 5.2). A route-based peer's traffic
	// is looked up at if_id 0 before it reaches its XFRM interface, so under a DISCARD
	// catch-all each bound interface also needs the exemption entries above it: the SPD
	// selection function (RFC 4301 Section 4.4.1, unmatched_xfrm_interface.go). On a
	// reload they go in BEFORE the catch-all is re-asserted, the interface catch-all
	// ahead of the exemptions, so a catch-all turning to DISCARD never drops a bound
	// tunnel's traffic, and the stale ones come out AFTER it, so a catch-all turning to
	// BYPASS never does either. On the first apply the catch-all still goes in first.
	//
	// An interface catch-all the backend refuses fails a reload, as the node-wide one
	// does: the interface's SPD would have no final entry (installXFRMInterfaceEntries).
	// The start places what it can and reports the rest, as it does for the node-wide one
	// (recordInterfaceCatchAllAtStart).
	// On a reload the refusal comes before the node catch-all is re-asserted, so the
	// running disposition stays. On the first apply the node catch-all and the prune
	// have run, so the SPD state matches discardInForce, and releaseSPD
	// removes them on exit.
	//
	// The application override guard (RFC 4301 Section 4.4.1) follows the catch-all on
	// the first apply, before any IKE socket opens, so no
	// application can exempt a socket from an SPD Ze has started to enforce. A guard
	// that cannot attach under deny fails the apply and installs nothing further. On a
	// reload it moves FIRST, ahead of every SPD change, so a refused guard leaves the
	// running SPD and its disposition as they were.
	//
	// On a reload the operator's entries are reconciled here too, after the guard and the
	// interface entries and BEFORE the catch-all is re-asserted, because a refused entry
	// refuses the reload (reconcileSPDPolicies, which puts back every entry it changed): the
	// running catch-all disposition and the running cookie threshold then stay as they
	// were. Their place against the catch-all decides nothing a packet meets, since every
	// operator entry outranks it. On the first apply they follow the catch-all, below.
	//
	// A deleted `vpn ipsec` leaves them in on a dataplane with a policy interface. The running
	// DISCARD is in force there until the end of the commit, and one of them can be the one that
	// lets the operator in (clearPolicyInterface).
	interfaceEntries := s.planXFRMInterfaceEntries(cfg)
	// One read of the fragment-gathering answer for this whole apply: the entries, the
	// start log and the record all derive from it (spdForwardAnswer).
	forward := readSPDForwardAnswer(dataplane.Get())
	if s.spdApplied && !rulesUntouched {
		if err := applyApplicationOverride(dataplane.Get(), cfg.ApplicationOverride); err != nil {
			return err
		}
		if err := s.installXFRMInterfaceEntries(dataplane.Get(), interfaceEntries); err != nil {
			return err
		}
		// RFC 4301 Section 7.4: the running entries follow the answer read now before any
		// of them is reconciled, so the reconcile below reads one answer for both sides.
		if err := s.moveSPDForwardAnswer(dataplane.Get(), forward); err != nil {
			return err
		}
		// RFC 4301 Section 4.4.1
		running := s.installedSPD
		outcome, err := reconcileSPDPolicies(forward.pin(dataplane.Get()), running, cfg.Policies, s.log)
		s.recordSPDReconcile(outcome)
		if err != nil {
			return err
		}
		s.installedSPD = cfg.Policies
		// After the operator entries, because a new bypass can name traffic that a new hold
		// would drop, and before any peer stops or starts.
		if err := s.installHoldsForReload(dataplane.Get(), cfg); err != nil {
			// The holds first: a new one can have the selector of a running entry, and the
			// ledger would refuse that entry while the hold is there.
			s.undoHolds(dataplane.Get(), holdsRefusedBefore)
			undone, undoErr := reconcileSPDPolicies(forward.pin(dataplane.Get()), cfg.Policies, running, s.log)
			s.recordSPDReconcile(undone)
			if undoErr != nil {
				return errors.Join(err, undoErr)
			}
			s.installedSPD = running
			return err
		}
		s.spdRefused = nil
	}
	firstApply := !s.spdApplied
	var discardInForce bool
	if rulesUntouched {
		// An empty `vpn ipsec {}` on a per-interface SPD backend (VPP) installs no
		// catch-all. The bound SPD and the running catch-all go at the end (endApply).
		s.pruneXFRMInterfaceEntries(dp, interfaceEntries)
		s.discardInForce.Store(false)
	} else {
		s.spdApplied = true
		if !catchAllInForce {
			catchAllInForce, err = s.assertUnmatched(dp, cfg.Unmatched, phase)
			if err != nil {
				return err
			}
		}
		// The refusal of an implicit discard on the next commit judges the SPD as it is: a
		// catch-all the start could not install whole is no discard in force.
		discardInForce = catchAllInForce && cfg.Unmatched == dataplane.SPActionDiscard
		if firstApply {
			if err := applyApplicationOverride(dataplane.Get(), cfg.ApplicationOverride); err != nil {
				s.discardInForce.Store(discardInForce)
				return err
			}
		}
		noFinalEntry := s.placeXFRMInterfaceEntries(dataplane.Get(), interfaceEntries)
		s.pruneXFRMInterfaceEntries(dataplane.Get(), interfaceEntries)
		s.discardInForce.Store(discardInForce)
		switch {
		case len(noFinalEntry) == 0:
			// Every bound interface's SPD holds its final entry.
		case phase == applyStartup:
			// The start is never refused (owner decision 2026-11-20, 5c): the pass placed
			// what it could, and each interface left without its final entry is logged and
			// reported by `ze doctor`.
			s.recordInterfaceCatchAllAtStart(noFinalEntry)
		default:
			return interfaceCatchAllRefused(noFinalEntry)
		}
		if phase == applyStartup {
			// The start is never verified, so refuseImplicitDiscard and verifyICMPOverlap
			// cannot run here. The implicit-discard line says the discard is in force, so
			// it is not written when the catch-all is not: the Error line of assertUnmatched
			// says what is.
			if catchAllInForce {
				warnImplicitDiscardAtStart(cfg, s.log)
			}
			warnICMPOverlapAtStart(cfg, s.log)
			warnSPDOrderAtStart(cfg, s.log)
			// RFC 4301 Section 7.4
			warnForwardBypassAtStart(forward.pin(dataplane.Get()), cfg, s.log)
		}
		// RFC 4301 Section 4.4.1. The start installs every entry the dataplane holds and
		// reports the rest (owner decision 2026-11-19, "Install, log, doctor"); a first apply
		// that arrived as a reload can still be refused, so it is all or nothing, as every
		// later reload above is.
		switch {
		case !firstApply:
			// Reconciled above, before the catch-all was re-asserted.
		case phase == applyStartup:
			var outcome spdReconcile
			s.installedSPD, s.spdRefused, outcome = installSPDPoliciesAtStart(forward.pin(dataplane.Get()), cfg.Policies, s.log)
			s.spdForward = forward
			s.recordSPDReconcile(outcome)
			if s.takeoverRefused == nil {
				s.removeOldPassesAtStart(dp, cfg.Interface)
			}
			s.installHoldsAtStart(dataplane.Get(), cfg)
		default:
			outcome, err := reconcileSPDPolicies(forward.pin(dataplane.Get()), nil, cfg.Policies, s.log)
			s.recordSPDReconcile(outcome)
			if err != nil {
				return err
			}
			s.installedSPD = cfg.Policies
			s.spdForward = forward
			if err := s.installHoldsForReload(dataplane.Get(), cfg); err != nil {
				return err
			}
		}
	}

	// Nothing below refuses the apply. The rules of an earlier ze end here, before any peer
	// starts, so that no old key meets a new session.
	if !rulesUntouched {
		s.settleOldRules(dp)
	}

	// RFC 7296 Section 2.6. Published before any peer is reconciled, so an initiation
	// that arrives during the reconcile is judged against the configuration being
	// applied rather than the one being replaced. It follows the catch-all so that a
	// refused catch-all leaves the running threshold unchanged.
	setCookieThreshold(cfg.CookieThreshold)

	// The plan for the address the interface has now: which peers run, the local
	// address each sends from, the socket pair each holds, and which wait. The
	// operator's configuration is kept as written, so the address worker can re-plan it
	// when the address moves (followAddress, dynamic_wan.go).
	plan := planPeers(cfg, ifIP)
	s.applied = cfg
	s.forgetUnboundXFRMInterfaces(cfg)
	s.ifAddr = ifIP
	// The interface check above already logged an absent interface.
	s.ifMissing = interfaceAbsent(ifErr)
	s.rebindListeners(plan)
	s.plan = plan
	publishWaiting(cfg, plan)

	s.table.virtualIP.reload(cfg.RemoteAccess, s.log)

	// Before the peers start, so the device's refusal is logged ahead of the first Child
	// SA it refuses. It refuses nothing itself: the refusal is per SA, at install.
	s.recordESPFormTUN(cfg)
	// Before the peers start too, so a fast path that will not load is logged ahead of
	// the first Child SA that would load it. It refuses nothing either.
	s.recordESPFormFastPath(cfg)

	// Peer reconciliation is the only part of an apply that puts packets on the wire,
	// and at STARTUP it is deferred to OnAllPluginsReady. Phase 1 loads a config-path
	// plugin such as this one before Phase 2 spawns an `external` plugin, so initiating
	// here means the first sa-up is emitted while no external process has subscribed
	// yet: the event is routed correctly and delivered to nobody
	// (plugin/server/subscribe.go getMatching returns an empty set). BGP already
	// answers this by starting its reactor at configure and its peers from
	// OnRoutingActivate (bgp/plugin/register.go).
	//
	// A reload has no such window, so it reconciles here as it always did.
	s.publishReEstablish(plan)
	if phase == applyStartup || waitsOn {
		s.startupCfg = plan
	} else {
		// The peers of the start can still wait for a takeover, which this apply just did.
		s.startupCfg = nil
		s.reconcile(plan)
	}
	// The peers that left are stopped, so nothing of theirs is left to drop.
	s.pruneHolds(dataplane.Get(), cfg)

	// The `respond` peers named by DNS: a new or renamed one matches nothing until the
	// worker answers, and the worker re-reads the interface too, which covers an
	// address event that arrived while this apply ran (R-2).
	respondNames.sync(cfg)
	s.kickAddressWorker()

	if s.metrics != nil {
		s.metrics.Update()
	}

	// RFC 7296 Section 2.16 discourages an EAP method that establishes no shared key,
	// and eap-md5 is one. The line goes out HERE, once for each configuration this
	// daemon adopts, rather than once for each handshake: it is a fact about what the
	// operator wrote, so it is worth as many lines as there are configurations and no
	// more.
	warnKeylessEAPModes(cfg, s.log)

	s.log.Info("ike engine configured", "peers", len(cfg.Peers))
	return nil
}

// preBindSetter answers dp when it takes the final entries with the bind and cfg has an
// interface to bind.
func preBindSetter(dp dataplane.Dataplane, cfg *ipsec.IPsecConfig) (dataplane.PreBindPolicyInterfaceSetter, bool) {
	preBinder, ok := dp.(dataplane.PreBindPolicyInterfaceSetter)
	if !ok {
		return nil, false
	}
	if cfg == nil {
		return nil, false
	}
	if cfg.Interface == "" {
		return nil, false
	}
	if isEmptyIPsecConfig(cfg) {
		return nil, false
	}
	return preBinder, true
}

// bindPolicyInterface binds the SPD of dp to the interface of cfg. A backend that takes the
// final entries with the bind (PreBindPolicyInterfaceSetter, VPP) gets those of action, and
// withFinals says so. finalsErr is its refusal of one of them: with bestEffort it bound
// without that entry, and else it changed nothing. The caller holds applyMu.
func bindPolicyInterface(dp dataplane.Dataplane, cfg *ipsec.IPsecConfig, action dataplane.SPAction, bestEffort bool) (withFinals bool, bindErr, finalsErr error) {
	preBinder, ok := preBindSetter(dp, cfg)
	if !ok {
		return false, dp.SetPolicyInterface(cfg.Interface), nil
	}
	finals, err := preBindFinalEntries(dp, action)
	if err != nil {
		return true, err, nil
	}
	bindErr, finalsErr = preBinder.BindPolicyInterface(cfg.Interface, finals, bestEffort)
	return true, bindErr, finalsErr
}

// applyPolicyInterface hands cfg.Interface to the active dataplane so a backend
// with a per-interface SPD binds its SPD to the configured WAN interface. A previous
// interface stays bound beside it (endApply). A node-wide backend ignores the call.
//
// inForce says that the final entries of cfg went in with the bind of the first apply, so
// nothing else has to install them. When the SPD was bound already, the bind carries the running disposition,
// so that a move never meets an SPD without a final entry, and reconcileSPDPolicies comes
// before a change from bypass to discard.
//
// On reload, each refusal returns an error and the interface stays as it was. At startup a
// refused interface is logged at Error and recorded for the ipsec-spd-install doctor check,
// so `ze start` never exits over an absent interface. A final entry refused at startup
// leaves the interface bound, so that tunnels come up (owner ruling 5c), and the caller's
// assertUnmatched tries it once more and records it. The caller holds applyMu.
func (s *ikeEngineState) applyPolicyInterface(dp dataplane.Dataplane, dpName string, cfg *ipsec.IPsecConfig, phase applyPhase) (inForce bool, err error) {
	if dp == nil {
		return false, nil
	}
	if dp.RequiresPolicyInterface() && cfg.Interface == "" && !isEmptyIPsecConfig(cfg) {
		err := verifyPolicyInterfaceNamed(dpName, cfg)
		if phase == applyReload {
			return false, err
		}
		s.recordPolicyInterfaceRefusal(cfg.Interface, err)
		return false, nil
	}
	action := cfg.Unmatched
	alreadyBound := s.spdApplied && s.policyInterfaceRefused == nil
	if alreadyBound && s.unmatchedAction != 0 {
		action = s.unmatchedAction
	}
	withFinals, bindErr, finalsErr := bindPolicyInterface(dp, cfg, action, phase == applyStartup)
	s.noteOldRules(false, errors.Join(bindErr, finalsErr))
	if phase == applyReload {
		if err := errors.Join(bindErr, finalsErr); err != nil {
			return false, err
		}
	}
	if bindErr != nil {
		s.recordPolicyInterfaceRefusal(cfg.Interface, bindErr)
		return false, nil
	}
	s.policyInterfaceRefused = nil
	s.policyInterfaceRefusalCode = ""
	if !withFinals {
		return false, nil
	}
	if finalsErr != nil {
		return false, nil //nolint:nilerr // The caller's assertUnmatched tries it once more, and records it.
	}
	if s.spdApplied {
		// The backend can be bound although a later refusal is recorded, and then the bind
		// takes no final entry with it. So only the first apply relies on the bind.
		return false, nil
	}
	s.unmatchedAction = action
	s.unmatchedRefused = nil
	return true, nil
}

// restorePolicyInterface names the interface of the running configuration to dp again, after a
// refused apply that bound another one. That interface is still bound, so this opens and
// closes nothing, and releaseOldInterfaces then knows which one to keep. A refusal is
// recorded, both interfaces stay bound, and the timer tries it again.
//
// A running configuration without `vpn ipsec` has no interface, so the SPD leaves the one of
// the refused commit. One that has the block and no interface is a start that was refused: old
// rules can be in force somewhere, so nothing is unbound, and the refusal is recorded again.
// The caller holds applyMu.
func (s *ikeEngineState) restorePolicyInterface(dp dataplane.Dataplane) {
	if isEmptyIPsecConfig(s.applied) {
		s.clearPolicyInterface(dp)
		return
	}
	if s.applied.Interface == "" {
		_, dpName := dataplane.GetNamed()
		s.recordPolicyInterfaceRefusal("", verifyPolicyInterfaceNamed(dpName, s.applied))
		return
	}
	action := s.applied.Unmatched
	if s.unmatchedAction != 0 {
		action = s.unmatchedAction
	}
	_, bindErr, finalsErr := bindPolicyInterface(dp, s.applied, action, true)
	err := errors.Join(bindErr, finalsErr)
	if err == nil {
		return
	}
	s.discardInForce.Store(false)
	s.recordPolicyInterfaceRefusal(s.applied.Interface, err)
	s.kickAddressWorker()
}

// endTransaction ends a commit that no plugin can refuse any more, or its rollback.
func (s *ikeEngineState) endTransaction() {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	// refuse-by-default: guards releaseOldInterfaces -- the two callers are the callbacks that say the transaction is over
	s.txOpen = false
	s.endApply()
	s.kickAddressWorker() // The timer stood still while a deletion was open.
}

// isDeletionOpen reports whether a commit deleting `vpn ipsec` is currently open.
func (s *ikeEngineState) isDeletionOpen() bool {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	return s.deletionOpen()
}

// deletionOpen reports whether a commit that deletes `vpn ipsec` was applied here and can still
// be rolled back. A dataplane with a policy interface then has every rule of before, apart from
// the tunnels. The caller holds applyMu.
func (s *ikeEngineState) deletionOpen() bool {
	if !s.txOpen {
		return false
	}
	return isEmptyIPsecConfig(s.applied)
}

// endApply does what nobody can take back without a moment in the clear: the SPD leaves each
// interface that the configuration in force does not name. It runs when nothing can refuse
// that configuration any more. The caller holds applyMu.
func (s *ikeEngineState) endApply() {
	if s.applied == nil {
		return
	}
	if s.deferStartupRelease {
		return
	}
	dp := dataplane.Get()
	if dp == nil {
		return
	}
	if !dp.RequiresPolicyInterface() {
		return
	}
	if isEmptyIPsecConfig(s.applied) {
		s.clearPolicyInterface(dp)
		return
	}
	s.releaseOldInterfaces(dp)
}

// clearPolicyInterface takes the SPD off its interface, and then every rule out of it, for a
// configuration without `vpn ipsec`. The operator entries go after the unbind too: one that went
// before could leave the operator behind a DISCARD. The caller holds applyMu.
func (s *ikeEngineState) clearPolicyInterface(dp dataplane.Dataplane) {
	if err := dp.SetPolicyInterface(""); err != nil {
		s.recordReleaseRefusal(err)
		return
	}
	s.policyInterfaceRefused = nil
	s.policyInterfaceRefusalCode = ""
	if err := s.holdOldTunnels(dp, s.applied); err != nil {
		s.recordReleaseRefusal(err)
		return
	}
	s.takeoverRefused = nil
	s.entriesWait = false
	s.settleOldRules(dp)
	// The entries leave under the answer they were installed with (spdForward).
	outcome, err := reconcileSPDPolicies(s.spdForward.pin(dp), s.installedSPD, s.applied.Policies, s.log)
	s.recordSPDReconcile(outcome)
	if err != nil {
		s.recordReleaseRefusal(err)
		return
	}
	s.installedSPD = s.applied.Policies
	s.spdRefused = nil
	s.teardownEmptyPolicyInterfaceCatchAll(dp)
	if preBinder, ok := dp.(dataplane.PreBindPolicyInterfaceSetter); ok {
		if err := preBinder.ReleaseOldInterfaces(); err != nil {
			s.recordReleaseRefusal(err)
			return
		}
	}
	s.recordReleaseRefusal(nil)
}

// releaseOldInterfaces takes the SPD off each interface but the one in force, unless the
// rules on that one are not complete yet or a commit can still be refused. Whoever ends that
// state calls it again. The caller holds applyMu.
func (s *ikeEngineState) releaseOldInterfaces(dp dataplane.Dataplane) {
	if s.deferStartupRelease {
		return
	}
	if s.txOpen {
		return
	}
	if s.policyInterfaceRefused != nil {
		return
	}
	if s.takeoverRefused != nil {
		return
	}
	binder, ok := preBindSetter(dp, s.applied)
	if !ok {
		return
	}
	s.recordReleaseRefusal(binder.ReleaseOldInterfaces())
}

// recordReleaseRefusal records why dp keeps the rules on an interface that the configuration
// left, and nil when it does not. It logs a new cause once, and wakes the timer. The caller
// holds applyMu.
func (s *ikeEngineState) recordReleaseRefusal(err error) {
	before := s.releaseRefused
	s.releaseRefused = err
	if err == nil {
		return
	}
	s.kickAddressWorker()
	if before != nil && before.Error() == err.Error() {
		return
	}
	s.log.Warn("ike: VPP still drops or passes packets by the IPsec rules of Ze on an interface that the configuration does not name any more",
		"error", err, "code", codeDoctorIPsecSPDUndoIncomplete,
		"fix", "none if VPP accepts the next try, which Ze makes every 10 seconds; look at the interfaces with: vppctl show ipsec spd bindings")
}

// policyInterfaceBound reports whether the SPD of dp is bound to ifaceName. A backend that
// cannot be asked is bound when no refusal of the bind is recorded. The caller holds applyMu.
func (s *ikeEngineState) policyInterfaceBound(dp dataplane.Dataplane, ifaceName string) bool {
	if preBinder, ok := preBindSetter(dp, s.applied); ok {
		return preBinder.PolicyInterfaceBound(ifaceName)
	}
	return s.policyInterfaceRefused == nil
}

// recordPolicyInterfaceRefusal records why the SPD is not bound to ifaceName, and logs it
// at Error when it differs from the refusal already recorded. The caller holds applyMu.
func (s *ikeEngineState) recordPolicyInterfaceRefusal(ifaceName string, cause error) {
	refusal, code := policyInterfaceRefusal(ifaceName, cause)
	changed := s.policyInterfaceRefused == nil || s.policyInterfaceRefused.Error() != refusal.Error()
	s.policyInterfaceRefused = refusal
	s.policyInterfaceRefusalCode = code
	if changed {
		s.logPolicyInterfaceRefusal(refusal, code)
	}
}

// retryPolicyInterface retries a WAN SPD bind (or refreshes WAN IKE bypass
// entries after an address change) from the dynamic WAN worker. Logs a refused bind or
// catch-all only when the refusal changes, so unrelated interface events stay quiet.
// It also finds a final entry that went missing since the last call, as after a restart of
// VPP, and a binding that VPP keeps for an interface that was made again.
//
// A takeover that waits goes on here in the order of the start: the bind, the holds, the
// operator entries, the settlement, the release of other interfaces, and then the peers. The
// caller holds applyMu.
func (s *ikeEngineState) retryPolicyInterface(dp dataplane.Dataplane, ifaceName string) {
	if dp == nil {
		return
	}
	if !dp.RequiresPolicyInterface() {
		return
	}
	if ifaceName == "" {
		return
	}
	recovered := s.vppRecovery.Swap(nil)
	keepHold := recovered == nil || recovered.Err != nil
	if keepHold && s.policyInterfaceBound(dp, ifaceName) && s.holdsDiscard() {
		// Only the addresses of the interface are followed. An SPD that is not bound is no
		// case for the hold: it has to be bound, and never without its final entry. When VPP
		// just restarted and bound with all final entries (recovered.Err == nil), fall
		// through to synchronize discardInForce and unmatchedRefused with VPP.
		if err := dp.SetPolicyInterface(ifaceName); err != nil {
			s.recordPolicyInterfaceRefusal(ifaceName, err)
			return
		}
		s.policyInterfaceRefused = nil
		s.policyInterfaceRefusalCode = ""
		s.releaseOldInterfaces(dp)
		return
	}
	_, bindErr, finalsErr := bindPolicyInterface(dp, s.applied, s.applied.Unmatched, true)
	s.noteOldRules(false, errors.Join(bindErr, finalsErr))
	if bindErr != nil {
		// VPP may have come back without the SPD, so no discard is known to be in force.
		s.discardInForce.Store(false)
		s.recordPolicyInterfaceRefusal(ifaceName, bindErr)
		return
	}
	waited := s.takeoverRefused != nil
	wasBound := s.policyInterfaceRefused == nil
	if !wasBound {
		s.log.Info("ike: IPsec WAN policy interface bound", "interface", ifaceName)
	}
	s.policyInterfaceRefused = nil
	s.policyInterfaceRefusalCode = ""
	if err := s.holdOldTunnels(dp, s.applied); err != nil {
		if takeoverWaits(err) {
			s.recordTakeoverRefusal(ifaceName, err)
			return
		}
		s.log.Warn("ike: Ze could not renew the entries that drop the traffic of a tunnel that is away",
			"error", err, "code", codeDoctorIPsecSPDInstallRefused, "fix", spdInstallFixRestart())
	}
	s.takeoverRefused = nil
	if waited || !wasBound || s.unmatchedRefused != nil || finalsErr != nil || recovered != nil {
		s.installAfterBind(dp, ifaceName)
	}
	s.settleOldRules(dp)
	s.releaseOldInterfaces(dp)
	if waited {
		s.publishReEstablish(s.plan)
		s.startPeers()
	}
}

// installAfterBind puts in what a refused bind kept out: the final entry, and then the
// operator entries that were refused. The caller holds applyMu.
func (s *ikeEngineState) installAfterBind(dp dataplane.Dataplane, ifaceName string) {
	// RFC 4301 Section 4.4.1: re-assert the final catch-all BEFORE retrying
	// deferred operator SPD entries so the final entry sits in force first. Each refusal is
	// recorded by assertUnmatched, so one cause has one text whoever meets it.
	wasRefused := s.unmatchedRefused != nil
	catchAllInForce, err := s.assertUnmatched(dp, s.applied.Unmatched, applyStartup)
	if err != nil {
		s.log.Error("ike: could not install the SPD catch-all after WAN interface bound",
			"interface", ifaceName, "error", err, "code", codeDoctorIPsecSPDCatchAllMissing)
		return
	}
	s.discardInForce.Store(catchAllInForce && s.applied.Unmatched == dataplane.SPActionDiscard)
	if catchAllInForce && wasRefused {
		s.log.Info("ike: the SPD catch-all is now installed, `vpn ipsec unmatched " + unmatchedActionName(s.applied.Unmatched) + "` is in force")
	}
	s.retryRefusedSPDPolicies(dp)
}

// retryRefusedSPDPolicies tries once more each operator entry of the running configuration
// recorded as refused, under the start's rules (installEachSPDPolicy). An entry that goes in
// leaves the record with one Info line that names it. One that is refused again stays, and is
// logged only when its cause changed. The timed pass calls it only while the node-wide final
// entry is in (retryRefusedFinalEntries), and retryPolicyInterface calls it after it tried
// that entry, whatever the answer, and not during a hold. The caller holds applyMu.
func (s *ikeEngineState) retryRefusedSPDPolicies(dp dataplane.Dataplane) {
	if s.applied == nil {
		return
	}
	waited := s.entriesWait
	// refuse-by-default: guards retryNodeWideFinalEntry -- this call tries every entry that waited, and records each one that is refused
	s.entriesWait = false
	pending := make(map[string]ipsec.SPDPolicy, len(s.spdRefused))
	for name := range s.applied.Policies {
		_, refused := s.spdRefused[name]
		held, in := s.installedSPD[name]
		// An entry that waited for the takeover is in no record (installEachSPDPolicy).
		missing := waited && (!in || !spdPolicySame(held, s.applied.Policies[name]))
		if refused || missing {
			pending[name] = s.applied.Policies[name]
		}
	}
	if len(pending) == 0 {
		return
	}
	held := spdInstallRecord{installed: s.installedSPD, refused: s.spdRefused, diverged: s.spdDiverged}
	installed, refused, outcome := installEachSPDPolicy(s.spdForward.pin(dp), pending, held, s.log)
	for _, name := range spdInstallOrder(installed) {
		s.log.Info("ike: operator SPD policy "+name+" is now installed, `vpn ipsec policy "+name+"` is in force",
			"policy", name, "action", spdActionName(installed[name].Action))
	}
	if s.installedSPD == nil {
		s.installedSPD = make(map[string]ipsec.SPDPolicy, len(installed))
	}
	maps.Copy(s.installedSPD, installed)
	s.spdRefused = refused
	s.recordSPDReconcile(outcome)
}

func (s *ikeEngineState) logPolicyInterfaceRefusal(refusal *opererr.Error, code string) {
	if code == codeDoctorIPsecSPDInterfaceConflict {
		s.log.LogAttrs(context.Background(), slog.LevelError, "ike: "+refusal.Problem(),
			refusal.LogAttrs(slog.String("code", codeDoctorIPsecSPDInterfaceConflict))...)
		return
	}
	s.log.LogAttrs(context.Background(), slog.LevelError, "ike: "+refusal.Problem(),
		refusal.LogAttrs(slog.String("code", codeDoctorIPsecSPDInterfaceUnresolvable))...)
}

func policyInterfaceRefusal(ifaceName string, err error) (*opererr.Error, string) {
	code := codeDoctorIPsecSPDInterfaceUnresolvable
	if errors.Is(err, dataplane.ErrPolicyInterfaceSPDConflict) {
		code = codeDoctorIPsecSPDInterfaceConflict
	}
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		return opErr, code
	}
	return opererr.Wrap(
		err,
		"cannot bind IPsec SPD to interface "+ifaceName,
		"without a bound WAN policy interface Ze cannot enforce its Child SA or operator SPD entries",
		"show interface",
	), code
}

// assertUnmatched installs the SPD catch-all `unmatched` names, on every apply and on every
// retry of a refused one, and answers whether the whole catch-all is in force. The caller
// holds applyMu.
//
// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry that matches
// anything that is otherwise unmatched, and discards it."
//
// A reload answers a refusal as its error, so the apply is refused (installUnmatched).
// The start answers none but a missing dataplane (installUnmatchedAtStart): it installs
// every entry the dataplane accepts, records the refusal for the ipsec-spd-install doctor
// check, logs it at Error when it is new or changed (recordUnmatchedRefusal) and lets the
// apply go on (owner decision 2026-11-20, 5c). A retry (retryRefusedFinalEntries,
// retryPolicyInterface) passes the start phase, so it keeps these rules.
// The access-security door trap "A refusal added for reload also ran at startup"
// is why the two deliveries take different functions here.
func (s *ikeEngineState) assertUnmatched(dp dataplane.Dataplane, action dataplane.SPAction, phase applyPhase) (bool, error) {
	if phase == applyReload {
		if err := installUnmatched(dp, action, s.log); err != nil {
			return false, err
		}
		s.unmatchedAction = action
		s.unmatchedRefused = nil
		// refuse-by-default: guards retryNodeWideFinalEntry -- a reload has every operator entry in by now, and the final entry with this call
		s.entriesWait = false
		return true, nil
	}
	err := installUnmatchedAtStart(dp, action, s.log)
	if err == nil {
		s.unmatchedAction = action
		s.unmatchedRefused = nil
		return true, nil
	}
	if errors.Is(err, errUnmatchedNoDataplane) {
		return false, err
	}
	s.unmatchedAction = action
	if takeoverWaits(err) {
		// No refusal, because the old final entry is in force (entriesWait).
		s.unmatchedRefused = nil
		return false, nil
	}
	s.recordUnmatchedRefusal(unmatchedStartRefusal(action, err))
	return false, nil
}

// recordUnmatchedRefusal records why the node-wide final entry is not in force and logs it
// at Error when it differs from the refusal already recorded. A retry meets the same
// refusal every finalEntryRetry, and one cause is worth one line. The caller holds applyMu.
func (s *ikeEngineState) recordUnmatchedRefusal(refusal *opererr.Error) {
	changed := s.unmatchedRefused == nil || s.unmatchedRefused.Error() != refusal.Error()
	s.unmatchedRefused = refusal
	if !changed {
		return
	}
	s.log.LogAttrs(context.Background(), slog.LevelError, "ike: "+refusal.Problem(),
		refusal.LogAttrs(slog.String("code", codeDoctorIPsecSPDCatchAllMissing))...)
}

func (s *ikeEngineState) catchAllActionForRemoval() dataplane.SPAction {
	if s.unmatchedAction == dataplane.SPActionDiscard {
		return dataplane.SPActionDiscard
	}
	return dataplane.SPActionBypass
}

func (s *ikeEngineState) teardownEmptyPolicyInterfaceCatchAll(dp dataplane.Dataplane) {
	if !s.spdApplied {
		return
	}
	if warnSPDLeft(dp, s.log) {
		return
	}
	removeUnmatchedWithAction(dp, s.catchAllActionForRemoval(), s.log, s.issueRaiser)
	// refuse-by-default: guards applyConfigLocked -- empty-config teardown removed the catch-all, so re-enabling vpn ipsec takes the first-apply SPD path.
	s.spdApplied = false
	s.unmatchedAction = 0
	s.unmatchedRefused = nil
	s.discardInForce.Store(false)
}

// recordESPFormTUN opens and closes the TUN clone device the dual-form receiver needs,
// and predicts whether the ze-espform interface it would create keeps the inbound policy
// check and a loose reverse-path filter (dataplane.ESPFormTUNAvailable), on every apply
// that configures a peer, and records the outcome for the doctor
// (ikeEngineState.espFormTUN). Every IPsec peer can need the device: any IKE SA may float
// to UDP port 4500 (RFC 7296 Section 2.23), and a Child SA on that port is installed
// with UDP encapsulation and must receive bare ESP too (newChildSA, create_child.go),
// which the receiver re-presents through ze-espform. An apply that configures no peer,
// or whose dataplane has no dual-form receiver (VPP, a failed load), makes no attempt
// and clears the record, so the doctor reports nothing about a device nothing needs.
//
// The attempt runs here, in the engine's process, and never in the doctor check, because
// it may create the node /dev/net/tun (espFormTUNAvailable), and a doctor check only reads.
//
// A failure is logged once per apply, at Warn, with its cause and fix. It does not
// refuse the configuration: a peer that stays on UDP port 500 with no NAT still
// installs a Child SA with no UDP encapsulation, which needs no device, and the refusal
// of one that floats is made per SA, at install. The caller holds applyMu.
func (s *ikeEngineState) recordESPFormTUN(cfg *ipsec.IPsecConfig) {
	if len(cfg.Peers) == 0 {
		s.espFormTUN.Store(nil)
		return
	}
	if _, ok := dataplane.Get().(dataplane.ESPFormFastPathReporter); !ok {
		s.espFormTUN.Store(nil)
		return
	}
	record := newESPFormTUNRecord(espFormTUNAvailable())
	s.espFormTUN.Store(record)
	if record.status != espFormTUNRefused {
		return
	}
	const refusedText = "ike: Ze cannot create a usable ze-espform interface, so every Child SA on UDP port 4500 will be refused at install"
	if refusal, ok := errors.AsType[*opererr.Error](record.err); ok {
		s.log.LogAttrs(context.Background(), slog.LevelWarn, refusedText,
			refusal.LogAttrs(
				slog.String("problem", refusal.Problem()),
				slog.String("code", dataplane.CodeDoctorIPsecESPFormTUN))...)
		return
	}
	s.log.Warn(refusedText, "error", record.err, "fix", "ze show doctor",
		"code", dataplane.CodeDoctorIPsecESPFormTUN)
}

// recordESPFormFastPath asks whether the ESP form fast path's program would load
// (espFormFastPathReady), on every apply that configures a peer, start and reload alike,
// and records the outcome for the doctor (ikeEngineState.espFormFastPath). The fast path
// loads only at the first Child SA on UDP port 4500 (espFormFastPath.start), and every
// IPsec peer can float there (RFC 7296 Section 2.23), so without this record a fast path
// that has not been tried and one that loads read the same. An apply that configures no
// peer, or whose dataplane has no dual-form receiver (VPP, a failed load), probes
// nothing and clears the record, so the doctor reports nothing about a fast path no
// configuration needs.
//
// The probe loads the program and closes it, and attaches nothing a packet meets
// (dataplane.ESPFormFastPathReady). It runs here, in the engine's process, the one whose
// capabilities the fast path's start will have, and never in the doctor check, which
// only reads.
//
// A fast path that will not load, or one Ze cannot tell about, is logged once per
// apply, at Warn, with its cause, its fix and the fast path's doctor code. Neither
// refuses the configuration: the complete path still serves the bare ESP, at a bounded
// rate. The caller holds applyMu.
func (s *ikeEngineState) recordESPFormFastPath(cfg *ipsec.IPsecConfig) {
	if len(cfg.Peers) == 0 {
		s.espFormFastPath.Store(nil)
		return
	}
	if _, ok := dataplane.Get().(dataplane.ESPFormFastPathReporter); !ok {
		s.espFormFastPath.Store(nil)
		return
	}
	record := newESPFormFastPathRecord(espFormFastPathReady())
	s.espFormFastPath.Store(record)
	switch record.readiness {
	case espFormFastPathLoads, espFormFastPathNotSupported:
		return
	case espFormFastPathWillNotLoad:
		s.log.Warn("ike: the IPsec ESP form fast path will not load, so bare ESP for a Child SA on UDP port 4500 "+
			"will be re-presented through ze-espform, rate-bounded",
			"cause", record.err, "fix", dataplane.ESPFormFastPathFix(record.fault),
			"code", dataplane.CodeDoctorIPsecESPFormFastPath)
		return
	case espFormFastPathUndetermined, espFormFastPathReadinessUnspecified:
	}
	s.log.Warn("ike: Ze cannot tell whether the IPsec ESP form fast path will load: loading it to check failed "+
		"for a cause that is neither a missing capability nor a kernel without TCX",
		"error", record.err, "fix", "ze show doctor",
		"code", dataplane.CodeDoctorIPsecESPFormFastPath)
}

// reconcile starts, stops and restarts peer sessions so the running set matches plan,
// each new session on the socket pair of its origin.
func (s *ikeEngineState) reconcile(plan *peerPlan) {
	reconcilePeersWith(plan.cfg, s.peers, s.table, s.socketsFor(plan), getEventBus(), s.log)
}

// kickAddressWorker asks the worker, when one runs, to re-read the interface and the
// `respond` names.
func (s *ikeEngineState) kickAddressWorker() {
	if s.worker != nil {
		s.worker.kick()
	}
}

// pairOf answers the pair host is bound in, or nil.
func (s *ikeEngineState) pairOf(host string) *ikeListeners {
	if host == s.listeners.host {
		return &s.listeners
	}
	return s.literalPairs[host]
}

// socketsFor answers each peer's sockets from the pairs as they are bound now. The
// caller holds applyMu for as long as it uses the answer.
func (s *ikeEngineState) socketsFor(plan *peerPlan) peerSockets {
	return func(name string) sessionSockets {
		placed := sessionSockets{host: plan.hostOf[name], fromInterface: plan.fromInterface[name]}
		if pair := s.pairOf(placed.host); pair != nil {
			placed.ike, placed.natt = pair.ike, pair.natt
		}
		return placed
	}
}

// socketSnapshot is socketsFor frozen now, for a reader on another goroutine (operator
// `clear`), which must not read the pairs while the address worker moves them.
func (s *ikeEngineState) socketSnapshot(plan *peerPlan) peerSockets {
	type socketPair struct{ ike, natt *transport.UDPTransport }
	frozen := make(map[string]socketPair, len(plan.hostOf))
	for _, host := range plan.hostOf {
		if pair := s.pairOf(host); pair != nil {
			frozen[host] = socketPair{pair.ike, pair.natt}
		}
	}
	hostOf := maps.Clone(plan.hostOf)
	fromInterface := maps.Clone(plan.fromInterface)
	return func(name string) sessionSockets {
		host := hostOf[name]
		pair := frozen[host]
		return sessionSockets{ike: pair.ike, natt: pair.natt, host: host, fromInterface: fromInterface[name]}
	}
}

// rebindListeners moves the socket pairs to what plan asks for: the primary pair to its
// host, one pair for each literal host, and no pair nobody holds.
//
// The ORDER is the whole of this function, and it is why the rebind is not a
// create-if-nil line. A session that survives its pair's rebind still holding the old
// pair holds a closed file descriptor, and every message it sends is refused. The
// sessions that hold a moving pair therefore stop, then its sockets close, then the new
// pair opens, and the reconcile that follows starts those peers against it.
//
// One kind of session on the moving primary pair is kept instead (mobileSessionsOn): its
// local address is the interface's, its SA negotiated MOBIKE, and it sends from the
// shared wildcard port-4500 socket, which the move does not close. It is re-pointed to
// the new pair once that pair is open (repointSessions), the reconcile leaves it running
// (followedInterfaceAddress), and MOBIKE moves its IKE and Child SAs to the new address
// (serviceMobike), as a route-chosen MOBIKE session already moves
// (restartVanishedRouteSources). Restarting it would replace the SA with a fresh
// IKE_SA_INIT from the new address before MOBIKE could send UPDATE_SA_ADDRESSES.
//
// Only the sessions that held the moved pair stop (stopSessionsOn). A peer on another
// pair, a literal local-address the interface event did not move, keeps its session and
// its socket (AC-5). A session that started while its pair had no IKE socket (the bind
// failed: the address was not on the host yet) is stopped when the socket is finally
// bound, so the reconcile restarts it on a socket that can send.
//
// Every pair that leaves closes before any pair opens. One address and port is bound
// once, and an address moves between the two kinds: the interface takes an address a
// peer names as its literal local-address, and that peer then shares the primary pair
// (planPeers). Opened first, the primary pair would bind an address the departing
// literal pair still holds, fail, and leave every peer on it without a socket.
func (s *ikeEngineState) rebindListeners(plan *peerPlan) {
	var mobile map[string]*PeerSession
	if s.listeners.boundElsewhere(plan.primaryHost) {
		s.log.Info("ike: listen address changed, rebinding",
			"from", s.listeners.host, "to", plan.primaryHost, "peers", len(s.peers))
		// RFC 4555 Section 3.5
		mobile = s.mobileSessionsOn(s.listeners.host, plan)
		s.stopSessionsExcept(s.listeners.host, mobile)
		s.listeners.closeSockets(s.log)
	}
	for host, pair := range s.literalPairs {
		if plan.literalHosts[host] {
			continue
		}
		s.stopSessionsOn(host)
		pair.closeSockets(s.log)
		delete(s.literalPairs, host)
	}

	if plan.primaryWanted() {
		s.openPairFor(&s.listeners, plan.primaryHost)
		if s.listeners.ike == nil {
			s.logUnboundPeers(plan, plan.primaryHost)
		}
	} else if plan.primaryHost == "" {
		s.listeners.host = ""
	}
	for host := range plan.literalHosts {
		if s.literalPairs == nil {
			s.literalPairs = map[string]*ikeListeners{}
		}
		pair, ok := s.literalPairs[host]
		if !ok {
			pair = &ikeListeners{}
			s.literalPairs[host] = pair
		}
		s.openPairFor(pair, host)
		if pair.ike == nil {
			s.logUnboundPeers(plan, host)
		}
	}
	// Last, once every pair is open, so the kept sessions take the primary pair as it
	// is finally bound. RFC 4555 Section 3.5
	s.repointSessions(mobile, &s.listeners)
}

// openPairFor opens the absent sockets of pair at host, and stops the sessions that were
// started while its IKE socket was absent, so they restart on the socket now bound.
func (s *ikeEngineState) openPairFor(pair *ikeListeners, host string) {
	hadIKE := pair.ike != nil
	s.openPair(pair, host)
	if !hadIKE && pair.ike != nil {
		s.stopSessionsOn(host)
	}
}

// logUnboundPeers logs each peer waiting on host when its IKE socket could not bind.
func (s *ikeEngineState) logUnboundPeers(plan *peerPlan, host string) {
	var peers []string
	for name, h := range plan.hostOf {
		if h == host {
			peers = append(peers, name)
		}
	}
	slices.Sort(peers)
	for _, name := range peers {
		s.log.Warn("ike: peer local-address is not bound yet", "peer", name, "address", host,
			"code", codeDoctorIPsecInterfaceAddress,
			"fix", "add the address to an interface of the default network instance, or set vpn ipsec site-to-site peer "+name+" local-address auto")
	}
}

// stopSessionsOn stops every session that holds the pair bound for host, removing each
// Child SA before it returns (stopPeerSession).
func (s *ikeEngineState) stopSessionsOn(host string) {
	s.stopSessionsExcept(host, nil)
}

// stopSessionsExcept is stopSessionsOn leaving running the sessions kept names, which
// the caller re-points (repointSessions).
func (s *ikeEngineState) stopSessionsExcept(host string, kept map[string]*PeerSession) {
	peersMu.RLock()
	stopping := make(map[string]*PeerSession, len(s.peers))
	for name, ps := range s.peers {
		if ps.currentSockets().host != host {
			continue
		}
		if kept[name] == ps {
			continue
		}
		stopping[name] = ps
	}
	peersMu.RUnlock()

	dp := dataplane.Get()
	bus := getEventBus()
	for name, ps := range stopping {
		stopPeerSession(name, ps, s.peers, s.table, dp, bus, s.log)
	}
}

// mobileSessionsOn answers the sessions on the primary pair bound for host that a move
// of that pair keeps, by peer name: those MOBIKE moves itself. Each one meets every
// condition below, and a session that misses one is stopped and restarted as before.
//   - plan reopens the primary pair at the new address, so there is a pair to re-point
//     to; an interface that lost its address leaves its peers waiting.
//   - the session's local address is the interface's on both sides of the move
//     (sessionSockets.fromInterface, plan.fromInterface). A local address the operator
//     wrote is an edit, which restarts.
//   - it sends from the shared wildcard port-4500 socket (ikeEngineState.sharedNATT),
//     which the move leaves open. Its SA floated there when MOBIKE was negotiated
//     (acceptMobikeOffer, RFC 4555 Section 3.3), and the float is sticky, so the IKE
//     socket the move closes carries none of its traffic.
//   - its SA negotiated MOBIKE (SA.mobikeUp), so it can send UPDATE_SA_ADDRESSES.
//   - no parallel responder handshake is pending (getPendingSA): that SA was bound to the
//     IKE socket the move closes, and it has not negotiated anything that moves it.
//
// The caller holds applyMu, which repointSessions, the one writer that replaces the pair
// of a published session, holds too, so no session moves between this answer and the
// re-point.
//
// RFC 4555 Section 3.5: "Typically, triggers include information received from lower
// layers, such as changes in IP addresses or link-down indications."
func (s *ikeEngineState) mobileSessionsOn(host string, plan *peerPlan) map[string]*PeerSession {
	if !plan.primaryWanted() || s.sharedNATT == nil {
		return nil
	}
	peersMu.RLock()
	defer peersMu.RUnlock()
	var kept map[string]*PeerSession
	for name, ps := range s.peers {
		placed := ps.currentSockets()
		if placed.host != host || !placed.fromInterface || !plan.fromInterface[name] {
			continue
		}
		if placed.natt != s.sharedNATT {
			continue
		}
		sa := ps.getSA()
		if sa == nil || atomic.LoadInt32(&sa.mobikeUp) != 1 {
			continue
		}
		if ps.getPendingSA() != nil {
			continue
		}
		if kept == nil {
			kept = map[string]*PeerSession{}
		}
		kept[name] = ps
	}
	return kept
}

// repointSessions moves each kept session to pair, which rebindListeners has just
// opened at the interface's new address. The session's SA keeps running: MOBIKE reads
// the new address from the session on its next tick (mobikeSource) and moves the IKE and
// Child SAs with UPDATE_SA_ADDRESSES.
//
// A pair that did not take the shared NAT-T socket cannot carry the SA, which sends
// from that socket alone; the session is then stopped, and the reconcile that follows
// starts it on the new pair, as for every other session. The caller holds applyMu.
//
// RFC 4555 Section 3.5: "In MOBIKE, the initiator decides what addresses are used in the
// IPsec SAs."
func (s *ikeEngineState) repointSessions(kept map[string]*PeerSession, pair *ikeListeners) {
	dp := dataplane.Get()
	bus := getEventBus()
	for name, ps := range kept {
		placed := ps.currentSockets()
		if pair.natt == nil || pair.natt != placed.natt {
			reportMobikeSocketNotShared(s.log, mobikeSocketNotSharedFailure(name, pair.host), s.issueRaiser, name)
			stopPeerSession(name, ps, s.peers, s.table, dp, bus, s.log)
			continue
		}
		ps.sockets.Store(&sessionSockets{ike: pair.ike, natt: pair.natt, host: pair.host, fromInterface: true})
		s.log.Info("ike: interface address moved, MOBIKE moves the IKE SA instead of restarting the peer",
			"peer", name, "from", placed.host, "to", pair.host)
	}
}

// closeAllListeners closes every pair and the shared NAT-T socket. The caller MUST have
// stopped every peer first (closeSockets).
func (s *ikeEngineState) closeAllListeners(log *slog.Logger) {
	s.listeners.closeSockets(log)
	for host, pair := range s.literalPairs {
		pair.closeSockets(log)
		delete(s.literalPairs, host)
	}
	if s.sharedNATT != nil {
		if err := s.sharedNATT.Close(); err != nil {
			log.Warn("ike: NAT-T transport close error", "error", err)
		}
		s.sharedNATT = nil
	}
}

// stopAllPeers tears every running session down, removing each Child SA before it
// returns (stopPeerSession), or what of it does not stay (leaveRules). It is the first step of every exit of runEngine, before
// the sockets close and releaseSPD runs, and a second call finds no peer.
func (s *ikeEngineState) stopAllPeers() {
	peersMu.RLock()
	stopping := make(map[string]*PeerSession, len(s.peers))
	maps.Copy(stopping, s.peers)
	peersMu.RUnlock()

	dp := dataplane.Get()
	bus := getEventBus()
	for name, ps := range stopping {
		stopPeerSession(name, ps, s.peers, s.table, dp, bus, s.log)
	}
}

// shutdown ends everything the engine runs, on every exit of runEngine, in an order
// each step depends on:
//   - operator `clear` loses its way to start peers (reEstablishFn), and the address
//     worker stops, so no session can be started behind the stop below;
//   - the dataplane learns whether the rules stay at this end (leaveRules);
//   - every peer stops, so every Child SA and its policies are gone, or what of them does
//     not stay;
//   - the IKE sockets close, so nothing left can negotiate a Child SA and install a
//     policy behind the release (closeSockets requires the peers stopped first);
//   - the SPD the engine installed is released, catch-all last (releaseSPD), or it stays
//     (leaveSPD).
//
// An error return of the SDK used to skip the middle steps, so a session started by a
// `clear` could still install a policy between releaseSPD and the backend closing.
// Every path that installs an SPD entry needs a peer session and a socket, and both
// are gone before the release starts.
//
// The caller MUST close the backend after it returns: releaseSPD needs the dataplane. That
// close leaves the same rules as this function.
func (s *ikeEngineState) shutdown(log *slog.Logger) {
	reEstablishFn.Store(nil)
	if s.worker != nil {
		// Before the peers stop, so no address event restarts one behind the stop.
		s.worker.Stop()
		s.worker = nil
	}
	dp := dataplane.Get()
	stay := s.leaveRules(dp)
	s.stopAllPeers()
	s.closeAllListeners(log)
	if stay {
		s.leaveSPD(dp, log)
		return
	}
	s.releaseSPD(dp, log)
}

// leavePolicyInterface takes the SPD of VPP off its interface before releaseSPD empties it.
// VPP drops each outbound packet that no entry of a bound SPD matches, so an interface that is
// still bound when the final entry goes sends nothing, until the backend closes or, when that
// close does not reach VPP, until the next ze. clearPolicyInterface keeps the same order.
//
// After a refusal the release goes on: the backend tries the unbind again as it closes, and it
// deletes the SPD then, which takes it off each interface.
func leavePolicyInterface(dp dataplane.Dataplane, log *slog.Logger) {
	if dp == nil {
		return
	}
	if !dp.RequiresPolicyInterface() {
		return
	}
	if err := dp.SetPolicyInterface(""); err != nil {
		log.Warn("ike: VPP did not take the IPsec rules off their interface before they are removed, so it can drop all traffic that leaves there until Ze has closed its part of VPP",
			"error", err, "code", codeDoctorIPsecSPDUndoIncomplete,
			"fix", "none if no interface is listed by: vppctl show ipsec spd bindings")
	}
}

// releaseSPD removes the SPD this engine installed, at an exit of runEngine that leaves no rule
// (rulesAtEnd) and at a change of the backend, as
// the one unit applyConfig installed it as: the operator's entries, then the bound XFRM interfaces' exemptions and each interface SPD's own
// catch-all (after its Child SA policies, which stopAllPeers removed), then the holds of the
// tunnels, and the node catch-all LAST. Each set is node-wide and outlives the process
// that installed it, so an entry left behind keeps acting for a daemon that is no
// longer running: a DISCARD keeps dropping traffic, a BYPASS keeps exempting it. The
// IKE sockets' own bypass policies need no removal: they close with their sockets.
//
// The catch-all goes last so that no packet meets a database holding the catch-all's
// disposition and nothing above it: while any other Ze entry is still installed, so
// is the final entry that decides what that entry does not name. Once it is gone Ze
// holds no SPD entry and no SA (stopAllPeers ran first), which is the state before
// the first apply (owner decision 2026-10-20, Q6 B). An exit that leaves the rules calls
// leaveSPD in place of this.
//
// On VPP the SPD leaves its interface before all of that (leavePolicyInterface), so there no
// packet meets the SPD while it is emptied.
//
// A removal that fails leaves its entry installed, and that entry would then outlive
// the catch-all. So the catch-all is removed only when the SPD ledger (spd_left.go) is
// empty: every Child SA policy, operator entry and XFRM interface entry Ze installed is gone. Otherwise
// it stays, and warnSPDLeft names the entries left and the command that removes them.
//
// An engine that never applied a configuration installed nothing, so it removes
// nothing, and a catch-all another policy manager put in place survives its failed
// start.
func (s *ikeEngineState) releaseSPD(dp dataplane.Dataplane, log *slog.Logger) {
	if !s.spdApplied {
		return
	}
	// The application override guard goes after the catch-all, so no instant holds a
	// Ze SPD entry an application could override. When the catch-all stays because an
	// entry could not be removed, the guard is detached here all the same: the engine
	// is leaving, and the link would close with the process anyway.
	defer releaseApplicationOverride(dp, log)
	takeOldRulesOut(dp, log)
	// refuse-by-default: guards retryNodeWideFinalEntry -- no entry waits for a backend that the engine leaves
	s.entriesWait = false
	leavePolicyInterface(dp, log)
	// The entries leave under the answer they were installed with (spdForward).
	removeSPDPolicies(s.spdForward.pin(dp), s.installedSPD, log)
	s.pruneXFRMInterfaceEntries(dp, xfrmInterfacePlan{})
	s.pruneHolds(dp, nil)
	if warnSPDLeft(dp, log) {
		return
	}
	removeUnmatchedWithAction(dp, s.catchAllActionForRemoval(), log, s.issueRaiser)
	s.unmatchedAction = 0
}
