// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: source.go -- shared Lookup and member-list delivery validation

package policygroup

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Policy group list names under the top-level policy container.
const (
	KindAddress     = "address-group"
	KindAddressPair = "address-pair-group"
	KindPort        = "port-group"
	KindInterface   = "interface-group"
	KindMark        = "mark-group"
	KindMAC         = "mac-group"
)

// Member leaf-list names for each policy group kind.
const (
	LeafAddress     = "cidr"
	LeafAddressPair = "pair"
	LeafPort        = "port"
	LeafInterface   = "interface"
	LeafMark        = "mark"
	LeafMAC         = "mac"
)

// Registered ze:reference source names for each policy group kind.
const (
	SourceAddress     = "policy-address-group"
	SourceAddressPair = "policy-address-pair-group"
	SourcePort        = "policy-port-group"
	SourceInterface   = "policy-interface-group"
	SourceMark        = "policy-mark-group"
	SourceMAC         = "policy-mac-group"
)

// Fallback placeholders when an unknown policy group kind reaches an error helper.
const (
	fallbackLeafValue   = "value"
	fallbackSampleValue = "<value>"
)

// Bounds shared by literal match leaves and typed policy groups.
const (
	MaxPortMatchEntries = 128
	MaxInterfaceNameLen = 15
)

const (
	policyRootPrefix  = "policy "
	deleteCmdPrefix   = "delete "
	thenSetCmd        = ", then set "
	orDeleteCmd       = ", or delete "
	macLiteralExample = "aa:bb:cc:dd:ee:ff"
	macLiteralLen     = 17
)

// PortRange is a single TCP/UDP port (Lo == Hi) or an inclusive range (Lo < Hi).
// Valid endpoints are 1 to 65535.
type PortRange struct {
	Lo uint16
	Hi uint16
}

// PortResolution is the resolved value of a scalar port match leaf.
// Group is empty for a literal port specification; otherwise Group names the
// port-group (without @) and Ranges holds its coalesced sorted port ranges.
type PortResolution struct {
	Group  string
	Ranges []PortRange
}

// IsGroup reports whether the port match resolved from a policy port-group.
func (r PortResolution) IsGroup() bool {
	return r.Group != ""
}

// InterfaceResolution is the resolved value of a scalar interface match leaf.
// Group is empty for a literal match (Name and Wildcard); otherwise Group names
// the interface-group (without @) and Names holds its deduplicated exact names
// in written order.
type InterfaceResolution struct {
	Group    string
	Name     string
	Wildcard bool
	Names    []string
}

// IsGroup reports whether the interface match resolved from a policy interface-group.
func (r InterfaceResolution) IsGroup() bool {
	return r.Group != ""
}

type kindMeta struct {
	kind    string
	leaf    string
	source  string
	label   string
	plural  string
	article string
	sample  string
}

var allKindMeta = [...]kindMeta{
	{
		kind:    KindAddress,
		leaf:    LeafAddress,
		source:  SourceAddress,
		label:   "address group",
		plural:  "Address groups",
		article: "an",
		sample:  "<prefix>",
	},
	{
		kind:    KindAddressPair,
		leaf:    LeafAddressPair,
		source:  SourceAddressPair,
		label:   "address pair group",
		plural:  "Address pair groups",
		article: "an",
		sample:  "<pair-name>",
	},
	{
		kind:    KindPort,
		leaf:    LeafPort,
		source:  SourcePort,
		label:   "port group",
		plural:  "Port groups",
		article: "a",
		sample:  "<port>",
	},
	{
		kind:    KindInterface,
		leaf:    LeafInterface,
		source:  SourceInterface,
		label:   "interface group",
		plural:  "Interface groups",
		article: "an",
		sample:  "<interface>",
	},
	{
		kind:    KindMark,
		leaf:    LeafMark,
		source:  SourceMark,
		label:   "mark group",
		plural:  "Mark groups",
		article: "a",
		sample:  "<mark>",
	},
	{
		kind:    KindMAC,
		leaf:    LeafMAC,
		source:  SourceMAC,
		label:   "mac group",
		plural:  "MAC groups",
		article: "a",
		sample:  "<mac>",
	},
}

