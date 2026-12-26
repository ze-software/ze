// Design: docs/architecture/api/architecture.md -- peer dissemination ownership.
// Related: delivery_graph.go -- the immutable compiled-bus delivery index.
// Related: startup_claims.go -- aliases and authenticated Stage 1 declarations.
package server

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// DisseminationProcess is one configured process's declaration snapshot. It is
// raw configuration input, not permission or process-lifetime authority. The
// caller MUST keep it unchanged while resolving the graph. Separate configured
// names remain separate instances even when they use one implementation.
type DisseminationProcess struct {
	Name              string
	Claims            []string
	ClaimSessionScope []rpc.FilterSessionFact
	Declarations      []rpc.DisseminationDecl
}

// DisseminationOwner identifies one configuration's effective peer-output
// owner. Its zero value means no eligible configured owner; IsSet names that
// intentional absence. It does not authenticate a running process lifetime.
// Immutable and safe for concurrent use.
type DisseminationOwner struct {
	name     string
	explicit bool
}

// IsSet reports whether the configuration supplies one eligible owner.
func (owner DisseminationOwner) IsSet() bool { return owner.name != "" }

// Name answers the configured instance, never its implementation alias.
func (owner DisseminationOwner) Name() string { return owner.name }

// Explicit reports whether the owner declares a Claim of this role.
func (owner DisseminationOwner) Explicit() bool { return owner.explicit }

// ResolveDisseminationOwner resolves a destination in the default network
// instance from one immutable graph. Complete compiled-bus grants are required
// on the same process's source and destination within that network instance.
// One eligible claimant supersedes ordinary owners. Ambiguity in the winning
// class is refused, never ordered by declarations. Safe for concurrent use.
func (g *DeliveryGraph) ResolveDisseminationOwner(peer, role string, processes []DisseminationProcess) (DisseminationOwner, error) {
	return g.ResolveDisseminationOwnerInInstance("", peer, role, processes)
}

// ResolveDisseminationOwnerInInstance resolves a destination in instance from
// one immutable graph. Source and destination matching are strictly restricted
// to the same network instance, while DisseminationProcess.Name remains
// single-name. Safe for concurrent use.
func (g *DeliveryGraph) ResolveDisseminationOwnerInInstance(instance, peer, role string, processes []DisseminationProcess) (DisseminationOwner, error) {
	norm := normalizePeerInstance(instance)
	pk := peerKey{instance: norm, addr: peer}
	var ordinary, explicit []string
	peerRIBFromDisabled := g.PeerRIBFromDisabledAddrInInstance(norm, peer)
	for i := range processes {
		process := &processes[i]
		if process.Name == "" {
			return DisseminationOwner{}, fmt.Errorf("dissemination role %q has an unnamed configured process", role)
		}
		if err := registry.CheckDisseminationDeclarations(process.Name, process.Declarations); err != nil {
			return DisseminationOwner{}, err
		}
		if err := registry.CheckDisseminationEvents(process.Name, process.Declarations); err != nil {
			return DisseminationOwner{}, err
		}
		if !g.peerMatchesSessionFactsKey(pk, process.ClaimSessionScope) {
			continue
		}
		for j := range process.Declarations {
			decl := &process.Declarations[j]
			if decl.Namespace != g.namespace {
				continue
			}
			if decl.Role != role {
				continue
			}
			isExplicit := slices.Contains(process.Claims, role)
			if !isExplicit && peerRIBFromDisabled {
				continue
			}
			if !g.disseminationDestinationKey(pk, process.Name, decl) {
				continue
			}
			if !g.disseminationSourceInInstance(norm, process.Name, decl) {
				continue
			}
			if isExplicit {
				explicit = appendDisseminationOwner(explicit, process.Name)
				continue
			}
			ordinary = appendDisseminationOwner(ordinary, process.Name)
		}
	}
	if len(explicit) > 0 {
		return g.disseminationWinnerKey(pk, role, explicit, true)
	}
	return g.disseminationWinnerKey(pk, role, ordinary, false)
}

// PeerMatchesSessionScope reports whether the session of peer in the default
// network instance has every fact of scope, a registered ClaimSessionScope or
// ReplaySourceScope. An empty scope holds every session.
func (g *DeliveryGraph) PeerMatchesSessionScope(peer string, scope []rpc.FilterSessionFact) bool {
	return g.PeerMatchesSessionScopeInInstance("", peer, scope)
}

