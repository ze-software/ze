// Design: docs/architecture/bgp/README.md -- per-instance BGP configuration reconciliation and rollback
// Overview: instance.go -- multi-VRF Reactor instance registry and lifecycle
// Related: reload_tree.go -- RebuildRunningPeers and TreeReloadFunc

package reactor

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// InstanceTreeReloadFunc resolves the peers, global defaults, update-delay, and
// dynamic groups of one named network instance's BGP subtree, carrying shared
// top-level policy, bus, and bfd containers from fullTree.
//
// It MUST apply nothing: it returns the resolved configuration that
// ReconcileInstanceWithJournal applies under its transaction journal.
type InstanceTreeReloadFunc func(instance string, bgpTree, fullTree map[string]any) ([]*PeerSettings, Globals, UpdateDelay, []*DynamicGroupConfig, error)

// InstanceFileReloadFunc resolves the peers, global defaults, update-delay, and
// dynamic groups of one named network instance from a candidate config file.
//
// It MUST apply nothing: it returns the resolved configuration that operation
// handlers verify and apply under their transaction journal.
type InstanceFileReloadFunc func(instance, configPath string) ([]*PeerSettings, Globals, UpdateDelay, []*DynamicGroupConfig, error)

// SetInstanceTreeReloadFunc installs the named-instance BGP configuration
// loader used by ReconcileInstanceWithJournal and RebuildRunningPeers.
func (r *Reactor) SetInstanceTreeReloadFunc(fn InstanceTreeReloadFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.instanceTreeReloadFunc = fn
}

// SetInstanceFileReloadFunc installs the file-backed named-instance BGP
// configuration loader used by config operations on file-backed reactors.
func (r *Reactor) SetInstanceFileReloadFunc(fn InstanceFileReloadFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.instanceFileReloadFunc = fn
}

type loadedInstanceConfig struct {
	peers       []*PeerSettings
	globals     Globals
	updateDelay UpdateDelay
	groups      dynamicGroupsLoad
}

func (r *Reactor) loadInstanceConfig(inst string, bgpTree map[string]any) (loadedInstanceConfig, error) {
	r.mu.RLock()
	fullTree := r.configTree
	r.mu.RUnlock()
	return r.loadInstanceConfigWithFullTree(inst, bgpTree, fullTree)
}

func (r *Reactor) loadInstanceConfigWithFullTree(inst string, bgpTree, fullTree map[string]any) (loadedInstanceConfig, error) {
	r.mu.RLock()
	fn := r.instanceTreeReloadFunc
	r.mu.RUnlock()

	if fn != nil {
		peers, globals, updateDelay, groups, err := fn(inst, bgpTree, fullTree)
		if err != nil {
			return loadedInstanceConfig{}, err
		}
		stampInstanceSettings(inst, peers, groups)
		return loadedInstanceConfig{
			peers:       peers,
			globals:     globals,
			updateDelay: updateDelay,
			groups:      dynamicGroupsReadAs(groups),
		}, nil
	}

	globals, err := GlobalsFromTree(bgpTree)
	if err != nil {
		return loadedInstanceConfig{}, err
	}
	peers, err := PeersFromTree(bgpTree)
	if err != nil {
		return loadedInstanceConfig{}, err
	}
	stampInstanceSettings(inst, peers, nil)
	return loadedInstanceConfig{
		peers:   peers,
		globals: globals,
		groups:  dynamicGroupsNotRead,
	}, nil
}

func stampInstanceSettings(inst string, peers []*PeerSettings, groups []*DynamicGroupConfig) {
	for _, ps := range peers {
		if ps != nil {
			ps.NetworkInstance = inst
		}
	}
	for _, dg := range groups {
		if dg != nil && dg.Settings != nil {
			dg.Settings.NetworkInstance = inst
		}
	}
}

