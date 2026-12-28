// Design: docs/architecture/firewall/README.md -- nftables expression lowering
// Related: readback_linux.go -- inverse direction (kernel -> ze model)
//
// Register allocation. nftables packet evaluation holds a 16-register
// file that each expression writes to then reads from, in sequence,
// within one rule. The helpers below use registers as follows:
//
//   r1: scratch -- every match (payload/meta + cmp) writes and reads r1
//       in the same expression block; the value does not outlive the
//       block. Also used by set-mark/NAT/TProxy action blocks to carry the
//       address or mark value to the Meta / NAT / Masq / TProxy expression
//       that follows.
//
// Matches and actions are translated through lowerMatch and lowerAction.
//   r2: NAT/TProxy port scratch -- written by an Immediate immediately before
//       the consuming NAT/TProxy expression, so it never outlives the action
//       block. Set-mark / set-conn-mark masked paths fold the value
//       into the single Bitwise step and do not need r2.
//   r3: NAT port-range upper bound -- written by an Immediate in the
//       same block as the NAT that consumes it.
//
// The sequential "write-then-read" discipline means two action blocks
// can reuse r2 / r3 without clobbering each other, because every block
// writes the register it needs just before reading. Adding a new helper
// that reads a register it did not itself write is the only way to
// introduce a real conflict; that pattern is forbidden.

//go:build linux

package firewallnft

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/policygroup"
)

var (
	errKernelTableFamilyIsUnspecified               = errors.New("kernel table family is unspecified")
	errEmptyPortRanges                              = errors.New("empty port ranges")
	errMultiRangePortMatchRequiresA                 = errors.New("multi-range port match requires a table context")
	errMultiPrefixAddressMatchRequiresA             = errors.New("multi-prefix address match requires a table context")
	errInterfaceNameMustNotBeEmpty                  = errors.New("interface name must not be empty")
	errLimitRateDimensionUnsetParseratespecBypassed = errors.New("limit-rate dimension unset (parseRateSpec bypassed?)")
	errTcpMssSetValueMustBe                         = errors.New("tcp-mss: value must be 1-65535, got 0")
	errNatAddressRangeMixedIpv4Ipv6                 = errors.New("NAT address range: mixed IPv4/IPv6 bounds")
	errNatPortRangeRequiresALower                   = errors.New("NAT port range requires a lower bound")
	errInvalidNatAddress                            = errors.New("invalid NAT address")
	errTtlBelowFloorIsZero                          = errors.New("ttl-below floor is 0, which no TTL can be below")
	errHopLimitBelowFloorIsZero                     = errors.New("hop-limit-below floor is 0, which no hop limit can be below")
	errIcmpQuotedTcpPortNamesNoSide                 = errors.New("icmp-quoted-tcp-port names no side")
	errIcmpQuotedTcpPortIsZero                      = errors.New("icmp-quoted-tcp-port is 0, which no TCP session carries")
	errIcmpQuotedDestinationNamesNoIPv4Address      = errors.New("icmp-quoted-destination names no IPv4 address")
	errArpOperationNamesNoOpcode                    = errors.New("arp-operation names no opcode")
	errArpSenderAddressNamesNoIPv4Address           = errors.New("arp-sender-address names no IPv4 address")
	errNdTargetAddressNamesNoIPv6Address            = errors.New("nd-target-address names no IPv6 address")
	errTProxyPortMustBeNonZero                      = errors.New("tproxy: to-port must be 1-65535, got 0")
	errMultiFIBTypeMatchRequiresA                   = errors.New("multi-type fib match requires a table context")
	errFIBMatchSideUnspecified                      = errors.New("fib match names no address side")
	errFIBMatchEmptyTypes                           = errors.New("fib match names no route type")
	errFIBMatchUnknownTypes                         = errors.New("fib match names an unknown route type")
	errCtZoneMustBeNonZero                          = errors.New("ct zone must be non-zero")
	errCtZoneBothDirectionUnsupported               = errors.New("ct zone direction both is not supported by nftables ct direction encoding")
	errNetworkInstanceSetRequiresCtx                = errors.New("network-instance interface set requires a table context")
	errRuleSplittingMatchRequiresTerm               = errors.New("rule-splitting input-interface match requires lowerTerm")
)

const (
	vrfKind                = "vrf"
	defaultNetworkInstance = "default"
	ifaceNameMaxLen        = 15
)

// lowerFamily converts a ze TableFamily to nftables.TableFamily.
// Unknown values reject rather than coerce to a default: silently
// programming a different family than the operator asked for would
// violate rules/exact-or-reject.md.
func lowerFamily(f firewall.TableFamily) (nftables.TableFamily, error) {
	switch f {
	case firewall.FamilyInet:
		return nftables.TableFamilyINet, nil
	case firewall.FamilyIP:
		return nftables.TableFamilyIPv4, nil
	case firewall.FamilyIP6:
		return nftables.TableFamilyIPv6, nil
	case firewall.FamilyARP:
		return nftables.TableFamilyARP, nil
	case firewall.FamilyBridge:
		return nftables.TableFamilyBridge, nil
	case firewall.FamilyNetdev:
		return nftables.TableFamilyNetdev, nil
	default:
		// Apply accepts unvalidated owner tables; reject unknown families.
		return 0, fmt.Errorf("unknown table family %q", f)
	}
}

// raiseFamily converts nftables.TableFamily to ze TableFamily. Unknown values
// return an error so readback surfaces kernel state it cannot represent instead
// of misattributing the table family.
func raiseFamily(f nftables.TableFamily) (firewall.TableFamily, error) {
	switch f {
	case nftables.TableFamilyINet:
		return firewall.FamilyInet, nil
	case nftables.TableFamilyIPv4:
		return firewall.FamilyIP, nil
	case nftables.TableFamilyIPv6:
		return firewall.FamilyIP6, nil
	case nftables.TableFamilyARP:
		return firewall.FamilyARP, nil
	case nftables.TableFamilyBridge:
		return firewall.FamilyBridge, nil
	case nftables.TableFamilyNetdev:
		return firewall.FamilyNetdev, nil
	case nftables.TableFamilyUnspecified:
		return 0, errKernelTableFamilyIsUnspecified
	default:
		// Kernel families are open; reject values the model cannot represent.
		return 0, fmt.Errorf("unknown kernel table family %d", f)
	}
}

// The arp family numbers its hooks in its own space (include/uapi/linux/
// netfilter_arp.h), which x/sys/unix does not export. NF_ARP_IN is 0, the
// number NF_INET_PRE_ROUTING carries, and NF_ARP_OUT is 1, the number
// NF_INET_LOCAL_IN carries, so an inet hook number handed to an arp chain
// names a different hook or none.
const (
	nfARPIn  nftables.ChainHook = 0
	nfARPOut nftables.ChainHook = 1
)

// nftRtXFRM is NFT_RT_XFRM of enum nft_rt_keys (include/uapi/linux/netfilter/
// nf_tables.h: CLASSID, NEXTHOP4, NEXTHOP6, TCPMSS, XFRM), which neither
// golang.org/x/sys/unix nor google/nftables names. nft_rt_get_eval stores one byte,
// 1 when the packet's dst is an XFRM bundle (`rt ipsec exists`).
const nftRtXFRM expr.RtKey = 4

// nftMetaIIFKIND is NFT_META_IIFKIND of enum nft_meta_keys (include/uapi/linux/
// netfilter/nf_tables.h), 26, one before OIFKIND. golang.org/x/sys/unix and
// google/nftables stop at PRANDOM, 24. nft_meta_get_eval stores the kind of the input
// device NUL-padded to IFNAMSIZ bytes, and ends the rule with no match when the
// packet has no input device or the device has no kind (`meta iifkind`).
const nftMetaIIFKIND expr.MetaKey = 26

// nftMetaSDIFNAME is NFT_META_SDIFNAME of enum nft_meta_keys (include/uapi/linux/
// netfilter/nf_tables.h), 34, one after NFT_META_SDIF (33). Neither
// golang.org/x/sys/unix nor google/nftables defines it. For packets arriving on
// a VRF-enslaved interface, vrf_l3_rcv switches skb->dev to the VRF master
// (iifname) and preserves the original enslaved device name in sdifname
// (NUL-padded to IFNAMSIZ bytes).
const nftMetaSDIFNAME expr.MetaKey = 34

// lowerDestinationLocalMatch lowers firewall.MatchDestinationLocal to nftables
// `fib daddr type local`: a fib lookup of the destination address that stores
// its route type, compared with RTN_LOCAL. nft_fib_eval stores the type as a
// host-order u32, so the comparison data is host order too. No interface flag
// is set, so the kernel accepts the lookup at every hook of the ip, ip6 and
// inet families (nft_fib_validate).
func lowerDestinationLocalMatch() []expr.Any {
	return []expr.Any{
		&expr.Fib{Register: 1, FlagDADDR: true, ResultADDRTYPE: true},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: binaryutil.NativeEndian.PutUint32(unix.RTN_LOCAL)},
	}
}

type fibTypeRTN struct {
	bit firewall.FIBTypeMask
	rtn uint32
}

// fibTypeRTNOrder maps every firewall.FIBTypeMask bit to its Linux RTN_* value
// in canonical order so single-type compares and multi-type anonymous sets emit
// deterministic 4-byte host-order uint32 keys.
var fibTypeRTNOrder = []fibTypeRTN{
	{firewall.FIBTypeLocal, unix.RTN_LOCAL},
	{firewall.FIBTypeUnicast, unix.RTN_UNICAST},
	{firewall.FIBTypeBroadcast, unix.RTN_BROADCAST},
	{firewall.FIBTypeMulticast, unix.RTN_MULTICAST},
	{firewall.FIBTypeAnycast, unix.RTN_ANYCAST},
	{firewall.FIBTypeBlackhole, unix.RTN_BLACKHOLE},
	{firewall.FIBTypeUnreachable, unix.RTN_UNREACHABLE},
	{firewall.FIBTypeProhibit, unix.RTN_PROHIBIT},
}

// fibTypeRTNs returns the Linux RTN_* values for every set bit in mask in
// canonical order.
func fibTypeRTNs(mask firewall.FIBTypeMask) []uint32 {
	out := make([]uint32, 0, len(fibTypeRTNOrder))
	for _, entry := range fibTypeRTNOrder {
		if mask&entry.bit != 0 {
			out = append(out, entry.rtn)
		}
	}
	return out
}

// fibTypeSetElements encodes RTN_* route types as 4-byte native-endian uint32
// keys matching nft_fib_eval's host-order u32 register output.
func fibTypeSetElements(rtns []uint32) []nftables.SetElement {
	elems := make([]nftables.SetElement, len(rtns))
	for i, rtn := range rtns {
		elems[i] = nftables.SetElement{
			Key: binaryutil.NativeEndian.PutUint32(rtn),
		}
	}
	return elems
}

// lowerFIBTypeMatch lowers firewall.MatchFIBType to nftables `fib saddr|daddr
// type ...`:
//   - single route type: expr.Fib + expr.Cmp (Eq or Neq when Invert) against a
//     4-byte native-endian uint32 unix.RTN_* value
//   - multiple route types: expr.Fib + expr.Lookup against an anonymous
//     constant fib_addrtype set holding each 4-byte native-endian uint32
//     unix.RTN_* key (with Invert propagated to expr.Lookup)
//
// When any IPv6-only discard type (blackhole, unreachable, prohibit) is
// present in an inet table, lowerFIBTypeMatch prepends `meta nfproto ipv6` so
// crafted IPv4 packets (for example IPv4 with protocol 58) cannot slip past
// `meta l4proto == 58` into nft_fib4_eval_type, where Linux never reports
// those route types.
func lowerFIBTypeMatch(ctx *lowerCtx, m firewall.MatchFIBType) ([]expr.Any, error) {
	var flagSADDR, flagDADDR bool
	switch m.Side {
	case firewall.FIBSideSrc:
		flagSADDR = true
	case firewall.FIBSideDst:
		flagDADDR = true
	case firewall.FIBSideUnspecified:
		return nil, errFIBMatchSideUnspecified
	default:
		// Apply accepts unvalidated owner matches; reject unknown sides.
		return nil, fmt.Errorf("fib match: unknown address side %d", m.Side)
	}
	if m.Types == 0 {
		return nil, errFIBMatchEmptyTypes
	}
	if m.Types&^firewall.FIBTypeAll != 0 {
		return nil, errFIBMatchUnknownTypes
	}

	var guard []expr.Any
	if m.Types&firewall.FIBTypeIPv6Only != 0 {
		guard = nfprotoGuard(ctx.tableFamily(), unix.NFPROTO_IPV6)
	}

	rtns := fibTypeRTNs(m.Types)
	fibExpr := &expr.Fib{
		Register:       1,
		FlagSADDR:      flagSADDR,
		FlagDADDR:      flagDADDR,
		ResultADDRTYPE: true,
	}
	if len(rtns) == 1 {
		op := expr.CmpOpEq
		if m.Invert {
			op = expr.CmpOpNeq
		}
		return append(guard,
			fibExpr,
			&expr.Cmp{
				Op:       op,
				Register: 1,
				Data:     binaryutil.NativeEndian.PutUint32(rtns[0]),
			},
		), nil
	}

	if ctx == nil {
		return nil, errMultiFIBTypeMatchRequiresA
	}
	if ctx.conn == nil {
		return nil, errMultiFIBTypeMatchRequiresA
	}
	if ctx.table == nil {
		return nil, errMultiFIBTypeMatchRequiresA
	}
	anonSet := &nftables.Set{
		Table:        ctx.table,
		Anonymous:    true,
		Constant:     true,
		KeyType:      nftables.TypeFIBAddr,
		KeyByteOrder: binaryutil.NativeEndian,
	}
	if err := ctx.conn.AddSet(anonSet, fibTypeSetElements(rtns)); err != nil {
		return nil, fmt.Errorf("add anonymous fib route-type set: %w", err)
	}
	return append(guard,
		fibExpr,
		&expr.Lookup{
			SourceRegister: 1,
			SetID:          anonSet.ID,
			SetName:        anonSet.Name,
			Invert:         m.Invert,
		},
	), nil
}

// lowerSocketTransparentMatch lowers firewall.MatchSocketTransparent to
// nftables `socket transparent 1`. Linux nft_socket_eval stores one byte
// (1 when an IP_TRANSPARENT socket matches the packet) into the destination
// register via nft_reg_store8.
func lowerSocketTransparentMatch() []expr.Any {
	return []expr.Any{
		&expr.Socket{Key: expr.SocketKeyTransparent, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{1}},
	}
}

// lowerHook converts a ze ChainHook to the kernel hook number of the table's
// family. The arp family has only input and output, numbered in its own space;
// every other hook is refused there rather than handed to the kernel as a
// number that means another hook.
func lowerHook(family nftables.TableFamily, h firewall.ChainHook) (*nftables.ChainHook, error) {
	if family == nftables.TableFamilyARP {
		return lowerARPHook(h)
	}
	switch h {
	case firewall.HookInput:
		return nftables.ChainHookInput, nil
	case firewall.HookOutput:
		return nftables.ChainHookOutput, nil
	case firewall.HookForward:
		return nftables.ChainHookForward, nil
	case firewall.HookPrerouting:
		return nftables.ChainHookPrerouting, nil
	case firewall.HookPostrouting:
		return nftables.ChainHookPostrouting, nil
	case firewall.HookIngress:
		return nftables.ChainHookIngress, nil
	case firewall.HookEgress:
		return nftables.ChainHookEgress, nil
	default:
		// Apply accepts unvalidated owner chains; reject unknown hooks.
		return nil, fmt.Errorf("unknown chain hook %q", h)
	}
}

// lowerARPHook maps the two hooks an arp chain can attach to. The pointers are
// fresh per call, so no caller can write through one into another chain's
// hook.
func lowerARPHook(h firewall.ChainHook) (*nftables.ChainHook, error) {
	switch h {
	case firewall.HookInput:
		return new(nfARPIn), nil
	case firewall.HookOutput:
		return new(nfARPOut), nil
	case firewall.HookForward, firewall.HookPrerouting, firewall.HookPostrouting,
		firewall.HookIngress, firewall.HookEgress:
		return nil, fmt.Errorf("chain hook %q does not exist in family arp; use input or output", h)
	default:
		// Apply accepts unvalidated owner chains; reject unknown hooks.
		return nil, fmt.Errorf("unknown chain hook %q", h)
	}
}

// lowerFlowtableHook rejects any hook other than ingress: flowtables are
// defined only at ingress, and silently remapping input/output/etc. to
// ingress would drop the operator's intent.
func lowerFlowtableHook(h firewall.ChainHook) (*nftables.FlowtableHook, error) {
	if h == firewall.HookIngress {
		return nftables.FlowtableHookIngress, nil
	}
	return nil, fmt.Errorf("flowtable hook %q unsupported; only \"ingress\" is valid", h)
}

func lowerChainType(ct firewall.ChainType) (nftables.ChainType, error) {
	switch ct {
	case firewall.ChainFilter:
		return nftables.ChainTypeFilter, nil
	case firewall.ChainNAT:
		return nftables.ChainTypeNAT, nil
	case firewall.ChainRoute:
		return nftables.ChainTypeRoute, nil
	default:
		// Apply accepts unvalidated owner chains; reject unknown types.
		return "", fmt.Errorf("unknown chain type %q", ct)
	}
}

func lowerPolicy(p firewall.Policy) (nftables.ChainPolicy, error) {
	switch p {
	case firewall.PolicyAccept:
		return nftables.ChainPolicyAccept, nil
	case firewall.PolicyDrop:
		return nftables.ChainPolicyDrop, nil
	default:
		// Apply accepts unvalidated owner chains; reject unknown policies.
		return 0, fmt.Errorf("unknown chain policy %q", p)
	}
}

