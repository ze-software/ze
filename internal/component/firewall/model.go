// Design: docs/architecture/firewall/README.md -- Firewall data model types
// Related: backend.go -- Backend interface consuming these types

// Package firewall defines the abstract data model for ze-managed nftables
// firewall tables. Types model firewall concepts (MatchSourceAddress, Accept,
// SetMark), not nftables register operations. The kernel backend lowers abstract
// types to nftables expressions internally. The VPP backend maps them directly
// to ACL rules and policers.
package firewall

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/naming"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errFirewallPortMustBe165535 = errors.New("firewall: port must be 1-65535, got 0")
	errFirewallRateMustBe1Got   = errors.New("firewall: rate must be >= 1, got 0")
)

const unknownStr = "unknown"

// maxNameLen is the nftables kernel limit for table/chain names (NFT_NAME_MAXLEN).
const maxNameLen = 255

// DynamicHelperChainPrefix marks synthetic helper chains generated for dynamic
// address-group insertion and mixed-alternative dispatch. Operator chain names
// carrying this prefix are refused at validation, and readback / drift audit
// filters them out of the operator table view.
const DynamicHelperChainPrefix = "_ze_dyn_"

// IsDynamicHelperChain reports whether name is a synthetic helper chain
// generated for dynamic address-group dispatch or insertion.
func IsDynamicHelperChain(name string) bool {
	return strings.HasPrefix(name, DynamicHelperChainPrefix)
}

// DynamicFieldSource and DynamicFieldDestination name the packet header address
// field learned by AddToGroup.
const (
	DynamicFieldSource      = "source"
	DynamicFieldDestination = "destination"
)

// DynamicTimeoutMin, DynamicTimeoutMax, DynamicSizeMin, and DynamicSizeMax
// bound dynamic policy address-group timeout (seconds) and entry capacity.
const (
	DynamicTimeoutMin uint32 = 1
	DynamicTimeoutMax uint32 = 86400
	DynamicSizeMin    uint32 = 1
	DynamicSizeMax    uint32 = 65536
)

// ValidateName checks that a name is a non-empty valid identifier within kernel limits.
func ValidateName(name string) error {
	return naming.ValidateNodeName("firewall", name, maxNameLen)
}

// ValidatePort checks that a port number is in 1-65535.
func ValidatePort(port uint16) error {
	if port == 0 {
		return errFirewallPortMustBe165535
	}
	return nil
}

// ValidateRate checks that a rate value is at least 1.
func ValidateRate(rate uint64) error {
	if rate == 0 {
		return errFirewallRateMustBe1Got
	}
	return nil
}

// --- Enums ---

// TableFamily identifies the nftables address family for a table.
type TableFamily uint8

const (
	familyUnknown TableFamily = iota
	FamilyInet                // inet (dual-stack IPv4+IPv6)
	FamilyIP                  // ip (IPv4 only)
	FamilyIP6                 // ip6 (IPv6 only)
	FamilyARP                 // arp
	FamilyBridge              // bridge
	FamilyNetdev              // netdev
)

// nameIndex answers the name-to-value index of a value-to-name table.
//
// The table it reads is the one declaration of the pair. An index built from it
// cannot disagree with it, where a second literal listing the same names could,
// and did: a name added to one map and not the other gave String and the parser
// two different answers about the same value.
//
// A name written against two values is a Ze defect rather than an operating
// error: the index would lose one of them in silence, and the parser would then
// answer a constant the author never wrote.
func nameIndex[T comparable](names map[T]string) map[string]T {
	index := make(map[string]T, len(names))
	for value, name := range names {
		if _, clash := index[name]; clash {
			panic("BUG: firewall: two values share the name " + name)
		}
		index[name] = value
	}
	return index
}

// enumeration: gated by TestParsedNamesMatchTheModel
var familyNames = map[TableFamily]string{
	FamilyInet:   "inet",
	FamilyIP:     "ip",
	FamilyIP6:    "ip6",
	FamilyARP:    "arp",
	FamilyBridge: "bridge",
	FamilyNetdev: "netdev",
}

var familyByName = nameIndex(familyNames)

func (f TableFamily) String() string {
	if name, ok := familyNames[f]; ok {
		return name
	}
	return unknownStr
}

func (f TableFamily) Valid() bool {
	_, ok := familyNames[f]
	return ok
}

// parseTableFamily returns the TableFamily for a name.
// Returns familyUnknown and false if the name is not recognized.
func parseTableFamily(name string) (TableFamily, bool) {
	f, ok := familyByName[name]
	if !ok {
		return familyUnknown, false
	}
	return f, true
}

// ChainHook identifies the netfilter hook point for a base chain.
type ChainHook uint8

const (
	chainHookUnknown ChainHook = iota
	HookInput                  // input
	HookOutput                 // output
	HookForward                // forward
	HookPrerouting             // prerouting
	HookPostrouting            // postrouting
	HookIngress                // ingress
	HookEgress                 // egress
)

// Hook names in the config surface: what the `hook` leaf accepts and what
// String() prints. The table below names each hook once, and the parser is the
// index of that table.
// enumeration: gated by TestParsedNamesMatchTheModel
const (
	hookNameInput       = "input"
	hookNameOutput      = "output"
	hookNameForward     = "forward"
	hookNamePrerouting  = "prerouting"
	hookNamePostrouting = "postrouting"
	hookNameIngress     = "ingress"
	hookNameEgress      = "egress"
)

var chainHookNames = map[ChainHook]string{
	HookInput:       hookNameInput,
	HookOutput:      hookNameOutput,
	HookForward:     hookNameForward,
	HookPrerouting:  hookNamePrerouting,
	HookPostrouting: hookNamePostrouting,
	HookIngress:     hookNameIngress,
	HookEgress:      hookNameEgress,
}

var chainHookByName = nameIndex(chainHookNames)

func (h ChainHook) String() string {
	if name, ok := chainHookNames[h]; ok {
		return name
	}
	return unknownStr
}

func (h ChainHook) Valid() bool {
	_, ok := chainHookNames[h]
	return ok
}

// parseChainHook returns the ChainHook for a name.
func parseChainHook(name string) (ChainHook, bool) {
	h, ok := chainHookByName[name]
	if !ok {
		return chainHookUnknown, false
	}
	return h, true
}

// ChainType identifies the chain type (filter, nat, route).
type ChainType uint8

const (
	chainTypeUnknown ChainType = iota
	ChainFilter                // filter
	ChainNAT                   // nat
	ChainRoute                 // route
)

// enumeration: gated by TestParsedNamesMatchTheModel
var chainTypeNames = map[ChainType]string{
	ChainFilter: "filter",
	ChainNAT:    "nat",
	ChainRoute:  "route",
}

var chainTypeByName = nameIndex(chainTypeNames)

func (c ChainType) String() string {
	if name, ok := chainTypeNames[c]; ok {
		return name
	}
	return unknownStr
}

func (c ChainType) Valid() bool {
	_, ok := chainTypeNames[c]
	return ok
}

// parseChainType returns the ChainType for a name.
func parseChainType(name string) (ChainType, bool) {
	ct, ok := chainTypeByName[name]
	if !ok {
		return chainTypeUnknown, false
	}
	return ct, true
}

// Policy identifies the default policy for a base chain.
type Policy uint8

const (
	policyUnknown Policy = iota
	PolicyAccept         // accept
	PolicyDrop           // drop
)

var policyNames = map[Policy]string{
	PolicyAccept: "accept",
	PolicyDrop:   "drop",
}

var policyByName = map[string]Policy{
	"accept": PolicyAccept,
	"drop":   PolicyDrop,
}

func (p Policy) String() string {
	if name, ok := policyNames[p]; ok {
		return name
	}
	return unknownStr
}

func (p Policy) Valid() bool {
	_, ok := policyNames[p]
	return ok
}

// parsePolicy returns the Policy for a name.
func parsePolicy(name string) (Policy, bool) {
	pol, ok := policyByName[name]
	if !ok {
		return policyUnknown, false
	}
	return pol, true
}

// ConnState is a bitmask for connection tracking states.
type ConnState uint8

const (
	ConnStateNew         ConnState = 1 << iota // new
	ConnStateEstablished                       // established
	ConnStateRelated                           // related
	ConnStateInvalid                           // invalid
)

// TCPFlags is a bitmask for TCP header flags (byte 13 of TCP header).
type TCPFlags uint8

const (
	TCPFlagFIN TCPFlags = 0x01
	TCPFlagSYN TCPFlags = 0x02
	TCPFlagRST TCPFlags = 0x04
	TCPFlagPSH TCPFlags = 0x08
	TCPFlagACK TCPFlags = 0x10
	TCPFlagURG TCPFlags = 0x20
)

// FIBSide identifies which packet address field a MatchFIBType looks up in the
// kernel FIB. Zero is FIBSideUnspecified so the Go zero value is never a valid
// side, and validateMatch refuses it.
type FIBSide uint8

const (
	// FIBSideUnspecified is the zero value and is never a valid side.
	FIBSideUnspecified FIBSide = iota
	// FIBSideSrc looks up the packet source address (nftables fib saddr type).
	FIBSideSrc
	// FIBSideDst looks up the packet destination address (nftables fib daddr type).
	FIBSideDst
)

var fibSideNames = map[FIBSide]string{
	FIBSideSrc: leafSourceAddr,
	FIBSideDst: leafDestAddr,
}

var fibSideByName = nameIndex(fibSideNames)

