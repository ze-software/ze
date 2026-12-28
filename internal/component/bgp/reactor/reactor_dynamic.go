// Design: docs/architecture/core-design.md — dynamic peer groups for IXP route servers
// RFC: standards/rfc/short/rfc4271.md — Section 4.2, the peer's AS arrives in its OPEN
// Related: reactor_connection.go — TCP accept integration point
// Related: reactor_peers.go — peer add/remove/lookup
// Related: created_peer_in_range.go — a created peer and a group's range never share an address
// Related: dynamic_peer_as.go — how long a learned AS stands, and the return of another AS
// Related: dynamic_peer_idle.go — the removal of a member whose neighbor does not return

package reactor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/config"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// DynamicGroupConfig holds the configuration for a dynamic peer group.
// Created from a group with `ip dynamic` + `range` during config resolution.
type DynamicGroupConfig struct {
	GroupName string
	Ranges    []netip.Prefix
	MaxPeers  uint32
	Template  map[string]any

	// Settings is the PeerSettings every member of this group is built from.
	//
	// It is the ONLY statement of what a member's session looks like. LocalAS,
	// RouterID and RSClient were fields here as well until 2026-08-13, each one
	// a second copy of a value Settings already held, and a second copy is a
	// value that can disagree with the first.
	Settings *PeerSettings

	// Runtime state.
	ActivePeers atomic.Int32
	// Refusals counts the accepted connections the group could not build a
	// member for, and keeps the last cause (tryCreateDynamicPeerEligible).
	Refusals DynamicPeerRefusals
}

// DynamicPeerRefusals is a dynamic group's record of the members it could not
// build at accept: how many, and the last cause and time. The accept path
// records; a doctor read answers it. Safe for concurrent use.
type DynamicPeerRefusals struct {
	count atomic.Uint64
	last  atomic.Pointer[dynamicPeerRefusal]
}

// dynamicPeerRefusal is the last refusal a DynamicPeerRefusals holds.
type dynamicPeerRefusal struct {
	cause string
	at    time.Time
	fix   string
}

// record counts one refused member and keeps cause as the last one.
func (d *DynamicPeerRefusals) record(cause error, fix string, at time.Time) {
	d.count.Add(1)
	d.last.Store(&dynamicPeerRefusal{cause: cause.Error(), fix: fix, at: at})
}

// Count answers how many members the group refused since it was installed.
func (d *DynamicPeerRefusals) Count() uint64 {
	return d.count.Load()
}

// Last answers the cause and time of the newest refusal, and false when the
// group refused none.
func (d *DynamicPeerRefusals) Last() (cause string, at time.Time, ok bool) {
	last := d.last.Load()
	if last == nil {
		return "", time.Time{}, false
	}
	return last.cause, last.at, true
}

// containsAddr reports whether addr falls within any of the group's ranges.
func (d *DynamicGroupConfig) containsAddr(addr netip.Addr) bool {
	// Prefix membership uses address bits. The caller keeps its transport zone.
	_, held := config.BGPRangeHolding(d.Ranges, addr)
	return held
}

// findDynamicGroup answers the address-only range question used by non-socket
// lifecycle callers. Socket admission MUST use tryCreateDynamicPeerAt instead.
// Must be called with r.mu held (RLock or Lock).
func (r *Reactor) findDynamicGroup(addr netip.Addr) *DynamicGroupConfig {
	return r.findDynamicGroupEligible(addr, func(*PeerSettings) bool { return true })
}

// findDynamicGroupEligible chooses the longest matching remote prefix among
// templates eligible for this admission in the default instance.
// Must be called with r.mu held (RLock or Lock).
func (r *Reactor) findDynamicGroupEligible(addr netip.Addr, eligible func(*PeerSettings) bool) *DynamicGroupConfig {
	return r.findDynamicGroupEligibleInInstance("", addr, eligible)
}

// findDynamicGroupEligibleInInstance chooses the longest matching remote prefix
// among templates eligible for this admission in instance. It never publishes
// or counts a peer. Must be called with r.mu held (RLock or Lock).
func (r *Reactor) findDynamicGroupEligibleInInstance(instance string, addr netip.Addr, eligible func(*PeerSettings) bool) *DynamicGroupConfig {
	var best *DynamicGroupConfig
	bestBits := -1
	for _, dg := range r.dynamicGroupsLocked(instance) {
		if dg.Settings == nil {
			continue
		}
		if !eligible(dg.Settings) {
			continue
		}
		// The match reads address bits and leaves the scoped identity that
		// creates a peer alone.
		prefix, held := config.BGPRangeHolding(dg.Ranges, addr)
		if !held {
			continue
		}
		if prefix.Bits() > bestBits {
			best = dg
			bestBits = prefix.Bits()
		}
	}
	return best
}

// createDynamicPeer creates a new peer from a dynamic group template for the
// given remote address in the template's network instance.
// Must be called with r.mu held (Lock).
func (r *Reactor) createDynamicPeer(dg *DynamicGroupConfig, remoteAddr netip.Addr) (*Peer, error) {
	inst := ""
	if dg != nil && dg.Settings != nil {
		inst = canonicalInstance(dg.Settings.NetworkInstance)
	}
	return r.createDynamicPeerInInstance(inst, dg, remoteAddr)
}