// PeerMatchesSessionScopeInInstance reports whether (instance, peer) has every
// fact of scope. An empty scope holds every session.
func (g *DeliveryGraph) PeerMatchesSessionScopeInInstance(instance, peer string, scope []rpc.FilterSessionFact) bool {
	return g.peerMatchesSessionFactsKey(peerKey{instance: normalizePeerInstance(instance), addr: peer}, scope)
}

func (g *DeliveryGraph) peerMatchesSessionFactsKey(pk peerKey, scope []rpc.FilterSessionFact) bool {
	return g.peerMatchesSessionFactsPD(g.peers[pk], scope)
}

func (g *DeliveryGraph) peerMatchesSessionFactsPD(pd *peerDelivery, scope []rpc.FilterSessionFact) bool {
	if len(scope) == 0 {
		return true
	}
	// refuse-by-default: guards DeliveryGraph.ResolveDisseminationOwner -- absent session facts keep scope unconstrained.
	if pd == nil {
		return true
	}
	if len(pd.sessionFacts) == 0 {
		return true
	}
	for _, fact := range scope {
		val, known := pd.sessionFacts[fact.Fact]
		if !known {
			return false
		}
		if len(fact.Values) > 0 && !slices.Contains(fact.Values, val) {
			return false
		}
	}
	return true
}

func appendDisseminationOwner(owners []string, name string) []string {
	if slices.Contains(owners, name) {
		return owners
	}
	return append(owners, name)
}

func (g *DeliveryGraph) disseminationWinnerKey(pk peerKey, role string, names []string, explicit bool) (DisseminationOwner, error) {
	if len(names) == 0 {
		return DisseminationOwner{}, nil
	}
	if len(names) == 1 {
		return DisseminationOwner{name: names[0], explicit: explicit}, nil
	}
	slices.Sort(names)
	return DisseminationOwner{}, fmt.Errorf("peer %q has conflicting processes %q for dissemination role %q", g.peerDisplayNameKey(pk), names, role)
}

// peerDisplayNameKey names pk in a refusal by what the operator configured: its
// name, else its bus path, else the address key it was resolved under.
func (g *DeliveryGraph) peerDisplayNameKey(pk peerKey) string {
	destination := g.peers[pk]
	if destination == nil {
		return pk.addr
	}
	if destination.name != "" {
		return destination.name
	}
	if destination.path != "" {
		return destination.path
	}
	return pk.addr
}

func (g *DeliveryGraph) disseminationSourceInInstance(normInstance, process string, decl *rpc.DisseminationDecl) bool {
	for _, pk := range g.order {
		if pk.instance != normInstance {
			continue
		}
		if g.disseminationReceiveKey(pk, process, decl.SourceReceive) {
			return true
		}
	}
	for _, pk := range g.sourceOnlyOrder {
		if pk.instance != normInstance {
			continue
		}
		if g.disseminationReceivePD(g.sourceOnlyPeers[pk], process, decl.SourceReceive) {
			return true
		}
	}
	return false
}

func (g *DeliveryGraph) disseminationDestinationKey(pk peerKey, process string, decl *rpc.DisseminationDecl) bool {
	if !g.disseminationReceiveKey(pk, process, decl.DestinationReceive) {
		return false
	}
	for _, required := range decl.DestinationSend {
		if !g.MaySendInInstance(pk.instance, pk.addr, process, required) {
			return false
		}
	}
	return true
}

func (g *DeliveryGraph) disseminationReceiveKey(pk peerKey, process string, required []string) bool {
	return g.disseminationReceivePD(g.peers[pk], process, required)
}

func (g *DeliveryGraph) disseminationReceivePD(pd *peerDelivery, process string, required []string) bool {
	if pd == nil {
		return false
	}
	for _, token := range required {
		name, direction, known := events.SplitTypeToken(g.namespace, token)
		if !known {
			return false
		}
		if !g.disseminationReceivesPD(pd, process, events.LookupEventTypeID(name), direction) {
			return false
		}
	}
	return len(required) > 0
}

func (g *DeliveryGraph) peerHasProcessKey(pk peerKey, process string) bool {
	destination := g.peers[pk]
	if destination == nil {
		return false
	}
	return slices.Contains(destination.allProcs, process)
}