func metaForKind(kind string) (kindMeta, bool) {
	for i := range allKindMeta {
		if allKindMeta[i].kind == kind {
			return allKindMeta[i], true
		}
	}
	return kindMeta{}, false
}

// OtherKinds returns the other policy group kinds in which name is defined,
// in canonical order.
func OtherKinds(lookup Lookup, expectedKind, name string) []string {
	var others []string
	for i := range allKindMeta {
		meta := &allKindMeta[i]
		if meta.kind == expectedKind {
			continue
		}
		if _, found := lookup.Group(meta.kind, name); found {
			others = append(others, meta.kind)
		}
	}
	return others
}

// ParsePortEntry validates one member of a policy port-group: a single decimal
// port or an inclusive ordered range lo-hi with endpoints 1 to 65535.
// Comma-separated lists, whitespace, port 0, values above 65535, and reversed
// ranges are refused.
func ParsePortEntry(leaf, text string) (PortRange, error) {
	if text == "" {
		return PortRange{}, refuseInvalidPortEntry(leaf, text, "Write a decimal port from 1 to 65535 or an inclusive range such as 8080-8090.")
	}
	if strings.Contains(text, ",") {
		var tb textbuf.Buffer
		problem := tb.Str(leaf).Str(" member ").Quoted(text).Str(" uses a comma-separated port list").String()
		fix := tb.Reset().Str(deleteCmdPrefix).Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(text)).
			Str(thenSetCmd).Str(leaf).Str(" 80").String()
		return PortRange{}, opererr.New(
			problem,
			"A port group holds one port or range per entry rather than a comma-separated list.",
			fix,
		)
	}
	return parsePortToken(leaf, text, text)
}

// ParsePortMatchLiteral validates a literal scalar port match leaf, accepting
// a single port, a range, or a comma-separated list of up to MaxPortMatchEntries
// disjoint, non-adjacent entries sorted by Lo.
func ParsePortMatchLiteral(leaf, text string) ([]PortRange, error) {
	if text == "" {
		var tb textbuf.Buffer
		return nil, opererr.New(
			tb.Str(leaf).Str(" is empty").String(),
			"A port match requires a port from 1 to 65535, a range, a comma-separated list, or @group.",
			tb.Reset().Str("set ").Str(leaf).Str(" 80").String(),
		)
	}
	var ranges []PortRange
	for raw := range strings.SplitSeq(text, ",") {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			var tb textbuf.Buffer
			return nil, opererr.New(
				tb.Str(leaf).Str(" value ").Quoted(text).Str(" contains an empty entry").String(),
				"Every comma-separated item must be a decimal port from 1 to 65535 or a range lo-hi.",
				tb.Reset().Str("set ").Str(leaf).Str(" 80,443").String(),
			)
		}
		if len(ranges) >= MaxPortMatchEntries {
			var tb textbuf.Buffer
			return nil, opererr.New(
				tb.Str(leaf).Str(" value ").Quoted(text).Str(" has more than ").Int(MaxPortMatchEntries).Str(" entries").String(),
				"A literal port match holds at most 128 comma-separated entries.",
				tb.Reset().Str("define a policy port-group <name> port <port>, then set ").Str(leaf).Str(" @<name>").String(),
			)
		}
		pr, err := parsePortToken(leaf, text, entry)
		if err != nil {
			return nil, err
		}
		ranges = append(ranges, pr)
	}
	if err := checkSortedDisjointPortRanges(leaf, text, ranges); err != nil {
		return nil, err
	}
	return ranges, nil
}

// CoalescePortRanges returns a new sorted slice of PortRange with overlapping
// and adjacent ranges merged.
func CoalescePortRanges(ranges []PortRange) []PortRange {
	if len(ranges) == 0 {
		return nil
	}
	sorted := slices.Clone(ranges)
	slices.SortFunc(sorted, comparePortRanges)
	merged := make([]PortRange, 0, len(sorted))
	merged = append(merged, sorted[0])
	for _, cur := range sorted[1:] {
		prev := &merged[len(merged)-1]
		if uint32(cur.Lo) <= uint32(prev.Hi)+1 {
			if cur.Hi > prev.Hi {
				prev.Hi = cur.Hi
			}
			continue
		}
		merged = append(merged, cur)
	}
	return merged
}