func lowerSetType(st firewall.SetType) (nftables.SetDatatype, error) {
	switch st {
	case firewall.SetTypeIPv4:
		return nftables.TypeIPAddr, nil
	case firewall.SetTypeIPv6:
		return nftables.TypeIP6Addr, nil
	case firewall.SetTypeEther:
		return nftables.TypeEtherAddr, nil
	case firewall.SetTypeInetService:
		return nftables.TypeInetService, nil
	case firewall.SetTypeMark:
		return nftables.TypeMark, nil
	case firewall.SetTypeIfname:
		return nftables.TypeIFName, nil
	default:
		// Apply accepts unvalidated owner sets; reject unknown types.
		return nftables.SetDatatype{}, fmt.Errorf("unknown set type %d", st)
	}
}

// loweredInterval holds the inclusive address bounds and metadata of one
// operator-configured IPv4 or IPv6 interval element before numeric sorting
// and half-open [start, exclusiveEnd) emission.
type loweredInterval struct {
	first   netip.Addr
	last    netip.Addr
	timeout uint32
	raw     string
}

// lowerSet translates a ze Set into the nftables.Set plus its elements,
// ready for conn.AddSet. SetFlagTimeout MUST lower to HasTimeout: the
// library emits NFTA_SET_ELEM_TIMEOUT for an element only when the parent
// set carries HasTimeout, so omitting it silently drops every per-element
// timeout on the way to the kernel.
//
// EVERY flag the model can express is lowered here, for the same reason.
// Internal producers and policy group builders populate Set.Flags, the web
// page renders them back, and readback_linux.go recognizes them on a set the
// kernel already holds. A flag that is set, displayed and read back but never
// programmed is a setting that does nothing and says nothing.
//
// IPv4 and IPv6 interval sets carry CIDR strings and bare host addresses in
// Set.Elements so CLI and web views stay readable; lowerSet expands them into
// numerically sorted half-open [start, exclusiveEnd) elements with IntervalEnd.
// Named inet-service interval sets (from policy port-groups carrying ranges)
// similarly expand inclusive port and lo-hi range strings into half-open
// [Lo, Hi+1) elements via portRangeSetElements. Pre-expanded interval sets
// from copp (RawIntervals: true) and firewall-irr (carrying IntervalEnd
// markers) pass through verbatim.
func lowerSet(t *nftables.Table, s *firewall.Set) (*nftables.Set, []nftables.SetElement, error) {
	keyType, err := lowerSetType(s.Type)
	if err != nil {
		return nil, nil, err
	}
	isExternal := s.Flags&firewall.SetFlagExternal != 0
	if err := validateLowerSetFlags(s, isExternal); err != nil {
		return nil, nil, err
	}
	var keyByteOrder binaryutil.ByteOrder
	switch s.Type {
	case firewall.SetTypeIfname, firewall.SetTypeMark:
		keyByteOrder = binaryutil.NativeEndian
	case firewall.SetTypeIPv4, firewall.SetTypeIPv6:
		if isExternal && s.Flags&firewall.SetFlagInterval == 0 {
			keyByteOrder = binaryutil.BigEndian
		}
	case firewall.SetTypeEther, firewall.SetTypeInetService:
		// Network byte order (zero value / BigEndian default).
	}
	// Never set Constant on external sets: vendored google/nftables Conn.AddSet
	// emits a duplicate NFTA_SET_DESC when Constant is true alongside Size > 0,
	// and external sets are populated out-of-band via netlink (not packet-path
	// dynset, so Dynamic also stays false).
	nftSet := &nftables.Set{
		Name:         s.Name,
		Table:        t,
		KeyType:      keyType,
		KeyByteOrder: keyByteOrder,
		Interval:     s.Flags&firewall.SetFlagInterval != 0,
		HasTimeout:   s.Flags&firewall.SetFlagTimeout != 0,
		Constant:     s.Flags&firewall.SetFlagConstant != 0,
		Dynamic:      s.Flags&firewall.SetFlagDynamic != 0,
	}
	if s.Size > 0 {
		nftSet.Size = s.Size
	}
	if s.Timeout > 0 {
		nftSet.Timeout = time.Duration(s.Timeout) * time.Second
	}
	if shouldExpandAddressIntervals(s) {
		elements, err := lowerAddressIntervalElements(s.Type, s.Elements)
		if err != nil {
			return nil, nil, err
		}
		return nftSet, elements, nil
	}
	if shouldExpandPortIntervals(s) {
		elements, err := lowerPortIntervalElements(s.Elements)
		if err != nil {
			return nil, nil, err
		}
		return nftSet, elements, nil
	}
	var elements []nftables.SetElement
	for _, e := range s.Elements {
		key, err := encodeSetElementKey(s.Type, e.Value)
		if err != nil {
			return nil, nil, fmt.Errorf("element %q: %w", e.Value, err)
		}
		el := nftables.SetElement{Key: key, IntervalEnd: e.IntervalEnd}
		// Zero stays zero (no timeout) so unset elements keep the
		// prior behavior.
		if e.Timeout != 0 {
			el.Timeout = time.Duration(e.Timeout) * time.Second
		}
		elements = append(elements, el)
	}
	return nftSet, elements, nil
}

func validateLowerSetFlags(s *firewall.Set, isExternal bool) error {
	if isExternal && s.Flags&firewall.SetFlagConstant != 0 {
		return fmt.Errorf("external set %q cannot carry SetFlagConstant", s.Name)
	}
	if isExternal && s.Flags&firewall.SetFlagDynamic != 0 {
		return fmt.Errorf("external set %q cannot carry SetFlagDynamic", s.Name)
	}
	return nil
}

// shouldExpandPortIntervals reports whether lowerSet must expand inclusive
// port and lo-hi range strings on a named inet-service interval set into
// sorted half-open [Lo, Hi+1) elements via portRangeSetElements.
func shouldExpandPortIntervals(s *firewall.Set) bool {
	if s.Flags&firewall.SetFlagInterval == 0 {
		return false
	}
	if s.Type != firewall.SetTypeInetService {
		return false
	}
	if s.RawIntervals {
		return false
	}
	return !hasIntervalEnd(s.Elements)
}

func lowerPortIntervalElements(elems []firewall.SetElement) ([]nftables.SetElement, error) {
	if len(elems) == 0 {
		return nil, nil
	}
	raw := make([]policygroup.PortRange, 0, len(elems))
	for _, e := range elems {
		r, err := policygroup.ParsePortEntry("port", e.Value)
		if err != nil {
			return nil, fmt.Errorf("element %q: %w", e.Value, err)
		}
		raw = append(raw, r)
	}
	merged := policygroup.CoalescePortRanges(raw)
	ranges := make([]firewall.PortRange, len(merged))
	for i, r := range merged {
		ranges[i] = firewall.PortRange{Lo: r.Lo, Hi: r.Hi}
	}
	return portRangeSetElements(ranges), nil
}

// shouldExpandAddressIntervals reports whether lowerSet must expand CIDR
// prefixes and bare host addresses into sorted half-open [start, exclusiveEnd)
// elements. Pre-expanded sets from copp (RawIntervals: true) and firewall-irr
// (carrying IntervalEnd markers) bypass expansion so their boundary pairs —
// including a lone top-of-space range with no IntervalEnd — pass through
// untouched.
func shouldExpandAddressIntervals(s *firewall.Set) bool {
	if s.Flags&firewall.SetFlagInterval == 0 {
		return false
	}
	// Only IPv4 and IPv6 sets hold CIDR prefixes requiring half-open expansion.
	//exhaustive:ignore
	switch s.Type {
	case firewall.SetTypeIPv4, firewall.SetTypeIPv6:
	default:
		return false
	}
	if s.RawIntervals {
		return false
	}
	return !hasIntervalEnd(s.Elements)
}

func hasIntervalEnd(elems []firewall.SetElement) bool {
	return slices.ContainsFunc(elems, func(e firewall.SetElement) bool {
		return e.IntervalEnd
	})
}

// lowerAddressIntervalElements expands operator-configured IPv4 or IPv6
// interval elements (canonical CIDR prefixes and bare host addresses) into
// numerically sorted, non-overlapping half-open [start, exclusiveEnd) nftables
// elements. Overlapping elements are coalesced into their union range before
// emission so the kernel never sees an overlapping interval; adjacent
// non-overlapping intervals stay separate.
//
// Per-element timeouts attach only to the interval start element: nftables
// rejects NFTA_SET_ELEM_TIMEOUT on IntervalEnd markers. When two overlapping
// elements merge, a permanent element (timeout 0) dominates an expiring one,
// and two expiring elements keep the longer timeout. A prefix reaching the
// top of its address space (255.255.255.255 or ffff:...:ffff) has no address
// after it, so no IntervalEnd element is emitted — in nftables an unclosed
// trailing start runs to the top of the key space.
func lowerAddressIntervalElements(st firewall.SetType, elems []firewall.SetElement) ([]nftables.SetElement, error) {
	if len(elems) == 0 {
		return nil, nil
	}
	intervals := make([]loweredInterval, 0, len(elems))
	for _, e := range elems {
		first, last, err := parseIntervalElement(st, e.Value)
		if err != nil {
			return nil, fmt.Errorf("element %q: %w", e.Value, err)
		}
		intervals = append(intervals, loweredInterval{
			first:   first,
			last:    last,
			timeout: e.Timeout,
			raw:     e.Value,
		})
	}
	return emitAddressIntervals(intervals), nil
}

// emitAddressIntervals sorts intervals, coalesces the overlapping ones into
// their union, and emits each as a start element plus a half-open IntervalEnd
// element. It serves the named sets (lowerAddressIntervalElements) and the
// anonymous set of a literal address list (lowerAddrListMatch) alike, so both
// keep the top-of-address-space rule below. intervals MUST NOT be empty.
func emitAddressIntervals(intervals []loweredInterval) []nftables.SetElement {
	slices.SortFunc(intervals, func(a, b loweredInterval) int {
		if cmp := a.first.Compare(b.first); cmp != 0 {
			return cmp
		}
		return b.last.Compare(a.last)
	})
	merged := make([]loweredInterval, 0, len(intervals))
	merged = append(merged, intervals[0])
	for _, curr := range intervals[1:] {
		prev := &merged[len(merged)-1]
		if curr.first.Compare(prev.last) <= 0 {
			if curr.last.Compare(prev.last) > 0 {
				prev.last = curr.last
			}
			prev.timeout = mergeIntervalTimeout(prev.timeout, curr.timeout)
			continue
		}
		merged = append(merged, curr)
	}
	out := make([]nftables.SetElement, 0, len(merged)*2)
	for _, iv := range merged {
		startEl := nftables.SetElement{Key: addrKeyBytes(iv.first)}
		if iv.timeout != 0 {
			startEl.Timeout = time.Duration(iv.timeout) * time.Second
		}
		out = append(out, startEl)
		next := iv.last.Next()
		if !next.IsValid() {
			continue
		}
		out = append(out, nftables.SetElement{
			Key:         addrKeyBytes(next),
			IntervalEnd: true,
		})
	}
	return out
}

func mergeIntervalTimeout(a, b uint32) uint32 {
	if a == 0 {
		return 0
	}
	if b == 0 {
		return 0
	}
	return max(a, b)
}

func parseIntervalElement(st firewall.SetType, value string) (netip.Addr, netip.Addr, error) {
	if strings.Contains(value, "/") {
		p, err := netip.ParsePrefix(value)
		if err != nil {
			return netip.Addr{}, netip.Addr{}, fmt.Errorf("invalid CIDR prefix %q: %w", value, err)
		}
		if err := validateSetAddrFamily(st, value, p.Addr()); err != nil {
			return netip.Addr{}, netip.Addr{}, err
		}
		network := p.Masked()
		if p != network {
			return netip.Addr{}, netip.Addr{}, fmt.Errorf("CIDR prefix %q has host bits set (canonical: %s)", value, network)
		}
		return network.Addr(), lastPrefixAddr(network), nil
	}
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("invalid address %q: %w", value, err)
	}
	if err := validateSetAddrFamily(st, value, addr); err != nil {
		return netip.Addr{}, netip.Addr{}, err
	}
	return addr, addr, nil
}

func validateSetAddrFamily(st firewall.SetType, value string, addr netip.Addr) error {
	if addr.Zone() != "" {
		return fmt.Errorf("address %q includes an IPv6 zone identifier", value)
	}
	if st == firewall.SetTypeIPv4 {
		if !addr.Is4() {
			return fmt.Errorf("address %q is not IPv4", value)
		}
		return nil
	}
	if !addr.Is6() {
		return fmt.Errorf("address %q is not IPv6", value)
	}
	if addr.Is4In6() {
		return fmt.Errorf("address %q is IPv4-mapped IPv6, not native IPv6", value)
	}
	return nil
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

func addrKeyBytes(addr netip.Addr) []byte {
	if addr.Is4() {
		b := addr.As4()
		return b[:]
	}
	b := addr.As16()
	return b[:]
}

// lowerCtx carries the nftables Conn + parent Table to helpers that need to
// register anonymous sets before emitting a Lookup expression. A nil ctx
// blocks lowerings that require a set (multi-range port match); pure-
// expression lowerings ignore it.
//
// sets is the table's named-set registry, keyed by ze set name. Named-set
// matches (MatchInSet) look up the *nftables.Set here to recover its ID +
// Name for the Lookup expression. Sets must be added to the connection
// (conn.AddSet) before the chain that references them; applyTable applies
// sets before chains to preserve that order.
type lowerCtx struct {
	conn       *nftables.Conn
	table      *nftables.Table
	sets       map[string]*nftables.Set
	topology   *firewall.NetworkTopology
	chainHooks map[firewall.ChainHook]struct{}
	hasHooks   bool
}

func (c *lowerCtx) hasTopologyInstances() bool {
	if c == nil {
		return false
	}
	if c.topology == nil {
		return false
	}
	return len(c.topology.Instances) > 0
}

func (c *lowerCtx) hasHook(h firewall.ChainHook) bool {
	if c == nil {
		return false
	}
	if !c.hasHooks {
		return false
	}
	_, ok := c.chainHooks[h]
	return ok
}

// chainReachableHooks returns the set of base chain hooks in tbl that can reach
// ch (ch.Hook when ch.IsBase is true, or all base chains reaching ch.Name via
// jump or goto when ch is a regular chain).
func chainReachableHooks(tbl *firewall.Table, ch *firewall.Chain) map[firewall.ChainHook]struct{} {
	hooks := make(map[firewall.ChainHook]struct{})
	if ch == nil {
		return hooks
	}
	if ch.IsBase {
		hooks[ch.Hook] = struct{}{}
		return hooks
	}
	if tbl == nil {
		return hooks
	}
	byName := make(map[string]*firewall.Chain, len(tbl.Chains))
	for i := range tbl.Chains {
		byName[tbl.Chains[i].Name] = &tbl.Chains[i]
	}
	for i := range tbl.Chains {
		base := &tbl.Chains[i]
		if !base.IsBase {
			continue
		}
		if nftChainReaches(byName, base, ch.Name) {
			hooks[base.Hook] = struct{}{}
		}
	}
	return hooks
}

func nftChainReaches(byName map[string]*firewall.Chain, from *firewall.Chain, target string) bool {
	visited := make(map[string]bool, len(byName))
	queue := []*firewall.Chain{from}
	visited[from.Name] = true
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for i := range cur.Terms {
			for _, a := range cur.Terms[i].Actions {
				next := nftJumpTarget(a)
				if next == "" {
					continue
				}
				if next == target {
					return true
				}
				if visited[next] {
					continue
				}
				visited[next] = true
				if c, ok := byName[next]; ok {
					queue = append(queue, c)
				}
			}
		}
	}
	return false
}

func nftJumpTarget(a firewall.Action) string {
	switch v := a.(type) {
	case firewall.Jump:
		return v.Target
	case firewall.Goto:
		return v.Target
	}
	return ""
}

// tableFamily reports the nftables address family of the parent table.
//
// A context with no table answers inet, which is the guarded reading: an
// address match in an inet table carries an nfproto guard, and that guard
// only ever narrows a match. A family this function cannot read therefore
// fails closed rather than emitting an unguarded raw header read.
func (c *lowerCtx) tableFamily() nftables.TableFamily {
	if c == nil {
		return nftables.TableFamilyINet
	}
	if c.table == nil {
		return nftables.TableFamilyINet
	}
	return c.table.Family
}

// nfprotoGuard returns the `meta nfproto ipv4` / `meta nfproto ipv6`
// expression pair that restricts every expression after it to packets of
// one address family, or nil where no guard is owed.
//
// An inet table's chains see IPv4 and IPv6 packets alike, and a raw
// network-header payload load reads whichever bytes sit at the offset. An
// IPv4 destination match at offset 16 lands inside the IPv6 SOURCE address
// (IPv6 src spans bytes 8..23), so without this guard an IPv4 rule matches
// IPv6 traffic the operator never named.
//
// nftables' own compiler emits this same pair ahead of every address match in
// an inet table, and emits none in an ip or ip6 table, where nfproto is
// constant for the whole ruleset. Following it exactly is also what lets
// nftables render the cooked `ip daddr 10.1.0.0/24` in place of the raw
// `@nh,128,32 & 0xffffff00 == 0xa010000`.
//
// nfproto is unix.NFPROTO_IPV4 or unix.NFPROTO_IPV6. NFPROTO_UNSPEC (0)
// says the read is valid for both families and needs no guard: a
// transport-header port sits at the same offset whichever network header
// precedes it.
func nfprotoGuard(family nftables.TableFamily, nfproto byte) []expr.Any {
	if nfproto == unix.NFPROTO_UNSPEC {
		return nil
	}
	if family != nftables.TableFamilyINet {
		return nil
	}
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyNFPROTO, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{nfproto}},
	}
}

