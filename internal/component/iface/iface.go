// Design: docs/features/interfaces.md — Interface plugin shared types
// Detail: register.go — plugin registration and config application
// Detail: backend.go — Backend interface and registry
// Detail: dispatch.go — package-level functions delegating to backend
// Detail: config.go — config parsing and declarative application
// Detail: validators.go — interface name validation and autocomplete
// Detail: migrate_linux.go — make-before-break interface migration
// Detail: discover.go — OS interface discovery and Ze type mapping

// Package iface implements the interface monitoring and management plugin.
//
// It manages OS network interfaces through a pluggable backend architecture.
// The Backend interface defines all OS-specific operations. The kernel backend
// (internal/plugins/iface/netlink) handles Linux. DHCP is a separate plugin
// (internal/plugins/iface/dhcp). All interface types use a JunOS-style
// two-layer model: physical interface + logical units.
package iface

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/component/plugin"
)

// ErrStaleInterfaceIndex signals that a backend's cached interface index no
// longer refers to the expected interface (for example, VPP reused a
// sw_if_index after an out-of-band delete and create). Callers MUST NOT mask
// this error as an already-gone removal.
var ErrStaleInterfaceIndex = errors.New("interface index no longer matches expected VPP interface")

// vppUnsetIndex is VPP's ~0 (uint32 max) unset sw_if_index sentinel.
const vppUnsetIndex int64 = int64(^uint32(0))

// Bus topic constants for interface events.
// Topics are hierarchical strings matching the Bus prefix subscription model.
const (
	// TopicPrefix is the shared prefix for all interface events.
	TopicPrefix = "interface/"

	// TopicCreated is published when an interface appears.
	TopicCreated = "interface/created"
	// TopicDeleted is published when an interface is removed.
	TopicDeleted = "interface/deleted"
	// TopicUp is published when link state transitions to up.
	TopicUp = "interface/up"
	// TopicDown is published when link state transitions to down.
	TopicDown = "interface/down"
	// TopicAddrAdded is published when an IP is assigned (DAD complete for IPv6).
	TopicAddrAdded = "interface/addr/added"
	// TopicAddrRemoved is published when an IP is removed.
	TopicAddrRemoved = "interface/addr/removed"

	// TopicDHCPLeaseAcquired is published when a DHCP lease is first obtained.
	TopicDHCPLeaseAcquired = "interface/dhcp/lease-acquired"
	// TopicDHCPLeaseRenewed is published when a DHCP lease is renewed.
	TopicDHCPLeaseRenewed = "interface/dhcp/lease-renewed"
	// TopicDHCPLeaseExpired is published when a DHCP lease expires.
	TopicDHCPLeaseExpired = "interface/dhcp/lease-expired"
)

// AddrPayload is the JSON payload for address events (addr/added, addr/removed).
// Field names use kebab-case per rules/json-format.md.
type AddrPayload struct {
	Name         string `json:"name"`
	Unit         int    `json:"unit"`
	Index        int    `json:"index"`
	Address      string `json:"address"`
	PrefixLength int    `json:"prefix-length"`
	Family       string `json:"family"`
	Managed      bool   `json:"managed"`
}

// linkPayload is the JSON payload for link events (created, deleted).
type linkPayload struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Index   int    `json:"index"`
	MTU     int    `json:"mtu"`
	Managed bool   `json:"managed"`
}

// statePayload is the JSON payload for state events (up, down).
type statePayload struct {
	Name  string `json:"name"`
	Index int    `json:"index"`
}

// MirrorState is one interface's live mirror as the dataplane holds it: the
// destination device of each direction, empty when that direction copies
// nothing. It is the answer Backend.ListMirrors gives, and it is deliberately
// the same shape as the mirror a unit asks for. A reconcile therefore compares
// the two with one equality rather than a rule per direction.
//
// Interface and both destinations are OS DEVICE names, never logical ze names.
// The dataplane knows only devices, and the reconcile resolves the config's
// selectors to devices before it compares.
type MirrorState struct {
	Interface string `json:"interface"`
	Ingress   string `json:"ingress,omitempty"`
	Egress    string `json:"egress,omitempty"`
}

