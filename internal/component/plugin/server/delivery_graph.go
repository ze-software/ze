// Design: docs/architecture/api/architecture.md -- Server lifecycle wrappers for compiled bus delivery index
// Related: ../busgraph/delivery_graph.go -- pure DeliveryGraph compilation and lookup
// Related: subscribe.go -- SubscriptionManager, the runtime event subscription table

package server

import (
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// SetBusConfig stores the parsed central bus configuration on s for subsequent
// delivery-graph compilations. Safe for concurrent use.
func (s *Server) SetBusConfig(cfg plugin.BusConfig) {
	cloned := cfg.Clone()
	s.busConfig.Store(&cloned)
	s.reload.advanceAppliedGen()
}

// SetBusConfigTree publishes the active (or in-flight reload) config tree for
// delivery-graph singleton-participant bus block extraction. Keeping a lock-free
// atomic snapshot on Server avoids calling back into s.reactor.GetConfigTree()
// while the reactor holds r.mu during publishDeliveryGraphLocked.
func (s *Server) SetBusConfigTree(tree map[string]any) {
	if tree == nil {
		s.busConfigTree.Store(nil)
		s.reload.advanceAppliedGen()
		return
	}
	t := tree
	s.busConfigTree.Store(&t)
	s.reload.advanceAppliedGen()
}

// currentBusConfigTree returns the atomic config-tree snapshot governing
// delivery-graph singleton-participant bus block extraction, or nil when none
// has been published via SetBusConfigTree. It never calls back into
// s.reactor.GetConfigTree() so delivery-graph rebuilds during startup, reload,
// and reactor callbacks stay lock-order independent.
func (s *Server) currentBusConfigTree() map[string]any {
	if p := s.busConfigTree.Load(); p != nil {
		return *p
	}
	return nil
}

// BusConfig returns the stored central bus configuration (empty if unset).
// Safe for concurrent use.
func (s *Server) BusConfig() plugin.BusConfig {
	if p := s.busConfig.Load(); p != nil {
		return p.Clone()
	}
	return plugin.BusConfig{}
}

// DeliveryGraph returns the current compiled delivery index. Never nil: before
// the first publication it returns the empty graph, which feeds nobody.
func (s *Server) DeliveryGraph() *busgraph.DeliveryGraph {
	if g := s.deliveryGraph.Load(); g != nil {
		return g
	}
	return busgraph.EmptyDeliveryGraph()
}

// PreviewDeliveryGraph compiles a candidate DeliveryGraph from s's current
// BusConfig, active/declared endpoints, and peers without publishing it.
func (s *Server) PreviewDeliveryGraph(namespace string, peers []busgraph.DeliveryPeer) (*busgraph.DeliveryGraph, error) {
	busCfg := s.BusConfig()
	endpoints := s.collectBusEndpointInputs(namespace, busCfg)
	return busgraph.BuildDeliveryGraph(namespace, peers, busCfg, endpoints)
}

// SetDeliveryGraph compiles the bus from s's stored BusConfig, active and
// declared endpoints, and peers, then atomically swaps the resulting
// DeliveryGraph into s.
func (s *Server) SetDeliveryGraph(namespace string, peers []busgraph.DeliveryPeer) error {
	s.deliveryGraphMu.Lock()
	busCfg := s.BusConfig()
	endpoints := s.collectBusEndpointInputs(namespace, busCfg)
	g, err := s.swapDeliveryGraphLocked(namespace, peers, busCfg, endpoints)
	s.deliveryGraphMu.Unlock()
	if err != nil {
		return err
	}
	s.publishDeliveryGraphPostSwap(namespace, g)
	return nil
}

// UpdateDeliveryGraph compiles and atomically publishes a new DeliveryGraph
// from s's stored BusConfig, active endpoints, and peers. Compilation errors
// are logged at WARN rather than swapping in a broken graph.
func (s *Server) UpdateDeliveryGraph(namespace string, peers []busgraph.DeliveryPeer) {
	if err := s.SetDeliveryGraph(namespace, peers); err != nil {
		logger().Warn("delivery graph compilation failed; retaining previous index",
			"namespace", namespace, "err", err, "code", CodeDoctorPluginDeliveryDisagreement)
	}
}

// RefreshDeliveryGraph recompiles the bus delivery index from s's current
// BusConfig, active/configured endpoints, and retained participant set (even
// when no protocol participants have been published yet), swaps the new
// snapshot in atomically, and publishes the updated plugin command profiles.
func (s *Server) RefreshDeliveryGraph() {
	s.deliveryGraphMu.Lock()
	cur := s.DeliveryGraph()
	namespace := cur.Namespace()
	busCfg := s.BusConfig()
	endpoints := s.collectBusEndpointInputs(namespace, busCfg)
	g, err := s.swapDeliveryGraphLocked(namespace, cur.DisseminationPeers(), busCfg, endpoints)
	s.deliveryGraphMu.Unlock()
	if err != nil {
		logger().Warn("delivery graph compilation failed; retaining previous index",
			"namespace", namespace, "err", err, "code", CodeDoctorPluginDeliveryDisagreement)
		return
	}
	s.publishDeliveryGraphPostSwap(namespace, g)
}

// participantFilterPushTimeout is the threshold for reporting a slow live
// participant-filter callback. Its worker retains the correlated response.
const participantFilterPushTimeout = 5 * time.Second

// UpdateDeliveryGraphWithEndpoints compiles peers with explicit endpoint
// participant inputs and atomically swaps the resulting DeliveryGraph into s.
func (s *Server) UpdateDeliveryGraphWithEndpoints(
	namespace string,
	peers []busgraph.DeliveryPeer,
	extraEndpoints []busgraph.BusParticipantInput,
) error {
	s.deliveryGraphMu.Lock()
	g, err := s.swapDeliveryGraphLocked(namespace, peers, s.BusConfig(), extraEndpoints)
	s.deliveryGraphMu.Unlock()
	if err != nil {
		return err
	}
	s.publishDeliveryGraphPostSwap(namespace, g)
	return nil
}

// swapDeliveryGraphLocked builds and atomically installs a new DeliveryGraph.
// The caller MUST hold s.deliveryGraphMu so concurrent RefreshDeliveryGraph
// calls cannot overwrite a fresher peer set with an older snapshot.
func (s *Server) swapDeliveryGraphLocked(
	namespace string,
	peers []busgraph.DeliveryPeer,
	busCfg plugin.BusConfig,
	extraEndpoints []busgraph.BusParticipantInput,
) (*busgraph.DeliveryGraph, error) {
	g, err := busgraph.BuildDeliveryGraph(namespace, peers, busCfg, extraEndpoints)
	if err != nil {
		return nil, err
	}
	if prev := s.deliveryGraph.Swap(g); prev != nil {
		s.prevDeliveryGraph.Store(prev)
	}
	s.reload.advanceAppliedGen()
	return g, nil
}

// publishDeliveryGraphPostSwap runs lock-free post-swap publications after a
// new DeliveryGraph is installed.
func (s *Server) publishDeliveryGraphPostSwap(namespace string, g *busgraph.DeliveryGraph) {
	publishPluginProfileServer(s)
	logger().Debug("delivery graph published", "namespace", namespace, "entries", g.Len())
	s.reconcileDelivery(nil)
	s.enqueueParticipantFilterPush()
}

func isIgnorableParticipantFilterError(err error) bool {
	if errors.Is(err, rpc.ErrMuxConnClosed) {
		return true
	}
	if errors.Is(err, rpc.ErrBridgeClosed) {
		return true
	}
	if errors.Is(err, io.EOF) {
		return true
	}
	if errors.Is(err, io.ErrClosedPipe) {
		return true
	}
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	msg := err.Error()
	if strings.Contains(msg, "use of closed network connection") {
		return true
	}
	return strings.Contains(msg, "read/write on closed pipe")
}

// collectBusEndpointInputs collects BusParticipantInput entries for all active
// processes, configured endpoints, and bus > endpoint entries known to s.
func (s *Server) collectBusEndpointInputs(namespace string, busCfg plugin.BusConfig) []busgraph.BusParticipantInput {
	return s.busEndpointInputs(namespace, busCfg, nil)
}

// bootSchemas is supplied only by Stage 1 validation of the initial config.
// Read it alongside the live registration for each current process lifetime.
func (s *Server) busEndpointInputs(namespace string, busCfg plugin.BusConfig, bootSchemas *[]busgraph.BusTagSource) []busgraph.BusParticipantInput {
	return s.busEndpointInputsWithTree(namespace, busCfg, s.currentBusConfigTree(), bootSchemas)
}

func (s *Server) busEndpointInputsWithTree(namespace string, busCfg plugin.BusConfig, cfgTree map[string]any, bootSchemas *[]busgraph.BusTagSource) []busgraph.BusParticipantInput {
	seen := make(map[string]bool)
	var out []busgraph.BusParticipantInput

	addEndpoint := func(epName, regName, networkInstance string, liveReg *plugin.PluginRegistration) {
		if epName == "" {
			return
		}
		if seen[epName] {
			return
		}
		seen[epName] = true
		if regName == namespace && epName == namespace {
			return
		}
		var compiled *registry.Registration
		if regName != "" {
			compiled = registry.LookupWithoutYANG(regName)
		}
		// A plugin that declares several participant nodes hosts them: its
		// configured entries are the participants, supplied by the graph it
		// publishes, and it is no endpoint itself. Its declaration decides
		// that, never the graph's namespace alone: the namespace stays empty
		// until the host's first publication, which its own Stage 2 configure
		// triggers, so an endpoint compiled before then would hand the host a
		// scope that the published graph no longer holds.
		if compiled != nil && epName == regName && hostsParticipants(compiled.ParticipantNodes) {
			return
		}
		// An external plugin declares its nodes at Stage 1, so its live
		// registration decides the same for it.
		if compiled == nil && liveReg != nil && hostsParticipants(liveReg.ParticipantNodes) {
			return
		}
		if regName == "" && (liveReg == nil || (!liveReg.Done && len(liveReg.Sends) == 0 && len(liveReg.Receives) == 0 && !liveReg.WantsValidateOpen)) {
			// External endpoint whose Stage 1 registration has not arrived yet:
			// NewProcess initializes an empty PluginRegistration (Done=false),
			// so wait until Stage 1 completes or declarations are populated.
			return
		}

		var sends []rpc.MessageSendDecl
		var receives []rpc.MessageReceiveDecl
		var dissemination []rpc.DisseminationDecl
		var claims []string
		var singletonPath string

		if liveReg != nil && (len(liveReg.Sends) > 0 || len(liveReg.Receives) > 0) {
			sends = liveReg.Sends
			receives = liveReg.Receives
		}
		if liveReg != nil && (liveReg.Done || len(liveReg.Dissemination) > 0 || len(liveReg.Claims) > 0) {
			dissemination = liveReg.Dissemination
			claims = liveReg.Claims
		} else if compiled != nil {
			dissemination = compiled.Dissemination
			claims = compiled.Claims
		}
		if compiled != nil {
			if len(sends) == 0 && len(receives) == 0 {
				sends = compiled.Sends
				receives = compiled.Receives
			}
			if compiled.Name != namespace {
				singletonPath = singletonParticipantPath(compiled.ParticipantNodes)
			}
		}
		if liveReg != nil && liveReg.WantsValidateOpen && namespace != "" {
			stateMsg := namespace + ":state"
			hasState := slices.ContainsFunc(receives, func(d rpc.MessageReceiveDecl) bool {
				return d.Message == stateMsg
			})
			if !hasState {
				receives = append(slices.Clone(receives), rpc.MessageReceiveDecl{Message: stateMsg})
			}
		}

		epPath := plugin.EndpointPath(epName)
		canonicalPath := epPath
		var secondary []string
		var ownBlock plugin.BusBlock
		var ownOrigin busgraph.BusEdgeOrigin
		var ownSource string
		if singletonPath != "" {
			if singletonPath != epPath {
				canonicalPath = singletonPath
				secondary = []string{epPath}
			}
			ownBlock, ownSource = extractSingletonBusBlock(cfgTree, singletonPath)
			if !ownBlock.IsEmpty() {
				ownOrigin = busgraph.BusOriginWritten
			}
		}

		out = append(out, busgraph.BusParticipantInput{
			Path:                  canonicalPath,
			EndpointName:          epName,
			NetworkInstance:       networkInstance,
			SecondaryPaths:        secondary,
			Sends:                 sends,
			Receives:              receives,
			OwnBlock:              ownBlock,
			OwnOrigin:             ownOrigin,
			OwnSource:             ownSource,
			Dissemination:         dissemination,
			Claims:                claims,
			DisseminationExplicit: true,
		})
	}

	if pm := s.procManager.Load(); pm != nil {
		for _, proc := range pm.AllProcesses() {
			if bootSchemas == nil {
				addEndpoint(proc.Name(), proc.RegistrationName(), proc.NetworkInstance(), proc.Registration())
				continue
			}
			reg, held := proc.BootBusRegistration()
			if len(held) != 0 {
				*bootSchemas = append(*bootSchemas, busgraph.BusTagSource{Path: plugin.EndpointPath(proc.Name()), Sends: held})
			}
			addEndpoint(proc.Name(), proc.RegistrationName(), proc.NetworkInstance(), reg)
		}
	}

	if s.config != nil {
		for i := range s.config.Plugins {
			pc := &s.config.Plugins[i]
			addEndpoint(pc.Name, pc.CompiledIdentity(), pc.NetworkInstance, nil)
		}
	}

	for _, epName := range slices.Sorted(maps.Keys(busCfg.Endpoints)) {
		regName := ""
		// Only endpoints absent from pm and s.config reach here. Never infer a
		// compiled registration when cfgTree declares the endpoint as external
		// (AC-13, R-4).
		if !isExternalBusEndpointInTree(cfgTree, epName) && registry.LookupWithoutYANG(epName) != nil {
			regName = epName
		}
		addEndpoint(epName, regName, busEndpointNetworkInstanceInTree(cfgTree, epName), nil)
	}

	return out
}

func busEndpointNetworkInstanceInTree(cfgTree map[string]any, epName string) string {
	if len(cfgTree) == 0 {
		return ""
	}
	if busMap, ok := cfgTree[configSectionBus].(map[string]any); ok {
		if endpoints, ok := busMap["endpoint"].(map[string]any); ok {
			if epMap, ok := endpoints[epName].(map[string]any); ok {
				if inst, ok := epMap[wireKeyNetworkInstance].(string); ok {
					// The name as written: "default" is a pin, "" is none.
					return inst
				}
			}
		}
	}
	return ""
}

func isExternalBusEndpointInTree(cfgTree map[string]any, epName string) bool {
	if len(cfgTree) == 0 {
		return false
	}
	busMap, ok := cfgTree[configSectionBus].(map[string]any)
	if !ok {
		return false
	}
	endpoints, ok := busMap["endpoint"].(map[string]any)
	if !ok {
		return false
	}
	epMap, ok := endpoints[epName].(map[string]any)
	if !ok {
		return false
	}
	_, hasExternal := epMap["external"]
	return hasExternal
}

// hostsParticipants reports whether nodes declare participants other than the
// plugin itself: nodes are declared, and they do not name one singleton path.
func hostsParticipants(nodes []rpc.ParticipantNodeDecl) bool {
	if len(nodes) == 0 {
		return false
	}
	return singletonParticipantPath(nodes) == ""
}

func singletonParticipantPath(nodes []rpc.ParticipantNodeDecl) string {
	if len(nodes) != 1 {
		return ""
	}
	if nodes[0].SchemaPath == "" {
		return ""
	}
	trimmed := strings.TrimPrefix(nodes[0].SchemaPath, "/")
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, "/")
	segs := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		if _, local, ok := strings.Cut(part, ":"); ok {
			segs = append(segs, local)
		} else {
			segs = append(segs, part)
		}
	}
	if len(segs) == 0 {
		return ""
	}
	return "/" + textbuf.Join(segs, "/")
}

