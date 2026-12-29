// Design: docs/architecture/core-design.md — config reload delivers changed peer settings
// Related: reactor_api.go — reconcilePeersJournaled picks swap or restart with these
// Related: reactor_dynamic.go — resolveDynamicPeerSettings, the same guarded write
// Related: peer_forward_facts.go — the egress snapshot a swap must rebuild
package reactor

import (
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin"
)

// settingsCopier copies from src to dst the PeerSettings fields ONE swap decision
// classified as deliverable to a running session.
//
// It travels with the decision rather than being looked up at the apply site
// because the swap set is not fixed: a capability change joins it only when the
// negotiation was proved unchanged (peer_settings_negotiation.go). Passing the
// function keeps the invariant the original defect lacked -- the set neutralized
// when deciding IS the set applied afterwards, so a field cannot be judged
// swappable and then not delivered.
type settingsCopier func(dst, src *PeerSettings)

// peerSettingsSwap is one reconcile decision: deliver next to the peer at key
// without restarting its session.
type peerSettingsSwap struct {
	key   netip.AddrPort
	next  *PeerSettings
	apply settingsCopier
	// policyUnresolved marks a next built from an operation's config leaves
	// alone (resolveOperationCandidate): its ImportPolicy is not the peer's
	// effective import policy, so importDecisionFalls refuses to judge it.
	policyUnresolved bool
	// effBusDiff carries effective delivery-edge changes produced by central
	// bus > endpoint edits during a reload (nil when unchanged or not a reload).
	effBusDiff *effectivePeerBusDiff
}

// hotSwappableSettings copies from src to dst every PeerSettings field a RUNNING
// session can take a new value for.
//
// It is the ONE definition of the "swap in place" category. peerSettingsRestartReason
// neutralizes exactly the fields this function copies, and applyHotSwappableSettings
// applies exactly those fields, so a field cannot be classified swappable without
// also being delivered. That is the property the original defect lacked: a field
// judged "no change" was never delivered, and the operator's edit was discarded.
//
// FAIL-CLOSED (ai/rules/fail-closed-guards.md): the list here is a SUBTRACTION from
// the whole struct, never an enumeration of what matters. Every field this function
// does not copy forces a session restart, so a field added to PeerSettings tomorrow
// is restart-scoped until somebody classifies it on purpose. A wrongly restarted
// session is visible and self-healing; a session left running on stale settings is
// the silent mis-enforcement this spec exists to remove.
//
// Eight fields qualify today, and each one qualifies for a reason read at the
// consumer:
//
//   - ImportPolicy: the ingress datapath re-reads it per received UPDATE through
//     the p.mu-guarded accessor Peer.ImportPolicy (runIngressPolicyChain,
//     filter_ordered.go). Nothing caches it.
//   - ExportPolicy: the egress datapath reads facts.exportPolicy
//     (egress_inject_filter.go, forward_rs.go, reactor_api_forward.go), a snapshot
//     rebuilt by refreshForwardFacts. A final change also reconciles existing
//     advertisements through reconcileExportFinal after publishing that snapshot.
//   - PrefixUpdated: the per-family PeeringDB refresh dates. They feed no session
//     and no datapath: their two consumers are the prefix-stale report bus warning
//     and the ze_bgp_prefix_stale gauge, both published from the dates alone
//     (raisePrefixStale and setPrefixStaleMetric, session_prefix.go).
//     applyHotSwappableSettings republishes both, which is what makes this field
//     swappable rather than inert. Every reader outside AddPeer goes through the
//     p.mu-guarded accessor Peer.oldestPrefixUpdated (peer.go).
//   - StaticRoutes: the routes this peer originates. Its consumer is the wire, and
//     a session already holds what the previous set put there, so delivering the
//     field alone would change nothing until the next connection. What makes it
//     swappable is deliverStaticRouteDelta (peer_static_wire.go), which
//     applyHotSwappableSettings calls: it announces what the running session does
//     not hold and withdraws what the configuration no longer names. Its one
//     reader, sendInitialRoutes, goes through the p.mu-guarded accessor
//     Peer.staticRoutes, and p.staticMu serializes the two writers of the wire.
//   - Bus, and only when the two blocks differ in non-OPEN peer-to-endpoint
//     feed rules alone (onlyReceiveOnlyBusDiffers, peer_derived_bindings.go).
//     Its consumer is the delivery graph, which applyHotSwappableSettings
//     republishes in the order the attached processes need: told up first,
//     edges published after, caught up last. Any change to Bus.Receive or
//     bgp:open is left undelivered here, so it still reads as a difference and
//     restarts. Its readers hold r.mu or read the atomic DeliveryGraph snapshot,
//     and the write holds r.mu and p.mu.
//   - BFD, and only when neither side runs strict mode (bfdOptInStrict). A
//     non-strict peer's BFD client runs beside the session and changes
//     nothing it negotiated, so applyHotSwappableSettings delivers the opt-in
//     by moving the client (Peer.applyBFDOptInChange): opened on an
//     Established peer, released when removed or suspended, released and
//     opened again when its request changed. Strict mode is in the OPEN
//     (capability 74) and the OpenConfirm gate, which only a new session can
//     apply, so a change with strict on either side restarts
//     (draft-ietf-idr-bgp-bfd-strict-mode Sections 6 and 8). Every reader of a
//     running peer's opt-in goes through the p.mu-guarded Peer.bfdSettings,
//     the session's included (Session.bfdOptIn).
//   - Description: the operator's label. No session and no datapath reads it:
//     its one consumer is the peer snapshot a command answers from
//     (reactorAPIAdapter.Peers, reactor_api.go), which reads it on demand
//     through the p.mu-guarded accessor Peer.Description, so the write needs
//     no republication. A label edit that restarted the session would flap a
//     peer for a change the wire never sees.
//   - RetentionScopes: what the configuration permits plugins to retain. No session
//     reads it: the swap compares it and ends the retention that is no longer
//     permitted (endWithdrawnRetention). What the OPEN advertises for the same
//     setting is a plugin capability, judged by Session.pluginCapabilitiesKept.
//
// The first four are the mutable set: resolveDynamicPeerSettings (reactor_dynamic.go)
// writes the filter pair on the pointed-to struct under p.mu on a dynamic peer's
// establishment, and every reader outside the facts snapshot goes through the
// locked accessors. That is why writing them from the reload goroutine is race-free
// and why no other field is: the rest are read off p.settings and s.settings with
// no lock, under the immutability contract stated on Peer.Settings (peer.go).
func hotSwappableSettings(dst, src *PeerSettings) {
	dst.ImportPolicy = src.ImportPolicy
	dst.ExportPolicy = src.ExportPolicy
	dst.PrefixUpdated = src.PrefixUpdated
	dst.StaticRoutes = src.StaticRoutes
	dst.Description = src.Description
	dst.OpQueueSize = src.OpQueueSize
	if onlyReceiveOnlyBusDiffers(dst.Bus, src.Bus) {
		dst.Bus = src.Bus.Clone()
		dst.BusOrigin = src.BusOrigin
		dst.BusSource = src.BusSource
		dst.OwnBus = src.OwnBus.Clone()
		dst.GroupBus = src.GroupBus.Clone()
		dst.GroupBusSource = src.GroupBusSource
	}
	if !bfdOptInStrict(dst.BFD) && !bfdOptInStrict(src.BFD) {
		dst.BFD = src.BFD
	}
	dst.AdminShutdown = src.AdminShutdown
	dst.RetentionScopes = src.RetentionScopes
}