// MirrorDestinationUnresolved is the MirrorState destination a backend reports
// when a mirror IS installed and the device it copies to cannot be named. The
// dataplane holds an index, and no device in this namespace answers to it.
//
// It is not a device name and ValidateIfaceName refuses it, so it can never
// equal a destination the configuration asks for. That is the point: a
// reconcile then sees live and desired disagree, and it retires the mirror. An
// empty destination would have hidden that disagreement by reporting "no mirror
// is installed" for one that is.
const MirrorDestinationUnresolved = "?"

// InterfaceStats holds interface traffic counters from the kernel.
type InterfaceStats struct {
	RxBytes     uint64 `json:"rx-bytes"`
	RxPackets   uint64 `json:"rx-packets"`
	RxErrors    uint64 `json:"rx-errors"`
	RxDropped   uint64 `json:"rx-dropped"`
	RxMulticast uint64 `json:"rx-multicast,omitempty"`
	TxBytes     uint64 `json:"tx-bytes"`
	TxPackets   uint64 `json:"tx-packets"`
	TxErrors    uint64 `json:"tx-errors"`
	TxDropped   uint64 `json:"tx-dropped"`
}

// DHCPPayload is the JSON payload for DHCP lease events.
// Field names use kebab-case per rules/json-format.md.
type DHCPPayload struct {
	Name         string   `json:"name"`
	Unit         string   `json:"unit"`
	Address      string   `json:"address"`
	PrefixLength int      `json:"prefix-length"`
	Router       string   `json:"router,omitempty"`
	DNS          string   `json:"dns,omitempty"`
	DNSAll       []string `json:"dns-all,omitempty"`
	NTPServers   []string `json:"ntp-servers,omitempty"`
	LeaseTime    int      `json:"lease-time"`
	// Delegated marks a DHCPv6 IA_PD prefix: Address and PrefixLength are
	// the delegated prefix, not an address installed on Name.
	Delegated bool `json:"delegated,omitempty"`
	// PreferredLifetime is the DHCPv6 preferred lifetime in seconds, beside
	// LeaseTime, the valid lifetime; 0xffffffff is infinite. Absent for DHCPv4.
	PreferredLifetime int `json:"preferred-lifetime,omitempty"`
	// Received is the Unix time in seconds of the Reply that set the
	// lifetimes. A consumer bounds what it derives by Received plus each
	// lifetime, never by the moment it read the event (RFC 9915 Section 6.3).
	Received int64 `json:"received,omitempty"`
}