// String returns the config lookup name for s, or "unknown" when unset.
func (s FIBSide) String() string {
	if name, ok := fibSideNames[s]; ok {
		return name
	}
	return unknownStr
}

// Valid reports whether s is a valid FIB lookup side.
func (s FIBSide) Valid() bool {
	_, ok := fibSideNames[s]
	return ok
}

// parseFIBSide returns the FIBSide for a config lookup name.
func parseFIBSide(name string) (FIBSide, bool) {
	s, ok := fibSideByName[name]
	if !ok {
		return FIBSideUnspecified, false
	}
	return s, true
}

// FIBTypeMask is a bitmask of Linux kernel FIB route types (RTN_*) matched by
// MatchFIBType. Using a scalar bitmask keeps MatchFIBType a pure value type so
// accessor.go deepCopyTables needs no slice cloning.
type FIBTypeMask uint16

const (
	// FIBTypeLocal matches addresses assigned locally to this router (RTN_LOCAL).
	FIBTypeLocal FIBTypeMask = 1 << iota
	// FIBTypeUnicast matches routable unicast addresses (RTN_UNICAST).
	FIBTypeUnicast
	// FIBTypeBroadcast matches broadcast addresses (RTN_BROADCAST).
	FIBTypeBroadcast
	// FIBTypeMulticast matches multicast addresses (RTN_MULTICAST).
	FIBTypeMulticast
	// FIBTypeAnycast matches local anycast addresses (RTN_ANYCAST).
	FIBTypeAnycast
	// FIBTypeBlackhole matches blackhole routes (RTN_BLACKHOLE, IPv6-only on kernel).
	FIBTypeBlackhole
	// FIBTypeUnreachable matches unreachable routes or unrouted addresses (RTN_UNREACHABLE, IPv6-only on kernel).
	FIBTypeUnreachable
	// FIBTypeProhibit matches administratively prohibited routes (RTN_PROHIBIT, IPv6-only on kernel).
	FIBTypeProhibit

	// FIBTypeAll is the union of all eight supported FIB route-type bits.
	FIBTypeAll = FIBTypeLocal | FIBTypeUnicast | FIBTypeBroadcast | FIBTypeMulticast |
		FIBTypeAnycast | FIBTypeBlackhole | FIBTypeUnreachable | FIBTypeProhibit

	// FIBTypeIPv6Only holds the route types that Linux IPv4 nft_fib address-type
	// lookup (inet_dev_addr_type) never reports because it queries only RT_TABLE_LOCAL.
	FIBTypeIPv6Only = FIBTypeBlackhole | FIBTypeUnreachable | FIBTypeProhibit
)

type fibTypeEntry struct {
	bit  FIBTypeMask
	name string
}

// fibTypeOrder pairs each route-type name with the FIBTypeMask bit the kernel
// backend lowers to its RTN_* value, in display order.
// enumeration: gated by TestParsedNamesMatchTheModel
var fibTypeOrder = []fibTypeEntry{
	{FIBTypeLocal, "local"},
	{FIBTypeUnicast, "unicast"},
	{FIBTypeBroadcast, "broadcast"},
	{FIBTypeMulticast, "multicast"},
	{FIBTypeAnycast, "anycast"},
	{FIBTypeBlackhole, "blackhole"},
	{FIBTypeUnreachable, "unreachable"},
	{FIBTypeProhibit, "prohibit"},
}

var fibTypeByName = buildFIBTypeByName()

func buildFIBTypeByName() map[string]FIBTypeMask {
	index := make(map[string]FIBTypeMask, len(fibTypeOrder))
	for _, entry := range fibTypeOrder {
		index[entry.name] = entry.bit
	}
	return index
}

// parseFIBType returns the FIBTypeMask bit for a config route-type name.
func parseFIBType(name string) (FIBTypeMask, bool) {
	bit, ok := fibTypeByName[name]
	if !ok {
		return 0, false
	}
	return bit, true
}

// Names returns the canonical names of every route-type bit set in m, in
// deterministic order (local, unicast, broadcast, multicast, anycast,
// blackhole, unreachable, prohibit).
func (m FIBTypeMask) Names() []string {
	var out []string
	for _, entry := range fibTypeOrder {
		if m&entry.bit != 0 {
			out = append(out, entry.name)
		}
	}
	return out
}

// String formats the set route-type bits in m as a comma-separated list in
// canonical order, or "none" when m is zero.
func (m FIBTypeMask) String() string {
	names := m.Names()
	if len(names) == 0 {
		return tokenNone
	}
	return textbuf.Join(names, ",")
}

// --- Match and Action interfaces ---

// Match marks a type as a firewall match expression (when block).
type Match interface {
	matchMarker()
}

// Action marks a type as a firewall action expression (then block).
type Action interface {
	actionMarker()
}

// --- Match types (28) ---

// MatchSourceAddress matches a packet whose source address falls inside any
// of Prefixes, one per member of the source-address leaf-list. Prefixes
// holds one or more prefixes of one address family: the config parser
// refuses an empty, mixed-family or overlapping list (ParseAddressList), and
// ValidateTables refuses an empty or mixed-family list
// a producer built (PrefixListSetType). One prefix lowers to a masked
// compare; several lower to an nftables anonymous interval set.
type MatchSourceAddress struct{ Prefixes []netip.Prefix }

// MatchDestinationAddress matches a packet whose destination address falls
// inside any of Prefixes, under the contract MatchSourceAddress states.
type MatchDestinationAddress struct{ Prefixes []netip.Prefix }

// errEmptyPrefixList refuses an address match that carries no prefix. Its
// lowering would emit no compare at all and so match every packet.
var errEmptyPrefixList = errors.New("address match carries no prefix")

// PrefixListSetType answers the one address family of an address match's
// prefixes, as the set type an nftables anonymous set of them takes. It
// refuses an empty list and a list mixing IPv4 and IPv6: one address match
// reads one header layout, so no rule can carry both.
func PrefixListSetType(prefixes []netip.Prefix) (SetType, error) {
	if len(prefixes) == 0 {
		return 0, errEmptyPrefixList
	}
	is4 := prefixes[0].Addr().Is4()
	for _, p := range prefixes[1:] {
		if p.Addr().Is4() != is4 {
			return 0, fmt.Errorf("address match %s mixes IPv4 and IPv6 prefixes", DisplayPrefixList(prefixes))
		}
	}
	if is4 {
		return SetTypeIPv4, nil
	}
	return SetTypeIPv6, nil
}

// DisplayListSeparator joins the members of an address or port list on a
// display-only surface: `show firewall`, the web firewall page, the trace
// text and error messages. Config output keeps its own spelling: a bare comma
// for a port list, and a bracket leaf-list for an address list, because the
// config tokenizer splits on whitespace and "10.0.0.0/8, 192.0.2.1" would not
// load back.
const DisplayListSeparator = ", "

// DisplayPrefixList renders prefixes joined by DisplayListSeparator, for a
// display-only surface whose output is never parsed back as config.
func DisplayPrefixList(prefixes []netip.Prefix) string {
	var tb textbuf.Buffer
	for i, p := range prefixes {
		if i > 0 {
			tb.Str(DisplayListSeparator)
		}
		tb.Prefix(p)
	}
	return tb.String()
}

// PrefixesContain reports whether addr falls inside any of prefixes.
func PrefixesContain(prefixes []netip.Prefix, addr netip.Addr) bool {
	return slices.ContainsFunc(prefixes, func(p netip.Prefix) bool {
		return p.Contains(addr)
	})
}

// MatchDestinationLocal matches a packet whose destination address is one this
// router holds, as the kernel's local routing table answers when the packet is
// seen, so an address added after the commit matches too. A packet routed
// through the router to another host does not match. Its zero value is the
// complete predicate. A destination translation that carries it captures only
// traffic addressed to the router, never transit traffic to the same port.
type MatchDestinationLocal struct{}

// MatchFIBType matches a packet whose source or destination address has (or,
// when Invert is true, does not have) one of the kernel FIB route types in
// Types. Valid in ip, ip6, and inet tables on the kernel backend; blackhole,
// unreachable, and prohibit are allowed only on IPv6 (family ip6 tables or
// IPv6-only terms in family inet).
type MatchFIBType struct {
	Side   FIBSide
	Types  FIBTypeMask
	Invert bool
}

// MatchSocketTransparent matches a packet belonging to an existing local
// transparent socket (IP_TRANSPARENT), lowered by the kernel backend to
// nftables `socket transparent 1`. Its zero value is the complete predicate.
// Valid in ip, ip6, and inet tables on prerouting, input, and output hooks;
// refused in arp, bridge, and netdev tables and on forward, postrouting,
// ingress, and egress hooks.
type MatchSocketTransparent struct{}

// PortRange is a single port (Lo==Hi) or contiguous range (Lo<Hi).
type PortRange struct {
	Lo uint16
	Hi uint16
}

// MatchSourcePort matches packets by source port. Ranges holds one or more
// single-port or range entries; len>1 lowers to an nftables anonymous set.
type MatchSourcePort struct {
	Ranges []PortRange
}

// MatchDestinationPort matches packets by destination port. Ranges holds one
// or more single-port or range entries; len>1 lowers to an nftables anonymous
// set so `destination port 22,80,443` and `destination port 5060-5061,16384-32767`
// both express the operator's intent exactly.
type MatchDestinationPort struct {
	Ranges []PortRange
}

// MatchProtocol matches packets by L4 protocol name.
type MatchProtocol struct{ Protocol string }

