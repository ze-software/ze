// Design: docs/architecture/core-design.md — BGP policy final disposition.

package filterapi

import (
	"reflect"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/policy"
)

// ImpliedPosition names where Ze automatically inserted an implied filter
// relative to the operator's written filter list.
type ImpliedPosition uint8

const (
	ImpliedPositionUnspecified ImpliedPosition = iota
	// ImpliedPositionHead marks a filter inserted before the operator's list.
	ImpliedPositionHead
	// ImpliedPositionTail marks a filter appended after the operator's list.
	ImpliedPositionTail
)

// ImpliedFilter describes one filter-chain member Ze automatically inserted
// (a built-in BGP engine step or a plugin-declared FilterInsertion) so display
// surfaces such as `| implied` and `show bgp` can report what was added
// and why without hardcoding filter names.
type ImpliedFilter struct {
	Direction string
	Position  ImpliedPosition
	Ref       string
	ImpliedBy string
	Required  bool
	Reason    string
}

// Policy is BGP's compiled, immutable policy snapshot: the protocol-neutral
// chain plus the BGP-only stage binding of each ref. Its zero value is an
// absent operator policy. Internal filters do not imply presence. The session
// classification decides the import default; the export-specific API also
// reads the route's engine-derived kind (AcceptsAtEnd, AcceptsExportAtEnd).
//
// inProcess runs parallel to the chain's refs: entry i reports that ref i is
// owned by the engine's loop-detection ingress step. It is nil when no ref is
// bound, so an unbound policy carries no second slice. Only the loop engine's
// binding (reactor/filter BindLoopDetection) proves a binding
// and only WithBoundFilters records one.
//
// library is the compiled chain of the policy's library members, the filters
// that evaluate in process over the BGP route view (WithLibrary). It is nil
// when the chain names none.
//
// templated is set on a dynamic group's template whose chain names a member
// through a config variable ($remote_as, $local_as, $remote_ip), or holds a
// member a plugin inserted under a session condition: such a template has no
// library, because the instance a member names, or whether the condition
// holds, is known only once a peer's OPEN arrives. CompileResolved compiles
// it then.
//
// implied carries the pure-value provenance of every filter member Ze
// automatically inserted (built-in engine steps and plugin FilterInsertions).
// Safe for concurrent use: callers MUST NOT mutate borrowed refs, bindings or
// implied entries.
type Policy struct {
	chain           policy.Chain
	inProcess       []bool
	requiresIngress bool
	library         LibraryChain
	templated       TemplatedChain
	failedMember    string
	implied         []ImpliedFilter
}

// TemplatedChain judges and compiles, for one dynamic peer, the chain of a
// template whose members name instances through config variables, once the
// peer resolved them. bgp/config implements it (it holds the policy registry
// and the attribute bases the reactor does not import). An implementation is
// a comparable value: a reload compares templates with reflect.DeepEqual, so
// it MUST hold no func, and two built from the same config MUST be equal.
type TemplatedChain interface {
	// CompileResolved answers resolved, the template with its variables
	// replaced, for the peer whose facts are peer, judged as a static peer's
	// chain is at load and compiled: an inserted member whose session
	// condition does not hold for peer is dropped. A resolved name that no
	// instance matches, or that the attachment refuses, answers an error AND
	// a policy whose chain rejects every route (fail closed); the caller MUST
	// install that policy, never the unresolved one.
	CompileResolved(resolved Policy, peer PeerFilterInfo) (Policy, error)
}