// InterfaceInfo describes an OS network interface for display.
type InterfaceInfo struct {
	plugin.DataMarker
	Name string `json:"name"`
	// OsName is the OS/kernel device name. Today it equals Name; once a
	// resolver maps an operator-chosen logical name to a kernel device
	// (iface-resolve-2), Name carries the logical name and OsName keeps the
	// kernel device, so `show interface` shows both sides of the mapping.
	OsName string `json:"os-name,omitempty"`
	Index  int    `json:"index"`
	Type   string `json:"type"`
	// State is LinkStateUp or LinkStateDown from the kernel and VPP backends.
	State string `json:"state"`
	MTU   int    `json:"mtu"`
	MAC   string `json:"mac-address,omitempty"`
	// PermanentMAC is the NIC's factory/permanent hardware address
	// (IFLA_PERM_ADDRESS), distinct from the operational MAC which an
	// operator may override. Empty for virtual/created kinds that have no
	// permanent address.
	PermanentMAC string `json:"permanent-mac-address,omitempty"`
	// Alias is the kernel IFLA_IFALIAS link alias. ze's owned-device registry
	// writes "ze:owned:<owner>" here to mark plugin-owned macvlan devices it
	// manages; the reconcile orphan scan reads it back to detect owner release
	// and crash leftovers. Empty for links with no alias.
	Alias     string     `json:"alias,omitempty"`
	Addresses []AddrInfo `json:"addresses,omitempty"`
	// AddressesRead is true when the backend read the device's addresses into
	// Addresses, so an empty Addresses means the device holds none. It is
	// false on every GetLink answer from any backend, since GetLink never
	// reads addresses, and from a backend that cannot read them. Where it is false an empty Addresses means nothing:
	// ReadAddressState refuses such a read with ErrAddressesNotReported
	// rather than report every address gone.
	AddressesRead bool `json:"-"`
	// DADReported is true when the backend reports each IPv6 address's
	// Duplicate Address Detection outcome in AddrInfo.Tentative and
	// AddrInfo.DADFailed, so an address carrying neither flag completed DAD
	// and was found unique. It is false from a backend that reads addresses
	// but no DAD outcome (VPP) and wherever AddressesRead is false: there a
	// flagless address says nothing about DAD, and a reader MUST NOT take it
	// as unique.
	DADReported bool `json:"-"`
	// Stats is nil when the counters were not read (a backend with no stats
	// source, or a read that failed). A reader MUST NOT take nil as zero
	// counters; Backend.GetStats answers why the read failed.
	Stats *InterfaceStats `json:"stats,omitempty"`
	// CounterGeneration is an opaque raw-counter continuity token. Zero means
	// the backend does not report continuity. Linux changes it on netdevice
	// replacement, a raw counter decrease, or loss of link notification history.
	// It does not assert detection of an unreported driver reset whose counters
	// have already overtaken the previous raw snapshot.
	CounterGeneration uint64 `json:"counter-generation,omitempty"`
	ParentIndex       int    `json:"parent-index,omitempty"`
	// MasterIndex is the index of the aggregating device this one is a member
	// of (IFLA_MASTER): the bridge it is a port of, the bond it is enslaved to,
	// or the VRF device of its network instance. Zero when the device is a
	// member of none. An aggregator takes its
	// hardware address from a member, so this is what tells a hardware selector
	// which of the two devices carrying one address owns it (devicesWithMAC).
	MasterIndex int `json:"master-index,omitempty"`
	// PeerIndex is the index of the other end of a veth. Zero means that the other end is in
	// another network namespace, that the link is no veth, or that the backend does not read it.
	PeerIndex int `json:"-"`
	// MacvlanMode is the delivery mode ("bridge"/"private") read back for a
	// macvlan device, so the owned-device reconcile can detect a mode drift
	// (e.g. a device created by an older binary in the wrong mode). Empty for
	// non-macvlan links and backends that do not report it.
	MacvlanMode string `json:"macvlan-mode,omitempty"`
	VlanID      int    `json:"vlan-id,omitempty"`
	Promisc     bool   `json:"promiscuous,omitempty"`
	// 802.1p QoS maps reported by the kernel for VLAN sub-interfaces
	// (IEEE 802.1Q PCP, 0-7). nil when unconfigured.
	IngressQoSMap map[uint32]uint32 `json:"ingress-qos-map,omitempty"` // received PCP -> internal priority
	EgressQoSMap  map[uint32]uint32 `json:"egress-qos-map,omitempty"`  // internal priority -> transmitted PCP
	// QoSMapsRead is true when the backend read a VLAN's two QoS maps into
	// IngressQoSMap and EgressQoSMap, so a nil map means the VLAN holds none.
	// Where it is false a nil map means nothing, and the apply MUST NOT take
	// it as an empty installed map.
	QoSMapsRead bool `json:"-"`
	// LooseBinding is true for a VLAN that does not follow its parent up and down
	// (VLAN_FLAG_LOOSE_BINDING). It is false from a backend that does not read it.
	LooseBinding bool `json:"-"`
	// AdminState is the administrative state (IFF_UP on Linux, ADMIN_UP on
	// VPP) the backend read. State is the operational one, and the two
	// differ: a bridge with no carrier is administratively up and
	// operationally down. The apply decides whether to bring a device up from
	// this field, never from State.
	AdminState AdminState `json:"-"`
	// BridgeSTP is the spanning-tree state a bridge reports, read so the apply
	// writes STP only when it differs. BridgeSTPUnreported on every other
	// link kind and from a backend that does not read it.
	BridgeSTP BridgeSTP `json:"-"`
	// Bond carries live bond and 802.3ad LACP state for bond links.
	Bond *BondInfo `json:"bond,omitempty"`
}

