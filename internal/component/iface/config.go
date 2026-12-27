// Design: docs/features/interfaces.md -- Interface config parsing and application
// Overview: iface.go -- shared types and topic constants
// Related: backend.go -- Backend interface used for application
// Related: register.go -- OnConfigure calls applyConfig
// Related: config_apply.go -- reconciliation and application
// Related: config_sysctl.go -- sysctl and mirror application

package iface

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/cos"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var (
	errMissingEncapsulationBlock           = errors.New("missing encapsulation block")
	errEncapsulationBlockHasNoKindSelected = errors.New("encapsulation block has no kind selected")
	errLocalIpAndLocalInterfaceAre         = errors.New("local ip and local interface are mutually exclusive")
	errLocalIpOrLocalInterfaceRequired     = errors.New("local ip or local interface required")
	errEmptyWireguardEntry                 = errors.New("empty wireguard entry")
	errPrivateKeyIsRequired                = errors.New("private-key is required")
	errEmptyXFRMEntry                      = errors.New("empty xfrm entry")
	errXFRMIfIDRequired                    = errors.New("if-id is required for xfrm interfaces")
	errXFRMIfIDZero                        = errors.New("if-id must be non-zero (0 means unset)")

	errEmptyPeerEntry         = errors.New("empty peer entry")
	errPublicKeyIsRequired    = errors.New("public-key is required")
	errEndpointHasIpButNoPort = errors.New("endpoint has ip but no port")
	errEndpointHasPortButNoIp = errors.New("endpoint has port but no ip")
)

// yangTrue is the string representation of boolean true in YANG config JSON.
const yangTrue = "true"

// ifaceConfig is the parsed representation of the interface config section.
type ifaceConfig struct {
	Backend            string
	DHCPAuto           bool // auto-discover first ethernet for DHCP
	Ethernet           []ifaceEntry
	Dummy              []ifaceEntry
	Veth               []vethEntry
	CrossConnect       []crossConnect
	Bond               []bondEntry
	Bridge             []bridgeEntry
	Tunnel             []tunnelEntry
	Wireguard          []wireguardEntry
	XFRM               []xfrmEntry
	PPPoEClient        []pppoeClientEntry
	Loopback           *loopbackEntry
	Instances          *networkinstance.Registry // the named network instances; nil holds none (instance_config.go)
	VPPMainTableID     uint32                    // fib.vpp.table-id (0 when omitted); owned by fib-vpp
	VPPLCPHostMirrored bool                      // true when vpp omitted or lcp.enabled != false && lcp.netns == ""
	FibKernelEnabled   bool                      // true when a non-empty fib/kernel section was delivered
	PolicyNames        []policyInterface         // the interfaces the policy routes name (running_config.go)
	previousManaged    map[string]bool           // runtime-only: names Ze managed before this apply
	held               heldInterfaces            // runtime-only: the kernel before the commit of this config (adopted.go)
	undone             bool                      // runtime-only: the commit of this config is being undone, so what held names stays
	adopts             *adoption                 // runtime-only: what the commit of this config takes over (adoption.go)
	returning          *adoption                 // runtime-only: what a start with this config gives back (adoption_store.go)
	nameRefusal        *nameRefusal              // runtime-only: a refusal that waits for the verify of the operations (freed_names.go)
	removals           *wholeDevices             // runtime-only: what the interfaces were before the commit deleted the first one (instance_operation.go)
	backendRefusal     error                     // runtime-only: the same, for a commit that also changes the backend (backend_switch.go)
}

// osNameMap returns the logical-name -> os-name overrides for every ethernet
// entry that sets the os-name selector. Ethernet is the matched physical kind:
// it binds to a pre-existing kernel device, so an operator may alias a logical
// name to a different OS device name. Created kinds (dummy/veth/bridge/tunnel/
// wireguard/xfrm) are created by Ze under the logical name, so they are never
// aliased here. Entries without os-name are omitted; the resolver defaults
// them to the logical name (so every name == os-name config resolves
// unchanged).
func (c *ifaceConfig) osNameMap() map[string]string {
	if c == nil {
		return nil
	}
	out := make(map[string]string)
	for i := range c.Ethernet {
		e := &c.Ethernet[i]
		if e.OSName != "" && e.OSName != e.Name {
			out[e.Name] = e.OSName
		}
	}
	return out
}

// permMACMap returns the logical-name -> match-MAC selector for every ethernet
// entry that sets mac/match. Same scope as osNameMap: ethernet is the matched
// physical kind, so only it can be bound to a pre-existing kernel device by its
// hardware MAC. The resolver matches the device's permanent (factory) MAC when
// it reports one and falls back to the current MAC otherwise, so the value is
// passed through verbatim (normalization happens in the resolver). Entries
// without mac/match are omitted.
func (c *ifaceConfig) permMACMap() map[string]string {
	if c == nil {
		return nil
	}
	out := make(map[string]string)
	for i := range c.Ethernet {
		e := &c.Ethernet[i]
		if e.MatchMAC != "" {
			out[e.Name] = e.MatchMAC
		}
	}
	return out
}

// tunnelEntry represents a configured tunnel interface. The Spec carries
// the encapsulation kind plus per-kind parameters; the embedded ifaceEntry
// carries the shared physical and unit fields (mtu, mac, addresses).
type tunnelEntry struct {
	ifaceEntry
	Spec TunnelSpec
}

// xfrmEntry represents a configured XFRM interface. The Spec carries the
// if_id and optional parent device; the embedded ifaceEntry carries the
// shared common and unit fields (mtu, addresses).
type xfrmEntry struct {
	ifaceEntry
	Spec XFRMSpec
}

// wireguardEntry represents a configured wireguard interface. The Spec
// carries the wireguard-specific parameters and peer list; the embedded
// ifaceEntry carries the shared common and unit fields inherited via the
// interface-common and interface-unit YANG groupings.
type wireguardEntry struct {
	ifaceEntry
	Spec WireguardSpec
}

// pppoeClientEntry represents a configured PPPoE client interface.
// The PPP session is created dynamically via PPPoE discovery and LCP/NCP
// negotiation; addresses are assigned by the server via IPCP/IPv6CP.
type pppoeClientEntry struct {
	Name            string
	SourceInterface string
	Username        string
	AuthSecret      string //nolint:gosec // not a hardcoded credential; parsed from ze:sensitive YANG leaf
	ServiceName     string
	ACName          string
	NoDefaultRoute  bool
	MTU             int
	Disable         bool
	// RoutePriority is the kernel route metric of the default route the
	// session installs, defaultLearnedRouteMetric unless the operator wrote
	// the leaf. A PPPoE default is learned from the access concentrator, so
	// it ranks with the other learned defaults rather than at metric 0.
	RoutePriority int
	// Timing carries the LCP, IPv6CP, keepalive and reconnect leaves, defaults included:
	// parsePPPoEClientEntry applies the YANG defaults before it reads them.
	Timing PPPoEClientTiming
	// IPv6 is the ipv6 container; its zero value negotiates no IPv6CP.
	IPv6 PPPoEClientIPv6
}

// ifaceEntry represents a configured interface (ethernet or dummy).
type ifaceEntry struct {
	Name string
	// path is the config path of the entry when that is not interface <kind> <name>.
	path       string
	OSName     string // os-name selector: kernel device this logical name maps to (empty = name itself)
	MatchMAC   string // mac/match selector: bind to the kernel device carrying this MAC (empty = no MAC match)
	MTU        int
	MACAddress string
	Disable    bool
	Offload    *offloadConfig
	Units      []unitEntry
}

// offloadConfig holds per-interface ethtool offload and sysfs steering
// settings. Pointer fields: nil = not configured (preserve OS default),
// non-nil = set explicitly. Matches ipv4Settings/ipv6Settings three-state pattern.
type offloadConfig struct {
	GRO         *bool
	GSO         *bool
	SG          *bool
	TSO         *bool
	LRO         *bool
	HWTCOffload *bool
	RPS         *bool
	RFS         *bool
}

// vethEntry extends ifaceEntry with a peer name.
type vethEntry struct {
	ifaceEntry
	Peer string
}

// peerDevice answers the device of the other end, which the config can leave out.
func (e *vethEntry) peerDevice() string {
	if e.Peer == "" {
		return e.Name + "-peer"
	}
	return e.Peer
}