// MatchInputInterface matches packets by input interface name.
// A trailing `*` in the config (e.g. `l2tp*`) sets Wildcard=true and
// strips the `*` from Name, producing a prefix match against the first
// len(Name) bytes of the kernel's 16-byte IFNAMSIZ-padded name rather
// than the full exact compare.
type MatchInputInterface struct {
	Name     string
	Wildcard bool
}

// MatchUnicast matches link-layer packets classified as addressed to this host,
// excluding broadcast and multicast. Its zero value is the complete predicate.
// Daemon-only: VRRP combines it with its PRIVATE macvlan input interface to
// discard destination-VMAC traffic without discarding multicast advertisements.
type MatchUnicast struct{}

// MatchIPsecTransform matches a packet whose route hands it to an IPsec transform:
// its dst is an XFRM bundle, so the packet leaves encrypted (nftables `rt ipsec exists`,
// NFT_RT_XFRM). Its zero value is the complete predicate. Daemon-only: the IKE
// tunnel-source guard passes the inner packet that xfrm6_output runs through
// postrouting, whose output device there is the outer path's, not the XFRM
// interface's.
type MatchIPsecTransform struct{}

// MatchOutputInterface matches packets by output interface name.
// See MatchInputInterface for Wildcard semantics.
type MatchOutputInterface struct {
	Name     string
	Wildcard bool
}

// MatchConnState matches packets by connection tracking state bitmask.
type MatchConnState struct{ States ConnState }

// MatchConnMark matches packets by connection mark value and mask.
type MatchConnMark struct {
	Value uint32
	Mask  uint32
}

// MatchMark matches packets by packet mark value and mask.
type MatchMark struct {
	Value uint32
	Mask  uint32
}

// MatchDSCP matches packets by DSCP value (0-63).
type MatchDSCP struct{ Value uint8 }

// MatchICMPType matches packets by ICMPv4 type byte. Values follow
// IANA assignments (echo-request=8, echo-reply=0, etc.).
type MatchICMPType struct{ Type uint8 }

// MatchICMPv6Type matches packets by ICMPv6 type byte (echo-request=128,
// neighbor-solicit=135, etc.).
type MatchICMPv6Type struct{ Type uint8 }

// SetFieldType identifies which packet field is used for set lookups.
type SetFieldType uint8

const (
	SetFieldSourceAddr SetFieldType = iota
	SetFieldDestAddr
	SetFieldSourcePort
	SetFieldDestPort
	SetFieldInputIface
	SetFieldOutputIface
	SetFieldSrcDstAddr
)

// MatchInSet matches packets against a named set.
//
// ProvidedType names the element type of a set that a DIFFERENT registry
// owner supplies for this table, which ApplyAll merges in (registry.go).
// The config parser sets it on the matches it builds for the IRR leaves,
// whose sets the firewall-irr owner registers; nothing else sets it, and an
// operator cannot write it. Zero means the set MUST be declared by the table
// itself, so a mistyped `source-address "@name"` is still refused at verify
// (validate.go, validateMatch).
//
// Invert negates the kernel set lookup (NFT_LOOKUP_F_INV) for non-empty
// static address-pair-groups configured with invert yes. Never allowed on
// dynamic or external sets.
type MatchInSet struct {
	SetName      string
	MatchField   SetFieldType
	ProvidedType SetType
	Invert       bool
}

// MatchHopLimit matches an IPv6 packet whose Hop Limit byte equals Value,
// read at IPv6 network-header offset 7 (RFC 8200 Section 3).
type MatchHopLimit struct{ Value uint8 }

// MatchIPv4TTLBelow matches an IPv4 packet whose TTL byte is strictly below
// Floor. It reads the TTL of the packet in front of the kernel, never a TTL
// quoted inside a payload.
//
// IPv4 only, because the byte it reads is at IPv4 network-header offset 8. The
// IPv6 hop limit sits at offset 7 and is MatchIPv6HopLimitBelow.
//
// Floor 0 matches nothing, and validateMatch refuses it: a TTL cannot be below
// zero, so a term built from an unset floor would be a rule that never fires.
//
// Daemon-only. No config leaf produces it, so an operator cannot write it.
type MatchIPv4TTLBelow struct{ Floor uint8 }

// MatchIPv6HopLimitBelow matches an IPv6 packet whose Hop Limit byte is
// strictly below Floor. It is the IPv6 sibling of MatchIPv4TTLBelow: it reads
// the hop limit of the packet in front of the kernel, at IPv6 network-header
// offset 7 (RFC 8200 Section 3).
//
// GTSM needs it for the main protocol packets: a SYN reaches the listener
// before any accepted socket carries IPV6_MINHOPCOUNT, so the floor that
// guards the handshake is a rule at the input hook (internal/component/gtsm).
//
// Floor 0 matches nothing, and validateMatch refuses it, for the reason
// MatchIPv4TTLBelow gives.
//
// Daemon-only. No config leaf produces it, so an operator cannot write it.
type MatchIPv6HopLimitBelow struct{ Floor uint8 }

// QuotedPortSide names which port of the TCP header quoted inside an ICMPv4
// error a MatchICMPErrorQuotedTCPPort compares. Zero is Unspecified so the Go
// zero value is never a valid side, and validateMatch refuses it.
type QuotedPortSide uint8

const (
	// QuotedPortUnspecified is the zero value and is never a valid side.
	QuotedPortUnspecified QuotedPortSide = iota
	// QuotedPortSource compares the source port of the quoted TCP header.
	QuotedPortSource
	// QuotedPortDestination compares the destination port of the quoted TCP
	// header.
	QuotedPortDestination
)

// MatchICMPErrorQuotedTCPPort matches an ICMPv4 error message that quotes a
// TCP header carrying Port on the named side.
//
// An ICMPv4 error carries the IP header of the packet that caused it, plus the
// first octets of that packet's transport header, after the 8-byte ICMP
// header. The lowering reads that quoted header at fixed offsets, so it first
// compares the quoted version and header-length byte against 0x45: a quoted
// header carrying IP options is a different layout and matches nothing rather
// than matching the wrong bytes.
//
// The match does NOT restrict the ICMP type. A term MUST carry a
// MatchICMPType beside it, naming one of the error types that carry a quoted
// header, because the bytes this match reads are the sender's payload in an
// echo request or reply.
//
// IPv4 only, for the same reason as MatchIPv4TTLBelow.
//
// Daemon-only. No config leaf produces it, so an operator cannot write it.
type MatchICMPErrorQuotedTCPPort struct {
	Port uint16
	Side QuotedPortSide
}

// MatchICMPErrorQuotedDestination matches an ICMPv4 error message whose
// QUOTED IPv4 header carries Addr as its destination. It never reads the
// packet's own source or destination.
//
// An ICMP error is generated by whichever router met the problem. The kernel
// delivers it to the session by the header it quotes: tcp_v4_err looks the
// socket up by the quoted 4-tuple. So the quoted destination says which
// session the error is about, and the outer source says nothing. An error ze
// receives is about a packet ze sent, whose destination is the peer.
//
// The lowering reads the quoted destination at a fixed offset, after the same
// 0x45 guard MatchICMPErrorQuotedTCPPort describes. A quoted header carrying
// IP options therefore matches nothing. The lowering does NOT check the quoted
// protocol or the ICMP type. A term MUST carry a MatchICMPErrorQuotedTCPPort
// and a MatchICMPType beside this match, and those two perform the checks.
//
// Addr MUST be a specified IPv4 address, and validateMatch refuses anything
// else: the read is 4 octets, and the unspecified address is no peer.
//
// IPv4 only, for the same reason as MatchIPv4TTLBelow.
//
// Daemon-only. No config leaf produces it, so an operator cannot write it.
type MatchICMPErrorQuotedDestination struct {
	Addr netip.Addr
}

// ARPOperation is the opcode of an ARP packet, the field RFC 826 calls ar$op.
// Zero is Unspecified so the Go zero value is never a valid opcode, and
// validateMatch refuses it.
type ARPOperation uint16

const (
	// ARPOperationUnspecified is the zero value and is never a valid opcode.
	ARPOperationUnspecified ARPOperation = iota
	// ARPOperationRequest is ares_op$REQUEST (RFC 826), opcode 1.
	ARPOperationRequest
	// ARPOperationReply is ares_op$REPLY (RFC 826), opcode 2.
	ARPOperationReply
)

// MatchARPOperation matches an ARP packet carrying Operation as its opcode.
//
// Valid only in family arp, where the network header the kernel hands a rule
// is the ARP header itself. The opcode sits at the same offset for every
// hardware and protocol type, so this match needs no layout guard.
//
// Daemon-only. No config leaf produces it, so an operator cannot write it.
type MatchARPOperation struct{ Operation ARPOperation }

// MatchARPSenderAddress matches an Ethernet/IPv4 ARP packet whose sender
// protocol address (ar$spa) is Addr.
//
// The sender protocol address follows the variable-length sender hardware
// address, so its offset holds only for an Ethernet/IPv4 packet. The lowering
// therefore compares the hardware type, protocol type and both address
// lengths first, and a packet of any other layout matches nothing rather than
// matching the wrong bytes.
//
// Valid only in family arp. Addr MUST be a specified IPv4 address, and
// validateMatch refuses anything else.
//
// Daemon-only. No config leaf produces it, so an operator cannot write it.
type MatchARPSenderAddress struct{ Addr netip.Addr }

