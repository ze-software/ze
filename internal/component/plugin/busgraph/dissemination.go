// Design: docs/architecture/api/architecture.md -- peer dissemination ownership.
// Related: delivery_graph.go -- the immutable compiled-bus delivery index.
// Related: dissemination_validate.go -- complete compiled-bus dissemination validation.
package busgraph

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"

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
	norm := NormalizePeerInstance(instance)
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
	return g.peerMatchesSessionFactsKey(peerKey{instance: NormalizePeerInstance(instance), addr: peer}, scope)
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

// DisseminationReceive reports whether (instance, peerAddr) grants process all
// required event tokens in g.
func (g *DeliveryGraph) DisseminationReceive(instance, peerAddr, process string, required []string) bool {
	if g == nil {
		return false
	}
	return g.disseminationReceiveKey(peerKey{instance: NormalizePeerInstance(instance), addr: peerAddr}, process, required)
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

// RelabelDisseminationSource gives published node i its unique graph label, and
// a path of its own when it has none, preserving its network-instance scope.
func RelabelDisseminationSource(source *DeliveryPeer, ns string, i int, tb *textbuf.Buffer) {
	inst := DeliveryPeerInstance(source)
	source.NetworkInstance = inst
	source.Addr = DisseminationSourceLabel(i)
	if source.Path == "" {
		tb.Reset()
		if inst != "" {
			tb.Str(NetworkInstancePathPrefix).Str(inst)
		}
		source.Path = tb.Byte('/').Str(ns).Str("/source-").Int(int64(i)).String()
		source.SecondaryPaths = nil
	}
}

// DisseminationSourceLabel returns the canonical synthetic address label
// ("source-<i>") assigned to published dissemination node i.
func DisseminationSourceLabel(i int) string {
	var tb textbuf.Buffer
	return tb.Str("source-").Int(int64(i)).String()
}

// DisseminationNodeIndex answers the index of the one published node that peer
// is: the only node on peer's path, not source-only, and equal to peer in every
// field but the address the role graph relabels. Compiling peer as
// "destination" beside the other nodes then compiles the role graph's inputs in
// another order, and compileBus sorts its participants by path. Any other destination
// (no path, absent, sharing its path with another node, or differing) answers
// false and keeps its isolated build. peer MUST carry SourceOnly false, as the
// isolated build forces it.
func (g *DeliveryGraph) DisseminationNodeIndex(peer *DeliveryPeer) (int, bool) {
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
	destination := CloneDeliveryPeers([]DeliveryPeer{*peer})[0]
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
	_, ok := g.DisseminationNodeIndex(&destination)
	return ok
}

// SortBusEndpointInputs orders endpoints by path and name, in place, so that two
// collections of one declaration set compare equal: the process manager lists
// its processes in map order.
func SortBusEndpointInputs(endpoints []BusParticipantInput) []BusParticipantInput {
	slices.SortFunc(endpoints, func(a, b BusParticipantInput) int {
		return cmp.Or(strings.Compare(a.Path, b.Path), strings.Compare(a.EndpointName, b.EndpointName))
	})
	return endpoints
}