// peerSettingsRestartRequired reports whether applying next to a peer currently
// running current on session s needs the session torn down and re-established.
func peerSettingsRestartRequired(current, next *PeerSettings, s *Session) bool {
	return peerSettingsRestartReason(current, next, s) != ""
}

// peerSettingsRestartReason names the fields that force a restart, comma separated,
// or "" when the change is swappable (or is no change at all).
//
// The reason is the decision, not a description of it: peerSettingsRestartRequired
// is defined as a non-empty reason, so the log line and the branch can never
// disagree. BIRD logs nothing for a successful soft reconfigure and this mirrors it:
// silence on a swap, one named line on a restart
// (docs/research/bird-bgp-reference.md).
func peerSettingsRestartReason(current, next *PeerSettings, s *Session) string {
	_, reason := peerSettingsSwapPlan(current, next, s)
	return reason
}

func busBlocksEqual(a, b *PeerSettings) bool {
	if !plugin.BusBlockEqual(a.Bus, b.Bus) {
		return false
	}
	if !plugin.BusBlockEqual(a.OwnBus, b.OwnBus) {
		return false
	}
	return plugin.BusBlockEqual(a.GroupBus, b.GroupBus)
}

// peerSettingsSwapPlan answers swap-or-restart for one peer, and on a swap also
// returns the copier that delivers exactly the fields it judged deliverable.
//
// Two categories can be delivered, and they qualify for DIFFERENT reasons. Keeping
// them apart is what stops the second from over-reaching:
//
//   - Always swappable: the fields a running session re-reads, republishes, or is
//     sent the difference of (hotSwappableSettings). They have nothing to do with
//     negotiation.
//   - Swappable when the negotiation is proved unchanged: the capability set, per
//     the owner's ruling of 2026-08-07 (negotiationOutcomeUnchanged,
//     peer_settings_negotiation.go). This one is conditional on evidence from the
//     RUNNING session, so it is asked only when the capabilities actually differ,
//     and it answers false whenever it cannot prove the outcome identical.
//
// A plugin capability is neither: no PeerSettings field holds it, so it is
// judged on the running session alone (Session.pluginCapabilitiesKept), and a
// changed code the peer advertised restarts with "PluginCapabilities" named.
// The capability block's parsed values (RawCapabilityConfig) follow that verdict:
// delivered when it holds, compared with the rest when it does not
// (pluginCapabilityConfigSettings).
//
// Everything else restarts, including a field added to PeerSettings tomorrow: the
// decision is !peerSettingsEqual over the whole struct, minus what a copier
// neutralized (ai/rules/evidence.md, AC-6).
func peerSettingsSwapPlan(current, next *PeerSettings, s *Session) (settingsCopier, string) {
	// A missing side is not a comparison. Restart is the answer that cannot leave a
	// session running on settings nobody checked.
	if current == nil || next == nil {
		return nil, "PeerSettings"
	}

	// Neutralize the hot-swappable fields by making current's copy hold next's
	// values. What remains different is what a swap cannot deliver.
	c := *current
	hotSwappableSettings(&c, next)
	// A process a feed-only bus change attaches needs the routes the session
	// already carried in the directions its feed covers, and a session that
	// owes some and cannot send them again restarts instead
	// (busFeedDeliverable).
	if !busFeedDeliverable(current.Bus, c.Bus, s) {
		c.Bus = current.Bus
		c.BusOrigin = current.BusOrigin
		c.BusSource = current.BusSource
		c.OwnBus = current.OwnBus
		c.GroupBus = current.GroupBus
		c.GroupBusSource = current.GroupBusSource
	}
	// A plugin capability the running OPEN carried is judged apart from the
	// settings, because a plugin changes it in the injector store and no
	// PeerSettings field holds it (Session.pluginCapabilitiesKept).
	pluginKept := s.pluginCapabilitiesKept()
	if pluginKept {
		// The capability block's parsed values (RawCapabilityConfig) reach the OPEN only
		// through the plugin declaration just proved kept, so a block edit is
		// delivered rather than restarted (pluginCapabilityConfigSettings). When
		// the declaration changed they stay compared, and the walk below names
		// them beside "PluginCapabilities".
		pluginCapabilityConfigSettings(&c, next)
		if peerSettingsEqual(&c, next) {
			return hotSwappableWithPluginCapabilityConfig, ""
		}
	}

	// The ruling: a capability set that negotiates to the same encoding and the
	// same families against THIS peer's advertised capabilities leaves the running
	// session already correct, so deliver it and keep the session up.
	if !capabilitiesEqual(current.Capabilities, next.Capabilities) && s.negotiationOutcomeUnchanged(next) {
		negotiatedCapabilitySettings(&c, next)
		if peerSettingsEqual(&c, next) {
			return hotSwappableWithCapabilities, ""
		}
	}

	n := *next
	var changed []string
	// Capabilities compare by wire encoding, matching peerSettingsEqual: two values
	// can differ in Go representation and encode identically. Naming it does not end
	// the walk: a reload that rotates the router id AND edits the capability block
	// forced the restart for two reasons, and an operator reading one of them would
	// fix one and see the session flap again.
	if !capabilitiesEqual(c.Capabilities, n.Capabilities) {
		changed = append(changed, "Capabilities")
	}
	if !busBlocksEqual(&c, &n) {
		changed = append(changed, "Bus")
	}
	if !pluginKept {
		changed = append(changed, "PluginCapabilities")
	}
	// Policies compare by what they decide, matching peerSettingsEqual
	// (policiesEqual): a rebuilt chain holds new evaluator funcs, which the
	// DeepEqual of the walk below never finds equal.
	if !policiesEqual(c.ImportPolicy, n.ImportPolicy) {
		changed = append(changed, "ImportPolicy")
	}
	if !policiesEqual(c.ExportPolicy, n.ExportPolicy) {
		changed = append(changed, "ExportPolicy")
	}
	c.Capabilities, n.Capabilities = nil, nil
	c.Bus, n.Bus = plugin.BusBlock{}, plugin.BusBlock{}
	c.OwnBus, n.OwnBus = plugin.BusBlock{}, plugin.BusBlock{}
	c.GroupBus, n.GroupBus = plugin.BusBlock{}, plugin.BusBlock{}
	c.ImportPolicy, n.ImportPolicy = filterapi.Policy{}, filterapi.Policy{}
	c.ExportPolicy, n.ExportPolicy = filterapi.Policy{}, filterapi.Policy{}

	cv, nv := reflect.ValueOf(c), reflect.ValueOf(n)
	structType := cv.Type()
	for i := range structType.NumField() {
		if !reflect.DeepEqual(cv.Field(i).Interface(), nv.Field(i).Interface()) {
			changed = append(changed, structType.Field(i).Name)
		}
	}
	if len(changed) == 0 {
		// peerSettingsEqual said the two differ and no field walk found it. Naming
		// the struct keeps the branch honest rather than reporting "no restart" on
		// a difference nothing could account for.
		return nil, "PeerSettings"
	}
	return nil, strings.Join(changed, ",")
}

