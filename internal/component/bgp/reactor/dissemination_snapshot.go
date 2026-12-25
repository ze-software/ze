// Design: docs/architecture/api/architecture.md -- final selected owner fence.
// Related: peer_forward_facts.go -- immutable session-bound publication.
package reactor

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
)

// SelectedDisseminationRole is the opaque declaration contract read by the
// selected-output API and its configuration validator, not an implementation.
const SelectedDisseminationRole = "bgp-selected-output"

// disseminationSnapshot belongs to one exact peer and session publication.
// A final writer compares its pointer with the current forward-facts pointer's
// snapshot; a reload or reconnect cannot authorize work admitted beforehand.
// Its fields and the configured owner are immutable after construction.
type disseminationSnapshot struct {
	peer           *Peer
	session        *Session
	owner          pluginserver.DisseminationOwner
	ribFromDisable bool
	ribToDisable   bool
	err            error
}

// reloadSettingsSnapshot compares runtime candidates with the same live owner
// authority, rather than the unresolved owner the pure builder started with.
// An actual owner or owner-class change remains a restart-scoped difference.
func (p *Peer) reloadSettingsSnapshot() *PeerSettings {
	settings := p.settingsSnapshot()
	if owner := p.selectedOwnerSnapshot(); owner != nil {
		settings.DisseminationOwner = owner.owner
	}
	return settings
}

func (p *Peer) selectedOwnerSnapshot() *disseminationSnapshot {
	facts := p.forwardFacts()
	if facts == nil {
		return nil
	}
	return facts.dissemination
}

// ExportKind checks authenticated lifetime and this exact publication's owner.
// It allocates no authority, takes no locks and never consults process manager.
func (snapshot *disseminationSnapshot) ExportKind(owner plugin.SelectedOwner, received bool) (filterapi.ExportKind, error) {
	if snapshot == nil {
		return filterapi.ExportUnknown, errors.New("select-routes: destination has no live dissemination snapshot")
	}
	if snapshot.err != nil {
		return filterapi.ExportUnknown, snapshot.err
	}
	if err := owner.Current(); err != nil {
		return filterapi.ExportUnknown, err
	}
	key, named := owner.Sender().Issuer()
	if !named {
		return filterapi.ExportUnknown, errors.New("select-routes: caller is not a configured process")
	}
	if !snapshot.owner.IsSet() {
		return filterapi.ExportUnknown, errors.New("select-routes: destination has no eligible configured dissemination owner; complete its bus filter grants")
	}
	// The configured owner is a name alone, until spec-vrf-4e-1, Phase 13.
	if key != processKey(snapshot.owner.Name()) {
		return filterapi.ExportUnknown, fmt.Errorf("select-routes: destination belongs to process %q, not %q; reconcile through its configured owner", snapshot.owner.Name(), key.Name())
	}
	if snapshot.owner.Explicit() || !received {
		return filterapi.ExportExplicit, nil
	}
	return filterapi.ExportOrdinaryLearned, nil
}

// buildDisseminationSnapshot runs only at forwarding lifecycle boundaries,
// outside peer/reactor locks. The exact destination settings snapshot prevents
// a same-address sibling from supplying send or lifecycle authority.
func (p *Peer) buildDisseminationSnapshot(session *Session, settings *PeerSettings) *disseminationSnapshot {
	snapshot := &disseminationSnapshot{peer: p, session: session}
	if p.reactor == nil {
		snapshot.err = errors.New("select-routes: reactor is unavailable")
		return snapshot
	}
	if p.reactor.api == nil {
		snapshot.err = errors.New("select-routes: plugin server is unavailable")
		return snapshot
	}
	var ribState pluginserver.PeerRIBState
	snapshot.owner, ribState, snapshot.err = p.reactor.api.ResolveDisseminationOwnerWithRIB(p.disseminationDestination(settings), SelectedDisseminationRole)
	if snapshot.err != nil {
		return snapshot
	}
	snapshot.ribFromDisable = ribState.FromDisabled
	snapshot.ribToDisable = ribState.ToDisabled
	previous := p.selectedOwnerSnapshot()
	if previous == nil {
		return snapshot
	}
	if previous.err != nil {
		return snapshot
	}
	if previous.peer != p {
		return snapshot
	}
	if previous.session != session {
		return snapshot
	}
	if previous.owner != snapshot.owner {
		return snapshot
	}
	if previous.ribFromDisable != snapshot.ribFromDisable {
		return snapshot
	}
	if previous.ribToDisable != snapshot.ribToDisable {
		return snapshot
	}
	// Successful resolution has rechecked every required grant. Unrelated
	// next-hop or interface facts do not change this authority publication.
	return previous
}

// disseminationDestination is the node a session with settings is resolved as.
// For a peer whose settings are the published ones it equals
// Reactor.publishedDeliveryPeerLocked's node, so every session of one input
// generation reads the one role graph the plugin server compiled over the
// published set instead of compiling its own. Caller MUST NOT hold r.mu.
func (p *Peer) disseminationDestination(settings *PeerSettings) pluginserver.DeliveryPeer {
	peer := deliveryPeerFromSettings(settings)
	p.reactor.applyCreatedPeerMeta(&peer, settings.Address)
	return peer
}