// lowerTerm translates a ze Term (matches + actions) into the nftables rules
// that carry it. One term is one rule, except in an inet table where an action
// rewrites a network-header field: there it is TWO rules, one for each address
// family. The caller programs each returned loweredRule as its own rule.
//
// The context allows helpers that need to register anonymous sets (e.g. a
// multi-range port match lowers to a Lookup against an anonymous interval set).
// Pass a nil ctx in contexts that cannot materialize sets; helpers that need
// one will reject with a clear error.
//
// The simpler design is one rule carrying a `meta nfproto ipv4` guard ahead of
// the IPv4 write. It is rejected because that guard gates every expression
// after it, so `then { dscp-set 46; accept; }` would stop accepting IPv6
// traffic: a match-narrowing guard is safe, an action-narrowing one silently
// drops half the term. Two guarded rules repeat the term's other matches and
// actions and keep both families whole. Cost of the split: per-rule kernel
// state is per-family, so a term carrying both `dscp-set` and `limit` gets one
// token bucket per address family rather than one for the term. nftables has
// no branch inside a rule, so no single-rule form of this exists.
func lowerTerm(ctx *lowerCtx, term *firewall.Term) ([]loweredRule, error) {
	if familySplitNeeded(ctx, term) {
		v4, err := lowerTermForNFProto(ctx, term, unix.NFPROTO_IPV4)
		if err != nil {
			return nil, err
		}
		v6, err := lowerTermForNFProto(ctx, term, unix.NFPROTO_IPV6)
		if err != nil {
			return nil, err
		}
		out := make([]loweredRule, 0, len(v4)+len(v6))
		out = append(out, v4...)
		return append(out, v6...), nil
	}

	return lowerTermForNFProto(ctx, term, termRuleNFProto(ctx, term))
}

// loweredRule is one nftables rule: the expressions in the order the kernel
// evaluates them, and the index where the term's actions begin. Everything
// before actionsAt selects the packet, and everything from actionsAt on acts
// on it.
//
// The boundary is what a counter needs. nftables evaluates a rule from left to
// right and abandons the rule at the first expression that does not match, so
// a counter ahead of the matches counts every packet the chain offered this
// rule and not the packets the term selected. A counter after an action can
// count nothing at all, because a verdict (accept, drop, jump) and a nat
// statement each end the rule at the moment they run. actionsAt is the one
// position that counts what the term's name promises.
//
// A `limit` action is the one place the boundary is a judgement rather than a
// necessity. limit acts as a conditional inside the rule, so a counter ahead
// of it reports the packets the term matched rather than the packets that
// survived the rate. Matching is what the term's row in
// `show firewall ruleset` names, so the counter stays at the boundary.
type loweredRule struct {
	exprs     []expr.Any
	actionsAt int
}

// withCounter returns the rule's expressions with an anonymous counter at the
// match/action boundary. The receiver keeps its own expressions.
func (r loweredRule) withCounter() []expr.Any {
	exprs := make([]expr.Any, 0, len(r.exprs)+1)
	exprs = append(exprs, r.exprs[:r.actionsAt]...)
	exprs = append(exprs, &expr.Counter{})
	return append(exprs, r.exprs[r.actionsAt:]...)
}

// familySplitNeeded reports whether a term must be programmed as one rule per
// address family. Only an inet table sees both families, so only an inet table
// can need the split. A term whose NFProto or single-family matches already
// pin it to IPv4 or IPv6 stays one rule rather than splitting into both
// families. A term carrying TProxy with an unspecified Address splits into
// IPv4 and IPv6 rules because Linux nft_tproxy_init requires an explicit
// AF_INET or AF_INET6 family on inet tables; a TProxy with an explicit Address
// pins the rule to that family.
func familySplitNeeded(ctx *lowerCtx, term *firewall.Term) bool {
	if ctx.tableFamily() != nftables.TableFamilyINet {
		return false
	}
	if term.NFProto == firewall.FamilyIP {
		return false
	}
	if term.NFProto == firewall.FamilyIP6 {
		return false
	}
	if termMatchNFProto(ctx, term) != unix.NFPROTO_UNSPEC {
		return false
	}
	hasTProxy, pinnedNFProto := termTProxyAddressFamily(term)
	if hasTProxy {
		return pinnedNFProto == unix.NFPROTO_UNSPEC
	}
	return termWritesNetworkHeader(term)
}

// termMatchNFProto derives the single IP address family pinned by term's
// matches when term.NFProto is unset. Returns unix.NFPROTO_IPV4 or
// unix.NFPROTO_IPV6 when every family-specific match pins the same family, or
// unix.NFPROTO_UNSPEC when matches are family-neutral or conflict.
func termMatchNFProto(ctx *lowerCtx, term *firewall.Term) byte {
	var pinned byte
	for _, m := range term.Matches {
		nf := matchNFProto(ctx, m)
		if nf == unix.NFPROTO_UNSPEC {
			continue
		}
		if pinned == unix.NFPROTO_UNSPEC {
			pinned = nf
			continue
		}
		if pinned != nf {
			return unix.NFPROTO_UNSPEC
		}
	}
	return pinned
}

func matchNFProto(ctx *lowerCtx, m firewall.Match) byte {
	switch v := m.(type) {
	case firewall.MatchSourceAddress:
		return prefixListNFProto(v.Prefixes)
	case firewall.MatchDestinationAddress:
		return prefixListNFProto(v.Prefixes)
	case firewall.MatchInSet:
		return matchInSetNFProto(ctx, v)
	case firewall.MatchICMPType, firewall.MatchDSCP,
		firewall.MatchIPv4TTLBelow, firewall.MatchICMPErrorQuotedTCPPort,
		firewall.MatchICMPErrorQuotedDestination:
		return unix.NFPROTO_IPV4
	case firewall.MatchICMPv6Type, firewall.MatchHopLimit,
		firewall.MatchIPv6HopLimitBelow, firewall.MatchNDTargetAddress:
		return unix.NFPROTO_IPV6
	}
	return unix.NFPROTO_UNSPEC
}

func prefixListNFProto(prefixes []netip.Prefix) byte {
	if len(prefixes) == 0 {
		return unix.NFPROTO_UNSPEC
	}
	st, err := firewall.PrefixListSetType(prefixes)
	if err != nil {
		return unix.NFPROTO_UNSPEC
	}
	if st == firewall.SetTypeIPv4 {
		return unix.NFPROTO_IPV4
	}
	return unix.NFPROTO_IPV6
}

func matchInSetNFProto(ctx *lowerCtx, m firewall.MatchInSet) byte {
	// Only address set fields pin a network-header family.
	//exhaustive:ignore
	switch m.MatchField {
	case firewall.SetFieldSourceAddr, firewall.SetFieldDestAddr:
	default:
		return unix.NFPROTO_UNSPEC
	}
	if ctx != nil && ctx.sets != nil {
		if set, ok := ctx.sets[m.SetName]; ok {
			switch set.KeyType.Name {
			case nftables.TypeIPAddr.Name:
				return unix.NFPROTO_IPV4
			case nftables.TypeIP6Addr.Name:
				return unix.NFPROTO_IPV6
			}
		}
	}
	// Only IPv4 and IPv6 address sets pin a network-header family.
	//exhaustive:ignore
	switch m.ProvidedType {
	case firewall.SetTypeIPv4:
		return unix.NFPROTO_IPV4
	case firewall.SetTypeIPv6:
		return unix.NFPROTO_IPV6
	}
	return unix.NFPROTO_UNSPEC
}

// termTProxyAddressFamily reports whether term carries a TProxy action and,
// when TProxy specifies a native IPv4 or IPv6 address, returns the
// corresponding NFPROTO.
func termTProxyAddressFamily(term *firewall.Term) (hasTProxy bool, pinnedNFProto byte) {
	for _, a := range term.Actions {
		tp, ok := a.(firewall.TProxy)
		if !ok {
			continue
		}
		hasTProxy = true
		if !tp.Address.IsValid() {
			continue
		}
		if tp.Address.Is4() {
			pinnedNFProto = unix.NFPROTO_IPV4
			continue
		}
		if !tp.Address.Is4In6() {
			pinnedNFProto = unix.NFPROTO_IPV6
		}
	}
	return hasTProxy, pinnedNFProto
}

// termHasSocketTransparent reports whether term carries a MatchSocketTransparent
// predicate.
func termHasSocketTransparent(term *firewall.Term) bool {
	for _, m := range term.Matches {
		if _, ok := m.(firewall.MatchSocketTransparent); ok {
			return true
		}
	}
	return false
}

// termRuleNFProto returns the single-family NFPROTO constraint for term in
// ctx.tableFamily(). When term.NFProto pins an inet term to FamilyIP or
// FamilyIP6, that constraint takes precedence so nfprotoGuard restricts the
// rule even when it carries no IP match expression (for example a dynamic
// action helper rule). An inet term carrying TProxy or a network-header write
// likewise resolves its pinned family from an explicit TProxy address or from
// single-family matches so Go-constructed terms with NFProto == 0 never emit
// contradictory split rules. Terms without family-requiring actions leave
// match-level nfproto guards in their match order so leading MatchProtocol
// predicates (such as GTSM and CoPP) keep ESP fast-path exclusion intact.
func termRuleNFProto(ctx *lowerCtx, term *firewall.Term) byte {
	// Only IPv4 and IPv6 pin an inet rule to one network-header family.
	//exhaustive:ignore
	switch term.NFProto {
	case firewall.FamilyIP:
		return unix.NFPROTO_IPV4
	case firewall.FamilyIP6:
		return unix.NFPROTO_IPV6
	}
	family := ctx.tableFamily()
	if family == nftables.TableFamilyINet {
		hasTProxy, pinned := termTProxyAddressFamily(term)
		if pinned != unix.NFPROTO_UNSPEC {
			return pinned
		}
		if hasTProxy || termWritesNetworkHeader(term) {
			if matchNF := termMatchNFProto(ctx, term); matchNF != unix.NFPROTO_UNSPEC {
				return matchNF
			}
		}
	}
	return tableNFProto(family)
}

// termWritesNetworkHeader reports whether any of the term's actions rewrites a
// network-header field whose position depends on the packet's address family.
// An action added here MUST also teach its lowering helper to read the nfproto
// it is handed, or the split programs the same bytes twice.
func termWritesNetworkHeader(term *firewall.Term) bool {
	for _, a := range term.Actions {
		if _, ok := a.(firewall.SetDSCP); ok {
			return true
		}
	}
	return false
}

// tableNFProto returns the one address family a single-family table carries, or
// NFPROTO_UNSPEC where the table carries more than one (inet) or none of the IP
// families (arp, bridge, netdev). A lowering handed UNSPEC MUST NOT guess: a
// family-specific write rejects instead (lowerSetDSCP).
func tableNFProto(family nftables.TableFamily) byte {
	// Only single-IP-family tables project to an NFPROTO; all others stay unspecified.
	//exhaustive:ignore
	switch family {
	case nftables.TableFamilyIPv4:
		return unix.NFPROTO_IPV4
	case nftables.TableFamilyIPv6:
		return unix.NFPROTO_IPV6
	default:
		return unix.NFPROTO_UNSPEC
	}
}

// lowerTermForNFProto lowers every match and action of a term into one rule,
// restricted to one address family. nfproto is NFPROTO_IPV4 or NFPROTO_IPV6
// when the rule is one half of a family split or family-pinned, and
// NFPROTO_UNSPEC otherwise; nfprotoGuard emits the leading guard only where
// the table needs one.
//
// Two ordering invariants apply to TPROXY and transparent-socket terms:
//  1. When a term carries TProxy or MatchSocketTransparent, its L4 protocol
//     match (`meta l4proto == tcp|udp`) is hoisted to exprs[0..1] BEFORE
//     nfprotoGuard so the IPsec ESP fast-path analyzer (espFormExcludesESP)
//     sees immediate ESP exclusion without emitting a duplicate protocol match
//     later.
//  2. When a term carries TProxy, actions emit in canonical order
//     (Counter/Log/Limit -> TProxy -> SetMark/SetConnMark/SetDSCP/... ->
//     terminal verdict) so NFT_BREAK when no IP_TRANSPARENT socket is
//     listening short-circuits before packet marking.
func lowerTermForNFProto(ctx *lowerCtx, term *firewall.Term, nfproto byte) ([]loweredRule, error) {
	hasTProxy, _ := termTProxyAddressFamily(term)
	hoistProto := hasTProxy || termHasSocketTransparent(term)

	var prefix []expr.Any
	hoistedProtoIdx := -1
	if hoistProto {
		for i, m := range term.Matches {
			pm, ok := m.(firewall.MatchProtocol)
			if !ok {
				continue
			}
			pe, err := lowerProtoMatch(pm.Protocol)
			if err != nil {
				return nil, err
			}
			prefix = append(prefix, pe...)
			hoistedProtoIdx = i
			break
		}
	}

	guard := nfprotoGuard(ctx.tableFamily(), nfproto)
	prefix = append(prefix, guard...)

	exprBranches := [][]expr.Any{prefix}
	for i, m := range term.Matches {
		if i == hoistedProtoIdx {
			continue
		}
		branches, err := lowerMatchBranches(ctx, m)
		if err != nil {
			return nil, err
		}
		if len(branches) == 1 {
			me := branches[0]
			if len(guard) > 0 {
				me = stripLeadingNFProtoGuard(me, nfproto)
			}
			for b := range exprBranches {
				exprBranches[b] = append(exprBranches[b], me...)
			}
			continue
		}
		nextBranches := make([][]expr.Any, 0, len(exprBranches)*len(branches))
		for _, base := range exprBranches {
			for _, branch := range branches {
				me := branch
				if len(guard) > 0 {
					me = stripLeadingNFProtoGuard(me, nfproto)
				}
				combined := make([]expr.Any, 0, len(base)+len(me))
				combined = append(combined, base...)
				combined = append(combined, me...)
				nextBranches = append(nextBranches, combined)
			}
		}
		exprBranches = nextBranches
	}

	actions := term.Actions
	if hasTProxy {
		actions = orderTProxyActions(actions)
	}
	var actionExprs []expr.Any
	for _, a := range actions {
		ae, err := lowerAction(ctx, a, nfproto)
		if err != nil {
			return nil, err
		}
		actionExprs = append(actionExprs, ae...)
	}

	rules := make([]loweredRule, 0, len(exprBranches))
	for _, matchExprs := range exprBranches {
		// The nfproto guard and the matches select the packet. Every expression
		// from here on acts on it, so this index is where the rule's counter
		// belongs (loweredRule).
		actionsAt := len(matchExprs)
		full := make([]expr.Any, 0, len(matchExprs)+len(actionExprs))
		full = append(full, matchExprs...)
		full = append(full, actionExprs...)
		rules = append(rules, loweredRule{exprs: full, actionsAt: actionsAt})
	}
	return rules, nil
}

// stripLeadingNFProtoGuard removes a redundant leading `meta nfproto == nfproto`
// guard pair from exprs when lowerTermForNFProto already emitted the exact
// same guard ahead of the rule's matches. A guard naming a different nfproto
// is preserved unchanged so contradictory rules remain observable.
func stripLeadingNFProtoGuard(exprs []expr.Any, nfproto byte) []expr.Any {
	if nfproto == unix.NFPROTO_UNSPEC {
		return exprs
	}
	if len(exprs) < 2 {
		return exprs
	}
	meta, ok := exprs[0].(*expr.Meta)
	if !ok {
		return exprs
	}
	if meta.SourceRegister {
		return exprs
	}
	if meta.Key != expr.MetaKeyNFPROTO {
		return exprs
	}
	cmpExpr, ok := exprs[1].(*expr.Cmp)
	if !ok {
		return exprs
	}
	if cmpExpr.Op != expr.CmpOpEq {
		return exprs
	}
	if cmpExpr.Register != meta.Register {
		return exprs
	}
	if len(cmpExpr.Data) != 1 {
		return exprs
	}
	if cmpExpr.Data[0] != nfproto {
		return exprs
	}
	return exprs[2:]
}

// tproxyActionRank assigns the canonical evaluation phase for actions in a
// term carrying TProxy:
//
//	0: non-mutating observability and rate actions (Counter, Log, Limit)
//	1: TProxy (NFT_BREAK on missing IP_TRANSPARENT listener stops the rule)
//	2: packet and conntrack mutations (SetMark, SetConnMark, SetDSCP, ...)
//	3: terminal verdicts (Accept, Drop, Reject, Jump, Goto, Return)
func tproxyActionRank(a firewall.Action) int {
	switch a.(type) {
	case firewall.Counter, firewall.Log, firewall.Limit:
		return 0
	case firewall.TProxy:
		return 1
	case firewall.SetMark, firewall.SetConnMark, firewall.SetDSCP,
		firewall.SetTCPMSS, firewall.ClampTCPMSSToPMTU,
		firewall.Notrack, firewall.FlowOffload, firewall.SetCtHelper,
		firewall.AddToGroup, firewall.SNAT, firewall.DNAT,
		firewall.Masquerade, firewall.Redirect:
		return 2
	case firewall.Accept, firewall.Drop, firewall.Reject,
		firewall.Jump, firewall.Goto, firewall.Return:
		return 3
	}
	return 2
}

// orderTProxyActions returns a new slice with actions stably sorted into
// canonical TProxy evaluation order without mutating the caller's slice.
func orderTProxyActions(actions []firewall.Action) []firewall.Action {
	ordered := slices.Clone(actions)
	slices.SortStableFunc(ordered, func(a, b firewall.Action) int {
		return cmp.Compare(tproxyActionRank(a), tproxyActionRank(b))
	})
	return ordered
}

func lowerMatch(ctx *lowerCtx, m firewall.Match) ([]expr.Any, error) {
	branches, err := lowerMatchBranches(ctx, m)
	if err != nil {
		return nil, err
	}
	if len(branches) != 1 {
		return nil, errRuleSplittingMatchRequiresTerm
	}
	return branches[0], nil
}

