// Design: docs/architecture/config/apply-ordering.md -- operation graph solver
// Related: depgraph.go -- graph construction from constraint rules

package transaction

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrOperationCycle reports that graph dependencies contain a cycle.
var ErrOperationCycle = errors.New("operation dependency cycle")

// RoutingPriorities maps a routing protocol participant name to its configured
// RIB administrative distance (ascending order: lower values apply first in
// Phase 5b). Presence in the map identifies a participant as a routing protocol
// belonging to Phase 5b; absence means non-routing (Phase 5a). An explicit
// entry with value 0 represents a routing protocol with distance 0.
type RoutingPriorities map[string]int

// RoutingBucket identifies one Phase 5b routing distance step: a routing owner
// paired with one configured RIB administrative distance. Operations and VRFs
// sharing one (Owner, Distance) bucket apply in one step with zero intra-bucket
// stagger; distinct buckets stagger by DefaultRoutingStagger.
type RoutingBucket struct {
	Owner    string
	Distance int
}

// InstanceRoutingPriorities maps a routing participant name to per-instance
// RIB administrative distances keyed by canonical network instance ("" for
// default, or a named VRF label). When present for an owner, each operation's
// NetworkInstance resolves its own (Owner, Distance) bucket in Phase 5b.
type InstanceRoutingPriorities map[string]map[string]int

type participantRoutingBucket struct {
	Distance         int
	NetworkInstances []string
}

type routingPriorityResolver struct {
	owners    RoutingPriorities
	instances InstanceRoutingPriorities
}

// RoutingPrioritiesFromParticipants extracts the Phase 5b routing priority map
// from a transaction's participants.
func RoutingPrioritiesFromParticipants(participants []Participant) RoutingPriorities {
	var priorities RoutingPriorities
	for _, p := range participants {
		if !p.HasRoutingPriority() {
			continue
		}
		if priorities == nil {
			priorities = make(RoutingPriorities)
		}
		priorities[p.Name] = p.RoutingPriority
	}
	return priorities
}

// InstanceRoutingPrioritiesFromParticipants extracts per-instance Phase 5b
// routing distances from participants that declare InstanceRoutingPriorities.
func InstanceRoutingPrioritiesFromParticipants(participants []Participant) InstanceRoutingPriorities {
	var out InstanceRoutingPriorities
	for _, p := range participants {
		if len(p.InstanceRoutingPriorities) == 0 {
			continue
		}
		if out == nil {
			out = make(InstanceRoutingPriorities)
		}
		instMap := make(map[string]int, len(p.InstanceRoutingPriorities))
		for inst, dist := range p.InstanceRoutingPriorities {
			instMap[normalizeNetworkInstance(inst)] = dist
		}
		out[p.Name] = instMap
	}
	return out
}

// participantRoutingBuckets returns the distinct (distance, network-instances)
// buckets for p sorted by ascending distance. When p has zero or one distinct
// distance across its instances, NetworkInstances is nil so single-bucket and
// default routers send exact "{}" on routing-activate.
func participantRoutingBuckets(p Participant) []participantRoutingBucket {
	if !p.HasRoutingPriority() {
		return nil
	}
	if len(p.InstanceRoutingPriorities) == 0 {
		return []participantRoutingBucket{{Distance: p.RoutingPriority}}
	}
	byDistance := make(map[int][]string, len(p.InstanceRoutingPriorities))
	for inst, dist := range p.InstanceRoutingPriorities {
		byDistance[dist] = append(byDistance[dist], inst)
	}
	distances := make([]int, 0, len(byDistance))
	for dist := range byDistance {
		distances = append(distances, dist)
	}
	slices.Sort(distances)
	if len(distances) == 1 {
		return []participantRoutingBucket{{Distance: distances[0]}}
	}
	buckets := make([]participantRoutingBucket, len(distances))
	for i, dist := range distances {
		buckets[i] = participantRoutingBucket{
			Distance:         dist,
			NetworkInstances: normalizeActivationInstances(byDistance[dist]),
		}
	}
	return buckets
}

