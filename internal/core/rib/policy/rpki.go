// Design: docs/architecture/rib/unified-locrib.md -- RPKI origin validation seam for route policy
// RFC: standards/rfc/short/rfc8893.md -- Sections 1 and 3: uniform origin validation across ingress, redistribution, and egress
// Related: policy.go -- Route.ValidationState

package policy

import (
	"maps"
	"net/netip"
	"sync"
	"sync/atomic"
)

// ValidationState is the RFC 6811 Section 2 RPKI Route Origin Validation state
// of a route.
type ValidationState uint8

const (
	// ValidationNotValidated means no validation state is available (no active
	// RPKI validator or the route carries no origin AS).
	ValidationNotValidated ValidationState = 0
	// ValidationValid means at least one covering VRP authorizes the prefix
	// length and origin AS (RFC 6811 Section 2).
	ValidationValid ValidationState = 1
	// ValidationNotFound means no covering VRP exists for the prefix (RFC 6811
	// Section 2).
	ValidationNotFound ValidationState = 2
	// ValidationInvalid means at least one covering VRP exists, and none
	// authorizes the prefix length and origin AS (RFC 6811 Section 2).
	ValidationInvalid ValidationState = 3
)

// OriginNone is the RFC 6811 Section 2 distinguished value "NONE" for an
// AS_PATH whose final segment is an AS_SET or another non-AS_SEQUENCE /
// non-confederation segment type.
const OriginNone uint32 = 0xFFFFFFFF

// OriginValidator evaluates the RFC 6811 Section 2 origin validation state for
// one (prefix, originAS) pair against the active ROA/VRP cache. Implementations
// MUST be safe for concurrent use and MUST NOT block.
type OriginValidator func(prefix netip.Prefix, originAS uint32) ValidationState

var (
	originValidator atomic.Pointer[OriginValidator]
	// localOriginAS holds the local AS of the BGP speaker of each routing
	// table. The map is never changed once published: a write publishes a
	// copy, so LocalOriginAS reads it with no lock.
	localOriginAS atomic.Pointer[map[uint32]uint32]
	// localOriginASMu orders the writers of localOriginAS.
	localOriginASMu sync.Mutex
)

// PublishLocalOriginAS publishes the local AS of the BGP speaker of the routing table
// so redistribution policy can validate the locally originated non-BGP routes of
// that table (static, connected, OSPF, IS-IS), which carry no BGP AS_PATH
// (RFC 8893 Section 3). Passing asn 0 clears the table, so its routes without an
// explicit origin AS evaluate as ValidationNotValidated. The caller MUST name a
// table: table 0 names none, and it panics.
func PublishLocalOriginAS(table, asn uint32) {
	if table == 0 {
		panic("BUG: rib policy: local origin AS published for no routing table")
	}
	localOriginASMu.Lock()
	defer localOriginASMu.Unlock()
	next := make(map[uint32]uint32)
	if current := localOriginAS.Load(); current != nil {
		maps.Copy(next, *current)
	}
	if asn == 0 {
		delete(next, table)
	} else {
		next[table] = asn
	}
	localOriginAS.Store(&next)
}

// LocalOriginAS returns the local AS published for the routing table, and false
// when no BGP speaker published one for it. The AS of another table is never the
// answer.
func LocalOriginAS(table uint32) (uint32, bool) {
	current := localOriginAS.Load()
	if current == nil {
		return 0, false
	}
	asn, ok := (*current)[table]
	return asn, ok
}

// SetOriginValidator publishes v as the process-wide RPKI origin validator read
// by ingress, redistribution, and egress policy evaluation (RFC 8893 Section 3).
// Passing nil clears the validator so ValidateOrigin answers ValidationNotValidated.
func SetOriginValidator(v OriginValidator) {
	if v == nil {
		originValidator.Store(nil)
		return
	}
	fn := v
	originValidator.Store(&fn)
}

// ValidateOrigin evaluates RFC 6811 Section 2 origin validation for (prefix,
// originAS) through the active origin validator, returning
// ValidationNotValidated when no validator is active or prefix is invalid.
//
// RFC 8893 Section 1: "A validating BGP speaker MUST apply Route Origin
// Validation policy semantics (see Section 2 of [RFC6811] and Section 4 of
// [RFC8481]) after applying any egress configuration and policy."
func ValidateOrigin(prefix netip.Prefix, originAS uint32) ValidationState {
	if !prefix.IsValid() {
		return ValidationNotValidated
	}
	v := originValidator.Load()
	if v == nil {
		return ValidationNotValidated
	}
	return (*v)(prefix, originAS)
}

// ValidationState returns the route's RPKI origin validation state (RFC 6811
// Section 2, RFC 8893 Section 3), or ValidationNotValidated when the route
// carries no origin AS or no validator is active.
func (r Route) ValidationState() ValidationState {
	if !r.HasOriginAS {
		return ValidationNotValidated
	}
	return ValidateOrigin(r.Prefix, r.OriginAS)
}
