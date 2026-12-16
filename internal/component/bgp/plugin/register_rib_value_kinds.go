// Design: docs/architecture/api/commands.md — per-command declarations: the RIB value kinds of `| limit` keys
// Related: register_limit_value_kinds.go — the other BGP value kinds this package registers

package plugin

import (
	"net/netip"
	"strconv"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/aspathmatch"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/textbuf"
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
	// ValueKindIPPrefixFragment is the start of an IPv4 or IPv6 prefix as Ze
	// prints it (`10.0.`, `2001:db8:`, `10.0.0.0/2`): the one word typed after
	// `show bgp rib` it takes as the `| limit prefix` text, once neither an
	// address nor an exact prefix took it (checkIPPrefixFragment). It is
	// narrower than ValueKindRoutePrefixText, which `| limit prefix` typed in
	// full keeps: a word that cannot begin an IP prefix is refused here rather
	// than answered with no rows.
	ValueKindIPPrefixFragment = "ip-prefix-fragment"
)

// routePrefixTextBytesMax bounds a value of ValueKindRoutePrefixText, the
// bound the generic name kind keeps for one word.
const routePrefixTextBytesMax = 255

// ipPrefixFragmentBytesMax bounds a value of ValueKindIPPrefixFragment: the
// longest prefix netip prints, an IPv6 address with all eight groups and a
// three-digit mask (`ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff/128`), is 43.
const ipPrefixFragmentBytesMax = 43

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
		Name: ValueKindExactPrefix, Check: checkExactPrefix,
		Noun: "exact prefix", Plural: "exact prefixes", Example: "192.0.2.0/24",
		Form: "An exact prefix is an IPv4 or IPv6 prefix with its mask, no host bits set and no zone; " +
			"for the paths of the most specific prefix containing an address, use | limit longest-match <address>, and for every prefix containing it, | limit covering <address>.",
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
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindIPPrefixFragment, Check: checkIPPrefixFragment,
		Noun: "IP prefix fragment", Plural: "IP prefix fragments", Example: "10.0.",
		Form: "One word after the command is an IP address, an IP prefix, or the start of one as Ze prints it: " +
			"IPv4 octets from 0 to 255 joined by dots, such as 10.0., or IPv6 groups of one to four hex digits " +
			"with at least one colon, such as 2001:db8:, with no leading zero in an octet or a group, " +
			"and a mask only after a whole address.",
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
		command.RedirectEntry{Key: ribKeyFamily, Kind: ValueKindAddressFamily, Why: whyWordIsFamily},
		command.RedirectEntry{Key: ribKeyCommunity, Kind: ValueKindCommunity, Why: whyWordIsCommunity},
		command.RedirectEntry{Kind: ValueKindMistypedIPForm},
		command.RedirectEntry{Key: ribKeyPeer, Kind: ValueKindPeerSelection, Why: whyWordIsPeer},
	)
}

// checkIPPrefixFragment accepts the start of a prefix as netip prints a route's
// prefix, which is the text `| limit prefix` matches the start of
// (newPrefixFilter), and answers it in lower case:
//
//   - with no colon, IPv4: one to four octets joined by dots, the last of
//     which may be empty after a dot (`10.`, `10.0.`); an octet is one to three
//     digits from 0 to 255 with no leading zero (`0` alone is one);
//   - with a colon, IPv6: groups of one to four hex digits joined by colons,
//     with no leading zero in a group, at most one `::`, which may start the
//     text, and a single colon that may end it; at most eight groups, and at
//     most six beside a `::`, which netip writes for the first longest run
//     of at least two zero groups; a dotted IPv4 tail is not taken;
//   - a mask only after a whole address written in that grammar, its text the
//     start of some length up to the address's bit length at which the address
//     has no host bits (`10.0.0.0/2` begins `10.0.0.0/20`).
//
// A word with no colon is judged as IPv4 only: `fe80` or `2001` would begin an
// IPv6 prefix, and is also a peer name or an AS number, so it is refused
// rather than read as prefix text that answers no rows; typed with its colon
// (`fe80:`) it is taken.
func checkIPPrefixFragment(value string) (string, command.ValueVerdict, string) {
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if len(value) > ipPrefixFragmentBytesMax {
		return "", command.ValueMalformed, ""
	}
	text := strings.ToLower(value)
	address, mask, masked := strings.Cut(text, "/")
	if !addressFragment(address) {
		return "", command.ValueMalformed, ""
	}
	if masked {
		if !maskFragment(address, mask) {
			return "", command.ValueMalformed, ""
		}
	}
	return text, command.ValueAccepted, ""
}