// AdminState is a device's administrative state as a backend read it. The
// zero value is AdminStateUnreported: a backend that did not read it says so,
// and a reader MUST NOT take that as either state.
type AdminState uint8

// The AdminState values.
const (
	AdminStateUnreported AdminState = iota
	AdminStateUp
	AdminStateDown
)

// BridgeSTP is a bridge's spanning-tree state as a backend read it. The zero
// value is BridgeSTPUnreported, so a backend that did not read it cannot be
// taken to report STP off.
type BridgeSTP uint8

// The BridgeSTP values. BridgeSTPOn covers the kernel's own STP and a
// user-space one (stp_state 1 and 2): the kernel treats a request to enable
// STP as satisfied by either (net/bridge/br_stp_if.c br_stp_set_enabled).
const (
	BridgeSTPUnreported BridgeSTP = iota
	BridgeSTPOff
	BridgeSTPOn
)

// BridgeSTPFor returns the BridgeSTP value that means enabled.
func BridgeSTPFor(enabled bool) BridgeSTP {
	if enabled {
		return BridgeSTPOn
	}
	return BridgeSTPOff
}

// The InterfaceInfo.State values the kernel and VPP backends report. The
// kernel backend reports up for IF_OPER_UP, and for IF_OPER_UNKNOWN with
// IFF_UP; VPP reports up for an admin-up interface. Every other state is down.
const (
	LinkStateUp   = "up"
	LinkStateDown = "down"
)

// AddrInfo describes an IP address assigned to an interface.
type AddrInfo struct {
	Address      string `json:"address"`
	PrefixLength int    `json:"prefix-length"`
	Family       string `json:"family"`
	// LinkLocal is true for an IPv6 link-local (fe80::/10) address. It is set
	// by the resolver's Addresses() classifier so consumers (IS-IS) can split
	// v6 link-local from v6 global without re-parsing each address. Always
	// false for IPv4. Omitted from JSON when false.
	LinkLocal bool `json:"link-local,omitempty"`
	// Tentative is true while an IPv6 address is still completing Duplicate
	// Address Detection (kernel IFA_F_TENTATIVE). OSPFv3 prefers a DAD-complete
	// link-local over a tentative one as its source (falling back to a tentative
	// address only when the interface has no other link-local).
	// Always false for IPv4. Omitted from JSON when false.
	Tentative bool `json:"tentative,omitempty"`
	// DADFailed is true when Duplicate Address Detection found the IPv6
	// address in use by another node on the link (kernel IFA_F_DADFAILED).
	// The DHCPv6 client declines such a lease (RFC 9915 Section 18.2.10.1).
	// A backend that reports no DAD outcome leaves it false and says so in
	// InterfaceInfo.DADReported. Always false for IPv4.
	// Omitted from JSON when false.
	DADFailed bool `json:"dad-failed,omitempty"`
	// Origin classifies how the kernel assigned the address, so status/CLI can
	// distinguish a stateless-autoconfigured (SLAAC/RA) address from a static
	// one (spec followup-subsystem AC-6). One of:
	//   "static"    - permanent, operator/kernel-configured (IFA_F_PERMANENT)
	//   "slaac"     - IPv6 SLAAC from a Router Advertisement (RFC 4862)
	//   "temporary" - IPv6 SLAAC privacy/temporary address (RFC 4941, IFA_F_TEMPORARY)
	//   "dynamic"   - non-permanent IPv4 (e.g. DHCP)
	// Empty when unknown (non-Linux, or not captured). Omitted from JSON when empty.
	Origin string `json:"origin,omitempty"`
	// Settings are the label, the peer, the scope and noprefixroute of the address in the words of
	// `ip address add`, each only when it is not the default. A commit that fails warns that it
	// gives an address back without them. Empty when the backend does not read them.
	Settings string `json:"-"`
	// ValidLifetime / PreferredLifetime are the kernel address lifetimes in
	// seconds an RA/lease carries (SLAAC/DHCP). Zero for a permanent address or
	// an infinite lifetime, and omitted from JSON. Non-zero values let an
	// operator see the remaining RA lease on a tracked SLAAC address.
	ValidLifetime     uint32 `json:"valid-lifetime,omitempty"`
	PreferredLifetime uint32 `json:"preferred-lifetime,omitempty"`
}