func lowerMatchBranches(ctx *lowerCtx, m firewall.Match) ([][]expr.Any, error) {
	single := func(exprs []expr.Any, err error) ([][]expr.Any, error) {
		if err != nil {
			return nil, err
		}
		return [][]expr.Any{exprs}, nil
	}
	switch v := m.(type) {
	case firewall.MatchSourceAddress:
		return single(lowerAddrListMatch(ctx, v.Prefixes, true))
	case firewall.MatchDestinationAddress:
		return single(lowerAddrListMatch(ctx, v.Prefixes, false))
	case firewall.MatchDestinationLocal:
		return single(lowerDestinationLocalMatch(), nil)
	case firewall.MatchFIBType:
		return single(lowerFIBTypeMatch(ctx, v))
	case firewall.MatchSocketTransparent:
		return single(lowerSocketTransparentMatch(), nil)
	case firewall.MatchSourcePort:
		return single(lowerPortMatch(ctx, v.Ranges, 0)) // src port offset in transport header
	case firewall.MatchDestinationPort:
		return single(lowerPortMatch(ctx, v.Ranges, 2)) // dst port offset
	case firewall.MatchProtocol:
		return single(lowerProtoMatch(v.Protocol))
	case firewall.MatchInputInterface:
		return lowerInputInterfaceBranches(ctx, v)
	case firewall.MatchInputInterfaceKind:
		return single(lowerIfaceMatch(nftMetaIIFKIND, v.Kind, false))
	case firewall.MatchUnicast:
		return single([]expr.Any{
			&expr.Meta{Key: expr.MetaKeyPKTTYPE, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.PACKET_HOST}},
		}, nil)
	case firewall.MatchIPsecTransform:
		return single([]expr.Any{
			&expr.Rt{Register: 1, Key: nftRtXFRM},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{1}},
		}, nil)
	case firewall.MatchOutputInterface:
		return single(lowerIfaceMatch(expr.MetaKeyOIFNAME, v.Name, v.Wildcard))
	case firewall.MatchInputNetworkInstance:
		return single(lowerInputNetworkInstance(ctx, v.Name))
	case firewall.MatchOutputNetworkInstance:
		return single(lowerOutputNetworkInstance(ctx, v.Name))
	case firewall.MatchConnState:
		return single(lowerConnStateMatch(v.States))
	case firewall.MatchMark:
		return single(lowerMarkMatch(v.Value, v.Mask))
	case firewall.MatchConnMark:
		return single(lowerConnMarkMatch(v.Value, v.Mask))
	case firewall.MatchDSCP:
		return single(lowerDSCPMatch(ctx.tableFamily(), v.Value))
	case firewall.MatchICMPType:
		return single(lowerICMPTypeMatch(unix.IPPROTO_ICMP, v.Type))
	case firewall.MatchICMPv6Type:
		return single(lowerICMPTypeMatch(unix.IPPROTO_ICMPV6, v.Type))
	case firewall.MatchInSet:
		return lowerMatchInSetBranches(ctx, v)
	case firewall.MatchTCPFlags:
		return single(lowerTCPFlagsMatch(v.Flags, v.Mask))
	case firewall.MatchHopLimit:
		return single(lowerIPv6HopLimitMatch(ctx.tableFamily(), v.Value))
	case firewall.MatchIPv4TTLBelow:
		return single(lowerIPv4TTLBelowMatch(ctx.tableFamily(), v.Floor))
	case firewall.MatchIPv6HopLimitBelow:
		return single(lowerIPv6HopLimitBelowMatch(ctx.tableFamily(), v.Floor))
	case firewall.MatchICMPErrorQuotedTCPPort:
		return single(lowerICMPErrorQuotedTCPPortMatch(ctx.tableFamily(), v.Port, v.Side))
	case firewall.MatchICMPErrorQuotedDestination:
		return single(lowerICMPErrorQuotedDestinationMatch(ctx.tableFamily(), v.Addr))
	case firewall.MatchARPOperation:
		return single(lowerARPOperationMatch(v.Operation))
	case firewall.MatchARPSenderAddress:
		return single(lowerARPSenderAddressMatch(v.Addr))
	case firewall.MatchNDTargetAddress:
		return single(lowerNDTargetAddressMatch(ctx.tableFamily(), v.Addr))
	}
	return nil, fmt.Errorf("unsupported match type %T", m)
}

func lowerMatchInSetBranches(ctx *lowerCtx, m firewall.MatchInSet) ([][]expr.Any, error) {
	if ctx == nil {
		return nil, fmt.Errorf("match-in-set %q: no set registry in lowering context", m.SetName)
	}
	if ctx.sets == nil {
		return nil, fmt.Errorf("match-in-set %q: no set registry in lowering context", m.SetName)
	}
	set, ok := ctx.sets[m.SetName]
	if !ok {
		return nil, fmt.Errorf("match-in-set: unknown set %q (not registered on table)", m.SetName)
	}
	if m.MatchField == firewall.SetFieldInputIface && ctx.hasTopologyInstances() {
		if set.KeyType.Name != nftables.TypeIFName.Name {
			return nil, fmt.Errorf("match-in-set %q: interface field requires ifname set type, got %q",
				m.SetName, set.KeyType.Name)
		}
		if ctx.isPreL3InputOnly() {
			exprs, err := lowerIfaceSetLookup(m, set)
			if err != nil {
				return nil, err
			}
			return [][]expr.Any{exprs}, nil
		}
		return lowerInputIfaceTwinLookup(ctx, set)
	}
	exprs, err := lowerMatchInSet(ctx, m)
	if err != nil {
		return nil, err
	}
	return [][]expr.Any{exprs}, nil
}

func (c *lowerCtx) inputHookReach() (preL3, postL3 bool) {
	if c == nil {
		return false, false
	}
	if !c.hasHooks {
		return false, false
	}
	preL3 = c.hasHook(firewall.HookIngress) || c.hasHook(firewall.HookPrerouting)
	postL3 = c.hasHook(firewall.HookInput) || c.hasHook(firewall.HookForward)
	return preL3, postL3
}

func (c *lowerCtx) isPreL3InputOnly() bool {
	preL3, postL3 := c.inputHookReach()
	return preL3 && !postL3
}

func lowerInputInterfaceBranches(ctx *lowerCtx, m firewall.MatchInputInterface) ([][]expr.Any, error) {
	if m.Name == "" {
		return nil, errInterfaceNameMustNotBeEmpty
	}
	if !ctx.hasTopologyInstances() {
		exprs, err := lowerIfaceMatch(expr.MetaKeyIIFNAME, m.Name, m.Wildcard)
		if err != nil {
			return nil, err
		}
		return [][]expr.Any{exprs}, nil
	}
	if ctx.isPreL3InputOnly() {
		exprs, err := lowerIfaceMatch(expr.MetaKeyIIFNAME, m.Name, m.Wildcard)
		if err != nil {
			return nil, err
		}
		return [][]expr.Any{exprs}, nil
	}
	preL3, _ := ctx.inputHookReach()
	if !m.Wildcard {
		if !isEnslavedMember(ctx.topology, m.Name) {
			exprs, err := lowerIfaceMatch(expr.MetaKeyIIFNAME, m.Name, false)
			if err != nil {
				return nil, err
			}
			return [][]expr.Any{exprs}, nil
		}
		if !preL3 {
			kindExprs, err := lowerIfaceMatch(nftMetaIIFKIND, vrfKind, false)
			if err != nil {
				return nil, err
			}
			sdifExprs, err := lowerIfaceMatch(nftMetaSDIFNAME, m.Name, false)
			if err != nil {
				return nil, err
			}
			return [][]expr.Any{append(kindExprs, sdifExprs...)}, nil
		}
	}
	return lowerInputIfaceTwinMatch(ctx, m.Name, m.Wildcard)
}

// lowerInputIfaceTwinMatch emits two mutually exclusive rules for wildcard or
// mixed-hook input-interface matching when named network instances exist,
// without ever emitting `iifkind != "vrf"` (kindless NICs and `lo` exit with
// NFT_BREAK on `iifkind`).
func lowerInputIfaceTwinMatch(ctx *lowerCtx, name string, wildcard bool) ([][]expr.Any, error) {
	exclExprs, err := lowerIfaceExclusion(ctx, expr.MetaKeyIIFNAME, allVRFMasters(ctx.topology))
	if err != nil {
		return nil, err
	}
	iifExprs, err := lowerIfaceMatch(expr.MetaKeyIIFNAME, name, wildcard)
	if err != nil {
		return nil, err
	}
	kindExprs, err := lowerIfaceMatch(nftMetaIIFKIND, vrfKind, false)
	if err != nil {
		return nil, err
	}
	sdifExprs, err := lowerIfaceMatch(nftMetaSDIFNAME, name, wildcard)
	if err != nil {
		return nil, err
	}
	return [][]expr.Any{
		append(exclExprs, iifExprs...),
		append(kindExprs, sdifExprs...),
	}, nil
}

// lowerInputIfaceTwinLookup mirrors lowerInputIfaceTwinMatch for named
// interface-group sets (@interface-group -> MatchInSet{SetFieldInputIface}).
func lowerInputIfaceTwinLookup(ctx *lowerCtx, set *nftables.Set) ([][]expr.Any, error) {
	exclExprs, err := lowerIfaceExclusion(ctx, expr.MetaKeyIIFNAME, allVRFMasters(ctx.topology))
	if err != nil {
		return nil, err
	}
	iifLookup := []expr.Any{
		&expr.Meta{Key: expr.MetaKeyIIFNAME, Register: 1},
		&expr.Lookup{SourceRegister: 1, SetID: set.ID, SetName: set.Name},
	}
	kindExprs, err := lowerIfaceMatch(nftMetaIIFKIND, vrfKind, false)
	if err != nil {
		return nil, err
	}
	sdifLookup := []expr.Any{
		&expr.Meta{Key: nftMetaSDIFNAME, Register: 1},
		&expr.Lookup{SourceRegister: 1, SetID: set.ID, SetName: set.Name},
	}
	return [][]expr.Any{
		append(exclExprs, iifLookup...),
		append(kindExprs, sdifLookup...),
	}, nil
}

func lowerInputNetworkInstance(ctx *lowerCtx, name string) ([]expr.Any, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("input-network-instance name must not be empty")
	}
	if name == defaultNetworkInstance {
		if !ctx.hasTopologyInstances() {
			return nil, nil
		}
		return lowerIfaceExclusion(ctx, expr.MetaKeyIIFNAME, allVRFMastersAndMembers(ctx.topology))
	}
	if ctx == nil {
		return nil, fmt.Errorf("input-network-instance %q: unknown network instance", name)
	}
	if ctx.topology == nil {
		return nil, fmt.Errorf("input-network-instance %q: unknown network instance", name)
	}
	inst, ok := ctx.topology.Instance(name)
	if !ok {
		return nil, fmt.Errorf("input-network-instance %q: unknown network instance", name)
	}
	if ctx.hasHooks && ctx.hasHook(firewall.HookIngress) &&
		!ctx.hasHook(firewall.HookPrerouting) &&
		!ctx.hasHook(firewall.HookInput) &&
		!ctx.hasHook(firewall.HookForward) {
		return lowerIfaceInclusion(ctx, expr.MetaKeyIIFNAME, inst.Members)
	}
	return lowerIfaceMatch(expr.MetaKeyIIFNAME, inst.Name, false)
}

func lowerOutputNetworkInstance(ctx *lowerCtx, name string) ([]expr.Any, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("output-network-instance name must not be empty")
	}
	if name == defaultNetworkInstance {
		if !ctx.hasTopologyInstances() {
			return nil, nil
		}
		return lowerIfaceExclusion(ctx, expr.MetaKeyOIFNAME, allVRFMastersAndMembers(ctx.topology))
	}
	if ctx == nil {
		return nil, fmt.Errorf("output-network-instance %q: unknown network instance", name)
	}
	if ctx.topology == nil {
		return nil, fmt.Errorf("output-network-instance %q: unknown network instance", name)
	}
	inst, ok := ctx.topology.Instance(name)
	if !ok {
		return nil, fmt.Errorf("output-network-instance %q: unknown network instance", name)
	}
	return lowerIfaceInclusion(ctx, expr.MetaKeyOIFNAME, vrfMasterAndMembers(inst))
}

