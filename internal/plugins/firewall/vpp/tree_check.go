// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Whole-tree validation for VPP NAT44 masquerade interface addresses
// Related: nat_plan.go -- shared NAT planner used by verifier, tree check, role provider, and apply
// Related: interface_roles.go -- shares planNATFromTree
// Related: register.go -- registers verifyVPPNATTree with config.RegisterTreeValidator

package firewallvpp

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/iface/ifacekind"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	natMasqueradeTreeValidatorName = "firewall-vpp-nat-masquerade"
	natDoctorFix                   = "ze doctor"
)

// verifyVPPNATTree refuses a candidate configuration whose VPP masquerade
// outside interface carries more than one configured IPv4 address. Linux
// chooses the masquerade address by next hop, whereas VPP NAT44 binds the
// pool to the first IPv4 address on the interface alone. Zero or one IPv4
// addresses pass.
//
// Safe for concurrent use; does not modify tree.
func verifyVPPNATTree(tree *config.Tree) error {
	// refuse-by-default: guards config.RunTreeValidators -- a nil tree carries no configuration to check
	if tree == nil {
		return nil
	}
	plan, err := planNATFromTree(tree)
	if err != nil {
		return err
	}
	if plan.Active && plan.OutsideInterface != "" {
		if instName, ok := treeInterfaceNetworkInstance(tree, plan.OutsideInterface); ok {
			action := natActionSNAT
			if plan.SourceKind == natSourceMasquerade {
				action = natActionMasquerade
			}
			return refuseNonDefaultNATInterface(plan.OutsideTermLocation, action, "output-interface", plan.OutsideInterface, instName)
		}
	}
	for i := range plan.DNATs {
		d := &plan.DNATs[i]
		if d.Iface == "" {
			continue
		}
		if instName, ok := treeInterfaceNetworkInstance(tree, d.Iface); ok {
			return refuseNonDefaultNATInterface(d.Location, natActionDNAT, "input-interface", d.Iface, instName)
		}
	}
	if !plan.Active {
		return nil
	}
	if plan.SourceKind != natSourceMasquerade {
		return nil
	}
	if plan.OutsideInterface == "" {
		return nil
	}
	addrs, err := configuredIPv4Addresses(tree, plan.OutsideInterface)
	if err != nil {
		return err
	}
	if len(addrs) <= 1 {
		return nil
	}
	var tb textbuf.Buffer
	what := tb.Str(plan.OutsideTermLocation).Str(": masquerade on interface ").
		Quoted(plan.OutsideInterface).Str(" with ").Int(int64(len(addrs))).
		Str(" configured IPv4 addresses (").Join(addrs, ", ").
		Str(") is not supported by backend vpp").String()
	why := "Linux chooses the masquerade address by next hop, while VPP NAT44 takes only the first IPv4 address of the interface"
	fix := tb.Reset().Str("replace masquerade with snat to ").Str(addrs[0]).
		Str(" (or the wanted address), keep one IPv4 address on ").Str(plan.OutsideInterface).
		Str(", or ").Str(kernelFix).String()
	return opererr.New(what, why, fix)
}

// configuredIPv4Addresses returns the configured IPv4 addresses on targetIface
// across every schema-discovered interface kind (including ethernet, dummy,
// bond, tunnel, vxlan, wireguard, bridge, veth, xfrm, loopback, and VLAN
// sub-interfaces named <parent>.<vlan-id>).
func configuredIPv4Addresses(tree *config.Tree, targetIface string) ([]string, error) {
	ifaceTree := tree.GetContainer("interface")
	if ifaceTree == nil {
		return nil, nil
	}
	if ifaceTree.IsInactive() {
		return nil, nil
	}
	kinds, err := schemaInterfaceKinds()
	if err != nil {
		return nil, err
	}
	var addrs []string
	for _, kind := range kinds {
		entries := ifaceTree.GetList(kind)
		if len(entries) == 0 {
			continue
		}
		names := ifacekind.Of(kind)
		for _, name := range sortedTreeKeys(entries) {
			entry := entries[name]
			if isIfaceEntryDisabled(entry) {
				continue
			}
			if names.PortList != "" {
				ports := entry.GetList(names.PortList)
				for _, portName := range sortedTreeKeys(ports) {
					portEntry := ports[portName]
					if isIfaceEntryDisabled(portEntry) {
						continue
					}
					addrs = append(addrs, collectUnitIPv4Addresses(portName, portEntry, targetIface)...)
				}
				continue
			}
			addrs = append(addrs, collectUnitIPv4Addresses(name, entry, targetIface)...)
		}
	}
	if targetIface == "lo" || targetIface == "loopback" {
		if loTree := ifaceTree.GetContainer("loopback"); loTree != nil && !isIfaceEntryDisabled(loTree) {
			addrs = append(addrs, collectUnitIPv4Addresses(targetIface, loTree, targetIface)...)
		}
	}
	return addrs, nil
}

