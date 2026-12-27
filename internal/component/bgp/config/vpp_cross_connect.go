// Design: docs/architecture/config/syntax.md -- refuse BGP sessions over VPP cross-connect ports
// Related: register.go -- registers validateBGPVPPCrossConnect
// Related: register_interface_use.go -- peerLevelsInSection and addressLeaf

package bgpconfig

import (
	"errors"
	"net/netip"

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
// or session directly across VPP cross-connect ports, which have no Linux LCP
// host shadow in VPP Phase 3.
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

	xcPorts := collectVPPCrossConnectPorts(ifaceSection)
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
			block.OperatorPath, block.Tree.ToMap(), inst, reg, xcPorts, addrsFor(inst), nonXCPrefixes[inst],
		)...)
	}
	return errors.Join(refusals...)
}

func collectVPPCrossConnectPorts(ifaceSection *config.Tree) map[string][]netip.Prefix {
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
			ports[port.Key] = extractPortPrefixes(port.Value)
		}
	}
	return ports
}

func extractPortPrefixes(portTree *config.Tree) []netip.Prefix {
	var out []netip.Prefix
	for _, unit := range portTree.GetListOrdered("unit") {
		if !activeTree(unit.Value) {
			continue
		}
		for _, fam := range []string{vppXCIPv4, vppXCIPv6} {
			famTree := unit.Value.GetContainer(fam)
			if !activeTree(famTree) {
				continue
			}
			for _, raw := range leafListOrScalar(famTree, leafAddress) {
				if pfx, err := netip.ParsePrefix(raw); err == nil {
					out = append(out, netip.PrefixFrom(pfx.Addr().Unmap(), pfx.Bits()))
				}
			}
		}
	}
	return out
}

func collectNonXCPrefixesByInstance(
	ifaceSection *config.Tree,
	reg *ni.Registry,
	xcPorts map[string][]netip.Prefix,
) map[string][]netip.Prefix {
	out := make(map[string][]netip.Prefix)
	owners := instanceOwnersMap(reg)
	ifaceMap := ifaceSection.ToMap()
	for kind, rawList := range ifaceMap {
		if kind == listCrossConnect {
			continue
		}
		if kind == ifaceBackendLeaf {
			continue
		}
		for _, entry := range configvalue.ListEntries(rawList) {
			if _, disabled := entry.Fields["disable"]; disabled {
				continue
			}
			if _, isXC := xcPorts[entry.Key]; isXC {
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
) []error {
	if len(section) == 0 {
		return nil
	}
	owners := instanceOwnersMap(reg)
	var refusals []error

	checkLevel := func(level peerLevel, multihop bool) {
		if err := checkBGPLevelAgainstVPPXC(level, inst, multihop, owners, xcPorts, addrs, nonXCPrefixes); err != nil {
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
) error {
	remote, hasRemote := addressLeaf(configvalue.Section(blockConnectionRemote, level.fields), "ip")
	if hasRemote {
		if remote.Zone() != "" {
			if _, isXC := xcPorts[remote.Zone()]; isXC {
				return refuseBGPOverVPPXC(level.path+" connection remote ip", remote.Zone())
			}
		} else if !multihop {
			if port := connectedXCPort(remote.Unmap(), inst, owners, xcPorts, nonXCPrefixes); port != "" {
				return refuseBGPOverVPPXC(level.path+" connection remote ip", port)
			}
		}
	}

	bfdIface, _ := configvalue.Section(blockConnectionBFD, level.fields)["interface"].(string)
	if bfdIface != "" {
		if _, isXC := xcPorts[bfdIface]; isXC {
			return refuseBGPOverVPPXC(level.path+" connection bfd interface", bfdIface)
		}
	}

	if addrs != nil {
		if local, hasLocal := addressLeaf(configvalue.Section(blockConnectionLocal, level.fields), "ip"); hasLocal {
			if port, onlyXC := onlyXCHolder(addrs.Holders(local.Unmap()), xcPorts); onlyXC {
				return refuseBGPOverVPPXC(level.path+" connection local ip", port)
			}
		}
		if ll, hasLL := addressLeaf(configvalue.Section(configBlockSession, level.fields), "link-local"); hasLL {
			if port, onlyXC := onlyXCHolder(addrs.Holders(ll.Unmap()), xcPorts); onlyXC {
				return refuseBGPOverVPPXC(level.path+" session link-local", port)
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

func refuseBGPOverVPPXC(path, port string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(path).Str(": BGP sessions cannot use cross-connect port ").Str(configtext.QuoteCommandWord(port)).Str(" on VPP")
	why.Str("VPP pipe cross-connect ports have no Linux LCP host shadow, so BGP TCP/179 sessions cannot terminate across them")
	fix.Str("delete ").Str(path)
	return opererr.New(problem.String(), why.String(), fix.String())
}