// Binding is the value snapshot the resolver returns from Resolve. It is a
// pure value type -- it carries NO netlink.Link or *net.Interface -- so a
// consumer that holds a logical interface name (IS-IS, PPPoE, ...) gets the
// ifindex/MAC/MTU it needs without coupling to the kernel backend
// (rules/plugin-design.md cross-boundary value types). It carries the
// backend-typed index (reachable via VPPIndex, KernelIndex, or LinkIdentity)
// plus the os-name, hardware addresses, MTU, and operational state.
type Binding struct {
	// Ifindex is the resolved interface index within backend's namespace.
	// Callers MUST extract typed indices via VPPIndex, KernelIndex, or
	// LinkIdentity rather than reading this field directly.
	Ifindex int
	logical string
	backend string
	// OsName is the kernel device name the logical name resolved to via the
	// os-name selector (defaulting to the logical name itself).
	OsName string
	// Alias is an observed native marker, never a capability.
	Alias string
	// OperMAC is the current (operational) hardware address, which an operator
	// may have overridden.
	OperMAC string
	// PermMAC is the permanent/factory hardware address (IFLA_PERM_ADDRESS),
	// empty for virtual/created kinds that have none.
	PermMAC string
	// MTU is the device MTU.
	MTU int
	// State is the operational state ("up", "down", ...).
	State string
}

// LinkIdentity is an opaque, comparable value identifying a link within its
// backend namespace. Callers compare identities with == (or Binding.SameLink)
// to detect link recreation without reading a raw integer index.
type LinkIdentity struct {
	backend string
	index   int
}

// NewTestBinding constructs a Binding carrying the given logical name, OS
// device name, backend name, and index for tests outside package iface.
func NewTestBinding(logical, osName, backend string, index int) Binding {
	return Binding{
		Ifindex: index,
		logical: logical,
		backend: backend,
		OsName:  osName,
	}
}

// interfaceLabel formats the interface name for Binding error messages.
func (b Binding) interfaceLabel() string {
	if b.logical != "" {
		if b.OsName == "" {
			return b.logical
		}
		if b.OsName == b.logical {
			return b.logical
		}
		return b.logical + " (" + b.OsName + ")"
	}
	if b.OsName != "" {
		return b.OsName
	}
	return "<unknown>"
}

// VPPIndex returns the VPP sw_if_index carried by b. It rejects bindings from
// any other or unset backend, index 0 (VPP local0), negative indices, and
// values at or above VPP's unset sentinel (^uint32(0)).
func (b Binding) VPPIndex() (uint32, error) {
	if b.backend != vppBackendName {
		return 0, fmt.Errorf("iface: interface %q needs backend %q for VPP index, got backend %q",
			b.interfaceLabel(), vppBackendName, b.backend)
	}
	if b.Ifindex <= 0 {
		return 0, fmt.Errorf("iface: interface %q on backend %q has invalid VPP sw_if_index %d (must be > 0)",
			b.interfaceLabel(), b.backend, b.Ifindex)
	}
	if int64(b.Ifindex) >= vppUnsetIndex {
		return 0, fmt.Errorf("iface: interface %q on backend %q has out-of-range VPP sw_if_index %d (must be < %d)",
			b.interfaceLabel(), b.backend, b.Ifindex, vppUnsetIndex)
	}
	return uint32(b.Ifindex), nil
}

