// Design: docs/architecture/core-design.md — peer selector
//
// Package selector provides typed peer selection patterns for ze.
// Parse at CLI/RPC boundaries, pass the typed Selector internally,
// convert back to string only when crossing to external plugins.
//
// Syntax:
//   - "*" - all peers
//   - "<ip>" - specific peer
//   - "!<selector>" - all peers except those matching <selector>
//   - "<ip>,<ip>,..." - multiple specific peers
//   - "as<N>" - all peers with ASN N
//   - "<glob>" - glob pattern (e.g. "192.168.*.*")
//   - "<name>" - peer name
package selector

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// PeerNameLenMax is the maximum length, in bytes, of a peer or group name. It
// is the one declaration of that bound: the BGP config refuses a longer name
// (internal/component/bgp/config validatePeerName), and the peer value kinds
// of `| limit peer` (internal/component/bgp/plugin) refuse a name selector
// longer than it, because no configured peer carries such a name. It lives in
// this leaf so both can read it without one importing the other.
const PeerNameLenMax = 255

// Kind identifies the selector variant. Zero is invalid.
type Kind uint8

const (
	KindAll   Kind = iota + 1 // match all peers
	KindAddr                  // single IP
	KindAddrs                 // comma-separated IP list
	KindName                  // peer name
	KindASN                   // as<N>
	KindGlob                  // IP glob pattern (e.g. 192.168.*.*)
)

var kindNames = [...]string{
	KindAll:   "all",
	KindAddr:  "addr",
	KindAddrs: "addrs",
	KindName:  "name",
	KindASN:   "asn",
	KindGlob:  "glob",
}

func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "unknown"
}

const (
	// multiIPMax bounds how many addresses a comma-separated IP selector may
	// hold, so malformed or oversized input cannot drive unbounded slice or map
	// allocations.
	multiIPMax = 4096
	// multiIPInitialCap is the initial slice capacity for parseMultiIP so lists
	// grow lazily instead of pre-sizing from the raw comma count.
	multiIPInitialCap = 8
	// ipZoneLenMax bounds an IPv6 zone identifier accepted by ParsePeerIP.
	ipZoneLenMax = 64
	// multiIPElementLenMax bounds one comma-separated IP token in parseMultiIP
	// before netip.ParseAddr or error formatting touches it (well above a max
	// IPv6 literal plus "%" and an ipZoneLenMax-byte zone).
	multiIPElementLenMax = 128
)

var (
	errExpectedPeerName                     = errors.New("expected a peer name")
	errExpectedPeerIP                       = errors.New("expected a remote IP address or address pattern")
	errEmptySelector                        = errors.New("empty selector")
	errInvalidSelectorCannotExcludeAllPeers = errors.New("invalid selector: cannot exclude all peers")
	errInvalidSelectorNegationWithMultiIp   = errors.New("invalid selector: negation with multi-IP not supported")
	errInvalidSelectorEmptyExclude          = errors.New("invalid selector: empty exclude")
	errInvalidSelectorDoubleExclude         = errors.New("invalid selector: double exclusion")
	errInvalidSelectorEmptyIpInList         = errors.New("invalid selector: empty IP in list")
	errInvalidSelectorTooManyIPs            = errors.New("invalid selector: too many IPs in list")
	errInvalidSelectorInvalidIPInList       = errors.New("invalid selector: invalid IP in list")
)

// Selector represents a typed peer selection pattern.
// Exclusion is a flag that can negate any kind.
type Selector struct {
	kind    Kind
	exclude bool                    // negate the match ("!" prefix)
	ip      netip.Addr              // KindAddr (both include and exclude)
	ips     []netip.Addr            // KindAddrs
	ipSet   map[netip.Addr]struct{} // KindAddrs O(1) lookup when len(ips) > 16
	name    string                  // KindName, KindGlob
	asn     uint32                  // KindASN
}

// Constructors — prefer these over Parse for in-process code.

func All() *Selector                      { return &Selector{kind: KindAll} }
func Addr(ip netip.Addr) *Selector        { return &Selector{kind: KindAddr, ip: ip} }
func ExcludeAddr(ip netip.Addr) *Selector { return &Selector{kind: KindAddr, ip: ip, exclude: true} }

// Addrs selects exactly the listed peers. It is the constructor a caller reaches
// for after narrowing a wider selector to a subset it resolved itself, which
// Parse can only express by re-joining the addresses into a string and reading
// them back.
func Addrs(ips []netip.Addr) *Selector { return multiAddr(ips) }