// vethPeer answers the other end of the veth called name, or "" when no veth has that name.
func (cfg *ifaceConfig) vethPeer(name string) string {
	for i := range cfg.Veth {
		if cfg.Veth[i].Name == name {
			return cfg.Veth[i].peerDevice()
		}
	}
	return ""
}

// bridgeEntry extends ifaceEntry with bridge-specific config.
type bridgeEntry struct {
	ifaceEntry
	STP     bool
	Members []string
}

// loopbackEntry has units only (no physical properties).
type loopbackEntry struct {
	Units []unitEntry
}

// defaultLearnedRouteMetric is the kernel route metric of a default route the
// interface layer learns from the network: a DHCPv4 lease, a router
// advertisement, or a PPPoE session. It repeats the default the route-priority
// leaves declare in yang/ze-iface-conf.yang, because the config tree delivers
// only what the operator wrote: an absent leaf arrives as an absent key, never
// as its schema default.
//
// 254 ranks a learned default below every route an operator or a routing
// protocol produces, the way rib/distance
// (internal/component/sysrib/yang/ze-rib-conf.yang) ranks connected 5, static
// 10, ebgp 20, ospf 110, isis 115 and ibgp 200. It is also the administrative
// distance a Cisco IOS DHCP client gives the default route it learns, which is
// the same ranking decision on another vendor. The interface layer programs the kernel
// directly and never consults that table, so this constant is the iface side
// of the same ordering, not a reader of it.
//
// The number matters beyond ranking: ze installs a learned default with
// RouteReplace, which matches on destination, metric and table and takes no
// protocol, so a learned default at metric 0 OVERWRITES an operator's static
// default at metric 0, gateway included. Two defaults at different metrics
// coexist instead, and the lower one wins.
const defaultLearnedRouteMetric = 254

// maxRoutePriority is the largest metric a route-priority leaf accepts. It
// repeats the range those leaves declare in yang/ze-iface-conf.yang: 1024 below
// the uint32 ceiling, so the link-down metric (base + deprioritizedMetric) still
// fits the netlink attribute. It is uint64 so the comparison holds its value on
// a build whose int is 32 bits, where the constant does not fit an int at all.
const maxRoutePriority uint64 = 4294966271

// unitEntry represents a logical unit on an interface.
type unitEntry struct {
	Label     string
	VLANID    int
	Addresses []string
	Disable   bool
	// RoutePriority is the kernel route metric for the default routes this
	// unit learns (DHCP, PPPoE). It holds defaultLearnedRouteMetric unless
	// the operator wrote the leaf, so a learned default never lands on the
	// metric an operator's static default occupies.
	RoutePriority int
	// RoutePrioritySet says the operator wrote route-priority on this unit.
	// It separates "the operator asked ze to own the default routes of this
	// interface" from "this is the metric a learned route takes", which the
	// value alone can no longer express now that its default is non-zero.
	RoutePrioritySet bool
	SysctlProfiles   []string
	IPv4             *ipv4Settings
	IPv6             *ipv6Settings
	MirrorIngress    string // destination interface name, empty = not configured
	MirrorEgress     string
	MPLSEnable       *bool // enable MPLS label input (net.mpls.conf.<iface>.input)
	// 802.1p QoS maps (IEEE 802.1Q PCP, 3 bits). nil = not configured,
	// no netlink attribute sent. Keys and values are 0-7. A map taken from a
	// class-of-service profile is set only by resolveUnitQoS.
	IngressQoSMap map[uint32]uint32 // received PCP -> internal priority
	EgressQoSMap  map[uint32]uint32 // internal priority -> transmitted PCP
	// CoSRef is the unit's class-of-service reference as written, resolved
	// into the two maps above by resolveUnitQoS.
	CoSRef unitCoSRef
}

// unitCoSRef is a unit's class-of-service reference: the interface-level
// profile it inherits and its own, either empty when not written.
type unitCoSRef struct {
	parent string
	unit   string
}

// dhcpUnitConfig holds DHCPv4 client settings parsed from the YANG
// "dhcp" container inside the ipv4 family container.
type dhcpUnitConfig struct {
	Enabled  bool
	Hostname string
	ClientID string
}

// dhcpv6UnitConfig holds DHCPv6 client settings parsed from the YANG
// "dhcpv6" container inside the ipv6 family container.
type dhcpv6UnitConfig struct {
	Enabled     bool
	PDRequested bool // the pd container is configured: ze requests a delegated prefix
	PDLength    int  // 0 = no length hint (server decides)
	DUID        string
}

type rpfMode int

const (
	rpfModeDisable rpfMode = 0
	rpfModeStrict  rpfMode = 1
	rpfModeLoose   rpfMode = 2
)

func parseRPFMode(s string) (rpfMode, bool) {
	// enumeration: gated by TestRPFModesMatchTheModel
	switch s {
	case "disable":
		return rpfModeDisable, true
	case "strict":
		return rpfModeStrict, true
	case "loose":
		return rpfModeLoose, true
	default:
		return 0, false
	}
}

func (m rpfMode) rpfSysctlValue() int {
	return int(m)
}

// ipv4Settings holds per-interface IPv4 configuration: addresses and sysctl knobs.
// Pointer fields: nil = not configured (leave OS default), non-nil = set.
type ipv4Settings struct {
	Addresses []string
	// Unnumbered names the donor interface whose IPv4 address this unit
	// borrows as a /32 (unnumbered.go). Empty means a numbered unit.
	Unnumbered string
	// UnnumberedSource is the donor address the operator chose. The zero
	// Addr means "the donor's first address", never an address to install.
	UnnumberedSource netip.Addr
	// UnnumberedAddress is the donor address resolveUnnumbered picked. It is
	// valid only after resolution, and only when Unnumbered is set.
	UnnumberedAddress netip.Addr
	Forwarding        *bool
	ArpFilter         *bool
	ArpAccept         *bool
	ProxyARP          *bool
	ArpAnnounce       *int
	ArpIgnore         *int
	RPFCheck          *rpfMode
	DHCP              *dhcpUnitConfig
}

// ipv6Settings holds per-interface IPv6 configuration: addresses and sysctl knobs.
type ipv6Settings struct {
	Addresses  []string
	DHCPv6     *dhcpv6UnitConfig
	Autoconf   *bool
	AcceptRA   *int
	Forwarding *bool
	RPFCheck   *rpfMode
	// RouterAdvertisement is the send side: what this unit advertises to hosts
	// on the link. AcceptRA above is the receive side. See config_ra.go.
	RouterAdvertisement *raUnitConfig
	// DelegatedPrefixes are the WAN delegations this unit takes a /64 from.
	// See delegated_prefix.go.
	DelegatedPrefixes []delegatedPrefixConfig
}

// parseIfaceSections finds the "interface" section and parses it without
// resolving cross-section references (class-of-service profiles or policy
// address groups). Used by callers that receive only the interface root
// (operation decomposition, unnumbered unit inspection). Returns a default
// config if no interface section is present. Parse errors propagate to the
// caller rather than silently applying a default.
func parseIfaceSections(sections []sdk.ConfigSection) (*ifaceConfig, error) {
	for _, s := range sections {
		if s.Root != configRootInterface {
			continue
		}
		cfg, err := parseIfaceConfig(s.Data)
		if err != nil {
			return nil, err
		}
		return cfg, nil
	}
	return &ifaceConfig{Backend: defaultBackendName}, nil
}

// parseIfaceSectionsWithGroups finds the "interface" section and parses it,
// resolving WireGuard peer allowed-ips against groups.
func parseIfaceSectionsWithGroups(sections []sdk.ConfigSection, groups policygroup.Lookup) (*ifaceConfig, error) {
	for _, s := range sections {
		if s.Root != configRootInterface {
			continue
		}
		cfg, err := parseIfaceConfigWithOptions(s.Data, groups, true)
		if err != nil {
			return nil, err
		}
		return cfg, nil
	}
	return &ifaceConfig{Backend: defaultBackendName}, nil
}