// extractSingletonBusBlock reads the optional `bus` container nested under a
// singleton participant's canonical config path (e.g. "/bgp/route-server" ->
// bgp > route-server > bus) from cfgTree.
func extractSingletonBusBlock(cfgTree map[string]any, singletonPath string) (plugin.BusBlock, string) {
	if len(cfgTree) == 0 {
		return plugin.BusBlock{}, ""
	}
	if singletonPath == "" {
		return plugin.BusBlock{}, ""
	}
	trimmed := strings.TrimPrefix(singletonPath, "/")
	if trimmed == "" {
		return plugin.BusBlock{}, ""
	}
	cur := cfgTree
	for seg := range strings.SplitSeq(trimmed, "/") {
		if seg == "" {
			continue
		}
		next, ok := cur[seg].(map[string]any)
		if !ok {
			return plugin.BusBlock{}, ""
		}
		cur = next
	}
	busMap, ok := cur[configSectionBus].(map[string]any)
	if !ok {
		return plugin.BusBlock{}, ""
	}
	source := singletonPath + " > bus"
	parsed, err := plugin.ParseBusBlockFromMap(busMap, source)
	if err != nil {
		logger().Warn("failed to parse singleton participant bus block",
			"path", singletonPath, "err", err, "code", CodeDoctorPluginDeliveryDisagreement)
		return plugin.BusBlock{}, ""
	}
	return parsed, source
}

