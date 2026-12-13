// Design: docs/architecture/api/commands.md -- per-command declarations: value kinds, default selectors and retired spellings of the `show ospf*` `| limit` keys
// Related: cmd_pipes.go -- pipeDecls types each `| limit` key with these kinds; the handlers convert the values they accepted
// Related: register.go -- commandDecls declares the default selectors and retired spellings built here

package ospf

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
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

// The why sentences of the retired `show ospf*` spellings.
const (
	whyRetiredAddressFamily = "OSPFv3 address-family narrowing moved onto the | limit address-family <af> pipe"
	whyRetiredDetail        = "detail expansion moved onto | depth 2 and | recursive"
	whyRetiredTypeDetail    = "LSA-type views moved onto | limit type <type>, composed with | recursive for detail"
	whyRetiredScope         = "OSPFv3 flooding-scope views moved onto | limit scope <link|area|as>"
	whyRetiredV3SR          = "use the canonical show ospf ipv6 segment-routing command instead of the duplicate database view"
)

func retiredDetail(cmd string) rpc.RetiredSpellingDecl {
	return rpc.RetiredSpellingDecl{Pattern: "detail", Why: whyRetiredDetail, Replacement: cmd + " | recursive"}
}

// addressFamilyRetiredSpellings answers the retired `address-family` path
// spellings of cmd, whose `| limit address-family` key replaced them, and,
// when cmd expands with `| recursive`, its retired `detail` spellings.
func addressFamilyRetiredSpellings(cmd string, recursive bool) []rpc.RetiredSpellingDecl {
	// Four: the two address-family spellings, and the two detail ones a
	// recursive command adds.
	spellings := make([]rpc.RetiredSpellingDecl, 0, 4)
	spellings = append(spellings,
		rpc.RetiredSpellingDecl{Pattern: keywordAddressFamily, Why: whyRetiredAddressFamily, Replacement: cmd + " | limit address-family " + afNameIPv6Unicast},
		rpc.RetiredSpellingDecl{Pattern: keywordAddressFamily + " <af>", Why: whyRetiredAddressFamily, Replacement: cmd + " | limit address-family <af>"},
	)
	if !recursive {
		return spellings
	}
	return append(spellings,
		rpc.RetiredSpellingDecl{Pattern: keywordAddressFamily + " <af> detail", Why: whyRetiredAddressFamily, Replacement: cmd + " | limit address-family <af> | recursive"},
		retiredDetail(cmd),
	)
}

// databaseRetiredSpellings answers the retired spellings of
// `show ospf database`: its LSA-type and detail subcommands.
func databaseRetiredSpellings() []rpc.RetiredSpellingDecl {
	return []rpc.RetiredSpellingDecl{
		retiredDetail(cmdShowDatabase),
		{Pattern: "<type> detail", Why: whyRetiredTypeDetail, Replacement: cmdShowDatabase + " | limit type <type> | recursive"},
	}
}

// v3DatabaseRetiredSpellings answers the retired spellings of
// `show ospf ipv6 database`: its address-family path, its detail, LSA-type
// detail and scope subcommands, and its duplicate segment-routing view.
func v3DatabaseRetiredSpellings() []rpc.RetiredSpellingDecl {
	return append(addressFamilyRetiredSpellings(cmdShowIPv6Database, true),
		rpc.RetiredSpellingDecl{Pattern: "<type> detail", Why: whyRetiredTypeDetail, Replacement: cmdShowIPv6Database + " | limit type <type> | recursive"},
		rpc.RetiredSpellingDecl{Pattern: ospfLimitKeyScope, Why: whyRetiredScope, Replacement: cmdShowIPv6Database + " | limit scope " + scopeAreaName},
		rpc.RetiredSpellingDecl{Pattern: ospfLimitKeyScope + " <scope>", Why: whyRetiredScope, Replacement: cmdShowIPv6Database + " | limit scope <scope>"},
		rpc.RetiredSpellingDecl{Pattern: "segment-routing", Why: whyRetiredV3SR, Replacement: cmdShowIPv6SegmentRouting},
	)
}