// parseResolvedIfaceSections parses the interface section with the delivered
// policy address-group lookup for WireGuard allowed-ips, then resolves every
// unit's class-of-service reference against the profiles of the
// class-of-service section delivered beside it (the registration's
// ConfigReads). It never caches a previous transaction's policy lookup and
// never reads installed CoS profiles: verify and apply always resolve against
// the candidate sections of the current transaction.
func parseResolvedIfaceSections(sections []sdk.ConfigSection) (*ifaceConfig, error) {
	groups, err := policyLookupFromSections(sections)
	if err != nil {
		return nil, err
	}
	cfg, err := parseIfaceSectionsWithGroups(sections, groups)
	if err != nil {
		return nil, err
	}
	set, err := candidateCoSProfiles(sections)
	if err != nil {
		return nil, err
	}
	if err := cfg.resolveUnitQoS(set); err != nil {
		return nil, err
	}
	cfg.PolicyNames, err = policyInterfaces(sections)
	if err != nil {
		return nil, err
	}
	cfg.Instances, _, err = parseInstances(sections)
	if err != nil {
		return nil, err
	}
	cfg.VPPMainTableID, err = parseVPPMainTableID(sections)
	if err != nil {
		return nil, err
	}
	cfg.VPPLCPHostMirrored, err = parseVPPLCPHostMirrored(sections)
	if err != nil {
		return nil, err
	}
	cfg.FibKernelEnabled, err = parseFibKernelEnabled(sections)
	if err != nil {
		return nil, err
	}
	return cfg, nil
}

// parseVPPMainTableID reads fib.vpp.table-id from a delivered fib/vpp section.
// An omitted section or absent leaf answers 0 (VPP's default main table).
func parseVPPMainTableID(sections []sdk.ConfigSection) (uint32, error) {
	for i := range sections {
		if sections[i].Root != "fib/vpp" {
			continue
		}
		trimmed := strings.TrimSpace(sections[i].Data)
		// refuse-by-default: guards parseResolvedIfaceSections -- empty fib/vpp section leaves VPP main table at default 0
		if trimmed == "" {
			return 0, nil
		}
		if trimmed == "{}" {
			return 0, nil
		}
		var outer map[string]any
		if err := json.Unmarshal([]byte(trimmed), &outer); err != nil {
			return 0, fmt.Errorf("fib/vpp: %w", err)
		}
		inner := configvalue.Section("fib/vpp", outer)
		if inner == nil {
			inner = outer
		}
		raw, ok := inner["table-id"]
		// refuse-by-default: guards parseResolvedIfaceSections -- omitted table-id uses VPP default table 0
		if !ok {
			return 0, nil
		}
		if raw == nil {
			return 0, nil
		}
		switch v := raw.(type) {
		case float64:
			if v < 0 {
				return 0, fmt.Errorf("fib/vpp: negative table-id %v", v)
			}
			return uint32(v), nil
		case string:
			parsed, err := strconv.ParseUint(strings.TrimSpace(v), 10, 32)
			if err != nil {
				return 0, fmt.Errorf("fib/vpp: invalid table-id %q: %w", v, err)
			}
			return uint32(parsed), nil
		default:
			return 0, fmt.Errorf("fib/vpp: unexpected table-id type %T", raw)
		}
	}
	return 0, nil
}

// parseVPPLCPHostMirrored reports whether VPP LCP TAPs land in Ze's own host
// network namespace (true when vpp is omitted, or when vpp.lcp.enabled != false
// and vpp.lcp.netns is empty).
func parseVPPLCPHostMirrored(sections []sdk.ConfigSection) (bool, error) {
	for i := range sections {
		if sections[i].Root != "vpp" {
			continue
		}
		trimmed := strings.TrimSpace(sections[i].Data)
		if trimmed == "" {
			return true, nil
		}
		if trimmed == "{}" {
			return true, nil
		}
		var outer map[string]any
		if err := json.Unmarshal([]byte(trimmed), &outer); err != nil {
			return false, fmt.Errorf("vpp: %w", err)
		}
		inner := configvalue.Section("vpp", outer)
		if inner == nil {
			inner = outer
		}
		lcpSection := configvalue.Section("lcp", inner)
		if lcpSection == nil {
			return true, nil
		}
		if rawEnabled, ok := lcpSection["enabled"]; ok && rawEnabled != nil {
			switch v := rawEnabled.(type) {
			case bool:
				if !v {
					return false, nil
				}
			case string:
				if strings.EqualFold(strings.TrimSpace(v), "false") {
					return false, nil
				}
			}
		}
		if rawNetns, ok := lcpSection["netns"]; ok && rawNetns != nil {
			if s, isStr := rawNetns.(string); isStr && strings.TrimSpace(s) != "" {
				return false, nil
			}
		}
		return true, nil
	}
	return true, nil
}

// parseFibKernelEnabled reports whether a non-empty fib/kernel section was
// delivered, meaning the Linux kernel FIB writer is configured alongside VPP.
func parseFibKernelEnabled(sections []sdk.ConfigSection) (bool, error) {
	for i := range sections {
		if sections[i].Root != "fib/kernel" {
			continue
		}
		trimmed := strings.TrimSpace(sections[i].Data)
		if trimmed == "" {
			return false, nil
		}
		if trimmed == "{}" {
			return false, nil
		}
		var outer map[string]any
		if err := json.Unmarshal([]byte(trimmed), &outer); err != nil {
			return false, fmt.Errorf("fib/kernel: %w", err)
		}
		if len(outer) == 0 {
			return false, nil
		}
		if configvalue.Section("fib/kernel", outer) == nil {
			return false, nil
		}
		return true, nil
	}
	return false, nil
}

// policyLookupFromSections extracts the delivered policy section from one
// transaction's sections. It never reuses a previous transaction's lookup:
// an omitted policy root returns an undelivered Lookup{} so literal-only
// WireGuard peers work while any @group reference fails closed, and an empty
// delivered policy section ("{}") returns an empty delivered lookup.
func policyLookupFromSections(sections []sdk.ConfigSection) (policygroup.Lookup, error) {
	for _, s := range sections {
		if s.Root != configRootPolicy {
			continue
		}
		if strings.TrimSpace(s.Data) == "" {
			return policygroup.FromSection(map[string]any{}), nil
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(s.Data), &root); err != nil {
			return policygroup.Lookup{}, fmt.Errorf("policy: %w", err)
		}
		section := configvalue.Section(configRootPolicy, root)
		if section == nil {
			section = map[string]any{}
		}
		return policygroup.FromSection(section), nil
	}
	return policygroup.Lookup{}, nil
}

// candidateCoSProfiles parses the profiles of the class-of-service section in
// sections, through the parser the cos plugin registers. No section means no
// profile.
func candidateCoSProfiles(sections []sdk.ConfigSection) (map[string]cos.Profile, error) {
	for _, s := range sections {
		if s.Root != configRootClassOfService {
			continue
		}
		set, err := cos.ParseProfiles(s.Data)
		if err != nil {
			return nil, fmt.Errorf("class-of-service: %w", err)
		}
		return set, nil
	}
	return map[string]cos.Profile{}, nil
}

// resolveUnitQoS resolves every unit's class-of-service reference against
// set, writing the profile's maps into the unit, and refuses a unit whose
// maps have no vlan-id to carry them. The parse refuses that for inline maps
// already; a profile's maps exist only from here.
func (c *ifaceConfig) resolveUnitQoS(set map[string]cos.Profile) error {
	for _, e := range allIfaceEntries(c) {
		if err := resolveUnitsQoS(e.Units, set); err != nil {
			return fmt.Errorf("%s: %w", e.Name, err)
		}
	}
	if c.Loopback != nil {
		if err := resolveUnitsQoS(c.Loopback.Units, set); err != nil {
			return fmt.Errorf("loopback: %w", err)
		}
	}
	return nil
}

// resolveUnitsQoS resolves the units in place. The slice is the config's own
// (allIfaceEntries copies the entry, not its units).
func resolveUnitsQoS(units []unitEntry, set map[string]cos.Profile) error {
	for i := range units {
		u := &units[i]
		hasInlineMaps := u.IngressQoSMap != nil || u.EgressQoSMap != nil
		ingress, egress, err := cos.Resolve(set, u.CoSRef.parent, u.CoSRef.unit, hasInlineMaps)
		if err != nil {
			return fmt.Errorf("unit %q: %w", u.Label, err)
		}
		if ingress == nil && egress == nil {
			continue
		}
		u.IngressQoSMap = ingress
		u.EgressQoSMap = egress
		if u.VLANID <= 0 {
			return fmt.Errorf("unit %q: qos maps require vlan-id", u.Label)
		}
	}
	return nil
}

// parseIfaceConfig parses the interface config section JSON into ifaceConfig.
// Cross-section references (unit class-of-service profiles and WireGuard peer
// policy address groups) are kept unresolved: the caller that holds the
// candidate sibling sections resolves them (parseResolvedIfaceSections).
// The JSON is wrapped: {"interface": {...}}.
func parseIfaceConfig(data string) (*ifaceConfig, error) {
	return parseIfaceConfigWithOptions(data, policygroup.Lookup{}, false)
}

