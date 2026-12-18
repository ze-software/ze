// Design: docs/architecture/api/commands.md — per-command declarations: the kinds of show rib bgp's origin, rpki and stale keys
// Related: register_rib_value_kinds.go — the other value kinds of the keys of the bgp provider of show rib

package plugin

import (
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// The names of the value kinds of the `| limit origin`, `| limit rpki` and
// `| limit stale` keys of the bgp provider of show rib. bgp/plugins/cmd/rib
// names them on the provider's keys; bgp-rib applies the narrowing each key
// asks for. Each kind is a closed set of words, so the dispatcher refuses any
// other word by naming the set, and Tab offers it.
const (
	// ValueKindBGPOrigin is the ORIGIN path attribute of a path, as its
	// lowercase name (RFC 4271 Section 5.1.1: IGP, EGP, INCOMPLETE).
	ValueKindBGPOrigin = "bgp-origin"
	// ValueKindRPKIValidationState is the RFC 6811 Section 2 origin
	// validation state of a received path.
	ValueKindRPKIValidationState = "rpki-validation-state"
	// ValueKindBGPStale is the graceful-restart stale mark of a path: gr for
	// a path a graceful restart retains (RFC 4724), llgr for one a
	// long-lived graceful restart retains (RFC 9494).
	ValueKindBGPStale = "bgp-stale"
)

// The words of the bgp-stale kind, the values of `| limit stale` that bgp-rib
// reads.
const (
	StaleWordGR   = "gr"
	StaleWordLLGR = "llgr"
)

// rpkiValidationStates are the RFC 6811 Section 2 states a received path can
// be validated to, in the order a refusal lists them; each is written as
// attribute.OriginValidationState names it, the one spelling of the set.
var rpkiValidationStates = []attribute.OriginValidationState{
	attribute.OriginValidationValid,
	attribute.OriginValidationInvalid,
	attribute.OriginValidationNotFound,
}

func init() {
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindBGPOrigin, Check: checkBGPOrigin,
		Noun: "BGP origin", Plural: "BGP origins", Example: attribute.OriginTextNames()[0],
		Enumerate: attribute.OriginTextNames,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindRPKIValidationState, Check: checkRPKIValidationState,
		Noun: "RPKI validation state", Plural: "RPKI validation states",
		Example: attribute.OriginValidationValid.String(), Enumerate: rpkiValidationStateNames,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindBGPStale, Check: checkBGPStale,
		Noun: "stale mark", Plural: "stale marks", Example: StaleWordGR,
		Enumerate: staleWords,
	})
}

// checkBGPOrigin accepts one of the lowercase ORIGIN names, exactly as
// attribute.OriginFromText reads them.
func checkBGPOrigin(value string) (string, command.ValueVerdict, string) {
	if _, known := attribute.OriginFromText(value); !known {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// checkRPKIValidationState accepts the name of one RFC 6811 state, as
// attribute.OriginValidationState writes it, and no other spelling.
func checkRPKIValidationState(value string) (string, command.ValueVerdict, string) {
	if !slices.Contains(rpkiValidationStateNames(), value) {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// checkBGPStale accepts gr or llgr.
func checkBGPStale(value string) (string, command.ValueVerdict, string) {
	if !slices.Contains(staleWords(), value) {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// rpkiValidationStateNames answers the names of the RFC 6811 states, in
// rpkiValidationStates order. Safe for concurrent use.
func rpkiValidationStateNames() []string {
	names := make([]string, 0, len(rpkiValidationStates))
	for _, state := range rpkiValidationStates {
		names = append(names, state.String())
	}
	return names
}

// staleWords answers the words of the bgp-stale kind. Safe for concurrent use.
func staleWords() []string {
	return []string{StaleWordGR, StaleWordLLGR}
}