// createDynamicPeerInInstance creates a new peer from a dynamic group template
// in instance for remoteAddr. Returns the created peer or an error if max-peers
// is exceeded. Must be called with r.mu held (Lock).
func (r *Reactor) createDynamicPeerInInstance(instance string, dg *DynamicGroupConfig, remoteAddr netip.Addr) (*Peer, error) {
	if dg.MaxPeers > 0 && dg.ActivePeers.Load() >= int32(dg.MaxPeers) {
		return nil, ErrDynamicMaxPeers
	}
	inst := canonicalInstance(instance)
	if err := r.validateInstanceExistsLocked(inst); err != nil {
		return nil, err
	}

	ps, settingsErr := r.buildDynamicPeerSettings(dg, remoteAddr)
	if settingsErr != nil {
		return nil, settingsErr
	}
	ps.NetworkInstance = inst
	peer := NewPeer(ps)
	peer.builtFrom = dg
	peer.SetClock(r.clock)
	peer.SetDialer(r.dialer)
	peer.SetReactor(r)
	peer.messageCallback = r.messageReceiverForPeer(peer)
	// The RIB's sent routes for a returning address were judged by an older Peer.
	peer.raiseExportPolicyFrom(nextMsgID())

	key := ps.PeerKey()
	r.putPeerInInstanceLocked(inst, key, peer)
	dg.ActivePeers.Add(1)
	// A member whose session never reaches Established has no down to start its
	// idle time, and would keep its place under max-peers for good.
	r.startIdleTimerLocked(peer)

	if r.fwdWeights != nil {
		r.fwdWeights.AddPeer(peer.peerAddrLabel(), totalPrefixMax(ps.PrefixMaximum), len(ps.PrefixMaximum))
	}
	if r.fwdPool != nil {
		r.fwdPool.registerOutgoingPool(fwdKey{instance: inst, peerAddr: key}, 4096)
	}
	if r.rmetrics != nil {
		instLabel := metricInstanceLabel(inst)
		r.rmetrics.peersConfigured.With(instLabel).Set(float64(len(r.peerMapLocked(inst))))
		r.rmetrics.peersAddedTotal.With(instLabel).Inc()
	}

	// The index is keyed on the peer ADDRESS and this peer has one, so it enters
	// it like any other peer: buildDynamicPeerSettings copies the whole
	// template, Bus included, so its group's bus block is already on it.
	// Without this republish delivery finds no edges for it and feeds it to
	// nobody, which is the fail-closed guard reading as a dead session
	// (delivery_graph.go).
	if r.deliveryPublished {
		r.publishDeliveryGraphLocked()
	}

	// The plugin startup barrier, not running: the listener that accepted this
	// connection opens before plugin startup ends, and a member started then
	// can reach Established before the filter plugins its import chain names
	// are connected. Held here, the peer is started by the StartPeers copy, and
	// its inbound socket waits in the peer's inbound slot (acceptOrReject). A
	// held member is named in the log if peer startup was refused.
	if !r.peersStarted && r.peerStartPublication == nil && r.releasedDynamicGroups[ps.GroupName] {
		peer.releasedAfterRefusal = r.peerFamilyDecoders().refusal(peer) == nil
	}
	if r.peersStarted || peer.releasedAfterRefusal {
		peer.StartWithContext(r.ctx)
	} else {
		r.logPeerHeldByRefusalLocked(peer)
	}

	return peer, nil
}

// buildDynamicPeerSettings constructs PeerSettings for a dynamic peer from the
// group template.
//
// INHERITANCE IS THE DEFAULT AND DIVERGENCE IS THE EXCEPTION. The whole template
// is copied, then only the fields below are written. A field-by-field copy stood
// here until 2026-08-13 and it dropped every setting nobody remembered to add to
// it: the group's address families, its ADD-PATH require/refuse sets, its filter
// chains, its MD5 password. Each of those is a silent loss on an established
// session, and none of them fails a build.
//
// TestDynamicPeerInheritsEveryPeerSettingsField (reactor_dynamic_inherit_test.go)
// walks PeerSettings by reflection and refuses a field that is neither inherited
// nor named in its divergence table, so the next field added is inherited or the
// test says why it is not.
func (r *Reactor) buildDynamicPeerSettings(dg *DynamicGroupConfig, remoteAddr netip.Addr) (*PeerSettings, error) {
	tmpl := dg.Settings
	settings := *tmpl
	ps := &settings

	// The divergence set. Every other field arrived above, by inheritance.
	var tb textbuf.Buffer
	ps.Name = tb.Str("dyn-").Addr(remoteAddr).String()
	ps.GroupName = dg.GroupName
	ps.Address = remoteAddr
	// The peer map is keyed on (address, port) and a dynamic peer's remote port
	// is the ephemeral source port of the connection it arrived on, which names
	// no configuration. The canonical port keys every dynamic peer. The
	// template's LocalPort is inherited untouched: it is what the group LISTENS
	// on (peerListenPort, reactor_peers.go), so the member reports the same
	// socket the group accepted it on.
	ps.Port = DefaultBGPPort
	ps.PeerAS = 0                     // RFC 4271 Section 4.2: learned from the peer's OPEN
	ps.Connection = ConnectionPassive // `ip dynamic` requires `connect false`
	ps.IsDynamic = true
	ps.Bus = tmpl.Bus.Clone()
	ps.OwnBus = tmpl.OwnBus.Clone()
	ps.GroupBus = tmpl.GroupBus.Clone()
	ps.BusGroupPath = "/bgp/group/" + dg.GroupName
	ps.BusPath = ps.BusGroupPath + "/peer/" + ps.Name

	// Every prefix map is CLONED, never aliased. Dynamic peers are built one per
	// accepted connection from one template, so a shared map would let a later
	// write on one peer change enforcement for its siblings.
	ps.PrefixFamilies = maps.Clone(tmpl.PrefixFamilies)
	ps.PrefixMaximum = maps.Clone(tmpl.PrefixMaximum)
	ps.PrefixWarning = maps.Clone(tmpl.PrefixWarning)
	ps.PrefixTeardown = maps.Clone(tmpl.PrefixTeardown)
	ps.PrefixIdleTimeout = maps.Clone(tmpl.PrefixIdleTimeout)
	ps.PrefixReconnect = maps.Clone(tmpl.PrefixReconnect)
	ps.PrefixCount = maps.Clone(tmpl.PrefixCount)
	ps.PrefixUpdated = maps.Clone(tmpl.PrefixUpdated)

	// The raw template tree still owns `connection > ttl`, because a group built
	// by a caller that never went through the config parser (a test, the API)
	// carries the block and not the parsed values.
	if dg.Template != nil {
		if connMap, ok := dg.Template["connection"].(map[string]any); ok {
			if ttlMap, ok := connMap["ttl"].(map[string]any); ok {
				outTTL, minTTL, err := parseTTLSettings(dg.GroupName, ttlMap)
				if err != nil {
					return nil, err
				}
				ps.OutTTL = outTTL
				ps.MinTTL = minTTL
			}
		}
	}
	return ps, nil
}