func parseIfaceConfigWithOptions(data string, groups policygroup.Lookup, resolveWireguard bool) (*ifaceConfig, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("iface config: unmarshal: %w", err)
	}

	ifaceMap, ok := root[configRootInterface].(map[string]any)
	// refuse-by-default: guards parseIfaceSectionsWithGroups -- an empty "{}" delivery means the interface block was removed, so returning the empty default config reconciles away previously managed links
	if !ok {
		return &ifaceConfig{Backend: defaultBackendName}, nil
	}

	cfg := &ifaceConfig{
		Backend: defaultBackendName,
	}

	if b, ok := ifaceMap["backend"].(string); ok && b != "" {
		cfg.Backend = b
	}

	if v, ok := ifaceMap["dhcp-auto"].(string); ok {
		cfg.DHCPAuto = v == yangTrue
	}

	opts := parseIfaceOptions{
		groups:           groups,
		resolveWireguard: resolveWireguard,
	}
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.Parse == nil {
			continue
		}
		raw, ok := ifaceMap[kind.Name].(map[string]any)
		if !ok {
			continue
		}
		if err := kind.Parse(cfg, raw, opts); err != nil {
			return nil, err
		}
	}

	if loMap, ok := ifaceMap["loopback"].(map[string]any); ok {
		lo := &loopbackEntry{}
		var err error
		lo.Units, err = parseUnits(loMap, "", "interface loopback")
		if err != nil {
			return nil, fmt.Errorf("loopback: %w", err)
		}
		cfg.Loopback = lo
	}

	if err := cfg.resolveUnnumbered(); err != nil {
		return nil, err
	}
	if err := cfg.refuseDuplicateInterfaceNames(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// refuseDuplicateInterfaceNames ensures that no two configured interface
// entries share a name across kinds. The kernel interface namespace is flat,
// and the pppoe-client is now a created kind that carries the configured
// name onto the kernel device (child-1), so a collision with an ethernet,
// bridge, dummy, veth, tunnel, wireguard, xfrm or another pppoe-client entry
// would mean two config entries target the same device and the second apply
// would EEXIST. Refuse at parse time and name both entries so the operator
// can rename one before the commit reaches apply.
//
// The same walk refuses a name inside a device name prefix a plugin granted
// itself (refuseGrantedDeviceName): the plugin's owned devices live there, and
// the config apply would otherwise adopt or delete one of them.
func (c *ifaceConfig) refuseDuplicateInterfaceNames() error {
	seen := make(map[string]string, len(c.Ethernet)+len(c.PPPoEClient))
	record := func(name, kind string) error {
		if prev, dup := seen[name]; dup {
			return fmt.Errorf("iface: interface name %q appears as both %s and %s; rename one of the two entries", name, prev, kind)
		}
		if err := refuseGrantedDeviceName(kind, name); err != nil {
			return err
		}
		seen[name] = kind
		return nil
	}
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.DuplicateNames == nil {
			continue
		}
		if err := kind.DuplicateNames(c, record, refuseGrantedDeviceName); err != nil {
			return err
		}
	}
	return nil
}

// parseTunnelEntry walks the JSON tree for one tunnel list entry and produces
// a tunnelEntry whose Spec is the resolved encapsulation case. The YANG
// schema enforces that exactly one case key is present under encapsulation;
// the parser still verifies and reports a clear error if zero or two are seen.
//
// VLAN units are rejected on L3 tunnel kinds because the Linux kernel does
// not allow VLAN tagging on netdevs that do not carry Ethernet frames; only
// gretap/ip6gretap (the L2/bridgeable kinds) accept VLAN sub-interfaces.
//
// tunnels carries the YANG defaults of the encapsulation cases. They are
// materialized into the case map before the leaves are read, so a leaf the
// operator left out reaches the backend with the value the schema declares.
func parseTunnelEntry(name string, m map[string]any, tunnels tunnelSchema) (tunnelEntry, error) {
	iface, err := parseIfaceEntry("tunnel", name, m)
	if err != nil {
		return tunnelEntry{}, err
	}
	// MAC address for tunnels comes from inside the encapsulation case
	// container (gretap/ip6gretap only), not from the list level. Clear
	// any list-level mac/address that parseIfaceEntry may have read.
	iface.MACAddress = ""
	entry := tunnelEntry{ifaceEntry: iface}
	entry.Spec.Name = name

	encMap, ok := m["encapsulation"].(map[string]any)
	if !ok {
		return entry, errMissingEncapsulationBlock
	}

	var matchedKind TunnelKind
	var matchedCase map[string]any
	for caseName, raw := range encMap {
		k, ok := parseTunnelKind(caseName)
		if !ok {
			return entry, fmt.Errorf("unknown encapsulation kind %q", caseName)
		}
		caseMap, _ := raw.(map[string]any)
		if matchedKind != TunnelKindUnknown {
			return entry, fmt.Errorf("multiple encapsulation cases set: %s and %s", matchedKind, k)
		}
		matchedKind = k
		matchedCase = caseMap
	}
	if matchedKind == TunnelKindUnknown {
		return entry, errEncapsulationBlockHasNoKindSelected
	}
	entry.Spec.Kind = matchedKind
	// A case written as `gre;` with no block arrives as a nil map, and
	// ApplyDefaults writes into the map it is given, so the map is made here
	// rather than left nil. A kind with no leaves configured still owes its
	// defaults.
	if matchedCase == nil {
		matchedCase = map[string]any{}
	}
	if err := tunnels.applyDefaults(matchedKind, matchedCase); err != nil {
		return entry, err
	}
	if err := parseTunnelLeaves(&entry.Spec, matchedCase); err != nil {
		return entry, err
	}
	// MAC address lives inside the case container for bridgeable kinds
	// (gretap/ip6gretap). L3 kinds have no mac/address leaf in YANG.
	if matchedKind.isBridgeable() {
		if macC, ok := matchedCase["mac"].(map[string]any); ok {
			if mac, ok := macC["address"].(string); ok {
				entry.MACAddress = mac
			}
		}
	}
	if entry.Spec.LocalAddress != "" && entry.Spec.LocalInterface != "" {
		return entry, errLocalIpAndLocalInterfaceAre
	}
	if entry.Spec.LocalAddress == "" && entry.Spec.LocalInterface == "" {
		return entry, errLocalIpOrLocalInterfaceRequired
	}
	// RFC 4213 Section 3.6
	if err := entry.Spec.CheckRemote(); err != nil {
		return entry, err
	}
	if !matchedKind.isBridgeable() {
		for i := range entry.Units {
			if entry.Units[i].VLANID > 0 {
				return entry, fmt.Errorf("vlan-id units are not supported on %s tunnels (only gretap and ip6gretap carry Ethernet frames)", matchedKind)
			}
		}
	}
	return entry, nil
}

// parseXFRMEntry walks the JSON tree for one xfrm list entry and produces
// an xfrmEntry. if-id is mandatory and must be non-zero.
func parseXFRMEntry(name string, m map[string]any) (xfrmEntry, error) {
	iface, err := parseIfaceEntry("xfrm", name, m)
	if err != nil {
		return xfrmEntry{}, err
	}
	iface.MACAddress = ""
	entry := xfrmEntry{ifaceEntry: iface}
	entry.Spec.Name = name

	if m == nil {
		return entry, errEmptyXFRMEntry
	}

	ifIDStr, ok := m["if-id"].(string)
	if !ok || ifIDStr == "" {
		return entry, errXFRMIfIDRequired
	}
	ifID, err := strconv.ParseUint(ifIDStr, 10, 32)
	if err != nil {
		return entry, fmt.Errorf("if-id %q: %w", ifIDStr, err)
	}
	if ifID == 0 {
		return entry, errXFRMIfIDZero
	}
	entry.Spec.IfID = uint32(ifID) //nolint:gosec // ParseUint bitSize=32 bounds value

	if dev, ok := m["dev"].(string); ok && dev != "" {
		if err := ValidateIfaceName(dev); err != nil {
			return entry, fmt.Errorf("dev: %w", err)
		}
		entry.Spec.PhysicalDev = dev
	}

	return entry, nil
}

