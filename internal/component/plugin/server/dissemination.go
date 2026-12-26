// Design: docs/architecture/api/architecture.md -- Server peer dissemination wrappers and shared role-graph cache.
// Related: delivery_graph.go -- atomic delivery-graph lifecycle on Server.
// Related: ../busgraph/dissemination.go -- pure peer dissemination ownership resolution.
// Related: startup_claims.go -- aliases and authenticated Stage 1 declarations.
package server

import (
	"reflect"
	"slices"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ResolveDisseminationOwner reads prospective declarations under configured
// names for the default network instance, using a runtime declaration when one
// exists. Callers that authorize a write MUST separately authenticate and
// recheck that process's live lifetime.
func (s *Server) ResolveDisseminationOwner(peer, role string) (busgraph.DisseminationOwner, error) {
	return s.ResolveDisseminationOwnerInInstance("", peer, role)
}

// ResolveDisseminationOwnerInInstance reads prospective declarations under
// configured names for instance. Safe for concurrent use.
func (s *Server) ResolveDisseminationOwnerInInstance(instance, peer, role string) (busgraph.DisseminationOwner, error) {
	return s.DeliveryGraph().ResolveDisseminationOwnerInInstance(instance, peer, role, s.disseminationProcesses())
}

func (s *Server) disseminationProcesses() []busgraph.DisseminationProcess {
	var processes []busgraph.DisseminationProcess
	for _, prospective := range s.prospectivePlugins() {
		declaration := s.disseminationForPlugin(prospective)
		if len(declaration.Declarations) == 0 {
			continue
		}
		processes = append(processes, declaration)
	}
	return processes
}

func (s *Server) buildDeliveryGraphForPeers(namespace string, peers []busgraph.DeliveryPeer, busCfg plugin.BusConfig) (*busgraph.DeliveryGraph, error) {
	return s.disseminationGraphForPeers(namespace, peers, busCfg, false)
}

func (s *Server) disseminationGraphForPeers(namespace string, peers []busgraph.DeliveryPeer, busCfg plugin.BusConfig, initialBoot bool) (*busgraph.DeliveryGraph, error) {
	if busCfg.IsEmpty() {
		busCfg = s.BusConfig()
	}
	if initialBoot {
		var held []busgraph.BusTagSource
		endpoints := s.busEndpointInputs(namespace, busCfg, &held)
		return busgraph.BuildDeliveryGraphWithHeldTags(namespace, peers, busCfg, endpoints, held)
	}
	endpoints := s.collectBusEndpointInputs(namespace, busCfg)
	return busgraph.BuildDeliveryGraph(namespace, peers, busCfg, endpoints)
}

// ResolveDisseminationOwnerForPeer resolves one exact destination's grants,
// preserving all original source nodes even when peers share an IP address.
// This is a cold lifecycle lookup: it acquires process-manager locks and MUST
// NOT run under a socket writer lock, reactor lock or peer lock.
func (s *Server) ResolveDisseminationOwnerForPeer(peer busgraph.DeliveryPeer, role string) (busgraph.DisseminationOwner, error) { //nolint:gocritic // hugeParam: cold lifecycle lookup; value parameter matches Server dissemination API and isolates destination normalization
	owner, _, err := s.ResolveDisseminationOwnerWithRIB(peer, role)
	return owner, err
}

// ResolveDisseminationOwnerWithRIB resolves one exact destination's grants and
// returns both its DisseminationOwner and its compiled PeerRIBState from the
// same immutable graph snapshot. Preserves all original source nodes (including
// source-only dynamic group templates) even when peers share an IP address.
//
// A destination that is one node of the published set reads the role graph
// compiled once over that set (roleGraph), so every session of one
// input generation shares one compile. Any other destination (an unpublished
// dynamic peer, a reload candidate or node whose settings differ) is compiled
// in its own isolated graph. For the same inputs both answer the same, with one
// exception: siblings under one ParentPath that carry different ParentBus
// blocks, where the build takes the first sibling's block. The shared graph
// keeps the published order, so its answer is the one the live graph gives.
// This is a cold lifecycle lookup and MUST NOT run under a socket writer lock,
// reactor lock, or peer lock. Safe for concurrent use.
func (s *Server) ResolveDisseminationOwnerWithRIB(peer busgraph.DeliveryPeer, role string) (busgraph.DisseminationOwner, busgraph.PeerRIBState, error) { //nolint:gocritic // hugeParam: cold lifecycle lookup; value copy isolates local destination normalization from caller
	published := s.DeliveryGraph()
	ns := published.Namespace()
	if ns == "" {
		ns = "bus"
	}
	busCfg := s.BusConfig()
	endpoints := busgraph.SortBusEndpointInputs(s.collectBusEndpointInputs(ns, busCfg))
	peer.SourceOnly = false
	inst := busgraph.DeliveryPeerInstance(&peer)
	if node, ok := published.DisseminationNodeIndex(&peer); ok {
		graph, err := s.roleGraph(published, ns, busCfg, endpoints)
		if err != nil {
			return busgraph.DisseminationOwner{}, busgraph.PeerRIBState{}, err
		}
		label := busgraph.DisseminationSourceLabel(node)
		owner, err := graph.ResolveDisseminationOwnerInInstance(inst, label, role, s.disseminationProcesses())
		if err != nil {
			return busgraph.DisseminationOwner{}, busgraph.PeerRIBState{}, err
		}
		return owner, graph.PeerRIBStateInInstance(inst, label), nil
	}
	return s.resolveIsolatedDisseminationOwner(published, ns, &peer, role, busCfg, endpoints)
}

// resolveIsolatedDisseminationOwner compiles peer as "destination" beside every
// other published node relabelled "source-<i>", and resolves it there. peer
// is the caller's own copy, relabelled in place.
func (s *Server) resolveIsolatedDisseminationOwner(
	published *busgraph.DeliveryGraph, ns string, peer *busgraph.DeliveryPeer, role string,
	busCfg plugin.BusConfig, endpoints []busgraph.BusParticipantInput,
) (busgraph.DisseminationOwner, busgraph.PeerRIBState, error) {
	publishedPeers := published.DisseminationPeers()
	peers := make([]busgraph.DeliveryPeer, 0, len(publishedPeers)+1)
	var tb textbuf.Buffer
	for i := range publishedPeers {
		source := publishedPeers[i]
		if peer.Path != "" && source.Path == peer.Path {
			continue
		}
		busgraph.RelabelDisseminationSource(&source, ns, i, &tb)
		peers = append(peers, source)
	}
	inst := busgraph.DeliveryPeerInstance(peer)
	peer.NetworkInstance = inst
	peer.Addr = "destination"
	if peer.Path == "" {
		tb.Reset()
		if inst != "" {
			tb.Str(networkInstancePathPrefix).Str(inst)
		}
		peer.Path = tb.Byte('/').Str(ns).Str("/destination").String()
		peer.SecondaryPaths = nil
	}
	peers = append(peers, *peer)
	built, err := busgraph.BuildDeliveryGraph(ns, peers, busCfg, endpoints)
	if err != nil {
		return busgraph.DisseminationOwner{}, busgraph.PeerRIBState{}, err
	}
	owner, err := built.ResolveDisseminationOwnerInInstance(inst, "destination", role, s.disseminationProcesses())
	if err != nil {
		return busgraph.DisseminationOwner{}, busgraph.PeerRIBState{}, err
	}
	return owner, built.PeerRIBStateInInstance(inst, "destination"), nil
}

// sharedRoleGraph is the role graph compiled over one published node set:
// every node relabelled "source-<i>" so that peers sharing an address keep
// their own node. Its key is every input of the isolated build except the
// destination: the published graph (immutable, so its pointer names its node
// set and namespace), the central bus configuration and the endpoint
// declarations. The last two are compared by content, because a declaration
// can change without a republish. A process lifetime's declaration slices are
// replaced when it registers, never edited in place, so the content compared
// is the content compiled.
//
// The key omits two process-global registries the compile also reads: the
// event message registry (the message catalog and its event IDs) and the
// plugin registry (the namespace's default declarations). Neither has a
// generation to compare, and both change only while a process registers. A
// resolution inside that window, between a process's new declaration and the
// registration of its declared messages, can compile before those messages
// exist and keep that answer until the published graph, the bus configuration
// or a declaration next changes, as the live graph keeps the answer of its
// own last compile.
//
// The key fields are set before the entry is shared and never change. graph
// and err are written once, by the caller that compiles, before ready closes;
// read them only after <-ready.
type sharedRoleGraph struct {
	published *busgraph.DeliveryGraph
	busCfg    plugin.BusConfig
	endpoints []busgraph.BusParticipantInput
	ready     chan struct{}
	graph     *busgraph.DeliveryGraph
	err       error
}

func (entry *sharedRoleGraph) compiledFrom(published *busgraph.DeliveryGraph, busCfg plugin.BusConfig, endpoints []busgraph.BusParticipantInput) bool {
	if entry == nil {
		return false
	}
	if entry.published != published {
		return false
	}
	if !reflect.DeepEqual(entry.busCfg, busCfg) {
		return false
	}
	return reflect.DeepEqual(entry.endpoints, endpoints)
}

// roleGraph answers the role graph of published, busCfg and endpoints. A caller
// whose key matches a shared entry, compiled or still compiling, waits on that
// entry's one compile and shares its result, a compile error included:
// compileBus sorts its participants by path and names them by path, so the
// error is the isolated build's too. A caller with another key compiles in its
// own goroutine without waiting behind anyone. Its entry is shared only when
// published is still the live graph, so a caller that read an older graph just
// before a republish never evicts the newer entry; the entry it replaces stays
// shared beside it, for callers that read the graph just before the swap.
// roleGraphMu guards roleGraphs only and is never held across a compile.
// Safe for concurrent use.
func (s *Server) roleGraph(published *busgraph.DeliveryGraph, ns string, busCfg plugin.BusConfig, endpoints []busgraph.BusParticipantInput) (*busgraph.DeliveryGraph, error) {
	s.roleGraphMu.Lock()
	for _, entry := range s.roleGraphs {
		if entry.compiledFrom(published, busCfg, endpoints) {
			s.roleGraphMu.Unlock()
			<-entry.ready
			return entry.graph, entry.err
		}
	}
	entry := &sharedRoleGraph{published: published, busCfg: busCfg, endpoints: endpoints, ready: make(chan struct{})}
	if published == s.DeliveryGraph() {
		s.roleGraphs[1] = s.roleGraphs[0]
		s.roleGraphs[0] = entry
	}
	s.roleGraphMu.Unlock()
	defer close(entry.ready)
	peers := published.DisseminationPeers()
	var tb textbuf.Buffer
	for i := range peers {
		busgraph.RelabelDisseminationSource(&peers[i], ns, i, &tb)
	}
	entry.graph, entry.err = busgraph.BuildDeliveryGraph(ns, peers, busCfg, endpoints)
	return entry.graph, entry.err
}

// ValidateDisseminationBindings applies the same complete-grant gate to
// authenticated runtime declarations, including third-party processes.
func (s *Server) ValidateDisseminationBindings() error {
	graph := s.DeliveryGraph()
	peers := graph.DisseminationPeers()
	var tb textbuf.Buffer
	for i := range peers {
		inst := busgraph.DeliveryPeerInstance(&peers[i])
		peers[i].NetworkInstance = inst
		peers[i].Addr = tb.Reset().Str("peer-").Int(int64(i)).String()
		if peers[i].Path == "" {
			tb.Reset()
			if inst != "" {
				tb.Str(networkInstancePathPrefix).Str(inst)
			}
			peers[i].Path = tb.Byte('/').Str(graph.Namespace()).Str("/peer-").Int(int64(i)).String()
			peers[i].SecondaryPaths = nil
		}
	}
	built, err := s.buildDeliveryGraphForPeers(graph.Namespace(), peers, plugin.BusConfig{})
	if err != nil {
		return err
	}
	return built.ValidateDisseminationBindings(s.disseminationProcesses())
}

// ResolveDisseminationOwners verifies a complete candidate before publication.
// Peer keys MUST distinguish exact configured peers. Runtime declarations,
// including an empty claim or declaration list, supersede compiled metadata.
// Callers MUST hold no reactor or peer lock while this reads declarations.
func (s *Server) ResolveDisseminationOwners(namespace, role string, peers []busgraph.DeliveryPeer) (map[string]busgraph.DisseminationOwner, error) {
	owners, _, err := s.ResolveDisseminationOwnersWithRIB(namespace, role, peers)
	return owners, err
}

// ResolveDisseminationOwnersWithRIB verifies a complete candidate before
// publication and returns both the resolved DisseminationOwner and compiled
// PeerRIBState for every non-source-only peer from one immutable graph.
// Callers MUST hold no reactor or peer lock while this reads declarations.
func (s *Server) ResolveDisseminationOwnersWithRIB(
	namespace, role string,
	peers []busgraph.DeliveryPeer,
) (map[string]busgraph.DisseminationOwner, map[string]busgraph.PeerRIBState, error) {
	graph, err := s.buildDeliveryGraphForPeers(namespace, peers, plugin.BusConfig{})
	if err != nil {
		return nil, nil, err
	}
	processes := s.disseminationProcesses()
	if err := graph.ValidateDisseminationBindings(processes); err != nil {
		return nil, nil, err
	}
	owners := make(map[string]busgraph.DisseminationOwner, len(peers))
	ribStates := make(map[string]busgraph.PeerRIBState, len(peers))
	for i := range peers {
		if peers[i].SourceOnly {
			continue
		}
		inst := busgraph.DeliveryPeerInstance(&peers[i])
		owner, err := graph.ResolveDisseminationOwnerInInstance(inst, peers[i].Addr, role, processes)
		if err != nil {
			return nil, nil, err
		}
		owners[peers[i].Addr] = owner
		ribStates[peers[i].Addr] = graph.PeerRIBStateInInstance(inst, peers[i].Addr)
	}
	return owners, ribStates, nil
}

func (s *Server) disseminationForPlugin(prospective prospectivePlugin) busgraph.DisseminationProcess {
	var scope []rpc.FilterSessionFact
	for _, name := range prospective.registry {
		if s := registry.ClaimSessionScopeFor(name); len(s) > 0 {
			scope = s
			break
		}
	}
	if manager := s.procManager.Load(); manager != nil {
		if proc := manager.Get(prospective.process); proc != nil {
			if declaration := proc.Registration(); declaration != nil {
				return busgraph.DisseminationProcess{
					Name:              prospective.process,
					Claims:            declaration.Claims,
					ClaimSessionScope: scope,
					Declarations:      declaration.Dissemination,
				}
			}
		}
	}
	for _, name := range prospective.registry {
		if declaration := registry.Lookup(name); declaration != nil {
			if len(declaration.Dissemination) > 0 {
				return busgraph.DisseminationProcess{
					Name:              prospective.process,
					Claims:            declaration.Claims,
					ClaimSessionScope: slices.Clone(declaration.ClaimSessionScope),
					Declarations:      declaration.Dissemination,
				}
			}
		}
	}
	return busgraph.DisseminationProcess{Name: prospective.process}
}
