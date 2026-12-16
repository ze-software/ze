// Design: docs/architecture/api/commands.md — per-command declarations: the RIB value kinds of `| limit` keys
// Related: register_limit_value_kinds.go — the other BGP value kinds this package registers

package plugin

import (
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
// a plugin's implementation. The kinds of show bgp rib's `exact`, `prefix`,
// `family` and `protocol` keys, and the kind its default selector judges a
// prefix-text word by, are shared with show rib and registered by the system
// RIB (internal/component/sysrib), which is in every build.
const (
	// ValueKindRIBPathPattern is the RIB's AS-path pattern
	// (`| limit path`, aspathmatch.ParsePattern).
	ValueKindRIBPathPattern = "rib-path-pattern"
	// ValueKindASPathRegexp is the RIB's AS-path regular expression dialect,
	// at most aspathmatch.RegexpBytesMax bytes (`| limit regexp`).
	ValueKindASPathRegexp = "as-path-regexp"
	// ValueKindCommunity is a standard community as attribute.ParseCommunity
	// reads it (`| limit community`).
	ValueKindCommunity = "community"
)

// valueKindAddressFamily names the kind of show bgp rib's `| limit family`
// key, the redirect's family entry: the system RIB registers it, and a kind
// is named, never imported, so this package registers no copy.
const valueKindAddressFamily = "address-family"

// ValueKindMistypedIPForm is a word written only with the characters of an IP
// form that no IP form of show bgp rib's default selector took (`256.`,
// `10.0.0.1/8`): the entry of BGP's leftover-word redirect that names no key,
// so the refusal's fix shows the IP forms rather than a key that would read
// the word as a peer name (mistypedIPForm).
const ValueKindMistypedIPForm = "mistyped-ip-form"

// ribCommandShow is the command bgp/plugins/cmd/rib registers, whose default
// selector of IP forms the leftover-word redirect below sits beside.
const ribCommandShow = "show bgp rib"

// The `| limit` keys of show bgp rib a word no IP form took is the value of,
// in the redirect's entries. They are show bgp rib's key names, which
// bgp/plugins/cmd/rib declares; the dispatcher uses one only when that
// command's `| limit` declares it and its type accepts the word, and the
// registry walk test refuses an entry whose key the command does not declare.
const (
	ribKeyASN       = "asn"
	ribKeyFamily    = "family"
	ribKeyCommunity = "community"
	ribKeyPeer      = "peer"
)

// The sentences the entries of the leftover-word redirect give a refusal's why.
const (
	whyWordIsASN       = "A number that cannot begin an IP prefix is read as an AS number, and | limit asn selects the routes learned from the peers in that AS"
	whyWordIsFamily    = "An address family selects routes with | limit family"
	whyWordIsCommunity = "A community selects routes with | limit community"
	whyWordIsPeer      = "A word that is not an IP address, an IP prefix or the start of one is read as a peer, and | limit peer selects the routes of the peers it names"
)

func init() {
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
		Name: ValueKindMistypedIPForm, Check: checkMistypedIPForm,
		Noun: "mistyped IP form", Plural: "mistyped IP forms", Example: "256.",
		Form: "A mistyped IP form is written only with digits, hex letters, dots, colons and a slash, " +
			"holds at least one dot, colon or slash, and is no IP address, IP prefix or start of one.",
	})
	// The order in which a word no IP form took is read as the value of
	// another key of show bgp rib: an AS number, a registered address family,
	// a community, a mistyped IP form (no key: the fix shows the IP forms),
	// then any word a peer selection reads. Each entry names its kind, looked
	// up by name when the word is judged, so whichever package registers the
	// kind answers for it and no check is called from here.
	command.RegisterLeftoverRedirect([]string{ribCommandShow},
		command.RedirectEntry{Key: ribKeyASN, Kind: ValueKindASNumber, Why: whyWordIsASN},
		command.RedirectEntry{Key: ribKeyFamily, Kind: valueKindAddressFamily, Why: whyWordIsFamily},
		command.RedirectEntry{Key: ribKeyCommunity, Kind: ValueKindCommunity, Why: whyWordIsCommunity},
		command.RedirectEntry{Kind: ValueKindMistypedIPForm},
		command.RedirectEntry{Key: ribKeyPeer, Kind: ValueKindPeerSelection, Why: whyWordIsPeer},
	)
}

// checkMistypedIPForm accepts a mistyped IP form (mistypedIPForm), as typed. A
// mistyped IP form (`256.`, `10.0.0.1/8`) is a peer name to a peer selection,
// but the operator meant an IP: the redirect entry it is the kind of names no
// key, so naming `| limit peer` never fixes the wrong thing. It is bounded by
// the word's length, and the dispatcher bounds that.
func checkMistypedIPForm(value string) (string, command.ValueVerdict, string) {
	if !mistypedIPForm(value) {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}

// mistypedIPForm reports whether value is written only with the characters of
// an IP form (digits, hex letters, dots, colons and a slash) and holds a dot, a
// colon or a slash, so it was typed as an IP form rather than as a name.
func mistypedIPForm(value string) bool {
	punctuated := false
	for i := range len(value) {
		switch c := value[i]; {
		case c == '.', c == ':', c == '/':
			punctuated = true
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return punctuated
}

// checkRIBPathPattern accepts what aspathmatch.ParsePattern accepts, as
// typed: the RIB parses the same text with the same reader. The problem
// ParsePattern answers names no part of the pattern, so it is the reason.
func checkRIBPathPattern(value string) (string, command.ValueVerdict, string) {
	if _, problem := aspathmatch.ParsePattern(value); problem != "" {
		return "", command.ValueMalformed, problem
	}
	return value, command.ValueAccepted, ""
}

// checkASPathRegexp accepts what aspathmatch.CompileRegexp compiles, as typed.
// CompileRegexp refuses a value past RegexpBytesMax before compiling it, so
// the check is bounded.
func checkASPathRegexp(value string) (string, command.ValueVerdict, string) {
	if _, err := aspathmatch.CompileRegexp(value); err != nil {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}

// checkCommunity accepts what attribute.ParseCommunity reads, as typed.
func checkCommunity(value string) (string, command.ValueVerdict, string) {
	if _, err := attribute.ParseCommunity(value); err != nil {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}