// parseTunnelLeaves extracts the per-case leaves into the spec. Leaves that
// are not applicable to the kind are simply absent from the YANG and the
// JSON map (the schema rejects them at parse time), so we read them
// unconditionally and rely on the YANG-side filtering.
//
// The local and remote endpoints live in nested containers to match the
// existing ze convention used by `bgp peer connection { local { ip ... }
// remote { ip ... } }`. Numeric leaves report parse errors so an out-of-range
// value reaches the caller instead of being silently dropped (the YANG
// validator catches the same conditions earlier; this is defense in depth).
func parseTunnelLeaves(spec *TunnelSpec, caseMap map[string]any) error {
	if caseMap == nil {
		return nil
	}
	if local, ok := caseMap["local"].(map[string]any); ok {
		if v, ok := local["ip"].(string); ok && v != "" {
			spec.LocalAddress = v
		}
		if v, ok := local["interface"].(string); ok && v != "" {
			spec.LocalInterface = v
		}
	}
	if remote, ok := caseMap["remote"].(map[string]any); ok {
		if v, ok := remote["ip"].(string); ok && v != "" {
			spec.RemoteAddress = v
		}
	}
	if v, ok := caseMap["key"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return fmt.Errorf("key %q: %w", v, err)
		}
		spec.Key = uint32(n)
		spec.KeySet = true
	}
	if v, ok := caseMap["ttl"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return fmt.Errorf("ttl %q: %w", v, err)
		}
		spec.TTL = uint8(n)
		spec.TTLSet = true
	}
	if v, ok := caseMap["tos"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return fmt.Errorf("tos %q: %w", v, err)
		}
		spec.Tos = uint8(n)
		spec.TosSet = true
	}
	if _, ok := caseMap["no-pmtu-discovery"]; ok {
		spec.NoPMTUDiscovery = true
	}
	if v, ok := caseMap["hoplimit"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return fmt.Errorf("hoplimit %q: %w", v, err)
		}
		spec.HopLimit = uint8(n)
		spec.HopLimitSet = true
	}
	if v, ok := caseMap["tclass"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return fmt.Errorf("tclass %q: %w", v, err)
		}
		spec.TClass = uint8(n)
		spec.TClassSet = true
	}
	if v, ok := caseMap["encaplimit"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return fmt.Errorf("encaplimit %q: %w", v, err)
		}
		spec.EncapLimit = uint8(n)
		spec.EncapLimitSet = true
	}
	if v, ok := caseMap["vni"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return fmt.Errorf("vni %q: %w", v, err)
		}
		spec.VNI = uint32(n)
		spec.VNISet = true
	}
	if v, ok := caseMap["port"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return fmt.Errorf("port %q: %w", v, err)
		}
		spec.Port = uint16(n)
		spec.PortSet = true
	}
	return nil
}

// wireguardPrefixOrigin tracks which configured allowed-ips token produced a
// resolved canonical prefix on a WireGuard peer so duplicate-prefix refusals
// can name the exact removal command.
type wireguardPrefixOrigin struct {
	token    string
	inverted bool
}

// parseWireguardEntryUnresolved parses the common interface metadata and units
// of a wireguard entry without resolving policy address groups on peer
// allowed-ips. Used by operation decomposition and unnumbered-unit queries that
// receive only the interface root without the sibling policy section.
func parseWireguardEntryUnresolved(name string, m map[string]any) (wireguardEntry, error) {
	iface, err := parseIfaceEntry("wireguard", name, m)
	if err != nil {
		return wireguardEntry{}, err
	}
	iface.MACAddress = ""
	entry := wireguardEntry{ifaceEntry: iface}
	entry.Spec.Name = name
	if m == nil {
		return entry, errEmptyWireguardEntry
	}
	return entry, nil
}

// parseWireguardEntry walks the JSON tree for one wireguard list entry and
// produces a wireguardEntry. private-key is mandatory and must decode to a
// valid 32-byte Curve25519 key via wgtypes.ParseKey; public-key on each peer
// is likewise mandatory. Sensitive leaves (private-key, preshared-key) are
// already plaintext at this layer -- the config parser's parseLeaf has
// decoded any $9$ prefix before the tree reaches us. Peer allowed-ips are
// resolved against groups (rejecting host bits, unknown groups, and identical
// resolved prefixes shared by two peers on the same interface).
func parseWireguardEntry(name string, m map[string]any, groups policygroup.Lookup) (wireguardEntry, error) {
	iface, err := parseIfaceEntry("wireguard", name, m)
	if err != nil {
		return wireguardEntry{}, err
	}
	// Wireguard uses interface-common (no mac/address leaf). Clear any
	// list-level mac/address that parseIfaceEntry may have read from a
	// hand-edited config. Same defense-in-depth as parseTunnelEntry.
	iface.MACAddress = ""
	entry := wireguardEntry{ifaceEntry: iface}
	entry.Spec.Name = name

	if m == nil {
		return entry, errEmptyWireguardEntry
	}

	privStr, ok := m["private-key"].(string)
	if !ok || privStr == "" {
		return entry, errPrivateKeyIsRequired
	}
	priv, err := wgtypes.ParseKey(privStr)
	if err != nil {
		return entry, fmt.Errorf("private-key: %w", err)
	}
	entry.Spec.PrivateKey = priv

	if portStr, ok := m["listen-port"].(string); ok && portStr != "" {
		p, err := strconv.ParseUint(portStr, 10, 16)
		if err != nil {
			return entry, fmt.Errorf("listen-port %q: %w", portStr, err)
		}
		entry.Spec.ListenPort = uint16(p) //nolint:gosec // ParseUint bitSize=16 bounds value
		entry.Spec.ListenPortSet = true
	}

	if source, ok := m["source-address"].(string); ok && source != "" {
		address, err := netip.ParseAddr(source)
		if err != nil {
			return entry, fmt.Errorf("source-address: %w", err)
		}
		entry.Spec.SourceAddress = address
	}

	if markStr, ok := m["fwmark"].(string); ok && markStr != "" {
		fw, err := strconv.ParseUint(markStr, 10, 32)
		if err != nil {
			return entry, fmt.Errorf("fwmark %q: %w", markStr, err)
		}
		entry.Spec.FirewallMark = uint32(fw) //nolint:gosec // ParseUint bitSize=32 bounds value
		if err := checkWireguardMark(name, entry.Spec.FirewallMark); err != nil {
			return entry, err
		}
	}

	if peerMap, ok := m["peer"].(map[string]any); ok {
		seenPubKeys := make(map[string]string, len(peerMap))
		seenPrefix := make(map[string]string)
		for _, pname := range slices.Sorted(maps.Keys(peerMap)) {
			pm, _ := peerMap[pname].(map[string]any)
			peer, origins, err := parseWireguardPeerWithOrigins(name, pname, pm, groups)
			if err != nil {
				if _, isOp := errors.AsType[*opererr.Error](err); isOp {
					return entry, err
				}
				return entry, fmt.Errorf("peer %q: %w", pname, err)
			}
			pubKeyStr := peer.PublicKey.String()
			if prev, dup := seenPubKeys[pubKeyStr]; dup {
				return entry, fmt.Errorf("peer %q: duplicate public-key (same as peer %q)", pname, prev)
			}
			seenPubKeys[pubKeyStr] = pname
			for _, cidr := range peer.AllowedIPs {
				if prevPeer, dup := seenPrefix[cidr]; dup {
					return entry, wireguardDuplicatePrefixError(name, prevPeer, pname, cidr, origins[cidr])
				}
				seenPrefix[cidr] = pname
			}
			entry.Spec.Peers = append(entry.Spec.Peers, peer)
		}
	}

	return entry, nil
}

