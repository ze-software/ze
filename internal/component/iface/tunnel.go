// Design: docs/features/interfaces.md -- Tunnel interface specification
// Related: backend.go -- Backend.CreateTunnel uses TunnelSpec; Backend.GetTunnelInfo returns TunnelInfo
// Related: config.go -- parseTunnelEntry/parseTunnelLeaves populate TunnelSpec from YANG

package iface

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TunnelKind discriminates between the supported tunnel encapsulation kinds.
// One TunnelKind value maps to exactly one Linux rtnetlink interface kind.
// IPIP6 is special: it shares the ip6tnl Go type with IP6TNL, distinguished
// by the inner protocol (IPPROTO_IPIP for IPIP6, IPPROTO_IPV6 for IP6TNL).
type TunnelKind int

const (
	// TunnelKindUnknown is the zero value and represents an unset kind.
	TunnelKindUnknown TunnelKind = iota
	// TunnelKindGRE is GRE over IPv4 (RFC 2784, key extension RFC 2890). L3.
	TunnelKindGRE
	// TunnelKindGRETap is GRE over IPv4, L2 (Ethernet over GRE, bridgeable).
	TunnelKindGRETap
	// TunnelKindIP6GRE is GRE over IPv6, L3.
	TunnelKindIP6GRE
	// TunnelKindIP6GRETap is GRE over IPv6, L2 (bridgeable).
	TunnelKindIP6GRETap
	// TunnelKindIPIP is IPv4 in IPv4 (RFC 2003). No GRE header, no key.
	TunnelKindIPIP
	// TunnelKindSIT is IPv6 in IPv4 (6in4, RFC 4213).
	TunnelKindSIT
	// TunnelKindIP6Tnl is IPv6 in IPv6 (RFC 2473). Linux ip6tnl with Proto=IPV6.
	TunnelKindIP6Tnl
	// TunnelKindIPIP6 is IPv4 in IPv6. Linux ip6tnl with Proto=IPIP.
	TunnelKindIPIP6
	// TunnelKindVxlan is a VXLAN overlay (RFC 7348): L2 Ethernet frames
	// carried over a UDP/IPv4 underlay, discriminated by a 24-bit VNI.
	// Landed in both backends (kernel Vxlan link + VPP
	// VxlanAddDelTunnelV3); see tunnelKindNames and the vxlan YANG case.
	TunnelKindVxlan
)

// tunnelKindNames maps each valid TunnelKind to its YANG case name. Used by
// String() and (inverted) by ParseTunnelKind. TunnelKindUnknown is omitted
// because it has no valid YANG name; String() falls back to "unknown" for it.
var tunnelKindNames = map[TunnelKind]string{
	TunnelKindGRE:       "gre",
	TunnelKindGRETap:    "gretap",
	TunnelKindIP6GRE:    "ip6gre",
	TunnelKindIP6GRETap: "ip6gretap",
	TunnelKindIPIP:      "ipip",
	TunnelKindSIT:       "sit",
	TunnelKindIP6Tnl:    "ip6tnl",
	TunnelKindIPIP6:     "ipip6",
	TunnelKindVxlan:     "vxlan",
}

// tunnelKindByName is the inverse of tunnelKindNames, populated in init.
var tunnelKindByName = map[string]TunnelKind{}

func init() {
	for k, name := range tunnelKindNames {
		tunnelKindByName[name] = k
	}
}

// String returns the YANG case name for the tunnel kind.
func (k TunnelKind) String() string {
	if name, ok := tunnelKindNames[k]; ok {
		return name
	}
	return "unknown"
}

// parseTunnelKind returns the TunnelKind for a YANG case name.
// Returns TunnelKindUnknown and false if the name is not recognized.
func parseTunnelKind(name string) (TunnelKind, bool) {
	k, ok := tunnelKindByName[name]
	if !ok {
		return TunnelKindUnknown, false
	}
	return k, true
}

