// Design: docs/architecture/api/commands.md -- per-command declarations: value kinds of `| limit` keys
// Related: register_value_kind.go -- network-prefix, the kind of `show rib | limit longer`
// Related: show_rib_pipes.go -- show rib's `| limit` keys and default selector, which name these kinds

package sysrib

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The value kinds of show rib's shared `| limit` keys that no generic kind
// covers. The system RIB registers them because it is in every build, while
// the BGP subsystem is gone with ze_bgp: a build without BGP still judges
// `show rib 10.0.` and `show rib | limit protocol static`. Each kind is
// registered once, here. BGP's commands name the same kinds by name (a kind
// is named, never imported) and register none of them, so each check is the
// one the dispatcher runs for every command whose key names the kind.
const (
	// valueKindAddressFamily is a registered address-family name
	// (`ipv4/unicast`), never a short form.
	valueKindAddressFamily = "address-family"
	// valueKindRouteProtocol is a protocol the redistribution protocol
	// registry holds.
	valueKindRouteProtocol = "route-protocol"
	// valueKindExactPrefix is an IP prefix with its mask, no host bits set
	// and no zone (`| limit exact`).
	valueKindExactPrefix = "exact-prefix"
	// valueKindRoutePrefixText is the leading text of a route's prefix
	// (`| limit prefix`): the routes whose prefix, as the row prints it,
	// begins with that text, so `10.0.` matches 10.0.0.0/8 and 10.0.4.0/24
	// alike. It is not an IP prefix kind, which would refuse the partial text.
	valueKindRoutePrefixText = "route-prefix-text"
	// valueKindIPPrefixFragment is the start of an IPv4 or IPv6 prefix as Ze
	// prints it (`10.0.`, `2001:db8:`, `10.0.0.0/2`): the one word typed
	// after a route command (`show rib`) its default selector
	// takes as the `| limit prefix` text, once neither an address nor an
	// exact prefix took it (checkIPPrefixFragment). It is narrower than
	// valueKindRoutePrefixText, which `| limit prefix` typed in full keeps: a
	// word that cannot begin an IP prefix is refused here rather than
	// answered with no rows. It carries no Belongs: a command's leftover-word
	// redirect, registered by its owner, says which key a refused word meant.
	valueKindIPPrefixFragment = "ip-prefix-fragment"
	// valueKindRoutingTable is the name of a route table (`| limit table`):
	// `default` for the kernel main table, or the name of a configured routing
	// table or network instance.
	valueKindRoutingTable = "routing-table"
	// valueKindRoutingTableID is the number of a routing table that exists: the
	// main table, a table the daemon's Loc-RIB holds, or a table the
	// configuration names (`| limit table-id`).
	valueKindRoutingTableID = "routing-table-id"
)

// familyNameLenMax bounds an address-family value before it is lowered or
// looked up: every registered name is shorter, and the bound keeps a lowered
// copy of an operator's arbitrarily long word from being made.
const familyNameLenMax = 32

// routePrefixTextBytesMax bounds a value of valueKindRoutePrefixText, the
// bound the generic name kind keeps for one word.
const routePrefixTextBytesMax = 255

// ipPrefixFragmentBytesMax bounds a value of valueKindIPPrefixFragment: the
// longest prefix netip prints, an IPv6 address with all eight groups and a
// three-digit mask (`ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff/128`), is 43.
const ipPrefixFragmentBytesMax = 43

// routingTableNameBytesMax bounds a value of valueKindRoutingTable before the
// registry is asked about it: the 64-byte budget of every other declared name.
const routingTableNameBytesMax = 64

