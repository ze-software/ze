// Design: docs/architecture/config/syntax.md -- refuse BGP sessions over VPP cross-connect ports
// Related: register.go -- registers validateBGPVPPCrossConnect
// Related: register_interface_use.go -- peerLevelsInSection and addressLeaf

package bgpconfig

import (
	"errors"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	ifaceBackendLeaf  = "backend"
	ifaceBackendVPP   = "vpp"
	listCrossConnect  = "cross-connect"
	listCrossPort     = "port"
	containerMultihop = "multihop"
	leafAddress       = "address"
	vppXCIPv4         = "ipv4"
	vppXCIPv6         = "ipv6"
)

// validateBGPVPPCrossConnect refuses BGP peer/group configurations that bind to
// or session directly across VPP cross-connect ports when those ports have no
// Linux LCP host shadow in Ze's host namespace (for example when vpp.lcp.enabled
// is false, vpp.lcp.netns is non-empty, or the port is enslaved to a bridge).
func validateBGPVPPCrossConnect(tree *config.Tree) error {
	if !activeTree(tree) {
		return nil
	}
	ifaceSection := tree.GetContainer(interfaceSection)
	if !activeTree(ifaceSection) {
		return nil
	}
	backend, _ := ifaceSection.Get(ifaceBackendLeaf)
	if backend != ifaceBackendVPP {
		return nil
	}

	lcpEnabled, lcpNetns := vppLCPHostMirrored(tree)
	bridgeMembers := collectVPPBridgeMembers(ifaceSection)
	xcPorts := collectVPPCrossConnectPorts(ifaceSection, bridgeMembers, lcpEnabled && lcpNetns == "")
	if len(xcPorts) == 0 {
		return nil
	}
	blocks := config.BGPBlocks(tree)
	if len(blocks) == 0 {
		return nil
	}

	rootMap := tree.ToPluginMap()
	reg, regErr := ni.ParseMap(rootMap)
	if regErr != nil {
		return regErr
	}
	kinds, kindsErr := config.ListsUnder(interfaceSection)
	if kindsErr != nil {
		return kindsErr
	}
	nonXCPrefixes := collectNonXCPrefixesByInstance(ifaceSection, reg, xcPorts)
	instAddrs := make(map[string]*ni.InstanceAddresses)
	addrsFor := func(inst string) *ni.InstanceAddresses {
		if a, ok := instAddrs[inst]; ok {
			return a
		}
		a := ni.AddressesOf(inst, reg, rootMap, kinds)
		instAddrs[inst] = a
		return a
	}

	lcpCause := vppXCLCPCause{
		lcpEnabled:    lcpEnabled,
		lcpNetns:      lcpNetns,
		bridgeMembers: bridgeMembers,
	}
	var refusals []error
	for _, block := range blocks {
		if !activeTree(block.Tree) {
			continue
		}
		inst := block.Instance
		if inst == "" {
			inst = ni.DefaultName
		}
		refusals = append(refusals, checkBGPBlockAgainstVPPXC(
			block.OperatorPath, block.Tree.ToMap(), inst, reg, xcPorts, addrsFor(inst), nonXCPrefixes[inst], lcpCause,
		)...)
	}
	return errors.Join(refusals...)
}

type vppXCLCPCause struct {
	lcpEnabled    bool
	lcpNetns      string
	bridgeMembers map[string]bool
}

func vppLCPHostMirrored(tree *config.Tree) (enabled bool, netns string) {
	enabled = true
	if !activeTree(tree) {
		return enabled, ""
	}
	vppTree := tree.GetContainer("vpp")
	if !activeTree(vppTree) {
		return enabled, ""
	}
	lcpTree := vppTree.GetContainer("lcp")
	if !activeTree(lcpTree) {
		return enabled, ""
	}
	lcpMap := lcpTree.ToMap()
	switch raw := lcpMap["enabled"].(type) {
	case string:
		enabled = raw == "true"
	case bool:
		enabled = raw
	}
	if rawNetns, ok := lcpMap["netns"].(string); ok {
		netns = strings.TrimSpace(rawNetns)
	}
	return enabled, netns
}