// kernelLinkTypes maps each tunnel kind to the netlink link type the kernel
// reports for a device of that kind. This is the value linkToInfo
// (internal/plugins/iface/netlink/show_linux.go) copies from netlink.Link.Type()
// into InterfaceInfo.Type, so it is what a read-back of an existing netdev can
// be compared against.
//
// ipip6 and ip6tnl share one entry: both are the ip6_tunnel driver, and the
// two differ only by the inner protocol, which the read-back drops. A device
// reported as "ip6tnl" can therefore be either of them, and no comparison over
// InterfaceInfo can say which.
//
// Related: kernelTunnelKinds (discover.go) maps the same kernel names the other
// way, for classifying discovered links into the single "tunnel" ze type.
// Netlink link types, as the kernel reports them for a tunnel device. This is
// the kernel's driver vocabulary, not the YANG one that tunnelKindNames holds:
// the two agree on every kind except TunnelKindIPIP6, which is YANG "ipip6" and
// kernel "ip6tnl". kernelTunnelKinds (discover.go) reads the same constants, so
// the set it holds cannot drift from the values mapped here.
const (
	kernelLinkGRE       = "gre"
	kernelLinkGRETap    = "gretap"
	kernelLinkIP6GRE    = "ip6gre"
	kernelLinkIP6GRETap = "ip6gretap"
	kernelLinkIPIP      = "ipip"
	kernelLinkSIT       = "sit"
	kernelLinkIP6Tnl    = "ip6tnl"
	kernelLinkVxlan     = "vxlan"
)

var kernelLinkTypes = map[TunnelKind]string{
	TunnelKindGRE:       kernelLinkGRE,
	TunnelKindGRETap:    kernelLinkGRETap,
	TunnelKindIP6GRE:    kernelLinkIP6GRE,
	TunnelKindIP6GRETap: kernelLinkIP6GRETap,
	TunnelKindIPIP:      kernelLinkIPIP,
	TunnelKindSIT:       kernelLinkSIT,
	TunnelKindIP6Tnl:    kernelLinkIP6Tnl,
	TunnelKindIPIP6:     kernelLinkIP6Tnl,
	TunnelKindVxlan:     kernelLinkVxlan,
}

// kernelLinkType returns the netlink link type the kernel reports for this
// kind. The second result is false for a kind with no entry, which the callers
// must treat as "cannot be identified" and fail closed on: an unknown kind
// names no device, so no existing device can be shown to be one.
func (k TunnelKind) kernelLinkType() (string, bool) {
	name, ok := kernelLinkTypes[k]
	return name, ok
}

// v6UnderlayKinds enumerates the tunnel kinds whose outer header is IPv6.
var v6UnderlayKinds = map[TunnelKind]bool{
	TunnelKindIP6GRE:    true,
	TunnelKindIP6GRETap: true,
	TunnelKindIP6Tnl:    true,
	TunnelKindIPIP6:     true,
}

// IsV6Underlay reports whether the tunnel uses an IPv6 outer header.
func (k TunnelKind) IsV6Underlay() bool {
	return v6UnderlayKinds[k]
}

// bridgeableKinds enumerates the L2 tunnel kinds that carry Ethernet frames
// and therefore support VLAN sub-interfaces and bridge port membership.
var bridgeableKinds = map[TunnelKind]bool{
	TunnelKindGRETap:    true,
	TunnelKindIP6GRETap: true,
}

// isBridgeable reports whether the tunnel carries Ethernet frames (L2) and
// therefore can be a bridge port or carry VLAN sub-interfaces. Only gretap
// and ip6gretap qualify; the other six kinds are L3 and reject VLAN tagging.
func (k TunnelKind) isBridgeable() bool {
	return bridgeableKinds[k]
}

// TunnelSpec carries the kind-specific parameters for creating a tunnel
// interface. Backends consume this struct via Backend.CreateTunnel.
//
// Source endpoint: exactly one of LocalAddress or LocalInterface must be
// non-empty. The YANG schema enforces this via a choice statement.
//
// Optional fields use a "set" sentinel where Go's zero value is a valid
// configured value: KeySet, TTLSet, TosSet, etc. This avoids the need for
// pointer fields and matches the existing ipv4Settings pattern in config.go.
type TunnelSpec struct {
	Kind            TunnelKind
	Name            string
	LocalAddress    string // empty if LocalInterface is set
	LocalInterface  string // empty if LocalAddress is set
	RemoteAddress   string // mandatory; v4 for v4-underlay kinds, v6 for v6-underlay
	Key             uint32 // GRE family only; valid only when KeySet
	KeySet          bool
	TTL             uint8 // gre/gretap/ipip/sit only; 0 = inherit, schema default 64
	TTLSet          bool
	Tos             uint8 // gre/gretap/ipip/sit only
	TosSet          bool
	NoPMTUDiscovery bool  // gre/gretap/ipip/sit only; see CheckNoPMTUDiscovery
	HopLimit        uint8 // v6-underlay kinds only; default 64
	HopLimitSet     bool
	TClass          uint8 // v6-underlay kinds only
	TClassSet       bool
	EncapLimit      uint8 // ip6tnl/ipip6 only; default 4
	EncapLimitSet   bool
	VNI             uint32 // vxlan only; VXLAN Network Identifier (1..16777215)
	VNISet          bool
	Port            uint16 // vxlan only; UDP destination port; 0 = default 4789
	PortSet         bool
}