func init() {
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindAddressFamily, Check: checkAddressFamily,
		Noun: "address family", Plural: "address families", Example: family.IPv4Unicast.String(),
		Enumerate: family.RegisteredFamilyNames, Nearest: nearestAddressFamily,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindRouteProtocol, Check: checkRouteProtocol,
		Noun: "RIB protocol", Plural: "RIB protocols", Example: "bgp",
		Enumerate: redistevents.ProtocolNames,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindExactPrefix, Check: checkExactPrefix,
		Noun: "exact prefix", Plural: "exact prefixes", Example: "192.0.2.0/24",
		Form: "An exact prefix is an IPv4 or IPv6 prefix with its mask, no host bits set and no zone; " +
			"for the paths of the most specific prefix containing an address, use | limit longest-match <address>, and for every prefix containing it, | limit covering <address>.",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindRoutePrefixText, Check: checkRoutePrefixText,
		Noun: "prefix text", Plural: "prefix texts", Example: "10.0.0.0/8",
		Form: "A prefix text is one word of at most 255 bytes, with no space or control character; " +
			"it matches the routes whose prefix begins with that text, so 10.0. matches 10.0.0.0/8 and 10.0.4.0/24.",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindIPPrefixFragment, Check: checkIPPrefixFragment,
		Noun: "IP prefix fragment", Plural: "IP prefix fragments", Example: "10.0.",
		Form: "One word after the command is an IP address, an IP prefix, or the start of one as Ze prints it: " +
			"IPv4 octets from 0 to 255 joined by dots, such as 10.0., or IPv6 groups of one to four hex digits " +
			"with at least one colon, such as 2001:db8:, with no leading zero in an octet or a group, " +
			"and a mask only after a whole address.",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindRoutingTable, Check: checkRoutingTable,
		Noun: "routing table", Plural: "routing tables", Example: routingtable.MainTableName,
		Form: "A routing table is default, the kernel main table, or the name of a routing table " +
			"or a network instance the configuration declares, one word of at most 64 bytes.",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindRoutingTableID, Check: checkRoutingTableID,
		Noun: "routing table number", Plural: "routing table numbers",
		Example:   textbuf.StringUint32(networkinstance.DefaultTableID),
		Form:      "A routing table number is a decimal number from 0 to 4294967295; 254 is the main table.",
		Enumerate: routingTableIDTexts,
	})
}