// parseWireguardPeerWithOrigins walks the JSON tree for one peer list entry.
// public-key is mandatory; preshared-key, endpoint, allowed-ips, and
// persistent-keepalive are optional. The disable leaf makes the peer
// absent from the kernel peer set on reload while remaining in config.
func parseWireguardPeerWithOrigins(
	ifaceName, peerName string,
	m map[string]any,
	groups policygroup.Lookup,
) (WireguardPeerSpec, map[string]wireguardPrefixOrigin, error) {
	peer := WireguardPeerSpec{Name: peerName}

	if m == nil {
		return peer, nil, errEmptyPeerEntry
	}

	if _, ok := m["disable"]; ok {
		peer.Disable = true
	}

	pubStr, ok := m["public-key"].(string)
	if !ok || pubStr == "" {
		return peer, nil, errPublicKeyIsRequired
	}
	pub, err := wgtypes.ParseKey(pubStr)
	if err != nil {
		return peer, nil, fmt.Errorf("public-key: %w", err)
	}
	peer.PublicKey = pub

	if psStr, ok := m["preshared-key"].(string); ok && psStr != "" {
		ps, err := wgtypes.ParseKey(psStr)
		if err != nil {
			return peer, nil, fmt.Errorf("preshared-key: %w", err)
		}
		peer.PresharedKey = ps
		peer.HasPresharedKey = true
	}

	if ep, ok := m["endpoint"].(map[string]any); ok {
		if ipStr, ok := ep["ip"].(string); ok {
			peer.EndpointIP = ipStr
		}
		if portStr, ok := ep["port"].(string); ok && portStr != "" {
			p, err := strconv.ParseUint(portStr, 10, 16)
			if err != nil {
				return peer, nil, fmt.Errorf("endpoint port %q: %w", portStr, err)
			}
			peer.EndpointPort = uint16(p) //nolint:gosec // ParseUint bitSize=16 bounds value
		}
		// Endpoint requires both ip and port together.
		if peer.EndpointIP != "" && peer.EndpointPort == 0 {
			return peer, nil, errEndpointHasIpButNoPort
		}
		if peer.EndpointIP == "" && peer.EndpointPort != 0 {
			return peer, nil, errEndpointHasPortButNoIp
		}
	}

	var origins map[string]wireguardPrefixOrigin
	if raw, present := m["allowed-ips"]; present {
		var allowed []string
		allowed, origins, err = resolveWireguardAllowedIPs(ifaceName, peerName, configvalue.LeafList(raw), groups)
		if err != nil {
			return peer, nil, err
		}
		peer.AllowedIPs = allowed
	}

	if kaStr, ok := m["persistent-keepalive"].(string); ok && kaStr != "" {
		ka, err := strconv.ParseUint(kaStr, 10, 16)
		if err != nil {
			return peer, nil, fmt.Errorf("persistent-keepalive %q: %w", kaStr, err)
		}
		peer.PersistentKeepalive = uint16(ka) //nolint:gosec // ParseUint bitSize=16 bounds value
	}

	return peer, origins, nil
}

// resolveWireguardAllowedIPs expands a present allowed-ips list via the shared
// static policygroup resolver. Distinct more-specific prefixes are preserved
// (only exact duplicate canonical prefixes within the same peer are removed),
// emitting IPv4 then IPv6 in deterministic order. Explicit none, a group
// holding none, or an empty complement yields nil (clearing all allowed IPs on
// the peer).
func resolveWireguardAllowedIPs(
	ifaceName, peerName string,
	members []string,
	groups policygroup.Lookup,
) ([]string, map[string]wireguardPrefixOrigin, error) {
	var tb textbuf.Buffer
	leafPath := tb.Str("interface wireguard ").Str(ifaceName).Str(" peer ").Str(peerName).Str(" allowed-ips").String()
	res, err := policygroup.ResolveStatic(leafPath, members, groups)
	if err != nil {
		return nil, nil, err
	}
	if res.LiteralNone {
		return nil, nil, nil
	}
	if len(res.IPv4)+len(res.IPv6) == 0 {
		return nil, nil, nil
	}
	total := len(res.IPv4) + len(res.IPv6)
	allowed := make([]string, 0, total)
	origins := make(map[string]wireguardPrefixOrigin, total)
	seen := make(map[netip.Prefix]struct{}, total)
	appendFamily := func(ipv6 bool) {
		for i := range res.Values {
			v := &res.Values[i]
			prefixes := v.IPv4
			if ipv6 {
				prefixes = v.IPv6
			}
			for _, p := range prefixes {
				if _, dup := seen[p]; dup {
					continue
				}
				seen[p] = struct{}{}
				cidr := p.String()
				allowed = append(allowed, cidr)
				origins[cidr] = wireguardPrefixOrigin{token: v.Token, inverted: v.Inverted}
			}
		}
	}
	appendFamily(false)
	appendFamily(true)
	return allowed, origins, nil
}

// wireguardDuplicatePrefixError refuses two peers on the same WireGuard
// interface resolving to the same canonical prefix.
func wireguardDuplicatePrefixError(
	ifaceName, firstPeer, secondPeer, cidr string,
	origin wireguardPrefixOrigin,
) error {
	var tb textbuf.Buffer
	problem := tb.Str("interface wireguard ").Str(ifaceName).
		Str(" assigns allowed-ips prefix ").Str(cidr).
		Str(" to both peer ").Str(firstPeer).
		Str(" and peer ").Str(secondPeer).String()
	why := "WireGuard cryptokey routing maps each allowed prefix to at most one peer on the same interface."
	tb.Reset().Str("delete interface wireguard ").Str(ifaceName).
		Str(" peer ").Str(secondPeer).Str(" allowed-ips ")
	if origin.token == "" {
		tb.Str(cidr)
	} else {
		tb.Str(origin.token)
	}
	if groupName, isGroup := strings.CutPrefix(origin.token, "@"); isGroup && !origin.inverted {
		tb.Str(", or delete policy address-group ").Str(groupName).Str(" cidr ").Str(cidr)
	}
	return opererr.New(problem, why, tb.String())
}

// RFC 2516 Section 4: PPPoE adds 6 bytes of header on top of Ethernet,
// leaving 1494 bytes for PPP. The 2-byte PPP protocol field further
// reduces the IP MTU to 1492 for a standard 1500-byte Ethernet link.
const pppoeDefaultMTU = 1492

// parsePPPoEClientEntry reads one pppoe-client entry. pppoeSchema carries the
// YANG defaults of its LCP, IPv6CP, keepalive and reconnect containers.
func parsePPPoEClientEntry(name string, m map[string]any, pppoeSchema pppoeClientSchema) (pppoeClientEntry, error) {
	entry := pppoeClientEntry{Name: name, MTU: pppoeDefaultMTU, RoutePriority: defaultLearnedRouteMetric}
	if m == nil {
		return entry, errors.New("empty pppoe-client entry")
	}

	src, ok := m["source-interface"].(string)
	if !ok || src == "" {
		return entry, errors.New("source-interface is required")
	}
	if err := ValidateIfaceName(src); err != nil {
		return entry, fmt.Errorf("source-interface: %w", err)
	}
	entry.SourceInterface = src

	authMap, _ := m["authentication"].(map[string]any)
	if authMap == nil {
		return entry, errors.New("authentication block is required")
	}
	user, ok := authMap["username"].(string)
	if !ok || user == "" {
		return entry, errors.New("authentication username is required")
	}
	entry.Username = user
	pass, ok := authMap["password"].(string)
	if !ok || pass == "" {
		return entry, errors.New("authentication password is required")
	}
	entry.AuthSecret = pass

	if sn, ok := m["service-name"].(string); ok {
		entry.ServiceName = sn
	}
	if ac, ok := m["ac-name"].(string); ok {
		entry.ACName = ac
	}
	if _, ok := m["no-default-route"]; ok {
		entry.NoDefaultRoute = true
	}
	if _, ok := m["disable"]; ok {
		entry.Disable = true
	}
	if mtuStr, ok := m["mtu"].(string); ok && mtuStr != "" {
		mtu, err := strconv.Atoi(mtuStr)
		if err != nil {
			return entry, fmt.Errorf("mtu %q: %w", mtuStr, err)
		}
		if mtu < 68 || mtu > pppoeDefaultMTU {
			return entry, fmt.Errorf("mtu %d out of range 68..%d", mtu, pppoeDefaultMTU)
		}
		entry.MTU = mtu
	}
	if rpStr, ok := m["route-priority"].(string); ok && rpStr != "" {
		rp, err := strconv.ParseUint(rpStr, 10, 32)
		if err != nil {
			return entry, fmt.Errorf("route-priority %q: %w", rpStr, err)
		}
		if rp > maxRoutePriority {
			return entry, fmt.Errorf("route-priority %d out of range 0..%d", rp, maxRoutePriority)
		}
		entry.RoutePriority = int(rp)
	}
	timing, err := parsePPPoEClientTiming(m, pppoeSchema, name)
	if err != nil {
		return entry, err
	}
	entry.Timing = timing
	ipv6, err := parsePPPoEClientIPv6(m)
	if err != nil {
		return entry, err
	}
	entry.IPv6 = ipv6

	return entry, nil
}