// TunnelInfo holds the live dataplane encapsulation state of a non-IPsec
// tunnel interface read back through Backend.GetTunnelInfo. It is a pure value
// type carrying no backend-specific types so consumers such as `show mtu` stay
// decoupled from rtnetlink and GoVPP.
type TunnelInfo struct {
	Kind           TunnelKind
	Local          netip.Addr
	Remote         netip.Addr
	GREKey         bool
	GREChecksum    bool
	GRESequence    bool
	IPv6EncapLimit bool   // true when RFC 2473 Section 4.1.1 8-octet Destination Options header is emitted
	OuterEncapType uint16 // non-zero when FOU/GUE UDP outer encapsulation is active
	FlowBased      bool   // collect-metadata / flow-based tunnel with no fixed remote
	VNI            uint32
}

// CheckRemote refuses a remote endpoint that names no single remote: an
// address that does not parse, and the unspecified address (0.0.0.0 or ::).
//
// The refusal covers every kind, not sit alone. The schema states that one
// tunnel interface reaches one remote endpoint and that ze builds no
// multipoint tunnel (the remote container of ze-iface-conf.yang), so no kind
// has a use for an unspecified remote. The kernel decapsulator matches the
// outer source of a received packet against the remote ze installs, and an
// unspecified remote matches every source, whatever the kind.
//
// Config verify calls it for each tunnel (parseTunnelEntry), so `ze config
// validate` and a commit refuse the config before any backend sees it. The
// kernel and VPP backends call it again before they program a tunnel, as the
// paired check of the same property on a second path.
//
// An empty RemoteAddress answers nil: that is the absent leaf, which the YANG
// `mandatory true` on remote ip refuses at validate, and which each backend
// refuses as a missing remote. It is not an address to judge here.
func (s *TunnelSpec) CheckRemote() error {
	if s.RemoteAddress == "" {
		return nil
	}
	fix := "set interface tunnel " + s.Name + " encapsulation " + s.Kind.String() + " remote ip <address>"
	remote, err := netip.ParseAddr(s.RemoteAddress)
	if err != nil {
		return opererr.Wrap(err,
			"remote ip "+s.RemoteAddress+" is not an IP address",
			"ze cannot send encapsulated packets to a remote it cannot read",
			fix)
	}
	// RFC 4213 Section 3.6: "The decapsulator MUST verify that the tunnel
	// source address is correct before further processing packets, to
	// mitigate the problems with address spoofing (see Section 4)."
	// The decapsulator checks the outer source against the remote ze
	// installs, so an unspecified remote turns that check off.
	if remote.Unmap().IsUnspecified() {
		return opererr.New(
			"remote ip "+s.RemoteAddress+" is the unspecified address, not the address of a remote endpoint",
			"a tunnel with an unspecified remote accepts encapsulated packets from any source, "+
				"and RFC 4213 Section 3.6 requires the tunnel to accept them only from its configured remote",
			fix)
	}
	return nil
}

// SITDeviceTTL is the outer TTL the Linux sit driver gives a device whose
// create message names no TTL (ipip6_netlink_parms, net/ipv6/sit.c).
const SITDeviceTTL = 64