func comparePortRanges(a, b PortRange) int {
	if c := cmp.Compare(a.Lo, b.Lo); c != 0 {
		return c
	}
	return cmp.Compare(a.Hi, b.Hi)
}

func parsePortToken(leaf, fullText, token string) (PortRange, error) {
	if loText, hiText, isRange := strings.Cut(token, "-"); isRange {
		lo, err := parseStrictPortNumber(leaf, fullText, loText)
		if err != nil {
			return PortRange{}, err
		}
		hi, err := parseStrictPortNumber(leaf, fullText, hiText)
		if err != nil {
			return PortRange{}, err
		}
		if hi < lo {
			var tb textbuf.Buffer
			problem := tb.Str(leaf).Str(" port range ").Quoted(token).Str(" is reversed").String()
			why := tb.Reset().Str("The start port ").Int(int64(lo)).Str(" is greater than the end port ").Int(int64(hi)).Byte('.').String()
			fix := tb.Reset().Str(deleteCmdPrefix).Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(fullText)).
				Str(thenSetCmd).Str(leaf).Byte(' ').Int(int64(hi)).Byte('-').Int(int64(lo)).String()
			return PortRange{}, opererr.New(problem, why, fix)
		}
		return PortRange{Lo: lo, Hi: hi}, nil
	}
	n, err := parseStrictPortNumber(leaf, fullText, token)
	if err != nil {
		return PortRange{}, err
	}
	return PortRange{Lo: n, Hi: n}, nil
}

func parseStrictPortNumber(leaf, fullText, token string) (uint16, error) {
	if !isDecimalDigits(token) {
		return 0, refuseInvalidPortEntry(leaf, fullText, "Write a decimal port from 1 to 65535 or an inclusive range lo-hi without spaces.")
	}
	n, err := strconv.ParseUint(token, 10, 16)
	if err != nil {
		return 0, refuseInvalidPortEntry(leaf, fullText, "Port numbers must be between 1 and 65535.")
	}
	if n == 0 {
		return 0, refuseInvalidPortEntry(leaf, fullText, "Port 0 is reserved; write a port number from 1 to 65535.")
	}
	return uint16(n), nil
}

func refuseInvalidPortEntry(leaf, text, why string) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" member ").Quoted(text).Str(" is not a valid port or port range").String()
	fix := tb.Reset().Str(deleteCmdPrefix).Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(text)).String()
	return opererr.New(problem, why, fix)
}

func checkSortedDisjointPortRanges(leaf, text string, ranges []PortRange) error {
	if len(ranges) < 2 {
		return nil
	}
	slices.SortFunc(ranges, comparePortRanges)
	var tb textbuf.Buffer
	for i := 1; i < len(ranges); i++ {
		prev := ranges[i-1]
		cur := ranges[i]
		if cur.Lo <= prev.Hi {
			problem := tb.Reset().Str(leaf).Str(" port spec ").Quoted(text).Str(": range ").
				Int(int64(cur.Lo)).Byte('-').Int(int64(cur.Hi)).Str(" overlaps ").
				Int(int64(prev.Lo)).Byte('-').Int(int64(prev.Hi)).String()
			fix := tb.Reset().Str("set ").Str(leaf).Byte(' ').Int(int64(prev.Lo)).Byte('-').Int(int64(max(prev.Hi, cur.Hi))).String()
			return opererr.New(
				problem,
				"Overlapping entries in a literal port match are rejected by the kernel interval set.",
				fix,
			)
		}
		if uint32(cur.Lo) == uint32(prev.Hi)+1 {
			problem := tb.Reset().Str(leaf).Str(" port spec ").Quoted(text).Str(": range ").
				Int(int64(cur.Lo)).Byte('-').Int(int64(cur.Hi)).Str(" is adjacent to ").
				Int(int64(prev.Lo)).Byte('-').Int(int64(prev.Hi)).String()
			fix := tb.Reset().Str("set ").Str(leaf).Byte(' ').Int(int64(prev.Lo)).Byte('-').Int(int64(cur.Hi)).String()
			return opererr.New(
				problem,
				"Adjacent entries in a literal port match must be merged into one range.",
				fix,
			)
		}
	}
	return nil
}