// MatchNDTargetAddress matches an ICMPv6 Neighbor Solicitation or Neighbor
// Advertisement whose Target Address is Addr. Both messages carry the Target
// Address at octet 8 of the ICMPv6 header (RFC 4861 Sections 4.3 and 4.4).
//
// The match does NOT restrict the ICMPv6 type. A term MUST carry a
// MatchICMPv6Type beside it naming 135 or 136, because every other type holds
// something else at that offset.
//
// Valid in family ip6 and inet. Addr MUST be a specified IPv6 address, and
// validateMatch refuses anything else.
//
// Daemon-only. No config leaf produces it, so an operator cannot write it.
type MatchNDTargetAddress struct{ Addr netip.Addr }

// MatchTCPFlags matches packets by TCP header flags. Flags is the
// bitmask of flags that must be set; Mask selects which flags to check.
// If Mask is zero and Flags is non-zero, Mask defaults to Flags (exact
// match on those flags). Flags == 0 with non-zero Mask matches packets
// with none of the masked flags set (written none/<mask>).
type MatchTCPFlags struct {
	Flags TCPFlags
	Mask  TCPFlags
}

// Interface compliance: every Match type implements Match. Keep this list
// exhaustive with the struct definitions above -- a markerless type compiles
// but silently fails the `m.(Match)` assertion at runtime.
func (MatchSourceAddress) matchMarker()      {}
func (MatchDestinationAddress) matchMarker() {}
func (MatchDestinationLocal) matchMarker()   {}
func (MatchFIBType) matchMarker()            {}
func (MatchSocketTransparent) matchMarker()  {}
func (MatchSourcePort) matchMarker()         {}
func (MatchDestinationPort) matchMarker()    {}
func (MatchProtocol) matchMarker()           {}
func (MatchInputInterface) matchMarker()     {}
func (MatchOutputInterface) matchMarker()    {}
func (MatchConnState) matchMarker()          {}
func (MatchConnMark) matchMarker()           {}
func (MatchMark) matchMarker()               {}
func (MatchDSCP) matchMarker()               {}
func (MatchInSet) matchMarker()              {}
func (MatchICMPType) matchMarker()           {}
func (MatchICMPv6Type) matchMarker()         {}
func (MatchTCPFlags) matchMarker()           {}
func (MatchUnicast) matchMarker()            {}
func (MatchIPsecTransform) matchMarker()     {}

func (MatchHopLimit) matchMarker()               {}
func (MatchIPv4TTLBelow) matchMarker()           {}
func (MatchIPv6HopLimitBelow) matchMarker()      {}
func (MatchICMPErrorQuotedTCPPort) matchMarker() {}

func (MatchICMPErrorQuotedDestination) matchMarker() {}

func (MatchARPOperation) matchMarker()     {}
func (MatchARPSenderAddress) matchMarker() {}
func (MatchNDTargetAddress) matchMarker()  {}

// --- Action types (14) ---

// Accept terminates evaluation and accepts the packet.
type Accept struct{}

// Drop terminates evaluation and drops the packet.
type Drop struct{}

// Reject terminates evaluation and sends a reject response.
type Reject struct {
	Type string // e.g., "icmp", "icmpv6", "tcp-reset"
	Code uint8
}

// Jump transfers to a target chain, returning on completion.
type Jump struct{ Target string }

// Goto transfers to a target chain without return.
type Goto struct{ Target string }

// Return returns from the current chain to the caller.
type Return struct{}

// SNAT applies source NAT. A zero AddressEnd means single-address NAT;
// a non-zero AddressEnd programs a source-address range via the NAT
// expression's RegAddrMax register.
type SNAT struct {
	Address    netip.Addr
	AddressEnd netip.Addr
	Port       uint16
	PortEnd    uint16
	Flags      uint32
}

// DNAT applies destination NAT. AddressEnd works the same as SNAT.AddressEnd.
type DNAT struct {
	Address    netip.Addr
	AddressEnd netip.Addr
	Port       uint16
	PortEnd    uint16
	Flags      uint32
}

const (
	MasqFlagRandom      uint32 = 1 << 0
	MasqFlagFullyRandom uint32 = 1 << 1
	MasqFlagPersistent  uint32 = 1 << 2
)

// Masquerade applies source NAT using the outgoing interface address.
type Masquerade struct {
	Port    uint16
	PortEnd uint16
	Flags   uint32
}

// Redirect redirects the packet to a local port.
type Redirect struct {
	Port  uint16
	Flags uint32
}

// TProxy delivers a matched TCP or UDP packet to a local IP_TRANSPARENT socket
// without rewriting packet headers (Linux nf_tables tproxy expression).
// Port is required (1..65535); Address is optional (a zero netip.Addr selects
// the incoming interface address).
type TProxy struct {
	Address netip.Addr
	Port    uint16
}

// Notrack disables connection tracking for the packet.
type Notrack struct{}

// FlowOffload offloads the connection to a flowtable for hardware acceleration.
type FlowOffload struct{ FlowtableName string }

// SetCtHelper assigns the connection to the conntrack helper object Name,
// which MUST be declared in the same table's CtHelpers. Since Linux 6.0 the
// kernel assigns a helper only from such an explicit rule, so this action is
// the only way a helper ever sees a connection.
type SetCtHelper struct{ Name string }

// --- Modifier types (9, also implement Action) ---

// SetMark sets the packet mark.
type SetMark struct {
	Value uint32
	Mask  uint32
}

// SetConnMark sets the connection mark.
type SetConnMark struct {
	Value uint32
	Mask  uint32
}

// SetDSCP sets the DSCP field.
type SetDSCP struct{ Value uint8 }

// SetTCPMSS clamps the TCP Maximum Segment Size option.
type SetTCPMSS struct{ Size uint16 }

// ClampTCPMSSToPMTU clamps the TCP Maximum Segment Size option to the MSS the
// route of the packet allows: the smaller of the MTU of the route the packet
// takes and the MTU of the route back to its source, less the fixed IP and TCP
// headers (40 bytes for IPv4, 60 for IPv6). The kernel computes the value per
// packet (get_tcpmss, net/netfilter/nft_rt.c), so the action carries no size.
// The kernel computes it only at the forward, output and postrouting hooks
// (nft_rt_validate), which validateAction enforces.
type ClampTCPMSSToPMTU struct{}

// Counter increments a named or anonymous counter.
type Counter struct{ Name string }

// Log logs the packet with a prefix and severity level.
//
// Level, Group, and Snaplen are pointers so the operator can distinguish
// "not set" (kernel default applies) from "explicitly zero" (emerg level
// for Level, group 0 for Group, no truncation for Snaplen). A bare
// `uint32` would collapse both cases to zero and silently remap
// `level 0` (emerg) to the kernel default (warning).
type Log struct {
	Prefix  string
	Level   *uint32
	Group   *uint16
	Snaplen *uint32
}

// RateDimension distinguishes packet-per-unit from byte-per-unit rate
// limits. Zero (unspecified) is rejected at lowering so a Limit built
// outside the parser surfaces the missing dimension instead of silently
// programming a packet rate.
type RateDimension uint8

const (
	rateDimensionUnspecified RateDimension = iota
	RateDimensionPackets
	RateDimensionBytes
)

// Limit applies a rate limit. Rate is expressed in the unit pair
// (Dimension, Unit): packets/second, bytes/second, mbytes/minute, etc.
// For byte rates the caller has already scaled the numeric prefix
// (kbytes=1024, mbytes=1024^2, gbytes=1024^3) so Rate is a plain
// bytes-per-unit value when Dimension==RateDimensionBytes.
//
// Callers MUST set Dimension to either RateDimensionPackets or
// RateDimensionBytes. ParseRateSpec does this for all
// operator-originated Limits; programmatic callers (tests, direct
// constructors) must set it explicitly. The zero value
// (rateDimensionUnspecified) is rejected at lowering so a silent
// "default to packets" cannot hide a missing assignment.
type Limit struct {
	Rate      uint64
	Unit      string // "second", "minute", "hour", "day"
	Dimension RateDimension
	Over      bool
	Burst     uint32
}

// AddToGroup learns the matched packet's source or destination IP address into
// a bounded, timed dynamic kernel set (nftables expr.Dynset with
// NFT_DYNSET_OP_UPDATE).
type AddToGroup struct {
	Group   string      // policy address-group name without leading @
	SetName string      // kernel set name in the enclosing table
	Family  TableFamily // FamilyIP or FamilyIP6
	Field   string      // DynamicFieldSource or DynamicFieldDestination
	Timeout uint32      // sliding entry timeout in seconds (1..86400)
}

// Interface compliance: every Action type implements Action. Keep this list
// exhaustive with the struct definitions above -- a markerless type compiles
// but silently fails the `a.(Action)` assertion at runtime.
func (Accept) actionMarker()            {}
func (Drop) actionMarker()              {}
func (Reject) actionMarker()            {}
func (Jump) actionMarker()              {}
func (Goto) actionMarker()              {}
func (Return) actionMarker()            {}
func (SNAT) actionMarker()              {}
func (DNAT) actionMarker()              {}
func (Masquerade) actionMarker()        {}
func (Redirect) actionMarker()          {}
func (TProxy) actionMarker()            {}
func (Notrack) actionMarker()           {}
func (FlowOffload) actionMarker()       {}
func (SetCtHelper) actionMarker()       {}
func (SetMark) actionMarker()           {}
func (SetConnMark) actionMarker()       {}
func (SetDSCP) actionMarker()           {}
func (SetTCPMSS) actionMarker()         {}
func (ClampTCPMSSToPMTU) actionMarker() {}
func (Counter) actionMarker()           {}
func (Log) actionMarker()               {}
func (Limit) actionMarker()             {}
func (AddToGroup) actionMarker()        {}

