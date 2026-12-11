// Design: docs/architecture/api/commands.md — per-command declarations: the RIB value kinds of `| limit` keys
// Related: register_limit_value_kinds.go — the other BGP value kinds this package registers

package plugin

import (
	"net/netip"
	"unicode"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/aspathmatch"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// The names of the value kinds of `show bgp rib`'s `| limit` keys that no
// generic kind covers. bgp/plugins/cmd/rib names them on its `limit`
// PipeFilter. Each accepts exactly what the RIB accepted for its key before
// the dispatcher judged the value, and reads the same grammar the RIB
// converts with (the prefix text is matched as typed): the AS-path grammars
// live in internal/core/bgp/aspathmatch and the community text in
// internal/core/bgp/attribute, core leaves both
// this package and the RIB plugin import, because this package may not import
// a plugin's implementation.
const (
	// ValueKindExactPrefix is an IP prefix with its mask, no host bits set
	// and no zone (`| limit exact`).
	ValueKindExactPrefix = "exact-prefix"
	// ValueKindRIBPathPattern is the RIB's AS-path pattern
	// (`| limit path`, aspathmatch.ParsePattern).
	ValueKindRIBPathPattern = "rib-path-pattern"
	// ValueKindASPathRegexp is the RIB's AS-path regular expression dialect,
	// at most aspathmatch.RegexpBytesMax bytes (`| limit regexp`).
	ValueKindASPathRegexp = "as-path-regexp"
	// ValueKindCommunity is a standard community as attribute.ParseCommunity
	// reads it (`| limit community`).
	ValueKindCommunity = "community"
	// ValueKindRoutePrefixText is the leading text of a route's prefix
	// (`show bgp rib | limit prefix`): the RIB keeps the routes whose prefix,
	// as the row prints it, begins with that text, so `10.0.` matches
	// 10.0.0.0/8 and 10.0.4.0/24 alike. It is not ValueKindIPPrefix, which
	// would refuse the partial text the RIB has always matched.
	ValueKindRoutePrefixText = "route-prefix-text"
)

// routePrefixTextBytesMax bounds a value of ValueKindRoutePrefixText, the
// bound the generic name kind keeps for one word.
const routePrefixTextBytesMax = 255

func init() {
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindExactPrefix, Check: checkExactPrefix,
		Noun: "exact prefix", Plural: "exact prefixes", Example: "192.0.2.0/24",
		Form: "An exact prefix is an IPv4 or IPv6 prefix with its mask, no host bits set and no zone; " +
			"for the routes that contain an address, use | limit covering <address>.",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindRIBPathPattern, Check: checkRIBPathPattern,
		Noun: "AS-path pattern", Plural: "AS-path patterns", Example: "64501,64502",
		Form: "An AS-path pattern is AS numbers separated by commas, opened with ^ to tie them to the start " +
			"of the path and closed with $ directly after the last AS number to tie them to its end.",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindASPathRegexp, Check: checkASPathRegexp,
		Noun: "AS-path regular expression", Plural: "AS-path regular expressions", Example: "_64501_",
		Form: "An AS-path regular expression is RE2 syntax of at most 512 bytes, matched against the AS path " +
			"written as plain AS numbers separated by spaces, where an underscore outside a character class " +
			"matches the start, the end or one space.",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindCommunity, Check: checkCommunity,
		Noun: "community", Plural: "communities", Example: "65000:100",
		Form: "A community is ASN:value with each half from 0 to 65535, a 32-bit integer, " +
			"a hex value such as 0x0000ff01, or a well-known name such as no-export.",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindRoutePrefixText, Check: checkRoutePrefixText,
		Noun: "prefix text", Plural: "prefix texts", Example: "10.0.0.0/8",
		Form: "A prefix text is one word of at most 255 bytes, with no space or control character; " +
			"it matches the routes whose prefix begins with that text, so 10.0. matches 10.0.0.0/8 and 10.0.4.0/24.",
	})
}

// checkRoutePrefixText accepts what the RIB's `| limit prefix` matched
// against (newPrefixFilter, strings.HasPrefix over the row's prefix text):
// any one word, as typed, bounded by routePrefixTextBytesMax. A word that
// begins no route's prefix is accepted and answers no rows, because the key
// is a text filter and the operator chose the text.
func checkRoutePrefixText(value string) (string, command.ValueVerdict) {
	if value == "" {
		return "", command.ValueMalformed
	}
	if len(value) > routePrefixTextBytesMax {
		return "", command.ValueMalformed
	}
	for _, r := range value {
		if unicode.IsSpace(r) {
			return "", command.ValueMalformed
		}
		if unicode.IsControl(r) {
			return "", command.ValueMalformed
		}
	}
	return value, command.ValueAccepted
}

// checkExactPrefix accepts what the RIB's `exact` key accepted: a prefix
// netip.ParsePrefix reads (which refuses a zone) whose host bits are clear.
// A prefix with host bits is refused rather than masked, because masking it
// would answer a prefix the operator did not write. The answer is the prefix
// as netip prints it.
func checkExactPrefix(value string) (string, command.ValueVerdict) {
	pfx, err := netip.ParsePrefix(value)
	if err != nil {
		return "", command.ValueMalformed
	}
	if pfx != pfx.Masked() {
		return "", command.ValueMalformed
	}
	return pfx.String(), command.ValueAccepted
}

// checkRIBPathPattern accepts what aspathmatch.ParsePattern accepts, as
// typed: the RIB parses the same text with the same reader.
func checkRIBPathPattern(value string) (string, command.ValueVerdict) {
	if _, problem := aspathmatch.ParsePattern(value); problem != "" {
		return "", command.ValueMalformed
	}
	return value, command.ValueAccepted
}

// checkASPathRegexp accepts what aspathmatch.CompileRegexp compiles, as typed.
// CompileRegexp refuses a value past RegexpBytesMax before compiling it, so
// the check is bounded.
func checkASPathRegexp(value string) (string, command.ValueVerdict) {
	if _, err := aspathmatch.CompileRegexp(value); err != nil {
		return "", command.ValueMalformed
	}
	return value, command.ValueAccepted
}

// checkCommunity accepts what attribute.ParseCommunity reads, as typed.
func checkCommunity(value string) (string, command.ValueVerdict) {
	if _, err := attribute.ParseCommunity(value); err != nil {
		return "", command.ValueMalformed
	}
	return value, command.ValueAccepted
}