// swapPeerSettingsJournaled delivers each swap to its running peer, recording an
// undo that restores the peer's previous hot-swappable fields.
//
// The undo is read from the RUNNING peer, and BEFORE the apply. Each half has its
// own reason. The reconcile loop's "current" is a snapshot taken at the top of the
// diff (settingsSnapshot, reactor_api.go), so it is not the peer's live value by
// the time a swap runs. The apply then writes onto the struct the peer holds, so
// reading it afterwards would read the new values. A rollback therefore returns
// the running session to the chain it was enforcing, and restarts nothing either.
//
// A peer that left the map between the diff and the apply is skipped rather than
// treated as an error: it is already gone, so there is nothing to keep current.
//
// The static route set rolls back with the rest, and by the same route: the undo
// writes the peer's previous set back through applyHotSwappableSettings, which
// sends the running session the reverse delta (peer_static_wire.go).
func (a *reactorAPIAdapter) swapPeerSettingsJournaled(swaps []peerSettingsSwap, j configJournal) error {
	r := a.r

	for _, swap := range swaps {
		inst := ""
		if swap.next != nil {
			inst = canonicalInstance(swap.next.NetworkInstance)
		}
		r.mu.RLock()
		peer := r.peerMapLocked(inst)[swap.key]
		r.mu.RUnlock()
		if peer == nil {
			continue
		}

		if err := a.swapPeerJournaledWithGraphDiff(peer, swap.next, swap.apply, swap.policyUnresolved, swap.effBusDiff, j); err != nil {
			return fmt.Errorf("swap peer settings %s: %w", swap.key, err)
		}
	}

	return nil
}