func multiAddr(ips []netip.Addr) *Selector {
	sel := &Selector{kind: KindAddrs, ips: ips}
	if len(ips) > 16 {
		sel.ipSet = make(map[netip.Addr]struct{}, len(ips))
		for _, ip := range ips {
			sel.ipSet[ip] = struct{}{}
		}
	}
	return sel
}

func PeerName(name string) *Selector    { return &Selector{kind: KindName, name: name} }
func excludeName(name string) *Selector { return &Selector{kind: KindName, name: name, exclude: true} }
func ASN(asn uint32) *Selector          { return &Selector{kind: KindASN, asn: asn} }
func Glob(pattern string) *Selector     { return &Selector{kind: KindGlob, name: pattern} }

// Accessors

func (s *Selector) SelectorKind() Kind  { return s.kind }
func (s *Selector) IsExclude() bool     { return s.exclude }
func (s *Selector) IP() netip.Addr      { return s.ip }
func (s *Selector) IPs() []netip.Addr   { return s.ips }
func (s *Selector) NameValue() string   { return s.name }
func (s *Selector) ASNValue() uint32    { return s.asn }
func (s *Selector) globPattern() string { return s.name }

// ParseDefault parses a selector string, treating empty/"*" as All.
// On parse error, falls back to PeerName (fail-closed: no accidental match-all).
func ParseDefault(s string) *Selector {
	if s == "" || s == "*" {
		return All()
	}
	sel, err := Parse(s)
	if err != nil {
		return PeerName(s)
	}
	return sel
}

// MatchesPeerKey returns true if the selector matches a peer identified by key.
// The key may be an IP address string or a non-IP name (e.g. BMP "router1:peer1").
// For KindASN, returns false (reactor-level resolution needed).
func (sel *Selector) MatchesPeerKey(peerKey string) bool {
	switch sel.kind {
	case KindAll:
		return true
	case KindName:
		return sel.MatchesPeerName(peerKey, true)
	case KindAddr:
		addr, err := netip.ParseAddr(peerKey)
		if err != nil {
			match := peerKey == sel.ip.String()
			if sel.exclude {
				return !match
			}
			return match
		}
		return sel.Matches(addr)
	case KindAddrs:
		addr, err := netip.ParseAddr(peerKey)
		if err != nil {
			return false
		}
		return sel.Matches(addr)
	case KindGlob:
		match := matchIPGlob(sel.name, peerKey)
		if sel.exclude {
			return !match
		}
		return match
	case 0, KindASN:
		return false
	default:
		panic("BUG: selector: invalid kind")
	}
}

// Parse parses a peer selector string into a typed Selector.
// This is the boundary parser — call it at CLI/RPC entry points.
//
// Detection order:
//  1. "*" → KindAll
//  2. "!*" → error
//  3. "!" prefix → parse remainder, set exclude flag
//  4. comma-separated → KindAddrs (negation rejected)
//  5. valid IP → KindAddr
//  6. "as<N>" (case-insensitive) → KindASN
//  7. contains "*" → KindGlob
//  8. non-empty → KindName
func Parse(s string) (*Selector, error) {
	return parse(s, true, true)
}

// ParsePeerName accepts a configured name or its exclusion. A name such
// as as65001 is literal even when there is a session in that AS.
func ParsePeerName(s string) (*Selector, error) {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) > PeerNameLenMax+1 {
		return nil, errExpectedPeerName
	}
	if strings.ContainsRune(trimmed, ',') {
		return nil, errExpectedPeerName
	}
	sel, err := parse(trimmed, false, true)
	if err != nil {
		return nil, err
	}
	if sel.kind != KindName {
		return nil, errExpectedPeerName
	}
	if len(sel.name) > PeerNameLenMax {
		return nil, errExpectedPeerName
	}
	for _, r := range sel.name {
		if unicode.IsSpace(r) {
			return nil, errExpectedPeerName
		}
		if unicode.IsControl(r) {
			return nil, errExpectedPeerName
		}
	}
	if _, err := netip.ParsePrefix(sel.name); err == nil {
		return nil, errExpectedPeerName
	}
	return sel, nil
}