// removeDynamicPeer removes a dynamic peer and decrements the group counter.
// Must be called with r.mu held (Lock). It returns the removal that sends the
// peer's live session, if any, Cease with subcode, then the down with reason
// rpc.ReasonPeerRemoved, and the caller MUST pass it to completeRemovals after
// releasing r.mu (peerRemoval).
func (r *Reactor) removeDynamicPeer(peer *Peer, subcode uint8) peerRemoval {
	settings := peer.Settings()
	inst := canonicalInstance(settings.NetworkInstance)
	key := settings.PeerKey()
	// Same synchronous release as removePeer and the reload-remove path: Stop
	// only cancels a context, so a dynamic peer removed and recreated (the
	// remove/recreate path this function serves) would otherwise race its own
	// stale claim and refuse the new session with Bad BGP Identifier.
	peer.releaseRouterIDClaimWith(inst, r.routerIDsForLocked(inst))
	clearPrefixStaleInInstance(inst, settings.Address.String())
	if peer.health != nil {
		peer.health.stop()
	}
	r.dropPeerInInstanceLocked(inst, key)
	r.releasePeerForwardingLocked(key, peer)
	if r.rmetrics != nil {
		instLabel := metricInstanceLabel(inst)
		r.rmetrics.peersConfigured.With(instLabel).Set(float64(len(r.peerMapLocked(inst))))
		r.rmetrics.peersRemovedTotal.With(instLabel).Inc()
	}

	for _, dg := range r.dynamicGroupsLocked(inst) {
		if dg.GroupName == settings.GroupName {
			dg.ActivePeers.Add(-1)
			break
		}
	}

	// The index drops this peer's edges in completeRemovals, after the down
	// has reached the processes it fed.
	return r.removalLocked(peer, peerStop{peer: peer, subcode: subcode})
}

// dynamicGroupsLoad is what one configuration load says about the dynamic
// groups. A load that read them carries the set, an empty one included, and the
// journaled dynamic step reconciles the population against it. A load that did
// not read them (the BGP plugin's section apply, ReconcilePeersWithJournal,
// when loadPeersFullOrTree has no ReloadFunc or no config path and parses the
// bgp block alone) is dynamicGroupsNotRead, and the step then leaves the group
// set and every dynamic peer as they are.
//
// The zero value is dynamicGroupsNotRead on purpose, and that is a guard: it is
// the one answer that changes nothing, so a caller that forgets to say what it
// read cannot tear down a single dynamic peer. read, not a nil groups slice,
// carries the difference, because an empty set the ReloadFunc returned is how
// the config says "every group is gone".
type dynamicGroupsLoad struct {
	groups []*DynamicGroupConfig
	read   bool
}

// dynamicGroupsNotRead is the answer of a load that read no dynamic group.
var dynamicGroupsNotRead = dynamicGroupsLoad{}

// dynamicGroupsReadAs is the answer of a load that read groups, empty included.
func dynamicGroupsReadAs(groups []*DynamicGroupConfig) dynamicGroupsLoad {
	return dynamicGroupsLoad{groups: groups, read: true}
}

// dynamicSwap is one dynamic peer the step keeps on its running session: next
// is the next template built for the peer's address, with its filter chains
// still unresolved, and apply the copier peerSettingsSwapPlan chose.
type dynamicSwap struct {
	peer  *Peer
	next  *PeerSettings
	apply settingsCopier
}