func allVRFMasters(topo *firewall.NetworkTopology) []string {
	if topo == nil {
		return nil
	}
	if len(topo.Instances) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(topo.Instances))
	out := make([]string, 0, len(topo.Instances))
	for i := range topo.Instances {
		name := topo.Instances[i].Name
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func allVRFMastersAndMembers(topo *firewall.NetworkTopology) []string {
	if topo == nil {
		return nil
	}
	if len(topo.Instances) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(topo.Instances)*2)
	var out []string
	add := func(name string) {
		if name == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	for i := range topo.Instances {
		add(topo.Instances[i].Name)
		for _, member := range topo.Instances[i].Members {
			add(member)
		}
	}
	slices.Sort(out)
	return out
}

func vrfMasterAndMembers(inst firewall.NetworkInstanceTopology) []string {
	seen := make(map[string]struct{}, 1+len(inst.Members))
	out := make([]string, 0, 1+len(inst.Members))
	if inst.Name != "" {
		seen[inst.Name] = struct{}{}
		out = append(out, inst.Name)
	}
	for _, member := range inst.Members {
		if member == "" {
			continue
		}
		if _, ok := seen[member]; ok {
			continue
		}
		seen[member] = struct{}{}
		out = append(out, member)
	}
	slices.Sort(out)
	return out
}

func isEnslavedMember(topo *firewall.NetworkTopology, name string) bool {
	if topo == nil {
		return false
	}
	for i := range topo.Instances {
		if slices.Contains(topo.Instances[i].Members, name) {
			return true
		}
	}
	return false
}

func lowerIfaceInclusion(ctx *lowerCtx, key expr.MetaKey, names []string) ([]expr.Any, error) {
	if len(names) == 0 {
		// No interface can match an empty device name.
		return []expr.Any{
			&expr.Meta{Key: key, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: make([]byte, 16)},
		}, nil
	}
	if len(names) == 1 {
		return lowerIfaceMatch(key, names[0], false)
	}
	set, err := addAnonIfaceSet(ctx, names)
	if err != nil {
		return nil, err
	}
	return []expr.Any{
		&expr.Meta{Key: key, Register: 1},
		&expr.Lookup{SourceRegister: 1, SetID: set.ID, SetName: set.Name},
	}, nil
}

func lowerIfaceExclusion(ctx *lowerCtx, key expr.MetaKey, names []string) ([]expr.Any, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if len(names) == 1 {
		if len(names[0]) > ifaceNameMaxLen {
			return nil, fmt.Errorf("interface name %q exceeds %d-byte kernel limit", names[0], ifaceNameMaxLen)
		}
		return []expr.Any{
			&expr.Meta{Key: key, Register: 1},
			&expr.Cmp{Op: expr.CmpOpNeq, Register: 1, Data: ifnameBytes(names[0])},
		}, nil
	}
	set, err := addAnonIfaceSet(ctx, names)
	if err != nil {
		return nil, err
	}
	return []expr.Any{
		&expr.Meta{Key: key, Register: 1},
		&expr.Lookup{SourceRegister: 1, SetID: set.ID, SetName: set.Name, Invert: true},
	}, nil
}

func addAnonIfaceSet(ctx *lowerCtx, names []string) (*nftables.Set, error) {
	if ctx == nil {
		return nil, errNetworkInstanceSetRequiresCtx
	}
	if ctx.conn == nil {
		return nil, errNetworkInstanceSetRequiresCtx
	}
	if ctx.table == nil {
		return nil, errNetworkInstanceSetRequiresCtx
	}
	elems := make([]nftables.SetElement, len(names))
	for i, name := range names {
		if name == "" {
			return nil, errInterfaceNameMustNotBeEmpty
		}
		if len(name) > ifaceNameMaxLen {
			return nil, fmt.Errorf("interface name %q exceeds %d-byte kernel limit", name, ifaceNameMaxLen)
		}
		elems[i] = nftables.SetElement{Key: ifnameBytes(name)}
	}
	set := &nftables.Set{
		Table:        ctx.table,
		Anonymous:    true,
		Constant:     true,
		KeyType:      nftables.TypeIFName,
		KeyByteOrder: binaryutil.NativeEndian,
	}
	if err := ctx.conn.AddSet(set, elems); err != nil {
		return nil, fmt.Errorf("add anonymous interface set: %w", err)
	}
	return set, nil
}

// payloadLayout says where in the packet a match reads its value, and
// which address family that read is valid for.
type payloadLayout struct {
	base   expr.PayloadBase
	offset uint32
	length uint32
	// nfproto is the address family the offset is meaningful for
	// (unix.NFPROTO_IPV4 or unix.NFPROTO_IPV6), or NFPROTO_UNSPEC for a
	// read valid in both. A network-header read is family-specific; a
	// transport-header port sits at the same offset whichever network
	// header precedes it.
	nfproto byte
}

// lowerMatchInSet emits nfproto guard + Payload + Lookup for a named-set
// match. The source/destination field identifies which header byte-range to
// load (IPv4 address: 12/16, IPv6: 8/24, TCP/UDP port: 0/2 in transport
// header) and the set's KeyType determines the length. Mismatches
// between the field and the set type (e.g. source-address against an
// inet_service set) reject here rather than silently programming a
// rule that would never match.
//
// An address set carries the same raw network-header read as a literal
// prefix match, so it owes the same nfproto guard in an inet table;
// nfprotoGuard carries why.
func lowerMatchInSet(ctx *lowerCtx, m firewall.MatchInSet) ([]expr.Any, error) {
	if ctx == nil {
		return nil, fmt.Errorf("match-in-set %q: no set registry in lowering context", m.SetName)
	}
	if ctx.sets == nil {
		return nil, fmt.Errorf("match-in-set %q: no set registry in lowering context", m.SetName)
	}
	set, ok := ctx.sets[m.SetName]
	if !ok {
		return nil, fmt.Errorf("match-in-set: unknown set %q (not registered on table)", m.SetName)
	}
	// Interface lookups use Meta(IIFNAME|OIFNAME) rather than header payload loads.
	//exhaustive:ignore
	switch m.MatchField {
	case firewall.SetFieldInputIface, firewall.SetFieldOutputIface:
		return lowerIfaceSetLookup(m, set)
	}
	layout, err := matchInSetPayloadLayout(m, set)
	if err != nil {
		return nil, err
	}
	return append(nfprotoGuard(ctx.tableFamily(), layout.nfproto),
		&expr.Payload{DestRegister: 1, Base: layout.base, Offset: layout.offset, Len: layout.length},
		&expr.Lookup{SourceRegister: 1, SetID: set.ID, SetName: set.Name},
	), nil
}

// lowerIfaceSetLookup emits Meta(IIFNAME|OIFNAME) + Lookup for an ifname set.
func lowerIfaceSetLookup(m firewall.MatchInSet, set *nftables.Set) ([]expr.Any, error) {
	if set.KeyType.Name != nftables.TypeIFName.Name {
		return nil, fmt.Errorf("match-in-set %q: interface field requires ifname set type, got %q",
			m.SetName, set.KeyType.Name)
	}
	key := expr.MetaKeyOIFNAME
	if m.MatchField == firewall.SetFieldInputIface {
		key = expr.MetaKeyIIFNAME
	}
	return []expr.Any{
		&expr.Meta{Key: key, Register: 1},
		&expr.Lookup{SourceRegister: 1, SetID: set.ID, SetName: set.Name},
	}, nil
}

// matchInSetPayloadLayout picks the header base, byte offset, byte length,
// and address family for a MatchInSet according to the field and the set's
// data type. Returns an error if the field and the set type disagree (e.g.
// source-address against an inet_service set).
func matchInSetPayloadLayout(m firewall.MatchInSet, set *nftables.Set) (payloadLayout, error) {
	isAddrField := m.MatchField == firewall.SetFieldSourceAddr || m.MatchField == firewall.SetFieldDestAddr
	isPortField := m.MatchField == firewall.SetFieldSourcePort || m.MatchField == firewall.SetFieldDestPort
	if !isAddrField && !isPortField {
		return payloadLayout{}, fmt.Errorf("match-in-set %q: unknown field %d", m.SetName, m.MatchField)
	}
	if isAddrField {
		isSource := m.MatchField == firewall.SetFieldSourceAddr
		// Compare via SetDatatype.Name (public field) rather than
		// struct equality. SetDatatype carries an unexported
		// `nftMagic` field; direct `==` works today because both
		// sides come from the google/nftables package vars, but a
		// future vendor update adding a mutable field would break
		// the comparison silently.
		switch set.KeyType.Name {
		case nftables.TypeIPAddr.Name:
			if isSource {
				return payloadLayout{base: expr.PayloadBaseNetworkHeader, offset: 12, length: 4, nfproto: unix.NFPROTO_IPV4}, nil
			}
			return payloadLayout{base: expr.PayloadBaseNetworkHeader, offset: 16, length: 4, nfproto: unix.NFPROTO_IPV4}, nil
		case nftables.TypeIP6Addr.Name:
			if isSource {
				return payloadLayout{base: expr.PayloadBaseNetworkHeader, offset: 8, length: 16, nfproto: unix.NFPROTO_IPV6}, nil
			}
			return payloadLayout{base: expr.PayloadBaseNetworkHeader, offset: 24, length: 16, nfproto: unix.NFPROTO_IPV6}, nil
		}
		return payloadLayout{}, fmt.Errorf("match-in-set %q: address field requires ipv4_addr or ipv6_addr set type, got %q",
			m.SetName, set.KeyType.Name)
	}
	// isPortField
	if set.KeyType.Name != nftables.TypeInetService.Name {
		return payloadLayout{}, fmt.Errorf("match-in-set %q: port field requires inet_service set type, got %q",
			m.SetName, set.KeyType.Name)
	}
	if m.MatchField == firewall.SetFieldSourcePort {
		return payloadLayout{base: expr.PayloadBaseTransportHeader, offset: 0, length: 2, nfproto: unix.NFPROTO_UNSPEC}, nil
	}
	return payloadLayout{base: expr.PayloadBaseTransportHeader, offset: 2, length: 2, nfproto: unix.NFPROTO_UNSPEC}, nil
}

// lowerAction translates one ze Action into nftables expressions. nfproto is
// the address family the enclosing rule is restricted to (lowerTermForNFProto);
// an action that rewrites a network-header field or reads a packet IP address
// reads it to pick the header layout, and every other action ignores it.
func lowerAction(ctx *lowerCtx, a firewall.Action, nfproto byte) ([]expr.Any, error) {
	switch v := a.(type) {
	case firewall.Accept:
		return []expr.Any{&expr.Verdict{Kind: expr.VerdictAccept}}, nil
	case firewall.Drop:
		return []expr.Any{&expr.Verdict{Kind: expr.VerdictDrop}}, nil
	case firewall.Return:
		return []expr.Any{&expr.Verdict{Kind: expr.VerdictReturn}}, nil
	case firewall.Jump:
		return []expr.Any{&expr.Verdict{Kind: expr.VerdictJump, Chain: v.Target}}, nil
	case firewall.Goto:
		return []expr.Any{&expr.Verdict{Kind: expr.VerdictGoto, Chain: v.Target}}, nil
	case firewall.Reject:
		return lowerReject(v)
	case firewall.Masquerade:
		return lowerMasquerade(v)
	case firewall.Notrack:
		return []expr.Any{&expr.Notrack{}}, nil
	case firewall.Counter:
		return lowerCounter(v)
	case firewall.Log:
		return lowerLog(v)
	case firewall.Limit:
		return lowerLimit(v)
	case firewall.SetMark:
		return lowerSetMark(v.Value, v.Mask)
	case firewall.SetConnMark:
		return lowerSetConnMark(v.Value, v.Mask)
	case firewall.SetDSCP:
		return lowerSetDSCP(nfproto, v.Value)
	case firewall.SetTCPMSS:
		return lowerSetTCPMSS(v.Size)
	case firewall.ClampTCPMSSToPMTU:
		return lowerClampTCPMSSToPMTU(), nil
	case firewall.FlowOffload:
		return []expr.Any{&expr.FlowOffload{Name: v.FlowtableName}}, nil
	case firewall.SetCtHelper:
		return lowerSetCtHelper(v)
	case firewall.SetCtZone:
		return lowerSetCtZone(v)
	case firewall.SNAT:
		return lowerSNAT(v)
	case firewall.DNAT:
		return lowerDNAT(v)
	case firewall.Redirect:
		return lowerRedirect(v)
	case firewall.TProxy:
		return lowerTProxy(ctx.tableFamily(), v, nfproto)
	case firewall.AddToGroup:
		return lowerAddToGroup(ctx, v, nfproto)
	}
	return nil, fmt.Errorf("unsupported action type %T", a)
}

// lowerAddToGroup lowers firewall.AddToGroup to a network-header address
// payload load into register 1 followed by expr.Dynset with
// unix.NFT_DYNSET_OP_UPDATE so matching packets insert or refresh the key's
// sliding timeout in place (Decision 12).
func lowerAddToGroup(ctx *lowerCtx, a firewall.AddToGroup, nfproto byte) ([]expr.Any, error) {
	if ctx == nil {
		return nil, fmt.Errorf("add-to-group %q: no set registry in lowering context", a.SetName)
	}
	if ctx.sets == nil {
		return nil, fmt.Errorf("add-to-group %q: no set registry in lowering context", a.SetName)
	}
	targetSet, ok := ctx.sets[a.SetName]
	if !ok {
		return nil, fmt.Errorf("add-to-group: unknown set %q (not registered on table)", a.SetName)
	}
	if a.Timeout < firewall.DynamicTimeoutMin {
		return nil, fmt.Errorf("add-to-group %q: timeout %d out of range %d..%d",
			a.SetName, a.Timeout, firewall.DynamicTimeoutMin, firewall.DynamicTimeoutMax)
	}
	if a.Timeout > firewall.DynamicTimeoutMax {
		return nil, fmt.Errorf("add-to-group %q: timeout %d out of range %d..%d",
			a.SetName, a.Timeout, firewall.DynamicTimeoutMin, firewall.DynamicTimeoutMax)
	}

	layout, wantKeyType, err := addToGroupPayloadLayout(a)
	if err != nil {
		return nil, err
	}
	if targetSet.KeyType.Name != wantKeyType {
		return nil, fmt.Errorf("add-to-group %q: set type %q does not match action family %s (want %q)",
			a.SetName, targetSet.KeyType.Name, a.Family, wantKeyType)
	}
	if nfproto != unix.NFPROTO_UNSPEC {
		if nfproto != layout.nfproto {
			return nil, fmt.Errorf("add-to-group %q: rule nfproto %d disagrees with action family %s",
				a.SetName, nfproto, a.Family)
		}
	}

	var exprs []expr.Any
	if nfproto == unix.NFPROTO_UNSPEC {
		exprs = nfprotoGuard(ctx.tableFamily(), layout.nfproto)
	}
	exprs = append(exprs,
		&expr.Payload{
			DestRegister: 1,
			Base:         layout.base,
			Offset:       layout.offset,
			Len:          layout.length,
		},
		&expr.Dynset{
			SrcRegKey: 1,
			SetName:   targetSet.Name,
			SetID:     targetSet.ID,
			Operation: unix.NFT_DYNSET_OP_UPDATE,
			Timeout:   time.Duration(a.Timeout) * time.Second,
		},
	)
	return exprs, nil
}

// addToGroupPayloadLayout resolves the network-header payload offset, byte
// length, nfproto guard, and expected nftables set key type for AddToGroup.
func addToGroupPayloadLayout(a firewall.AddToGroup) (payloadLayout, string, error) {
	var isSource bool
	switch a.Field {
	case firewall.DynamicFieldSource:
		isSource = true
	case firewall.DynamicFieldDestination:
		isSource = false
	default:
		return payloadLayout{}, "", fmt.Errorf("add-to-group %q: invalid field %q (want source or destination)", a.SetName, a.Field)
	}

	// Only IPv4 and IPv6 packet addresses are valid dynamic group targets.
	//exhaustive:ignore
	switch a.Family {
	case firewall.FamilyIP:
		if isSource {
			return payloadLayout{base: expr.PayloadBaseNetworkHeader, offset: 12, length: 4, nfproto: unix.NFPROTO_IPV4}, nftables.TypeIPAddr.Name, nil
		}
		return payloadLayout{base: expr.PayloadBaseNetworkHeader, offset: 16, length: 4, nfproto: unix.NFPROTO_IPV4}, nftables.TypeIPAddr.Name, nil
	case firewall.FamilyIP6:
		if isSource {
			return payloadLayout{base: expr.PayloadBaseNetworkHeader, offset: 8, length: 16, nfproto: unix.NFPROTO_IPV6}, nftables.TypeIP6Addr.Name, nil
		}
		return payloadLayout{base: expr.PayloadBaseNetworkHeader, offset: 24, length: 16, nfproto: unix.NFPROTO_IPV6}, nftables.TypeIP6Addr.Name, nil
	default:
		return payloadLayout{}, "", fmt.Errorf("add-to-group %q: unsupported family %s (want ip or ip6)", a.SetName, a.Family)
	}
}

// --- Lowering helpers ---

// lowerSetCtHelper assigns the connection to a named ct helper object: the
// rule `ct helper set "<name>"`, which nftables encodes as an objref expression of
// type NFT_OBJECT_CT_HELPER. The kernel resolves the name when it adds the
// rule (nft_objref_init calls nft_obj_lookup on the rule's table), so
// applyTable adds every object before any rule.
func lowerSetCtHelper(a firewall.SetCtHelper) ([]expr.Any, error) {
	if a.Name == "" {
		return nil, fmt.Errorf("ct helper assignment: object name required")
	}
	return []expr.Any{&expr.Objref{Type: int(unix.NFT_OBJECT_CT_HELPER), Name: a.Name}}, nil
}

// lowerSetCtZone lowers firewall.SetCtZone to an Immediate loading the 16-bit
// native-endian zone ID into register 1 followed by expr.Ct{Key: CtKeyZONE,
// SourceRegister: true, Direction: ...} (IP_CT_DIR_ORIGINAL=0 or
// IP_CT_DIR_REPLY=1). Linux nft_ct_set_eval reads the 16-bit zone in host
// byte order.
func lowerSetCtZone(a firewall.SetCtZone) ([]expr.Any, error) {
	if a.Zone == 0 {
		return nil, errCtZoneMustBeNonZero
	}
	var dir uint32
	switch a.Direction {
	case firewall.CtZoneDirOriginal:
		dir = 0
	case firewall.CtZoneDirReply:
		dir = 1
	case firewall.CtZoneDirBoth:
		return nil, errCtZoneBothDirectionUnsupported
	default:
		return nil, fmt.Errorf("ct zone: invalid direction %d", a.Direction)
	}
	zoneBytes := make([]byte, 2)
	binary.NativeEndian.PutUint16(zoneBytes, a.Zone)
	return []expr.Any{
		&expr.Immediate{Register: 1, Data: zoneBytes},
		&expr.Ct{Register: 1, SourceRegister: true, Key: expr.CtKeyZONE, Direction: dir},
	}, nil
}

// lowerCtHelper builds the ct helper object for table t. L3Proto stays zero
// so the kernel takes the table's family: an inet object then resolves both
// the IPv4 and the IPv6 helper of that name, and an ip object only the IPv4
// one (nft_ct_helper_obj_init, net/netfilter/nft_ct.c).
func lowerCtHelper(t *nftables.Table, h *firewall.CtHelper) (*nftables.NamedObj, error) {
	l4proto, err := lowerCtHelperProtocol(h.Protocol)
	if err != nil {
		return nil, err
	}
	return &nftables.NamedObj{
		Table: t,
		Name:  h.Name,
		Type:  nftables.ObjTypeCtHelper,
		Obj:   &expr.CtHelper{Name: h.Helper, L4Proto: l4proto},
	}, nil
}

// lowerCtHelperProtocol maps the transport a kernel helper registered to its
// IP protocol number. The kernel refuses an object without one
// (nft_ct_helper_obj_init requires NFTA_CT_HELPER_L4PROTO).
func lowerCtHelperProtocol(protocol string) (uint8, error) {
	switch protocol {
	case "tcp":
		return unix.IPPROTO_TCP, nil
	case "udp":
		return unix.IPPROTO_UDP, nil
	}
	return 0, fmt.Errorf("ct helper protocol %q: must be tcp or udp", protocol)
}

// lowerAddrMatch produces nfproto guard + Payload + Bitwise + Cmp for an IP
// prefix match.
// IPv4: src offset 12, dst offset 16, 4-byte address.
// IPv6: src offset 8, dst offset 24, 16-byte address.
//
// The offsets read the network header raw, so they are meaningful only for
// packets of the prefix's own family. family is the parent table's address
// family and decides whether the read needs an nfproto guard in front of it;
// nfprotoGuard carries why.
func lowerAddrMatch(family nftables.TableFamily, prefix netip.Prefix, isSource bool) ([]expr.Any, error) {
	addr := prefix.Addr()
	bits := prefix.Bits()

	var addrBytes []byte
	var offset uint32
	var nfproto byte

	if addr.Is4() {
		b := addr.As4()
		addrBytes = b[:]
		nfproto = unix.NFPROTO_IPV4
		if isSource {
			offset = 12 // IPv4 src in network header
		} else {
			offset = 16 // IPv4 dst
		}
	} else {
		b := addr.As16()
		addrBytes = b[:]
		nfproto = unix.NFPROTO_IPV6
		if isSource {
			offset = 8 // IPv6 src in network header
		} else {
			offset = 24 // IPv6 dst
		}
	}

	addrLen := uint32(len(addrBytes))
	mask := prefixMask(bits, len(addrBytes))

	return append(nfprotoGuard(family, nfproto),
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: offset, Len: addrLen},
		&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: addrLen, Mask: mask, Xor: make([]byte, len(addrBytes))},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: maskedAddr(addrBytes, mask)},
	), nil
}

// lowerAddrListMatch translates the prefixes of a literal address match into
// nftables expressions:
//   - one prefix: lowerAddrMatch, a masked compare
//   - several: an anonymous interval set of ipv4_addr or ipv6_addr registered
//     on ctx.conn, matched via Lookup against the loaded header address
//
// Either form carries the nfproto guard an inet table owes (nfprotoGuard). An
// empty or mixed-family list is refused rather than lowered: no compare
// would match every packet, and one set holds one address type. A ctx is
// required only for several prefixes; without one the lowering refuses
// rather than keep the first prefix.
func lowerAddrListMatch(ctx *lowerCtx, prefixes []netip.Prefix, isSource bool) ([]expr.Any, error) {
	setType, err := firewall.PrefixListSetType(prefixes)
	if err != nil {
		return nil, err
	}
	if len(prefixes) == 1 {
		return lowerAddrMatch(ctx.tableFamily(), prefixes[0], isSource)
	}
	keyType, err := lowerSetType(setType)
	if err != nil {
		return nil, err
	}
	if ctx == nil || ctx.conn == nil || ctx.table == nil {
		return nil, errMultiPrefixAddressMatchRequiresA
	}
	set := &nftables.Set{
		Table:     ctx.table,
		Anonymous: true,
		Constant:  true,
		Interval:  true,
		KeyType:   keyType,
	}
	if err := ctx.conn.AddSet(set, addrListSetElements(prefixes)); err != nil {
		return nil, fmt.Errorf("add anonymous address set: %w", err)
	}
	field := firewall.SetFieldDestAddr
	if isSource {
		field = firewall.SetFieldSourceAddr
	}
	layout, err := matchInSetPayloadLayout(firewall.MatchInSet{SetName: set.Name, MatchField: field}, set)
	if err != nil {
		return nil, err
	}
	return append(nfprotoGuard(ctx.tableFamily(), layout.nfproto),
		&expr.Payload{DestRegister: 1, Base: layout.base, Offset: layout.offset, Len: layout.length},
		&expr.Lookup{SourceRegister: 1, SetID: set.ID, SetName: set.Name},
	), nil
}