func (r routingPriorityResolver) hasRouting() bool {
	return len(r.owners) > 0 || len(r.instances) > 0
}

func (r routingPriorityResolver) bucketFor(op *ConfigOperation) (RoutingBucket, bool) {
	if op == nil {
		return RoutingBucket{}, false
	}
	if op.Owner == "" {
		return RoutingBucket{}, false
	}
	if isSectionApplyBucket(op) {
		return RoutingBucket{Owner: op.Owner, Distance: op.Params.Metric}, true
	}
	if instMap := r.instances[op.Owner]; len(instMap) > 0 {
		inst := normalizeNetworkInstance(op.NetworkInstance)
		if dist, ok := instMap[inst]; ok {
			return RoutingBucket{Owner: op.Owner, Distance: dist}, true
		}
		if dist, ok := r.owners[op.Owner]; ok {
			return RoutingBucket{Owner: op.Owner, Distance: dist}, true
		}
		if dist, single := singleMapDistance(instMap); single {
			return RoutingBucket{Owner: op.Owner, Distance: dist}, true
		}
	}
	if dist, ok := r.owners[op.Owner]; ok {
		return RoutingBucket{Owner: op.Owner, Distance: dist}, true
	}
	return RoutingBucket{}, false
}

func singleMapDistance(instMap map[string]int) (int, bool) {
	var dist int
	first := true
	for _, d := range instMap {
		if first {
			dist = d
			first = false
			continue
		}
		if d != dist {
			return 0, false
		}
	}
	return dist, !first
}

// TopologicalSort returns operations in dependency order, and rejects a graph
// that holds a cycle.
//
// Nothing relaxes a cycle. The solver used to break an address swap by
// removing its cross-interface edges, which left both addresses on the host
// while they traded places. That window was make-before-break, and the
// requirement asks for the opposite order: remove the disturbed addresses with
// the binder stopped, then add them back. The rule that closed the cycle is
// gone with the policy, so a swap now carries one destroy and one create for
// each address with a single edge between them, and no cycle to break
// (docs/architecture/config/apply-ordering.md).
//
// Where the edges leave two operations free, the requirement's phases decide
// which goes first: every stop, then the addressing this commit moves, then
// every start. The edges still win, because an operation is only considered
// once everything it waits for has run (operationPhase).
//
// The last step places the coarse section-apply nodes, which carry no edge and
// which the graph therefore orders against nothing.
func TopologicalSort(graph *OperationGraph) ([]ConfigOperation, error) {
	return TopologicalSortWithPriorities(graph, nil)
}

// TopologicalSortWithPriorities returns operations in dependency order and
// splits Zone 3 (post-addressing) into Phase 5a (non-routing coarse sections
// and non-routing decomposed starts) followed by Phase 5b (routing protocol
// (owner, distance) bucket groups ordered by ascending (Distance, Owner),
// preserving internal dependency edges within each bucket). A non-routing
// operation that depends on a routing one runs in Phase 5b, with the last
// routing bucket it waits for (zone3Groups).
//
// An edge that asks a routing bucket to wait for one the configured distances
// place after it contradicts that order, and is refused as a cycle is
// (verifyEdgeOrder).
//
// Zone 1 (phaseStopBinder, including routing protocol stops for disturbed
// addresses) and Zone 2 (phaseAddressing) remain intact ahead of Zone 3. When
// priorities is empty, the result matches TopologicalSort.
func TopologicalSortWithPriorities(graph *OperationGraph, priorities RoutingPriorities) ([]ConfigOperation, error) {
	return TopologicalSortWithInstancePriorities(graph, priorities, nil)
}