// DiscardRuntimeSubscriptions drops every live `subscribe` override.
func (s *Server) DiscardRuntimeSubscriptions() {
	if s.subscriptions == nil {
		return
	}
	s.subscriptions.clearRuntimeOverrides()
}

// procPermittedForInstance reports whether proc may receive an event belonging
// to normalized instance ("" = default, non-empty = named VRF). Unpinned
// processes accept all instances; a pinned external process accepts only its
// own, the default instance for a pin to "default".
func procPermittedForInstance(proc *process.Process, normInstance string) bool {
	if proc == nil {
		return false
	}
	pin, pinned := endpointPin(proc)
	// refuse-by-default: guards PeerScopedProcsInInstance -- an endpoint the operator did not pin takes the events of every instance
	if !pinned {
		return true
	}
	return pin == normInstance
}

// PeerScopedProcs returns the processes that take delivery of one scoped event
// in the default network instance: the intersection of the process's live
// subscription and the compiled DeliveryGraph receivers for peerAddr.
func (s *Server) PeerScopedProcs(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string) []*process.Process {
	return s.PeerScopedProcsInInstance("", ns, et, dir, peerAddr, peerName)
}

// PeerScopedProcsInInstance returns the processes that take delivery of one
// scoped event in instance: the intersection of the process's live subscription,
// the compiled DeliveryGraph receivers for (instance, peerAddr), and endpoint
// VRF pinning. Allocates nothing beyond getMatching.
func (s *Server) PeerScopedProcsInInstance(instance string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string) []*process.Process {
	if s.subscriptions == nil {
		return nil
	}
	procs := s.subscriptions.getMatching(ns, et, dir, peerAddr, peerName)
	if len(procs) == 0 {
		return procs
	}
	norm := normalizePeerInstance(instance)
	granted := s.DeliveryGraph().ReceiversInInstance(norm, ns, et, dir, peerAddr)
	if len(granted) == 0 {
		return nil
	}
	kept := procs[:0]
	for _, proc := range procs {
		if !procPermittedForInstance(proc, norm) {
			continue
		}
		if slices.Contains(granted, proc.Name()) {
			kept = append(kept, proc)
		}
	}
	return kept
}