// CheckNoPMTUDiscovery refuses the no-pmtu-discovery leaf with an outer TTL the
// Linux kernel cannot combine it with.
//
// The ipip and sit drivers set Don't Fragment on the outer header whenever the
// create message carries a TTL above 0, whatever it says about path MTU
// discovery (ip_tunnel_netlink_parms, net/ipv4/ip_tunnel_core.c). So on ipip
// the leaf works with ttl 0 alone. On sit it also works with SITDeviceTTL,
// which the kernel backend obtains by naming no TTL. The gre and gretap
// drivers judge the two values apart, and every pair works.
//
// The rule is the kernel's, so only the kernel backend is judged by it: config
// verify calls this for that backend (verifyTunnelPMTUDiscovery), and the
// backend calls it again before it programs a tunnel.
func (s *TunnelSpec) CheckNoPMTUDiscovery() error {
	if !s.NoPMTUDiscovery {
		return nil
	}
	if s.TTL == 0 {
		return nil
	}
	path := "interface tunnel " + s.Name + " encapsulation " + s.Kind.String()
	ttl := strconv.Itoa(int(s.TTL))
	switch s.Kind {
	case TunnelKindGRE, TunnelKindGRETap:
		return nil
	case TunnelKindIP6GRE, TunnelKindIP6GRETap, TunnelKindIP6Tnl, TunnelKindIPIP6, TunnelKindVxlan:
		return nil // The schema gives these kinds no such leaf.
	case TunnelKindIPIP:
		return opererr.New(
			path+" has no-pmtu-discovery and an outer TTL of "+ttl+", and Linux cannot apply both",
			"Linux sets the Don't Fragment bit on every ipip packet it sends with a fixed TTL, so "+
				"no-pmtu-discovery would have no effect (a tunnel with no ttl leaf has a fixed TTL of 64). "+
				"With ttl 0 the bit is clear and each packet leaves with the TTL of the packet inside it, "+
				"which must be large enough to cross the underlay. "+
				"To keep the fixed TTL, delete no-pmtu-discovery instead",
			"set "+path+" ttl 0")
	case TunnelKindSIT:
		if s.TTL == SITDeviceTTL {
			return nil
		}
		return opererr.New(
			path+" has no-pmtu-discovery and an outer TTL of "+ttl+", and Linux cannot apply both",
			"Linux sets the Don't Fragment bit on every sit packet it sends with a fixed TTL other than 64, "+
				"so no-pmtu-discovery would have no effect. A tunnel with no ttl leaf has a TTL of 64. "+
				"To keep the TTL of "+ttl+", delete no-pmtu-discovery instead",
			"delete "+path+" ttl")
	case TunnelKindUnknown:
	}
	return fmt.Errorf("tunnel %s: no-pmtu-discovery on kind %s, which names no driver", s.Name, s.Kind)
}

// verifyTunnelPMTUDiscovery refuses a config with a tunnel the kernel backend
// cannot build exactly. The refusal names the first such tunnel by name, so one
// config always gets one answer.
func verifyTunnelPMTUDiscovery(cfg *ifaceConfig) error {
	specs := make(map[string]*TunnelSpec, len(cfg.Tunnel))
	for i := range cfg.Tunnel {
		specs[cfg.Tunnel[i].Name] = &cfg.Tunnel[i].Spec
	}
	for _, name := range slices.Sorted(maps.Keys(specs)) {
		if err := specs[name].CheckNoPMTUDiscovery(); err != nil {
			return err
		}
	}
	return nil
}

// tunnelEncapSchemaPath is the schema path of the tunnel encapsulation
// container. Its children are the per-kind case containers, one for each name
// in tunnelKindNames, and each of them carries the YANG defaults for its kind.
const tunnelEncapSchemaPath = "interface/tunnel/encapsulation"

// tunnelSchema holds the encapsulation container of the YANG schema, so the
// tunnel parse can materialize each case's defaults into the config map before
// it reads the leaves.
//
// The defaults live in the schema and nowhere else. A tunnel that names no ttl
// takes 64 because ze-iface-conf.yang says `default 64`, not because a Go
// constant repeats it, so the schema, the CLI completion, the config diff and
// the device always agree.
type tunnelSchema struct {
	encapsulation *config.ContainerNode
}

// loadTunnelSchema resolves the encapsulation container once for one parse.
// Every failure is reported: a parse that cannot read the schema cannot know
// which defaults it owes, and an empty node would silently produce a tunnel
// configured with the Go zero value of every leaf the operator left out.
func loadTunnelSchema() (tunnelSchema, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return tunnelSchema{}, fmt.Errorf("tunnel: load schema: %w", err)
	}
	node, err := schema.Lookup(tunnelEncapSchemaPath)
	if err != nil {
		return tunnelSchema{}, fmt.Errorf("tunnel: resolve %s: %w", tunnelEncapSchemaPath, err)
	}
	encapsulation, ok := node.(*config.ContainerNode)
	if !ok {
		return tunnelSchema{}, fmt.Errorf("tunnel: %s is %T, want a container", tunnelEncapSchemaPath, node)
	}
	return tunnelSchema{encapsulation: encapsulation}, nil
}

// applyDefaults fills the leaves the operator left out of one encapsulation
// case with the defaults its YANG container declares. The map MUST be non-nil,
// because ApplyDefaults writes into it.
func (s tunnelSchema) applyDefaults(kind TunnelKind, caseMap map[string]any) error {
	if s.encapsulation == nil {
		return fmt.Errorf("tunnel: %s was never resolved", tunnelEncapSchemaPath)
	}
	node := s.encapsulation.Get(kind.String())
	if node == nil {
		return fmt.Errorf("tunnel: %s carries no case %q", tunnelEncapSchemaPath, kind)
	}
	config.ApplyDefaults(caseMap, node)
	return nil
}