// CheckInterfaceEntry validates one exact Linux interface name inside a policy
// interface-group: 1 to 15 bytes, no NUL byte, and no '*' wildcard.
func CheckInterfaceEntry(leaf, text string) error {
	if text == "" {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(leaf).Str(" contains an empty interface name").String(),
			"Every interface group member must be a Linux interface name (1 to 15 bytes).",
			tb.Reset().Str(deleteCmdPrefix).Str(leaf).Str(` ""`).String(),
		)
	}
	if strings.IndexByte(text, 0) >= 0 {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(leaf).Str(" member ").Quoted(text).Str(" contains a NUL byte").String(),
			"Linux interface names cannot contain NUL bytes.",
			tb.Reset().Str(deleteCmdPrefix).Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(text)).String(),
		)
	}
	if strings.ContainsRune(text, '*') {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(leaf).Str(" member ").Quoted(text).Str(" contains a '*' wildcard").String(),
			"Interface groups hold exact Linux interface names; a trailing '*' wildcard is only allowed on a literal match leaf.",
			tb.Reset().Str(deleteCmdPrefix).Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(text)).String(),
		)
	}
	if len(text) > MaxInterfaceNameLen {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(leaf).Str(" member ").Quoted(text).Str(" exceeds the 15-byte Linux IFNAMSIZ limit").String(),
			"Linux interface names are at most 15 bytes plus NUL (IFNAMSIZ=16).",
			tb.Reset().Str(deleteCmdPrefix).Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(text)).String(),
		)
	}
	return nil
}

// CheckInterfaceMatchLiteral validates a literal interface match leaf, allowing
// an exact interface name (1 to 15 bytes) or a non-empty prefix followed by a
// single trailing '*' wildcard.
func CheckInterfaceMatchLiteral(leaf, text string) error {
	name, wildcard := strings.CutSuffix(text, "*")
	if name == "" {
		var tb textbuf.Buffer
		problem := tb.Str(leaf).Str(" interface name must not be empty").String()
		why := "An interface match requires a Linux interface name (1 to 15 bytes) or a non-empty prefix before '*'."
		if wildcard {
			problem = tb.Reset().Str(leaf).Str(" wildcard ").Quoted(text).Str(" has no interface prefix").String()
		}
		return opererr.New(problem, why, tb.Reset().Str("set ").Str(leaf).Str(" eth0").String())
	}
	if strings.IndexByte(name, 0) >= 0 {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(leaf).Str(" value ").Quoted(text).Str(" contains a NUL byte").String(),
			"Linux interface names cannot contain NUL bytes.",
			tb.Reset().Str("set ").Str(leaf).Str(" eth0").String(),
		)
	}
	if strings.ContainsRune(name, '*') {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(leaf).Str(" value ").Quoted(text).Str(" contains '*' before the end").String(),
			"An interface wildcard supports only a single trailing '*' after a non-empty prefix.",
			tb.Reset().Str("set ").Str(leaf).Str(" eth*").String(),
		)
	}
	if len(name) > MaxInterfaceNameLen {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(leaf).Str(" value ").Quoted(text).Str(" exceeds the 15-byte Linux IFNAMSIZ limit").String(),
			"Linux interface names are at most 15 bytes plus NUL (IFNAMSIZ=16).",
			tb.Reset().Str("set ").Str(leaf).Str(" eth0").String(),
		)
	}
	return nil
}