// KernelIndex returns the Linux kernel interface index carried by b. It rejects
// bindings from any other or unset backend and any index <= 0.
func (b Binding) KernelIndex() (int, error) {
	if b.backend != kernelBackendName {
		return 0, fmt.Errorf("iface: interface %q needs backend %q for kernel index, got backend %q",
			b.interfaceLabel(), kernelBackendName, b.backend)
	}
	if b.Ifindex <= 0 {
		return 0, fmt.Errorf("iface: interface %q on backend %q has invalid kernel ifindex %d (must be > 0)",
			b.interfaceLabel(), b.backend, b.Ifindex)
	}
	return b.Ifindex, nil
}

// LinkIdentity returns the backend-scoped identity of b.
func (b Binding) LinkIdentity() LinkIdentity {
	return LinkIdentity{backend: b.backend, index: b.Ifindex}
}

// SameLink reports whether ev refers to the same backend link as b. Returns
// false when either side carries an invalid (<= 0) index or another backend.
func (b Binding) SameLink(ev LinkEvent) bool {
	if b.Ifindex <= 0 {
		return false
	}
	if ev.Index <= 0 {
		return false
	}
	return b.LinkIdentity() == ev.LinkIdentity()
}

// LinkEventKind classifies a resolver LinkEvent.
type LinkEventKind string

const (
	// LinkAppeared signals the subscribed interface was created (first seen).
	LinkAppeared LinkEventKind = "appeared"
	// LinkUp signals the subscribed interface transitioned to up.
	LinkUp LinkEventKind = "up"
	// LinkDown signals the subscribed interface went down or was removed
	// (RTM_DELLINK arrives from the monitor as a down event).
	LinkDown LinkEventKind = "down"
)

// LinkEvent is delivered on a Subscribe channel when the link state of the
// subscribed logical name changes. It lets async consumers (IS-IS circuit
// lifecycle, LDP, DHCP) react to an interface appearing or going up/down
// instead of polling. Name is the logical name the consumer subscribed with,
// even when an os-name selector maps it to a different kernel device.
type LinkEvent struct {
	Name    string
	Kind    LinkEventKind
	Index   int
	backend string
}

// NewTestLinkEvent constructs a LinkEvent carrying backend provenance for
// tests outside package iface.
func NewTestLinkEvent(name string, kind LinkEventKind, backend string, index int) LinkEvent {
	return LinkEvent{Name: name, Kind: kind, Index: index, backend: backend}
}

// LinkIdentity returns the backend-scoped identity of the link described by e.
func (e LinkEvent) LinkIdentity() LinkIdentity {
	return LinkIdentity{backend: e.backend, index: e.Index}
}

// RouteInfo describes a routing table entry. Used by ListRoutes for
// stale route cleanup after suppressing kernel RA default routes.
type RouteInfo struct {
	Destination string `json:"destination"` // CIDR (e.g., "::/0")
	Gateway     string `json:"gateway"`     // next-hop IP
	Metric      int    `json:"metric"`
}

// NeighborInfo describes a kernel neighbor-table entry (IPv4 ARP or
// IPv6 ND). Backends produce this shape from their respective neighbor
// sources (rtnetlink NeighList on Linux; GoVPP ip_neighbor_dump on VPP;
// unsupported elsewhere). See Backend.ListNeighbors.
type NeighborInfo struct {
	Address string `json:"address"`               // IP address
	MAC     string `json:"mac-address,omitempty"` // hardware address (may be empty for INCOMPLETE/FAILED)
	Device  string `json:"device"`                // interface name (resolved from link index)
	Family  string `json:"family"`                // "ipv4" or "ipv6"
	State   string `json:"state"`                 // reachable, stale, delay, probe, failed, permanent, noarp, incomplete
}

// Neighbor family selector for Backend.ListNeighbors. The backend
// translates to its native family constant; 0 means both families.
const (
	NeighborFamilyAny  = 0
	NeighborFamilyIPv4 = 4
	NeighborFamilyIPv6 = 6
)