// ReconcileInstanceWithJournal reconciles a named network instance's BGP
// configuration (globals, dynamic groups, and static peers) inside this single
// Reactor, recording every mutation in j for transactional rollback.
//
// Canonical "" or "default" delegates to ReconcilePeersWithJournal. Named
// instances are completely isolated from the default instance and every other
// named instance.
func (r *Reactor) ReconcileInstanceWithJournal(instance string, tableID uint32, vrfDevice string, members []string, bgpTree map[string]any, j registry.ConfigJournal) error {
	inst := canonicalInstance(instance)
	if inst == "" {
		return r.ReconcilePeersWithJournal(bgpTree, j)
	}
	return r.reconcileInstanceWithJournal(inst, tableID, vrfDevice, members, bgpTree, false, j)
}

func (r *Reactor) reconcileInstanceWithJournal(inst string, tableID uint32, vrfDevice string, members []string, bgpTree map[string]any, rebuild bool, j configJournal) error {
	loaded, err := r.loadInstanceConfig(inst, bgpTree)
	if err != nil {
		return fmt.Errorf("load network instance %s peers: %w", inst, err)
	}

	if !rebuild {
		if err := r.validateCandidateOpenSizes(loaded.peers); err != nil {
			return err
		}
		if loaded.groups.read {
			for _, g := range loaded.groups.groups {
				if g != nil && g.Settings != nil {
					if err := r.validateCandidatePeerOpenSize(g.Settings); err != nil {
						return err
					}
				}
			}
		}
	}
	if err := r.resolveDisseminationSettings(loaded.peers, loaded.groups); err != nil {
		return err
	}

	// Snapshot prior instance configuration, dynamic groups, and static peers
	// so every mutation below has an exact rollback action.
	r.mu.RLock()
	prevIC, hadPrev := r.instances[inst]
	var prevTableID uint32
	var prevVRFDevice string
	var prevMembers []string
	var prevCfg *Config
	var prevGroups []*DynamicGroupConfig
	currentPeers := make(map[netip.AddrPort]*PeerSettings)
	if hadPrev && prevIC != nil {
		prevTableID = prevIC.TableID
		prevVRFDevice = prevIC.VRFDevice
		prevMembers = slices.Clone(prevIC.MemberIfaces)
		prevCfg = &Config{
			Port:                prevIC.Port,
			RouterID:            prevIC.RouterID,
			LocalAS:             prevIC.LocalAS,
			SharedRouterID:      prevIC.SharedRouterID,
			UpdateDelay:         prevIC.UpdateDelay,
			DrainOnShutdownSec:  prevIC.DrainOnShutdownSec,
			RestartUntil:        prevIC.RestartUntil,
			ForwardingPreserved: prevIC.ForwardingPreserved,
		}
		prevGroups = slices.Clone(prevIC.dynamicGroups)
		for key, peer := range prevIC.peers {
			snap := peer.reloadSettingsSnapshot()
			if snap.IsDynamic {
				continue
			}
			currentPeers[key] = snap
		}
	}
	defaultPort := r.config.Port
	r.mu.RUnlock()

	nextCfg := &Config{
		Port:               defaultPort,
		RouterID:           loaded.globals.RouterID,
		LocalAS:            loaded.globals.LocalAS,
		SharedRouterID:     loaded.globals.SharedRouterID,
		UpdateDelay:        loaded.updateDelay,
		DrainOnShutdownSec: loaded.globals.DrainOnShutdownSec,
	}
	if prevCfg != nil {
		if prevCfg.Port != 0 {
			nextCfg.Port = prevCfg.Port
		}
		// The restart grant is about the routes of one table. Nothing of the last
		// run is in the table the instance moves to.
		if tableID == prevTableID {
			nextCfg.RestartUntil = prevCfg.RestartUntil
			nextCfg.ForwardingPreserved = prevCfg.ForwardingPreserved
		}
	}

	if err := j.Record(
		func() error {
			return r.ConfigureInstance(inst, tableID, vrfDevice, members, nextCfg)
		},
		func() error {
			if !hadPrev {
				return r.RemoveInstance(inst)
			}
			return r.ConfigureInstance(inst, prevTableID, prevVRFDevice, prevMembers, prevCfg)
		},
	); err != nil {
		return err
	}

	if loaded.groups.read {
		nextGroups := loaded.groups.groups
		if err := j.Record(
			func() error {
				r.SetDynamicGroupsInInstance(inst, nextGroups)
				return nil
			},
			func() error {
				r.restoreDynamicGroupsInInstance(inst, prevGroups)
				return nil
			},
		); err != nil {
			return err
		}
	}

	newPeerSettings := make(map[netip.AddrPort]*PeerSettings, len(loaded.peers))
	for _, ps := range loaded.peers {
		newPeerSettings[ps.PeerKey()] = ps
	}

	// Remove peers that left or changed settings before adding replacements.
	curKeys := slices.SortedFunc(maps.Keys(currentPeers), compareAddrPort)
	for _, key := range curKeys {
		cur := currentPeers[key]
		next, exists := newPeerSettings[key]
		if exists && peerSettingsEqual(cur, next) {
			continue
		}
		removedPeer := cur
		addr := key.Addr()
		if err := j.Record(
			func() error {
				return r.RemovePeerInInstance(inst, addr)
			},
			func() error {
				return r.AddPeerInInstance(inst, removedPeer)
			},
		); err != nil {
			return err
		}
	}

	// Add new or changed peers.
	nextKeys := slices.SortedFunc(maps.Keys(newPeerSettings), compareAddrPort)
	for _, key := range nextKeys {
		next := newPeerSettings[key]
		if cur, exists := currentPeers[key]; exists && peerSettingsEqual(cur, next) {
			continue
		}
		addedPeer := next
		addr := key.Addr()
		if err := j.Record(
			func() error {
				return r.AddPeerInInstance(inst, addedPeer)
			},
			func() error {
				return r.RemovePeerInInstance(inst, addr)
			},
		); err != nil {
			return err
		}
	}

	return nil
}