// resolveDisseminationSettings runs before any reload mutation, so a changed
// authenticated declaration reaches the existing settings restart decision.
func (r *Reactor) resolveDisseminationSettings(peers []*PeerSettings, groups dynamicGroupsLoad) error {
	_, err := r.resolveDisseminationSettingsWithRIB(peers, groups)
	return err
}

// resolveDisseminationSettingsWithRIB resolves DisseminationOwner and compiled
// PeerRIBState over one complete node set: candidate peers, kept runtime-created
// peers, and dynamic group templates.
func (r *Reactor) resolveDisseminationSettingsWithRIB(peers []*PeerSettings, groups dynamicGroupsLoad) (map[netip.AddrPort]pluginserver.PeerRIBState, error) {
	if r.api == nil {
		return map[netip.AddrPort]pluginserver.PeerRIBState{}, nil
	}
	declaredAddrs := make(map[netip.Addr]struct{}, len(peers))
	for _, p := range peers {
		if p != nil && p.Address.IsValid() {
			declaredAddrs[p.Address.Unmap()] = struct{}{}
		}
	}
	groupSettings := groups.groups
	r.mu.RLock()
	if !groups.read {
		// A section-only apply leaves these templates installed. Read them
		// under r.mu, then resolve declarations after releasing it: the cold
		// resolver takes process-manager locks.
		groupSettings = append([]*DynamicGroupConfig(nil), r.dynamicGroups...)
	}
	created := maps.Clone(r.createdPeers)
	metaMap := maps.Clone(r.createdPeerMeta)
	var keptCreated []*PeerSettings
	for addr := range r.createdPeers {
		if _, declared := declaredAddrs[addr]; declared {
			continue
		}
		if running, ok := r.findPeerByAddr(addr); ok {
			keptCreated = append(keptCreated, running.settingsSnapshot())
		}
	}
	r.mu.RUnlock()

	settings := make([]*PeerSettings, 0, len(peers)+len(keptCreated)+len(groupSettings))
	settings = append(settings, peers...)
	settings = append(settings, keptCreated...)
	delivery := DisseminationPeersFromSettings(settings)
	for i, peer := range settings {
		if peer != nil {
			applyCreatedPeerMetaMap(&delivery[i], peer.Address, created, metaMap)
		}
	}
	groupStart := len(settings)
	for _, group := range groupSettings {
		node, ok := dynamicGroupDeliveryPeer(group, false)
		if !ok {
			continue
		}
		candidate := *group.Settings
		settings = append(settings, &candidate)
		delivery = append(delivery, node)
	}
	owners, ribStates, err := r.api.ResolveDisseminationOwnersWithRIB(bgpevents.Namespace, SelectedDisseminationRole, delivery)
	if err != nil {
		return nil, err
	}
	peerRIB := make(map[netip.AddrPort]pluginserver.PeerRIBState, len(peers)+len(keptCreated))
	for i, peer := range settings {
		peer.DisseminationOwner = owners[delivery[i].Addr]
		if i < groupStart && peer != nil {
			peerRIB[peer.PeerKey()] = ribStates[delivery[i].Addr]
		}
	}
	if groups.read {
		groupIdx := groupStart
		for _, group := range groupSettings {
			if group == nil {
				continue
			}
			if group.Settings == nil {
				continue
			}
			group.Settings.DisseminationOwner = settings[groupIdx].DisseminationOwner
			groupIdx++
		}
	}
	return peerRIB, nil
}

// previewDeliveryPeers constructs the candidate DeliveryPeer slice for
// PreviewDeliveryGraph over the same node set as publishDeliveryGraphLocked:
// candidate peers, kept runtime-created peers, and source-only dynamic group
// templates.
func (r *Reactor) previewDeliveryPeers(newPeers []*PeerSettings, groups dynamicGroupsLoad) []pluginserver.DeliveryPeer {
	declaredAddrs := make(map[netip.Addr]struct{}, len(newPeers))
	for _, p := range newPeers {
		if p != nil && p.Address.IsValid() {
			declaredAddrs[p.Address.Unmap()] = struct{}{}
		}
	}
	groupSettings := groups.groups
	r.mu.RLock()
	if !groups.read {
		groupSettings = append([]*DynamicGroupConfig(nil), r.dynamicGroups...)
	}
	created := maps.Clone(r.createdPeers)
	metaMap := maps.Clone(r.createdPeerMeta)
	var keptCreated []pluginserver.DeliveryPeer
	for addr := range r.createdPeers {
		if _, declared := declaredAddrs[addr]; declared {
			continue
		}
		if running, ok := r.findPeerByAddr(addr); ok {
			dp := deliveryPeerFromSettingsWithAS(running.settingsSnapshot(), running.resolvedPeerAS.Load())
			applyCreatedPeerMetaMap(&dp, running.settings.Address, created, metaMap)
			keptCreated = append(keptCreated, dp)
		}
	}
	r.mu.RUnlock()

	out := make([]pluginserver.DeliveryPeer, 0, len(newPeers)+len(keptCreated)+len(groupSettings))
	for _, p := range newPeers {
		dp := deliveryPeerFromSettings(p)
		if p != nil {
			applyCreatedPeerMetaMap(&dp, p.Address, created, metaMap)
		}
		out = append(out, dp)
	}
	out = append(out, keptCreated...)
	for _, group := range groupSettings {
		if node, ok := dynamicGroupDeliveryPeer(group, true); ok {
			out = append(out, node)
		}
	}
	dedupSecondaryPaths(out)
	return out
}