// ParseMarkEntry validates an unsigned 32-bit packet mark (0 to 4294967295) in
// decimal or 0x/0X hexadecimal notation, with no mask or overflow.
func ParseMarkEntry(leaf, text string) (uint32, error) {
	if text == "" {
		return 0, refuseInvalidMarkEntry(leaf, text, "Write an unsigned 32-bit mark from 0 to 4294967295 in decimal or 0x hexadecimal form.")
	}
	if strings.Contains(text, "/") {
		var tb textbuf.Buffer
		return 0, opererr.New(
			tb.Str(leaf).Str(" member ").Quoted(text).Str(" includes a mask").String(),
			"A mark group entry holds one unsigned 32-bit mark without a /mask.",
			tb.Reset().Str(deleteCmdPrefix).Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(text)).
				Str(thenSetCmd).Str(leaf).Str(" 0x10").String(),
		)
	}
	if hex, isHex := cutHexPrefix(text); isHex {
		if !isHexDigits(hex) {
			return 0, refuseInvalidMarkEntry(leaf, text, "Write a hexadecimal 32-bit mark such as 0x10 (0 to 0xffffffff) without spaces or separators.")
		}
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return 0, refuseInvalidMarkEntry(leaf, text, "A packet mark must fit in an unsigned 32-bit integer (0 to 0xffffffff).")
		}
		return uint32(v), nil
	}
	if !isDecimalDigits(text) {
		return 0, refuseInvalidMarkEntry(leaf, text, "Write an unsigned 32-bit mark from 0 to 4294967295 in decimal or 0x hexadecimal form.")
	}
	v, err := strconv.ParseUint(text, 10, 32)
	if err != nil {
		return 0, refuseInvalidMarkEntry(leaf, text, "A packet mark must fit in an unsigned 32-bit integer (0 to 4294967295).")
	}
	return uint32(v), nil
}

func refuseInvalidMarkEntry(leaf, text, why string) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" member ").Quoted(text).Str(" is not a valid 32-bit mark").String()
	fix := tb.Reset().Str(deleteCmdPrefix).Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(text)).String()
	return opererr.New(problem, why, fix)
}

// ParseMACEntry validates an Ethernet MAC address written as six
// colon-separated pairs of hexadecimal digits (aa:bb:cc:dd:ee:ff,
// case-insensitive).
func ParseMACEntry(leaf, text string) ([6]byte, error) {
	var mac [6]byte
	if len(text) != macLiteralLen {
		return [6]byte{}, refuseInvalidMACEntry(leaf, text)
	}
	for i := range 6 {
		if i > 0 {
			if text[i*3-1] != ':' {
				return [6]byte{}, refuseInvalidMACEntry(leaf, text)
			}
		}
		hi, okHi := hexNibble(text[i*3])
		if !okHi {
			return [6]byte{}, refuseInvalidMACEntry(leaf, text)
		}
		lo, okLo := hexNibble(text[i*3+1])
		if !okLo {
			return [6]byte{}, refuseInvalidMACEntry(leaf, text)
		}
		mac[i] = hi<<4 | lo
	}
	return mac, nil
}

func refuseInvalidMACEntry(leaf, text string) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" member ").Quoted(text).Str(" is not a valid MAC address").String()
	fix := tb.Reset().Str(deleteCmdPrefix).Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(text)).
		Str(thenSetCmd).Str(leaf).Byte(' ').Str(macLiteralExample).String()
	return opererr.New(
		problem,
		"Write six colon-separated pairs of hexadecimal digits, such as "+macLiteralExample+".",
		fix,
	)
}

// TypedNameError explains how to rename a typed policy group so @ can
// reference it.
func TypedNameError(kind, name string) error {
	var tb textbuf.Buffer
	word := configtext.QuoteCommandWord(name)
	return opererr.New(
		tb.Str(policyRootPrefix).Str(kind).Byte(' ').Str(word).Str(" has a name that @ cannot reference").String(),
		"Start with a letter or digit. Use only ASCII letters, digits, hyphens and underscores.",
		tb.Reset().Str("rename ").Str(policyRootPrefix).Str(kind).Byte(' ').Str(word).Str(" to <new-name>").String(),
	)
}

// InvalidTypedRefError refuses a malformed @name token on a typed group leaf.
func InvalidTypedRefError(kind, leaf, value string) error {
	var tb textbuf.Buffer
	meta, ok := metaForKind(kind)
	label := kind
	if ok {
		label = meta.label
	}
	return opererr.New(
		tb.Str(leaf).Str(" reference ").Quoted(value).Str(" is not a valid ").Str(label).Str(" name").String(),
		"Start the group name after @ with an ASCII letter or digit and use only ASCII letters, digits, hyphens and underscores.",
		tb.Reset().Str(deleteCmdPrefix).Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(value)).String(),
	)
}