func compareAddrPort(a, b netip.AddrPort) int {
	if c := a.Addr().Compare(b.Addr()); c != 0 {
		return c
	}
	if a.Port() < b.Port() {
		return -1
	}
	if a.Port() > b.Port() {
		return 1
	}
	return 0
}

// reconcileRunningInstances rebuilds all currently configured named network
// instances from running so RebuildRunningPeers refreshes their plugin filter
// chains and declarations alongside the default instance.
func (r *Reactor) reconcileRunningInstances(running map[string]any) error {
	if len(running) == 0 {
		return nil
	}
	r.mu.RLock()
	hasLoader := r.instanceTreeReloadFunc != nil
	type instSnapshot struct {
		name      string
		tableID   uint32
		vrfDevice string
		members   []string
	}
	var active []instSnapshot
	for _, name := range r.activeInstancesLocked() {
		if name == "" {
			continue
		}
		ic := r.instances[name]
		if ic == nil {
			continue
		}
		active = append(active, instSnapshot{
			name:      name,
			tableID:   ic.TableID,
			vrfDevice: ic.VRFDevice,
			members:   slices.Clone(ic.MemberIfaces),
		})
	}
	r.mu.RUnlock()

	if !hasLoader {
		return nil
	}
	if len(active) == 0 {
		return nil
	}

	instanceBGP := extractRunningInstanceBGPMaps(running)
	j := &internalJournal{}
	for _, inst := range active {
		bgpTree := instanceBGP[inst.name]
		if len(bgpTree) == 0 {
			continue
		}
		if err := r.reconcileInstanceWithJournal(inst.name, inst.tableID, inst.vrfDevice, inst.members, bgpTree, true, j); err != nil {
			_ = j.Rollback()
			return err
		}
	}
	j.Discard()
	return nil
}

func extractRunningInstanceBGPMaps(running map[string]any) map[string]map[string]any {
	netMap := configvalue.Section(networkinstance.ConfigRoot, running)
	if netMap == nil {
		return nil
	}
	entries := configvalue.ListEntries(netMap[networkinstance.InstanceListKey])
	if len(entries) == 0 {
		return nil
	}
	out := make(map[string]map[string]any, len(entries))
	for _, entry := range entries {
		if entry.Key == "" {
			continue
		}
		if entry.Key == networkinstance.DefaultName {
			continue
		}
		bgpTree, ok := entry.Fields["bgp"].(map[string]any)
		if !ok {
			continue
		}
		if len(bgpTree) == 0 {
			continue
		}
		out[entry.Key] = bgpTree
	}
	return out
}