// --- Set types ---

// SetType identifies the data type of set elements.
type SetType uint8

const (
	SetTypeIPv4        SetType = iota + 1 // ipv4_addr
	SetTypeIPv6                           // ipv6_addr
	SetTypeEther                          // ether_addr
	SetTypeInetService                    // inet_service (port)
	SetTypeMark                           // mark
	SetTypeIfname                         // ifname
	SetTypeIPv4Pair                       // ipv4_addr . ipv4_addr
	SetTypeIPv6Pair                       // ipv6_addr . ipv6_addr
)

// String returns the nftables-native name for the set type (ipv4_addr,
// inet_service, etc.) so verify-time error messages render the same
// token operators wrote in the config rather than a bare integer.
func (s SetType) String() string {
	switch s {
	case SetTypeIPv4:
		return "ipv4_addr"
	case SetTypeIPv6:
		return "ipv6_addr"
	case SetTypeEther:
		return "ether_addr"
	case SetTypeInetService:
		return "inet_service"
	case SetTypeMark:
		return "mark"
	case SetTypeIfname:
		return "ifname"
	case SetTypeIPv4Pair:
		return "ipv4_addr . ipv4_addr"
	case SetTypeIPv6Pair:
		return "ipv6_addr . ipv6_addr"
	default:
		// Validation can report nonzero unknown set types; keep them diagnostic.
		return textbuf.StrIntStr("unknown(", int64(s), ")")
	}
}

// SetFlags are bitmask flags for set behavior.
type SetFlags uint8

const (
	SetFlagInterval SetFlags = 1 << iota // interval ranges
	SetFlagTimeout                       // per-element timeout
	SetFlagConstant                      // immutable after creation
	SetFlagDynamic                       // dynamically populated
	SetFlagExternal                      // externally populated via netlink
)

// SetElement is a single element in a named set.
type SetElement struct {
	Value       string        // string representation (IP, port, etc.)
	Timeout     uint32        // per-element timeout in seconds (0 = no timeout)
	Expires     time.Duration // remaining kernel expiry from live readback (0 = unset)
	IntervalEnd bool          // marks the exclusive upper bound of an interval range
}

// SetElementPair is a single correlated (source, destination) CIDR prefix
// tuple in a concatenated address-pair set (SetTypeIPv4Pair or SetTypeIPv6Pair).
type SetElementPair struct {
	Src netip.Prefix
	Dst netip.Prefix
}

// --- Composite types ---

// Table represents an nftables table owned by ze (kernel name: ze_<Name>).
type Table struct {
	Name       string
	Family     TableFamily
	Chains     []Chain
	Sets       []Set
	Flowtables []Flowtable
	CtHelpers  []CtHelper
}

// Validate checks that the table has a valid name and family.
func (t Table) Validate() error {
	if len(t.Name) > maxNameLen {
		return refuseLongTableName(t)
	}
	// The config parser has judged the characters of a configured name, so only
	// a table Ze built itself can be refused here, under its kernel name.
	if err := ValidateName(t.Name); err != nil {
		return fmt.Errorf("firewall: table: %w", err)
	}
	if !t.Family.Valid() {
		return fmt.Errorf("firewall: table %q: invalid family %d", t.OperatorName(), t.Family)
	}
	return nil
}

// refuseLongTableName refuses a table whose kernel name is longer than the
// kernel takes. The schema and the parser allow a configured name of maxNameLen
// characters, and the ze_ prefix comes on top of it, so the message counts the
// name as the operator wrote it. The caller MUST have found t.Name longer than
// maxNameLen.
func refuseLongTableName(t Table) error {
	var tb textbuf.Buffer
	name := t.OperatorName()
	nameMax := maxNameLen - (len(t.Name) - len(name))
	return opererr.New(
		tb.Str("firewall table ").Quoted(name).Str(" has a name of ").Int(int64(len(name))).
			Str(" characters, and Ze can use at most ").Int(int64(nameMax)).String(),
		tb.Reset().Str("Ze adds ").Str(tableNamePrefix).Str(" in front of the name in the kernel, which takes at most ").
			Int(maxNameLen).Str(" characters").String(),
		tb.Reset().Str("rename firewall table ").Str(name).Str(" to ").Str(name[:nameMax]).String(),
	)
}

// Chain represents an nftables chain within a table.
type Chain struct {
	Name     string
	IsBase   bool      // true = base chain (has hook), false = regular chain
	Type     ChainType // base chain only
	Hook     ChainHook // base chain only
	Priority int32     // base chain only
	Policy   Policy    // base chain only
	Terms    []Term
}

// ChainPriorityMin and ChainPriorityMax bound the base-chain priority
// leaf. The kernel accepts any int32 and silently clamps outside its
// internal reserved ranges; surfacing [-400, 400] at verify gives
// operators a clear diagnostic for a common typo (e.g. 500 vs 50).
// Well-known nftables priorities (raw -300, mangle -150, filter 0,
// security 50, nat-srcpost 100, nat-dstpre -100) all fit comfortably.
const (
	ChainPriorityMin int32 = -400
	ChainPriorityMax int32 = 400
)

// Validate checks chain consistency. Base chains require type, hook, and policy.
func (c Chain) Validate() error {
	if err := ValidateName(c.Name); err != nil {
		return fmt.Errorf("firewall: chain: %w", err)
	}
	if c.IsBase {
		if !c.Type.Valid() {
			return fmt.Errorf("firewall: base chain %q: type required", c.Name)
		}
		if !c.Hook.Valid() {
			return fmt.Errorf("firewall: base chain %q: hook required", c.Name)
		}
		if !c.Policy.Valid() {
			return fmt.Errorf("firewall: base chain %q: policy required", c.Name)
		}
		if c.Priority < ChainPriorityMin || c.Priority > ChainPriorityMax {
			return fmt.Errorf("firewall: base chain %q: priority %d out of range %d..%d",
				c.Name, c.Priority, ChainPriorityMin, ChainPriorityMax)
		}
	}
	return nil
}

// Term is a named rule in a chain. Its conditions and actions come from "when" and "then".
// SuppressCounter tells the kernel backend to omit the automatic anonymous
// expr.Counter and Rule.UserData on synthetic dispatch and insertion helper
// rules so the operator term's counter increments strictly once on the final
// action rule.
// NFProto optionally restricts an inet rule to FamilyIP or FamilyIP6 so
// family-specific dynamic rules do not match packets of the other IP family.
type Term struct {
	Name            string
	Matches         []Match
	Actions         []Action
	SuppressCounter bool
	NFProto         TableFamily
}

// Set represents a named nftables set within a table.
//
// Size bounds the maximum entry count of a dynamic set (0 = unset).
// Timeout holds the default set-level entry timeout in seconds (0 = unset).
//
// RawIntervals marks a SetFlagInterval set whose Elements are already
// pre-expanded half-open boundary markers (such as CoPP's neighbor sets,
// where a top-of-space range carries no closing IntervalEnd element) rather
// than operator-configured CIDR strings or host addresses.
//
// GroupName records the policy group name (without leading @) when the set was
// synthesized from a policy group reference, so diagnostics such as
// firewall-set-overlap can name the group directly. Empty for non-group sets.
type Set struct {
	Name         string
	Type         SetType
	Flags        SetFlags
	Size         uint32
	Timeout      uint32
	RawIntervals bool
	GroupName    string
	Elements     []SetElement
	PairElements []SetElementPair
}

// IntervalOverlap records two elements of a flags-interval address set whose
// address ranges intersect. When Contained is true, Wider fully includes
// Narrower so removing Narrower preserves the exact address union. When
// Contained is false (partial overlap in the middle), neither element can be
// deleted without dropping addresses, and ReplacementCIDRs lists the minimal
// canonical CIDR prefixes covering their union.
type IntervalOverlap struct {
	Wider            string
	Narrower         string
	Contained        bool
	ReplacementCIDRs []string
}

// setAddrInterval holds the inclusive address bounds and operator-written text
// of one IPv4 or IPv6 set element for overlap detection.
type setAddrInterval struct {
	first netip.Addr
	last  netip.Addr
	raw   string
}

// Validate checks that the set has a valid name, a non-zero element type,
// mutually compatible nftables flags, and valid elements for its type and flags.
func (s Set) Validate() error {
	if err := ValidateName(s.Name); err != nil {
		return fmt.Errorf("firewall: set: %w", err)
	}
	if s.Type == 0 {
		return fmt.Errorf("firewall: set %q: type required", s.Name)
	}
	if err := s.validateFlags(); err != nil {
		return err
	}
	return s.validateElements()
}

