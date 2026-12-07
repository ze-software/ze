// Design: docs/architecture/api/architecture.md -- peer dissemination ownership.
// Related: delivery_graph.go -- the immutable compiled-bus delivery index.
// Related: startup_claims.go -- aliases and authenticated Stage 1 declarations.
package server

import (
	"fmt"
	"slices"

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

// ResolveDisseminationOwner resolves a destination from one immutable graph.
// Complete compiled-bus grants are required on the same process's source and
// destination. One eligible claimant supersedes ordinary owners. Ambiguity in
// the winning class is refused, never ordered by declarations. Safe for
// concurrent use.
func (g *DeliveryGraph) ResolveDisseminationOwner(peer, role string, processes []DisseminationProcess) (DisseminationOwner, error) {
	var ordinary, explicit []string
	peerRIBFromDisabled := g.PeerRIBFromDisabledAddr(peer)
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
		if !g.peerMatchesSessionFacts(peer, process.ClaimSessionScope) {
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
			if !g.disseminationDestination(peer, process.Name, decl) {
				continue
			}
			if !g.disseminationSource(process.Name, decl) {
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
		return g.disseminationWinner(peer, role, explicit, true)
	}
	return g.disseminationWinner(peer, role, ordinary, false)
}

func (g *DeliveryGraph) peerMatchesSessionFacts(peer string, scope []rpc.FilterSessionFact) bool {
	return g.peerMatchesSessionFactsPD(g.peers[peer], scope)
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

func (g *DeliveryGraph) disseminationWinner(peer, role string, names []string, explicit bool) (DisseminationOwner, error) {
	if len(names) == 0 {
		return DisseminationOwner{}, nil
	}
	if len(names) == 1 {
		return DisseminationOwner{name: names[0], explicit: explicit}, nil
	}
	slices.Sort(names)
	name := peer
	if destination := g.peers[peer]; destination != nil {
		if destination.name != "" {
			name = destination.name
		}
	}
	return DisseminationOwner{}, fmt.Errorf("peer %q has conflicting processes %q for dissemination role %q", name, names, role)
}

func (g *DeliveryGraph) disseminationSource(process string, decl *rpc.DisseminationDecl) bool {
	for _, peer := range g.order {
		if g.disseminationReceive(peer, process, decl.SourceReceive) {
			return true
		}
	}
	for _, key := range g.sourceOnlyOrder {
		if g.disseminationReceivePD(g.sourceOnlyPeers[key], process, decl.SourceReceive) {
			return true
		}
	}
	return false
}

func (g *DeliveryGraph) disseminationDestination(peer, process string, decl *rpc.DisseminationDecl) bool {
	if !g.disseminationReceive(peer, process, decl.DestinationReceive) {
		return false
	}
	for _, required := range decl.DestinationSend {
		if !g.MaySend(peer, process, required) {
			return false
		}
	}
	return true
}

func (g *DeliveryGraph) disseminationReceive(peer, process string, required []string) bool {
	return g.disseminationReceivePD(g.peers[peer], process, required)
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

func (g *DeliveryGraph) peerHasProcess(peer, process string) bool {
	destination := g.peers[peer]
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
// names, using a runtime declaration when one exists. Callers that authorize a
// write MUST separately authenticate and recheck that process's live lifetime.
// It is a configuration/lifecycle lookup, not a per-route hot-path lookup.
func (s *Server) ResolveDisseminationOwner(peer, role string) (DisseminationOwner, error) {
	return s.DeliveryGraph().ResolveDisseminationOwner(peer, role, s.disseminationProcesses())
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
// This is a cold lifecycle lookup and MUST NOT run under a socket writer lock,
// reactor lock, or peer lock.
func (s *Server) ResolveDisseminationOwnerWithRIB(peer DeliveryPeer, role string) (DisseminationOwner, PeerRIBState, error) { //nolint:gocritic // hugeParam: cold lifecycle lookup; value copy isolates local destination normalization from caller
	graph := s.DeliveryGraph()
	ns := graph.namespace
	if ns == "" {
		ns = "bus"
	}
	peers := make([]DeliveryPeer, 0, len(graph.disseminationPeers)+1)
	var tb textbuf.Buffer
	for i := range graph.disseminationPeers {
		source := graph.disseminationPeers[i]
		if peer.Path != "" && source.Path == peer.Path {
			continue
		}
		source.Addr = tb.Reset().Str("source-").Int(int64(i)).String()
		if source.Path == "" {
			source.Path = tb.Reset().Byte('/').Str(ns).Str("/source-").Int(int64(i)).String()
			source.SecondaryPaths = nil
		}
		peers = append(peers, source)
	}
	peer.Addr = "destination"
	peer.SourceOnly = false
	if peer.Path == "" {
		peer.Path = tb.Reset().Byte('/').Str(ns).Str("/destination").String()
		peer.SecondaryPaths = nil
	}
	peers = append(peers, peer)
	built, err := s.buildDeliveryGraphForPeers(ns, peers, plugin.BusConfig{})
	if err != nil {
		return DisseminationOwner{}, PeerRIBState{}, err
	}
	owner, err := built.ResolveDisseminationOwner("destination", role, s.disseminationProcesses())
	if err != nil {
		return DisseminationOwner{}, PeerRIBState{}, err
	}
	return owner, built.PeerRIBState("destination"), nil
}

// ValidateDisseminationBindings applies the same complete-grant gate to
// authenticated runtime declarations, including third-party processes.
func (s *Server) ValidateDisseminationBindings() error {
	graph := s.DeliveryGraph()
	peers := cloneDeliveryPeers(graph.disseminationPeers)
	var tb textbuf.Buffer
	for i := range peers {
		peers[i].Addr = tb.Reset().Str("peer-").Int(int64(i)).String()
		if peers[i].Path == "" {
			peers[i].Path = tb.Reset().Byte('/').Str(graph.namespace).Str("/peer-").Int(int64(i)).String()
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
		owner, err := graph.ResolveDisseminationOwner(peers[i].Addr, role, processes)
		if err != nil {
			return nil, nil, err
		}
		owners[peers[i].Addr] = owner
		ribStates[peers[i].Addr] = graph.PeerRIBState(peers[i].Addr)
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
		if proc := manager.GetProcess(prospective.process); proc != nil {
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