// parseIfaceEntry reads the leaves every interface kind shares and its
// units. kind is the YANG list the entry sits in (ethernet, bridge, ...),
// which with name gives the entry's config path, so a unit's refusal can name
// the node the operator wrote.
func parseIfaceEntry(kind, name string, m map[string]any) (ifaceEntry, error) {
	entry := ifaceEntry{Name: name}
	if m == nil {
		return entry, nil
	}
	if osn, ok := m["os-name"].(string); ok {
		entry.OSName = osn
	}
	if mtu, ok := m["mtu"].(string); ok {
		entry.MTU, _ = strconv.Atoi(mtu)
	}
	if macC, ok := m["mac"].(map[string]any); ok {
		if mac, ok := macC["address"].(string); ok {
			entry.MACAddress = mac
		}
		if match, ok := macC["match"].(string); ok {
			entry.MatchMAC = match
		}
	}
	if _, ok := m["disable"]; ok {
		entry.Disable = true
	}
	entry.Offload = parseOffloadConfig(m)
	parentCoS, _ := m["class-of-service"].(string)
	var err error
	entry.Units, err = parseUnits(m, parentCoS, "interface "+kind+" "+name)
	if err != nil {
		return entry, fmt.Errorf("%s: %w", name, err)
	}
	return entry, nil
}

// parseUnits reads the unit list of one interface. ifacePath is that
// interface's config path (interface ethernet eth0), from which each unit's
// own path is built for the refusals that name a unit's node.
func parseUnits(m map[string]any, parentCoS, ifacePath string) ([]unitEntry, error) {
	unitMap, ok := m["unit"].(map[string]any)
	if !ok {
		return nil, nil //nolint:nilnil // no unit container means no units, not an error
	}
	var units []unitEntry
	for name, v := range unitMap {
		if err := validateUnitName(name); err != nil {
			return nil, fmt.Errorf("unit %q: %w", name, err)
		}
		um, _ := v.(map[string]any)
		u := unitEntry{Label: name, RoutePriority: defaultLearnedRouteMetric}
		if um != nil {
			if _, set := um[unitVRFLeaf]; set {
				return nil, unitVRFRefusal(um, ifacePath, name)
			}
			if vid, ok := um["vlan-id"].(string); ok {
				u.VLANID, _ = strconv.Atoi(vid)
			}
			if _, ok := um["disable"]; ok {
				u.Disable = true
			}
			// Same bounds and same refusals as parsePPPoEClientEntry: the two
			// leaves carry one number to one netlink attribute. Dropping the
			// error here put every unparsable value at metric 0, which is the
			// metric a plain static route takes.
			if rp, ok := um["route-priority"].(string); ok && rp != "" {
				priority, err := strconv.ParseUint(rp, 10, 32)
				if err != nil {
					return nil, fmt.Errorf("unit %q: route-priority %q: %w", name, rp, err)
				}
				if priority > maxRoutePriority {
					return nil, fmt.Errorf("unit %q: route-priority %d out of range 0..%d", name, priority, maxRoutePriority)
				}
				u.RoutePriority = int(priority)
				u.RoutePrioritySet = true
			}
			u.SysctlProfiles = configvalue.LeafList(um["sysctl-profile"])
			var err error
			u.IPv4, err = parseIPv4Settings(um)
			if err != nil {
				return nil, fmt.Errorf("unit %q: %w", name, err)
			}
			u.IPv6, err = parseIPv6Settings(um, ifacePath+" unit "+name)
			if err != nil {
				return nil, fmt.Errorf("unit %q: %w", name, err)
			}

			// Merge per-family addresses into flat list for the apply path.
			if u.IPv4 != nil {
				u.Addresses = append(u.Addresses, u.IPv4.Addresses...)
			}
			if u.IPv6 != nil {
				u.Addresses = append(u.Addresses, u.IPv6.Addresses...)
			}

			if mirrorMap, ok := um["mirror"].(map[string]any); ok {
				u.MirrorIngress, _ = mirrorMap["ingress"].(string)
				u.MirrorEgress, _ = mirrorMap["egress"].(string)
			}

			if mplsMap, ok := um["mpls"].(map[string]any); ok {
				if v, ok := mplsMap["enabled"].(string); ok {
					b := v == yangTrue
					u.MPLSEnable = &b
				}
			}

			u.IngressQoSMap, err = parseQoSMap(um, "ingress-qos-map", "priority")
			if err != nil {
				return nil, fmt.Errorf("unit %q: %w", name, err)
			}
			u.EgressQoSMap, err = parseQoSMap(um, "egress-qos-map", "pcp")
			if err != nil {
				return nil, fmt.Errorf("unit %q: %w", name, err)
			}

			// The profile is kept by name and resolved later, against the
			// candidate's profiles (resolveUnitQoS): this parse also serves
			// the decomposer, which is handed no class-of-service section.
			unitCoS, _ := um["class-of-service"].(string)
			u.CoSRef = unitCoSRef{parent: parentCoS, unit: unitCoS}

			if (u.IngressQoSMap != nil || u.EgressQoSMap != nil) && u.VLANID <= 0 {
				return nil, fmt.Errorf("unit %q: qos maps require vlan-id", name)
			}
		}
		units = append(units, u)
	}
	return units, nil
}

// validateUniqueMatchMAC rejects two ethernet interfaces that select the same
// kernel device by mac/match: both would bind to one NIC, an ambiguous config
// the YANG `unique "mac/match"` documents but the schema validator does not
// enforce on its own. MACs are compared in canonical form so "AA:.." and
// "aa:.." collide.
func validateUniqueMatchMAC(cfg *ifaceConfig) error {
	seen := make(map[string]string)
	for i := range cfg.Ethernet {
		e := &cfg.Ethernet[i]
		if e.MatchMAC == "" {
			continue
		}
		key := normalizeMAC(e.MatchMAC)
		if prev, dup := seen[key]; dup {
			return fmt.Errorf("ethernet %q and %q both match MAC %s; a hardware MAC selects at most one device", prev, e.Name, key)
		}
		seen[key] = e.Name
	}
	return nil
}

// validateVPPQoSMaps checks that all QoS maps in the config are compatible
// with VPP's QoS pipeline. VPP's "qos record" copies the VLAN PCP value
// verbatim into internal QoS bits, so ingress maps must be identity
// (pcp == priority for every entry). Egress maps are arbitrary (handled
// by "qos egress-map"). Called only when the backend is VPP.
func validateVPPQoSMaps(cfg *ifaceConfig) error {
	check := func(iface string, units []unitEntry) error {
		for i := range units {
			for pcp, prio := range units[i].IngressQoSMap {
				if pcp != prio {
					return fmt.Errorf(
						"%s unit %q: VPP ingress QoS maps must be identity (pcp == priority); got pcp %d -> priority %d. "+
							"VPP qos-record copies PCP verbatim; use the kernel backend for remapped ingress",
						iface, units[i].Label, pcp, prio,
					)
				}
			}
		}
		return nil
	}
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.ValidateVPPQoS == nil {
			continue
		}
		if err := kind.ValidateVPPQoS(cfg, check); err != nil {
			return err
		}
	}
	return nil
}

// parseQoSMap reads an 802.1p QoS map list from the unit container. The YANG
// list key (PCP for ingress, priority for egress) arrives as the JSON object
// key; valueLeaf names the single value leaf inside each entry. Both sides
// are 3-bit 802.1p values (0-7). Returns nil when the list is absent OR
// present but empty, so the backend never emits an empty rtnetlink mapping
// attribute (the vendor lib serializes any non-nil map).
func parseQoSMap(um map[string]any, listName, valueLeaf string) (map[uint32]uint32, error) {
	listMap, ok := um[listName].(map[string]any)
	if !ok || len(listMap) == 0 {
		return nil, nil //nolint:nilnil // absent or empty list means unconfigured, not an error
	}
	// At most 8 entries can be valid (keys are 0-7); do not size the map
	// from the raw JSON key count.
	m := make(map[uint32]uint32, min(len(listMap), 8))
	for keyStr, v := range listMap {
		key, err := parsePCPValue(keyStr)
		if err != nil {
			return nil, fmt.Errorf("%s key %q: %w", listName, keyStr, err)
		}
		if _, dup := m[key]; dup {
			// "06" and "6" are distinct JSON keys but the same 802.1p value;
			// silent last-write-wins would be nondeterministic.
			return nil, fmt.Errorf("%s key %q: duplicate entry for value %d", listName, keyStr, key)
		}
		entry, _ := v.(map[string]any)
		valStr, ok := entry[valueLeaf].(string)
		if !ok {
			return nil, fmt.Errorf("%s entry %q: missing %s", listName, keyStr, valueLeaf)
		}
		val, err := parsePCPValue(valStr)
		if err != nil {
			return nil, fmt.Errorf("%s entry %q: %s %q: %w", listName, keyStr, valueLeaf, valStr, err)
		}
		m[key] = val
	}
	return m, nil
}