func (s Set) validateFlags() error {
	var tb textbuf.Buffer
	if s.Flags&SetFlagConstant != 0 {
		if s.Flags&SetFlagDynamic != 0 {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" combines flags-constant and flags-dynamic").String(),
				"A constant set cannot be modified after creation, so nftables rejects combining flags-constant with flags-dynamic.",
				tb.Reset().Str("remove flags-constant; or flags-dynamic; from set ").Str(s.Name).String(),
			)
		}
		if s.Flags&SetFlagExternal != 0 {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" combines flags-constant and flags-external").String(),
				"An external set is populated out-of-band after creation, so it cannot carry flags-constant.",
				tb.Reset().Str("remove flags-constant; from external set ").Str(s.Name).String(),
			)
		}
		if s.Flags&SetFlagTimeout != 0 {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" combines flags-constant and flags-timeout").String(),
				"A constant set cannot expire elements after creation, so nftables rejects combining flags-constant with flags-timeout.",
				tb.Reset().Str("remove flags-constant; or flags-timeout; from set ").Str(s.Name).String(),
			)
		}
		if s.Type == SetTypeIPv4Pair {
			return opererr.New(
				tb.Reset().Str("concatenated pair set ").Quoted(s.Name).Str(" cannot carry flags-constant").String(),
				"Concatenated interval (PIPAPO) sets must not set SetFlagConstant.",
				tb.Reset().Str("remove flags-constant; from concatenated set ").Str(s.Name).String(),
			)
		}
		if s.Type == SetTypeIPv6Pair {
			return opererr.New(
				tb.Reset().Str("concatenated pair set ").Quoted(s.Name).Str(" cannot carry flags-constant").String(),
				"Concatenated interval (PIPAPO) sets must not set SetFlagConstant.",
				tb.Reset().Str("remove flags-constant; from concatenated set ").Str(s.Name).String(),
			)
		}
	}
	if s.Flags&SetFlagDynamic != 0 {
		if s.Flags&SetFlagExternal != 0 {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" combines flags-dynamic and flags-external").String(),
				"A set is either packet-learned (dynamic) or externally populated (external), never both.",
				tb.Reset().Str("choose either dynamic or external for set ").Str(s.Name).String(),
			)
		}
	}
	if s.Flags&SetFlagExternal == 0 {
		if s.Size > DynamicSizeMax {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" size ").Uint(uint64(s.Size)).Str(" exceeds maximum ").Uint(uint64(DynamicSizeMax)).String(),
				"A dynamic firewall set holds between 1 and 65536 entries.",
				tb.Reset().Str("set size between 1 and ").Uint(uint64(DynamicSizeMax)).Str(" for set ").Str(s.Name).String(),
			)
		}
	}
	if s.Timeout > 0 {
		if s.Flags&SetFlagTimeout == 0 {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" sets timeout ").Uint(uint64(s.Timeout)).Str("s without flags-timeout").String(),
				"Set-level timeouts require flags-timeout on the set.",
				tb.Reset().Str("enable flags-timeout on set ").Str(s.Name).String(),
			)
		}
		if s.Flags&SetFlagExternal == 0 {
			if s.Timeout > DynamicTimeoutMax {
				return opererr.New(
					tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" timeout ").Uint(uint64(s.Timeout)).Str("s exceeds maximum ").Uint(uint64(DynamicTimeoutMax)).Str("s").String(),
					"A dynamic firewall set timeout must be between 1 and 86400 seconds.",
					tb.Reset().Str("set timeout between 1 and ").Uint(uint64(DynamicTimeoutMax)).Str(" for set ").Str(s.Name).String(),
				)
			}
		}
	}
	if s.Flags&SetFlagDynamic != 0 && s.GroupName != "" {
		if s.Size < DynamicSizeMin {
			return opererr.New(
				tb.Reset().Str("dynamic firewall set ").Quoted(s.Name).Str(" requires size between 1 and 65536").String(),
				"Dynamic policy address-group sets must declare a bounded capacity.",
				tb.Reset().Str("set policy address-group ").Str(s.GroupName).Str(" dynamic size 4096").String(),
			)
		}
		if s.Flags&SetFlagTimeout != 0 && s.Timeout < DynamicTimeoutMin {
			return opererr.New(
				tb.Reset().Str("dynamic firewall set ").Quoted(s.Name).Str(" requires timeout between 1 and 86400 seconds").String(),
				"Dynamic policy address-group sets must declare a sliding expiry timeout.",
				tb.Reset().Str("set policy address-group ").Str(s.GroupName).Str(" dynamic timeout 60").String(),
			)
		}
	}
	return nil
}

func (s Set) validateElements() error {
	var tb textbuf.Buffer
	isPairType := s.Type == SetTypeIPv4Pair || s.Type == SetTypeIPv6Pair
	if !isPairType {
		if len(s.PairElements) > 0 {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" carries pair elements with non-pair type ").Str(s.Type.String()).String(),
				"PairElements are valid only on ipv4_addr . ipv4_addr or ipv6_addr . ipv6_addr sets.",
				tb.Reset().Str("use SetTypeIPv4Pair or SetTypeIPv6Pair for set ").Str(s.Name).String(),
			)
		}
	}
	if isPairType {
		return s.validatePairElements()
	}

	for _, elem := range s.Elements {
		if elem.Timeout > 0 {
			if s.Flags&SetFlagTimeout == 0 {
				return opererr.New(
					tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" element ").Quoted(elem.Value).Str(" sets timeout ").Uint(uint64(elem.Timeout)).Str("s without flags-timeout").String(),
					"Per-element timeouts require flags-timeout on the set; without it nftables cannot track element expiry.",
					tb.Reset().Str("add flags-timeout; to set ").Str(s.Name).Str(", or remove timeout from element ").Str(elem.Value).String(),
				)
			}
		}
		if elem.IntervalEnd {
			if s.Flags&SetFlagInterval == 0 {
				return opererr.New(
					tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" element ").Quoted(elem.Value).Str(" sets interval-end without flags-interval").String(),
					"Interval end markers require an interval set in nftables.",
					tb.Reset().Str("add flags-interval; to set ").Str(s.Name).String(),
				)
			}
		}
	}

	if s.Type == SetTypeIfname {
		return s.validateIfnameElements()
	}

	// Only IPv4 and IPv6 sets validate IP address, CIDR, and interval semantics;
	// other set types (and unknown set types diagnosed later by validateMatch) are
	// handled outside address-element validation.
	if s.Type != SetTypeIPv4 && s.Type != SetTypeIPv6 {
		return nil
	}
	if s.RawIntervals {
		return s.validatePreExpandedAddressElements()
	}
	if hasIntervalEnd(s.Elements) {
		return s.validatePreExpandedAddressElements()
	}
	return s.validateAddressElements()
}

func (s Set) validatePairElements() error {
	var tb textbuf.Buffer
	if len(s.Elements) > 0 {
		return opererr.New(
			tb.Reset().Str("concatenated pair set ").Quoted(s.Name).Str(" carries unary Elements").String(),
			"Address-pair sets must store correlated (source, destination) tuples in PairElements.",
			tb.Reset().Str("populate PairElements on set ").Str(s.Name).String(),
		)
	}
	wantV4 := s.Type == SetTypeIPv4Pair
	for i, pair := range s.PairElements {
		if !pair.Src.IsValid() {
			return opererr.New(
				tb.Reset().Str("concatenated pair set ").Quoted(s.Name).Str(" element #").Int(int64(i)).Str(" has an invalid source prefix").String(),
				"Every pair element requires valid source and destination CIDR prefixes.",
				tb.Reset().Str("provide a valid source prefix in set ").Str(s.Name).String(),
			)
		}
		if !pair.Dst.IsValid() {
			return opererr.New(
				tb.Reset().Str("concatenated pair set ").Quoted(s.Name).Str(" element #").Int(int64(i)).Str(" has an invalid destination prefix").String(),
				"Every pair element requires valid source and destination CIDR prefixes.",
				tb.Reset().Str("provide a valid destination prefix in set ").Str(s.Name).String(),
			)
		}
		if pair.Src.Addr().Is4In6() {
			return opererr.New(
				tb.Reset().Str("concatenated pair set ").Quoted(s.Name).Str(" element #").Int(int64(i)).Str(" uses an IPv4-mapped IPv6 source address").String(),
				"Pair elements must use native IPv4 or IPv6 prefixes.",
				tb.Reset().Str("replace IPv4-mapped IPv6 addresses in set ").Str(s.Name).String(),
			)
		}
		if pair.Dst.Addr().Is4In6() {
			return opererr.New(
				tb.Reset().Str("concatenated pair set ").Quoted(s.Name).Str(" element #").Int(int64(i)).Str(" uses an IPv4-mapped IPv6 destination address").String(),
				"Pair elements must use native IPv4 or IPv6 prefixes.",
				tb.Reset().Str("replace IPv4-mapped IPv6 addresses in set ").Str(s.Name).String(),
			)
		}
		if pair.Src.Addr().Is4() != pair.Dst.Addr().Is4() {
			return opererr.New(
				tb.Reset().Str("concatenated pair set ").Quoted(s.Name).Str(" element #").Int(int64(i)).Str(" mixes IPv4 and IPv6").String(),
				"Both source and destination in one pair must share the same IP family.",
				tb.Reset().Str("align source and destination families in set ").Str(s.Name).String(),
			)
		}
		if pair.Src.Addr().Is4() != wantV4 {
			return opererr.New(
				tb.Reset().Str("concatenated pair set ").Quoted(s.Name).Str(" element #").Int(int64(i)).
					Str(" does not match set type ").Str(s.Type.String()).String(),
				"Every pair element must match the set's IP address family.",
				tb.Reset().Str("separate IPv4 and IPv6 pairs into matching sets for ").Str(s.Name).String(),
			)
		}
	}
	return s.validateNoNestedPairElements()
}