func (g *DeliveryGraph) disseminationReceivesPD(pd *peerDelivery, process string, event events.EventTypeID, direction events.Direction) bool {
	// This direction is parsed from an external declaration; unknown values
	// grant nothing. Every named event direction is handled explicitly.
	switch direction {
	case events.DirReceived, events.DirSent:
		return slices.Contains(pd.receive[deliveryKey{ns: g.ns, et: event, dir: direction}], process)
	case events.DirBoth:
		if !slices.Contains(pd.receive[deliveryKey{ns: g.ns, et: event, dir: events.DirReceived}], process) {
			return false
		}
		return slices.Contains(pd.receive[deliveryKey{ns: g.ns, et: event, dir: events.DirSent}], process)
	case events.DirUnspecified:
		return false
	default:
		return false
	}
}

// ResolveDisseminationOwner reads prospective declarations under configured
// names for the default network instance, using a runtime declaration when one
// exists. Callers that authorize a write MUST separately authenticate and
// recheck that process's live lifetime.
func (s *Server) ResolveDisseminationOwner(peer, role string) (DisseminationOwner, error) {
	return s.ResolveDisseminationOwnerInInstance("", peer, role)
}

// ResolveDisseminationOwnerInInstance reads prospective declarations under
// configured names for instance. Safe for concurrent use.
func (s *Server) ResolveDisseminationOwnerInInstance(instance, peer, role string) (DisseminationOwner, error) {
	return s.DeliveryGraph().ResolveDisseminationOwnerInInstance(instance, peer, role, s.disseminationProcesses())
}

func (s *Server) disseminationProcesses() []DisseminationProcess {
	var processes []DisseminationProcess
	for _, prospective := range s.prospectivePlugins() {
		declaration := s.disseminationForPlugin(prospective)
		if len(declaration.Declarations) == 0 {
			continue
		}
		processes = append(processes, declaration)
	}
	return processes
}

func (s *Server) buildDeliveryGraphForPeers(namespace string, peers []DeliveryPeer, busCfg plugin.BusConfig) (*DeliveryGraph, error) {
	return s.disseminationGraphForPeers(namespace, peers, busCfg, false)
}

func (s *Server) disseminationGraphForPeers(namespace string, peers []DeliveryPeer, busCfg plugin.BusConfig, initialBoot bool) (*DeliveryGraph, error) {
	if busCfg.IsEmpty() {
		busCfg = s.BusConfig()
	}
	if initialBoot {
		var held []busTagSource
		endpoints := s.busEndpointInputs(namespace, busCfg, &held)
		return buildDeliveryGraph(namespace, peers, busCfg, endpoints, held)
	}
	endpoints := s.collectBusEndpointInputs(namespace, busCfg)
	return BuildDeliveryGraph(namespace, peers, busCfg, endpoints)
}