// LibraryChain is a policy's compiled in-process chain over the BGP route
// view: a *policychain.Chain. filterapi names it by an interface because
// policychain imports this package. The chain is immutable and safe for
// concurrent runs, each with its own view and sets.
type LibraryChain interface {
	// Refused answers how many routes a member of the chain failed.
	Refused() uint64
	// SameDecisions reports whether other was compiled from what this chain was,
	// so both judge every route alike. A rebuilt chain holds new evaluator funcs,
	// which never compare equal, and its own counters, which say nothing of what
	// it decides, so reflect.DeepEqual answers neither question.
	SameDecisions(other LibraryChain) bool
	// SameMembers reports whether other runs the members this chain runs, under
	// the same attachment and bases, whatever final each was compiled under:
	// SameDecisions without the final.
	SameMembers(other LibraryChain) bool
	// NamesExternalFilter reports whether the chain runs filter of plugin as one
	// of its external members, the member a bgp:filter-definition-changed
	// notice names.
	NamesExternalFilter(plugin, filter string) bool
	// ExternalFilters answers the external members the chain runs, in chain
	// order: every filter NamesExternalFilter is true for. The caller owns the
	// answer.
	ExternalFilters() []ExternalFilter
	// CanAcceptEarly reports whether any member can accept a route before the
	// chain reaches its final disposition (for example a policy statement rule
	// with action accept or default accept).
	CanAcceptEarly() bool
}

// ExternalFilter names one active external member of a chain, split from its
// "<plugin>:<filter>" reference.
type ExternalFilter struct {
	Plugin string
	Filter string
}

// ExternalFilters answers the active external members of the policy, in chain
// order: every filter NamesExternalFilter is true for. A policy with no library
// chain answers from its text refs: in a template (Templated) a filter name can
// still hold a variable, and a ref of the form "<type>:<instance>" is answered
// as if its type were a plugin. The caller owns the answer.
func (p Policy) ExternalFilters() []ExternalFilter {
	if p.library != nil {
		return p.library.ExternalFilters()
	}
	var filters []ExternalFilter
	refs := p.chain.Refs()
	for i := range refs {
		if !p.ActiveExternal(i) {
			continue
		}
		plugin, filter, named := strings.Cut(refs[i].Name, ":")
		if !named {
			continue
		}
		filters = append(filters, ExternalFilter{Plugin: plugin, Filter: filter})
	}
	return filters
}

// NewPolicy constructs a configured policy and refuses a missing or unknown final.
// The caller MUST keep filters immutable for the lifetime of every derived policy.
func NewPolicy(filters []policy.Ref, final policy.Final) (Policy, error) {
	chain, err := policy.NewChain(filters, final)
	if err != nil {
		return Policy{}, err
	}
	return Policy{chain: chain}, nil
}

// InternalPolicy carries automatic filters without configuring an operator policy.
// The caller MUST keep filters immutable for the lifetime of every derived policy.
func InternalPolicy(filters []policy.Ref) Policy {
	return (Policy{}).WithFilters(filters)
}

// CompilePolicy wraps a chain extracted from config with no stage binding.
func CompilePolicy(chain policy.Chain) Policy {
	return Policy{chain: chain}
}

// Filters returns borrowed references. The caller MUST NOT mutate them.
func (p Policy) Filters() []policy.Ref { return p.chain.Refs() }

// Bindings returns the borrowed stage bindings, parallel to Filters, or nil when
// no ref is bound. The caller MUST NOT mutate them.
func (p Policy) Bindings() []bool { return p.inProcess }

// Final returns the configured final, or zero for an absent operator policy.
func (p Policy) Final() policy.Final { return p.chain.Final() }

// Configured distinguishes an explicit empty policy from an absent policy.
func (p Policy) Configured() bool { return p.chain.Configured() }

// InProcess reports that ref i is owned by its registered ingress stage. Named
// internal refs are not supported on export, even when the owner has an egress
// hook. i MUST index Filters.
func (p Policy) InProcess(i int) bool {
	if p.inProcess == nil {
		return false
	}
	return p.inProcess[i]
}

// ActiveExternal reports whether the per-peer RPC chain must execute ref i.
// i MUST index Filters. A policy with a library chain has no member on the
// text chain: its plugin filters are external members of the library chain,
// which reaches them itself (bgp/config compileLibraryChain).
func (p Policy) ActiveExternal(i int) bool {
	if p.library != nil {
		return false
	}
	return !p.chain.Refs()[i].Inactive && !p.InProcess(i)
}