// validateNoNestedPairElements refuses duplicate or nested (source, destination)
// CIDR pairs in one concatenated set. Linux nft_pipapo_insert rejects a pair
// that duplicates or sits inside another pair (EEXIST / ENOTEMPTY).
func (s Set) validateNoNestedPairElements() error {
	if len(s.PairElements) < 2 {
		return nil
	}
	sorted := make([]SetElementPair, len(s.PairElements))
	for i, p := range s.PairElements {
		sorted[i] = SetElementPair{
			Src: p.Src.Masked(),
			Dst: p.Dst.Masked(),
		}
	}
	slices.SortFunc(sorted, compareSetElementPair)
	for i := range sorted {
		outer := sorted[i]
		for j := i + 1; j < len(sorted); j++ {
			inner := sorted[j]
			if !prefixContains(outer.Src, inner.Src) {
				break
			}
			if prefixContains(outer.Dst, inner.Dst) {
				return s.nestedPairElementError(outer, inner)
			}
		}
	}
	return nil
}

func (s Set) nestedPairElementError(outer, inner SetElementPair) error {
	var tb textbuf.Buffer
	relation := " sits inside ("
	if outer.Src == inner.Src {
		if outer.Dst == inner.Dst {
			relation = " duplicates ("
		}
	}
	problem := tb.Str("concatenated pair set ").Quoted(s.Name).Str(" pair (").
		Prefix(inner.Src).Str(" -> ").Prefix(inner.Dst).Byte(')').
		Str(relation).
		Prefix(outer.Src).Str(" -> ").Prefix(outer.Dst).Byte(')').String()
	why := "Linux kernel concatenated interval sets reject a pair that duplicates or sits inside another pair in the same set."
	var fix string
	if s.GroupName == "" {
		fix = tb.Reset().Str("remove the nested pair (").Prefix(inner.Src).Str(" -> ").Prefix(inner.Dst).
			Str(") from set ").Str(s.Name).String()
	} else {
		fix = tb.Reset().Str("remove the nested pair (").Prefix(inner.Src).Str(" -> ").Prefix(inner.Dst).
			Str(") from policy address-pair-group ").Str(s.GroupName).String()
	}
	return opererr.New(problem, why, fix)
}

func prefixContains(outer, inner netip.Prefix) bool {
	if outer.Bits() > inner.Bits() {
		return false
	}
	return outer.Overlaps(inner)
}

func (s Set) validateIfnameElements() error {
	var tb textbuf.Buffer
	if s.Flags&SetFlagInterval != 0 {
		return opererr.New(
			tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" combines type ifname with flags-interval").String(),
			"Interface name sets match exact Linux interface names in a hash set and do not support interval ranges.",
			tb.Reset().Str("remove flags-interval; from set ").Str(s.Name).String(),
		)
	}
	for _, elem := range s.Elements {
		if elem.Value == "" {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" contains an empty interface name element").String(),
				"Every element of an ifname set must name a Linux network interface (1-15 bytes).",
				tb.Reset().Str("remove the empty element from set ").Str(s.Name).String(),
			)
		}
		if len(elem.Value) > ifaceNameMaxLen {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" element ").Quoted(elem.Value).Str(" exceeds the 15-byte Linux IFNAMSIZ limit").String(),
				"Linux interface names are at most 15 bytes plus NUL (IFNAMSIZ=16), so longer names would be truncated in nftables.",
				tb.Reset().Str("replace element ").Str(elem.Value).Str(" in set ").Str(s.Name).Str(" with a valid Linux interface name (at most 15 bytes)").String(),
			)
		}
		if strings.IndexByte(elem.Value, 0) >= 0 {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" element ").Quoted(elem.Value).Str(" contains a NUL byte").String(),
				"Linux interface names cannot contain NUL bytes.",
				tb.Reset().Str("remove the invalid interface name from set ").Str(s.Name).String(),
			)
		}
		if strings.ContainsRune(elem.Value, '*') {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" element ").Quoted(elem.Value).Str(" contains a '*' wildcard").String(),
				"Named ifname sets lower to exact 16-byte nftables hash lookups, so '*' is matched literally rather than as a prefix wildcard.",
				tb.Reset().Str("list exact interface names in set ").Str(s.Name).Str(", or match a prefix wildcard directly on the term with input-interface ").Str(elem.Value).String(),
			)
		}
	}
	return nil
}

func (s Set) validatePreExpandedAddressElements() error {
	for _, elem := range s.Elements {
		addr, err := netip.ParseAddr(elem.Value)
		if err != nil {
			return s.invalidAddrError(elem.Value, err)
		}
		if err := s.validateAddrFamily(elem.Value, addr); err != nil {
			return err
		}
	}
	return nil
}

func (s Set) validateAddressElements() error {
	isInterval := s.Flags&SetFlagInterval != 0
	for _, elem := range s.Elements {
		if strings.Contains(elem.Value, "/") {
			if _, err := s.validateCIDRElement(elem.Value, isInterval); err != nil {
				return err
			}
			continue
		}
		addr, err := netip.ParseAddr(elem.Value)
		if err != nil {
			return s.invalidAddrError(elem.Value, err)
		}
		if err := s.validateAddrFamily(elem.Value, addr); err != nil {
			return err
		}
	}
	return nil
}

func (s Set) validateCIDRElement(value string, isInterval bool) (setAddrInterval, error) {
	var tb textbuf.Buffer
	p, err := netip.ParsePrefix(value)
	if err != nil {
		family := s.addressFamilyName()
		return setAddrInterval{}, opererr.Wrap(
			err,
			tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" element ").Quoted(value).Str(" is not a valid CIDR prefix").String(),
			tb.Reset().Str("Set ").Quoted(s.Name).Str(" has type ").Str(s.Type.String()).Str(" and requires valid ").Str(family).Str(" prefixes.").String(),
			tb.Reset().Str("replace element ").Str(value).Str(" in set ").Str(s.Name).Str(" with a valid ").Str(family).Str(" CIDR prefix").String(),
		)
	}
	if err := s.validateAddrFamily(value, p.Addr()); err != nil {
		return setAddrInterval{}, err
	}
	if !isInterval {
		return setAddrInterval{}, opererr.New(
			tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" element ").Quoted(value).Str(" is a CIDR prefix but set lacks flags-interval").String(),
			"Without flags-interval, nftables matches only single addresses and cannot hold CIDR prefix ranges.",
			tb.Reset().Str("add flags-interval; to set ").Str(s.Name).Str(", or replace element ").Str(value).Str(" with a bare host address").String(),
		)
	}
	network := p.Masked()
	if p != network {
		netStr := network.String()
		return setAddrInterval{}, opererr.New(
			tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" element ").Quoted(value).Str(" has host bits set").String(),
			tb.Reset().Str("This prefix matches network ").Str(netStr).Str("; write its canonical network address explicitly.").String(),
			tb.Reset().Str("element ").Str(netStr).String(),
		)
	}
	return setAddrInterval{
		first: network.Addr(),
		last:  lastPrefixAddr(network),
		raw:   value,
	}, nil
}

const (
	familyNameIPv4 = "IPv4"
	familyNameIPv6 = "IPv6"
)

func (s Set) addressFamilyName() string {
	if s.Type == SetTypeIPv4 {
		return familyNameIPv4
	}
	return familyNameIPv6
}

func (s Set) invalidAddrError(value string, cause error) error {
	var tb textbuf.Buffer
	family := s.addressFamilyName()
	return opererr.Wrap(
		cause,
		tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" element ").Quoted(value).Str(" is not a valid ").Str(family).Str(" address").String(),
		tb.Reset().Str("Set ").Quoted(s.Name).Str(" has type ").Str(s.Type.String()).Str(" and requires valid ").Str(family).Str(" elements.").String(),
		tb.Reset().Str("replace element ").Str(value).Str(" in set ").Str(s.Name).Str(" with a valid ").Str(family).Str(" address").String(),
	)
}

func (s Set) validateAddrFamily(value string, addr netip.Addr) error {
	var tb textbuf.Buffer
	if addr.Zone() != "" {
		return opererr.New(
			tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" element ").Quoted(value).Str(" includes an IPv6 zone identifier").String(),
			"nftables address sets store raw network addresses and cannot match scoped zone identifiers.",
			tb.Reset().Str("remove the zone suffix from element ").Str(value).Str(" in set ").Str(s.Name).String(),
		)
	}
	if s.Type == SetTypeIPv4 {
		if !addr.Is4() {
			return opererr.New(
				tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" (type ipv4) element ").Quoted(value).Str(" is not an IPv4 address").String(),
				"An ipv4 set stores 4-byte IPv4 addresses and cannot hold IPv6 or IPv4-mapped IPv6 addresses.",
				tb.Reset().Str("use an IPv4 address in set ").Str(s.Name).Str(", or move ").Str(value).Str(" to a type ipv6 set").String(),
			)
		}
		return nil
	}
	if !addr.Is6() {
		return opererr.New(
			tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" (type ipv6) element ").Quoted(value).Str(" is not an IPv6 address").String(),
			"An ipv6 set stores 16-byte IPv6 addresses and cannot hold IPv4 addresses.",
			tb.Reset().Str("use an IPv6 address in set ").Str(s.Name).Str(", or move ").Str(value).Str(" to a type ipv4 set").String(),
		)
	}
	if addr.Is4In6() {
		return opererr.New(
			tb.Reset().Str("firewall set ").Quoted(s.Name).Str(" (type ipv6) element ").Quoted(value).Str(" is an IPv4-mapped IPv6 address").String(),
			"An ipv6 set requires native IPv6 addresses rather than IPv4-mapped IPv6 notation.",
			tb.Reset().Str("use a native IPv6 address in set ").Str(s.Name).Str(", or move ").Str(value).Str(" to a type ipv4 set").String(),
		)
	}
	return nil
}