// addressFragment reports whether address begins an address as netip prints
// one: IPv6 when it holds a colon, IPv4 when it does not.
func addressFragment(address string) bool {
	if strings.Contains(address, ":") {
		return ipv6Fragment(address)
	}
	return ipv4Fragment(address)
}

// ipv4Fragment reports whether address begins a dotted IPv4 address as netip
// prints one: at most four octets, the last of which may be empty after a dot.
func ipv4Fragment(address string) bool {
	octets := strings.Split(address, ".")
	if len(octets) > 4 {
		return false
	}
	for i, octet := range octets {
		if octet == "" {
			if i > 0 && i == len(octets)-1 {
				continue
			}
			return false
		}
		if !octetText(octet) {
			return false
		}
	}
	return true
}

// octetText reports whether text is an IPv4 octet as netip prints one: one to
// three digits, from 0 to 255, with no leading zero.
func octetText(text string) bool {
	if len(text) > 3 {
		return false
	}
	if len(text) > 1 && text[0] == '0' {
		return false
	}
	number := 0
	for i := range len(text) {
		if text[i] < '0' {
			return false
		}
		if text[i] > '9' {
			return false
		}
		number = number*10 + int(text[i]-'0')
	}
	return number <= 255
}

// ipv6Fragment reports whether address, which holds a colon, begins an IPv6
// address as netip prints one (checkIPPrefixFragment states the grammar).
func ipv6Fragment(address string) bool {
	if address == ":" {
		return true
	}
	trailing := strings.HasSuffix(address, ":") && !strings.HasSuffix(address, "::")
	if trailing {
		address = strings.TrimSuffix(address, ":")
	}
	left, right, compressed := strings.Cut(address, "::")
	before, ok := readIPv6Groups(left)
	if !ok {
		return false
	}
	if !compressed {
		return before.canFinish(trailing)
	}
	// A zero next to :: would be part of the compressed run.
	if before.endsZero {
		return false
	}
	if strings.HasPrefix(right, "0") {
		return false
	}
	after, ok := readIPv6Groups(right)
	if !ok {
		return false
	}
	// Give :: every place still available. A following run may tie it,
	// but an earlier run would win a tie.
	available := 8 - before.count - after.count
	if trailing {
		available--
	}
	return available >= max(2, before.longest+1, after.longest)
}

// ipv6Groups describes the explicit groups on one side of ::. Its zero
// value describes an empty side.
type ipv6Groups struct {
	count    int
	longest  int // longest run of zero groups
	endsZero bool
}

func readIPv6Groups(text string) (ipv6Groups, bool) {
	var groups ipv6Groups
	if text == "" {
		return groups, true
	}
	run := 0
	for group := range strings.SplitSeq(text, ":") {
		if !hexGroupText(group) {
			return ipv6Groups{}, false
		}
		groups.count++
		if group != "0" {
			run = 0
			continue
		}
		run++
		groups.longest = max(groups.longest, run)
	}
	groups.endsZero = run > 0
	return groups, true
}

// canFinish reports whether groups can begin a printed address before any
// :: has been typed. A visible run of two or more zeros needs a longer run
// later, separated by a nonzero group (1:0:0: can grow into 1:0:0:1::).
func (groups ipv6Groups) canFinish(trailing bool) bool {
	remaining := 8 - groups.count
	if groups.longest < 2 {
		if trailing {
			return remaining > 0
		}
		return remaining >= 0
	}
	if groups.endsZero {
		remaining--
	}
	return remaining > groups.longest
}