// parsePCPValue parses a 3-bit 802.1p value (PCP or internal priority).
// IEEE 802.1Q: the PCP field of the TCI is 3 bits, so 0-7.
func parsePCPValue(s string) (uint32, error) {
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, errors.New("not a number")
	}
	if n > 7 {
		return 0, errors.New("out of range (0-7)")
	}
	return uint32(n), nil
}

func parseIPv4Settings(um map[string]any) (*ipv4Settings, error) {
	v4, ok := um["ipv4"].(map[string]any)
	if !ok {
		return nil, nil //nolint:nilnil // absent container means unconfigured, not an error
	}
	s := &ipv4Settings{}
	set := false
	s.Addresses = configvalue.LeafList(v4["address"])
	for _, a := range s.Addresses {
		p, err := netip.ParsePrefix(a)
		if err != nil {
			return nil, fmt.Errorf("ipv4 address %q: %w", a, err)
		}
		if !p.Addr().Is4() {
			return nil, fmt.Errorf("ipv4 address %q: not an IPv4 address", a)
		}
	}
	if len(s.Addresses) > 0 {
		set = true
	}
	if err := parseIPv4Unnumbered(v4, s); err != nil {
		return nil, err
	}
	if s.Unnumbered != "" {
		set = true
	}
	if v, ok := v4["forwarding"].(string); ok {
		b := v == yangTrue
		s.Forwarding = &b
		set = true
	}
	if v, ok := v4["arp-filter"].(string); ok {
		b := v == yangTrue
		s.ArpFilter = &b
		set = true
	}
	if v, ok := v4["arp-accept"].(string); ok {
		b := v == yangTrue
		s.ArpAccept = &b
		set = true
	}
	if v, ok := v4["proxy-arp"].(string); ok {
		b := v == yangTrue
		s.ProxyARP = &b
		set = true
	}
	if v, ok := v4["arp-announce"].(string); ok {
		n, err := strconv.Atoi(v)
		if err == nil {
			s.ArpAnnounce = &n
			set = true
		}
	}
	if v, ok := v4["arp-ignore"].(string); ok {
		n, err := strconv.Atoi(v)
		if err == nil {
			s.ArpIgnore = &n
			set = true
		}
	}
	if v, ok := v4["rpf-check"].(string); ok {
		m, valid := parseRPFMode(v)
		if !valid {
			return nil, fmt.Errorf("ipv4 rpf-check: invalid value %q (expected strict, loose, or disable)", v)
		}
		s.RPFCheck = &m
		set = true
	} else if v, ok := v4["rp-filter"].(string); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 2 {
			return nil, fmt.Errorf("ipv4 rp-filter: invalid value %q (expected 0, 1, or 2)", v)
		}
		m := rpfMode(n)
		s.RPFCheck = &m
		set = true
		if log := loggerPtr.Load(); log != nil {
			log.Warn("iface: rp-filter is deprecated, use rpf-check (strict|loose|disable)")
		}
	}
	s.DHCP = parseDHCPv4Config(v4)
	if s.DHCP != nil {
		set = true
	}
	if s.Unnumbered != "" && s.DHCP != nil && s.DHCP.Enabled {
		return nil, errUnnumberedWithDHCP
	}
	if !set {
		return nil, nil //nolint:nilnil // no ipv4 knobs configured, not an error
	}
	return s, nil
}

// parseIPv6Settings reads a unit's ipv6 container. unitPath is the unit's
// config path (interface ethernet eth0 unit 0), named by the refusals of
// what the container holds.
func parseIPv6Settings(um map[string]any, unitPath string) (*ipv6Settings, error) {
	v6, ok := um["ipv6"].(map[string]any)
	if !ok {
		return nil, nil //nolint:nilnil // absent container means unconfigured, not an error
	}
	s := &ipv6Settings{}
	set := false
	for _, a := range configvalue.LeafList(v6["address"]) {
		p, err := netip.ParsePrefix(a)
		if err != nil {
			return nil, fmt.Errorf("ipv6 address %q: %w", a, err)
		}
		if !p.Addr().Is6() || p.Addr().Is4In6() {
			return nil, fmt.Errorf("ipv6 address %q: not an IPv6 address", a)
		}
		// One IPv6 address has many spellings, and the apply path compares text
		// with what the backend lists. The kernel's spelling is the canonical
		// one, so any other would read as missing, and adding it again fails.
		s.Addresses = append(s.Addresses, p.String())
	}
	if len(s.Addresses) > 0 {
		set = true
	}
	if v, ok := v6["autoconf"].(string); ok {
		b := v == yangTrue
		s.Autoconf = &b
		set = true
	}
	if v, ok := v6["accept-ra"].(string); ok {
		n, err := strconv.Atoi(v)
		if err == nil {
			s.AcceptRA = &n
			set = true
		}
	}
	if v, ok := v6["forwarding"].(string); ok {
		b := v == yangTrue
		s.Forwarding = &b
		set = true
	}
	if v, ok := v6["rpf-check"].(string); ok {
		m, valid := parseRPFMode(v)
		if !valid {
			return nil, fmt.Errorf("ipv6 rpf-check: invalid value %q (expected strict, loose, or disable)", v)
		}
		s.RPFCheck = &m
		set = true
	}
	s.DHCPv6 = parseDHCPv6Config(v6)
	if s.DHCPv6 != nil {
		set = true
	}
	ra, err := parseRAConfig(v6, unitPath)
	if err != nil {
		return nil, err
	}
	s.RouterAdvertisement = ra
	if ra != nil {
		set = true
	}
	delegated, err := parseDelegatedPrefixes(v6)
	if err != nil {
		return nil, err
	}
	s.DelegatedPrefixes = delegated
	if len(delegated) > 0 {
		set = true
	}
	if !set {
		return nil, nil //nolint:nilnil // no ipv6 knobs configured, not an error
	}
	return s, nil
}

func parseOffloadConfig(m map[string]any) *offloadConfig {
	om, ok := m["offload"].(map[string]any)
	if !ok {
		return nil
	}
	o := &offloadConfig{}
	set := false
	parseBool := func(key string) *bool {
		v, ok := om[key].(string)
		if !ok {
			return nil
		}
		set = true
		b := v == yangTrue
		return &b
	}
	o.GRO = parseBool("gro")
	o.GSO = parseBool("gso")
	o.SG = parseBool("sg")
	o.TSO = parseBool("tso")
	o.LRO = parseBool("lro")
	o.HWTCOffload = parseBool("hw-tc-offload")
	o.RPS = parseBool("rps")
	o.RFS = parseBool("rfs")
	if !set {
		return nil
	}
	return o
}

func parseDHCPv4Config(um map[string]any) *dhcpUnitConfig {
	dm, ok := um["dhcp"].(map[string]any)
	if !ok {
		return nil
	}
	cfg := &dhcpUnitConfig{}
	if v, ok := dm["enabled"].(string); ok {
		cfg.Enabled = v == yangTrue
	}
	if v, ok := dm["hostname"].(string); ok {
		cfg.Hostname = v
	}
	if v, ok := dm["client-id"].(string); ok {
		cfg.ClientID = v
	}
	return cfg
}

func parseDHCPv6Config(um map[string]any) *dhcpv6UnitConfig {
	dm, ok := um["dhcpv6"].(map[string]any)
	// refuse-by-default: guards parseIPv6Settings -- an absent dhcpv6 container means DHCPv6 is not configured on this unit
	if !ok {
		return nil
	}
	cfg := &dhcpv6UnitConfig{}
	if v, ok := dm["enabled"].(string); ok {
		cfg.Enabled = v == yangTrue
	}
	if pd, ok := dm["pd"].(map[string]any); ok {
		cfg.PDRequested = true
		if v, ok := pd["length"].(string); ok {
			cfg.PDLength, _ = strconv.Atoi(v)
		}
	}
	if v, ok := dm["duid"].(string); ok {
		cfg.DUID = v
	}
	return cfg
}