func collectUnitIPv4Addresses(parentName string, entry *config.Tree, targetIface string) []string {
	units := entry.GetList("unit")
	if len(units) == 0 {
		return nil
	}
	var addrs []string
	for _, unitName := range sortedTreeKeys(units) {
		unit := units[unitName]
		if isIfaceEntryDisabled(unit) {
			continue
		}
		unitIface := parentName
		if !unit.IsLeafInactive("vlan-id") {
			if vlanID, ok := unit.Get("vlan-id"); ok && vlanID != "" && vlanID != "0" {
				unitIface = parentName + "." + vlanID
			}
		}
		if unitIface != targetIface {
			continue
		}
		v4 := unit.GetContainer("ipv4")
		if v4 == nil {
			continue
		}
		if v4.IsInactive() {
			continue
		}
		for _, raw := range activeTreeLeafList(v4, "address") {
			if p, err := netip.ParsePrefix(raw); err == nil {
				if addr := p.Addr().Unmap(); addr.Is4() {
					addrs = append(addrs, addr.String())
				}
				continue
			}
			if a, err := netip.ParseAddr(raw); err == nil {
				if addr := a.Unmap(); addr.Is4() {
					addrs = append(addrs, addr.String())
				}
			}
		}
	}
	return addrs
}

func activeTreeLeafList(node *config.Tree, leaf string) []string {
	if node.IsLeafInactive(leaf) {
		return nil
	}
	members := node.GetSlice(leaf)
	if len(members) == 0 {
		raw, ok := node.Get(leaf)
		// refuse-by-default: guards collectUnitIPv4Addresses -- an absent address leaf means zero configured addresses
		if !ok {
			return nil
		}
		if raw == "" {
			return nil
		}
		members = strings.Fields(raw)
	}
	out := make([]string, 0, len(members))
	for _, m := range members {
		if m == "" {
			continue
		}
		out = append(out, m)
	}
	return out
}

func schemaInterfaceKinds() ([]string, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, opererr.Wrap(err,
			"VPP NAT interface addresses could not be checked: YANG schema unavailable",
			"The compiled interface schema is required to discover configured IPv4 addresses on the masquerade interface.",
			natDoctorFix,
		)
	}
	node, err := schema.Lookup("interface")
	if err != nil {
		return nil, opererr.Wrap(err,
			"VPP NAT interface addresses could not be checked: interface schema missing",
			"The compiled interface schema is required to discover configured IPv4 addresses on the masquerade interface.",
			natDoctorFix,
		)
	}
	container, ok := node.(*config.ContainerNode)
	if !ok {
		return nil, opererr.New(
			"VPP NAT interface addresses could not be checked: interface schema node is not a container",
			"The compiled interface schema is invalid, so configured IPv4 addresses cannot be checked.",
			natDoctorFix,
		)
	}
	children := container.Children()
	kinds := make([]string, 0, len(children))
	for _, child := range children {
		if container.Get(child).Kind() == config.NodeList {
			kinds = append(kinds, child)
		}
	}
	slices.Sort(kinds)
	return kinds, nil
}

func isIfaceEntryDisabled(entry *config.Tree) bool {
	if entry == nil {
		return true
	}
	if entry.IsInactive() {
		return true
	}
	if entry.IsLeafInactive("disable") {
		return false
	}
	v, ok := entry.Get("disable")
	return ok && v == "true"
}

func sortedTreeKeys(m map[string]*config.Tree) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func treeInterfaceNetworkInstance(tree *config.Tree, targetIface string) (string, bool) {
	netTree := tree.GetContainer("network")
	if netTree == nil {
		return "", false
	}
	if netTree.IsInactive() {
		return "", false
	}
	instances := netTree.GetList("instance")
	if len(instances) == 0 {
		return "", false
	}
	targetOS, hasTargetOS := resolveTreeEthernetOSName(tree, targetIface)
	for _, instName := range sortedTreeKeys(instances) {
		inst := instances[instName]
		if inst == nil {
			continue
		}
		if inst.IsInactive() {
			continue
		}
		for _, member := range activeTreeLeafList(inst, "interface") {
			if member == targetIface {
				return instName, true
			}
			if hasTargetOS && member == targetOS {
				return instName, true
			}
			if memberOS, ok := resolveTreeEthernetOSName(tree, member); ok && memberOS == targetIface {
				return instName, true
			}
		}
	}
	return "", false
}

func resolveTreeEthernetOSName(tree *config.Tree, ifaceName string) (string, bool) {
	ifaceTree := tree.GetContainer("interface")
	if ifaceTree == nil {
		return "", false
	}
	if ifaceTree.IsInactive() {
		return "", false
	}
	eths := ifaceTree.GetList("ethernet")
	if len(eths) == 0 {
		return "", false
	}
	parent, vlan, hasVLAN := strings.Cut(ifaceName, ".")
	entry := eths[parent]
	if isIfaceEntryDisabled(entry) {
		return "", false
	}
	if entry.IsLeafInactive("os-name") {
		return "", false
	}
	osName, ok := entry.Get("os-name")
	if !ok {
		return "", false
	}
	if osName == "" {
		return "", false
	}
	if hasVLAN {
		return osName + "." + vlan, true
	}
	return osName, true
}
