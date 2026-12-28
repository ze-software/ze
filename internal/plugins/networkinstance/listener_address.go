// Design: docs/architecture/cli/command-namespacing.md -- a listener entry is judged in the instance it names
// Related: validate.go -- the unscoped check, which judges the endpoints that have no entry
// Related: register.go -- registers refuseListenerAddresses on every config door

package networkinstance

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/iface/ifacekind"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// listenerAddressCheck names refuseListenerAddresses among the config checks.
const listenerAddressCheck = "network-instance-listener-address"

// instanceLeaf is the leaf of a listener entry that names its instance, with the
// space that separates it from the path of the entry.
const instanceLeaf = " network-instance"

// refuseListenerAddresses judges the address of each listener entry in the
// network instance that the entry names. An address that only another instance
// holds is refused, and so are a loopback address in a named instance and any
// named instance on VPP. An address that no interface of the config holds is
// accepted: a DHCP lease or an interface Ze does not manage can bring it.
//
// Each refusal is of one entry, so a start leaves out that entry alone. An entry
// gets one refusal at a time: one that names an unknown instance
// (refuseUnknownListenerInstance), or whose service cannot listen in the
// instance (config.RegisterListenerInstances), has its refusal already.
//
// An entry of the default instance is judged while its service is enabled. One of
// a named instance is judged always, as its name is.
func refuseListenerAddresses(tree *config.Tree) []config.TreeFailure {
	if tree.GetContainer(ni.ConfigRoot) == nil {
		return nil
	}
	root := tree.ToPluginMap()
	instances, err := ni.ParseMap(root)
	// refuse-by-default: guards validateNetworkInstanceTree -- it makes the same call and refuses the whole config with this error
	if err != nil {
		return nil
	}
	if len(instances.Named()) == 0 {
		return nil
	}
	kinds, err := interfaceKinds()
	// refuse-by-default: guards validateNetworkInstanceTree -- it makes the same call and refuses the whole config with this error
	if err != nil {
		return nil
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return []config.TreeFailure{{Err: listenAddressesUnread(err)}}
	}
	judge := listenerJudge{
		tree:      tree,
		instances: instances,
		root:      root,
		kinds:     kinds,
		vpp:       config.PrimaryDataPlaneIs(tree, "vpp"),
		addresses: make(map[string]*ni.InstanceAddresses),
	}
	entries := config.ListenerEntries(tree, schema)
	var failures []config.TreeFailure
	for i := range entries {
		if refusal := judge.refuse(&entries[i]); refusal != nil {
			failures = append(failures, config.TreeFailure{BlockPath: entries[i].BlockPath, Err: refusedInstance(refusal)})
		}
	}
	return failures
}

// listenAddressesUnread refuses a config whose listeners cannot be read, because
// the compiled schema is unavailable.
func listenAddressesUnread(err error) error {
	return opererr.Wrap(err, "the listen addresses could not be compared with the network instances",
		"the compiled config schema is unavailable, so a service could listen where nobody reaches it",
		"ze doctor")
}

// listenerJudge judges the listener entries of one config.
type listenerJudge struct {
	tree      *config.Tree
	instances *ni.Registry
	root      map[string]any
	kinds     []string
	// vpp is true when the interfaces are on VPP.
	vpp bool
	// addresses holds the addresses of each instance an entry has named so far.
	addresses map[string]*ni.InstanceAddresses
}