// TopologicalSortWithInstancePriorities orders operations like
// TopologicalSortWithPriorities while resolving each routing operation's
// (Owner, Distance) bucket independently by op.NetworkInstance when
// instancePriorities supplies per-instance distances for that owner.
func TopologicalSortWithInstancePriorities(graph *OperationGraph, priorities RoutingPriorities, instancePriorities InstanceRoutingPriorities) ([]ConfigOperation, error) {
	if graph == nil {
		return nil, nil
	}
	sorted, remaining := kahnSort(graph, graph.edges)
	if len(remaining) > 0 {
		return nil, ErrOperationCycle
	}
	resolver := routingPriorityResolver{owners: priorities, instances: instancePriorities}
	result := placeZone3Nodes(sorted, graph.edges, resolver)
	if resolver.hasRouting() {
		if err := verifyEdgeOrder(result, graph.edges); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ManagementBoundaryIndex returns the index in sorted ops where Zone 2
// (addressing) ends and Zone 3 (post-addressing: Phase 5a and Phase 5b) begins.
// OperationExecutor invokes ManagementApplyHook immediately before this index,
// after all Zone 1-2 operations settle and before any Zone 3 coarse section
// apply or binder start runs.
func ManagementBoundaryIndex(ops []ConfigOperation) int {
	addressingDone := 0
	for i := range ops {
		if !IsSectionApply(&ops[i]) && addsAddressing(&ops[i]) {
			addressingDone = i + 1
		}
	}
	for i := addressingDone; i < len(ops); i++ {
		if IsSectionApply(&ops[i]) {
			return i
		}
		if startsABinder(&ops[i]) {
			return i
		}
	}
	return len(ops)
}

// RoutingBoundaryIndex returns the index in sorted ops where Phase 5a
// (non-routing post-addressing work) ends and Phase 5b (distance-ordered
// routing protocol work, and the non-routing operations that wait for it)
// begins. Returns len(ops) when no operation belongs to Phase 5b.
func RoutingBoundaryIndex(ops []ConfigOperation, priorities RoutingPriorities) int {
	return RoutingBoundaryIndexWithInstances(ops, priorities, nil)
}

// RoutingBoundaryIndexWithInstances is RoutingBoundaryIndex for schedules that
// resolve per-instance routing distances alongside owner-level priorities.
func RoutingBoundaryIndexWithInstances(ops []ConfigOperation, priorities RoutingPriorities, instancePriorities InstanceRoutingPriorities) int {
	resolver := routingPriorityResolver{owners: priorities, instances: instancePriorities}
	if !resolver.hasRouting() {
		return len(ops)
	}
	boundary := ManagementBoundaryIndex(ops)
	for i := boundary; i < len(ops); i++ {
		if _, isRouting := resolver.bucketFor(&ops[i]); isRouting {
			return i
		}
	}
	return len(ops)
}

// placeZone3Nodes places coarse section-apply nodes at the Zone 2 -> Zone 3
// boundary and, when resolver has routing priorities, partitions Zone 3 into
// Phase 5a (non-routing coarse sections then non-routing decomposed starts)
// followed by Phase 5b (routing protocol (owner, distance) buckets ordered by
// ascending (Distance, Owner), each with the non-routing operations that wait
// for it). sorted MUST be in an order edges permits.
//
// Zone 1 (binder stops) and Zone 2 (addressing removals/additions) stay ahead
// of Zone 3 intact, so a routing protocol's disturbed-address stop still runs
// in Zone 1 before addressing changes and before management applies.
func placeZone3Nodes(sorted []ConfigOperation, edges []OperationEdge, resolver routingPriorityResolver) []ConfigOperation {
	sections := 0
	for i := range sorted {
		if IsSectionApply(&sorted[i]) {
			sections++
		}
	}
	if sections == 0 && !resolver.hasRouting() {
		return sorted
	}

	ordered := make([]ConfigOperation, 0, len(sorted)-sections)
	for i := range sorted {
		if IsSectionApply(&sorted[i]) {
			continue
		}
		ordered = append(ordered, sorted[i])
	}

	at := sectionNodePosition(ordered)
	zone12 := ordered[:at]
	zone3Decomposed := ordered[at:]

	if !resolver.hasRouting() {
		result := make([]ConfigOperation, 0, len(sorted))
		result = append(result, zone12...)
		result = appendSectionNodes(result, sorted)
		return append(result, zone3Decomposed...)
	}

	// Group 0 is Phase 5a. Group n is the nth (owner, distance) bucket of Phase 5b.
	bucketGroup := routingBucketGroups(sorted, zone3Decomposed, resolver)
	groups := make([][]ConfigOperation, len(bucketGroup)+1)
	sectionGroup := make(map[string]int, sections)
	for i := range sorted {
		if !IsSectionApply(&sorted[i]) {
			continue
		}
		// A node with no routing bucket belongs to Phase 5a (group 0).
		group := 0
		if bucket, isRouting := resolver.bucketFor(&sorted[i]); isRouting {
			group = bucketGroup[bucket]
		}
		groups[group] = append(groups[group], sorted[i])
		sectionGroup[sorted[i].ID] = group
	}
	for i, group := range zone3Groups(zone3Decomposed, edges, resolver, bucketGroup, sectionGroup) {
		groups[group] = append(groups[group], zone3Decomposed[i])
	}

	result := make([]ConfigOperation, 0, len(sorted))
	result = append(result, zone12...)
	for _, group := range groups {
		result = append(result, group...)
	}
	return result
}

// routingBucketGroups numbers the distinct (owner, distance) buckets that have
// a Zone 3 node, from 1 in ascending (Distance, Owner) order.
func routingBucketGroups(sorted, zone3Decomposed []ConfigOperation, resolver routingPriorityResolver) map[RoutingBucket]int {
	groups := make(map[RoutingBucket]int)
	var buckets []RoutingBucket
	add := func(op *ConfigOperation) {
		bucket, isRouting := resolver.bucketFor(op)
		if !isRouting {
			return
		}
		if _, seen := groups[bucket]; seen {
			return
		}
		groups[bucket] = 0
		buckets = append(buckets, bucket)
	}
	for i := range sorted {
		if IsSectionApply(&sorted[i]) {
			add(&sorted[i])
		}
	}
	for i := range zone3Decomposed {
		add(&zone3Decomposed[i])
	}
	slices.SortFunc(buckets, func(a, b RoutingBucket) int {
		if c := cmp.Compare(a.Distance, b.Distance); c != 0 {
			return c
		}
		return strings.Compare(a.Owner, b.Owner)
	})
	for i, bucket := range buckets {
		groups[bucket] = i + 1
	}
	return groups
}

// zone3Groups answers the placement group of each decomposed Zone 3 operation.
//
// A routing operation takes its (owner, distance) bucket's group. Any other
// operation takes the highest group among the operations it waits for, so one
// that depends on a routing operation, directly or through others, runs with
// the last routing bucket it waits for, and one that depends on none stays in
// group 0, Phase 5a. Placing every non-routing operation in Phase 5a would run
// the consumer of a peer ahead of the operation that produces the peer, and the
// edge check would then refuse a commit the graph can order.
//
// A coarse node counts among the operations waited for when it declares what it
// produces (SectionApplyNode). sectionGroup names the group of each coarse node
// by its ID, and every group runs its coarse nodes first.
//
// decomposed MUST be in an order edges permits: each operation then finds the
// group of everything it waits for already decided, and keeping that order
// inside one group keeps every edge inside it.
func zone3Groups(decomposed []ConfigOperation, edges []OperationEdge, resolver routingPriorityResolver, bucketGroup map[RoutingBucket]int, sectionGroup map[string]int) []int {
	index := make(map[string]int, len(decomposed))
	for i := range decomposed {
		index[decomposed[i].ID] = i
	}
	waitsFor := make([][]int, len(decomposed))
	groups := make([]int, len(decomposed))
	for _, edge := range edges {
		to, inZone3 := index[edge.ToID]
		if !inZone3 {
			continue
		}
		if group, isSection := sectionGroup[edge.FromID]; isSection {
			groups[to] = max(groups[to], group)
			continue
		}
		// An operation of Zone 1 or Zone 2 runs before every group.
		from, inZone3 := index[edge.FromID]
		if !inZone3 {
			continue
		}
		waitsFor[to] = append(waitsFor[to], from)
	}

	for i := range decomposed {
		if bucket, isRouting := resolver.bucketFor(&decomposed[i]); isRouting {
			groups[i] = bucketGroup[bucket]
			continue
		}
		for _, from := range waitsFor[i] {
			groups[i] = max(groups[i], groups[from])
		}
	}
	return groups
}

// verifyEdgeOrder confirms that Phase 5a/5b partitioning did not invert any
// dependency edge in the operation graph. The one inversion zone3Groups leaves
// is a routing operation that waits, directly or through others, for a routing
// owner the configured distances place after it.
func verifyEdgeOrder(ops []ConfigOperation, edges []OperationEdge) error {
	if len(edges) == 0 {
		return nil
	}
	pos := make(map[string]int, len(ops))
	for i := range ops {
		pos[ops[i].ID] = i
	}
	for _, edge := range edges {
		if pos[edge.FromID] >= pos[edge.ToID] {
			return fmt.Errorf("%w: routing priority conflicts with dependency %s -> %s", ErrOperationCycle, edge.FromID, edge.ToID)
		}
	}
	return nil
}

// sectionNodePosition returns the index in ops at which the coarse nodes are
// inserted. It is the first binder start that follows the last addressing
// addition, and the end of the slice when no binder starts after it.
//
// The two bounds cross when a binder start sorts ahead of an address this
// commit adds. No edge can produce that for a binder which declares the address
// it binds, so the operations are independent where it happens, and the
// addressing bound wins: a participant started before its address is the
// failure the requirement exists to prevent, while one started late costs a
// session restart (docs/architecture/config/apply-ordering.md, "The fail-safe
// default").
func sectionNodePosition(ops []ConfigOperation) int {
	addressingDone := 0
	for i := range ops {
		if addsAddressing(&ops[i]) {
			addressingDone = i + 1
		}
	}
	for i := addressingDone; i < len(ops); i++ {
		if startsABinder(&ops[i]) {
			return i
		}
	}
	return len(ops)
}

// InverseSectionPosition answers where coarse restoration enters a chain of
// original-operation inverses. inverses holds the ORIGINAL operations in the
// order their inverses are dispatched. It is sectionNodePosition read for undo:
// the first binder an inverse brings back after the last inverse that can
// restore addressing, and the end of the chain when no such binder follows.
//
// An undo carries no resource declaration of its own, so the original's is
// read conservatively. Any inverse of an addressing-layer operation counts as
// restoring addressing, whatever its verb: placing a coarse participant after
// an address removal costs at most a session restart, while placing it before
// an address it binds is the failure the requirement exists to prevent
// (docs/architecture/config/apply-ordering.md, "The fail-safe default").
func InverseSectionPosition(inverses []ConfigOperation) int {
	addressingDone := 0
	for i := range inverses {
		if providesAddressing(&inverses[i]) {
			addressingDone = i + 1
		}
	}
	for i := addressingDone; i < len(inverses); i++ {
		if undoRestartsABinder(&inverses[i]) {
			return i
		}
	}
	return len(inverses)
}

// undoRestartsABinder reports whether undoing op brings a binder back: the
// inverse of a binder's destroy or modify. Undoing a create stops the binder.
func undoRestartsABinder(op *ConfigOperation) bool {
	// Only undoing a destroy or a modify brings a binder back.
	//exhaustive:ignore
	switch op.Verb {
	case VerbDestroy, VerbModify:
		return !providesAddressing(op)
	default:
		return false
	}
}

// addsAddressing reports whether op is one of the requirement's phase 4
// additions: an address this commit adds or moves, or the interface that
// carries one.
//
// A modify counts. `interface` applies the whole of its root with one modify
// that creates the device types it has no create primitive for, a tunnel, a
// wireguard device or an xfrm device, and the addresses that arrive on one
// (ifaceConfigureOperation, internal/component/iface/operation.go). A coarse
// node placed before it would be applied before the address it binds exists.
func addsAddressing(op *ConfigOperation) bool {
	// Only create and modify can add addressing in phase 4.
	//exhaustive:ignore
	switch op.Verb {
	case VerbCreate, VerbModify:
		return providesAddressing(op)
	default:
		return false
	}
}

// startsABinder reports whether op is one of the requirement's phase 5 starts:
// it brings up or changes something that BINDS the addressing rather than
// providing the addressing itself.
//
// A destroy is never one. The stops are phases 1 and 2, and they run before the
// removals whatever they touch.
func startsABinder(op *ConfigOperation) bool {
	// Only create and modify can start a binder in phase 5.
	//exhaustive:ignore
	switch op.Verb {
	case VerbCreate, VerbModify:
		return !providesAddressing(op)
	default:
		return false
	}
}

// providesAddressing reports whether op belongs to the ADDRESSING layer: the
// local addresses a commit moves, and the interfaces that carry them. It is the
// line the requirement's phases draw. Phases 3 and 4 remove and add the
// addressing, and phase 5 starts what binds it.
//
// It reads what the operation DECLARES, and nothing else: the kind it targets,
// and the kinds it produces. The second is what `interface` says with its
// configure operation, which targets no resource and produces the devices it
// has no create primitive for and the addresses that arrive on them. A root
// that BINDS addressing declares its own kind and lands on the phase 5 side
// with no edit here, which is what `bgp` does with ResourcePeer. These are the
// only places the engine reads a resource kind for anything but identity.
//
// An operation that declares NOTHING -- no target kind and no produced
// resource -- is read as PROVIDING, because the engine cannot establish what it
// does and the requirement answers that with "If it is not easy to establish
// what action will lead to what, be safe and deconf/reconf"
// (docs/architecture/config/apply-ordering.md, "The fail-safe default"). The
// two errors cost different things. Reading a provider as a binder puts every
// coarse section BEFORE the addresses it binds, which is the failure the
// requirement exists to prevent; reading a binder as a provider puts those
// sections after it, which costs one session restart. The same default on the
// same absence is what peerBindingDisturbed takes when a peer declares no local
// address (internal/component/bgp/plugin/operation.go).
func providesAddressing(op *ConfigOperation) bool {
	if addressingKind(op.Target.Kind) {
		return true
	}
	for i := range op.Produces {
		if addressingKind(op.Produces[i].Kind) {
			return true
		}
	}
	return op.Target.Kind == "" && len(op.Produces) == 0
}

// addressingKind reports whether one resource kind names addressing.
func addressingKind(kind ResourceKind) bool {
	// Membership predicate for the addressing layer only.
	//exhaustive:ignore
	switch kind {
	case ResourceAddress, ResourceInterface:
		return true
	default:
		return false
	}
}

// The requirement's phases, grouped into the three rungs the solver can decide
// from a verb and a resource kind alone
// (docs/architecture/config/apply-ordering.md, "The five phases").
//
// Phases 1 and 2 are one rung: both stop a binder, and both run before the
// addressing moves. Phases 3 and 4 are one rung as well, because WHICH removal
// precedes WHICH addition is a fact about two addresses on one host rather than
// about a verb, and the `iface` rule states it as an edge
// (iface-remove-address-before-add-address). A rung would say it a second time
// and the edge would still be the one that holds against a rule pointing the
// other way.
const (
	phaseStopBinder = iota
	phaseAddressing
	phaseStartBinder
	phaseCount
)

// operationPhase returns the rung op belongs to.
//
// The graph states what one operation needs from another, and it states nothing
// about two operations that share no resource. The requirement does: a commit
// stops its binders, moves its addressing, then starts its binders, whether or
// not one peer happens to bind one address. Without this the free operations
// came out in the order the planner handed them over, so a peer whose hold-time
// changed sorted ahead of an address another interface was gaining, and ahead of
// every coarse section placed after that address.
//
// The line between a binder and the addressing is the one providesAddressing
// already draws for the coarse nodes, so the rung reads the same declaration
// rather than a vocabulary of its own.
//
// A coarse section-apply node declares nothing, so it lands on the addressing
// rung here. Its real position is a placement placeZone3Nodes takes after the
// sort.
func operationPhase(op *ConfigOperation) int {
	switch {
	case op.Verb == VerbDestroy && !providesAddressing(op):
		return phaseStopBinder
	case startsABinder(op):
		return phaseStartBinder
	default:
		return phaseAddressing
	}
}

// appendSectionNodes appends the coarse nodes of sorted, in the order the sort
// left them, so two uncovered participants keep the order the planner gave
// them.
func appendSectionNodes(result, sorted []ConfigOperation) []ConfigOperation {
	for i := range sorted {
		if !IsSectionApply(&sorted[i]) {
			continue
		}
		result = append(result, sorted[i])
	}
	return result
}

// kahnSort returns the operations in an order every edge permits, taking the
// ready operation of the lowest phase first.
//
// One queue for each phase is what makes the phase order a tie-break rather
// than an edge. An operation joins its queue only once every edge into it has
// run, so the graph still decides what is possible and the phase only decides
// which of the possible operations goes next. A tie-break cannot close a cycle,
// which is why the requirement's order costs no reload that sorted before it.
func kahnSort(graph *OperationGraph, edges []OperationEdge) (sorted []ConfigOperation, remainingIDs []string) {
	out := make(map[string][]OperationEdge, len(graph.operations))
	for _, edge := range edges {
		out[edge.FromID] = append(out[edge.FromID], edge)
	}
	indegree := make(map[string]int, len(graph.operations))
	for i := range graph.operations {
		indegree[graph.operations[i].ID] = 0
	}
	for _, edge := range edges {
		indegree[edge.ToID]++
	}

	var queues [phaseCount][]string
	ready := func(op *ConfigOperation) {
		phase := operationPhase(op)
		queues[phase] = append(queues[phase], op.ID)
	}
	for i := range graph.operations {
		op := &graph.operations[i]
		if indegree[op.ID] == 0 {
			ready(op)
		}
	}

	sorted = make([]ConfigOperation, 0, len(graph.operations))
	for {
		id, found := popLowestPhase(&queues)
		if !found {
			break
		}
		sorted = append(sorted, graph.byID[id])
		for _, edge := range out[id] {
			indegree[edge.ToID]--
			if indegree[edge.ToID] == 0 {
				next := graph.byID[edge.ToID]
				ready(&next)
			}
		}
	}

	if len(sorted) == len(graph.operations) {
		return sorted, nil
	}

	sortedSet := make(map[string]bool, len(sorted))
	for i := range sorted {
		sortedSet[sorted[i].ID] = true
	}
	remainingIDs = make([]string, 0, len(graph.operations)-len(sorted))
	for i := range graph.operations {
		if !sortedSet[graph.operations[i].ID] {
			remainingIDs = append(remainingIDs, graph.operations[i].ID)
		}
	}
	return sorted, remainingIDs
}

// popLowestPhase takes the first operation of the lowest phase that has one,
// and reports whether it found any. Inside one phase the order is the order the
// operations became ready, so one commit sorts the same way twice.
func popLowestPhase(queues *[phaseCount][]string) (id string, found bool) {
	for phase := range queues {
		if len(queues[phase]) == 0 {
			continue
		}
		id = queues[phase][0]
		queues[phase] = queues[phase][1:]
		return id, true
	}
	return "", false
}