// swapPeerJournaled delivers one swap to its running peer, configured or
// dynamic, and records its undo. The effective import decision routes it: one
// that falls is the D-2 transition (swapImportFalling), one that rises is the
// D-1 transition (swapImportRising), and anything else publishes and restores
// the hot-swappable fields alone. The undo value is read before the apply.
func (a *reactorAPIAdapter) swapPeerJournaled(peer *Peer, next *PeerSettings, apply settingsCopier, unresolved bool, j configJournal) error {
	return a.swapPeerJournaledWithGraphDiff(peer, next, apply, unresolved, nil, j)
}

func exportReconcileTxID(j configJournal) string {
	if tx, ok := j.(sourcePolicyTransaction); ok {
		txID, _ := tx.SourcePolicyTransaction()
		return txID
	}
	return ""
}

// swapPeerJournaledWithGraphDiff is swapPeerJournaled with the delivery-edge changes
// of the reload. Every swap goes through it, so it is also where the retention the
// new settings no longer permit ends: after the publish, and before the commit's
// acceptance releases the export reconcile (CompleteExportReconcileTx).
func (a *reactorAPIAdapter) swapPeerJournaledWithGraphDiff(peer *Peer, next *PeerSettings, apply settingsCopier, unresolved bool, effDiff *effectivePeerBusDiff, j configJournal) error {
	withdrawn := peer.withdrawnRetention(next, apply)
	if err := a.swapPeerByImportDecision(peer, next, apply, unresolved, effDiff, j); err != nil {
		return err
	}
	return a.r.endWithdrawnRetention(peer, withdrawn)
}

// swapPeerByImportDecision publishes the settings by the transition the effective
// import decision needs (swapPeerJournaled).
func (a *reactorAPIAdapter) swapPeerByImportDecision(peer *Peer, next *PeerSettings, apply settingsCopier, unresolved bool, effDiff *effectivePeerBusDiff, j configJournal) error {
	previous := peer.hotSwappableSnapshot(apply)
	// RFC 8212 Section 3
	falls, err := peer.importDecisionFalls(next, apply, unresolved)
	if err != nil {
		return err
	}
	if falls {
		return a.swapImportFalling(peer, next, apply, previous, j)
	}
	// RFC 8212 Section 3
	rises, err := peer.importDecisionRises(next, apply, unresolved)
	if err != nil {
		return err
	}
	if rises {
		return a.swapImportRising(peer, next, apply, previous, j)
	}
	txID := exportReconcileTxID(j)
	return j.Record(
		func() error {
			if err := peer.applyHotSwappableSettingsTracked(next, apply, effDiff, txID, true); err != nil {
				// A failed apply is not journaled, so undo this attempted
				// transition before returning the failure to the transaction.
				a.r.dropPendingExportReconcile(txID, peer)
				return errors.Join(err, peer.restoreHotSwappableSettings(previous, apply))
			}
			return nil
		},
		func() error {
			a.r.dropPendingExportReconcile(txID, peer)
			return peer.restoreHotSwappableSettings(previous, apply)
		},
	)
}