// refuse answers the first refusal of entry, and nil when it is accepted or when
// another check refuses it.
func (j *listenerJudge) refuse(entry *config.ListenerEntry) error {
	address, _ := netip.ParseAddr(entry.Address) // the type of the leaf refuses one that does not parse, and it is not valid below
	address = address.Unmap()
	if entry.Instance == ni.DefaultName {
		if !entry.Enabled {
			return nil
		}
	} else {
		declared := slices.ContainsFunc(j.instances.Named(), func(named ni.Instance) bool { return named.Name == entry.Instance })
		if !declared {
			return nil // refuseUnknownListenerInstance refuses it
		}
		if !entry.Service.OpensInInstances {
			return nil // the config component refuses it
		}
		if j.vpp {
			if refusal := j.refuseVPPListener(entry); refusal != nil {
				return refusal
			}
		}
		if j.tree != nil {
			serviceTree := j.tree.GetContainerPath(config.JoinPath(entry.Service.Containers...))
			if clamped, reason, fix := config.ListenerLoopbackClamped(entry.Service.Name, serviceTree); clamped {
				return listenerClampedToLoopback(entry, reason, fix)
			}
		}
		if address.IsLoopback() {
			return listenerOnLoopback(entry, address)
		}
	}
	if !address.IsValid() {
		return nil
	}
	if address.IsUnspecified() {
		return nil
	}
	held := j.addressesOf(entry.Instance)
	holders := held.Holders(address)
	if len(holders) > 0 {
		if j.vpp {
			if refusal := j.refuseNonLCPAddressListener(entry, address, holders); refusal != nil {
				return refusal
			}
		}
		return nil
	}
	elsewhere := held.Elsewhere(address)
	if len(elsewhere) == 0 {
		return nil
	}
	return listenerAddressElsewhere(entry, address, elsewhere[0])
}

// addressesOf answers the addresses of instance, read once for each config.
func (j *listenerJudge) addressesOf(instance string) *ni.InstanceAddresses {
	held, read := j.addresses[instance]
	if !read {
		held = ni.AddressesOf(instance, j.instances, j.root, j.kinds)
		j.addresses[instance] = held
	}
	return held
}

// refuseVPPListener admits a listener in a named instance on VPP only when
// host LCP sockets can bind a Linux VRF device for that instance: vpp.lcp.enabled
// is true, vpp.lcp.netns is empty (host netns), fib kernel is present, and the
// instance owns at least one enabled, unbarred interface whose kind has an LCP
// host shadow. Otherwise it refuses with an operator error naming both the
// condition that failed and how to restore or remove the listener.
func (j *listenerJudge) refuseVPPListener(entry *config.ListenerEntry) error {
	lcpEnabled, lcpNetns := vppLCPHostSettings(j.root)
	if !lcpEnabled {
		return listenerOnVPPWith(entry,
			"on VPP a named-instance host listener needs vpp lcp enabled true so LCP mirrors its interfaces into Linux",
			"set vpp lcp enabled true")
	}
	if lcpNetns != "" {
		return listenerOnVPPWith(entry,
			"on VPP with vpp lcp netns set, LCP mirrors live in that namespace instead of Ze's host namespace where listeners open",
			"delete vpp lcp netns")
	}
	if !fibKernelConfigured(j.root) {
		return listenerOnVPPWith(entry,
			"on VPP a named-instance host listener needs fib kernel so Linux VRF routes and rules mirror the instance",
			"set fib kernel")
	}
	if !j.hasLCPShadowedInterface(entry.Instance) {
		var why, fix textbuf.Buffer
		why.Str("network instance ").Str(entry.Instance).
			Str(" has no enabled interface with an LCP host shadow, so no Linux VRF device can carry the listener")
		fix.Str("assign an enabled LCP-shadowed interface (ethernet, dummy, tunnel, wireguard, bond, or cross-connect) to network instance ").
			Str(entry.Instance)
		return listenerOnVPPWith(entry, why.String(), fix.String())
	}
	return nil
}