// addrListSetElements returns the interval elements of an anonymous set that
// holds prefixes, which MUST be non-empty and of one family. Each prefix is
// the closed range from its network address to its last address; the shared
// emitter merges overlaps and closes each range half-open.
func addrListSetElements(prefixes []netip.Prefix) []nftables.SetElement {
	intervals := make([]loweredInterval, 0, len(prefixes))
	for _, p := range prefixes {
		network := p.Masked()
		intervals = append(intervals, loweredInterval{
			first: network.Addr(),
			last:  lastPrefixAddr(network),
			raw:   network.String(),
		})
	}
	return emitAddressIntervals(intervals)
}

// lowerPortMatch translates a []PortRange into nftables expressions:
//   - single-port range (Lo==Hi): Payload + Cmp(Eq)
//   - single contiguous range (Lo<Hi): Payload + Cmp(Gte) + Cmp(Lte)
//   - multiple entries: anonymous interval set registered on ctx.conn, matched
//     via Lookup against the loaded transport-header port value
//
// A ctx is required only for the multi-entry case; the single-entry path does
// not touch ctx. Callers that cannot supply a ctx receive a clear rejection
// from the multi-entry path rather than silently truncating to the first entry.
func lowerPortMatch(ctx *lowerCtx, ranges []firewall.PortRange, offset uint32) ([]expr.Any, error) {
	if len(ranges) == 0 {
		return nil, errEmptyPortRanges
	}
	if len(ranges) == 1 {
		r := ranges[0]
		portBytes := make([]byte, 2)
		binary.BigEndian.PutUint16(portBytes, r.Lo)
		if r.Hi == r.Lo {
			return []expr.Any{
				&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: offset, Len: 2},
				&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: portBytes},
			}, nil
		}
		portEndBytes := make([]byte, 2)
		binary.BigEndian.PutUint16(portEndBytes, r.Hi)
		return []expr.Any{
			&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: offset, Len: 2},
			&expr.Cmp{Op: expr.CmpOpGte, Register: 1, Data: portBytes},
			&expr.Cmp{Op: expr.CmpOpLte, Register: 1, Data: portEndBytes},
		}, nil
	}

	if ctx == nil {
		return nil, errMultiRangePortMatchRequiresA
	}
	if ctx.conn == nil {
		return nil, errMultiRangePortMatchRequiresA
	}
	if ctx.table == nil {
		return nil, errMultiRangePortMatchRequiresA
	}
	set := &nftables.Set{
		Table:     ctx.table,
		Anonymous: true,
		Constant:  true,
		Interval:  true,
		KeyType:   nftables.TypeInetService,
	}
	if err := ctx.conn.AddSet(set, portRangeSetElements(ranges)); err != nil {
		return nil, fmt.Errorf("add anonymous port set: %w", err)
	}
	return []expr.Any{
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: offset, Len: 2},
		&expr.Lookup{SourceRegister: 1, SetID: set.ID, SetName: set.Name},
	}, nil
}

// portRangeSetElements returns the interval elements of an anonymous set that
// holds ranges, which MUST be disjoint, as ParsePortSpec returns them. Each
// range opens at Lo and closes with an IntervalEnd element at Hi+1, so the
// kernel stores the half-open range [Lo, Hi+1); a closing element at Hi would
// leave port Hi unmatched. A range ending at port 65535 has no port after it,
// and Hi+1 would wrap to 0, so it gets no closing element: in nftables an
// unclosed start runs to the top of the key space, the rule
// emitAddressIntervals keeps for the top of the address space.
func portRangeSetElements(ranges []firewall.PortRange) []nftables.SetElement {
	elements := make([]nftables.SetElement, 0, len(ranges)*2)
	for _, r := range ranges {
		loBytes := make([]byte, 2)
		binary.BigEndian.PutUint16(loBytes, r.Lo)
		elements = append(elements, nftables.SetElement{Key: loBytes})
		if r.Hi == math.MaxUint16 {
			continue
		}
		endBytes := make([]byte, 2)
		binary.BigEndian.PutUint16(endBytes, r.Hi+1)
		elements = append(elements, nftables.SetElement{Key: endBytes, IntervalEnd: true})
	}
	return elements
}

func lowerProtoMatch(proto string) ([]expr.Any, error) {
	num, ok := firewall.ProtocolNumber(proto)
	if !ok {
		return nil, fmt.Errorf("unknown protocol %q", proto)
	}
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{num}},
	}, nil
}

// lowerConnStateMatch builds a ct state bitmask from the abstract ConnState
// bitset. Kernel bits (include/uapi/linux/netfilter/nf_tables.h, mirrored in
// vendor/github.com/google/nftables/expr/ct.go) are INVALID=1, ESTABLISHED=2,
// RELATED=4, NEW=8, UNTRACKED=64 -- NOT the sequential iota order the abstract
// enum uses. Map each flag explicitly so NEW/INVALID don't swap places.
func lowerConnStateMatch(states firewall.ConnState) ([]expr.Any, error) {
	var mask uint32
	if states&firewall.ConnStateInvalid != 0 {
		mask |= expr.CtStateBitINVALID
	}
	if states&firewall.ConnStateEstablished != 0 {
		mask |= expr.CtStateBitESTABLISHED
	}
	if states&firewall.ConnStateRelated != 0 {
		mask |= expr.CtStateBitRELATED
	}
	if states&firewall.ConnStateNew != 0 {
		mask |= expr.CtStateBitNEW
	}
	maskBytes := make([]byte, 4)
	binary.NativeEndian.PutUint32(maskBytes, mask)
	return []expr.Any{
		&expr.Ct{Key: expr.CtKeySTATE, Register: 1},
		&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: maskBytes, Xor: make([]byte, 4)},
		&expr.Cmp{Op: expr.CmpOpNeq, Register: 1, Data: make([]byte, 4)},
	}, nil
}

func lowerMarkMatch(value, mask uint32) ([]expr.Any, error) {
	valBytes := make([]byte, 4)
	binary.NativeEndian.PutUint32(valBytes, value)
	maskBytes := make([]byte, 4)
	binary.NativeEndian.PutUint32(maskBytes, mask)
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyMARK, Register: 1},
		&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: maskBytes, Xor: make([]byte, 4)},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: valBytes},
	}, nil
}

// lowerConnMarkMatch mirrors lowerMarkMatch but reads from the
// conntrack mark rather than the packet mark. Masked compare works
// the same way: load, AND, compare.
func lowerConnMarkMatch(value, mask uint32) ([]expr.Any, error) {
	valBytes := make([]byte, 4)
	binary.NativeEndian.PutUint32(valBytes, value)
	maskBytes := make([]byte, 4)
	binary.NativeEndian.PutUint32(maskBytes, mask)
	return []expr.Any{
		&expr.Ct{Key: expr.CtKeyMARK, Register: 1},
		&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: maskBytes, Xor: make([]byte, 4)},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: valBytes},
	}, nil
}

// lowerIfaceMatch emits Meta(IIFNAME|OIFNAME) + Cmp. Exact matches
// compare the full 16-byte IFNAMSIZ-padded name; wildcards compare
// only the prefix bytes so `l2tp*` matches any interface whose name
// starts with `l2tp`. The kernel stores the interface name as a
// NUL-padded C string in the register; a shorter Cmp data slice
// targets only the first len(data) bytes.
func lowerIfaceMatch(key expr.MetaKey, name string, wildcard bool) ([]expr.Any, error) {
	if name == "" {
		return nil, errInterfaceNameMustNotBeEmpty
	}
	var data []byte
	if wildcard {
		data = []byte(name)
	} else {
		data = ifnameBytes(name)
	}
	return []expr.Any{
		&expr.Meta{Key: key, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: data},
	}, nil
}

// lowerICMPTypeMatch compares the first byte of the transport header against a
// single value, behind a `meta l4proto` dependency naming which ICMP the type
// number belongs to. l4proto is unix.IPPROTO_ICMP for MatchICMPType and
// unix.IPPROTO_ICMPV6 for MatchICMPv6Type.
//
// The type byte sits at transport-header offset 0 for both protocols, so the
// read alone cannot tell them apart, and the numbers mean different things in
// each: 128 is echo-request in ICMPv6 and `unassigned` in ICMPv4, while 8 is
// echo-request in ICMPv4 and `unassigned` in ICMPv6. Without the dependency an
// `icmp-type` term also matched ICMPv6 traffic carrying that byte. The table
// family does NOT disambiguate them: validateMatch
// (internal/component/firewall/validate.go) accepts either match in an inet
// table, whose chains see both protocols.
//
// The dependency is `meta l4proto` rather than `meta nfproto`, because what
// separates the two type spaces is the L4 protocol number (1 against 58), and
// meta l4proto reads it past any IPv6 extension header. nftables emits an nfproto
// guard beside it, which additionally refuses an IPv6 packet whose next header
// is 1; that packet does carry an ICMPv4 header, so reading its type byte as
// an ICMPv4 type is not the misread this guard exists to stop.
func lowerICMPTypeMatch(l4proto, icmpType uint8) ([]expr.Any, error) {
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{l4proto}},
		&expr.Payload{
			OperationType: expr.PayloadLoad,
			DestRegister:  1,
			Base:          expr.PayloadBaseTransportHeader,
			Offset:        0,
			Len:           1,
		},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{icmpType}},
	}, nil
}

// lowerDSCPMatch matches the IPv4 DSCP field. validateMatch already refuses
// this match outside family ip and inet, because the lowering reads the IPv4
// TOS byte raw.
//
// In an inet table that read reaches IPv6 packets too, where offset 1 holds
// the traffic-class low nibble and the flow-label high nibble, so the guard
// is what keeps an IPv4-only match off IPv6 traffic; nfprotoGuard carries why.
func lowerDSCPMatch(family nftables.TableFamily, value uint8) ([]expr.Any, error) {
	// DSCP is in the TOS byte (offset 1 in IPv4 header), top 6 bits.
	return append(nfprotoGuard(family, unix.NFPROTO_IPV4),
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 1, Len: 1},
		&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 1, Mask: []byte{0xFC}, Xor: []byte{0x00}},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{value << 2}},
	), nil
}

// lowerIPv4TTLBelowMatch matches an IPv4 packet whose TTL is strictly below
// floor. The TTL byte is at offset 8 of the IPv4 header:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|Version|  IHL  |Type of Service|          Total Length         |  0
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|         Identification        |Flags|      Fragment Offset    |  4
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  Time to Live |    Protocol   |         Header Checksum       |  8
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// RFC 791 Section 3.1 fixes that offset, so it holds for every IPv4 packet.
// In an inet table the same offset is inside the IPv6 flow label, so the read
// carries an nfproto guard; nfprotoGuard carries why, and validateMatch
// (internal/component/firewall/validate.go) refuses the match in a family
// where no guard is emitted and the offset means something else.
func lowerIPv4TTLBelowMatch(family nftables.TableFamily, floor uint8) ([]expr.Any, error) {
	if floor == 0 {
		return nil, errTtlBelowFloorIsZero
	}
	return append(nfprotoGuard(family, unix.NFPROTO_IPV4),
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 8, Len: 1},
		&expr.Cmp{Op: expr.CmpOpLt, Register: 1, Data: []byte{floor}},
	), nil
}

// lowerIPv6HopLimitMatch matches an IPv6 packet whose Hop Limit byte equals
// value. The Hop Limit byte sits at offset 7 of the IPv6 header (RFC 8200
// Section 3):
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|Version| Traffic Class |           Flow Label                  |  0
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|         Payload Length        |  Next Header  |   Hop Limit   |  4
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// In an inet table the same offset is the IPv4 header's fragment-offset low
// byte, so the read carries an nfproto IPv6 guard ahead of the payload read.
func lowerIPv6HopLimitMatch(family nftables.TableFamily, value uint8) ([]expr.Any, error) {
	return append(nfprotoGuard(family, unix.NFPROTO_IPV6),
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 7, Len: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{value}},
	), nil
}

// lowerIPv6HopLimitBelowMatch matches an IPv6 packet whose Hop Limit is
// strictly below floor. The Hop Limit byte is at offset 7 of the IPv6 header
// (RFC 8200 Section 3):
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|Version| Traffic Class |           Flow Label                  |  0
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|         Payload Length        |  Next Header  |   Hop Limit   |  4
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// In an inet table the same offset is the IPv4 header's fragment-offset low
// byte, so the read carries the nfproto guard, as lowerIPv4TTLBelowMatch's
// does, and validateMatch refuses the match in a family with no guard.
func lowerIPv6HopLimitBelowMatch(family nftables.TableFamily, floor uint8) ([]expr.Any, error) {
	if floor == 0 {
		return nil, errHopLimitBelowFloorIsZero
	}
	return append(nfprotoGuard(family, unix.NFPROTO_IPV6),
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 7, Len: 1},
		&expr.Cmp{Op: expr.CmpOpLt, Register: 1, Data: []byte{floor}},
	), nil
}

// lowerICMPErrorQuotedTCPPortMatch matches an ICMPv4 error that quotes a TCP
// header carrying port on the named side.
//
// RFC 792 gives every ICMPv4 error message the same shape: four bytes of
// header, four bytes the type defines, then "Internet Header + 64 bits of
// Original Data Datagram". Read from the transport header, which for ICMP is
// the ICMP header itself:
//
//	offset  0: type
//	offset  1: code
//	offset  2: checksum
//	offset  4: rest of header (unused, gateway address, pointer, or MTU)
//	offset  8: quoted IPv4 header, version and IHL byte first
//	offset 17: quoted IPv4 protocol   (8 + 9)
//	offset 24: quoted IPv4 destination address (8 + 16)
//	offset 28: quoted TCP source port (8 + 20 + 0)
//	offset 30: quoted TCP destination port (8 + 20 + 2)
//
// The port offsets assume a 20-byte quoted header, so the compare before them
// is the quoted version and IHL byte against 0x45 (quotedIPv4HeaderGuard). A
// quoted header carrying IP options fails that compare and the rule stops,
// rather than reading an option byte as a port. Ze sets no IP option on a BGP
// socket, so its own quoted headers are always 20 bytes.
//
// The ICMP type is NOT restricted here. The bytes above are the sender's own
// payload in an echo request or reply, so a term MUST carry a MatchICMPType
// naming an error type beside this match. The model type says so too.
func lowerICMPErrorQuotedTCPPortMatch(family nftables.TableFamily, port uint16, side firewall.QuotedPortSide) ([]expr.Any, error) {
	var portOffset uint32
	switch side {
	case firewall.QuotedPortSource:
		portOffset = 28
	case firewall.QuotedPortDestination:
		portOffset = 30
	case firewall.QuotedPortUnspecified:
		return nil, errIcmpQuotedTcpPortNamesNoSide
	default:
		// Apply accepts unvalidated owner matches; reject unknown sides.
		return nil, errIcmpQuotedTcpPortNamesNoSide
	}
	if port == 0 {
		return nil, errIcmpQuotedTcpPortIsZero
	}

	portBytes := make([]byte, 2)
	binary.BigEndian.PutUint16(portBytes, port)

	return append(quotedIPv4HeaderGuard(family),
		// The quoted packet is TCP.
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 17, Len: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_TCP}},
		// The quoted TCP header carries the port on the named side.
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: portOffset, Len: 2},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: portBytes},
	), nil
}

// lowerICMPErrorQuotedDestinationMatch matches an ICMPv4 error whose quoted
// IPv4 header carries addr as its destination. The layout is the one
// lowerICMPErrorQuotedTCPPortMatch draws. The quoted destination is the 4
// octets at transport offset 24: 8 octets of ICMP header, then 16 into the
// quoted IPv4 header (RFC 791 Section 3.1). That offset holds only for a
// 20-byte quoted header, so the read follows quotedIPv4HeaderGuard.
//
// The quoted protocol at offset 17 is NOT checked here. The
// MatchICMPErrorQuotedTCPPort a term carries beside this match performs that
// check, and a second copy would be a second answer to one question. Nothing
// here reads the packet's own source or destination, on purpose. An ICMP
// error is generated by whichever router met the problem, and the session it
// is about is named by the header it quotes.
//
// addr MUST be a specified IPv4 address. validateMatch
// (internal/component/firewall/validate.go) already refuses any other value.
// The check is repeated here so a caller that bypassed validation fails
// closed, and never compares 4 octets that name nothing.
func lowerICMPErrorQuotedDestinationMatch(family nftables.TableFamily, addr netip.Addr) ([]expr.Any, error) {
	if !addr.Is4() || addr.IsUnspecified() {
		return nil, errIcmpQuotedDestinationNamesNoIPv4Address
	}
	quoted := addr.As4()

	return append(quotedIPv4HeaderGuard(family),
		// The quoted IPv4 header's destination is the peer.
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 24, Len: 4},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: quoted[:]},
	), nil
}