// UnknownTypedGroupError reports a reference to an undefined typed policy
// group, noting when the same name exists in another policy group kind and
// offering the exact creation command.
func UnknownTypedGroupError(kind, leaf, name string, otherKinds []string) error {
	meta, ok := metaForKind(kind)
	if !ok {
		meta = kindMeta{kind: kind, leaf: fallbackLeafValue, label: kind, article: "a", sample: fallbackSampleValue}
	}
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" names @").Str(name).String()
	tb.Reset().Str("no ").Str(meta.label).Byte(' ').Str(name).Str(" is defined")
	if len(otherKinds) > 0 {
		tb.Str(" (").Str(name).Str(" is defined as ")
		for i, other := range otherKinds {
			if i > 0 {
				tb.Str(", ")
			}
			otherMeta, found := metaForKind(other)
			if found {
				tb.Str(otherMeta.article).Byte(' ').Str(otherMeta.kind)
			} else {
				tb.Str("a ").Str(other)
			}
		}
		tb.Str(", not ").Str(meta.article).Byte(' ').Str(meta.kind).Byte(')')
	}
	why := tb.Byte('.').String()
	fix := tb.Reset().Str("set ").Str(policyRootPrefix).Str(meta.kind).Byte(' ').Str(name).
		Byte(' ').Str(meta.leaf).Byte(' ').Str(meta.sample).
		Str(orDeleteCmd).Str(leaf).Str(" @").Str(name).String()
	return opererr.New(problem, why, fix)
}

// NestedTypedGroupError refuses a group reference inside another typed group's
// own member list.
func NestedTypedGroupError(kind, leaf, name string) error {
	meta, ok := metaForKind(kind)
	plural := "Policy groups"
	if ok {
		plural = meta.plural
	}
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(leaf).Str(" names @").Str(name).String(),
		plural+" cannot name other groups.",
		tb.Reset().Str("copy the members of ").Str(name).Str(" into ").Str(leaf).Str(orDeleteCmd).Str(leaf).Str(" @").Str(name).String(),
	)
}

// EmptyTypedGroupError refuses a consumer reference to a defined typed group
// that holds no members.
func EmptyTypedGroupError(kind, leaf, name string) error {
	meta, ok := metaForKind(kind)
	if !ok {
		meta = kindMeta{kind: kind, leaf: fallbackLeafValue, label: kind, sample: fallbackSampleValue}
	}
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(leaf).Str(" names empty ").Str(meta.label).Str(" @").Str(name).String(),
		tb.Reset().Str("an empty ").Str(meta.label).Str(" holds no members, so ").Str(leaf).Str(" would match nothing.").String(),
		tb.Reset().Str("set ").Str(policyRootPrefix).Str(meta.kind).Byte(' ').Str(name).
			Byte(' ').Str(meta.leaf).Byte(' ').Str(meta.sample).
			Str(orDeleteCmd).Str(leaf).Str(" @").Str(name).String(),
	)
}

// TypedEmptyListError rejects a present consumer leaf-list of a typed group
// member type that has no members.
func TypedEmptyListError(kind, leaf string) error {
	meta, ok := metaForKind(kind)
	if !ok {
		meta = kindMeta{kind: kind, label: kind, sample: fallbackSampleValue}
	}
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(leaf).Str(" is an empty list").String(),
		tb.Reset().Str("an empty ").Str(meta.label).Str(" list has no members.").String(),
		tb.Reset().Str("set ").Str(leaf).Byte(' ').Str(meta.sample).Str(orDeleteCmd).Str(leaf).String(),
	)
}

// TypedGroupMembers extracts member strings from a delivered leaf-list value,
// preserving a lone empty string scalar as []string{""} so member validation
// diagnoses it instead of treating it as an absent list.
func TypedGroupMembers(raw any) []string {
	if raw == "" {
		return []string{""}
	}
	return configvalue.LeafList(raw)
}

// CheckTypedGroupStructure validates a typed policy group's name and the
// delivery shape of its member list without checking individual member tokens,
// so malformed member literals reach the reference walk for per-entry scoping.
func CheckTypedGroupStructure(kind, name string, group map[string]any) error {
	if !ValidName(name) {
		return TypedNameError(kind, name)
	}
	meta, ok := typedKindMeta(kind)
	if !ok {
		return unknownTypedKindError(kind)
	}
	_, err := extractTypedMembers(meta, name, group)
	return err
}