// swapImportInvalidating delivers a swap that removes the peer's last accepting
// import policy (the D-2 transition). The journal's apply prepares and applies
// the invalidation, and its undo aborts it and keeps input paused; the
// transaction's receipt (Reactor.CompleteSourcePolicyTx) finalizes it on
// acceptance or resumes input after the whole rollback. A journal that belongs to no config
// transaction cannot carry that undo across acceptance, so the change is
// refused there before anything is published.
func (a *reactorAPIAdapter) swapImportInvalidating(peer *Peer, next *PeerSettings, apply settingsCopier, previous *PeerSettings, j configJournal) error {
	tx, ok := j.(sourcePolicyTransaction)
	if !ok {
		return importFallNeedsTransaction(peer)
	}
	txID, deadline := tx.SourcePolicyTransaction()
	if txID == "" {
		return fmt.Errorf("peer %s: removing the last accepting import policy needs a transaction ID, and the operation carried none", peer.addrString)
	}
	if deadline.IsZero() {
		deadline = a.r.clock.Now().Add(sourcePolicyTxBudget)
	}
	inv, err := a.r.prepareImportInvalidation(txID, deadline, peer)
	if err != nil {
		return err
	}
	restore := func() error {
		a.r.dropPendingExportReconcile(txID, peer)
		return peer.restoreHotSwappableSettings(previous, apply)
	}
	return j.Record(
		func() error {
			return inv.apply(func() error { return peer.applyHotSwappableSettingsTracked(next, apply, nil, txID, true) }, restore)
		},
		func() error { return inv.undo(restore) },
	)
}

// importFallNeedsTransaction is the refusal of a D-2 transition on an
// Established session outside a config transaction (swapImportInvalidating,
// refuseImportSwapEarly).
func importFallNeedsTransaction(peer *Peer) error {
	return fmt.Errorf("peer %s: this change removes the session's last accepting import policy (RFC 8212 Section 3), "+
		"which needs a config transaction operation to pause the session's input and withdraw its accepted routes in place; "+
		"it reached BGP on a path that carries none, so nothing was changed. "+
		"Commit the import policy change on its own from the config editor (`commit`): BGP applies a change to the "+
		"`filter import` of the peer, its group or the bgp level as a per-peer operation. If that commit is refused "+
		"with this message too, it is a defect: report it with the commit's diff", peer.addrString)
}

// hotSwappableSnapshot copies the peer's current values of the fields copy
// delivers into a fresh PeerSettings. The reload journal keeps it as the undo
// value for a swap, so the snapshot must cover exactly the same fields the apply
// will overwrite: a narrower snapshot leaves a rollback that restores some of them.
//
// Reading them through p.mu matters: resolveDynamicPeerSettings writes two of the
// same fields on the establishment goroutine.
//
// A dynamic peer's filter chains are snapshotted as its unresolved template
// pair, not as the running resolved chains: the undo goes back through
// applyHotSwappableSettings, which installs what it is given as the template
// pair (writeDynamicTemplateLocked) and resolves it again, so a resolved chain
// would end up as the template and the next establishment could not resolve it.
func (p *Peer) hotSwappableSnapshot(copy settingsCopier) *PeerSettings {
	previous := &PeerSettings{}
	p.mu.RLock()
	// Pre-seed Bus with the peer's current Bus so onlyReceiveOnlyBusDiffers
	// preserves both Receive and Send on rollback snapshots.
	previous.Bus = p.settings.Bus.Clone()
	previous.BusOrigin = p.settings.BusOrigin
	previous.BusSource = p.settings.BusSource
	previous.OwnBus = p.settings.OwnBus.Clone()
	previous.GroupBus = p.settings.GroupBus.Clone()
	previous.GroupBusSource = p.settings.GroupBusSource
	copy(previous, p.settings)
	if p.settings.IsDynamic {
		previous.ImportPolicy = p.dynImportPolicy
		previous.ExportPolicy = p.dynExportPolicy
	}
	p.mu.RUnlock()
	return previous
}

// applyHotSwappableSettings publishes the fields copy delivers from next onto a
// running peer. The session is not touched: the FSM, the TCP connection and the
// negotiated capabilities all survive.
//
// copy is the SAME function the decision neutralized with (peerSettingsSwapPlan),
// so the peer receives exactly what the decision judged deliverable, and no field
// can be classified swappable without being applied.
//
// The write goes onto the pointed-to struct rather than replacing the pointer, and
// that is deliberate. Session holds its own copy of the same pointer, taken once in
// NewSession (peer_run.go), so replacing Peer.settings would leave every s.settings
// reader on the old struct — the silent-discard failure in a new place.
//
// A new capability set needs no republication, and that is a property of its
// consumers rather than an omission: buildOpen reads it once per connection and
// every other reader reads it on demand, both through ConfiguredCapabilities
// (peer_settings_negotiation.go). The running session keeps the negotiation the
// decision proved unchanged, and the new set governs the next OPEN.
//
// refreshForwardFactsIfLive, refreshPrefixStale and deliverStaticRouteDelta run
// AFTER p.mu is released because each re-acquires p.mu.RLock and RWMutex is not
// reentrant. This mirrors resolveDynamicPeerSettings.
//
// The static delta is asked for only when the copier REPLACED the route set, and
// the question is put to the write itself rather than to a list beside it: a
// copier that does not carry StaticRoutes leaves the header alone, and
// sameStaticRouteSet reads that (peer_static_wire.go). Deriving it this way is the
// same invariant hotSwappableSettings guards, one layer out -- a field cannot be
// delivered onto the peer and then not delivered onto the wire.
//
// A binding change is delivered in the order its processes need, and the steps
// are numbered in the body. A process the change attaches to an Established
// session is told the session is up (Peer.bindProcesses) BEFORE the graph
// carries its edge, so no message of the session reaches it first; a process
// whose grant changed is detached in an intermediate publish and told down
// before that. The write then checks the session is the one the up was about.
// Only after the publish are the detached processes told down and the attached
// ones caught up (Peer.catchUpBoundProcesses), each step with the locks
// released, because each can block on a plugin or on the peer's socket.
func (p *Peer) applyHotSwappableSettings(next *PeerSettings, copy settingsCopier) error {
	return p.applyHotSwappableSettingsTracked(next, copy, nil, "", false)
}

