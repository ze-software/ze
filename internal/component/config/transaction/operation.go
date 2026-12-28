// Design: docs/architecture/config/apply-ordering.md -- operation graph foundation
// Related: types.go -- transaction event payloads

package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Operation wire/value types are shared with the public plugin RPC package so
// internal and external plugins speak the same operation contract.
type ConfigOperation = rpc.ConfigOperation
type ConfigOperationDecl = rpc.ConfigOperationDecl
type ConfigOperationType = rpc.ConfigOperationType
type ConfigOperationParams = rpc.ConfigOperationParams
type ConfigOperationReadiness = rpc.ConfigOperationReadiness
type OperationVerb = rpc.OperationVerb
type ResourceKind = rpc.ResourceKind
type ResourceRef = rpc.ResourceRef

// The ordering vocabulary. An operation is ordered by its verb and the kind of
// the resource it targets, never by its label, so a config root joins the
// ordering by declaring these and the core keeps no list of roots or labels
// (ai/rules/principles.md).
const (
	VerbCreate  = rpc.VerbCreate
	VerbDestroy = rpc.VerbDestroy
	VerbModify  = rpc.VerbModify
)

// OperationSectionApply labels the coarse node the orchestrator synthesizes for
// a participant that has diffs and owns no operation. The node stands for that
// participant's whole section, so the executor applies it through the section
// apply event and the plugin answers the `config-apply` callback it already
// implements. The five `config-operation-*` callbacks have no SDK default
// (initCallbackDefaults in pkg/plugin/sdk/sdk_callbacks.go), so a plugin that
// registered none of them answers "unknown method" to a per-operation apply.
//
// The label is core-owned: no component emits it, and the planner refuses an
// operation that arrives from a plugin carrying it
// (validateOperationDeclarations in internal/component/plugin/server/reload_tx.go).
const OperationSectionApply ConfigOperationType = "section-apply"

// IsSectionApply reports whether op is a coarse node standing for one
// participant's whole section apply rather than one atomic operation.
func IsSectionApply(op *ConfigOperation) bool {
	if op == nil {
		return false
	}
	return op.Type == OperationSectionApply
}

// OperationSectionRetire labels the core-synthesized Phase 2 pre-teardown
// retire node for removed or table-rebound network instances.
const OperationSectionRetire = rpc.OperationSectionRetire

// IsSectionRetire reports whether op is a synthesized Phase 2 pre-teardown
// retire node.
func IsSectionRetire(op *ConfigOperation) bool {
	if op == nil {
		return false
	}
	return op.Type == OperationSectionRetire
}

// SectionRetireNode returns a Phase 2 pre-teardown retire operation for one
// non-decomposed participant declaring OperationSectionRetire. Its VerbDestroy
// over ResourceNetworkInstance orders it into phaseStopBinder ahead of Zone 2
// addressing and VRF device teardown, while Params.Config carries the
// JSON-encoded []rpc.ConfigDiffSection for removed or table-rebound instances.
func SectionRetireNode(owner, root string, sections []rpc.ConfigDiffSection) (ConfigOperation, error) {
	encoded, err := json.Marshal(sections)
	if err != nil {
		return ConfigOperation{}, fmt.Errorf("encode section-retire diffs for %s: %w", owner, err)
	}
	var tb textbuf.Buffer
	return ConfigOperation{
		ID:    tb.Str(string(OperationSectionRetire)).Byte('-').Str(owner).String(),
		Root:  root,
		Owner: owner,
		Type:  OperationSectionRetire,
		Verb:  VerbDestroy,
		Target: ResourceRef{
			Kind: ResourceNetworkInstance,
			Name: owner,
		},
		Params: ConfigOperationParams{
			Config: encoded,
		},
	}, nil
}

// sectionApplyBucketProperty marks a synthesized SectionApplyNode that
// activates one (owner, distance) routing bucket carrying explicit
// network-instances rather than the whole owner in a single "{}" step.
const sectionApplyBucketProperty = "routing-distance-bucket"

// SectionApplyNode returns the coarse node standing for one participant's whole
// section apply. produces names the resources that apply brings into existence,
// for the one participant whose section is known to: a routing protocol the
// reload started, whose activation creates them. Every other coarse node passes
// nil, because the engine knows nothing about a root nobody decomposes.
func SectionApplyNode(owner string, produces []ResourceRef) ConfigOperation {
	var tb textbuf.Buffer
	return ConfigOperation{
		ID:       tb.Str(string(OperationSectionApply)).Byte('-').Str(owner).String(),
		Owner:    owner,
		Type:     OperationSectionApply,
		Produces: produces,
	}
}