// WithTemplated records that the policy is a template whose chain is
// compiled per dynamic peer by templated (Policy.CompileResolved). The caller
// MUST NOT also record a library: the template's names are not instances.
func (p Policy) WithTemplated(templated TemplatedChain) Policy {
	p.templated = templated
	return p
}

// Templated reports whether the policy is a template that CompileResolved
// still has to compile for a dynamic peer.
func (p Policy) Templated() bool { return p.templated != nil }

// CompileResolved answers p, whose variables the caller already resolved
// (WithBoundFilters over the resolved refs), compiled by the template's
// TemplatedChain for the peer whose facts are peer; p unchanged when the
// template is not templated, since its library already names the same
// instances. On error the returned policy fails closed and the caller MUST
// install it (TemplatedChain.CompileResolved). The answer is never templated
// again.
func (p Policy) CompileResolved(peer PeerFilterInfo) (Policy, error) {
	if p.templated == nil {
		return p, nil
	}
	templated := p.templated
	p.templated = nil
	return templated.CompileResolved(p, peer)
}

// SameDecisions reports whether p and other judge every route alike: the same
// refs, stage bindings and final, the same template, and library chains compiled
// from the same instances (LibraryChain.SameDecisions). A config reload rebuilds
// every policy, so a caller that asks "did the policy change" MUST ask this.
func (p Policy) SameDecisions(other Policy) bool {
	if p.chain.Final() != other.chain.Final() {
		return false
	}
	if !p.sameOwnMembers(other) {
		return false
	}
	if p.library == nil {
		return other.library == nil
	}
	return other.library != nil && p.library.SameDecisions(other.library)
}

// SameMembers reports whether p and other run the same members and differ at
// most in their final, configured or absent: SameDecisions without the final.
// Every route then reaches the end of both chains in the same state, so a
// caller that has already acted on the change of final owes no second
// evaluation of the chain.
func (p Policy) SameMembers(other Policy) bool {
	if !p.sameOwnMembers(other) {
		return false
	}
	if p.library == nil {
		return other.library == nil
	}
	return other.library != nil && p.library.SameMembers(other.library)
}

// sameOwnMembers compares what the policy itself records of its members: the
// refs, their stage bindings, the template and a failed member. The library
// chain compares its own compiled members (SameDecisions, SameMembers).
func (p Policy) sameOwnMembers(other Policy) bool {
	if p.failedMember != other.failedMember {
		return false
	}
	if !slices.Equal(p.chain.Refs(), other.chain.Refs()) {
		return false
	}
	if !slices.Equal(p.inProcess, other.inProcess) {
		return false
	}
	return reflect.DeepEqual(p.templated, other.templated)
}

// NamesExternalFilter reports whether the policy runs filter of plugin as an
// active external member, so a change to that filter's definition inside its
// plugin (bgp:filter-definition-changed) changes what the policy decides even
// though SameDecisions, which reads only the chain text, still answers true.
// With a library chain the chain's own external members answer
// (LibraryChain.NamesExternalFilter), because ActiveExternal is false for every
// text ref once a library exists. Without one, each active external text ref
// answers. An inactive ref, an in-process ref and a ref naming another plugin
// or filter answer false.
func (p Policy) NamesExternalFilter(plugin, filter string) bool {
	if p.library != nil {
		return p.library.NamesExternalFilter(plugin, filter)
	}
	refs := p.chain.Refs()
	for i := range refs {
		if !p.ActiveExternal(i) {
			continue
		}
		refPlugin, refFilter, named := strings.Cut(refs[i].Name, ":")
		if !named {
			continue
		}
		if refPlugin != plugin {
			continue
		}
		if refFilter == filter {
			return true
		}
	}
	return false
}

// FailedMember names the unresolved member of the fail-closed chain installed
// in place of a dynamic template. An explicitly rejecting policy has none.
func (p Policy) FailedMember() string { return p.failedMember }

// WithFailedMember records which resolved member prevented compilation.
func (p Policy) WithFailedMember(name string) Policy {
	p.failedMember = name
	return p
}