func (p *Peer) applyHotSwappableSettingsTracked(next *PeerSettings, copy settingsCopier, effDiff *effectivePeerBusDiff, txID string, recordExportReconcile bool) error {
	// Step 1, no write yet: the session the delivery is judged against, whether
	// it is up, and which processes the copy attaches and detaches. The copy runs
	// onto a probe holding the running bindings, so it decides exactly as it
	// will on the peer.
	//
	// The session counts as up only once the FSM's up returned
	// (sessionUpDelivered): that up read the graph before the step-3 publish,
	// so an attached process missed it and is owed a targeted one. Before the
	// FSM up starts, it will read the published graph, so a targeted up would
	// be a second one. While it is being delivered, nobody can say which graph
	// it read, so an attach then restarts the session in step 4.
	p.mu.RLock()
	r := p.reactor
	session := p.session
	busBefore := p.settings.Bus.Clone()
	busOriginBefore := p.settings.BusOrigin
	busSourceBefore := p.settings.BusSource
	ownBusBefore := p.settings.OwnBus.Clone()
	groupBusBefore := p.settings.GroupBus.Clone()
	groupBusSourceBefore := p.settings.GroupBusSource
	settingsBefore := *p.settings
	settingsBefore.Bus = busBefore
	settingsBefore.OwnBus = ownBusBefore
	settingsBefore.GroupBus = groupBusBefore
	shutdownBefore := p.settings.AdminShutdown
	// RFC 8212 Section 3: a dynamic candidate can still carry an unresolved AS.
	// The captured live session's classification governs this hot policy swap.
	external := p.settings.IsEBGP()
	ordinary := p.ordinarySelectedExport()
	beforeFinal := exportFinalDisposition(p.settings.ExportPolicy, external, ordinary)
	nextFinal := exportFinalDisposition(next.ExportPolicy, external, ordinary)
	restoreFinal := beforeFinal.restores(nextFinal)
	announced := p.upPhaseLocked(session)
	p.mu.RUnlock()
	beforeGraph := r.DeliveryGraph()
	stateUp := p.State() == PeerStateEstablished
	if restoreFinal && stateUp && session != nil {
		// Cover publication itself, not only the later retained-page read.
		// No peer/reactor lock is held while joining the session writer.
		p.beginPolicyReplay(session)
		defer p.endPolicyReplay()
	}
	established := stateUp && announced == sessionUpDelivered
	probe := PeerSettings{
		Bus:            busBefore.Clone(),
		BusOrigin:      busOriginBefore,
		BusSource:      busSourceBefore,
		OwnBus:         ownBusBefore.Clone(),
		GroupBus:       groupBusBefore.Clone(),
		GroupBusSource: groupBusSourceBefore,
	}
	copy(&probe, next)
	busAfter := probe.Bus
	gained, lost := busFeedChange(busBefore, busAfter)
	if effDiff != nil && effDiff.changed {
		gained = mergeSortedNames(gained, effDiff.gained)
		lost = mergeSortedNames(lost, effDiff.lost)
	}
	var rebound, detached []string
	for _, name := range lost {
		if slices.Contains(gained, name) {
			rebound = append(rebound, name)
		} else {
			detached = append(detached, name)
		}
	}

	var hold *receiveHold
	if established && len(gained) > 0 {
		// A process whose feed changed is told down before it is told up, and
		// its edge is absent from the graph between the two, or a live message
		// could reach it under neither feed. The journal's undo is the
		// snapshot taken before this apply, so a rollback never restores the
		// intermediate block.
		if len(rebound) > 0 {
			if err := p.parkReboundOrigins(r, rebound); err != nil {
				return err
			}
			p.writeBus(r, withoutBusEndpoints(busBefore, rebound))
			p.unbindProcesses(r, rebound)
		}
		// Step 2: every attached process acknowledges its up while the graph
		// still lacks its edge. The peer accepts no UPDATE from before that up
		// names the last one until step 3 published the edge.
		hold = p.holdReceive()
		defer hold.release()
		p.bindProcesses(r, session, busAfter, gained, effDiff)
	}

	// Step 3: the write. r.mu is held across it because Bus is one of the
	// fields a copier can deliver, and the delivery graph build reads it under
	// r.mu alone. Lock order is r.mu, then p.mu, as everywhere else.
	if r != nil {
		r.mu.Lock()
	}
	p.mu.Lock()
	// The phase is read under r.mu, which every phase change also holds, so a
	// phase equal to step 1's did not move before this publish.
	announcedAtWrite := p.upPhaseLocked(session)
	current := p.session
	currentPhase := p.upPhaseLocked(current)
	sameSession := current == session && (p.State() == PeerStateEstablished) == stateUp && announcedAtWrite == announced
	successorUnannounced := currentPhase == sessionUpUnspecified || currentPhase == sessionUpClosing
	closing := announcedAtWrite == sessionUpClosing || (session != nil && current != session && successorUnannounced)
	before := p.settings.StaticRoutes
	// RFC 8212 Section 3.
	acceptedBefore := exportFinalDisposition(p.settings.ExportPolicy, p.settings.IsEBGP(), ordinary)
	exportBefore := p.settings.ExportPolicy
	importBefore := p.importTemplateLocked()
	bfd := bfdOptInChange{before: p.settings.BFD, requestBefore: bfdRequestFor(p.settings)}
	// The copy compares the bus blocks to decide whether it delivers Bus. A
	// rebound endpoint is absent from the block step 2 left, and when the peer
	// also names that endpoint for bgp:open the copy reads its absence as an
	// OPEN change, delivers nothing, and the endpoint is never fed again. The
	// copy therefore starts from the block the probe started from.
	if len(rebound) > 0 {
		p.settings.Bus = busBefore.Clone()
	}
	copy(p.settings, next)
	p.opQueueMax = p.settings.operationQueueLimit()
	if p.settings.IsDynamic {
		p.writeDynamicTemplateLocked(next)
	}
	// A peer that waits for a filter's data asks again, about the new chain. A
	// connection the old chain let through is asked about before it is
	// Established. The commit itself asks no plugin.
	p.interruptReadinessLocked()
	p.wakeReadiness()
	if !policiesEqual(importBefore, p.importTemplateLocked()) {
		// The wait show doctor reports was for the old chain's data.
		p.filterHeld = filterHeld{}
	}
	settingsAfter := *p.settings
	settingsAfter.Bus = p.settings.Bus.Clone()
	after := p.settings.StaticRoutes
	exportAfter := p.settings.ExportPolicy
	acceptedAfter := exportFinalDisposition(exportAfter, p.settings.IsEBGP(), ordinary)
	finalChanged := acceptedBefore.changed(acceptedAfter)
	// A reload rebuilds every chain, so this asks what the chain decides and not
	// whether it is the same value (filterapi.Policy.SameDecisions).
	if !exportBefore.SameDecisions(exportAfter) {
		// By analogy with RFC 2918 Section 4 (runStaleChain).
		p.noteExportPolicyChangeLocked()
	}
	bfd.after, bfd.requestAfter = p.settings.BFD, bfdRequestFor(p.settings)
	p.mu.Unlock()
	if r != nil {
		if (!plugin.BusBlockEqual(busBefore, busAfter) || len(gained) > 0 || len(lost) > 0 || (effDiff != nil && effDiff.changed)) && r.deliveryPublished {
			r.publishDeliveryGraphLocked()
		}
		r.mu.Unlock()
	}
	hold.release()
	afterGraph := r.DeliveryGraph()
	if err := p.revokeRemovedSourceGrants(r, &settingsBefore, &settingsAfter, beforeGraph, afterGraph); err != nil {
		return err
	}

	// Step 4: the detached processes are told down, and the attached ones
	// caught up. A session whose up phase moved inside the window holds
	// attached processes with a missing or a second up, so it restarts
	// instead, after telling down the ones step 2 told up.
	//
	// A session closing or gone at the publish (Peer.announceClosed, then
	// runOnce's down and defer) is going away on its own: its FSM down read the graph
	// after the mark, on either side of the publish, so it may have missed
	// the attached processes. The ones step 2 told up are told down here.
	// When nothing holds the peer, or its successor's up has not started, no
	// session is restarted: the successor reads its edges from the published
	// graph. Nothing is caught up either.
	//
	// A successor whose up started before the publish fed the processes it
	// knew of without the new edge, so it restarts like a session whose phase
	// moved. The restart names that successor: the teardown ends it only, and
	// a queued one is dropped by the drain if a later session holds the peer.
	//
	// A detached process is told down whenever any up may have reached it: an
	// FSM up that read the graph before the publish fed it, and the FSM down
	// of a session closing after the publish no longer does. A second down is
	// harmless, a missing one leaves it holding the session's routes. Only a
	// session no up was announced for, at step 1 or at the publish, owes it
	// nothing: its up reads the graph without the edge.
	//
	// A session in OpenConfirm whose negotiated event went out
	// (sessionUpNegotiated) restarts for the same reason as one whose up is in
	// flight: that event read the graph at a point no reader can place, and
	// the attached process would otherwise be told up with no negotiated event.
	inFlight := announced == sessionUpNegotiated || announced == sessionUpDelivering
	restart := len(gained) > 0 && !closing && (!sameSession || inFlight)
	if established && (restart || closing) {
		p.unbindProcesses(r, gained)
	}
	if announced != sessionUpUnspecified || announcedAtWrite != sessionUpUnspecified {
		p.unbindProcesses(r, detached)
	}
	switch {
	case closing:
		// Going away on its own: no restart and no catch-up.
	case restart:
		p.restartForBinding(current, gained, "session changed while processes were bound to it: restarting the session")
	case established && p.State() == PeerStateEstablished:
		p.catchUpBoundProcesses(busAfter, gained, effDiff)
	}

	p.refreshForwardFactsIfLive()
	originErr := p.replayPeerOrigins(r)
	var reconcileErr error
	if finalChanged.local || finalChanged.learned {
		reconcileErr = p.reconcileExportFinalKinds(finalChanged)
	}
	p.refreshPrefixStale()
	if !sameStaticRouteSet(before, after) {
		p.deliverStaticRouteDelta(after)
	}
	// Step 5: the BFD client follows the opt-in the write delivered, read from
	// the write itself, so an opt-in judged swappable always reaches the
	// client.
	p.applyBFDOptInChange(&bfd)
	// Step 6: the administrative hold follows the shutdown container.
	p.applyAdminShutdownChange(shutdownBefore, next.AdminShutdown)
	applyErr := errors.Join(originErr, reconcileErr)
	if applyErr == nil && recordExportReconcile && r != nil &&
		needsPostCommitExportReconcile(exportBefore, exportAfter, finalChanged, acceptedAfter) {
		r.recordPendingExportReconcile(txID, p)
	}
	return applyErr
}