// hexGroupText reports whether text is an IPv6 group as netip prints one: one
// to four lower-case hex digits with no leading zero.
func hexGroupText(text string) bool {
	if text == "" {
		return false
	}
	if len(text) > 4 {
		return false
	}
	if len(text) > 1 && text[0] == '0' {
		return false
	}
	for i := range len(text) {
		digit := text[i] >= '0' && text[i] <= '9'
		letter := text[i] >= 'a' && text[i] <= 'f'
		if !digit && !letter {
			return false
		}
	}
	return true
}

// maskFragment reports whether mask, typed after address (which
// addressFragment accepted), begins a mask netip would print for it: address
// is a whole address with no zone, and some length up to its bit length whose
// decimal text begins with mask leaves it no host bits. The lengths are at most
// 129, so the walk is bounded.
func maskFragment(address, mask string) bool {
	addr, err := netip.ParseAddr(address)
	if err != nil {
		return false
	}
	if addr.Zone() != "" {
		return false
	}
	// A slash ends the address. The hex groups in ::ffff:1:2 can grow
	// into ::ffff:1:2:3, but netip prints the mapped address with dots.
	if addr.Is4In6() {
		return false
	}
	for bits := 0; bits <= addr.BitLen(); bits++ {
		if !strings.HasPrefix(strconv.Itoa(bits), mask) {
			continue
		}
		if netip.PrefixFrom(addr, bits).Masked().Addr() == addr {
			return true
		}
	}
	return false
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

// checkRoutePrefixText accepts what the RIB's `| limit prefix` matched
// against (newPrefixFilter, strings.HasPrefix over the row's prefix text):
// any one word, as typed, bounded by routePrefixTextBytesMax. A word that
// begins no route's prefix is accepted and answers no rows, because the key
// is a text filter and the operator chose the text.
func checkRoutePrefixText(value string) (string, command.ValueVerdict, string) {
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if len(value) > routePrefixTextBytesMax {
		return "", command.ValueMalformed, ""
	}
	for _, r := range value {
		if unicode.IsSpace(r) {
			return "", command.ValueMalformed, ""
		}
		if unicode.IsControl(r) {
			return "", command.ValueMalformed, ""
		}
	}
	return value, command.ValueAccepted, ""
}

// checkExactPrefix accepts what the RIB's `exact` key accepted: a prefix
// netip.ParsePrefix reads (which refuses a zone) whose host bits are clear.
// A prefix with host bits is refused rather than masked, because masking it
// would answer a prefix the operator did not write. The answer is the prefix
// as netip prints it. Two refusals give a reason of their own: an address
// typed with no length, and a prefix with host bits set, whose reason names
// the network that holds it, parsed from the value and never the value itself.
func checkExactPrefix(value string) (string, command.ValueVerdict, string) {
	pfx, err := netip.ParsePrefix(value)
	if err != nil {
		if _, addrErr := netip.ParseAddr(value); addrErr == nil {
			return "", command.ValueMalformed, reasonExactPrefixNoLength
		}
		return "", command.ValueMalformed, ""
	}
	if pfx != pfx.Masked() {
		var reason textbuf.Buffer
		reason.Str("The prefix has host bits set, so no route has it: the network that holds it is ").
			Str(pfx.Masked().String()).Str("; ").Str(whyAddressLookups)
		return "", command.ValueMalformed, reason.String()
	}
	return pfx.String(), command.ValueAccepted, ""
}

// The sentences checkExactPrefix gives a refusal's why.
const (
	// whyAddressLookups names the keys that look up an address, for a value
	// that is an address or holds one.
	whyAddressLookups = "for the paths of the most specific prefix containing an address, use | limit longest-match <address>, " +
		"and for every prefix containing it, | limit covering <address>"
	// reasonExactPrefixNoLength is the reason for an address typed with no length.
	reasonExactPrefixNoLength = "The value is an address with no prefix length, and an exact prefix carries its length after a slash, " +
		"such as 192.0.2.0/24; " + whyAddressLookups
)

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