// ResolveDisseminationOwnerForPeer resolves one exact destination's grants,
// preserving all original source nodes even when peers share an IP address.
// This is a cold lifecycle lookup: it acquires process-manager locks and MUST
// NOT run under a socket writer lock, reactor lock or peer lock.
func (s *Server) ResolveDisseminationOwnerForPeer(peer DeliveryPeer, role string) (DisseminationOwner, error) { //nolint:gocritic // hugeParam: cold lifecycle lookup; value parameter matches Server dissemination API and isolates destination normalization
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
func (s *Server) ResolveDisseminationOwnerWithRIB(peer DeliveryPeer, role string) (DisseminationOwner, PeerRIBState, error) { //nolint:gocritic // hugeParam: cold lifecycle lookup; value copy isolates local destination normalization from caller
	published := s.DeliveryGraph()
	ns := published.namespace
	if ns == "" {
		ns = "bus"
	}
	busCfg := s.BusConfig()
	endpoints := sortBusEndpointInputs(s.collectBusEndpointInputs(ns, busCfg))
	peer.SourceOnly = false
	inst := deliveryPeerInstance(&peer)
	if node, ok := published.disseminationNodeIndex(&peer); ok {
		graph, err := s.roleGraph(published, ns, busCfg, endpoints)
		if err != nil {
			return DisseminationOwner{}, PeerRIBState{}, err
		}
		label := disseminationSourceLabel(node)
		owner, err := graph.ResolveDisseminationOwnerInInstance(inst, label, role, s.disseminationProcesses())
		if err != nil {
			return DisseminationOwner{}, PeerRIBState{}, err
		}
		return owner, graph.PeerRIBStateInInstance(inst, label), nil
	}
	return s.resolveIsolatedDisseminationOwner(published, ns, &peer, role, busCfg, endpoints)
}

// resolveIsolatedDisseminationOwner compiles peer as "destination" beside every
// other published node relabelled "source-<i>", and resolves it there. peer
// is the caller's own copy, relabelled in place.
func (s *Server) resolveIsolatedDisseminationOwner(
	published *DeliveryGraph, ns string, peer *DeliveryPeer, role string,
	busCfg plugin.BusConfig, endpoints []BusParticipantInput,
) (DisseminationOwner, PeerRIBState, error) {
	peers := make([]DeliveryPeer, 0, len(published.disseminationPeers)+1)
	var tb textbuf.Buffer
	for i := range published.disseminationPeers {
		source := published.disseminationPeers[i]
		if peer.Path != "" && source.Path == peer.Path {
			continue
		}
		relabelDisseminationSource(&source, ns, i, &tb)
		peers = append(peers, source)
	}
	inst := deliveryPeerInstance(peer)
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
	built, err := BuildDeliveryGraph(ns, peers, busCfg, endpoints)
	if err != nil {
		return DisseminationOwner{}, PeerRIBState{}, err
	}
	owner, err := built.ResolveDisseminationOwnerInInstance(inst, "destination", role, s.disseminationProcesses())
	if err != nil {
		return DisseminationOwner{}, PeerRIBState{}, err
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
	published *DeliveryGraph
	busCfg    plugin.BusConfig
	endpoints []BusParticipantInput
	ready     chan struct{}
	graph     *DeliveryGraph
	err       error
}

func (entry *sharedRoleGraph) compiledFrom(published *DeliveryGraph, busCfg plugin.BusConfig, endpoints []BusParticipantInput) bool {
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
func (s *Server) roleGraph(published *DeliveryGraph, ns string, busCfg plugin.BusConfig, endpoints []BusParticipantInput) (*DeliveryGraph, error) {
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
	peers := cloneDeliveryPeers(published.disseminationPeers)
	var tb textbuf.Buffer
	for i := range peers {
		relabelDisseminationSource(&peers[i], ns, i, &tb)
	}
	entry.graph, entry.err = BuildDeliveryGraph(ns, peers, busCfg, endpoints)
	return entry.graph, entry.err
}

// relabelDisseminationSource gives published node i its unique graph label, and
// a path of its own when it has none, preserving its network-instance scope.
func relabelDisseminationSource(source *DeliveryPeer, ns string, i int, tb *textbuf.Buffer) {
	inst := deliveryPeerInstance(source)
	source.NetworkInstance = inst
	source.Addr = disseminationSourceLabel(i)
	if source.Path == "" {
		tb.Reset()
		if inst != "" {
			tb.Str(networkInstancePathPrefix).Str(inst)
		}
		source.Path = tb.Byte('/').Str(ns).Str("/source-").Int(int64(i)).String()
		source.SecondaryPaths = nil
	}
}

func disseminationSourceLabel(i int) string {
	var tb textbuf.Buffer
	return tb.Str("source-").Int(int64(i)).String()
}

// disseminationNodeIndex answers the index of the one published node that peer
// is: the only node on peer's path, not source-only, and equal to peer in every
// field but the address the role graph relabels. Compiling peer as
// "destination" beside the other nodes then compiles the role graph's inputs in
// another order, and compileBus sorts its participants by path. Any other destination
// (no path, absent, sharing its path with another node, or differing) answers
// false and keeps its isolated build. peer MUST carry SourceOnly false, as the
// isolated build forces it.
func (g *DeliveryGraph) disseminationNodeIndex(peer *DeliveryPeer) (int, bool) {
	if peer.Path == "" {
		return 0, false
	}
	node := -1
	for i := range g.disseminationPeers {
		if g.disseminationPeers[i].Path != peer.Path {
			continue
		}
		if node >= 0 {
			return 0, false
		}
		node = i
	}
	if node < 0 {
		return 0, false
	}
	published := g.disseminationPeers[node]
	if published.SourceOnly {
		return 0, false
	}
	// The published nodes are clones. Cloning peer the same way gives both one
	// form of the one collection Clone rebuilds, BusDirectionBlock.Messages
	// (empty becomes absent); every other slice and map keeps its form, so an
	// empty one and an absent one still differ, and peer then compiles alone.
	destination := cloneDeliveryPeers([]DeliveryPeer{*peer})[0]
	destination.Addr = published.Addr
	if !reflect.DeepEqual(destination, published) {
		return 0, false
	}
	return node, true
}

// HoldsNode reports whether peer, as a destination, is exactly one node of g, so
// that ResolveDisseminationOwnerWithRIB answers it from the role graph shared by
// its generation rather than from a compile of its own. Safe for concurrent use.
func (g *DeliveryGraph) HoldsNode(peer *DeliveryPeer) bool {
	if g == nil {
		return false
	}
	if peer == nil {
		return false
	}
	destination := *peer
	destination.SourceOnly = false
	_, ok := g.disseminationNodeIndex(&destination)
	return ok
}

// sortBusEndpointInputs orders endpoints by path and name, in place, so that two
// collections of one declaration set compare equal: the process manager lists
// its processes in map order.
func sortBusEndpointInputs(endpoints []BusParticipantInput) []BusParticipantInput {
	slices.SortFunc(endpoints, func(a, b BusParticipantInput) int {
		return cmp.Or(strings.Compare(a.Path, b.Path), strings.Compare(a.EndpointName, b.EndpointName))
	})
	return endpoints
}

// ValidateDisseminationBindings applies the same complete-grant gate to
// authenticated runtime declarations, including third-party processes.
func (s *Server) ValidateDisseminationBindings() error {
	graph := s.DeliveryGraph()
	peers := cloneDeliveryPeers(graph.disseminationPeers)
	var tb textbuf.Buffer
	for i := range peers {
		inst := deliveryPeerInstance(&peers[i])
		peers[i].NetworkInstance = inst
		peers[i].Addr = tb.Reset().Str("peer-").Int(int64(i)).String()
		if peers[i].Path == "" {
			tb.Reset()
			if inst != "" {
				tb.Str(networkInstancePathPrefix).Str(inst)
			}
			peers[i].Path = tb.Byte('/').Str(graph.namespace).Str("/peer-").Int(int64(i)).String()
			peers[i].SecondaryPaths = nil
		}
	}
	built, err := s.buildDeliveryGraphForPeers(graph.namespace, peers, plugin.BusConfig{})
	if err != nil {
		return err
	}
	return built.ValidateDisseminationBindings(s.disseminationProcesses())
}

// ResolveDisseminationOwners verifies a complete candidate before publication.
// Peer keys MUST distinguish exact configured peers. Runtime declarations,
// including an empty claim or declaration list, supersede compiled metadata.
// Callers MUST hold no reactor or peer lock while this reads declarations.
func (s *Server) ResolveDisseminationOwners(namespace, role string, peers []DeliveryPeer) (map[string]DisseminationOwner, error) {
	owners, _, err := s.ResolveDisseminationOwnersWithRIB(namespace, role, peers)
	return owners, err
}

// ResolveDisseminationOwnersWithRIB verifies a complete candidate before
// publication and returns both the resolved DisseminationOwner and compiled
// PeerRIBState for every non-source-only peer from one immutable graph.
// Callers MUST hold no reactor or peer lock while this reads declarations.
func (s *Server) ResolveDisseminationOwnersWithRIB(
	namespace, role string,
	peers []DeliveryPeer,
) (map[string]DisseminationOwner, map[string]PeerRIBState, error) {
	graph, err := s.buildDeliveryGraphForPeers(namespace, peers, plugin.BusConfig{})
	if err != nil {
		return nil, nil, err
	}
	processes := s.disseminationProcesses()
	if err := graph.ValidateDisseminationBindings(processes); err != nil {
		return nil, nil, err
	}
	owners := make(map[string]DisseminationOwner, len(peers))
	ribStates := make(map[string]PeerRIBState, len(peers))
	for i := range peers {
		if peers[i].SourceOnly {
			continue
		}
		inst := deliveryPeerInstance(&peers[i])
		owner, err := graph.ResolveDisseminationOwnerInInstance(inst, peers[i].Addr, role, processes)
		if err != nil {
			return nil, nil, err
		}
		owners[peers[i].Addr] = owner
		ribStates[peers[i].Addr] = graph.PeerRIBStateInInstance(inst, peers[i].Addr)
	}
	return owners, ribStates, nil
}

func (s *Server) disseminationForPlugin(prospective prospectivePlugin) DisseminationProcess {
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
				return DisseminationProcess{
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
				return DisseminationProcess{
					Name:              prospective.process,
					Claims:            declaration.Claims,
					ClaimSessionScope: slices.Clone(declaration.ClaimSessionScope),
					Declarations:      declaration.Dissemination,
				}
			}
		}
	}
	return DisseminationProcess{Name: prospective.process}
}