// restoreHotSwappableSettings is the inverse of a journaled apply. A failed
// inverse cannot leave a live connection advertising uncertain state: it seals
// that connection through the existing writer-retirement path and returns the
// failure to the transaction.
func (p *Peer) restoreHotSwappableSettings(previous *PeerSettings, copy settingsCopier) error {
	if err := p.applyHotSwappableSettings(previous, copy); err != nil {
		if session := p.currentSession(); session != nil {
			session.writeMu.Lock()
			session.retireWrite(err)
			session.writeMu.Unlock()
		}
		return fmt.Errorf("restore peer %s settings: %w", p.addrString, err)
	}
	return nil
}

// applyAdminShutdownChange moves the administrative hold when a reload added or
// removed the shutdown container. Only a change of presence moves it: a reload
// that leaves the container as it was must not undo a runtime `enable` or
// `disable`, and a changed message alone has no session to go to until the next
// disable.
func (p *Peer) applyAdminShutdownChange(before, after AdminShutdown) {
	if before.Held == after.Held {
		return
	}
	if after.Held {
		if err := p.Disable(after.Message); err != nil {
			peerLogger().Warn("shutdown container: closing the session failed", "code", codeDoctorBGPTeardownNotQueued, "fix", exampleShowDoctor, "peer", p.settings.Address, "error", err)
		}
		return
	}
	p.Enable()
}