// reconcileDynamicGroupsJournaled is the reload's dynamic step, the first one
// after the globals in reconcilePeersJournaled (reactor_api.go). A dynamic
// peer's key is the AddrPort it connected from and no configuration names it,
// so the peer diff skips every dynamic peer and this step reconciles them
// instead.
//
// Under r.mu it only plans (planDynamicGroupsLocked) and installs the new group
// set. The removals and the swaps run after r.mu is released: a removal writes
// a NOTIFICATION and emits the removal down (completeRemovals), and a swap is applyHotSwappableSettings, which takes r.mu itself
// and delivers to plugins, and sync.RWMutex is not reentrant. A swap goes
// through the configured peer's copier and ordered delivery, so a dynamic peer
// gains a receive-only binding, a BFD opt-in or a filter chain the way a
// configured peer does (owner, OQ-1 and OQ-2, option A).
//
// The undo rolls back each swap (swapPeerJournaled, journaled in
// dynamicSwapJournal) from the snapshot taken before it, the dyn* template
// pair included (hotSwappableSnapshot), then restores the previous group set
// and recounts. A dynamic peer the step removed is not rebuilt:
// nothing names it, and its next connection is accepted under the restored
// group. A peer built since the step installed groups holds a template of the
// refused configuration, and is removed (removeRefusedMembersLocked).
//
// The previous group set always comes back. A peer `create bgp peer` built in a
// range this step freed is removed by the undo, because the restored range
// contains its address (yieldCreatedPeersLocked). So is one the step meets when
// it installs a configuration that comes back (BeginConfigReturn). Both stay
// removed, also when that step is undone.
func (a *reactorAPIAdapter) reconcileDynamicGroupsJournaled(groups []*DynamicGroupConfig, label string, j configJournal) error {
	r := a.r
	var previous []*DynamicGroupConfig
	// The swaps are journaled in swapped, which names j's transaction, so the
	// whole step stays one entry of j: its undo rolls the swaps back first,
	// then restores the group set.
	inner := &internalJournal{}
	var swapped configJournal = inner
	transactional := false
	if tx, ok := j.(sourcePolicyTransaction); ok {
		txID, deadline := tx.SourcePolicyTransaction()
		swapped = &dynamicSwapJournal{internalJournal: inner, txID: txID, deadline: deadline}
		transactional = txID != ""
	}
	// The created peers the apply removed. An undo leaves them removed, and
	// resolves the dissemination owners without them.
	var yielded []yieldedPeer
	restore := func() error {
		errs := inner.Rollback()
		r.mu.Lock()
		r.installDynamicGroupsLocked(previous)
		stops := r.removeRefusedMembersLocked(groups)
		removals, inPrevious := r.yieldCreatedPeersLocked(previous)
		r.mu.Unlock()
		r.completeRemovals(append(stops, removals...)...)
		reportYieldedPeers(inPrevious)
		if len(inPrevious)+len(yielded) > 0 {
			r.reconcileRunningDisseminationOwners(nil)
		}
		r.publishGTSMKernelState()
		return errors.Join(errs...)
	}
	return j.Record(
		func() error {
			r.mu.Lock()
			previous = r.dynamicGroups
			stops, swaps, err := r.planDynamicGroupsLocked(groups, label, transactional)
			if err != nil {
				r.mu.Unlock()
				return err
			}
			r.installDynamicGroupsLocked(groups)
			var removals []peerRemoval
			removals, yielded = r.yieldCreatedPeersLocked(groups)
			r.mu.Unlock()

			r.completeRemovals(append(stops, removals...)...)
			reportYieldedPeers(yielded)
			// An import decision that falls or rises takes the same
			// transition a configured peer's does (swapPeerJournaled).
			for _, swap := range swaps {
				if err := a.swapPeerJournaled(swap.peer, swap.next, swap.apply, false, swapped); err != nil {
					// Record does not keep the inverse of a failed apply.
					return errors.Join(fmt.Errorf("swap dynamic peer %s: %w", swap.peer.addrString, err), restore())
				}
			}
			return nil
		},
		restore,
	)
}

// removeRefusedMembersLocked removes every dynamic peer built from a group of
// refused, the set a rolled back load had installed, and returns their removals.
// Such a peer connected while the load was in force, and would otherwise judge
// routes by the refused template for as long as it lives. A peer the load kept
// was built from an earlier set and stays. The neighbor's next connection is
// accepted under the restored group.
//
// RFC 4486 Section 4: "If a BGP speaker decides to administratively reset the peering with a neighbor due to a configuration change other than the ones described above, then the speaker SHOULD send a NOTIFICATION message with the Error Code Cease and the Error Subcode "Other Configuration Change"."
//
// The caller MUST hold r.mu for writing. It MUST have installed the restored set
// first, whose recount holds the peers removeDynamicPeer then takes off, and MUST
// pass the result to completeRemovals after releasing r.mu.
func (r *Reactor) removeRefusedMembersLocked(refused []*DynamicGroupConfig) []peerRemoval {
	var built []*Peer
	for _, peer := range r.peers {
		if peer.builtFrom == nil {
			continue
		}
		if !slices.Contains(refused, peer.builtFrom) {
			continue
		}
		if slices.Contains(r.dynamicGroups, peer.builtFrom) {
			continue // The restored set holds this very group.
		}
		built = append(built, peer)
	}
	stops := make([]peerRemoval, 0, len(built))
	for _, peer := range built {
		settings := peer.Settings()
		reactorLogger().Info("dynamic peer removed: the configuration it was built from was rolled back",
			"peer", settings.Address, "group", settings.GroupName)
		stops = append(stops, r.removeDynamicPeer(peer, message.NotifyCeaseOtherConfigChange))
	}
	return stops
}

// dynamicSwapJournal journals the swaps of one dynamic step, and names the
// config transaction of the journal the step is recorded in, if any, so an
// import transition there takes its transaction-bound route.
type dynamicSwapJournal struct {
	*internalJournal
	txID     string
	deadline time.Time
}

// SourcePolicyTransaction names the outer journal's transaction.
func (j *dynamicSwapJournal) SourcePolicyTransaction() (string, time.Time) { return j.txID, j.deadline }