// Library answers the compiled library chain, nil when the policy has none.
func (p Policy) Library() LibraryChain { return p.library }

// WithLibrary records the compiled chain of the policy's library members. The
// caller MUST have compiled it from the same refs and final.
func (p Policy) WithLibrary(chain LibraryChain) Policy {
	p.library = chain
	return p
}

// RequiresIngress reports whether an active reference belongs to a registered
// ingress stage. Consumers MUST refuse other directions before executing any
// external filter, since a terminal response can stop traversal before that ref.
func (p Policy) RequiresIngress() bool { return p.requiresIngress }

// WithFilters replaces references while preserving the policy's disposition.
// Every replacement ref is unbound: a caller that keeps stage ownership across
// the replacement uses WithBoundFilters. The library chain is kept: a library
// member is a policy instance name, which variable resolution
// (resolveFilterVars) and canonicalization leave naming the same member. A
// chain naming a member through a variable has no library to keep: it is
// compiled after resolution (CompileResolved), and the templated mark is kept
// for that.
// The caller MUST keep filters immutable for the lifetime of every derived policy.
func (p Policy) WithFilters(filters []policy.Ref) Policy {
	p.chain = p.chain.WithRefs(filters)
	p.inProcess = nil
	p.requiresIngress = false
	return p
}

// WithBoundFilters replaces references and their stage bindings together while
// preserving the policy's disposition. inProcess MUST be nil or as long as
// filters; a nil slice records no binding. The caller MUST keep both slices
// immutable for the lifetime of every derived policy.
func (p Policy) WithBoundFilters(filters []policy.Ref, inProcess []bool) Policy {
	p = p.WithFilters(filters)
	if inProcess == nil {
		return p
	}
	if len(inProcess) != len(filters) {
		panic("BUG: filterapi: stage bindings do not run parallel to the filter refs")
	}
	p.inProcess = inProcess
	for i, ref := range filters {
		if ref.Inactive {
			continue
		}
		if inProcess[i] {
			p.requiresIngress = true
			break
		}
	}
	return p
}

// String returns the display name of pos. It is for display only; never
// compare against it.
func (pos ImpliedPosition) String() string {
	switch pos {
	case ImpliedPositionUnspecified:
		return "unspecified"
	case ImpliedPositionHead:
		return "head"
	case ImpliedPositionTail:
		return "tail"
	}
	return "unknown"
}

// Implied returns borrowed implied-filter entries describing members Ze
// automatically inserted. The caller MUST NOT mutate them.
func (p Policy) Implied() []ImpliedFilter { return p.implied }

// WithImplied appends entry to a fresh copy of the policy's implied-filter
// list, leaving the receiver's slice untouched.
func (p Policy) WithImplied(entry ImpliedFilter) Policy {
	entries := make([]ImpliedFilter, len(p.implied)+1)
	copy(entries, p.implied)
	entries[len(p.implied)] = entry
	p.implied = entries
	return p
}

// PrependImplied inserts entry at the front of a fresh copy of the policy's
// implied-filter list, leaving the receiver's slice untouched. Callers that
// Prepend a head filter call PrependImplied so Implied() stays in exact chain
// execution order.
func (p Policy) PrependImplied(entry ImpliedFilter) Policy {
	entries := make([]ImpliedFilter, len(p.implied)+1)
	entries[0] = entry
	copy(entries[1:], p.implied)
	p.implied = entries
	return p
}

// WithImpliedList replaces the policy's implied-filter list with an owned copy
// of entries (or nil when entries is empty), leaving the caller's slice free
// to mutate.
func (p Policy) WithImpliedList(entries []ImpliedFilter) Policy {
	if len(entries) == 0 {
		p.implied = nil
		return p
	}
	p.implied = slices.Clone(entries)
	return p
}