func collectVPPBridgeMembers(ifaceSection *config.Tree) map[string]bool {
	bridges := ifaceSection.GetListOrdered("bridge")
	if len(bridges) == 0 {
		return nil
	}
	var members map[string]bool
	for _, br := range bridges {
		if !activeTree(br.Value) {
			continue
		}
		brMap := br.Value.ToMap()
		if _, disabled := brMap["disable"]; disabled {
			continue
		}
		for _, member := range configvalue.LeafList(brMap["member"]) {
			if members == nil {
				members = make(map[string]bool)
			}
			members[member] = true
		}
	}
	return members
}

func collectVPPCrossConnectPorts(
	ifaceSection *config.Tree,
	bridgeMembers map[string]bool,
	lcpHostMirrored bool,
) map[string][]netip.Prefix {
	xcs := ifaceSection.GetListOrdered(listCrossConnect)
	if len(xcs) == 0 {
		return nil
	}
	ports := make(map[string][]netip.Prefix, 2*len(xcs))
	for _, xc := range xcs {
		if !activeTree(xc.Value) {
			continue
		}
		for _, port := range xc.Value.GetListOrdered(listCrossPort) {
			if !activeTree(port.Value) {
				continue
			}
			if _, disabled := port.Value.Get("disable"); disabled {
				continue
			}
			basePrefixes, vlanPrefixes := extractPortUnitPrefixes(port.Value)
			if !lcpHostMirrored || bridgeMembers[port.Key] {
				ports[port.Key] = basePrefixes
			}
			for vlanID, prefixes := range vlanPrefixes {
				unitDev := port.Key + "." + vlanID
				if !lcpHostMirrored || bridgeMembers[unitDev] {
					ports[unitDev] = prefixes
				}
			}
		}
	}
	return ports
}

func extractPortUnitPrefixes(portTree *config.Tree) (base []netip.Prefix, vlans map[string][]netip.Prefix) {
	for _, unit := range portTree.GetListOrdered("unit") {
		if !activeTree(unit.Value) {
			continue
		}
		if _, disabled := unit.Value.Get("disable"); disabled {
			continue
		}
		var prefixes []netip.Prefix
		for _, fam := range []string{vppXCIPv4, vppXCIPv6} {
			famTree := unit.Value.GetContainer(fam)
			if !activeTree(famTree) {
				continue
			}
			for _, raw := range leafListOrScalar(famTree, leafAddress) {
				if pfx, err := netip.ParsePrefix(raw); err == nil {
					prefixes = append(prefixes, netip.PrefixFrom(pfx.Addr().Unmap(), pfx.Bits()))
				}
			}
		}
		vlanID, _ := unit.Value.Get("vlan-id")
		if vlanID == "" {
			base = append(base, prefixes...)
			continue
		}
		if vlans == nil {
			vlans = make(map[string][]netip.Prefix)
		}
		vlans[vlanID] = append(vlans[vlanID], prefixes...)
	}
	return base, vlans
}

func collectNonXCPrefixesByInstance(
	ifaceSection *config.Tree,
	reg *ni.Registry,
	noLCPXCPorts map[string][]netip.Prefix,
) map[string][]netip.Prefix {
	out := make(map[string][]netip.Prefix)
	owners := instanceOwnersMap(reg)
	ifaceMap := ifaceSection.ToMap()
	for kind, rawList := range ifaceMap {
		if kind == listCrossConnect {
			for _, xc := range configvalue.ListEntries(rawList) {
				for _, port := range configvalue.ListEntries(xc.Fields[listCrossPort]) {
					if _, disabled := port.Fields["disable"]; disabled {
						continue
					}
					addCrossConnectPrefixesByInstance(port.Key, port.Fields, owners, noLCPXCPorts, out)
				}
			}
			continue
		}
		if kind == ifaceBackendLeaf {
			continue
		}
		for _, entry := range configvalue.ListEntries(rawList) {
			if _, disabled := entry.Fields["disable"]; disabled {
				continue
			}
			if _, noLCP := noLCPXCPorts[entry.Key]; noLCP {
				continue
			}
			addEntryPrefixesByInstance(entry.Key, entry.Fields, owners, out)
		}
		// loopback is a single container rather than a list.
		if kind == "loopback" {
			if rawMap, ok := rawList.(map[string]any); ok {
				if _, disabled := rawMap["disable"]; !disabled {
					addEntryPrefixesByInstance("lo", rawMap, owners, out)
				}
			}
		}
	}
	return out
}