// quotedIPv4HeaderGuard is the prefix every read of a header QUOTED inside an
// ICMPv4 error shares. It has three parts. The nfproto guard comes first
// (nfprotoGuard carries why). The transport protocol is then ICMP, so the
// transport header base is the ICMP header. The quoted version and IHL byte
// at transport offset 8 is then 0x45, so the fixed offsets after it name the
// fields they claim. A quoted header carrying IP options fails the last
// compare and the rule stops.
//
// One helper rather than two copies, so the two quoted-header lowerings cannot
// drift apart on which guard precedes the read.
func quotedIPv4HeaderGuard(family nftables.TableFamily) []expr.Any {
	return append(nfprotoGuard(family, unix.NFPROTO_IPV4),
		&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_ICMP}},
		// The quoted header is a 20-byte IPv4 header, or this rule stops here.
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 8, Len: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{0x45}},
	)
}

// lowerARPOperationMatch matches the ARP opcode. In an arp table the network
// header the kernel hands a rule is the ARP header, laid out by RFC 826:
//
//	offset  0: ar$hrd  hardware address space (2 octets, 1 = Ethernet)
//	offset  2: ar$pro  protocol address space (2 octets, 0x0800 = IPv4)
//	offset  4: ar$hln  hardware address length (1 octet, 6 for Ethernet)
//	offset  5: ar$pln  protocol address length (1 octet, 4 for IPv4)
//	offset  6: ar$op   opcode (2 octets, 1 = request, 2 = reply)
//	offset  8: ar$sha  sender hardware address (ar$hln octets)
//	offset 14: ar$spa  sender protocol address (ar$pln octets, Ethernet/IPv4)
//	offset 18: ar$tha  target hardware address
//	offset 24: ar$tpa  target protocol address
//
// The opcode precedes both variable-length addresses, so its offset holds for
// every hardware and protocol type and the read needs no layout guard.
// validateMatch (internal/component/firewall/validate.go) refuses the match
// outside family arp, and refuses an opcode other than request or reply; the
// opcode check is repeated here so a caller that bypassed validation fails
// closed.
func lowerARPOperationMatch(op firewall.ARPOperation) ([]expr.Any, error) {
	if op != firewall.ARPOperationRequest && op != firewall.ARPOperationReply {
		return nil, errArpOperationNamesNoOpcode
	}
	opcode := make([]byte, 2)
	binary.BigEndian.PutUint16(opcode, uint16(op))
	return []expr.Any{
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 6, Len: 2},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: opcode},
	}, nil
}

// arpEthernetIPv4 is the first six octets of every Ethernet/IPv4 ARP packet:
// hardware type 1, protocol type 0x0800, hardware length 6, protocol length 4
// (RFC 826; lowerARPOperationMatch draws the layout).
var arpEthernetIPv4 = []byte{0x00, 0x01, 0x08, 0x00, 0x06, 0x04}

// lowerARPSenderAddressMatch matches the sender protocol address of an
// Ethernet/IPv4 ARP packet, the 4 octets at network-header offset 14
// (lowerARPOperationMatch draws the layout).
//
// That offset follows the 6-octet Ethernet sender hardware address, so it
// holds only when the packet declares the Ethernet/IPv4 layout. The first
// compare checks the four layout fields in one read, and a packet of any other
// layout stops the rule there rather than being matched on the wrong bytes.
//
// addr MUST be a specified IPv4 address. validateMatch already refuses any
// other value; the check is repeated here so a caller that bypassed
// validation fails closed.
func lowerARPSenderAddressMatch(addr netip.Addr) ([]expr.Any, error) {
	if !addr.Is4() {
		return nil, errArpSenderAddressNamesNoIPv4Address
	}
	if addr.IsUnspecified() {
		return nil, errArpSenderAddressNamesNoIPv4Address
	}
	sender := addr.As4()
	return []expr.Any{
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 0, Len: 6},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: arpEthernetIPv4},
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 14, Len: 4},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: sender[:]},
	}, nil
}

// lowerNDTargetAddressMatch matches the Target Address of an ICMPv6 Neighbor
// Solicitation or Neighbor Advertisement. RFC 4861 Sections 4.3 and 4.4 give
// both messages the same first 24 octets, read from the transport header,
// which for ICMPv6 is the ICMPv6 header itself:
//
//	offset  0: type (135 solicitation, 136 advertisement)
//	offset  1: code
//	offset  2: checksum
//	offset  4: reserved, or the R, S and O flags of an advertisement
//	offset  8: Target Address (16 octets)
//
// The l4proto compare keeps the read to ICMPv6, and in an inet table the
// nfproto guard keeps it off IPv4 (nfprotoGuard carries why). The ICMPv6 type
// is NOT restricted here: a term MUST carry a MatchICMPv6Type naming 135 or
// 136 beside this match, because other types hold other bytes at offset 8.
//
// addr MUST be a specified IPv6 address. validateMatch already refuses any
// other value; the check is repeated here so a caller that bypassed
// validation fails closed.
func lowerNDTargetAddressMatch(family nftables.TableFamily, addr netip.Addr) ([]expr.Any, error) {
	if !addr.Is6() {
		return nil, errNdTargetAddressNamesNoIPv6Address
	}
	if addr.Is4In6() {
		return nil, errNdTargetAddressNamesNoIPv6Address
	}
	if addr.IsUnspecified() {
		return nil, errNdTargetAddressNamesNoIPv6Address
	}
	target := addr.As16()
	return append(nfprotoGuard(family, unix.NFPROTO_IPV6),
		&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_ICMPV6}},
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 8, Len: 16},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: target[:]},
	), nil
}

func lowerReject(r firewall.Reject) ([]expr.Any, error) {
	rej := &expr.Reject{
		Type: unix.NFT_REJECT_ICMP_UNREACH,
		Code: r.Code,
	}
	switch r.Type {
	case "tcp-reset":
		rej.Type = unix.NFT_REJECT_TCP_RST
	case "icmpv6":
		rej.Type = unix.NFT_REJECT_ICMPX_UNREACH
	}
	return []expr.Any{rej}, nil
}

// lowerLimit emits either a packet-rate or byte-rate limiter based on
// the Dimension field populated by parseRateSpec. A zero Dimension is
// rejected: the parser always sets it, so a zero indicates a caller
// that bypassed the parser (and would silently become a packet rate
// without this guard).
func lowerLimit(l firewall.Limit) ([]expr.Any, error) {
	unit, err := lowerLimitUnit(l.Unit)
	if err != nil {
		return nil, err
	}
	var limitType expr.LimitType
	switch l.Dimension {
	case firewall.RateDimensionPackets:
		limitType = expr.LimitTypePkts
	case firewall.RateDimensionBytes:
		limitType = expr.LimitTypePktBytes
	default:
		// Apply accepts limits that bypass ParseRateSpec; reject their dimension.
		return nil, errLimitRateDimensionUnsetParseratespecBypassed
	}
	return []expr.Any{&expr.Limit{
		Type:  limitType,
		Rate:  l.Rate,
		Unit:  unit,
		Burst: l.Burst,
		Over:  l.Over,
	}}, nil
}

// lowerLimitUnit turns a rate time unit into the nftables limit unit.
//
// expr.LimitTime IS a second count: LimitTimeSecond is 1, LimitTimeMinute 60,
// LimitTimeHour 3600 and LimitTimeDay 86400 (vendor/github.com/google/
// nftables/expr/limit.go). So the seconds firewall.RateUnitSeconds answers ARE
// the value the kernel takes, and this needs no second table of the same four
// words to restate what a unit means.
//
// The unit set is the one firewall accepts, so every value reaching here is one
// of the four nftables also knows. A unit firewall did not accept is refused
// rather than converted.
func lowerLimitUnit(unit string) (expr.LimitTime, error) {
	seconds, known := firewall.RateUnitSeconds(unit)
	if !known {
		return 0, fmt.Errorf("unknown limit unit %q (want %s)", unit, strings.Join(firewall.RateUnitNames(), "|"))
	}
	return expr.LimitTime(seconds), nil
}

// lowerSetConnMark writes a value into the conntrack mark. The masked
// path mirrors lowerSetMark but targets ct mark: read current, clear
// the masked bits, OR in the new value, write back.
func lowerSetConnMark(value, mask uint32) ([]expr.Any, error) {
	valBytes := make([]byte, 4)
	binary.NativeEndian.PutUint32(valBytes, value)

	if mask == 0xFFFFFFFF {
		return []expr.Any{
			&expr.Immediate{Register: 1, Data: valBytes},
			&expr.Ct{Key: expr.CtKeyMARK, SourceRegister: true, Register: 1},
		}, nil
	}

	invertedMask := make([]byte, 4)
	binary.NativeEndian.PutUint32(invertedMask, ^mask)
	maskBytes := make([]byte, 4)
	binary.NativeEndian.PutUint32(maskBytes, mask)
	return []expr.Any{
		&expr.Ct{Key: expr.CtKeyMARK, Register: 1},
		&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: invertedMask, Xor: maskedValue(value, mask)},
		&expr.Ct{Key: expr.CtKeyMARK, SourceRegister: true, Register: 1},
	}, nil
}

// maskedValue returns `value & mask` as 4 little-endian bytes, suitable
// for use as the Xor operand in a bitwise-clear-and-OR step.
func maskedValue(value, mask uint32) []byte {
	out := make([]byte, 4)
	binary.NativeEndian.PutUint32(out, value&mask)
	return out
}

// lowerSetDSCP rewrites the packet's DSCP field, preserving the ECN bits
// beside it. The DSCP sits in a different place in each IP header, so the
// caller states which one this rule carries: nfproto is NFPROTO_IPV4 or
// NFPROTO_IPV6, and lowerTerm splits an inet term into one rule per family so
// both are programmed.
//
// NFPROTO_UNSPEC rejects. It says the rule is not restricted to one address
// family, and there is no header layout that fits both: writing either one
// would corrupt the other.
func lowerSetDSCP(nfproto byte, dscp uint8) ([]expr.Any, error) {
	if dscp > 63 {
		return nil, fmt.Errorf("dscp %d out of range 0..63", dscp)
	}
	switch nfproto {
	case unix.NFPROTO_IPV4:
		return setDSCPv4(dscp), nil
	case unix.NFPROTO_IPV6:
		return setDSCPv6(dscp), nil
	}
	return nil, fmt.Errorf("dscp-set: rule carries no address family (nfproto %d); "+
		"the DSCP field sits at a different header offset in IPv4 and IPv6", nfproto)
}

// setDSCPv4 rewrites the IPv4 TOS byte's top 6 bits (DSCP) while preserving the
// bottom 2 bits (ECN). Read TOS at network-header offset 1,
// `(tos & 0x03) ^ (dscp << 2)`, write it back with the IPv4 header checksum at
// offset 10 recomputed.
func setDSCPv4(dscp uint8) []expr.Any {
	return []expr.Any{
		&expr.Payload{
			OperationType: expr.PayloadLoad,
			DestRegister:  1,
			Base:          expr.PayloadBaseNetworkHeader,
			Offset:        1,
			Len:           1,
		},
		&expr.Bitwise{
			SourceRegister: 1,
			DestRegister:   1,
			Len:            1,
			Mask:           []byte{0x03},
			Xor:            []byte{dscp << 2},
		},
		&expr.Payload{
			OperationType:  expr.PayloadWrite,
			SourceRegister: 1,
			Base:           expr.PayloadBaseNetworkHeader,
			Offset:         1,
			Len:            1,
			CsumType:       expr.CsumTypeInet,
			CsumOffset:     10,
		},
	}
}

// setDSCPv6 rewrites the IPv6 traffic class's top 6 bits (DSCP). The traffic
// class straddles the first two bytes of the header, so the read, the rewrite
// and the write all span bytes 0..1:
//
//	byte 0:  version (4 bits)      | traffic class 7..4
//	byte 1:  traffic class 3..0    | flow label 19..16
//
// DSCP is traffic class 7..2 and ECN is traffic class 1..0, so the mask keeps
// the version nibble in byte 0 and both the ECN bits and the flow-label nibble
// in byte 1. The DSCP's top four bits land in byte 0's low nibble and its
// bottom two in byte 1's top two.
//
// IPv6 has no header checksum, and the traffic class is outside the TCP/UDP
// pseudo-header, so no checksum is recomputed. Writing one here is the defect
// this function replaced: an IPv4 fixup at network-header offset 10 lands
// inside the IPv6 source address.
//
// The expressions match what nftables compiles `ip6 dscp set <n>` to,
// byte for byte, checked against nftables v1.0.9 netlink dump output.
func setDSCPv6(dscp uint8) []expr.Any {
	return []expr.Any{
		&expr.Payload{
			OperationType: expr.PayloadLoad,
			DestRegister:  1,
			Base:          expr.PayloadBaseNetworkHeader,
			Offset:        0,
			Len:           2,
		},
		&expr.Bitwise{
			SourceRegister: 1,
			DestRegister:   1,
			Len:            2,
			Mask:           []byte{0xF0, 0x3F},
			Xor:            []byte{dscp >> 2, (dscp & 0x03) << 6},
		},
		&expr.Payload{
			OperationType:  expr.PayloadWrite,
			SourceRegister: 1,
			Base:           expr.PayloadBaseNetworkHeader,
			Offset:         0,
			Len:            2,
			CsumType:       expr.CsumTypeNone,
		},
	}
}

// lowerTCPFlagsMatch matches TCP header flags. TCP flags occupy byte 13
// of the TCP header (offset from transport header base). The mask
// selects which flag bits to inspect; the value specifies which of those
// bits must be set. A leading `meta l4proto tcp` dependency ensures a term
// omitting `protocol tcp` inspects only TCP headers and never reads byte 13
// of UDP or ICMP payloads. nftables equivalent:
// `tcp flags & <mask> == <flags>`.
func lowerTCPFlagsMatch(flags, mask firewall.TCPFlags) ([]expr.Any, error) {
	if mask == 0 {
		mask = flags
	}
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_TCP}},
		&expr.Payload{
			DestRegister: 1,
			Base:         expr.PayloadBaseTransportHeader,
			Offset:       13,
			Len:          1,
		},
		&expr.Bitwise{
			SourceRegister: 1,
			DestRegister:   1,
			Len:            1,
			Mask:           []byte{byte(mask)},
			Xor:            []byte{0},
		},
		&expr.Cmp{
			Op:       expr.CmpOpEq,
			Register: 1,
			Data:     []byte{byte(flags)},
		},
	}, nil
}

// lowerSetTCPMSS clamps the TCP MSS option to at most the given value. The
// nftables equivalent is `tcp option maxseg size set <mss>`. TCP MSS
// is option kind 2; the 2-byte size field sits at byte offset 2
// within the option (after the 1-byte kind and 1-byte length fields).
//
// The expression itself does not compare: the kernel does. In
// nft_exthdr_tcp_set_eval (net/netfilter/nft_exthdr.c), the two-byte write
// arm skips an MSS option whose value is already at or below the register:
// "if (ntohs(old.v16) <= ntohs(new.v16)) return;". The guard sits only in the
// two-byte arm, so the clamp never raising a smaller MSS depends on this
// write staying two bytes at offset 2. A four-byte write over the whole option
// does not reach an unguarded arm on Ze's 7.3 kernel: the kernel refuses that
// rule when the table is applied, with "operation not supported" (measured
// 2026-11-08 in a netns on that kernel). TestTCPMSSSetClampsNeverRaises
// (integration_linux_test.go) asserts on a forwarded SYN that a smaller MSS
// is kept. The break that proves the guard matters replaces this write with
// a raw two-byte payload write at the MSS value's TCP header offset, which no
// MSS guard covers: in the home-CPE lab scenario lan-services the 1300 SYN
// then leaves with MSS 1400. That test's sandbox refuses the payload rule
// ("operation not permitted"), so the lab is where that break is observed.
//
// RFC 9293 Section 3.7.2: "The TCP MSS Option specifies an upper bound for
// the size of packets that can be received (see [43])."
func lowerSetTCPMSS(mss uint16) ([]expr.Any, error) {
	if mss == 0 {
		return nil, errTcpMssSetValueMustBe
	}
	mssBytes := make([]byte, 2)
	binary.BigEndian.PutUint16(mssBytes, mss)
	return []expr.Any{
		&expr.Immediate{Register: 1, Data: mssBytes},
		tcpMSSWrite(),
	}, nil
}

// lowerClampTCPMSSToPMTU clamps the TCP MSS option to the MSS of the packet's
// route. The nftables equivalent is `tcp option maxseg size set rt mtu`.
//
// The rt expression with key TCPMSS loads, into the register, the smaller of
// the MTU of the route the packet takes and the MTU of the route back to its
// source, less the fixed IP and TCP headers (get_tcpmss,
// net/netfilter/nft_rt.c: minlen is sizeof(struct iphdr) + sizeof(struct
// tcphdr) for IPv4 and sizeof(struct ipv6hdr) + sizeof(struct tcphdr) for
// IPv6). It stores the value in host byte order (nft_reg_store16), while the
// two-byte TCP option write reads the register as the option's network-order
// bytes (nft_exthdr_tcp_set_eval, nft_reg_load16 into a __be16), so a
// byteorder hton sits between them, as nftables itself emits. Without it a
// little-endian host would compare a byte-swapped value, the kernel guard
// would skip the write, and no SYN would ever be clamped.
//
// The write is the same two-byte write lowerSetTCPMSS emits, so the kernel
// guard that never raises a smaller MSS applies to this action as well.
//
// RFC 6691 Section 2: "When calculating the value to put in the TCP MSS
// option, the MTU value SHOULD be decreased by only the size of the fixed IP
// and TCP headers and SHOULD NOT be decreased to account for any possible IP
// or TCP options; conversely, the sender MUST reduce the TCP data length to
// account for any IP or TCP options that it is including in the packets that
// it sends."
func lowerClampTCPMSSToPMTU() []expr.Any {
	return []expr.Any{
		&expr.Rt{Register: 1, Key: expr.RtTCPMSS},
		&expr.Byteorder{
			SourceRegister: 1,
			DestRegister:   1,
			Op:             expr.ByteorderHton,
			Len:            2,
			Size:           2,
		},
		tcpMSSWrite(),
	}
}

