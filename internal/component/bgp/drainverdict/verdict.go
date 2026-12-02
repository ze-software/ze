// Design: docs/architecture/plugin/rib-storage-design.md — BGP stop-drain verdict
// Detail: rewrite.go — zero-allocation wire attribute rewrite, growth, and withhold
// RFC: standards/rfc/short/rfc8326.md — Graceful BGP Session Shutdown (Sections 1, 4, 4.2, Appendix C.1)
// RFC: standards/rfc/short/rfc4456.md — Route Reflection (Section 10)
// RFC: standards/rfc/short/rfc7947.md — IXP BGP Route Server (Section 2.2.4)
// RFC: standards/rfc/short/rfc4271.md — BGP-4 (Sections 5.1.5, 9.2)
//
// Package drainverdict implements the leaf BGP stop-drain verdict, scope epoch,
// wire attribute rewrite f(U, scope), exact growth calculation, and replay
// withhold comparison. It imports neither the BGP reactor nor bgp-rib so both
// share one authoritative implementation without import cycles.
package drainverdict

import (
	"cmp"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Epoch identifies one drain scope change across process generations.
// Generation is owned by the plugin server and increments on respawn; Counter
// increments on every scope change within a reactor instance. Ordered
// Generation first, then Counter.
//
// Safe for concurrent use (immutable value type).
type Epoch struct {
	Generation uint64
	Counter    uint64
}

// Compare orders e against other, Generation first then Counter.
// Returns -1 if e < other, 0 if equal, +1 if e > other.
func (e Epoch) Compare(other Epoch) int {
	if c := cmp.Compare(e.Generation, other.Generation); c != 0 {
		return c
	}
	return cmp.Compare(e.Counter, other.Counter)
}

// Before reports whether e is strictly older than other.
func (e Epoch) Before(other Epoch) bool {
	return e.Compare(other) < 0
}

// IsZero reports whether e is the initial epoch (0, 0).
func (e Epoch) IsZero() bool {
	return e.Generation == 0 && e.Counter == 0
}

// String formats e for diagnostics and error messages.
func (e Epoch) String() string {
	var b textbuf.Buffer
	return b.Str("generation ").Uint(e.Generation).Str(" epoch ").Uint(e.Counter).String()
}

// ScopeFields holds the drain toggles that decide whether a path is rewritten,
// independent of Epoch.
type ScopeFields struct {
	Router bool
}

// Scope is one immutable drain scope published by the reactor behind an atomic
// pointer and loaded once per UPDATE write inside writeMu. Replaced holds the
// ScopeFields this change replaced; for the initial epoch-0 scope both equal
// the zero undrained ScopeFields, so EqualsReplaced is true only before any
// scope change.
//
// Safe for concurrent use (immutable value type).
type Scope struct {
	Router   bool
	Epoch    Epoch
	Replaced ScopeFields
}

// Fields returns the active toggle fields of s without its epoch.
func (s Scope) Fields() ScopeFields {
	return ScopeFields{Router: s.Router}
}

// EqualsReplaced reports whether s's active fields equal the fields it
// replaced. True only for the initial epoch-0 scope before any scope change;
// a drain-marked replay loaded under such a scope is demoted to a refresh.
func (s Scope) EqualsReplaced() bool {
	return s.Fields() == s.Replaced
}

// ReplacedScope returns a Scope whose active fields are s.Replaced, for
// evaluating f's change under the scope that s replaced.
func (s Scope) ReplacedScope() Scope {
	return Scope{Router: s.Replaced.Router}
}

// Provenance classifies where an advertised BGP path originated.
// Zero is ProvenanceNone: absent or unresolved provenance is never guessed as
// an origination or as eBGP-learned.
type Provenance uint8

const (
	// ProvenanceNone indicates absent or unresolvable provenance.
	ProvenanceNone Provenance = iota
	// ProvenanceOriginated indicates a path locally originated by this router.
	ProvenanceOriginated
	// ProvenanceEBGP indicates a path learned over an eBGP session.
	ProvenanceEBGP
	// ProvenanceIBGP indicates a path learned over an iBGP session.
	ProvenanceIBGP
)

// String returns a human-readable name for p.
func (p Provenance) String() string {
	switch p {
	case ProvenanceNone:
		return "none"
	case ProvenanceOriginated:
		return "originated"
	case ProvenanceEBGP:
		return "ebgp"
	case ProvenanceIBGP:
		return "ibgp"
	default:
		panic("BUG: invalid drain provenance")
	}
}

// DestClass classifies the destination peer of an outbound UPDATE.
// Zero is DestUnspecified so an uninitialized destination refuses to tag.
type DestClass uint8

const (
	// DestUnspecified indicates an uninitialized destination class.
	DestUnspecified DestClass = iota
	// DestEBGP is an eBGP peer that is not a route-server client.
	DestEBGP
	// DestRSClient is an eBGP route-server client.
	DestRSClient
	// DestIBGP is an iBGP peer (route-reflector client or non-client).
	DestIBGP
)

// String returns a human-readable name for d.
func (d DestClass) String() string {
	switch d {
	case DestUnspecified:
		return "unspecified"
	case DestEBGP:
		return "ebgp"
	case DestRSClient:
		return "rs-client"
	case DestIBGP:
		return "ibgp"
	default:
		panic("BUG: invalid drain destination class")
	}
}

// Action is the rewrite the drain verdict selects for one outbound UPDATE.
type Action uint8

const (
	// ActionUntouched leaves the UPDATE body unchanged.
	ActionUntouched Action = iota
	// ActionTag adds the GRACEFUL_SHUTDOWN community (65535:0) when absent.
	ActionTag
	// ActionTagLocalPref0 adds GRACEFUL_SHUTDOWN (65535:0) when absent and sets LOCAL_PREF to 0.
	ActionTagLocalPref0
	// ActionLocalPref0 sets LOCAL_PREF to 0 without adding GRACEFUL_SHUTDOWN
	// (when the destination suppresses standard communities).
	ActionLocalPref0
)

// AddsTag reports whether a asks to ensure GRACEFUL_SHUTDOWN (65535:0) is present.
func (a Action) AddsTag() bool {
	switch a {
	case ActionTag, ActionTagLocalPref0:
		return true
	case ActionUntouched, ActionLocalPref0:
		return false
	default:
		panic("BUG: invalid drain action")
	}
}

// SetsLocalPref0 reports whether a asks to set LOCAL_PREF to 0.
func (a Action) SetsLocalPref0() bool {
	switch a {
	case ActionTagLocalPref0, ActionLocalPref0:
		return true
	case ActionUntouched, ActionTag:
		return false
	default:
		panic("BUG: invalid drain action")
	}
}

// String returns a human-readable name for a.
func (a Action) String() string {
	switch a {
	case ActionUntouched:
		return "untouched"
	case ActionTag:
		return "GRACEFUL_SHUTDOWN"
	case ActionTagLocalPref0:
		return "GRACEFUL_SHUTDOWN and LOCAL_PREF 0"
	case ActionLocalPref0:
		return "LOCAL_PREF 0"
	default:
		panic("BUG: invalid drain action")
	}
}

// Change records the observable modifications f(U, action) made to an undrained
// UPDATE body U. Equal Change values under two scopes mean the peer already
// holds the path in the same wire form.
type Change struct {
	TagAdded          bool
	LocalPrefReplaced bool
}

// Any reports whether f changed anything in U.
func (c Change) Any() bool {
	return c.TagAdded || c.LocalPrefReplaced
}

// Judge returns the drain rewrite action for a path with provenance sent to a
// peer of destClass under scope. When suppressStdComm is true, standard
// communities (code 8) are suppressed toward the destination: ActionTag
// becomes ActionUntouched and ActionTagLocalPref0 becomes ActionLocalPref0.
//
// ProvenanceNone is always ActionUntouched: an absent source is never guessed
// as an origination or as eBGP-learned.
func Judge(provenance Provenance, destClass DestClass, suppressStdComm bool, scope Scope) Action {
	if !scope.Router {
		return ActionUntouched
	}
	action := judgeMatrix(provenance, destClass)
	if suppressStdComm {
		return maskSendCommunity(action)
	}
	return action
}

// judgeMatrix evaluates the 3x3 (provenance x destination class) drain matrix
// before applying send-community suppression.
func judgeMatrix(provenance Provenance, destClass DestClass) Action {
	switch destClass {
	case DestUnspecified:
		return ActionUntouched

	case DestEBGP:
		switch provenance {
		case ProvenanceNone:
			return ActionUntouched
		case ProvenanceOriginated, ProvenanceEBGP, ProvenanceIBGP:
			// RFC 8326 Section 4.2: "This policy tags the paths propagated over the session with the GRACEFUL_SHUTDOWN community."
			// RFC 8326 Section 4.2: "In the case of a shutdown of the whole router, in addition to the graceful shutdown of all EBGP sessions, there is a need to gracefully shut down the routes originated by this router (e.g., BGP aggregates redistributed from other protocols, including static routes)."
			// RFC 4271 Section 5.1.5: "A BGP speaker MUST NOT include this attribute in UPDATE messages it sends to external peers, except in the case of BGP Confederations"
			return ActionTag
		default:
			panic("BUG: invalid drain provenance")
		}

	case DestRSClient:
		switch provenance {
		case ProvenanceNone:
			return ActionUntouched
		case ProvenanceOriginated:
			// RFC 8326 Section 4.2: "In the case of a shutdown of the whole router, in addition to the graceful shutdown of all EBGP sessions, there is a need to gracefully shut down the routes originated by this router (e.g., BGP aggregates redistributed from other protocols, including static routes)."
			// RFC 4271 Section 5.1.5: "A BGP speaker MUST NOT include this attribute in UPDATE messages it sends to external peers, except in the case of BGP Confederations"
			return ActionTag
		case ProvenanceEBGP, ProvenanceIBGP:
			// RFC 7947 Section 2.2.4: "Transitive as well as non-transitive Communities attributes applied to an NLRI UPDATE sent to a route server SHOULD NOT be modified, processed, or removed, except as defined by local policy."
			return ActionUntouched
		default:
			panic("BUG: invalid drain provenance")
		}

	case DestIBGP:
		switch provenance {
		case ProvenanceNone:
			return ActionUntouched
		case ProvenanceOriginated:
			// RFC 8326 Section 4.2: "In the case of a shutdown of the whole router, in addition to the graceful shutdown of all EBGP sessions, there is a need to gracefully shut down the routes originated by this router (e.g., BGP aggregates redistributed from other protocols, including static routes)."
			// RFC 8326 Section 4: "The LOCAL_PREF value SHOULD be lower than any of the alternative paths."
			// RFC 8326 Section 4: "The RECOMMENDED value is 0."
			return ActionTagLocalPref0
		case ProvenanceEBGP:
			// RFC 8326 Section 4.2: "This policy tags the paths received over the session with the GRACEFUL_SHUTDOWN community and sets LOCAL_PREF to a low value."
			// RFC 8326 Section 4: "The LOCAL_PREF value SHOULD be lower than any of the alternative paths."
			// RFC 8326 Section 4: "The RECOMMENDED value is 0."
			return ActionTagLocalPref0
		case ProvenanceIBGP:
			// RFC 8326 Section 1: "Other maintenance cases, such as the shutdown of an IBGP session or the establishment of an EBGP session, are out of scope for this document."
			// RFC 8326 Appendix C.1: "For the shutdown of an IBGP session, provided the IBGP topology is viable after the maintenance of the session (i.e., if all BGP speakers of the AS have an IBGP signaling path for all prefixes advertised on this graceful shutdown IBGP session), then the shutdown of an IBGP session does not lead to transient unreachability."
			// RFC 8326 Appendix C.1: "As a consequence, no specific graceful shutdown action is required."
			// RFC 4456 Section 10: "In addition, when a RR reflects a route, it SHOULD NOT modify the following path attributes: NEXT_HOP, AS_PATH, LOCAL_PREF, and MED."
			return ActionUntouched
		default:
			panic("BUG: invalid drain provenance")
		}

	default:
		panic("BUG: invalid drain destination class")
	}
}

// maskSendCommunity drops the GRACEFUL_SHUTDOWN community tag when the
// destination peer's send-community configuration suppresses standard
// communities (attribute code 8).
func maskSendCommunity(action Action) Action {
	switch action {
	case ActionUntouched:
		return ActionUntouched
	case ActionTag:
		return ActionUntouched
	case ActionTagLocalPref0:
		return ActionLocalPref0
	case ActionLocalPref0:
		return ActionLocalPref0
	default:
		panic("BUG: invalid drain action")
	}
}
