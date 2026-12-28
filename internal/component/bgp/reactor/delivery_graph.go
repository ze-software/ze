// Design: docs/architecture/api/architecture.md -- peer-to-process delivery edges
// Related: peer_settings_apply.go -- a change to a peer's bus receive block travels
//   through RemovePeer and AddPeer; only a feed-only bus send change is delivered in
//   place (applyHotSwappableSettings, peer_derived_bindings.go)
// Related: reactor_peers.go, reactor_dynamic.go, reactor_api.go -- the publish
//   points: StartWithContext once before the peers start, then AddPeer,
//   doRemovePeer, createDynamicPeer, removeDynamicPeer and the end of every
//   config apply (reconcilePeersJournaled)

package reactor

import (
	"net/netip"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// createdPeerMeta holds runtime bus send-target grants and inherited RIB
// policy recorded for a peer created at run time via `create bgp peer`.
type createdPeerMeta struct {
	CreatedBy          string
	GrantedEndpoints   []string
	InheritedRIB       plugin.BusRIBConfig
	InheritedRIBOrigin string
}

func (m createdPeerMeta) isEmpty() bool {
	return m.CreatedBy == "" && len(m.GrantedEndpoints) == 0 && m.InheritedRIB.IsEmpty()
}

func applyCreatedPeerMetaMap(
	dp *busgraph.DeliveryPeer,
	addr netip.Addr,
	created map[netip.Addr]string,
	metaMap map[netip.Addr]createdPeerMeta,
) {
	if dp == nil {
		return
	}
	if !addr.IsValid() {
		return
	}
	if len(created) == 0 {
		return
	}
	if len(metaMap) == 0 {
		return
	}
	norm := addr.Unmap()
	if _, active := created[norm]; !active {
		return
	}
	meta, ok := metaMap[norm]
	if !ok {
		return
	}
	dp.CreatedBy = meta.CreatedBy
	dp.GrantedEndpoints = slices.Clone(meta.GrantedEndpoints)
	dp.InheritedRIB = meta.InheritedRIB
	dp.InheritedRIBOrigin = meta.InheritedRIBOrigin
}

// applyCreatedPeerMetaLocked populates runtime-created peer metadata on dp when
// addr is an active created peer of dp's network instance: another instance may
// hold a created peer at the same address, whose grants are not dp's. The
// caller MUST hold r.mu (read or write).
func (r *Reactor) applyCreatedPeerMetaLocked(dp *busgraph.DeliveryPeer, addr netip.Addr) {
	if r == nil {
		return
	}
	if dp == nil {
		return
	}
	applyCreatedPeerMetaMap(dp, addr, r.createdPeersLocked(dp.NetworkInstance), r.createdPeerMetaLocked(dp.NetworkInstance))
}

// applyCreatedPeerMeta populates runtime-created peer metadata on dp when addr
// is an active created peer. Safe for concurrent use; caller MUST NOT hold r.mu.
func (r *Reactor) applyCreatedPeerMeta(dp *busgraph.DeliveryPeer, addr netip.Addr) {
	if r == nil {
		return
	}
	if dp == nil {
		return
	}
	if !addr.IsValid() {
		return
	}
	r.mu.RLock()
	r.applyCreatedPeerMetaLocked(dp, addr)
	r.mu.RUnlock()
}

// computeCreatedPeerMeta derives the runtime-created peer's send-target grants
// and inherited RIB lines from createdBy's compiled endpoint filter. Safe to
// call without r.mu.
func (r *Reactor) computeCreatedPeerMeta(createdBy string, grantedEndpoints []string) createdPeerMeta {
	meta := createdPeerMeta{
		CreatedBy:        createdBy,
		GrantedEndpoints: slices.Clone(grantedEndpoints),
	}
	if createdBy == "" {
		return meta
	}
	if ef := r.DeliveryGraph().Compiled().EndpointFilter(createdBy); ef != nil {
		var inherited plugin.BusRIBConfig
		if ef.RIBToOrigin.Origin != busgraph.BusOriginRegistered {
			inherited.To = ef.RIB.To
		}
		if ef.RIBFromOrigin.Origin != busgraph.BusOriginRegistered {
			inherited.From = ef.RIB.From
		}
		if !inherited.IsEmpty() {
			meta.InheritedRIB = inherited
			meta.InheritedRIBOrigin = "peer creation by " + plugin.EndpointPath(createdBy)
		}
	}
	return meta
}

// dynamicGroupDeliveryPeer projects one dynamic group's template into a
// DeliveryPeer node for dissemination source evaluation and validation.
func dynamicGroupDeliveryPeer(group *DynamicGroupConfig, sourceOnly bool) (busgraph.DeliveryPeer, bool) {
	if group == nil {
		return busgraph.DeliveryPeer{}, false
	}
	if group.Settings == nil {
		return busgraph.DeliveryPeer{}, false
	}
	candidate := *group.Settings
	node := deliveryPeerFromSettings(&candidate)
	node.Addr = "dynamic-group:" + group.GroupName
	node.SourceOnly = sourceOnly
	node.SecondaryPaths = nil
	if node.Path == "" && group.GroupName != "" {
		node.Path = busgraph.InstanceBusPath(node.NetworkInstance, "/bgp/group/"+group.GroupName)
	}
	return node, true
}

const bgpSecondaryIPPrefix = "/bgp/ip/"

const sessionTypeIBGP = "ibgp"

// DeliveryGraph returns the reactor's current compiled delivery index, or nil
// when no graph has been published on a standalone reactor. Safe for concurrent
// use.
func (r *Reactor) DeliveryGraph() *busgraph.DeliveryGraph {
	if r == nil {
		return nil
	}
	if r.api != nil {
		return r.api.DeliveryGraph()
	}
	return r.deliveryGraph.Load()
}

// SetDeliveryGraph installs a compiled DeliveryGraph directly on a standalone
// reactor (used by unit tests running without a pluginserver.Server). Safe for
// concurrent use.
func (r *Reactor) SetDeliveryGraph(g *busgraph.DeliveryGraph) {
	if r == nil {
		return
	}
	r.deliveryGraph.Store(g)
}

// deliveryPeerPathForSettings returns the bus participant path for s, in the
// network instance s belongs to.
//
// The instance is applied here, when the path is read, and stored nowhere:
// PeerSettings.BusPath is relative to its BGP block, because the parser builds
// it before the loader stamps NetworkInstance. A stored prefix would go stale,
// or reach another instance with a copy of the settings.
func deliveryPeerPathForSettings(s *PeerSettings) string {
	if s == nil {
		return ""
	}
	return busgraph.InstanceBusPath(s.NetworkInstance, blockPeerPath(s))
}

// BusParticipantPath returns the path the bus knows s by, its network instance
// included, or "" when s has no name, group or address to build one from.
func (s *PeerSettings) BusParticipantPath() string {
	return deliveryPeerPathForSettings(s)
}

// blockPeerPath returns the path of s relative to its BGP block. s MUST NOT be
// nil.
func blockPeerPath(s *PeerSettings) string {
	if s.BusPath != "" {
		return s.BusPath
	}
	var tb textbuf.Buffer
	if s.GroupName != "" {
		if s.Name != "" {
			return tb.Str("/bgp/group/").Str(s.GroupName).Str("/peer/").Str(s.Name).String()
		}
		if s.Address.IsValid() {
			return tb.Str("/bgp/group/").Str(s.GroupName).Str("/peer/").Addr(s.Address).String()
		}
		return tb.Str("/bgp/group/").Str(s.GroupName).String()
	}
	if s.Name != "" {
		return tb.Str("/bgp/peer/").Str(s.Name).String()
	}
	if s.Address.IsValid() {
		return tb.Str(bgpSecondaryIPPrefix).Addr(s.Address).String()
	}
	return ""
}

// deliveryPeerParentPathForSettings returns the parent group path for a peer
// belonging to a BGP group, in the network instance of s, or "" for top-level
// peers and group templates.
func deliveryPeerParentPathForSettings(s *PeerSettings) string {
	if s == nil {
		return ""
	}
	return busgraph.InstanceBusPath(s.NetworkInstance, blockGroupPath(s))
}

// blockGroupPath returns the parent group path of s relative to its BGP block.
// s MUST NOT be nil.
func blockGroupPath(s *PeerSettings) string {
	if s.BusGroupPath != "" {
		return s.BusGroupPath
	}
	if s.GroupName == "" {
		return ""
	}
	var tb textbuf.Buffer
	gPath := tb.Str("/bgp/group/").Str(s.GroupName).String()
	if blockPeerPath(s) == gPath {
		return ""
	}
	return gPath
}

// deliveryPeerSessionFacts projects the session-scope facts evaluated against
// ClaimSessionScope for s with remote AS peerAS.
func deliveryPeerSessionFacts(s *PeerSettings, peerAS uint32) map[string]string {
	if s == nil {
		return nil
	}
	rsClient := valFalse
	if s.RSClient {
		rsClient = valTrue
	}
	sessType := "ebgp"
	if s.isIBGPWith(peerAS) {
		sessType = sessionTypeIBGP
	}
	rrClient := valFalse
	if s.RouteReflectorClient {
		rrClient = valTrue
	}
	return map[string]string{
		"rs-client":              rsClient,
		"session-type":           sessType,
		"route-reflector-client": rrClient,
	}
}

// deliveryPeerFromSettings converts one resolved PeerSettings into its
// DeliveryPeer projection.
func deliveryPeerFromSettings(s *PeerSettings) busgraph.DeliveryPeer {
	if s == nil {
		return busgraph.DeliveryPeer{}
	}
	return deliveryPeerFromSettingsWithAS(s, s.PeerAS)
}

// deliveryPeerFromSettingsWithAS converts one resolved PeerSettings into its
// DeliveryPeer projection using an explicit remoteAS snapshot (safe to call
// without p.mu while resolveDynamicPeerSettings updates p.settings.PeerAS).
func deliveryPeerFromSettingsWithAS(s *PeerSettings, remoteAS uint32) busgraph.DeliveryPeer {
	if s == nil {
		return busgraph.DeliveryPeer{}
	}
	inst := canonicalInstance(s.NetworkInstance)
	pPath := deliveryPeerPathForSettings(s)
	parentPath := deliveryPeerParentPathForSettings(s)
	addr := ""
	var secondary []string
	if s.Address.IsValid() {
		addr = s.Address.String()
		if inst == "" {
			ipPath := bgpSecondaryIPPrefix + addr
			if pPath != ipPath {
				secondary = []string{ipPath}
			}
		}
	}
	source := busgraph.InstanceBusPath(inst, s.BusSource)
	if source == "" && !s.Bus.IsEmpty() && pPath != "" {
		source = pPath + " > bus"
	}
	return busgraph.DeliveryPeer{
		NetworkInstance: inst,
		Addr:            addr,
		Name:            s.Name,
		Path:            pPath,
		ParentPath:      parentPath,
		SecondaryPaths:  secondary,
		Bus:             s.Bus.Clone(),
		BusOrigin:       s.BusOrigin,
		BusSource:       source,
		OwnBus:          s.OwnBus.Clone(),
		ParentBus:       s.GroupBus.Clone(),
		ParentBusSource: busgraph.InstanceBusPath(inst, s.GroupBusSource),
		Dynamic:         s.IsDynamic,
		SessionFacts:    deliveryPeerSessionFacts(s, remoteAS),
	}
}

// deliveryPeersFromSettings turns resolved peer settings into the delivery
// graph's input.
//
// RESOLVED settings, never the config tree: a peer built from a group already
// carries its group's merged `bus` block from ResolveBGPTree.
func deliveryPeersFromSettings(peers []*PeerSettings) []busgraph.DeliveryPeer {
	out := make([]busgraph.DeliveryPeer, 0, len(peers))
	for _, s := range peers {
		out = append(out, deliveryPeerFromSettings(s))
	}
	dedupSecondaryPaths(out)
	return out
}

// dedupSecondaryPaths strips any secondary lookup path shared by more than one
// peer in the same snapshot (for example two peers sharing an IP on different
// ports) so CompileBus never rejects a secondary-path collision.
func dedupSecondaryPaths(peers []busgraph.DeliveryPeer) {
	if len(peers) < 2 {
		return
	}
	counts := make(map[string]int, len(peers))
	for i := range peers {
		for _, sp := range peers[i].SecondaryPaths {
			counts[sp]++
		}
	}
	for i := range peers {
		if len(peers[i].SecondaryPaths) == 0 {
			continue
		}
		kept := peers[i].SecondaryPaths[:0]
		for _, sp := range peers[i].SecondaryPaths {
			if counts[sp] == 1 {
				kept = append(kept, sp)
			}
		}
		if len(kept) == 0 {
			peers[i].SecondaryPaths = nil
		} else {
			peers[i].SecondaryPaths = kept
		}
	}
}

// DisseminationPeersFromSettings preserves exact configured peer identity for
// role resolution: peers sharing an IP but using different ports stay distinct.
func DisseminationPeersFromSettings(peers []*PeerSettings) []busgraph.DeliveryPeer {
	out := deliveryPeersFromSettings(peers)
	seenPaths := make(map[string]bool, len(out))
	for i, peer := range peers {
		out[i].Addr = peer.PeerKey().String()
		if !peer.Address.IsValid() {
			// A template has no connection yet. Preserve each original node
			// so two groups cannot complete each other's required grants.
			out[i].Addr = "dynamic-template:" + strconv.Itoa(i)
			if out[i].Path == "" {
				out[i].Path = "/bgp/dynamic-template/" + strconv.Itoa(i)
			}
		} else if out[i].Path == "" {
			out[i].Path = bgpSecondaryIPPrefix + peer.PeerKey().String()
		}
		if seenPaths[out[i].Path] {
			// Disambiguate unnamed peers sharing an IP on different ports so
			// BuildDeliveryGraph indexes both entries independently.
			var tb textbuf.Buffer
			out[i].Path = tb.Str(out[i].Path).Str("/port/").Uint16(peer.PeerKey().Port()).String()
		}
		seenPaths[out[i].Path] = true
	}
	return out
}

// publishDeliveryGraphLocked rebuilds the peer-to-process index from the
// reactor's own peers and swaps it into the plugin server (or local cache on a
// standalone reactor).
//
// The caller MUST hold r.mu. Address and Name are written once, when the peer is
// built, and no later path writes them. Bus has one later writer,
// applyHotSwappableSettings (through Peer.writeBus and its own write), and it
// delivers only a feed-only change while holding r.mu, so reading it here under
// r.mu without p.mu is safe.
func (r *Reactor) publishDeliveryGraphLocked() {
	peers := make([]busgraph.DeliveryPeer, 0, len(r.peers)+len(r.dynamicGroups))
	r.forEachPeerLocked(func(_ peerKey, peer *Peer) {
		peers = append(peers, r.publishedDeliveryPeerLocked(peer))
	})
	for _, group := range r.dynamicGroups {
		if node, ok := dynamicGroupDeliveryPeer(group, true); ok {
			peers = append(peers, node)
		}
	}
	for _, inst := range r.activeInstancesLocked() {
		if inst == "" {
			continue
		}
		ic := r.instances[inst]
		if ic == nil {
			continue
		}
		for _, group := range ic.dynamicGroups {
			if node, ok := dynamicGroupDeliveryPeer(group, true); ok {
				// The map the template was read from names its instance, so a
				// template nobody stamped is still published in the right one.
				node.NetworkInstance = inst
				node.Path = busgraph.InstanceBusPath(inst, node.Path)
				peers = append(peers, node)
			}
		}
	}
	dedupSecondaryPaths(peers)
	if r.api != nil {
		r.api.UpdateDeliveryGraph(bgpevents.Namespace, peers)
		// The index is live from here, so every later peer change republishes.
		r.deliveryPublished = true
		r.releaseAbsentReplayFenceOwnersLocked(r.api.DeliveryGraph())
		return
	}
	g, err := busgraph.BuildDeliveryGraph(bgpevents.Namespace, peers, r.busConfig, r.testBusEndpoints)
	if err != nil {
		reactorLogger().Warn("standalone delivery graph compilation failed; retaining previous index", "err", err, "code", pluginserver.CodeDoctorPluginDeliveryDisagreement)
		return
	}
	r.deliveryGraph.Store(g)
	r.deliveryPublished = true
	r.releaseAbsentReplayFenceOwnersLocked(g)
}

// publishedDeliveryPeerLocked is the node publishDeliveryGraphLocked publishes
// for peer, before shared secondary paths are stripped from the snapshot. A
// session's dissemination destination (Peer.disseminationDestination) equals
// it, so its resolution reads the role graph compiled over the published set.
// The caller MUST hold r.mu.
func (r *Reactor) publishedDeliveryPeerLocked(peer *Peer) busgraph.DeliveryPeer {
	dp := deliveryPeerFromSettingsWithAS(peer.settings, peer.resolvedPeerAS.Load())
	r.applyCreatedPeerMetaLocked(&dp, peer.settings.Address)
	return dp
}

// releaseAbsentReplayFenceOwnersLocked releases any replay fence owner that is
// no longer attached to a peer in the newly published delivery graph. Caller
// MUST hold r.mu.
func (r *Reactor) releaseAbsentReplayFenceOwnersLocked(g *busgraph.DeliveryGraph) {
	if g == nil {
		return
	}
	r.forEachPeerLocked(func(_ peerKey, peer *Peer) {
		if peer.releaseReplayFenceAbsentOwners(g.ProcessListForPeerInInstance(peer.networkInstance(), peer.addrString)) {
			peer.wakeForwardOverflow()
		}
	})
}

// resolveRegistrationName maps a configured endpoint/process name to its
// compiled plugin registration name via the process manager when available.
// When the process is known to the manager, its compiled RegistrationName is
// authoritative: a foreign external process carries "" and never falls back to
// its endpoint name (AC-13, R-4). Only when no live process exists in the
// manager (standalone reactor unit tests) does procName act as the fallback.
func resolveRegistrationName(r *Reactor, procName string) string {
	if r != nil && r.api != nil {
		if mgr := r.api.ProcessManager(); mgr != nil {
			if proc := mgr.Get(procName); proc != nil {
				if regName := proc.RegistrationName(); regName != "" {
					return regName
				}
				if !proc.Config().Internal {
					return ""
				}
				for _, rn := range plugin.RegistryNames(proc.Config()) {
					if registry.Lookup(rn) != nil {
						return rn
					}
				}
				return ""
			}
		}
	}
	return procName
}

// peerSettingsMatchesClaimScope reports whether peer settings (with guarded
// remote AS peerAS) satisfy every session-fact predicate in scope.
func peerSettingsMatchesClaimScope(s *PeerSettings, peerAS uint32, scope []rpc.FilterSessionFact) bool {
	if len(scope) == 0 {
		return true
	}
	if s == nil {
		return false
	}
	for _, fact := range scope {
		val, known := peerSettingsSessionFactValue(s, peerAS, fact.Fact)
		if !known {
			return false
		}
		if len(fact.Values) > 0 && !slices.Contains(fact.Values, val) {
			return false
		}
	}
	return true
}

func peerSettingsSessionFactValue(s *PeerSettings, peerAS uint32, fact string) (string, bool) {
	switch fact {
	case "rs-client":
		if s.RSClient {
			return valTrue, true
		}
		return valFalse, true
	case "session-type":
		if s.isIBGPWith(peerAS) {
			return sessionTypeIBGP, true
		}
		return "ebgp", true
	case "route-reflector-client":
		if s.RouteReflectorClient {
			return valTrue, true
		}
		return valFalse, true
	case sessionTypeIBGP:
		if s.isIBGPWith(peerAS) {
			return valTrue, true
		}
		return valFalse, true
	default:
		return "", false
	}
}