// PeerScopedProcsNamed returns the subset of PeerScopedProcs whose endpoint
// name appears in names in the default network instance.
func (s *Server) PeerScopedProcsNamed(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	return s.PeerScopedProcsNamedInInstance("", ns, et, dir, peerAddr, peerName, names)
}

// PeerScopedProcsNamedInInstance returns the subset of PeerScopedProcsInInstance
// whose endpoint name appears in names. Every scoped lifecycle delivery passes
// through the compiled bus filter with no bypass.
func (s *Server) PeerScopedProcsNamedInInstance(instance string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	if len(names) == 0 {
		return nil
	}
	procs := s.PeerScopedProcsInInstance(instance, ns, et, dir, peerAddr, peerName)
	if len(procs) == 0 {
		return nil
	}
	kept := procs[:0]
	for _, proc := range procs {
		if slices.Contains(names, proc.Name()) {
			kept = append(kept, proc)
		}
	}
	return kept
}

// PeerScopedProcsBind returns the subset of subscribed processes in names
// admitted for peerAddr in the default network instance.
func (s *Server) PeerScopedProcsBind(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	return s.PeerScopedProcsBindInInstance("", ns, et, dir, peerAddr, peerName, names)
}

// PeerScopedProcsBindInInstance returns the subset of subscribed processes in
// names admitted either by the current compiled DeliveryGraph or (for
// pre-publish peer-attach delivery while the peer's new send block is staged)
// by the endpoint's own compiled receive filter for (instance, peerAddr).
func (s *Server) PeerScopedProcsBindInInstance(instance string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	if s.subscriptions == nil {
		return nil
	}
	if len(names) == 0 {
		return nil
	}
	procs := s.subscriptions.getMatching(ns, et, dir, peerAddr, peerName)
	if len(procs) == 0 {
		return nil
	}
	norm := normalizePeerInstance(instance)
	g := s.DeliveryGraph()
	granted := g.ReceiversInInstance(norm, ns, et, dir, peerAddr)
	var preview *busgraph.DeliveryGraph
	previewLoaded := false
	kept := procs[:0]
	for _, proc := range procs {
		if !procPermittedForInstance(proc, norm) {
			continue
		}
		name := proc.Name()
		if !slices.Contains(names, name) {
			continue
		}
		if slices.Contains(granted, name) {
			kept = append(kept, proc)
			continue
		}
		if g.EndpointAcceptsFromInInstance(norm, peerAddr, name, ns, et) {
			kept = append(kept, proc)
			continue
		}
		if !previewLoaded {
			previewLoaded = true
			if cand, err := s.PreviewDeliveryGraph(g.Namespace(), g.DisseminationPeers()); err == nil {
				preview = cand
			}
		}
		if preview != nil && (slices.Contains(preview.ReceiversInInstance(norm, ns, et, dir, peerAddr), name) || preview.EndpointAcceptsFromInInstance(norm, peerAddr, name, ns, et)) {
			kept = append(kept, proc)
		}
	}
	return kept
}