// refuseNonLCPAddressListener rejects a VPP listener whose explicit bind IP is
// held solely by interfaces with no Linux LCP host shadow in Ze's host
// namespace (such as bridge interfaces or un-mirrored cross-connect ports).
func (j *listenerJudge) refuseNonLCPAddressListener(
	entry *config.ListenerEntry,
	address netip.Addr,
	holders []ni.AddressHolder,
) error {
	if entry.Instance != ni.DefaultName {
		lcpEligible := lcpEligibleInterfaces(j.root, j.kinds)
		for _, h := range holders {
			if lcpEligible[h.Interface] {
				return nil
			}
		}
		var why, fix textbuf.Buffer
		why.Str("address ").Str(address.String()).Str(" is configured only on ").Str(holders[0].Interface).
			Str(", which has no LCP host shadow on VPP")
		fix.Str("move ").Str(address.String()).
			Str(" to an LCP-shadowed interface (ethernet, dummy, tunnel, wireguard, bond, or cross-connect) in network instance ").
			Str(entry.Instance)
		return listenerOnVPPWith(entry, why.String(), fix.String())
	}
	xcPorts := vppCrossConnectPortSet(j.root)
	if len(xcPorts) == 0 {
		return nil
	}
	lcpEnabled, lcpNetns := vppLCPHostSettings(j.root)
	bridgeMembers := vppBridgeMemberSet(j.root)
	for _, h := range holders {
		if !xcPorts[h.Interface] {
			return nil
		}
		if lcpEnabled && lcpNetns == "" && !bridgeMembers[h.Interface] {
			return nil
		}
	}
	var problem, why, fix textbuf.Buffer
	problem.Str(entry.Path).Str(": a listener cannot bind ").Str(address.String()).
		Str(" on cross-connect port ").Str(holders[0].Interface).Str(" with interface backend vpp")
	fix.Str("move ").Str(address.String()).
		Str(" to an LCP-shadowed interface (ethernet, dummy, tunnel, wireguard, bond, or cross-connect)")
	switch {
	case !lcpEnabled:
		why.Str("VPP cross-connect port ").Str(holders[0].Interface).
			Str(" has no Linux LCP host shadow while vpp lcp enabled is false, so host listeners cannot bind its addresses")
		fix.Str(", or set vpp lcp enabled true")
	case lcpNetns != "":
		why.Str("with vpp lcp netns ").Str(lcpNetns).
			Str(" set, LCP mirrors live in that namespace instead of Ze's host namespace where listeners open")
		fix.Str(", or delete vpp lcp netns")
	default:
		why.Str("cross-connect port ").Str(holders[0].Interface).
			Str(" is enslaved to a bridge and has no Linux LCP host shadow on VPP, so host listeners cannot bind its addresses")
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}

func vppCrossConnectPortSet(root map[string]any) map[string]bool {
	section, _ := root[interfaceSection].(map[string]any)
	if len(section) == 0 {
		return nil
	}
	entries := configvalue.ListEntries(section["cross-connect"])
	if len(entries) == 0 {
		return nil
	}
	ports := make(map[string]bool, 2*len(entries))
	for _, entry := range entries {
		for _, port := range configvalue.ListEntries(entry.Fields["port"]) {
			ports[port.Key] = true
			for _, unit := range configvalue.ListEntries(port.Fields["unit"]) {
				if _, unitDisabled := unit.Fields["disable"]; unitDisabled {
					continue
				}
				if vlanID, _ := unit.Fields["vlan-id"].(string); vlanID != "" {
					ports[port.Key+"."+vlanID] = true
				}
			}
		}
	}
	return ports
}

func vppBridgeMemberSet(root map[string]any) map[string]bool {
	section, _ := root[interfaceSection].(map[string]any)
	if len(section) == 0 {
		return nil
	}
	var members map[string]bool
	for _, br := range configvalue.ListEntries(section["bridge"]) {
		if _, disabled := br.Fields["disable"]; disabled {
			continue
		}
		for _, member := range configvalue.LeafList(br.Fields["member"]) {
			if members == nil {
				members = make(map[string]bool)
			}
			members[member] = true
		}
	}
	return members
}

// listenerOnVPPWith builds the VPP named-instance listener refusal with a
// condition-specific cause and remedy, keeping `delete <entry> network-instance`
// as the primary fix for callers that expect it.
func listenerOnVPPWith(entry *config.ListenerEntry, why, extraFix string) error {
	var problem, fix textbuf.Buffer
	problem.Str(entry.Path).Str(": a listener cannot be in network instance ").Str(entry.Instance).
		Str(" with interface backend vpp")
	fix.Str("delete ").Str(entry.Path).Str(instanceLeaf)
	if extraFix != "" {
		fix.Str(", or ").Str(extraFix)
	}
	return opererr.New(problem.String(), why, fix.String())
}

// vppLCPHostSettings extracts (lcp.enabled, lcp.netns) from the plugin map,
// applying VPP YANG defaults (lcp.enabled = true, lcp.netns = "").
func vppLCPHostSettings(root map[string]any) (bool, string) {
	vppMap, _ := root["vpp"].(map[string]any)
	lcpMap, _ := vppMap["lcp"].(map[string]any)
	if len(lcpMap) == 0 {
		return true, ""
	}
	enabled := true
	switch raw := lcpMap["enabled"].(type) {
	case string:
		enabled = raw == "true"
	case bool:
		enabled = raw
	}
	netns, _ := lcpMap["netns"].(string)
	return enabled, strings.TrimSpace(netns)
}

// fibKernelConfigured reports whether root configures the `fib { kernel { ... } }`
// container so Linux VRF routes and rules are programmed for host listeners.
func fibKernelConfigured(root map[string]any) bool {
	fibMap, _ := root["fib"].(map[string]any)
	if fibMap == nil {
		return false
	}
	_, ok := fibMap["kernel"]
	return ok
}

// hasLCPShadowedInterface reports whether instance holds at least one enabled,
// unbarred interface (not disabled, not a bond member, not a mirror target)
// whose kind receives a Linux LCP host shadow on VPP.
func (j *listenerJudge) hasLCPShadowedInterface(instance string) bool {
	named := j.instances.Named()
	idx := slices.IndexFunc(named, func(n ni.Instance) bool { return n.Name == instance })
	if idx < 0 {
		return false
	}
	lcpEligible := lcpEligibleInterfaces(j.root, j.kinds)
	for _, member := range named[idx].Interfaces {
		if lcpEligible[member] {
			return true
		}
	}
	return false
}

// lcpEligibleInterfaces returns the set of configured interface names (and
// VLAN unit names `<entry>.<vlan-id>`) in root that are enabled, not bond
// members, not bridge members, not mirror destinations, and belong to a kind
// with an LCP host shadow (ifacekind.Names.HostSide).
func lcpEligibleInterfaces(root map[string]any, kinds []string) map[string]bool {
	section, _ := root[interfaceSection].(map[string]any)
	if len(section) == 0 {
		return nil
	}
	excluded := make(map[string]bool)
	for _, bond := range configvalue.ListEntries(section["bond"]) {
		if _, disabled := bond.Fields["disable"]; disabled {
			continue
		}
		for _, member := range configvalue.LeafList(bond.Fields["member"]) {
			excluded[member] = true
		}
	}
	for _, br := range configvalue.ListEntries(section["bridge"]) {
		if _, disabled := br.Fields["disable"]; disabled {
			continue
		}
		for _, member := range configvalue.LeafList(br.Fields["member"]) {
			excluded[member] = true
		}
	}
	for _, kind := range kinds {
		for _, entry := range configvalue.ListEntries(section[kind]) {
			mirror, _ := entry.Fields["mirror"].(map[string]any)
			if ingress, _ := mirror["ingress"].(string); ingress != "" {
				excluded[ingress] = true
			}
			if egress, _ := mirror["egress"].(string); egress != "" {
				excluded[egress] = true
			}
		}
	}
	eligible := make(map[string]bool)
	for _, kind := range kinds {
		names := ifacekind.Of(kind)
		if !names.HostSide {
			continue
		}
		for _, entry := range configvalue.ListEntries(section[kind]) {
			for _, dev := range ifacekind.Devices(kind, entry.Key, entry.Fields) {
				if _, disabled := dev.Fields["disable"]; disabled {
					continue
				}
				if !excluded[dev.Name] {
					eligible[dev.Name] = true
				}
				for _, unit := range configvalue.ListEntries(dev.Fields["unit"]) {
					vlanID, _ := unit.Fields["vlan-id"].(string)
					if vlanID == "" {
						continue
					}
					if _, unitDisabled := unit.Fields["disable"]; unitDisabled {
						continue
					}
					unitName := dev.Name + "." + vlanID
					if excluded[unitName] {
						continue
					}
					eligible[unitName] = true
				}
			}
		}
	}
	return eligible
}

// listenerOnLoopback refuses a loopback address in a named instance. Linux
// refuses the bind: the loopback addresses are not in the table of a VRF.
func listenerOnLoopback(entry *config.ListenerEntry, address netip.Addr) error {
	wildcard := netip.IPv4Unspecified()
	if address.Is6() {
		wildcard = netip.IPv6Unspecified()
	}
	var problem, fix textbuf.Buffer
	problem.Str(entry.Path).Str(" ip: ").Str(address.String()).
		Str(" is a loopback address, and network instance ").Str(entry.Instance).Str(" has none")
	fix.Str("set ").Str(entry.Path).Str(" ip ").Str(wildcard.String()).
		Str(", or delete ").Str(entry.Path).Str(instanceLeaf)
	return opererr.New(problem.String(),
		`the loopback addresses are in the default network instance only, so Linux refuses this listener with "cannot assign requested address"`,
		fix.String())
}

// listenerClampedToLoopback refuses an entry in a named instance when its
// service configuration forces every listener to bind on 127.0.0.1 regardless of
// the written ip leaf (AC-13: MCP without bind-remote true, web with insecure
// true).
func listenerClampedToLoopback(entry *config.ListenerEntry, reason, clampFix string) error {
	var problem, fix textbuf.Buffer
	problem.Str(entry.Path).Str(": ").Str(reason).
		Str(", and network instance ").Str(entry.Instance).Str(" has no loopback address")
	fix.Str(clampFix).Str(", or delete ").Str(entry.Path).Str(instanceLeaf)
	return opererr.New(problem.String(),
		`the loopback addresses are in the default network instance only, so Linux refuses this listener with "cannot assign requested address"`,
		fix.String())
}

// listenerAddressElsewhere refuses an address that only at, an interface of
// another instance than the one of entry, holds.
func listenerAddressElsewhere(entry *config.ListenerEntry, address netip.Addr, at ni.InstanceInterface) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(entry.Path).Str(" ip: address ").Str(address.String()).Str(" is only on interface ").
		Quoted(at.Interface).Str(", which belongs to network instance ").Str(at.Instance)
	if !entry.Service.OpensInInstances { // the entry is in the default instance, and cannot leave it
		fix.Str("delete ").Str(ni.ConfigRoot).Byte(' ').Str(ni.InstanceListKey).Byte(' ').
			Str(configtext.QuoteCommandWord(at.Instance)).Byte(' ').Str(ni.InterfaceLeaf).Byte(' ').
			Str(configtext.QuoteCommandWord(at.Interface))
		return opererr.New(problem.String(), "a listen address works in the default network instance only", fix.String())
	}
	why.Str("a listener in network instance ").Str(entry.Instance).Str(" answers only on the addresses of that instance")
	if at.Instance == ni.DefaultName {
		fix.Str("delete ").Str(entry.Path).Str(instanceLeaf)
	} else {
		fix.Str("set ").Str(entry.Path).Str(instanceLeaf).Byte(' ').Str(configtext.QuoteCommandWord(at.Instance))
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}
