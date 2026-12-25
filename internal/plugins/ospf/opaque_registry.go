// Design: docs/architecture/ospf/ospf-ext-1-opaque-framework.md -- RFC 5250 opaque consumer registry.
// RFC: standards/rfc/short/rfc5250.md -- §9 Opaque Type registry; §3 origination/reception hooks.
//
// The opaque framework is a registration API: a consumer module (the future ext-2 TE,
// ext-3 Router-Information, ext-4 Extended-Link/Prefix, ext-9 Grace-LSA specs) claims an
// Opaque Type from its own init() and supplies origination and reception hooks. The
// carrier here names NO consumer and interprets NO opaque body (ai/rules/plugins.md);
// removing a consumer removes its registerOpaqueConsumer call and all its behavior,
// leaving the carrier intact. The registry is process-global (populated at init) and the
// engine discovers it at startup, exactly as the guide describes FRR's opaque framework.

package ospf

import (
	"errors"
	"sync"

	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// OpaqueScope is the RFC 5250 §3 flooding scope of an opaque LSA. Its underlying value is
// the LS type that carries the scope: 9 link-local, 10 area-local, 11 AS-wide.
type OpaqueScope uint8

const (
	// OpaqueScopeLink is the RFC 5250 Type-9 link-local flooding scope.
	OpaqueScopeLink OpaqueScope = OpaqueScope(types.LSTypeOpaqueLink)
	// OpaqueScopeArea is the RFC 5250 Type-10 area-local flooding scope.
	OpaqueScopeArea OpaqueScope = OpaqueScope(types.LSTypeOpaqueArea)
	// OpaqueScopeAS is the RFC 5250 Type-11 AS-wide flooding scope.
	OpaqueScopeAS OpaqueScope = OpaqueScope(types.LSTypeOpaqueAS)
)

// lsType returns the opaque LS type this scope selects.
func (s OpaqueScope) lsType() types.LSType { return types.LSType(s) }

// valid reports whether s is one of the three RFC 5250 opaque scopes.
func (s OpaqueScope) valid() bool { return s.lsType().IsOpaque() }

// opaqueScopes is every scope the type carries, in LS type order. String spells each
// one, keeping parseOpaqueScope's vocabulary identical to the rendered names.
var opaqueScopes = [...]OpaqueScope{OpaqueScopeLink, OpaqueScopeArea, OpaqueScopeAS}

// parseOpaqueScope maps a scope word to its flooding scope, reading String so the
// word an operator types and the word Ze renders are one spelling. The words are the
// ones ze-ospf-conf.yang (router-information/scope) and ze-ospf-cmd.yang (debug inject
// scope) declare, and yang_vocabulary_test.go gates the two sides against each other.
func parseOpaqueScope(word string) (OpaqueScope, bool) {
	for _, scope := range opaqueScopes {
		if scope.String() == word {
			return scope, true
		}
	}
	return 0, false
}

// String returns a stable lowercase scope name.
func (s OpaqueScope) String() string {
	switch s {
	case OpaqueScopeLink:
		return extRegistryLink
	case OpaqueScopeArea:
		return scopeAreaName
	case OpaqueScopeAS:
		return scopeASName
	default:
		panic("BUG: OpaqueScope.String: invalid scope")
	}
}

// opaqueOrigination is one opaque LSA a consumer asks the framework to originate. The
// framework assigns the sequence number, builds the LSA header (LS type from the
// consumer's registered scope, Link State ID from the Opaque Type + this OpaqueID),
// installs it, and floods it to opaque-capable neighbors.
type opaqueOrigination struct {
	// OpaqueID is the low 24 bits of the Link State ID (the consumer's instance id).
	OpaqueID uint32
	// Area is the target area for an area-scope (Type 10) consumer; ignored otherwise.
	Area types.AreaID
	// Interface is the target interface for a link-scope (Type 9) consumer; ignored otherwise.
	Interface string
	// Body is the opaque information (the bytes after the 20-byte LSA header).
	Body []byte
	// Withdraw MaxAge-flushes a previously originated instance through the purge path.
	Withdraw bool
	// Scope optionally overrides the consumer's registered flooding scope for THIS
	// origination. Zero means "use the registered scope". A consumer that floods some of
	// its instances at a different scope than others (e.g. RFC 5392 inter-AS TE choosing
	// Type 10 vs Type 11 per link) sets it; single-scope consumers leave it zero.
	Scope OpaqueScope
}

// opaqueInstanceScope declares which network instances an opaque consumer runs in.
// Keeping this tag on the registration lets the opaque carrier isolate default-only
// consumers (TE, RI, Extended Prefix/Link, Segment Routing) from per-instance
// consumers (Grace-LSA) without naming any consumer.
type opaqueInstanceScope uint8

const (
	// opaqueInstanceDefaultOnly restricts origination and reception to default-instance
	// engines.
	opaqueInstanceDefaultOnly opaqueInstanceScope = iota
	// opaqueInstanceAll allows both default-instance and named-instance engines to run
	// the consumer against their own engine state.
	opaqueInstanceAll
)

// allowsEngine reports whether a consumer registered with s runs for e.
func (s opaqueInstanceScope) allowsEngine(e *engine) bool {
	switch s {
	case opaqueInstanceDefaultOnly:
		return !e.isNamedInstance()
	case opaqueInstanceAll:
		return true
	default:
		panic("BUG: ospf: invalid opaqueInstanceScope")
	}
}

// opaqueOriginateFunc returns the set of opaque LSAs a consumer currently wants
// originated for router on engine e. The framework calls it on each self-LSA
// origination pass; an unchanged return floods nothing (origination is idempotent).
type opaqueOriginateFunc func(e *engine, router types.RouterID) []opaqueOrigination

// opaqueReceived is one received opaque LSA delivered to its registered consumer after a
// newer install. Body is a view valid only during the callback; a consumer that retains
// it MUST copy.
type opaqueReceived struct {
	OpaqueType        uint8
	OpaqueID          uint32
	Scope             OpaqueScope
	Area              types.AreaID
	Interface         string
	AdvertisingRouter types.RouterID
	Body              []byte
	// Age is the received LSA's LS age in seconds (RFC 2328 §12.1.1). It surfaces the grace
	// clock the RFC 3623 Grace-LSA helper needs (remaining grace = Grace Period - LS age); it
	// is additive and zero for consumers that do not consult it (TE/RI/Extended-Prefix/Link).
	Age uint16
	// Reachable is the RFC 5250 §5 originator reachability. It is always true for Type 9
	// and Type 10; for a Type-11 (AS-wide) LSA it is false when the originating router is
	// not reachable in the route table, and the consumer must not use the LSA.
	Reachable bool
	// Withdrawn is true when the delivered LSA is a MaxAge purge (RFC 2328 §14): the
	// originator or a MinLSInterval-aged instance is being removed. A consumer that keeps
	// derived state (e.g. a TED) removes the corresponding entry instead of upserting.
	Withdrawn bool
}

// opaqueReceiveFunc is invoked after a newer opaque LSA of the consumer's Opaque Type is
// installed on engine e (RFC 5250 §3). It is never called for an equal or older duplicate.
type opaqueReceiveFunc func(e *engine, r opaqueReceived)

type opaqueConsumer struct {
	opaqueType    uint8
	scope         OpaqueScope
	instanceScope opaqueInstanceScope
	onOriginate   opaqueOriginateFunc
	onReceive     opaqueReceiveFunc
}

var (
	opaqueMu        sync.RWMutex
	opaqueConsumers = map[uint8]opaqueConsumer{}
)

// ErrOpaqueScopeInvalid is returned when a consumer registers with a scope that is not
// one of the three RFC 5250 opaque scopes (link/area/AS).
var ErrOpaqueScopeInvalid = errors.New("ospf: invalid opaque scope (must be link/area/AS)")

// ErrOpaqueTypeRegistered is returned when a consumer registers an Opaque Type that
// another consumer already owns. RFC 5250 §9: an Opaque Type identifies one application.
var ErrOpaqueTypeRegistered = errors.New("ospf: opaque type already registered")

// registerScopedOpaqueConsumer registers an engine-aware consumer for one Opaque Type at
// one flooding scope and network-instance scope. The carrier passes the receiving or
// originating *engine on every callback, keeping the process-global registry free of
// per-engine closures and consumer-agnostic.
func registerScopedOpaqueConsumer(opaqueType uint8, scope OpaqueScope, instanceScope opaqueInstanceScope, onOriginate opaqueOriginateFunc, onReceive opaqueReceiveFunc) error {
	if !scope.valid() {
		return ErrOpaqueScopeInvalid
	}
	opaqueMu.Lock()
	defer opaqueMu.Unlock()
	if _, dup := opaqueConsumers[opaqueType]; dup {
		return ErrOpaqueTypeRegistered
	}
	opaqueConsumers[opaqueType] = opaqueConsumer{
		opaqueType:    opaqueType,
		scope:         scope,
		instanceScope: instanceScope,
		onOriginate:   onOriginate,
		onReceive:     onReceive,
	}
	return nil
}

// registerOpaqueConsumer registers a default-instance consumer for one Opaque Type at
// one flooding scope. Registering a duplicate Opaque Type is rejected -- an Opaque Type
// is owned by exactly one application (RFC 5250 §9). Either callback may be nil (an
// origination-only or reception-only consumer).
func registerOpaqueConsumer(opaqueType uint8, scope OpaqueScope, onOriginate func(types.RouterID) []opaqueOrigination, onReceive func(opaqueReceived)) error {
	var orig opaqueOriginateFunc
	if onOriginate != nil {
		orig = func(_ *engine, router types.RouterID) []opaqueOrigination {
			return onOriginate(router)
		}
	}
	var recv opaqueReceiveFunc
	if onReceive != nil {
		recv = func(_ *engine, r opaqueReceived) {
			onReceive(r)
		}
	}
	return registerScopedOpaqueConsumer(opaqueType, scope, opaqueInstanceDefaultOnly, orig, recv)
}

// lookupOpaqueConsumer returns the consumer registered for opaqueType.
func lookupOpaqueConsumer(opaqueType uint8) (opaqueConsumer, bool) {
	opaqueMu.RLock()
	defer opaqueMu.RUnlock()
	c, ok := opaqueConsumers[opaqueType]
	return c, ok
}

// opaqueConsumerSnapshot returns a copy of every registered consumer, for the engine's
// per-pass origination discovery.
func opaqueConsumerSnapshot() []opaqueConsumer {
	opaqueMu.RLock()
	defer opaqueMu.RUnlock()
	out := make([]opaqueConsumer, 0, len(opaqueConsumers))
	for _, c := range opaqueConsumers {
		out = append(out, c)
	}
	return out
}

// resetOpaqueConsumers clears the registry. Test-only helper; production never calls it.
func resetOpaqueConsumers() {
	opaqueMu.Lock()
	opaqueConsumers = map[uint8]opaqueConsumer{}
	opaqueMu.Unlock()
}

// safeOpaqueCall runs a registered consumer's callback inside the engine's consumer
// boundary, so a single bad consumer cannot crash the engine or wedge the LSDB lock (RFC
// 5250 framework isolation, AC-15/R-9). Every panic is logged, counted in
// ze_task_panics_total{component="ospf",task="consumer"} and crash-recorded by the guard;
// onPanic, which MUST be non-nil, then increments the consumer's own error counter
// (ze_ospf_opaque_consumer_errors_total, ze_ospf_ext_subtlv_errors_total). unit names the
// consumer for the log line.
func safeOpaqueCall(unit string, onPanic, fn func()) {
	defer enginePanics().consumer.Contain(unitContext(unit), onContained(onPanic))
	fn()
}