// ValidateTypedGroup validates a typed policy group definition (name, member
// list shape, no nested @group references, and every member literal). An empty
// group definition is valid; referencing an empty group from a consumer leaf
// is rejected at resolution or reference validation.
func ValidateTypedGroup(kind, name string, group map[string]any) ([]string, error) {
	if !ValidName(name) {
		return nil, TypedNameError(kind, name)
	}
	meta, ok := typedKindMeta(kind)
	if !ok {
		return nil, unknownTypedKindError(kind)
	}
	members, err := extractTypedMembers(meta, name, group)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, nil
	}
	var tb textbuf.Buffer
	defLeaf := tb.Str(policyRootPrefix).Str(meta.kind).Byte(' ').Str(name).Byte(' ').Str(meta.leaf).String()
	for _, member := range members {
		if refName, isRef := strings.CutPrefix(member, "@"); isRef {
			if ValidName(refName) {
				return nil, NestedTypedGroupError(kind, defLeaf, refName)
			}
			return nil, InvalidTypedRefError(kind, defLeaf, member)
		}
		if err := validateTypedMember(kind, defLeaf, member); err != nil {
			return nil, err
		}
	}
	return members, nil
}

// ResolvePort resolves a scalar port match leaf: either a @name reference into
// lookup (returning coalesced sorted port ranges) or a literal port spec.
func ResolvePort(leaf, value string, lookup Lookup) (PortResolution, error) {
	if name, isRef := strings.CutPrefix(value, "@"); isRef {
		members, err := resolveTypedGroupMembers(KindPort, leaf, name, lookup)
		if err != nil {
			return PortResolution{}, err
		}
		var tb textbuf.Buffer
		defLeaf := tb.Str(policyRootPrefix).Str(KindPort).Byte(' ').Str(name).Byte(' ').Str(LeafPort).String()
		ranges := make([]PortRange, 0, len(members))
		for _, member := range members {
			pr, parseErr := ParsePortEntry(defLeaf, member)
			if parseErr != nil {
				return PortResolution{}, parseErr
			}
			ranges = append(ranges, pr)
		}
		return PortResolution{Group: name, Ranges: CoalescePortRanges(ranges)}, nil
	}
	ranges, err := ParsePortMatchLiteral(leaf, value)
	if err != nil {
		return PortResolution{}, err
	}
	return PortResolution{Ranges: ranges}, nil
}

// ResolveInterface resolves a scalar interface match leaf: either a @name
// reference into lookup (returning deduplicated exact names in written order)
// or a literal interface name / trailing '*' wildcard.
func ResolveInterface(leaf, value string, lookup Lookup) (InterfaceResolution, error) {
	if name, isRef := strings.CutPrefix(value, "@"); isRef {
		members, err := resolveTypedGroupMembers(KindInterface, leaf, name, lookup)
		if err != nil {
			return InterfaceResolution{}, err
		}
		names := make([]string, 0, len(members))
		for _, member := range members {
			if !slices.Contains(names, member) {
				names = append(names, member)
			}
		}
		return InterfaceResolution{Group: name, Names: names}, nil
	}
	if err := CheckInterfaceMatchLiteral(leaf, value); err != nil {
		return InterfaceResolution{}, err
	}
	ifName, wildcard := strings.CutSuffix(value, "*")
	return InterfaceResolution{Name: ifName, Wildcard: wildcard}, nil
}

// ResolveMarkGroup resolves a named policy mark-group (name without leading @)
// into deduplicated unsigned 32-bit marks in written order.
func ResolveMarkGroup(leaf, name string, lookup Lookup) ([]uint32, error) {
	members, err := resolveTypedGroupMembers(KindMark, leaf, name, lookup)
	if err != nil {
		return nil, err
	}
	var tb textbuf.Buffer
	defLeaf := tb.Str(policyRootPrefix).Str(KindMark).Byte(' ').Str(name).Byte(' ').Str(LeafMark).String()
	marks := make([]uint32, 0, len(members))
	for _, member := range members {
		mark, parseErr := ParseMarkEntry(defLeaf, member)
		if parseErr != nil {
			return nil, parseErr
		}
		if !slices.Contains(marks, mark) {
			marks = append(marks, mark)
		}
	}
	return marks, nil
}