// Neighbor family tokens an operator types in `show neighbor | limit family <af>`
// and `ze interface neighbors`. enum_model_test.go verifies ParseNeighborFamily
// accepts every token here and refuses unknown ones.
const (
	neighborTokenIPv4 = "ipv4"
	neighborTokenIPv6 = "ipv6"
	neighborTokenAny  = "any"
	neighborTokenAll  = "all"
)

// neighborFamilyTokens pairs each token with its selector, in the order an
// operator reads them. ParseNeighborFamily and NeighborFamilyTokens both read
// it, so the words a hint lists are the words the parser accepts.
var neighborFamilyTokens = [...]struct {
	token  string
	family int
}{
	{neighborTokenIPv4, NeighborFamilyIPv4},
	{neighborTokenIPv6, NeighborFamilyIPv6},
	{neighborTokenAny, NeighborFamilyAny},
	{neighborTokenAll, NeighborFamilyAny},
}

// ParseNeighborFamily answers the neighbor family selector for the token an
// operator typed, and false when the token names no family.
//
// This is the only reader of those tokens. `ze interface neighbors` and the
// `show neighbor` RPC handler both call it, so the two surfaces cannot come to
// answer differently about one word, which they could while each held its own
// switch over the same four.
//
// The selector that comes back with false is NeighborFamilyAny, which is also a
// legitimate answer, so a caller MUST read the bool rather than the selector.
func ParseNeighborFamily(token string) (int, bool) {
	for _, entry := range neighborFamilyTokens {
		if entry.token == token {
			return entry.family, true
		}
	}
	return NeighborFamilyAny, false
}

// NeighborFamilyTokens returns every token ParseNeighborFamily accepts, in the
// order an operator reads them, for the hints and refusals that list them.
func NeighborFamilyTokens() []string {
	tokens := make([]string, 0, len(neighborFamilyTokens))
	for _, entry := range neighborFamilyTokens {
		tokens = append(tokens, entry.token)
	}
	return tokens
}

// KernelRoute describes one entry in the kernel's routing table, dumped
// by Backend.ListKernelRoutes. Unlike RouteInfo (which is per-interface,
// used by IPv6 RA default-route cleanup), this shape covers every route
// the kernel can report: protocol, metric, device, and source-address
// fields.
//
// Its JSON keys name the prefix, gateway and egress interface `prefix`,
// `next-hop` and `interface`: the core row fields `show rib` and
// `show route lookup` use, so one key means one thing across the route
// commands. The Go field names predate that vocabulary and are kept,
// because the key is the contract the `show route` answer carries.
//
// The `protocol` field renders the numeric rtm_protocol as a name, and
// an operator reads it in `show route` and on the web IP Routes page.
// A route Ze installed is named by its producer, from rtproto.Name:
// ze-fib, ze-static, ze-policy-route, or ze-iface for the interface
// layer (DHCP, RA, PPPoE and PPP routes, which carried the kernel's own
// "boot" until Ze started stamping them). Another producer's route is
// named from the well-known RTPROT_* values, which rtProtoNames
// (internal/plugins/iface/netlink/route_linux.go) holds keyed by the
// golang.org/x/sys/unix constants. Anything else surfaces as the decimal
// number, so the operator still gets a disambiguating hint.
//
// The names are not repeated here. A copy of that map's contents in this
// comment is what let 42 read as "ra" until 2026-08-11: the wrong number
// and the prose agreeing with each other proved nothing about either.
type KernelRoute struct {
	Destination string `json:"prefix"`              // CIDR (e.g., "10.0.0.0/8", "::/0", "default")
	NextHop     string `json:"next-hop,omitempty"`  // gateway IP; absent for connected routes
	Device      string `json:"interface,omitempty"` // egress interface name
	Protocol    string `json:"protocol"`            // producer name (ze-iface, bgp, kernel, ...) or decimal
	Metric      int    `json:"metric"`
	Family      string `json:"family"`           // "ipv4" or "ipv6"
	Source      string `json:"source,omitempty"` // IFA_LOCAL-style preferred source, if set
}