// planDynamicGroupsLocked decides, for every dynamic peer, what the next group
// set does to it: remove it (its group is gone, or no range covers it any more:
// Cease subcode 3), restart it (peerSettingsSwapPlan names a field its session
// cannot take: Cease subcode 6), swap it in place, or leave it alone. It removes
// the peers it must from r.peers and returns their stops and the swaps, for the
// caller to run with r.mu released.
//
// The plan compares what buildDynamicPeerSettings PRODUCES for the peer's
// address from the old and the next template, never the running peer's own
// settings: resolveDynamicPeerSettings rewrote PeerAS and the filter chains at
// establishment, so the running peer differs from every template, including the
// one it was built from. A wider range or a raised max-peers changes the group
// and nothing the peer holds, so neither reaches the plan.
//
// Each swap is judged first (refuseImportSwapEarly, transactional naming
// whether the step belongs to a config transaction): a refused import
// transition fails the plan before any peer is removed, so nothing is torn
// down for a step that cannot apply. A range over the address of a created peer
// fails it the same way (refuseRangesOverCreatedPeersLocked), in the critical
// section that installs the groups, so no creation slips in between. It does
// not fail a configuration that comes back: the caller removes that peer.
//
// The caller MUST hold r.mu for writing, and the old groups MUST still be
// installed: removeDynamicPeer decrements the counter of the group it finds.
func (r *Reactor) planDynamicGroupsLocked(groups []*DynamicGroupConfig, label string, transactional bool) ([]peerRemoval, []dynamicSwap, error) {
	if err := r.refuseRangesOverCreatedPeersLocked(groups); err != nil {
		return nil, nil, err
	}
	nextByName := make(map[string]*DynamicGroupConfig, len(groups))
	for _, g := range groups {
		nextByName[g.GroupName] = g
	}
	oldByName := make(map[string]*DynamicGroupConfig, len(r.dynamicGroups))
	for _, g := range r.dynamicGroups {
		oldByName[g.GroupName] = g
	}

	var removed, restarted []*Peer
	var swaps []dynamicSwap
	for _, peer := range r.peers {
		settings := peer.Settings()
		if !settings.IsDynamic {
			continue
		}
		next, kept := nextByName[settings.GroupName]
		if !kept {
			removed = append(removed, peer)
			continue
		}
		if !next.containsAddr(settings.Address) {
			removed = append(removed, peer)
			continue
		}
		oldBuilt, nextBuilt, reason := r.dynamicTemplatePair(oldByName[settings.GroupName], next, settings.Address)
		if reason == "" && peerSettingsEqual(oldBuilt, nextBuilt) {
			continue
		}
		var apply settingsCopier
		if reason == "" {
			apply, reason = peerSettingsSwapPlan(oldBuilt, nextBuilt, peer.currentSession())
		}
		if reason != "" {
			if !r.peersStarted && !peer.releasedAfterRefusal {
				// This member is still waiting for its first start;
				// update its pre-start settings in place so a held inbound
				// connection survives post-startup declaration resolution.
				swaps = append(swaps, dynamicSwap{
					peer: peer,
					next: nextBuilt,
					apply: func(dst, src *PeerSettings) {
						*dst = *src
					},
				})
				continue
			}
			reactorLogger().Info("dynamic peer restart required", "phase", label,
				"peer", settings.Address, "group", settings.GroupName, "changed", reason)
			restarted = append(restarted, peer)
			continue
		}
		swaps = append(swaps, dynamicSwap{peer: peer, next: nextBuilt, apply: apply})
	}
	var refused error
	for _, swap := range swaps {
		if err := swap.peer.refuseImportSwapEarly(swap.next, swap.apply, transactional); err != nil {
			refused = errors.Join(refused, fmt.Errorf("swap dynamic peer %s: %w", swap.peer.addrString, err))
		}
	}
	if refused != nil {
		return nil, nil, refused
	}

	// RFC 4486 Section 4: a peer the config no longer accepts is told "Peer
	// De-configured", a restarted one "Other Configuration Change".
	stops := make([]peerRemoval, 0, len(removed)+len(restarted))
	for _, peer := range removed {
		stops = append(stops, r.removeDynamicPeer(peer, message.NotifyCeasePeerDeconfigured))
	}
	for _, peer := range restarted {
		stops = append(stops, r.removeDynamicPeer(peer, message.NotifyCeaseOtherConfigChange))
	}
	return stops, swaps, nil
}

// dynamicTemplateUnbuildable is the restart reason for a dynamic peer whose old
// group is gone or whose template no longer builds.
const dynamicTemplateUnbuildable = "group template"

// dynamicTemplatePair builds the settings a dynamic peer at addr gets from the
// old and from the next template. It fails closed: an absent old group or a
// template that no longer builds is a restart reason, so the next connection is
// accepted under settings actually derived from the new configuration.
func (r *Reactor) dynamicTemplatePair(old, next *DynamicGroupConfig, addr netip.Addr) (*PeerSettings, *PeerSettings, string) {
	if old == nil {
		return nil, nil, dynamicTemplateUnbuildable
	}
	oldBuilt, err := r.buildDynamicPeerSettings(old, addr)
	if err != nil {
		return nil, nil, dynamicTemplateUnbuildable
	}
	nextBuilt, err := r.buildDynamicPeerSettings(next, addr)
	if err != nil {
		return nil, nil, dynamicTemplateUnbuildable
	}
	return oldBuilt, nextBuilt, ""
}

// tryCreateDynamicPeer provides address-only creation for non-socket lifecycle
// callers testing startup, stop and range identity. It shares selection and
// publication with socket admission; TCP handlers MUST use tryCreateDynamicPeerAt.
// Thread-safe: acquires r.mu internally through tryCreateDynamicPeerEligible.
func (r *Reactor) tryCreateDynamicPeer(addr netip.Addr) *Peer {
	return r.tryCreateDynamicPeerEligible(addr, func(*PeerSettings) bool { return true })
}

// tryCreateDynamicPeerAt admits a new or existing dynamic member only on its
// configured local address or wildcard bind, and its listen port. The caller
// MUST supply the actual accepted socket's local endpoint, never its remote
// ephemeral source port.
// Thread-safe: acquires r.mu internally through tryCreateDynamicPeerEligible.
func (r *Reactor) tryCreateDynamicPeerAt(addr netip.Addr, local netip.AddrPort) *Peer {
	return r.tryCreateDynamicPeerAtInInstance("", addr, local)
}

// tryCreateDynamicPeerAtInInstance admits a new or existing dynamic member in
// instance only on its configured local address or wildcard bind, and its
// listen port. The caller MUST supply the actual accepted socket's local
// endpoint, never its remote ephemeral source port.
// Thread-safe: acquires r.mu internally through tryCreateDynamicPeerEligibleInInstance.
func (r *Reactor) tryCreateDynamicPeerAtInInstance(instance string, addr netip.Addr, local netip.AddrPort) *Peer {
	if !local.IsValid() {
		return nil
	}
	return r.tryCreateDynamicPeerEligibleInInstance(instance, addr, func(settings *PeerSettings) bool {
		// A mapped IPv4 wildcard has the same bind semantics as its canonical
		// address. Normalize this comparison, never the template declaration.
		localAddress := settings.LocalAddress.Unmap()
		if localAddress.IsValid() {
			if !localAddress.IsUnspecified() {
				if r.sameTransportAddress(localAddress, local.Addr()) != transportAddressSame {
					return false
				}
			}
		}
		return r.dynamicPeerAcceptsPort(settings, local.Port())
	})
}