// ParsePeerIP selects remote addresses. A port must never silently broaden
// the selection to every session on the same address.
func ParsePeerIP(s string) (*Selector, error) {
	sel, err := parse(s, false, false)
	if err != nil {
		return nil, err
	}
	switch sel.kind {
	case KindAll:
	case KindAddr:
		if !validIPZone(sel.ip) {
			return nil, errExpectedPeerIP
		}
	case KindAddrs:
		for _, ip := range sel.ips {
			if !validIPZone(ip) {
				return nil, errExpectedPeerIP
			}
		}
	case KindGlob:
		if !validIPv4Glob(sel.name) {
			return nil, errExpectedPeerIP
		}
	case 0, KindName, KindASN:
		return nil, errExpectedPeerIP
	default:
		panic("BUG: selector: invalid kind")
	}
	return sel, nil
}

// validIPZone rejects unbounded or CLI-unsafe IPv6 zone identifiers that
// netip.ParseAddr accepts verbatim (whitespace, control chars, pipe/quote
// delimiters, or oversized strings).
func validIPZone(addr netip.Addr) bool {
	zone := addr.Zone()
	if zone == "" {
		return true
	}
	if len(zone) > ipZoneLenMax {
		return false
	}
	for _, r := range zone {
		if unicode.IsSpace(r) {
			return false
		}
		if unicode.IsControl(r) {
			return false
		}
		switch r {
		case '|', '"', '\'', '\\', ',', ';':
			return false
		}
	}
	return true
}

// validIPv4Glob accepts four IPv4 octets with whole octets replaced by *.
func validIPv4Glob(pattern string) bool {
	if len(pattern) > len("255.255.255.255") {
		return false
	}
	parts := strings.Split(pattern, ".")
	if len(parts) != 4 {
		return false
	}
	for i, part := range parts {
		if part == "*" {
			parts[i] = "0"
		}
	}
	addr, err := netip.ParseAddr(strings.Join(parts, "."))
	return err == nil && addr.Is4()
}

func parse(s string, allowASN, allowAddrPort bool) (*Selector, error) {
	s = strings.TrimSpace(s)

	if s == "" {
		return nil, errEmptySelector
	}

	if s == "*" {
		return All(), nil
	}

	if strings.HasPrefix(s, "!") {
		rest := strings.TrimSpace(s[1:])
		if rest == "" {
			return nil, errInvalidSelectorEmptyExclude
		}
		if rest == "*" {
			return nil, errInvalidSelectorCannotExcludeAllPeers
		}
		// A second ! would otherwise reach parsePositive as part of a peer
		// name no peer carries, so `!!192.0.2.1` would exclude nothing and
		// select every peer, a silently wrong selection.
		if rest[0] == '!' {
			return nil, errInvalidSelectorDoubleExclude
		}
		if strings.Contains(rest, ",") {
			return nil, errInvalidSelectorNegationWithMultiIp
		}
		inner, err := parsePositive(rest, allowASN, allowAddrPort)
		if err != nil {
			return nil, fmt.Errorf("invalid exclude selector %q: %w", rest, err)
		}
		inner.exclude = true
		return inner, nil
	}

	if strings.Contains(s, ",") {
		return parseMultiIP(s)
	}

	return parsePositive(s, allowASN, allowAddrPort)
}

// parsePositive parses a non-negated, non-comma selector.
func parsePositive(s string, allowASN, allowAddrPort bool) (*Selector, error) {
	if ip, err := netip.ParseAddr(s); err == nil {
		return Addr(ip), nil
	}

	if allowAddrPort {
		if ap, err := netip.ParseAddrPort(s); err == nil {
			return Addr(ap.Addr()), nil
		}
	}

	if allowASN {
		if number, ok := ParseASNSelector(s); ok {
			return ASN(number), nil
		}
	}

	if strings.ContainsRune(s, '*') {
		return Glob(s), nil
	}

	return PeerName(s), nil
}

// ParseASNSelector reads an `as<N>` peer selector, and is the ONE declaration
// of that text form. `internal/component/bgp/plugins/cmd/policy` matches peers
// by the same syntax and calls this rather than repeating it.
//
// The AS number is read in every RFC 5396 spelling, so `as1.10` selects the
// peers `as65546` selects. Getting this wrong is silent: ParseDefault turns a
// refusal into a peer NAME, so the selector then matches no peer and reports
// nothing (ai/rules/principles.md, on a value that is silently wrong).
func ParseASNSelector(s string) (uint32, bool) {
	if len(s) <= 2 {
		return 0, false
	}
	if s[0] != 'a' && s[0] != 'A' {
		return 0, false
	}
	if s[1] != 's' && s[1] != 'S' {
		return 0, false
	}
	number, err := asn.Parse(s[2:])
	if err != nil {
		return 0, false
	}
	return number, true
}