// routingTableIDs answers the number of every routing table that exists, in
// order: the main table, each table of the daemon's Loc-RIB, and each table the
// configuration names. The dispatcher judges a value in the daemon, so both
// placements of the system RIB get the daemon's answer.
func routingTableIDs() []uint32 {
	ids := append(routingtable.GetRegistry().IDs(), networkinstance.DefaultTableID)
	if tables := locrib.DefaultTables(); tables != nil {
		for _, store := range tables.Tables() {
			ids = append(ids, store.TableID())
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func routingTableIDTexts() []string {
	ids := routingTableIDs()
	texts := make([]string, len(ids))
	for i, id := range ids {
		texts[i] = textbuf.StringUint32(id)
	}
	return texts
}

// checkRoutingTableID accepts the number of a routing table that exists. It
// reads the list the kind enumerates, so what completion offers is what the
// check accepts. A number no table has is unknown, never answered with no rows.
func checkRoutingTableID(value string) (string, command.ValueVerdict, string) {
	id, err := strconv.ParseUint(value, 10, 32)
	// refuse-by-default: guards command.RegisterValueKind -- a value that is no 32-bit decimal number is malformed.
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	if !slices.Contains(routingTableIDs(), uint32(id)) {
		return "", command.ValueUnknown, ""
	}
	return textbuf.StringUint(id), command.ValueAccepted, ""
}

// checkAddressFamily accepts a registered address-family name, without regard
// to case, and answers it lowered. A value past familyNameLenMax or holding a
// byte outside the family notation (lowercase letters, digits, `/`, `_`, `-`
// once lowered) is malformed and never echoed; a well-formed name the registry
// does not hold, a short form such as `ipv4` included, is unknown.
func checkAddressFamily(value string) (string, command.ValueVerdict, string) {
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if len(value) > familyNameLenMax {
		return "", command.ValueMalformed, ""
	}
	lowered := strings.ToLower(value)
	for i := range len(lowered) {
		if !familyNameByte(lowered[i]) {
			return "", command.ValueMalformed, ""
		}
	}
	if _, registered := family.LookupFamily(lowered); !registered {
		return "", command.ValueUnknown, ""
	}
	return lowered, command.ValueAccepted, ""
}

// nearestAddressFamily answers the registered family a refused family word
// most likely meant, so the refusal's fix names it: a bare AFI name (`ipv6`)
// means that AFI's unicast family, and an AFI name joined to a SAFI name by
// `-` or `_` (`ipv6-unicast`, `ipv4_mpls_vpn`) means the family that joins
// them with `/`, a `_` inside the SAFI name read as `-`. The AFI and SAFI
// names are the family registry's (family.LookupAFI, family.LookupFamily),
// never a list kept here, and a candidate the registry does not hold answers
// "". The word stays refused: this names the fix and never accepts the word.
// Bounded by familyNameLenMax; safe for concurrent use, as the registry
// lookups are.
func nearestAddressFamily(value string) string {
	if len(value) > familyNameLenMax {
		return ""
	}
	word := strings.ToLower(value)
	if _, isAFI := family.LookupAFI(word); isAFI {
		if name, registered := registeredFamily(word, family.SAFIUnicast.String()); registered {
			return name
		}
		return ""
	}
	// An AFI name may hold a `-` itself (`bgp-ls`), so every separator is
	// tried as the end of the AFI name, which the registry then confirms.
	for i := range len(word) {
		if !familyWordSeparator(word[i]) {
			continue
		}
		afi := word[:i]
		if _, isAFI := family.LookupAFI(afi); !isAFI {
			continue
		}
		if name, registered := registeredFamily(afi, strings.ReplaceAll(word[i+1:], "_", "-")); registered {
			return name
		}
	}
	return ""
}

// familyWordSeparator reports whether b is a byte an operator may type between
// an AFI name and a SAFI name in place of `/`.
func familyWordSeparator(b byte) bool {
	switch b {
	case '-', '_':
		return true
	}
	return false
}

// registeredFamily answers the name `<afi>/<safi>` and whether the family
// registry holds it.
func registeredFamily(afi, safi string) (string, bool) {
	var name textbuf.Buffer
	candidate := name.Str(afi).Byte('/').Str(safi).String()
	_, registered := family.LookupFamily(candidate)
	return candidate, registered
}

// familyNameByte reports whether b may appear in a lowered family name.
func familyNameByte(b byte) bool {
	if b >= 'a' && b <= 'z' {
		return true
	}
	if b >= '0' && b <= '9' {
		return true
	}
	switch b {
	case '/', '_', '-':
		return true
	}
	return false
}

// checkRouteProtocol accepts a protocol name the redistribution protocol
// registry holds, the lookup the RIB makes (redistevents.ProtocolIDOf), and
// answers it as registered.
func checkRouteProtocol(value string) (string, command.ValueVerdict, string) {
	if _, registered := redistevents.ProtocolIDOf(value); !registered {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// checkRoutingTable accepts a name that names a route table
// (ribrows.TableNumber): `default`, the kernel main table, in every process,
// and the name of a configured routing table or network instance in the daemon,
// where the dispatcher judges the value. The value is bounded and must be one
// word before a registry is asked; a well-formed name nothing has, a table ID
// typed as a number included, is unknown, never answered with no rows. The kind
// enumerates nothing, so a refusal shows no name of an instance to a user who
// has no right to list the instances.
func checkRoutingTable(value string) (string, command.ValueVerdict, string) {
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if len(value) > routingTableNameBytesMax {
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
	if _, known := ribrows.TableNumber(value); !known {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// checkRoutePrefixText accepts what a route command's `| limit prefix`
// matches against (the prefix text a row prints, matched by its start): any
// one word, as typed, bounded by routePrefixTextBytesMax. A word that begins
// no route's prefix is accepted and answers no rows, because the key is a
// text filter and the operator chose the text.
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

// checkExactPrefix accepts a prefix netip.ParsePrefix reads (which refuses a
// zone) whose host bits are clear. A prefix with host bits is refused rather
// than masked, because masking it would answer a prefix the operator did not
// write. The answer is the prefix as netip prints it. Two refusals give a
// reason of their own: an address typed with no length, and a prefix with
// host bits set, whose reason names the network that holds it, parsed from the
// value and never the value itself.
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

// checkIPPrefixFragment accepts the start of a prefix as netip prints a route's
// prefix, which is the text `| limit prefix` matches the start of, and answers
// it in lower case:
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
// IPv6 prefix, and is also a peer name, an AS number or a protocol name, so it
// is refused rather than read as prefix text that answers no rows; typed with
// its colon (`fe80:`) it is taken.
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