// ResolveMACGroup resolves a named policy mac-group (name without leading @)
// into deduplicated 6-byte Ethernet MAC addresses in written order.
func ResolveMACGroup(leaf, name string, lookup Lookup) ([][6]byte, error) {
	members, err := resolveTypedGroupMembers(KindMAC, leaf, name, lookup)
	if err != nil {
		return nil, err
	}
	var tb textbuf.Buffer
	defLeaf := tb.Str(policyRootPrefix).Str(KindMAC).Byte(' ').Str(name).Byte(' ').Str(LeafMAC).String()
	macs := make([][6]byte, 0, len(members))
	for _, member := range members {
		mac, parseErr := ParseMACEntry(defLeaf, member)
		if parseErr != nil {
			return nil, parseErr
		}
		if !slices.Contains(macs, mac) {
			macs = append(macs, mac)
		}
	}
	return macs, nil
}

func resolveTypedGroupMembers(kind, leaf, name string, lookup Lookup) ([]string, error) {
	if !ValidName(name) {
		return nil, InvalidTypedRefError(kind, leaf, "@"+name)
	}
	if !lookup.Delivered() {
		return nil, missingPolicyDeliveryError(kind)
	}
	group, ok := lookup.Group(kind, name)
	if !ok {
		return nil, UnknownTypedGroupError(kind, leaf, name, OtherKinds(lookup, kind, name))
	}
	members, err := ValidateTypedGroup(kind, name, group)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, EmptyTypedGroupError(kind, leaf, name)
	}
	return members, nil
}

func missingPolicyDeliveryError(kind string) error {
	meta, ok := metaForKind(kind)
	plural := "Policy group"
	if ok {
		plural = meta.plural
	}
	return opererr.New(
		"The policy section was not delivered to this process.",
		plural+" references require the policy definitions.",
		"declare policy among the roots this process reads",
	)
}

func typedKindMeta(kind string) (kindMeta, bool) {
	switch kind {
	case KindPort, KindInterface, KindMark, KindMAC:
		return metaForKind(kind)
	default:
		return kindMeta{}, false
	}
}

func unknownTypedKindError(kind string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str("unknown typed policy group kind ").Quoted(kind).String(),
		"Expected one of port-group, interface-group, mark-group, or mac-group.",
		"use a supported policy group kind",
	)
}

func extractTypedMembers(meta kindMeta, name string, group map[string]any) ([]string, error) {
	raw, present := group[meta.leaf]
	// refuse-by-default: guards CheckTypedGroupStructure -- an omitted member leaf denotes a valid empty placeholder group.
	if !present {
		return nil, nil
	}
	members := TypedGroupMembers(raw)
	if !validMembers(raw, len(members)) {
		var tb textbuf.Buffer
		return nil, opererr.New(
			tb.Str(policyRootPrefix).Str(meta.kind).Byte(' ').Str(name).Str(" has invalid ").Str(meta.leaf).Str(" members").String(),
			tb.Reset().Str("Every ").Str(meta.label).Str(" member must be a string.").String(),
			tb.Reset().Str(deleteCmdPrefix).Str(policyRootPrefix).Str(meta.kind).Byte(' ').Str(name).Byte(' ').Str(meta.leaf).
				Str(thenSetCmd).Str(policyRootPrefix).Str(meta.kind).Byte(' ').Str(name).Byte(' ').Str(meta.leaf).Byte(' ').Str(meta.sample).String(),
		)
	}
	return members, nil
}

func validateTypedMember(kind, leaf, member string) error {
	switch kind {
	case KindPort:
		_, err := ParsePortEntry(leaf, member)
		return err
	case KindInterface:
		return CheckInterfaceEntry(leaf, member)
	case KindMark:
		_, err := ParseMarkEntry(leaf, member)
		return err
	case KindMAC:
		_, err := ParseMACEntry(leaf, member)
		return err
	default:
		return unknownTypedKindError(kind)
	}
}

func isDecimalDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' {
			return false
		}
		if s[i] > '9' {
			return false
		}
	}
	return true
}

func cutHexPrefix(s string) (string, bool) {
	if rest, ok := strings.CutPrefix(s, "0x"); ok {
		return rest, true
	}
	return strings.CutPrefix(s, "0X")
}

func isHexDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if _, ok := hexNibble(s[i]); !ok {
			return false
		}
	}
	return true
}

func hexNibble(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}