// Prepend puts ref, bound to its stage when inProcess is true, ahead of the
// policy's refs, keeping every existing binding, implied-filter entry, and the
// disposition. The result owns new slices; the receiver's borrowed ones are
// never written.
func (p Policy) Prepend(ref policy.Ref, inProcess bool) Policy {
	refs := make([]policy.Ref, 0, len(p.Filters())+1)
	refs = append(refs, ref)
	refs = append(refs, p.Filters()...)
	if !inProcess {
		if p.inProcess == nil {
			return p.WithBoundFilters(refs, nil)
		}
	}
	bound := make([]bool, len(refs))
	bound[0] = inProcess
	copy(bound[1:], p.inProcess)
	return p.WithBoundFilters(refs, bound)
}

// Append puts ref, bound to its stage when inProcess is true, at the tail of
// the policy's refs, keeping every existing binding, implied-filter entry, and
// the disposition (so an unconfigured policy stays Configured() == false for
// RFC 8212). The result owns new slices; the receiver's borrowed ones are
// never written.
func (p Policy) Append(ref policy.Ref, inProcess bool) Policy {
	old := p.Filters()
	refs := make([]policy.Ref, 0, len(old)+1)
	refs = append(refs, old...)
	refs = append(refs, ref)
	if !inProcess {
		if p.inProcess == nil {
			return p.WithBoundFilters(refs, nil)
		}
	}
	bound := make([]bool, len(refs))
	copy(bound, p.inProcess)
	bound[len(old)] = inProcess
	return p.WithBoundFilters(refs, bound)
}

// AcceptsAtEnd applies the final disposition for a known session type.
// The caller MUST supply the external classification from the policy's snapshot.
func (p Policy) AcceptsAtEnd(external bool) bool {
	if !p.Configured() {
		return UnconfiguredAccepts(external) // RFC 8212 Section 3
	}
	return p.chain.Final() == policy.FinalAccept
}

// AcceptsExportAtEnd applies the export final for one engine-classified route.
// The caller MUST derive kind from authenticated ownership before evaluation
// and supply the external classification from the same policy snapshot.
// Unknown provenance fails closed even when an operator final accepts.
func (p Policy) AcceptsExportAtEnd(external bool, kind ExportKind) bool {
	if !kind.Known() {
		return false
	}
	if !p.Configured() {
		return UnconfiguredExportAccepts(external, kind)
	}
	return p.AcceptsAtEnd(external)
}

// CanAccept reports whether p can accept at least one route for a known session
// type: either its final disposition accepts at the end of the chain, or an
// operator-configured member in its compiled library chain (such as a policy
// statement rule with action accept) can accept early before the chain reaches
// its final disposition. An unconfigured policy never accepts early under
// RFC 8212 Section 3.
func (p Policy) CanAccept(external bool) bool {
	if !p.Configured() {
		return UnconfiguredAccepts(external) // RFC 8212 Section 3
	}
	if p.AcceptsAtEnd(external) {
		return true
	}
	return p.library != nil && p.library.CanAcceptEarly()
}

// CanAcceptExport reports whether p can accept at least one route of kind on
// export. Unknown provenance fails closed even when an operator policy accepts.
func (p Policy) CanAcceptExport(external bool, kind ExportKind) bool {
	if !kind.Known() {
		return false
	}
	if !p.Configured() {
		return UnconfiguredExportAccepts(external, kind)
	}
	return p.CanAccept(external)
}

// UnconfiguredAccepts answers the end disposition of a policy the operator
// never configured, whose list holds only members plugins inserted or none:
// accept on an internal session, reject on an external one. It is the one
// statement of that rule; AcceptsAtEnd and a library chain compiled for such
// a policy (policychain.CompileUnconfigured) both read it, so an inserted
// member never changes what the session does at the end of its list.
// RFC 8212 Section 3: "Routes contained in an Adj-RIB-In associated with an EBGP peer SHALL NOT be considered eligible in the Decision Process if no explicit Import Policy has been applied."
// RFC 8212 Section 3: "Routes SHALL NOT be added to an Adj-RIB-Out associated with an EBGP peer if no explicit Export Policy has been applied."
func UnconfiguredAccepts(external bool) bool {
	return !external
}