// PeerScopedProcsUnbind returns the subset of subscribed processes in names
// admitted for peerAddr in the default network instance.
func (s *Server) PeerScopedProcsUnbind(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	return s.PeerScopedProcsUnbindInInstance("", ns, et, dir, peerAddr, peerName, names)
}

// PeerScopedProcsUnbindInInstance returns the subset of subscribed processes in
// names admitted by either the current compiled DeliveryGraph or the
// immediately preceding DeliveryGraph for (instance, peerAddr).
func (s *Server) PeerScopedProcsUnbindInInstance(instance string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	if s.subscriptions == nil {
		return nil
	}
	if len(names) == 0 {
		return nil
	}
	procs := s.subscriptions.getMatching(ns, et, dir, peerAddr, peerName)
	if len(procs) == 0 {
		return nil
	}
	norm := normalizePeerInstance(instance)
	cur := s.DeliveryGraph().ReceiversInInstance(norm, ns, et, dir, peerAddr)
	var prev []string
	if pg := s.prevDeliveryGraph.Load(); pg != nil {
		prev = pg.ReceiversInInstance(norm, ns, et, dir, peerAddr)
	}
	kept := procs[:0]
	for _, proc := range procs {
		if !procPermittedForInstance(proc, norm) {
			continue
		}
		name := proc.Name()
		if !slices.Contains(names, name) {
			continue
		}
		if slices.Contains(cur, name) || slices.Contains(prev, name) {
			kept = append(kept, proc)
		}
	}
	return kept
}