// RouterEventPayload is the JSON payload for router discovery/loss events.
// The netlink monitor announces a router when the kernel writes the default route it learned
// from a Router Advertisement, when a router that did not answer is heard again, and when the
// neighbor entry of a router that the kernel has a route for gets the router flag back. Cause
// says why one is lost. A lifetime that is refreshed or ends causes no event: a reader that
// needs it reads the routes (RouterBackend).
type RouterEventPayload struct {
	Name     string `json:"name"`      // interface name
	RouterIP string `json:"router-ip"` // link-local address of the router
	// Cause is for a lost router only.
	Cause RouterLostCause `json:"cause,omitempty"`
}

// RouterLostCause says why the monitor announces that a router is lost.
type RouterLostCause string

const (
	// RouterRouteDeleted says that the kernel deleted the default route through the router: it
	// advertised a Router Lifetime of 0, its lifetime ended, it became a host, or the link was
	// set down or moved. For a host RouterBecameHost comes too, before it or after it.
	RouterRouteDeleted RouterLostCause = "route-deleted"
	// RouterUnreachable says that the router no longer answers with the link up. The kernel
	// keeps its route.
	RouterUnreachable RouterLostCause = "unreachable"
	// RouterBecameHost says that the router is a host now: its neighbor entry lost the router
	// flag, or it answered without it (RFC 4861 Section 7.3.3). The kernel can still have its
	// route. The flag that comes back ends this, and so does a new route of the kernel.
	RouterBecameHost RouterLostCause = "became-host"
	// RouterDeviceDeleted says that the interface is deleted.
	RouterDeviceDeleted RouterLostCause = "device-deleted"
)

// InterfaceRate holds computed per-second rates and the raw stats snapshot
// for a single interface. Produced by the rate tracker goroutine.
type InterfaceRate struct {
	plugin.DataMarker
	Name  string          `json:"name"`
	RxBps float64         `json:"rx-bps"`
	TxBps float64         `json:"tx-bps"`
	RxPps float64         `json:"rx-pps"`
	TxPps float64         `json:"tx-pps"`
	Stats *InterfaceStats `json:"stats,omitempty"`
}

// DiscoveredInterface describes an OS network interface found during discovery.
// Used by ze init to generate initial interface config and by the MAC address
// validator for autocomplete suggestions.
//
// Wireguard is set only for Type == "wireguard" entries; it carries the
// kernel-reported private key, listen port, firewall mark, and peer list so
// ze init can emit a complete wireguard config block from a manually-created
// netdev. Sensitive fields (PrivateKey, peer PresharedKey) are plaintext at
// this layer -- the emitter is responsible for passing them through
// secret.Encode before writing them to the config file.
type DiscoveredInterface struct {
	plugin.DataMarker
	Name string `json:"name"`
	Type string `json:"type"`
	MAC  string `json:"mac-address,omitempty"`
	// PermanentMAC is the NIC's factory address (IFLA_PERM_ADDRESS), empty for
	// the kinds that report none. It is the identity the emitted config binds
	// an ethernet by, because it survives a kernel rename and an operational
	// MAC override, which the name and the current address do not (emit.go).
	PermanentMAC string `json:"permanent-mac-address,omitempty"`
	// Master is the name of the bridge or bond this device is a member of
	// (IFLA_MASTER), empty when it is a member of none, or "ifindex <n>" when
	// that device was not in the same listing. Alias is the kernel link alias
	// (IFLA_IFALIAS), empty when none is set. Both hint at the program that
	// owns the device, which `ze init --confirm` shows before it asks; they
	// stay out of the `ze interface scan` answer.
	Master    string         `json:"-"`
	Alias     string         `json:"-"`
	Wireguard *WireguardSpec `json:"-"`
	XFRM      *XFRMInfo      `json:"-"`
}