func addCrossConnectPrefixesByInstance(
	portName string,
	fields map[string]any,
	owners map[string]string,
	noLCPXCPorts map[string][]netip.Prefix,
	out map[string][]netip.Prefix,
) {
	for _, unit := range configvalue.ListEntries(fields["unit"]) {
		if _, disabled := unit.Fields["disable"]; disabled {
			continue
		}
		dev := portName
		if vid, _ := unit.Fields["vlan-id"].(string); vid != "" {
			dev = portName + "." + vid
		}
		if _, noLCP := noLCPXCPorts[dev]; noLCP {
			continue
		}
		inst := owners[dev]
		if inst == "" {
			inst = ni.DefaultName
		}
		for _, fam := range []string{vppXCIPv4, vppXCIPv6} {
			famMap, _ := unit.Fields[fam].(map[string]any)
			for _, raw := range configvalue.LeafList(famMap[leafAddress]) {
				if pfx, err := netip.ParsePrefix(raw); err == nil {
					out[inst] = append(out[inst], netip.PrefixFrom(pfx.Addr().Unmap(), pfx.Bits()))
				}
			}
		}
	}
}

func addEntryPrefixesByInstance(
	entryName string,
	fields map[string]any,
	owners map[string]string,
	out map[string][]netip.Prefix,
) {
	for _, unit := range configvalue.ListEntries(fields["unit"]) {
		if _, disabled := unit.Fields["disable"]; disabled {
			continue
		}
		dev := entryName
		if vid, _ := unit.Fields["vlan-id"].(string); vid != "" {
			dev = entryName + "." + vid
		}
		inst := owners[dev]
		if inst == "" {
			inst = ni.DefaultName
		}
		for _, fam := range []string{vppXCIPv4, vppXCIPv6} {
			famMap, _ := unit.Fields[fam].(map[string]any)
			for _, raw := range configvalue.LeafList(famMap[leafAddress]) {
				if pfx, err := netip.ParsePrefix(raw); err == nil {
					out[inst] = append(out[inst], netip.PrefixFrom(pfx.Addr().Unmap(), pfx.Bits()))
				}
			}
		}
	}
}

func instanceOwnersMap(reg *ni.Registry) map[string]string {
	owners := make(map[string]string)
	if reg == nil {
		return owners
	}
	for _, inst := range reg.Named() {
		for _, ifname := range inst.Interfaces {
			owners[ifname] = inst.Name
		}
	}
	return owners
}

func checkBGPBlockAgainstVPPXC(
	opPath string,
	section map[string]any,
	inst string,
	reg *ni.Registry,
	xcPorts map[string][]netip.Prefix,
	addrs *ni.InstanceAddresses,
	nonXCPrefixes []netip.Prefix,
	cause vppXCLCPCause,
) []error {
	if len(section) == 0 {
		return nil
	}
	owners := instanceOwnersMap(reg)
	var refusals []error

	checkLevel := func(level peerLevel, multihop bool) {
		if err := checkBGPLevelAgainstVPPXC(level, inst, multihop, owners, xcPorts, addrs, nonXCPrefixes, cause); err != nil {
			refusals = append(refusals, err)
		}
	}

	for _, peer := range peerListLevels(section[configListPeer], opPath+" "+configListPeer+" ") {
		checkLevel(peer, levelHasMultihop(peer.fields))
	}
	for _, group := range configvalue.ListEntries(section[configListGroup]) {
		groupPath := opPath + " " + configListGroup + " " + configtext.QuoteCommandWord(group.Key)
		groupMH := levelHasMultihop(group.Fields)
		checkLevel(peerLevel{path: groupPath, name: group.Key, group: true, fields: group.Fields}, groupMH)
		for _, peer := range peerListLevels(group.Fields[configListPeer], groupPath+" "+configListPeer+" ") {
			checkLevel(peer, groupMH || levelHasMultihop(peer.fields))
		}
	}
	return refusals
}

func levelHasMultihop(fields map[string]any) bool {
	session := configvalue.Section(configBlockSession, fields)
	_, ok := session[containerMultihop]
	return ok
}