// dynamicPeerAcceptsPort checks the socket that can serve these settings. An
// auto-local template with a default port shares the actual global listener,
// including the port assigned to a ListenAddr ending in :0. An explicit local
// address or custom port keeps peerListenPort's configured socket identity.
// A global listener without a valid TCP bound endpoint refuses admission.
// The caller MUST hold r.mu; tryCreateDynamicPeerEligible supplies that hold.
func (r *Reactor) dynamicPeerAcceptsPort(settings *PeerSettings, port uint16) bool {
	if settings.LocalAddress.IsValid() {
		return r.peerListenPort(settings) == int(port)
	}
	if settings.LocalPort != 0 {
		if settings.LocalPort != DefaultBGPPort {
			return r.peerListenPort(settings) == int(port)
		}
	}
	if r.listener == nil {
		return r.peerListenPort(settings) == int(port)
	}
	bound, ok := unwrapTCPAddr(r.listener.Addr())
	if !ok {
		return false
	}
	endpoint := bound.AddrPort()
	if !endpoint.IsValid() {
		return false
	}
	return endpoint.Port() == port
}

// tryCreateDynamicPeerEligible admits a member (admitDynamicPeer). When it
// created one that asks for GTSM, it publishes the member's kernel state before
// it returns. The caller hands the connection to the session after that, so the
// route and the ICMP rules are in place before the session sends its OPEN. The
// wait for the kernel is on the goroutine of this one connection
// (Listener.acceptLoop starts one for each), so no other neighbor waits.
// A nil result means no member is admitted; the socket caller MUST close it.
// Thread-safe: acquires r.mu internally. The caller MUST NOT hold it.
func (r *Reactor) tryCreateDynamicPeerEligible(addr netip.Addr, eligible func(*PeerSettings) bool) *Peer {
	return r.tryCreateDynamicPeerEligibleInInstance("", addr, eligible)
}

func (r *Reactor) tryCreateDynamicPeerEligibleInInstance(instance string, addr netip.Addr, eligible func(*PeerSettings) bool) *Peer {
	peer, created := r.admitDynamicPeerInInstance(instance, addr, eligible)
	if created {
		// RFC 5082 Section 3
		r.publishGTSMForPeer(peer.Settings())
	}
	return peer
}

// admitDynamicPeerInInstance applies one admission decision in instance to both
// the locked existing-member recheck and candidate selection before
// publication. It also reports whether it created the peer it returns. A nil
// peer means no member is admitted. Thread-safe: acquires r.mu internally.
func (r *Reactor) admitDynamicPeerInInstance(instance string, addr netip.Addr, eligible func(*PeerSettings) bool) (*Peer, bool) {
	inst := canonicalInstance(instance)
	r.mu.Lock()
	defer r.mu.Unlock()

	// Re-check: another goroutine may have created this peer concurrently.
	if peer, exists := r.findPeerByAddrInInstance(inst, addr); exists {
		settings := peer.Settings()
		if settings.IsDynamic {
			if !eligible(settings) {
				return nil, false
			}
			// Re-arm any active idle timer under r.mu so a previously armed
			// timer that already fired fails peer.idleTimer != fired in
			// idleTimeEndedLocked while this connection is handed to
			// acceptConnection.
			if peer.idleTimer != nil {
				r.startIdleTimerLocked(peer)
			}
		}
		return peer, false
	}

	if r.stopping {
		return nil, false
	}

	if r.replacementForInInstanceLocked(inst, addr) != nil {
		return nil, false
	}

	dg := r.findDynamicGroupEligibleInInstance(inst, addr, eligible)
	if dg == nil {
		return nil, false
	}

	peer, err := r.createDynamicPeerInInstance(inst, dg, addr)
	// refuse-by-default: guards routeInbound -- no member is admitted, so the connection is closed, and the cause is logged and kept for doctor
	if err != nil {
		// The caller closes this member's connection. Keep the cause and
		// fix on the group so doctor can explain the refusal.
		fix := dynamicPeerRefusalFix(dg, err)
		dg.Refusals.record(err, fix, r.clock.Now())
		reactorLogger().Error("dynamic peer refused: its group could not build the session, the connection is closed",
			"addr", addr, "group", dg.GroupName, "network-instance", metricInstanceLabel(inst), "error", err,
			"code", CodeDoctorBGPDynamicPeerRefused,
			"fix", fix)
		return nil, false
	}

	reactorLogger().Info("dynamic peer created", "addr", addr, "group", dg.GroupName, "network-instance", metricInstanceLabel(inst))
	return peer, true
}

// SetDynamicGroups installs the reactor's dynamic group configs at load.
func (r *Reactor) SetDynamicGroups(groups []*DynamicGroupConfig) {
	r.mu.Lock()
	r.installDynamicGroupsLocked(groups)
	r.mu.Unlock()
}

// installDynamicGroupsLocked installs groups in the default instance.
func (r *Reactor) installDynamicGroupsLocked(groups []*DynamicGroupConfig) {
	r.installDynamicGroupsInInstanceLocked("", groups)
}

// installDynamicGroupsInInstanceLocked makes groups the dynamic group set of
// instance, recounts each group's ActivePeers from instance's peers, and opens
// a listener for a group that has none. The caller MUST hold r.mu for writing.
func (r *Reactor) installDynamicGroupsInInstanceLocked(instance string, groups []*DynamicGroupConfig) {
	inst := canonicalInstance(instance)
	for _, g := range groups {
		if g != nil && g.Settings != nil && canonicalInstance(g.Settings.NetworkInstance) != inst {
			g.Settings.NetworkInstance = inst
		}
	}
	r.setDynamicGroupsLocked(inst, groups)
	r.pruneBindFailuresInInstance(inst)
	for _, g := range groups {
		g.ActivePeers.Store(0)
	}
	for _, peer := range r.peerMapLocked(inst) {
		settings := peer.Settings()
		if !settings.IsDynamic {
			continue
		}
		for _, g := range groups {
			if g.GroupName == settings.GroupName {
				g.ActivePeers.Add(1)
				break
			}
		}
	}

	if !r.running || r.stopping {
		return
	}
	for _, dg := range groups {
		s := dg.Settings
		if s == nil || !s.LocalAddress.IsValid() || !s.Connection.IsPassive() {
			continue
		}
		// The reload that added the group is applied, so a listener that does
		// not start is logged, not refused: the refusal names the group, the
		// address and port, the cause and the fix (logListenRefusal).
		if err := r.startListenerForAddressPortInInstance(inst, s.LocalAddress, r.peerListenPort(s)); err != nil {
			logListenRefusal(err)
		}
	}
	r.stopUnclaimedListenersInInstanceLocked(inst)
}