// reconcileRunningDisseminationOwners re-resolves DisseminationOwner for every
// running peer over the live node set (running peers plus dynamic group
// templates) after a runtime peer addition or removal, updating each peer's
// resolved owner and re-establishing only running peers whose effective owner
// changed. excludePeer (the freshly added peer, if any) has its owner updated
// without triggering a teardown. Caller MUST NOT hold r.mu or p.mu.
func (r *Reactor) reconcileRunningDisseminationOwners(excludePeer *Peer) {
	if r == nil {
		return
	}
	if r.api == nil {
		return
	}
	type runningPeerEntry struct {
		peer     *Peer
		addrKey  string
		oldOwner pluginserver.DisseminationOwner
		oldSnap  *disseminationSnapshot
		dp       pluginserver.DeliveryPeer
	}
	r.mu.RLock()
	if !r.deliveryPublished {
		r.mu.RUnlock()
		return
	}
	entries := make([]runningPeerEntry, 0, len(r.peers))
	settingsList := make([]*PeerSettings, 0, len(r.peers))
	for _, peer := range r.peers {
		snap := peer.settingsSnapshot()
		settingsList = append(settingsList, snap)
		entries = append(entries, runningPeerEntry{
			peer:     peer,
			oldOwner: snap.DisseminationOwner,
			oldSnap:  peer.selectedOwnerSnapshot(),
		})
	}
	delivery := DisseminationPeersFromSettings(settingsList)
	for i := range entries {
		r.applyCreatedPeerMetaLocked(&delivery[i], settingsList[i].Address)
		entries[i].addrKey = delivery[i].Addr
		entries[i].dp = delivery[i]
	}
	for _, group := range r.dynamicGroups {
		if node, ok := dynamicGroupDeliveryPeer(group, true); ok {
			delivery = append(delivery, node)
		}
	}
	r.mu.RUnlock()

	if len(entries) == 0 {
		return
	}
	owners, _, err := r.api.ResolveDisseminationOwnersWithRIB(bgpevents.Namespace, SelectedDisseminationRole, delivery)
	if err != nil {
		reactorLogger().Warn("dissemination owner re-resolution failed validation; falling back to per-peer resolution",
			"code", codeDoctorBGPConfigNotInEffect, "error", err)
		owners = make(map[string]pluginserver.DisseminationOwner, len(entries))
		for i := range entries {
			entry := &entries[i]
			owner, _, peerErr := r.api.ResolveDisseminationOwnerWithRIB(entry.dp, SelectedDisseminationRole)
			if peerErr != nil {
				reactorLogger().Warn("per-peer dissemination owner re-resolution failed",
					"code", codeDoctorBGPConfigNotInEffect, "peer", entry.peer.addrString, "error", peerErr)
				continue
			}
			owners[entry.addrKey] = owner
		}
	}

	for i := range entries {
		entry := &entries[i]
		newOwner, ok := owners[entry.addrKey]
		if !ok {
			continue
		}
		if entry.peer == excludePeer {
			entry.peer.mu.Lock()
			entry.peer.settings.DisseminationOwner = newOwner
			entry.peer.mu.Unlock()
			entry.peer.refreshForwardFactsIfLive()
			continue
		}
		changed := entry.oldOwner != newOwner
		if !changed && entry.oldSnap != nil && entry.oldSnap.err == nil && entry.oldSnap.owner != newOwner {
			changed = true
		}
		if !changed {
			continue
		}
		entry.peer.mu.Lock()
		entry.peer.settings.DisseminationOwner = newOwner
		entry.peer.mu.Unlock()
		entry.peer.refreshForwardFactsIfLive()
		if sess := entry.peer.currentSession(); sess != nil {
			reactorLogger().Info("peer dissemination owner changed: re-establishing session",
				"peer", entry.peer.addrString, "previous", entry.oldOwner.Name(), "next", newOwner.Name())
			// RFC 4486 Section 4: subcode 6 "Other Configuration Change".
			if err := entry.peer.teardownOf(sess, ceaseNotice(message.NotifyCeaseOtherConfigChange, ""), false); err != nil {
				peerLogger().Warn("dissemination owner change: session restart not queued",
					"peer", entry.peer.addrString, "error", err, "code", codeDoctorBGPTeardownNotQueued, "fix", exampleShowDoctor)
			}
		}
	}
}