func checkBGPLevelAgainstVPPXC(
	level peerLevel,
	inst string,
	multihop bool,
	owners map[string]string,
	xcPorts map[string][]netip.Prefix,
	addrs *ni.InstanceAddresses,
	nonXCPrefixes []netip.Prefix,
	cause vppXCLCPCause,
) error {
	remote, hasRemote := addressLeaf(configvalue.Section(blockConnectionRemote, level.fields), "ip")
	if hasRemote {
		if remote.Zone() != "" {
			if _, isXC := xcPorts[remote.Zone()]; isXC {
				return refuseBGPOverVPPXC(level.path+" connection remote ip", remote.Zone(), cause)
			}
		} else if !multihop {
			if port := connectedXCPort(remote.Unmap(), inst, owners, xcPorts, nonXCPrefixes); port != "" {
				return refuseBGPOverVPPXC(level.path+" connection remote ip", port, cause)
			}
		}
	}

	bfdIface, _ := configvalue.Section(blockConnectionBFD, level.fields)["interface"].(string)
	if bfdIface != "" {
		if _, isXC := xcPorts[bfdIface]; isXC {
			return refuseBGPOverVPPXC(level.path+" connection bfd interface", bfdIface, cause)
		}
	}

	if addrs != nil {
		if local, hasLocal := addressLeaf(configvalue.Section(blockConnectionLocal, level.fields), "ip"); hasLocal {
			if port, onlyXC := onlyXCHolder(addrs.Holders(local.Unmap()), xcPorts); onlyXC {
				return refuseBGPOverVPPXC(level.path+" connection local ip", port, cause)
			}
		}
		if ll, hasLL := addressLeaf(configvalue.Section(configBlockSession, level.fields), "link-local"); hasLL {
			if port, onlyXC := onlyXCHolder(addrs.Holders(ll.Unmap()), xcPorts); onlyXC {
				return refuseBGPOverVPPXC(level.path+" session link-local", port, cause)
			}
		}
	}
	return nil
}

func onlyXCHolder(holders []ni.AddressHolder, xcPorts map[string][]netip.Prefix) (string, bool) {
	if len(holders) == 0 {
		return "", false
	}
	firstPort := ""
	for _, h := range holders {
		if _, isXC := xcPorts[h.Interface]; !isXC {
			return "", false
		}
		if firstPort == "" {
			firstPort = h.Interface
		}
	}
	return firstPort, true
}

func connectedXCPort(
	remote netip.Addr,
	inst string,
	owners map[string]string,
	xcPorts map[string][]netip.Prefix,
	nonXCPrefixes []netip.Prefix,
) string {
	if !remote.IsValid() {
		return ""
	}
	for _, pfx := range nonXCPrefixes {
		if pfx.Contains(remote) {
			return ""
		}
	}
	for port, prefixes := range xcPorts {
		portInst := owners[port]
		if portInst == "" {
			portInst = ni.DefaultName
		}
		if portInst != inst {
			continue
		}
		for _, pfx := range prefixes {
			if pfx.Contains(remote) {
				return port
			}
		}
	}
	return ""
}

func refuseBGPOverVPPXC(path, port string, cause vppXCLCPCause) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(path).Str(": BGP sessions cannot use cross-connect port ").Str(configtext.QuoteCommandWord(port)).Str(" on VPP")
	fix.Str("delete ").Str(path)
	switch {
	case !cause.lcpEnabled:
		why.Str("VPP cross-connect port ").Str(port).Str(" has no Linux LCP host shadow while vpp lcp enabled is false, so BGP TCP/179 sessions cannot terminate across it")
		fix.Str(", or set vpp lcp enabled true")
	case cause.lcpNetns != "":
		why.Str("with vpp lcp netns ").Str(cause.lcpNetns).Str(" set, LCP mirrors live in that namespace instead of Ze's host namespace where BGP opens TCP/179 sockets")
		fix.Str(", or delete vpp lcp netns")
	default:
		why.Str("cross-connect port ").Str(port).Str(" is enslaved to a bridge and has no Linux LCP host shadow, so BGP TCP/179 sessions cannot terminate across it")
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}