func (r *Reactor) stopUnclaimedListenersInInstanceLocked(inst string) {
	listeners := r.listenerMapLocked(inst)
	for lkey, listener := range listeners {
		if listener == nil {
			continue
		}
		port, err := listenerPortFromKeyOrAddr(lkey, listener)
		if err != nil {
			continue
		}
		binding := newListenerBinding(netip.Addr{}, port, listener).withStoredDeclaration(lkey)
		claimants, _, known := r.listenerClaimantsForBindingInInstance(inst, binding)
		if !known {
			continue
		}
		if claimants != 0 {
			continue
		}
		listener.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = listener.Wait(waitCtx)
		cancel()
		delete(listeners, lkey)
	}
}

func listenerPortFromKeyOrAddr(lkey string, listener *Listener) (int, error) {
	if listener != nil {
		if bound, ok := unwrapTCPAddr(listener.Addr()); ok && bound != nil && bound.Port > 0 {
			return bound.Port, nil
		}
	}
	_, portStr, err := net.SplitHostPort(lkey)
	if err != nil {
		return 0, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return 0, err
	}
	return port, nil
}

// resolveDynamicPeerSettings sets PeerAS from the OPEN message and resolves
// config variables ($remote_as, $remote_ip) in the filter chains, compiling a
// chain whose member a variable named (resolveDynamicPolicy). Called in the
// Established callback before sendInitialRoutes. Idempotent: it resolves from
// the unresolved template pair (dynImportPolicy, dynExportPolicy) that NewPeer
// captured and a reload's dynamic swap replaces.
func (p *Peer) resolveDynamicPeerSettings(session *Session) {
	session.mu.RLock()
	open := session.peerOpen
	session.mu.RUnlock()
	if open == nil {
		return
	}

	// RFC 6793 Section 4.1: the peer's AS is the Four-octet AS capability value when both
	// ends advertise the capability, else the two-octet My AS (openAdvertisedAS, peer.go).
	// The session's own settings decide which: they are the ones validateOpenPeerAS and
	// negotiateWith judged this OPEN by, so $remote_as names the AS the session accepted.
	// open.ASN4 is never set on a received OPEN (UnpackOpen leaves it zero), which is why
	// this reads the capability out of the optional parameters instead.
	remoteAS := openAdvertisedAS(open, !session.settings.DisableASN4)

	// Address and LocalAS are set at construction and never mutated, which is the contract
	// on Peer.Settings (peer.go), so they are read without the lock.
	remoteIP := p.settings.Address.String()
	localAS := p.settings.LocalAS

	// The template pair has two writers: this function's reads, and a reload's
	// dynamic swap, which writes it from the config-reload goroutine
	// (applyHotSwappableSettings). Both touch it under p.mu only. resolveFilterVars
	// allocates, so it runs with the lock released, and the publish then checks
	// that the pair it resolved is still the installed one. A swap that landed in
	// between bumped dynGeneration, and the chains resolved from the replaced pair
	// are dropped and resolved again from the new one: a resolution never
	// publishes chains built from a template a swap already replaced.
	//
	// The loop ends on the first pass no swap interleaves with. Reloads are
	// serialized, and each retry needs a whole reload's dynamic step to write the
	// pair inside one resolveFilterVars call, so it is bounded by the reloads an
	// operator issues during one establishment.
	facts := p.dynamicSessionFacts(remoteAS)
	for {
		read := p.readDynamicTemplate()
		read.connectionID = session.connectionID
		newImport := resolveDynamicPolicy(read.importTemplate, facts, localAS, remoteIP, "import")
		newExport := resolveDynamicPolicy(read.exportTemplate, facts, localAS, remoteIP, "export")
		if p.publishDynamicResolution(read, remoteAS, newImport, newExport) {
			break
		}
	}

	// refreshForwardFacts runs AFTER releasing p.mu because it re-acquires
	// p.mu.RLock (peer_forward_facts.go) and RWMutex is not reentrant.
	p.refreshForwardFacts()
}

// dynamicTemplateRead is one read of a dynamic peer's unresolved template
// pair, with the generation it was read at (Peer.readDynamicTemplate).
type dynamicTemplateRead struct {
	generation     uint64
	importTemplate filterapi.Policy
	exportTemplate filterapi.Policy
	// connectionID is the session whose OPEN the chains are resolved for
	// (Peer.peerASConnection). resolveDynamicPeerSettings sets it on the read.
	connectionID uint64
}

// readDynamicTemplate reads the template pair and its generation under p.mu.
// The caller resolves it with the lock released and hands the result to
// publishDynamicResolution with this read.
func (p *Peer) readDynamicTemplate() *dynamicTemplateRead {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return &dynamicTemplateRead{
		generation:     p.dynGeneration,
		importTemplate: p.dynImportPolicy,
		exportTemplate: p.dynExportPolicy,
	}
}

// dynamicSessionFacts answers the peer's session facts with remoteAS, the AS
// its OPEN carried, under p.mu: the facts a session condition of an inserted
// member is judged on (resolveDynamicPolicy).
func (p *Peer) dynamicSessionFacts(remoteAS uint32) filterapi.PeerFilterInfo {
	p.mu.RLock()
	defer p.mu.RUnlock()
	facts := p.settings.SessionFacts(remoteAS)
	facts.PeerOwner = p.sourceOwner
	facts.ConnectionID = connectionIDOf(p.session)
	return facts
}