func parseMultiIP(s string) (*Selector, error) {
	var ips []netip.Addr
	rest := s
	for {
		part, after, found := strings.Cut(rest, ",")
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, errInvalidSelectorEmptyIpInList
		}
		if len(ips) >= multiIPMax {
			return nil, errInvalidSelectorTooManyIPs
		}
		if len(part) > multiIPElementLenMax {
			return nil, errInvalidSelectorInvalidIPInList
		}
		ip, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("invalid IP %q in list: %w", part, err)
		}
		if ips == nil {
			ips = make([]netip.Addr, 0, multiIPInitialCap)
		}
		ips = append(ips, ip)
		if !found {
			break
		}
		rest = after
	}

	return multiAddr(ips), nil
}

// Matches returns true if the selector matches the given peer address.
// For KindName and KindASN, this method returns false because
// IP-only matching is insufficient -- use SelectorKind() to dispatch at the reactor level.
// Exclusion is handled: KindAddr with exclude returns true for non-matching addresses.
func (sel *Selector) Matches(peer netip.Addr) bool {
	var match bool
	switch sel.kind {
	case KindAll:
		match = true
	case KindAddr:
		match = sel.ip == peer
	case KindAddrs:
		if sel.ipSet != nil {
			_, match = sel.ipSet[peer]
		} else {
			match = slices.Contains(sel.ips, peer)
		}
	case KindGlob:
		// The address is written into a stack buffer rather than through
		// String(): a monitor stream matches every event's peer here.
		var text [addrTextOctetsMax]byte
		match = matchIPGlob(sel.name, peer.AppendTo(text[:0]))
	case KindName, KindASN:
		match = false
	case 0:
		match = false
	default:
		panic("BUG: selector: invalid kind")
	}
	if sel.exclude {
		return !match
	}
	return match
}

// addrTextOctetsMax is the longest text netip.Addr.AppendTo writes for an
// address without a zone (an IPv4-mapped IPv6 address, 45 octets). A zoned
// address may be longer, and AppendTo then grows the buffer on the heap.
const addrTextOctetsMax = 46

// addrText is the text of an address: a peer key, or an address written into
// a caller's buffer.
type addrText interface{ ~string | ~[]byte }

// matchIPGlob checks if an IP address's text matches a glob pattern.
// For IPv4, each octet can be "*" to match any value 0-255.
// Examples: "192.168.*.*", "10.*.0.1".
// It allocates nothing: it walks both texts in place rather than splitting
// them.
func matchIPGlob[T addrText](pattern string, ip T) bool {
	if pattern == "*" || pattern == "" {
		return true
	}
	if strings.Contains(pattern, ".") && containsDot(ip) {
		return matchDottedGlob(pattern, ip)
	}
	return equalText(pattern, ip)
}

// matchDottedGlob compares pattern and ip as four dot-separated fields each,
// a field of pattern that is "*" matching any field of ip. Either text holding
// another number of fields matches nothing.
func matchDottedGlob[T addrText](pattern string, ip T) bool {
	const fields = 4
	if countDots(pattern) != fields-1 {
		return false
	}
	if countDots(ip) != fields-1 {
		return false
	}
	patternAt, ipAt := 0, 0
	for range fields {
		patternEnd := fieldEnd(pattern, patternAt)
		ipEnd := fieldEnd(ip, ipAt)
		if !matchGlobField(pattern[patternAt:patternEnd], ip, ipAt, ipEnd) {
			return false
		}
		patternAt, ipAt = patternEnd+1, ipEnd+1
	}
	return true
}

// matchGlobField reports whether the pattern field matches ip[from:to]: "*"
// matches any field, and any other field only the same octets.
func matchGlobField[T addrText](field string, ip T, from, to int) bool {
	if field == "*" {
		return true
	}
	if len(field) != to-from {
		return false
	}
	for i := range len(field) {
		if field[i] != ip[from+i] {
			return false
		}
	}
	return true
}

// fieldEnd answers the index of the dot that ends the field of text starting
// at from, or len(text) for the last field.
func fieldEnd[T addrText](text T, from int) int {
	end := from
	for end < len(text) && text[end] != '.' {
		end++
	}
	return end
}