// tcpMSSWrite is the two-byte write of register 1 into the MSS value of the
// TCP MSS option, shared by lowerSetTCPMSS and lowerClampTCPMSSToPMTU. It MUST
// stay two bytes at offset 2: only that arm of nft_exthdr_tcp_set_eval
// carries the guard that skips a write which would raise the MSS.
func tcpMSSWrite() *expr.Exthdr {
	return &expr.Exthdr{
		SourceRegister: 1,
		Type:           2, // TCP option kind: MSS
		Offset:         2, // past kind (1 byte) + length (1 byte)
		Len:            2,
		Op:             expr.ExthdrOpTcpopt,
	}
}

// lowerRedirect emits the nftables `redir` expression. The operator's
// `redirect to <port>` loads the port into r2 and hands r2 to the
// Redir expression as RegisterProtoMin. Port 0 means redirect without
// port rewrite (rare but valid at nftables level).
func lowerRedirect(r firewall.Redirect) ([]expr.Any, error) {
	if r.Flags != 0 {
		return nil, fmt.Errorf("redirect flags not yet supported (flags=%#x)", r.Flags)
	}
	if r.Port == 0 {
		return []expr.Any{&expr.Redir{}}, nil
	}
	portBytes := make([]byte, 2)
	binary.BigEndian.PutUint16(portBytes, r.Port)
	return []expr.Any{
		&expr.Immediate{Register: 2, Data: portBytes},
		&expr.Redir{RegisterProtoMin: 2},
	}, nil
}

// lowerTProxy emits the nftables `tproxy` expression and its register loads.
// Register layout: r1 = optional target address (4 bytes IPv4 or 16 bytes
// IPv6) when Address is specified, r2 = mandatory big-endian 2-byte port.
//
// Linux nft_tproxy_init requires NFTA_TPROXY_FAMILY == AF_INET for IPv4 rules
// (in ip or inet tables) and AF_INET6 for IPv6 rules (in ip6 or inet tables).
func lowerTProxy(tableFamily nftables.TableFamily, tp firewall.TProxy, nfproto byte) ([]expr.Any, error) {
	if tp.Port == 0 {
		return nil, errTProxyPortMustBeNonZero
	}
	if tp.Address.IsValid() {
		if tp.Address.Zone() != "" {
			return nil, fmt.Errorf("tproxy address %q must not include a zone identifier", tp.Address)
		}
		if tp.Address.Is4In6() {
			return nil, fmt.Errorf("tproxy address %q must not be IPv4-mapped IPv6", tp.Address)
		}
	}

	tproxyFamily, expectV4, err := resolveTProxyFamily(tableFamily, tp.Address, nfproto)
	if err != nil {
		return nil, err
	}

	var exprs []expr.Any
	var regAddr uint32
	if tp.Address.IsValid() {
		if expectV4 {
			if !tp.Address.Is4() {
				return nil, fmt.Errorf("tproxy address %s does not match IPv4 rule family", tp.Address)
			}
		} else {
			if !tp.Address.Is6() {
				return nil, fmt.Errorf("tproxy address %s does not match IPv6 rule family", tp.Address)
			}
		}
		exprs = append(exprs, &expr.Immediate{Register: 1, Data: addrKeyBytes(tp.Address)})
		regAddr = 1
	}

	portBytes := make([]byte, 2)
	binary.BigEndian.PutUint16(portBytes, tp.Port)
	exprs = append(exprs,
		&expr.Immediate{Register: 2, Data: portBytes},
		&expr.TProxy{
			Family:      tproxyFamily,
			TableFamily: byte(tableFamily),
			RegAddr:     regAddr,
			RegPort:     2,
		},
	)
	return exprs, nil
}

// resolveTProxyFamily returns the NFTA_TPROXY_FAMILY byte and whether the rule
// targets IPv4 (true) or IPv6 (false). Linux nft_tproxy_init requires AF_INET
// on ip (and IPv4 inet) rules and AF_INET6 on ip6 (and IPv6 inet) rules.
func resolveTProxyFamily(tableFamily nftables.TableFamily, addr netip.Addr, nfproto byte) (tproxyFamily byte, expectV4 bool, err error) {
	// Only ip, ip6, and inet tables support tproxy.
	//exhaustive:ignore
	switch tableFamily {
	case nftables.TableFamilyIPv4:
		if nfproto == unix.NFPROTO_IPV6 {
			return 0, false, fmt.Errorf("tproxy in family ip cannot use IPv6 nfproto")
		}
		return unix.AF_INET, true, nil
	case nftables.TableFamilyIPv6:
		if nfproto == unix.NFPROTO_IPV4 {
			return 0, false, fmt.Errorf("tproxy in family ip6 cannot use IPv4 nfproto")
		}
		return unix.AF_INET6, false, nil
	case nftables.TableFamilyINet:
		resolved := nfproto
		if resolved == unix.NFPROTO_UNSPEC {
			if addr.IsValid() {
				if addr.Is4() {
					resolved = unix.NFPROTO_IPV4
				} else {
					resolved = unix.NFPROTO_IPV6
				}
			}
		}
		switch resolved {
		case unix.NFPROTO_IPV4:
			return unix.AF_INET, true, nil
		case unix.NFPROTO_IPV6:
			return unix.AF_INET6, false, nil
		default:
			return 0, false, fmt.Errorf("tproxy in family inet requires IPv4 or IPv6 nfproto, got %d", resolved)
		}
	default:
		return 0, false, fmt.Errorf("tproxy is not supported in table family %d", tableFamily)
	}
}

// lowerSetMark applies a mark value with a mask. Full-mask (0xFFFFFFFF) is a
// direct immediate + meta write. A partial mask uses the nftables idiom
// `(mark & ~mask) ^ (value & mask)` via a single Bitwise: reading into r1
// clears the masked bits and XORs in the pre-masked value in one step, which
// works because the bits being XORed are exactly those that were just cleared.
// The previous implementation produced (value & mask) in r2 but never combined
// it with r1, so masked writes silently zeroed the masked bits.
func lowerSetMark(value, mask uint32) ([]expr.Any, error) {
	valBytes := make([]byte, 4)
	binary.NativeEndian.PutUint32(valBytes, value)

	if mask == 0xFFFFFFFF {
		return []expr.Any{
			&expr.Immediate{Register: 1, Data: valBytes},
			&expr.Meta{Key: expr.MetaKeyMARK, SourceRegister: true, Register: 1},
		}, nil
	}

	invertedMask := make([]byte, 4)
	binary.NativeEndian.PutUint32(invertedMask, ^mask)
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyMARK, Register: 1},
		&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: invertedMask, Xor: maskedValue(value, mask)},
		&expr.Meta{Key: expr.MetaKeyMARK, SourceRegister: true, Register: 1},
	}, nil
}

// lowerNAT emits the expressions for a source or destination NAT action.
// Register layout: r1 = address (min), r2 = port min (if any), r3 = port
// max (if the operator asked for a port range), r4 = address max (if the
// operator asked for an address range). Flags are rejected rather than
// silently dropped -- the parser does not surface NAT flags today, so a
// non-zero value implies a programmatic caller and we surface the
// omission instead of pretending.
func lowerNAT(addr, addrEnd netip.Addr, port, portEnd uint16, flags uint32, natType expr.NATType) ([]expr.Any, error) {
	if flags != 0 {
		return nil, fmt.Errorf("NAT flags not yet supported (flags=%#x)", flags)
	}
	var exprs []expr.Any
	var family uint32

	addrData, err := natAddrBytes(addr)
	if err != nil {
		return nil, err
	}
	if addr.Is4() {
		family = 2 // AF_INET
	} else {
		family = 10 // AF_INET6
	}

	exprs = append(exprs, &expr.Immediate{Register: 1, Data: addrData})
	nat := &expr.NAT{
		Type:       natType,
		Family:     family,
		RegAddrMin: 1,
	}
	if addrEnd.IsValid() {
		if addr.Is4() != addrEnd.Is4() {
			return nil, errNatAddressRangeMixedIpv4Ipv6
		}
		if addrEnd.Less(addr) {
			return nil, fmt.Errorf("NAT address range %s-%s is inverted", addr, addrEnd)
		}
		endData, err := natAddrBytes(addrEnd)
		if err != nil {
			return nil, err
		}
		exprs = append(exprs, &expr.Immediate{Register: 4, Data: endData})
		nat.RegAddrMax = 4
	}
	if port != 0 {
		portBytes := make([]byte, 2)
		binary.BigEndian.PutUint16(portBytes, port)
		exprs = append(exprs, &expr.Immediate{Register: 2, Data: portBytes})
		nat.RegProtoMin = 2
	}
	if portEnd != 0 {
		if port == 0 {
			return nil, errNatPortRangeRequiresALower
		}
		if portEnd < port {
			return nil, fmt.Errorf("NAT port range %d-%d is inverted", port, portEnd)
		}
		portEndBytes := make([]byte, 2)
		binary.BigEndian.PutUint16(portEndBytes, portEnd)
		exprs = append(exprs, &expr.Immediate{Register: 3, Data: portEndBytes})
		nat.RegProtoMax = 3
	}
	exprs = append(exprs, nat)
	return exprs, nil
}

// natAddrBytes returns the raw 4 (IPv4) or 16 (IPv6) network-byte-order
// bytes for an address. Invalid addresses reject so a caller that
// forgot to populate Addr cannot emit a zero-valued immediate.
func natAddrBytes(a netip.Addr) ([]byte, error) {
	if !a.IsValid() {
		return nil, errInvalidNatAddress
	}
	if a.Is4() {
		b := a.As4()
		return b[:], nil
	}
	b := a.As16()
	return b[:], nil
}

func lowerSNAT(s firewall.SNAT) ([]expr.Any, error) {
	return lowerNAT(s.Address, s.AddressEnd, s.Port, s.PortEnd, s.Flags, expr.NATTypeSourceNAT)
}

func lowerDNAT(d firewall.DNAT) ([]expr.Any, error) {
	return lowerNAT(d.Address, d.AddressEnd, d.Port, d.PortEnd, d.Flags, expr.NATTypeDestNAT)
}

func lowerMasquerade(m firewall.Masquerade) ([]expr.Any, error) {
	if m.PortEnd != 0 && m.Port == 0 {
		return nil, fmt.Errorf("masquerade port range end %d requires a start port", m.PortEnd)
	}
	if m.Port != 0 {
		var exprs []expr.Any
		portBytes := make([]byte, 2)
		binary.BigEndian.PutUint16(portBytes, m.Port)
		exprs = append(exprs, &expr.Immediate{Register: 1, Data: portBytes})
		masq := &expr.Masq{ToPorts: true, RegProtoMin: 1}
		if m.PortEnd != 0 {
			portEndBytes := make([]byte, 2)
			binary.BigEndian.PutUint16(portEndBytes, m.PortEnd)
			exprs = append(exprs, &expr.Immediate{Register: 2, Data: portEndBytes})
			masq.RegProtoMax = 2
		}
		exprs = append(exprs, masq)
		return exprs, nil
	}

	masq := &expr.Masq{}
	if m.Flags&firewall.MasqFlagRandom != 0 {
		masq.Random = true
	}
	if m.Flags&firewall.MasqFlagFullyRandom != 0 {
		masq.FullyRandom = true
	}
	if m.Flags&firewall.MasqFlagPersistent != 0 {
		masq.Persistent = true
	}
	return []expr.Any{masq}, nil
}

// lowerCounter rejects named counters -- nftables named counters live as
// a separate table-scoped Object plus an Objref expression, not the
// anonymous Counter we emit. Implementing named counters is follow-up
// work; rejecting here stops us silently turning a named counter into
// an anonymous one.
func lowerCounter(c firewall.Counter) ([]expr.Any, error) {
	if c.Name != "" {
		return nil, fmt.Errorf("named counter %q not yet supported; omit the name for an anonymous counter", c.Name)
	}
	return []expr.Any{&expr.Counter{}}, nil
}

// lowerLog translates every log field the operator set. google/nftables
// gates each NFTA_LOG_* attribute on a Key bit; without the bit the
// attribute is never serialized, which is why the previous Key=0
// implementation silently dropped the prefix along with everything
// else. Level / Group / Snaplen are pointer-valued in the model so
// `level 0` (emerg) is distinguishable from "operator did not set
// level": nil means "kernel default", *p is the requested value.
func lowerLog(l firewall.Log) ([]expr.Any, error) {
	e := &expr.Log{}
	if l.Prefix != "" {
		e.Data = []byte(l.Prefix)
		e.Key |= 1 << unix.NFTA_LOG_PREFIX
	}
	if l.Level != nil {
		e.Level = expr.LogLevel(*l.Level)
		e.Key |= 1 << unix.NFTA_LOG_LEVEL
	}
	if l.Group != nil {
		e.Group = *l.Group
		e.Key |= 1 << unix.NFTA_LOG_GROUP
	}
	if l.Snaplen != nil {
		e.Snaplen = *l.Snaplen
		e.Key |= 1 << unix.NFTA_LOG_SNAPLEN
	}
	return []expr.Any{e}, nil
}

// --- Byte helpers ---

func ifnameBytes(name string) []byte {
	b := make([]byte, 16) // IFNAMSIZ
	copy(b, name)
	return b
}

func prefixMask(bits, addrLen int) []byte {
	mask := make([]byte, addrLen)
	for i := range mask {
		if bits >= 8 {
			mask[i] = 0xFF
			bits -= 8
		} else if bits > 0 {
			mask[i] = byte(0xFF << (8 - bits))
			bits = 0
		}
	}
	return mask
}

func maskedAddr(addr, mask []byte) []byte {
	result := make([]byte, len(addr))
	for i := range addr {
		result[i] = addr[i] & mask[i]
	}
	return result
}

// encodeSetElementKey converts a string element value to the binary encoding
// expected by nftables. lowerSet has already checked the type with lowerSetType.
func encodeSetElementKey(st firewall.SetType, value string) ([]byte, error) {
	switch st {
	case firewall.SetTypeIPv4:
		if strings.Contains(value, "/") {
			return nil, fmt.Errorf("CIDR prefix %q cannot be encoded as a single IPv4 address (requires an interval set)", value)
		}
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return nil, fmt.Errorf("invalid IPv4 address %q: %w", value, err)
		}
		if err := validateSetAddrFamily(st, value, addr); err != nil {
			return nil, err
		}
		b := addr.As4()
		return b[:], nil
	case firewall.SetTypeIPv6:
		if strings.Contains(value, "/") {
			return nil, fmt.Errorf("CIDR prefix %q cannot be encoded as a single IPv6 address (requires an interval set)", value)
		}
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return nil, fmt.Errorf("invalid IPv6 address %q: %w", value, err)
		}
		if err := validateSetAddrFamily(st, value, addr); err != nil {
			return nil, err
		}
		b := addr.As16()
		return b[:], nil
	case firewall.SetTypeInetService:
		// Port number as 2-byte big-endian.
		var port uint64
		port, err := strconv.ParseUint(value, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("invalid port %q: %w", value, err)
		}
		b := make([]byte, 2)
		binary.BigEndian.PutUint16(b, uint16(port))
		return b, nil
	case firewall.SetTypeMark:
		var mark uint64
		if len(value) > 2 && (value[:2] == "0x" || value[:2] == "0X") {
			mark, _ = strconv.ParseUint(value[2:], 16, 32)
		} else {
			mark, _ = strconv.ParseUint(value, 10, 32)
		}
		b := make([]byte, 4)
		binary.NativeEndian.PutUint32(b, uint32(mark))
		return b, nil
	case firewall.SetTypeEther:
		// MAC address "aa:bb:cc:dd:ee:ff" -> 6 bytes.
		return parseMAC(value)
	case firewall.SetTypeIfname:
		return ifnameBytes(value), nil
	default:
		panic("BUG: unknown validated firewall set type")
	}
}

// decodeSetElementKey is the inverse of encodeSetElementKey. It
// converts a kernel-side key blob back to the operator's string form
// so readback can surface set members in the format they were
// originally written. Unknown or malformed keys surface as a hex
// fallback rather than an error: CLI readback must not fail the whole
// listing because one set has a surprise.
func decodeSetElementKey(st firewall.SetType, key []byte) string {
	switch st {
	case firewall.SetTypeIPv4:
		if len(key) == 4 {
			addr, _ := netip.AddrFromSlice(key)
			return addr.String()
		}
	case firewall.SetTypeIPv6:
		if len(key) == 16 {
			addr, _ := netip.AddrFromSlice(key)
			return addr.String()
		}
	case firewall.SetTypeInetService:
		if len(key) == 2 {
			port := binary.BigEndian.Uint16(key)
			return strconv.FormatUint(uint64(port), 10)
		}
	case firewall.SetTypeMark:
		if len(key) == 4 {
			mark := binary.NativeEndian.Uint32(key)
			return fmt.Sprintf("%#x", mark)
		}
	case firewall.SetTypeEther:
		if len(key) == 6 {
			return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", key[0], key[1], key[2], key[3], key[4], key[5])
		}
	case firewall.SetTypeIfname:
		// ifname is a NUL-padded C string. Trim at the first NUL so
		// the display matches the name the operator typed.
		i := 0
		for i < len(key) && key[i] != 0 {
			i++
		}
		return string(key[:i])
	default:
		// Kernel set types are open; unknown types retain the hex fallback.
	}
	return fmt.Sprintf("%#x", key)
}

func parseMAC(s string) ([]byte, error) {
	parts := strings.SplitN(s, ":", 6)
	if len(parts) != 6 {
		return nil, fmt.Errorf("invalid MAC address %q", s)
	}
	b := make([]byte, 6)
	for i, p := range parts {
		v, err := strconv.ParseUint(p, 16, 8)
		if err != nil {
			return nil, fmt.Errorf("invalid MAC octet %q: %w", p, err)
		}
		b[i] = byte(v)
	}
	return b, nil
}
