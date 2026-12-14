// Design: docs/architecture/api/commands.md -- per-command declarations: value kinds and default selectors of the `show ospf*` `| limit` keys
// Related: cmd_pipes.go -- pipeDecls types each `| limit` key with these kinds; the handlers convert the values they accepted
// Related: register.go -- commandDecls declares the default selectors of these keys

package ospf

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// The value kinds of the `show ospf*` `| limit` keys. The OSPFv2 and OSPFv3
// LSA-type keys accept different sets (`summary` and `opaque-area` on
// `show ospf database`, `inter-area-prefix` and `extended` on
// `show ospf ipv6 database`), so each has its own kind.
const (
	valueKindRouterID      = "ospf-router-id"
	valueKindAddressFamily = "ospf-address-family"
	valueKindLSAType       = "ospf-lsa-type"
	valueKindV3LSAType     = "ospfv3-lsa-type"
	valueKindLSAScope      = "ospf-lsa-scope"
)

// limitValueLenMax bounds a value the kinds judge: the longest value any of
// them accepts is seventeen bytes, so a longer word is refused before it is
// lowered.
const limitValueLenMax = 64

// v3ScopeValues lists the `show ospf ipv6 database | limit scope` values, the
// ones v3ScopeSelector maps (its empty value is no typed word). A unit test
// pins that v3ScopeSelector accepts each of them.
var v3ScopeValues = []string{"all", extRegistryLink, scopeLinkLocal, scopeAreaName, scopeASName}

// registerLimitKinds registers the value kinds of the `show ospf*` `| limit`
// keys, so the dispatcher judges each value, and the one word typed after a
// command that names the key its default selector, before the command runs.
func registerLimitKinds() {
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindRouterID,
		Check: func(value string) (string, command.ValueVerdict, string) {
			if _, err := types.ParseRouterID(value); err != nil {
				return "", command.ValueMalformed, ""
			}
			return value, command.ValueAccepted, ""
		},
		Noun:    "OSPF router ID",
		Plural:  "OSPF router IDs",
		Example: "192.0.2.1",
		Form:    "An OSPF router ID is four decimal octets separated by dots, such as 192.0.2.1",
	})
	command.RegisterValueKind(command.ValueKind{
		Name:      valueKindAddressFamily,
		Check:     checkAddressFamily,
		Noun:      "OSPFv3 address family",
		Plural:    "OSPFv3 address families",
		Example:   afNameIPv6Unicast,
		Enumerate: addressFamilyNames,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindLSAType,
		Check: func(value string) (string, command.ValueVerdict, string) {
			return checkMapped(value, ospfDatabaseTypeMap)
		},
		Noun:      "OSPFv2 LSA type",
		Plural:    "OSPFv2 LSA types",
		Example:   dbTypeRouter,
		Enumerate: func() []string { return sortedKeys(ospfDatabaseTypeMap) },
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindV3LSAType,
		Check: func(value string) (string, command.ValueVerdict, string) {
			return checkMapped(value, ospfV3DatabaseTypeMap)
		},
		Noun:      "OSPFv3 LSA type",
		Plural:    "OSPFv3 LSA types",
		Example:   dbTypeRouter,
		Enumerate: func() []string { return sortedKeys(ospfV3DatabaseTypeMap) },
	})
	command.RegisterValueKind(command.ValueKind{
		Name:      valueKindLSAScope,
		Check:     checkLSAScope,
		Noun:      "OSPFv3 flooding scope",
		Plural:    "OSPFv3 flooding scopes",
		Example:   scopeAreaName,
		Enumerate: func() []string { return slices.Clone(v3ScopeValues) },
	})
}

// lowerLimitValue answers value lowered, or false when it is empty or longer
// than any value a kind of this file accepts.
func lowerLimitValue(value string) (string, bool) {
	if value == "" {
		return "", false
	}
	if len(value) > limitValueLenMax {
		return "", false
	}
	return strings.ToLower(value), true
}

// checkAddressFamily accepts an OSPFv3 address-family name, without regard to
// case, as afFromCanonicalName reads it. Whether that family runs is the
// view's own answer (afNotRunningError), not the kind's.
func checkAddressFamily(value string) (string, command.ValueVerdict, string) {
	lowered, formed := lowerLimitValue(value)
	if !formed {
		return "", command.ValueMalformed, ""
	}
	if _, known := afFromCanonicalName(lowered); !known {
		return "", command.ValueUnknown, ""
	}
	return lowered, command.ValueAccepted, ""
}

// addressFamilyNames answers every OSPFv3 address-family name, in RFC 5838
// range order.
func addressFamilyNames() []string {
	names := make([]string, 0, len(afRangeOrder))
	for _, af := range afRangeOrder {
		names = append(names, af.String())
	}
	return names
}

// checkMapped accepts a key of table, without regard to case, and answers it
// lowered. The tables are read-only after package initialization, so the check
// is safe for concurrent use.
func checkMapped(value string, table map[string]string) (string, command.ValueVerdict, string) {
	lowered, formed := lowerLimitValue(value)
	if !formed {
		return "", command.ValueMalformed, ""
	}
	if _, known := table[lowered]; !known {
		return "", command.ValueUnknown, ""
	}
	return lowered, command.ValueAccepted, ""
}

// checkLSAScope accepts a value of v3ScopeValues, without regard to case.
func checkLSAScope(value string) (string, command.ValueVerdict, string) {
	lowered, formed := lowerLimitValue(value)
	if !formed {
		return "", command.ValueMalformed, ""
	}
	if !slices.Contains(v3ScopeValues, lowered) {
		return "", command.ValueUnknown, ""
	}
	return lowered, command.ValueAccepted, ""
}

// sortedKeys answers the keys of table, sorted.
func sortedKeys(table map[string]string) []string {
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// unjudgedLimitValue refuses a `| limit` value that reached a handler without
// the dispatcher's judgment by its key's kind: a Ze defect, never a second
// operator judgment of a value the kind already judged.
func unjudgedLimitValue(cmd, key, value, kind string) *opererr.Error {
	return opererr.New(
		"internal error: "+cmd+" | limit "+key+" "+strconv.Quote(value)+" was not judged before the command ran",
		"the dispatcher judges this value by the "+kind+" kind first; reaching the handler unjudged is a Ze defect",
		cmd,
	)
}