// SectionApplyBucketNode returns a synthesized coarse node activating one
// (owner, distance) routing bucket for a multi-VRF routing owner. When
// networkInstances is empty, it returns the single-bucket SectionApplyNode so
// default and single-bucket routers keep exact "{}" routing-activate payloads.
func SectionApplyBucketNode(owner string, distance int, networkInstances []string, produces []ResourceRef) ConfigOperation {
	if len(networkInstances) == 0 {
		return SectionApplyNode(owner, produces)
	}
	instances := normalizeActivationInstances(networkInstances)
	encoded, err := json.Marshal(instances)
	if err != nil {
		panic("BUG: transaction: marshal routing bucket network instances: " + err.Error())
	}
	var tb textbuf.Buffer
	return ConfigOperation{
		ID:       tb.Str(string(OperationSectionApply)).Byte('-').Str(owner).Str("-d").Int(int64(distance)).String(),
		Owner:    owner,
		Type:     OperationSectionApply,
		Produces: produces,
		Params: ConfigOperationParams{
			Property: sectionApplyBucketProperty,
			Metric:   distance,
			Config:   encoded,
		},
	}
}

func normalizeActivationInstances(instances []string) []string {
	out := make([]string, 0, len(instances))
	for _, name := range instances {
		if name == "" {
			name = networkinstance.DefaultName
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func isSectionApplyBucket(op *ConfigOperation) bool {
	return IsSectionApply(op) && op.Params.Property == sectionApplyBucketProperty
}

func sectionApplyNetworkInstances(op *ConfigOperation) ([]string, error) {
	if !isSectionApplyBucket(op) {
		return nil, nil
	}
	if len(op.Params.Config) == 0 {
		return nil, nil
	}
	var instances []string
	if err := json.Unmarshal(op.Params.Config, &instances); err != nil {
		return nil, fmt.Errorf("decode routing bucket %s network instances: %w", op.ID, err)
	}
	if len(instances) == 0 {
		return nil, nil
	}
	return instances, nil
}

// ErrOperationNoVerb reports an operation that declared no verb. It is refused
// rather than ordered: with no verb the graph has nothing to order it by, and
// reading the empty value as VerbModify would give a create or a destroy the
// dependencies of a modification.
var ErrOperationNoVerb = errors.New("config operation declares no verb")

// ErrOperationBlankResource reports a Produces or Consumes entry that names no
// resource. It is refused rather than ignored: the entry is a claim about what
// the operation needs, and an operation whose claim cannot be read is ordered
// against nothing at all.
var ErrOperationBlankResource = errors.New("config operation declares a resource with no identity")

// ValidateOperations refuses the first operation the engine cannot order,
// naming the plugin that emitted it, its config root and the operation id. The
// error names no parameter and no resource value: those carry config, keys
// among them.
//
// Two refusals, and both are about a value the engine would otherwise read as
// permission: an operation with no verb, and a Produces or Consumes entry
// naming no resource. An operation arrives from a plugin process over JSON, so
// both are attacker-influenced when a plugin is hostile, and a blank entry that
// matched every resource would order that plugin against the whole transaction.
//
// The coarse section-apply node the orchestrator synthesizes is exempt. It
// stands for a whole participant section rather than one resource, so it has
// no verb to declare and no edge to earn from one.
func ValidateOperations(operations []ConfigOperation) error {
	for i := range operations {
		op := &operations[i]
		if IsSectionApply(op) {
			continue
		}
		if op.Verb == "" {
			return fmt.Errorf("%w: plugin %s, root %s, operation %s", ErrOperationNoVerb, op.Owner, op.Root, op.ID)
		}
		if err := validateResourceRefs(op, op.Produces, "produces"); err != nil {
			return err
		}
		if err := validateResourceRefs(op, op.Consumes, "consumes"); err != nil {
			return err
		}
	}
	return nil
}

// validateResourceRefs refuses the first entry of one declaration whose
// identity is empty, naming the declaration and the position rather than the
// entry's own values.
func validateResourceRefs(op *ConfigOperation, refs []ResourceRef, declaration string) error {
	for i := range refs {
		if resourceIdentity(&refs[i]) != "" {
			continue
		}
		return fmt.Errorf("%w: plugin %s, root %s, operation %s, %s entry %d", ErrOperationBlankResource, op.Owner, op.Root, op.ID, declaration, i)
	}
	return nil
}

const (
	ResourceInterface       = rpc.ResourceInterface
	ResourceAddress         = rpc.ResourceAddress
	ResourcePeer            = rpc.ResourcePeer
	ResourceListener        = rpc.ResourceListener
	ResourceStaticRoute     = rpc.ResourceStaticRoute
	ResourceNetworkInstance = rpc.ResourceNetworkInstance
)

var errOperationRegistryInvalidInput = errors.New("operation registry invalid input")

const maxSettlementTimeout = 60 * time.Second

// DecomposeRequest is passed to component-owned operation decomposers.
//
// DisturbedAddresses is what the core establishes about the whole commit
// rather than about this root: the local addresses the commit takes off the
// host. A root that binds one of them emits its own stop and its own start,
// EVEN WHEN ITS OWN CONFIG DID NOT CHANGE, and Diff is empty in exactly that
// case (docs/architecture/config/apply-ordering.md).
//
// Further holds both sides of each further root the decomposer named when it
// registered, keyed by root. It holds all of them in every request, whether or
// not one changed. When a further root changed and this root did not, Diff is
// empty too. The planner hands the same map to both of its passes, so a
// decomposer MUST NOT change it.
//
// Origin says why the reload runs. A config that comes back is not always the mirror of the
// commits after it: a root that took over something the system had leaves it then.
type DecomposeRequest struct {
	TransactionID      string
	Root               string
	NetworkInstance    string
	ActiveRoot         string
	CandidateRoot      string
	Diff               DiffSection
	DisturbedAddresses []string
	Further            map[string]RootSides
	Origin             ReloadOrigin
}

// RootSides is one config root on both sides of a commit, in the encoding of
// DecomposeRequest.ActiveRoot and CandidateRoot. A side that does not hold the
// root is "{}".
type RootSides struct {
	Active    string
	Candidate string
}

// DisturbedAddresses returns every local address the planned operations take
// off the default network instance, each named once and sorted.
//
// An address is DISTURBED when the commit removes it, when it moves to another
// interface, or when its prefix length changes. Each of those is applied by
// removing the address, so each appears here as an operation whose verb is
// destroy and whose Produces names an address. A change that leaves the
// address row intact disturbs nothing, which is the MTU edit the requirement
// names: it emits no address operation at all
// (docs/architecture/config/apply-ordering.md).
//
// The address is named by its IP alone, the way resourceIdentity names it,
// because the IP is what a binder binds. Named-instance removals carry their
// NetworkInstance on Produces and stay isolated to DisturbedAddressesInInstance
// so disturbance never crosses VRF boundaries.
//
// This is the whole of what the core establishes. Which binder holds which
// address, and what stopping a binder means, belong to the component that
// binds it: the core knows no root's semantics and keeps no list of binders
// (ai/rules/principles.md).
func DisturbedAddresses(ops []ConfigOperation) []string {
	return DisturbedAddressesInInstance(ops, "")
}

// DisturbedAddressesInInstance returns every local address the planned
// operations take off instance ("" or "default" for the default instance, or a
// named VRF), each named once and sorted. Addresses disturbed in other
// instances are excluded.
func DisturbedAddressesInInstance(ops []ConfigOperation, instance string) []string {
	want := normalizeNetworkInstance(instance)
	seen := make(map[string]struct{}, len(ops))
	addresses := make([]string, 0, len(ops))
	for i := range ops {
		if ops[i].Verb != VerbDestroy {
			continue
		}
		for _, ref := range ops[i].Produces {
			if ref.Kind != ResourceAddress {
				continue
			}
			if normalizeNetworkInstance(ref.NetworkInstance) != want {
				continue
			}
			address := normalizeAddress(ref.Address)
			if address == "" {
				continue
			}
			if _, exists := seen[address]; exists {
				continue
			}
			seen[address] = struct{}{}
			addresses = append(addresses, address)
		}
	}
	slices.Sort(addresses)
	return addresses
}

// DisturbedAddressesByInstance groups all disturbed local addresses by
// canonical network instance ("" for default, or the named VRF label), with
// each instance's slice deduplicated and sorted.
func DisturbedAddressesByInstance(ops []ConfigOperation) map[string][]string {
	byInstance := make(map[string]map[string]struct{})
	for i := range ops {
		if ops[i].Verb != VerbDestroy {
			continue
		}
		for _, ref := range ops[i].Produces {
			if ref.Kind != ResourceAddress {
				continue
			}
			address := normalizeAddress(ref.Address)
			if address == "" {
				continue
			}
			inst := normalizeNetworkInstance(ref.NetworkInstance)
			if byInstance[inst] == nil {
				byInstance[inst] = make(map[string]struct{})
			}
			byInstance[inst][address] = struct{}{}
		}
	}
	if len(byInstance) == 0 {
		return nil
	}
	out := make(map[string][]string, len(byInstance))
	for inst, seen := range byInstance {
		addrs := make([]string, 0, len(seen))
		for addr := range seen {
			addrs = append(addrs, addr)
		}
		slices.Sort(addrs)
		out[inst] = addrs
	}
	return out
}

// OperationDecomposerRoots returns every config root that registered an
// in-process decomposer, sorted.
//
// The planner asks each of them in a commit that disturbs an address, whether
// or not the root has a diff of its own, because a binder's answer can be
// decided entirely by what another root does (operationPlannerFromTrees in
// internal/component/plugin/server/reload_tx.go).
func OperationDecomposerRoots() []string {
	operationRegistry.RLock()
	defer operationRegistry.RUnlock()
	roots := make([]string, 0, len(operationRegistry.decomposers))
	for root := range operationRegistry.decomposers {
		roots = append(roots, root)
	}
	slices.Sort(roots)
	return roots
}

// OperationDecomposer converts a root-level diff plus active/candidate context
// into atomic operations owned by the component for that config root.
type OperationDecomposer func(context.Context, DecomposeRequest) ([]ConfigOperation, error)

// OperationSelector matches an operation in a constraint rule.
type OperationSelector struct {
	Type         ConfigOperationType
	ResourceKind ResourceKind
}

// ResourceRelation describes when two selector-matched operations are related
// enough for a constraint rule to produce an edge.
//
// No relation here states that one operation produces what the other consumes.
// That fact is DECLARED by the operations themselves, in Produces and Consumes,
// and the graph derives its edge from the pair (BuildOperationGraph). A rule
// carries what a pair cannot: a fact about two operations over DIFFERENT
// resources. One relation is left. `same-interface` and `same-address` both
// went with the rules that were their only users: the requirement removes
// every disturbed address before it adds any, so the surviving iface rule
// relates every removal to every addition and needs no narrower relation
// (docs/architecture/config/apply-ordering.md).
type ResourceRelation string

const (
	ResourceRelationAny ResourceRelation = ""
)

// ConstraintRule is a data rule that produces an ordering edge when both
// selectors match operations in the graph.
type ConstraintRule struct {
	ID          string
	Description string
	Before      OperationSelector
	After       OperationSelector
	Relation    ResourceRelation
}

// SettlementResourceSource selects which operation field supplies the resource
// value matched against the readiness event payload.
type SettlementResourceSource string

const (
	SettlementResourceNone      SettlementResourceSource = ""
	SettlementResourceAddress   SettlementResourceSource = "address"
	SettlementResourceInterface SettlementResourceSource = "interface"
	SettlementResourcePeer      SettlementResourceSource = "peer"
)

// SettlementRule declares an async readiness event required after an operation.
// Rules are data so component packages can register their own side effects.
type SettlementRule struct {
	ID           string
	Description  string
	Operation    OperationSelector
	Readiness    ConfigOperationReadiness
	ResourceFrom SettlementResourceSource
	Timeout      time.Duration
}

// decomposerRegistration is what one component registered for one config root:
// the decomposer, and the further roots it plans from.
type decomposerRegistration struct {
	decompose OperationDecomposer
	further   []string
}

var operationRegistry = struct {
	sync.RWMutex
	decomposers map[string]decomposerRegistration
	rules       map[string]ConstraintRule
	settlement  map[string]SettlementRule
}{
	decomposers: make(map[string]decomposerRegistration),
	rules:       make(map[string]ConstraintRule),
	settlement:  make(map[string]SettlementRule),
}

// RegisterOperationDecomposer registers the semantic decomposer for one config
// root. further names the other roots the decomposer plans from: it is asked
// when one of them changed, and DecomposeRequest.Further gives it both sides of
// each. It answers operations for its own root alone, and naming a further root
// gives its plugin no verify and no section apply for that root.
func RegisterOperationDecomposer(root string, fn OperationDecomposer, further ...string) error {
	if root == "" || fn == nil {
		return fmt.Errorf("%w: root and decomposer are required", errOperationRegistryInvalidInput)
	}
	for i, name := range further {
		if name == "" {
			return fmt.Errorf("%w: decomposer for root %q names an empty further root", errOperationRegistryInvalidInput, root)
		}
		if name == root {
			return fmt.Errorf("%w: decomposer for root %q names its own root as a further root", errOperationRegistryInvalidInput, root)
		}
		if slices.Contains(further[:i], name) {
			return fmt.Errorf("%w: decomposer for root %q names further root %q twice", errOperationRegistryInvalidInput, root, name)
		}
	}
	operationRegistry.Lock()
	defer operationRegistry.Unlock()
	if _, exists := operationRegistry.decomposers[root]; exists {
		return fmt.Errorf("operation decomposer for root %q already registered", root)
	}
	operationRegistry.decomposers[root] = decomposerRegistration{decompose: fn, further: slices.Clone(further)}
	return nil
}

// OperationDecomposerFor returns the registered decomposer for root.
func OperationDecomposerFor(root string) (OperationDecomposer, bool) {
	operationRegistry.RLock()
	defer operationRegistry.RUnlock()
	registration, ok := operationRegistry.decomposers[root]
	return registration.decompose, ok
}

// OperationDecomposerFurtherRoots returns the further roots each registered
// decomposer plans from, keyed by the root it decomposes. A decomposer that
// named none is not in the map.
func OperationDecomposerFurtherRoots() map[string][]string {
	operationRegistry.RLock()
	defer operationRegistry.RUnlock()
	further := make(map[string][]string)
	for root, registration := range operationRegistry.decomposers {
		if len(registration.further) > 0 {
			further[root] = slices.Clone(registration.further)
		}
	}
	return further
}

// RegisterConstraintRule registers a data-driven ordering rule.
func RegisterConstraintRule(rule ConstraintRule) error {
	if rule.ID == "" || rule.Before.Type == "" || rule.After.Type == "" {
		return fmt.Errorf("%w: rule id, before type, and after type are required", errOperationRegistryInvalidInput)
	}
	// A relation this package does not know produces NO edge, so the rule
	// would register, match nothing and order nothing, with no line to read
	// (ai/rules/principles.md). One relation is left, so the refusal is exact.
	if rule.Relation != ResourceRelationAny {
		return fmt.Errorf("%w: rule %s declares an unknown relation", errOperationRegistryInvalidInput, rule.ID)
	}
	operationRegistry.Lock()
	defer operationRegistry.Unlock()
	if _, exists := operationRegistry.rules[rule.ID]; exists {
		return fmt.Errorf("constraint rule %q already registered", rule.ID)
	}
	operationRegistry.rules[rule.ID] = rule
	return nil
}

// ConstraintRules returns registered rules sorted by ID for deterministic graph building.
func ConstraintRules() []ConstraintRule {
	operationRegistry.RLock()
	defer operationRegistry.RUnlock()
	rules := make([]ConstraintRule, 0, len(operationRegistry.rules))
	for _, rule := range operationRegistry.rules {
		rules = append(rules, rule)
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
	return rules
}

// RegisterSettlementRule registers one operation readiness rule.
func RegisterSettlementRule(rule SettlementRule) error {
	if rule.ID == "" || rule.Operation.Type == "" || rule.Readiness.Namespace == "" || rule.Readiness.EventType == "" {
		return fmt.Errorf("%w: rule id, operation type, readiness namespace, and readiness event type are required", errOperationRegistryInvalidInput)
	}
	if rule.Timeout <= 0 {
		return fmt.Errorf("%w: settlement timeout must be positive", errOperationRegistryInvalidInput)
	}
	if rule.Timeout > maxSettlementTimeout {
		rule.Timeout = maxSettlementTimeout
	}
	operationRegistry.Lock()
	defer operationRegistry.Unlock()
	if _, exists := operationRegistry.settlement[rule.ID]; exists {
		return fmt.Errorf("settlement rule %q already registered", rule.ID)
	}
	operationRegistry.settlement[rule.ID] = rule
	return nil
}

// SettlementRules returns registered settlement rules sorted by ID.
func SettlementRules() []SettlementRule {
	operationRegistry.RLock()
	defer operationRegistry.RUnlock()
	rules := make([]SettlementRule, 0, len(operationRegistry.settlement))
	for _, rule := range operationRegistry.settlement {
		rules = append(rules, rule)
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
	return rules
}

// SettlementRulesFor returns settlement rules matching op.
func SettlementRulesFor(op *ConfigOperation) []SettlementRule {
	if op == nil {
		return nil
	}
	all := SettlementRules()
	rules := make([]SettlementRule, 0, len(all))
	for _, rule := range all {
		if matchesSelector(op, rule.Operation) {
			rules = append(rules, rule)
		}
	}
	return rules
}