// publishDynamicResolution publishes the AS learned from the OPEN and the
// chains resolved from read, and reports whether it did. It publishes nothing
// and returns false when a swap replaced the template pair since read
// (writeDynamicTemplateLocked bumps dynGeneration): those chains were built
// from a template the operator no longer has, and the caller resolves again.
//
// The fields are written under p.mu so cross-goroutine readers (the
// routerid_unique.go identifier claim, PeerInfo builders, API/plugin Settings
// snapshots, filter getters) observe consistent values via the
// PeerAS()/ImportPolicy()/ExportPolicy() accessors, never a torn policy value
// or an unsynchronized PeerAS.
func (p *Peer) publishDynamicResolution(read *dynamicTemplateRead, remoteAS uint32, newImport, newExport filterapi.Policy) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dynGeneration != read.generation {
		return false
	}
	p.settings.PeerAS = remoteAS
	p.resolvedPeerAS.Store(remoteAS)
	p.peerASConnection = read.connectionID
	p.settings.ImportPolicy = newImport
	if !p.settings.ExportPolicy.SameDecisions(newExport) {
		// RFC 2918 Section 4
		p.noteExportPolicyChangeLocked()
	}
	p.settings.ExportPolicy = newExport
	return true
}

// writeDynamicTemplateLocked is the dynamic half of a swap's write section
// (applyHotSwappableSettings): it installs next's unresolved filter chains as
// the peer's template pair, bumps dynGeneration so a resolution racing it starts
// again (resolveDynamicPeerSettings), and, when the peer has learned its AS,
// resolves the chains the copier just wrote against that AS.
//
// The AS is read here, under the write lock, and never at plan time: a peer
// that established between the plan and this write would otherwise keep
// unresolved chains. A peer that has not learned its AS keeps them unresolved,
// the state createDynamicPeer leaves, and its establishment resolves them from
// the new pair. Between two sessions the AS is the last one learned, because the
// chains still judge the paths Graceful Restart retains for that peer; a peer of
// another AS starts again from the new pair (dropDepartedAS). This runs on the
// reload goroutine, not a hot path, so the
// allocation and the per-peer chain compile (resolveDynamicPolicy) under p.mu
// are accepted.
//
// The caller MUST hold p.mu for writing, and MUST have run the copier onto
// p.settings first.
func (p *Peer) writeDynamicTemplateLocked(next *PeerSettings) {
	p.dynImportPolicy = next.ImportPolicy
	p.dynExportPolicy = next.ExportPolicy
	p.dynGeneration++
	remoteAS := p.settings.PeerAS
	if remoteAS == 0 {
		return
	}
	localAS := p.settings.LocalAS
	remoteIP := p.settings.Address.String()
	facts := p.settings.SessionFacts(remoteAS)
	facts.PeerOwner = p.sourceOwner
	facts.ConnectionID = connectionIDOf(p.session)
	p.settings.ImportPolicy = resolveDynamicPolicy(next.ImportPolicy, facts, localAS, remoteIP, "import")
	p.settings.ExportPolicy = resolveDynamicPolicy(next.ExportPolicy, facts, localAS, remoteIP, "export")
}

// resolveDynamicPolicy answers a dynamic peer's chain from its group's
// template: the variables in its refs resolved (resolveFilterVars), then,
// when a member named its instance through a variable or a plugin inserted a
// member under a session condition, judged and compiled over the resolved
// refs for the peer's facts (Policy.CompileResolved), since only now are the
// instance and the peer's AS known. A resolved name the config does not define answers the
// fail-closed policy CompileResolved returns, logged with the peer: the peer
// rejects every route in that direction until a reload defines the name, as
// a plugin filter answering an unknown name rejected it.
func resolveDynamicPolicy(template filterapi.Policy, facts filterapi.PeerFilterInfo, localAS uint32, remoteIP, direction string) filterapi.Policy {
	resolved := template.WithBoundFilters(resolveFilterVars(template.Filters(), localAS, facts.PeerAS, remoteIP), template.Bindings())
	compiled, err := resolved.CompileResolved(facts)
	if err != nil {
		reactorLogger().Error("dynamic peer filter chain names no usable filter; rejecting every route",
			"code", codeDoctorBGPFilterNotCompiled, "fix", exampleShowDoctor,
			"peer", remoteIP, "direction", direction, "error", err)
	}
	return compiled
}

// resolveFilterVars replaces $remote_as, $local_as, $remote_ip in filter names.
// Inline in reactor to avoid an import cycle with bgp/config.
func resolveFilterVars(filters []routepolicy.Ref, localAS, remoteAS uint32, remoteIP string) []routepolicy.Ref {
	if len(filters) == 0 {
		return filters
	}
	hasVar := false
	for _, f := range filters {
		if strings.ContainsRune(f.Name, '$') {
			hasVar = true
			break
		}
	}
	if !hasVar {
		return filters
	}
	las := textbuf.StringUint32(localAS)
	ras := textbuf.StringUint32(remoteAS)
	resolved := make([]routepolicy.Ref, len(filters))
	for i, f := range filters {
		if !strings.ContainsRune(f.Name, '$') {
			resolved[i] = f
			continue
		}
		name := strings.ReplaceAll(f.Name, "$remote_as", ras)
		name = strings.ReplaceAll(name, "$local_as", las)
		name = strings.ReplaceAll(name, "$remote_ip", remoteIP)
		resolved[i] = f
		resolved[i].Name = name
	}
	return resolved
}

// ErrDynamicMaxPeers is returned when a dynamic group has reached its max-peers limit.
var ErrDynamicMaxPeers = errDynamicMaxPeers{}

type errDynamicMaxPeers struct{}

func (errDynamicMaxPeers) Error() string { return "dynamic group max-peers exceeded" }