// OverlappingIntervals returns every overlapping element pair in an operator
// flags-interval IPv4 or IPv6 set, in deterministic sorted order. The kernel
// backend coalesces these into non-overlapping half-open intervals, and
// `ze doctor` reports them as warnings so operators can clean up redundant
// prefixes. Non-interval sets, pre-expanded interval sets, and sets with fewer
// than two valid elements return nil.
func (s Set) OverlappingIntervals() []IntervalOverlap {
	if s.Type != SetTypeIPv4 {
		if s.Type != SetTypeIPv6 {
			return nil
		}
	}
	if s.Flags&SetFlagInterval == 0 {
		return nil
	}
	if s.RawIntervals {
		return nil
	}
	if hasIntervalEnd(s.Elements) {
		return nil
	}
	if len(s.Elements) < 2 {
		return nil
	}
	intervals := make([]setAddrInterval, 0, len(s.Elements))
	for _, elem := range s.Elements {
		if strings.Contains(elem.Value, "/") {
			iv, err := s.validateCIDRElement(elem.Value, true)
			if err != nil {
				continue
			}
			intervals = append(intervals, iv)
			continue
		}
		addr, err := netip.ParseAddr(elem.Value)
		if err != nil {
			continue
		}
		if err := s.validateAddrFamily(elem.Value, addr); err != nil {
			continue
		}
		intervals = append(intervals, setAddrInterval{first: addr, last: addr, raw: elem.Value})
	}
	return detectOverlappingIntervals(intervals)
}

// detectOverlappingIntervals finds all overlapping pairs among inclusive
// address spans. Fully contained overlaps set Contained=true (safe to delete
// Narrower); partial overlaps set Contained=false and populate
// ReplacementCIDRs with the minimal canonical CIDR decomposition of their union.
func detectOverlappingIntervals(intervals []setAddrInterval) []IntervalOverlap {
	if len(intervals) < 2 {
		return nil
	}
	// Sort by start ascending, then end descending so a broader prefix precedes
	// any narrower prefix or host sharing its start address.
	slices.SortFunc(intervals, func(a, b setAddrInterval) int {
		if cmp := a.first.Compare(b.first); cmp != 0 {
			return cmp
		}
		if cmp := b.last.Compare(a.last); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.raw, b.raw)
	})
	var overlaps []IntervalOverlap
	active := intervals[0]
	for _, curr := range intervals[1:] {
		if curr.first.Compare(active.last) <= 0 {
			if curr.last.Compare(active.last) <= 0 {
				overlaps = append(overlaps, IntervalOverlap{
					Wider:     active.raw,
					Narrower:  curr.raw,
					Contained: true,
				})
				continue
			}
			repl := DecomposeRangeToCIDRs(active.first, curr.last)
			replStrs := make([]string, len(repl))
			for i, p := range repl {
				replStrs[i] = p.String()
			}
			overlaps = append(overlaps, IntervalOverlap{
				Wider:            active.raw,
				Narrower:         curr.raw,
				Contained:        false,
				ReplacementCIDRs: replStrs,
			})
			active = curr
			continue
		}
		active = curr
	}
	return overlaps
}

// DecomposeRangeToCIDRs decomposes an inclusive [lo, hi] IPv4 or IPv6 address
// range into the minimal sorted list of canonical non-overlapping CIDR prefixes.
func DecomposeRangeToCIDRs(lo, hi netip.Addr) []netip.Prefix {
	if !lo.IsValid() {
		return nil
	}
	if !hi.IsValid() {
		return nil
	}
	if lo.Compare(hi) > 0 {
		return nil
	}
	if lo.Is4() {
		lb := lo.As4()
		hb := hi.As4()
		return decomposeIPv4Range(binary.BigEndian.Uint32(lb[:]), binary.BigEndian.Uint32(hb[:]))
	}
	return decomposeIPv6Range(lo, hi)
}

func decomposeIPv4Range(lo, hi uint32) []netip.Prefix {
	var out []netip.Prefix
	cur := lo
	for {
		maxHostBits := bits.TrailingZeros32(cur)
		for maxHostBits > 0 {
			end := uint64(cur) + (uint64(1) << maxHostBits) - 1
			if end <= uint64(hi) {
				break
			}
			maxHostBits--
		}
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], cur)
		out = append(out, netip.PrefixFrom(netip.AddrFrom4(b), 32-maxHostBits))
		end := uint64(cur) + (uint64(1) << maxHostBits) - 1
		if end >= uint64(hi) {
			break
		}
		cur = uint32(end + 1)
	}
	return out
}

func decomposeIPv6Range(loAddr, hiAddr netip.Addr) []netip.Prefix {
	lb := loAddr.As16()
	hb := hiAddr.As16()
	curHi := binary.BigEndian.Uint64(lb[:8])
	curLo := binary.BigEndian.Uint64(lb[8:])
	endHi := binary.BigEndian.Uint64(hb[:8])
	endLo := binary.BigEndian.Uint64(hb[8:])

	var out []netip.Prefix
	for {
		maxHostBits := ipv6TrailingZeros(curHi, curLo)
		for maxHostBits > 0 {
			bHi, bLo := ipv6BlockEnd(curHi, curLo, maxHostBits)
			if ipv6LessOrEqual(bHi, bLo, endHi, endLo) {
				break
			}
			maxHostBits--
		}
		var b [16]byte
		binary.BigEndian.PutUint64(b[:8], curHi)
		binary.BigEndian.PutUint64(b[8:], curLo)
		out = append(out, netip.PrefixFrom(netip.AddrFrom16(b), 128-maxHostBits))

		bHi, bLo := ipv6BlockEnd(curHi, curLo, maxHostBits)
		if bHi == endHi && bLo == endLo {
			break
		}
		if bLo == ^uint64(0) {
			curHi = bHi + 1
			curLo = 0
		} else {
			curHi = bHi
			curLo = bLo + 1
		}
	}
	return out
}

func ipv6TrailingZeros(hi, lo uint64) int {
	if lo != 0 {
		return bits.TrailingZeros64(lo)
	}
	return 64 + bits.TrailingZeros64(hi)
}

func ipv6BlockEnd(curHi, curLo uint64, hostBits int) (uint64, uint64) {
	if hostBits == 0 {
		return curHi, curLo
	}
	if hostBits == 128 {
		return ^uint64(0), ^uint64(0)
	}
	if hostBits >= 64 {
		maskHi := (uint64(1) << (hostBits - 64)) - 1
		return curHi | maskHi, ^uint64(0)
	}
	maskLo := (uint64(1) << hostBits) - 1
	return curHi, curLo | maskLo
}

func ipv6LessOrEqual(aHi, aLo, bHi, bLo uint64) bool {
	if aHi != bHi {
		return aHi < bHi
	}
	return aLo <= bLo
}

func hasIntervalEnd(elems []SetElement) bool {
	return slices.ContainsFunc(elems, func(e SetElement) bool {
		return e.IntervalEnd
	})
}

func lastPrefixAddr(p netip.Prefix) netip.Addr {
	p = p.Masked()
	if p.Addr().Is4() {
		b := p.Addr().As4()
		for bit := p.Bits(); bit < 32; bit++ {
			b[bit/8] |= 0x80 >> (bit % 8)
		}
		return netip.AddrFrom4(b)
	}
	b := p.Addr().As16()
	for bit := p.Bits(); bit < 128; bit++ {
		b[bit/8] |= 0x80 >> (bit % 8)
	}
	return netip.AddrFrom16(b)
}

// Flowtable represents an nftables flowtable for hardware offload.
type Flowtable struct {
	Name     string
	Hook     ChainHook
	Priority int32
	Devices  []string
}

// Validate checks that the flowtable has a valid name and hook.
func (f Flowtable) Validate() error {
	if err := ValidateName(f.Name); err != nil {
		return fmt.Errorf("firewall: flowtable: %w", err)
	}
	if !f.Hook.Valid() {
		return fmt.Errorf("firewall: flowtable %q: hook required", f.Name)
	}
	return nil
}

// CtHelper declares an nftables conntrack helper object: the named object a
// SetCtHelper action assigns. Helper is the name the kernel helper registered
// (nf_ct_helper_init in net/netfilter/nf_conntrack_*.c), which is not always
// the operator's name for it (h323 registers "RAS" and "Q.931"). The object
// carries no address family of its own: the kernel takes the table's family,
// and an inet object resolves the IPv4 and the IPv6 helper
// (nft_ct_helper_obj_init, net/netfilter/nft_ct.c).
type CtHelper struct {
	Name     string
	Helper   string
	Protocol string // "tcp" or "udp", the transport the kernel helper registered
}

// Validate checks that the object has a valid name, a kernel helper name and
// a transport the kernel helper can register for.
func (h CtHelper) Validate() error {
	if err := ValidateName(h.Name); err != nil {
		return fmt.Errorf("firewall: ct helper: %w", err)
	}
	if h.Helper == "" {
		return fmt.Errorf("firewall: ct helper %q: kernel helper name required", h.Name)
	}
	if h.Protocol != "tcp" && h.Protocol != "udp" {
		return fmt.Errorf("firewall: ct helper %q: protocol must be tcp or udp (got %q)", h.Name, h.Protocol)
	}
	return nil
}

// ChainCounters holds per-term counter values for a chain.
type ChainCounters struct {
	Chain string
	Terms []TermCounter
}

// TermCounter holds packet and byte counts for a single term.
type TermCounter struct {
	Name    string
	Packets uint64
	Bytes   uint64
}