// refreshPrefixStale republishes the prefix-staleness verdict from the peer's
// CURRENT PrefixUpdated dates, on the two surfaces Reactor.AddPeer publishes it on:
// the prefix-stale report bus warning (`ze show warnings`, the login banner) and
// the ze_bgp_prefix_stale gauge.
//
// Both directions matter and both are covered, because raisePrefixStale and
// setPrefixStaleMetric each derive the verdict from the date rather than only
// raising on a bad one (session_prefix.go): a PeeringDB refresh that makes the
// dates fresh CLEARS the warning and sets the gauge to 0, and a config that lets
// them go past the 180-day threshold raises it.
//
// Delivering the dates without this call would move the silent-discard failure one
// layer out: the running peer would hold the new dates and both alarms would still
// answer from the ones read at AddPeer, so the alarm a refresh exists to clear
// could only clear on a daemon restart
// (plan/deferrals/fixit-bgp-per-family-prefix-enforcement.md).
func (p *Peer) refreshPrefixStale() {
	p.mu.RLock()
	oldest := p.settings.oldestPrefixUpdated()
	p.mu.RUnlock()

	now := p.clock.Now()
	inst := p.networkInstance()
	raisePrefixStaleInInstance(inst, p.addrString, oldest, now)
	if p.reactor != nil {
		setPrefixStaleMetricInInstance(p.reactor.rmetrics, p.addrString, inst, oldest, now)
	}
}