// countDots answers how many dots text holds.
func countDots[T addrText](text T) int {
	dots := 0
	for i := range len(text) {
		if text[i] == '.' {
			dots++
		}
	}
	return dots
}

// containsDot reports whether text holds a dot.
func containsDot[T addrText](text T) bool {
	return countDots(text) > 0
}

// equalText reports whether pattern and text hold the same octets.
func equalText[T addrText](pattern string, text T) bool {
	if len(pattern) != len(text) {
		return false
	}
	for i := range len(pattern) {
		if pattern[i] != text[i] {
			return false
		}
	}
	return true
}

// OfLimitASN answers the peer selector `| limit asn <value>` stands for,
// `as<value>`, so `| limit asn 65001` selects the peers `| limit peer as65001`
// selects. It is the one reading of that key for every view that takes it
// (the RIB and the Adj-RIB-In), each of which matches the answer against a
// peer's observed remote AS through MatchesPeerAS. Its second answer is the
// problem a view refuses the line with, or "": a second peer selection (held,
// the peer selector the line already set), and a value that is not an AS
// number, which the dispatcher's as-number kind refuses before a line reaches
// a view.
func OfLimitASN(value, held string) (string, string) {
	if held != "" {
		return "", "duplicate peer filter: | limit asn and | limit peer both select peers, so a line takes one of them"
	}
	var tb textbuf.Buffer
	peerSelector := tb.Str("as").Str(value).String()
	if _, ok := ParseASNSelector(peerSelector); !ok {
		var problem textbuf.Buffer
		return "", problem.Str("invalid AS number in | limit asn: ").Str(value).String()
	}
	return peerSelector, ""
}

// MatchesPeerAS reports whether the `as<N>` selector sel selects a peer whose
// observed remote AS is peerAS, known false while that AS is not yet known. A
// peer of unknown AS is in no AS, so `as<N>` never selects it and `!as<N>`
// always does. Matches answers false for an `as<N>` selector because an address
// carries no AS: a caller that holds the peer's AS dispatches here on
// SelectorKind. Called on any other kind it panics, which only a Ze defect
// does.
func (sel *Selector) MatchesPeerAS(peerAS uint32, known bool) bool {
	if sel.kind != KindASN {
		panic("BUG: selector: MatchesPeerAS on a selector that is not as<N>")
	}
	inAS := false
	if known {
		inAS = peerAS == sel.asn
	}
	if sel.exclude {
		return !inAS
	}
	return inAS
}

// MatchesPeerName reports whether the name selector sel selects a peer whose
// configured name is name, known false for a peer that carries no name. It is
// the one name comparison of every view that selects a peer by its name (the
// RIB and the Adj-RIB-In), so one `| limit peer <name>` selects the same peers
// in each. A name compares exactly, case included: the BGP config keys each
// peer by its name as written, so `edge-A` and `edge-a` are two peers
// (internal/component/bgp/config validatePeerName and its duplicate check),
// and the reactor selects a peer by the same exact comparison. A peer with no
// name is named by no selector, so `<name>` never selects it and `!<name>`
// always does. Matches answers false for a name selector because an address
// carries no name: a caller that holds the peer's name dispatches here on
// SelectorKind. Called on any other kind it panics, which only a Ze defect
// does.
func (sel *Selector) MatchesPeerName(name string, known bool) bool {
	if sel.kind != KindName {
		panic("BUG: selector: MatchesPeerName on a selector that is not a name")
	}
	named := false
	if known {
		named = name == sel.name
	}
	if sel.exclude {
		return !named
	}
	return named
}

// String returns the canonical string representation.
func (sel *Selector) String() string {
	var base string
	switch sel.kind {
	case KindAll:
		base = "*"
	case KindAddr:
		base = sel.ip.String()
	case KindAddrs:
		strs := make([]string, len(sel.ips))
		for i, ip := range sel.ips {
			strs[i] = ip.String()
		}
		base = textbuf.Join(strs, ",")
	case KindName:
		base = sel.name
	case KindASN:
		var tb textbuf.Buffer
		base = tb.Str("as").Uint32(sel.asn).String()
	case KindGlob:
		base = sel.name
	case 0:
		return "<invalid>"
	default:
		panic("BUG: selector: invalid kind")
	}
	if sel.exclude {
		var tb textbuf.Buffer
		return tb.Byte('!').Str(base).String()
	}
	return base
}
