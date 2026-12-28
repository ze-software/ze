// Design: docs/architecture/doctor-and-health-checks.md -- the checks of the Linux side of VPP that read the configuration alone
// Overview: doctor.go -- vppDoctorChecks
// Related: doctor_lcp_pair.go -- the same code, for what the running daemon found
// Related: lcp.go -- checkHostName, the rule a request for a pair applies too
//
// Both checks judge a file before Ze runs it, so `ze doctor config <file>` shows
// their findings before an upgrade.

package ifacevpp

import (
	"net/netip"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/iface/ifacekind"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	bgpRoot       = "bgp"
	fibKernelName = "fib-kernel"

	// fixHostRoutes names both blocks: on VPP, Ze refuses a `fib kernel` block
	// with no `fib vpp` block beside it.
	fixHostRoutes = "set fib vpp, set fib kernel, then commit"
)

// linuxSide is one interface of a configuration that is to get a Linux device of
// the same name.
type linuxSide struct {
	name      string
	kind      iface.HostSideKind
	addresses []netip.Addr
	vlans     []linuxSide
}

// bgpSession is the end points a BGP peer, or the template of a dynamic group, is
// configured with. An end point that is no address, such as `auto`, is not valid.
type bgpSession struct {
	title         string
	local, remote netip.Addr
}

// linuxSideTree answers the active part of the configuration when its interfaces
// get Linux devices from VPP. applies is false when VPP is not the interface
// backend, or when LCP is off: no such device is wanted then.
func linuxSideTree(ctx diagnostic.DoctorCheckContext) (active *config.Tree, applies bool, err error) {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards vppDoctorChecks -- a context holding a non-*Tree is rejected by the doctor runner
	if !ok {
		return nil, false, nil
	}
	// refuse-by-default: guards vppDoctorChecks -- no configuration to judge
	if tree == nil {
		return nil, false, nil
	}
	if tree.GetContainer(interfaceRoot) == nil {
		return nil, false, nil
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, false, err
	}
	// Every check reads the one tree, so the inactive part goes from a copy.
	active = tree.Clone()
	config.PruneInactive(active, schema)
	ifaceTree := active.GetContainer(interfaceRoot)
	if ifaceTree == nil {
		return nil, false, nil
	}
	backend, err := resolveInterfaceBackend(ifaceTree)
	if err != nil {
		return nil, false, err
	}
	if backend != backendVPP {
		return nil, false, nil
	}
	enabled, err := resolveLCPEnabled(active)
	return active, enabled, err
}

// lcpConfigUnread says that a check could not judge the configuration.
func lcpConfigUnread(code string, cause error) []diagnostic.Diagnostic {
	var tb textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     code,
		Fix:      configValidateFix,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.Str("ze cannot tell which interfaces get a Linux device from VPP: ").Err(cause).String(),
	}}
}

// checkVPPLCPNames reports each port, VLAN and tunnel whose name VPP cannot give a
// Linux device. EnsureHostSide sends no request for such a name and records no
// fault, because this finding explains it. It is an error when a BGP neighbor has
// its local address there. A dummy and a bond are left out: their commit fails.
func checkVPPLCPNames(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, applies, err := linuxSideTree(ctx)
	if err != nil {
		return lcpConfigUnread(codeDoctorVPPLCPPair, err)
	}
	// refuse-by-default: guards vppDoctorChecks -- no interface is meant to have a Linux device from VPP, so no name is refused
	if !applies {
		return nil
	}
	sides, err := linuxSides(tree)
	if err != nil {
		return lcpConfigUnread(codeDoctorVPPLCPPair, err)
	}
	sessions := bgpSessions(tree)
	var diags []diagnostic.Diagnostic
	for i := range sides {
		side := &sides[i]
		if side.kind != iface.HostSideOwned {
			if cause := checkHostName(side.name); cause != nil {
				diags = append(diags, lcpNameDiagnostic(side, cause, sessions))
				continue // It names the VLANs too.
			}
		}
		for j := range side.vlans {
			if cause := checkHostName(side.vlans[j].name); cause != nil {
				diags = append(diags, lcpNameDiagnostic(&side.vlans[j], cause, sessions))
			}
		}
	}
	return diags
}

// lcpNameDiagnostic reports the refused name of side. A VLAN has no Linux device
// when its parent has none, so the finding is about the addresses of both.
func lcpNameDiagnostic(side *linuxSide, cause error, sessions []bgpSession) diagnostic.Diagnostic {
	fault := hostSideFault{configured: side.name, hostName: side.name, cause: cause}
	unbound := slices.Clone(side.addresses)
	for i := range side.vlans {
		fault.vlans = append(fault.vlans, side.vlans[i].name)
		unbound = append(unbound, side.vlans[i].addresses...)
	}
	found := lcpPairDiagnostic(&fault)

	var tb textbuf.Buffer
	tb.Str(found.Message)
	for i := range sessions {
		if !slices.Contains(unbound, sessions[i].local) {
			continue
		}
		found.Severity = diagnostic.SeverityError
		tb.Str(". BGP cannot bind ").Addr(sessions[i].local).Str(", the local address of ").
			Str(sessions[i].title).Str(", so that session does not come up")
	}
	found.Message = tb.String()
	return found
}

// checkVPPHostRoutes warns of the BGP neighbors that are in no prefix of a
// configured interface when no `fib kernel` block gives Linux Ze's routes. Linux
// sends the packets of BGP, and the prefixes on its devices are then all it knows
// of what is behind VPP.
func checkVPPHostRoutes(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, applies, err := linuxSideTree(ctx)
	if err != nil {
		return lcpConfigUnread(codeDoctorVPPHostRoutes, err)
	}
	// refuse-by-default: guards vppDoctorChecks -- Linux has no device of VPP, so a route of ze could not lead through it
	if !applies {
		return nil
	}
	if tree.GetContainerPath("fib/kernel") != nil {
		return nil
	}
	for i := range ctx.Plugins { // A bus endpoint can run it too.
		if ctx.Plugins[i].CompiledIdentity() == fibKernelName {
			return nil
		}
	}
	prefixes, err := interfacePrefixes(tree)
	if err != nil {
		return lcpConfigUnread(codeDoctorVPPHostRoutes, err)
	}
	var distant textbuf.Buffer
	for _, session := range bgpSessions(tree) {
		if !needsHostRoute(session.remote, prefixes) {
			continue
		}
		if distant.Len() > 0 {
			distant.Str(", ")
		}
		distant.Str(session.title).Str(" (").Addr(session.remote).Byte(')')
	}
	if distant.Len() == 0 {
		return nil
	}
	var tb textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorVPPHostRoutes,
		Fix:      fixHostRoutes,
		Severity: diagnostic.SeverityWarning,
		Message: tb.Str("Linux has no route through VPP to BGP ").Str(distant.String()).
			Str(": the address is in no prefix of a configured interface, and there is no `fib kernel` block to give Linux the routes of ze. " +
				"Linux sends the packets of BGP, so they leave by its default route, such as the one of the management port, or not at all, and the session does not come up. " +
				"Write both blocks: VPP gets its routes from `fib vpp`, and ze refuses a `fib kernel` block alone on VPP").String(),
	}}
}

// needsHostRoute reports whether Linux needs a route of Ze to reach remote. A
// link-local address is on the link of its interface, and a loopback one on this host.
func needsHostRoute(remote netip.Addr, prefixes []netip.Prefix) bool {
	if !remote.IsValid() {
		return false
	}
	if remote.IsLinkLocalUnicast() {
		return false
	}
	if remote.IsLoopback() {
		return false
	}
	return !slices.ContainsFunc(prefixes, func(prefix netip.Prefix) bool { return prefix.Contains(remote) })
}

// linuxSides answers the enabled interfaces of an active configuration that are to
// get a Linux device, with the VLANs over each. A bond member and the destination
// of a mirror get none, and neither does a VLAN when `vpp lcp auto-subint` is off.
func linuxSides(active *config.Tree) ([]linuxSide, error) {
	usages, err := interfaceRoleUsages(active)
	if err != nil {
		return nil, err
	}
	barred := make(map[string]bool)
	for i := range usages {
		switch usages[i].Role {
		case vppcomp.RoleMember, vppcomp.RoleMirrorDestination:
			barred[usages[i].Interface] = true
		case vppcomp.RoleUnspecified, vppcomp.RoleLCPPaired, vppcomp.RoleFeature:
		}
	}
	pairVLANs, err := resolveLCPBool(active, lcpAutoSubintLeaf)
	if err != nil {
		return nil, err
	}

	ifaceTree := active.GetContainer(interfaceRoot)
	var sides []linuxSide
	for _, of := range iface.HostSideLists() {
		portList := ifacekind.Of(of.Name).PortList
		if portList != "" {
			for _, xcName := range activeEntryNames(ifaceTree, of.Name) {
				xc := ifaceTree.GetList(of.Name)[xcName]
				if xc == nil {
					continue
				}
				ports := xc.GetList(portList)
				for _, name := range activeEntryNames(xc, portList) {
					if barred[name] {
						continue
					}
					side := linuxSide{name: name, kind: of.Kind}
					for _, unit := range enabledUnits(ports[name]) {
						addresses := prefixAddresses(unitPrefixes(unit))
						id, tagged := unitVLAN(unit)
						if !tagged {
							side.addresses = append(side.addresses, addresses...)
							continue
						}
						vlan := linuxSide{name: name + "." + strconv.Itoa(id), kind: of.Kind, addresses: addresses}
						if !barred[vlan.name] {
							sides = append(sides, vlan)
						}
					}
					sides = append(sides, side)
				}
			}
			continue
		}
		entries := ifaceTree.GetList(of.Name)
		for _, name := range activeEntryNames(ifaceTree, of.Name) {
			if barred[name] {
				continue
			}
			side := linuxSide{name: name, kind: of.Kind}
			for _, unit := range enabledUnits(entries[name]) {
				addresses := prefixAddresses(unitPrefixes(unit))
				id, tagged := unitVLAN(unit)
				if !tagged {
					side.addresses = append(side.addresses, addresses...)
					continue
				}
				if !pairVLANs {
					continue
				}
				vlan := linuxSide{name: name + "." + strconv.Itoa(id), kind: iface.HostSideVLAN, addresses: addresses}
				if !barred[vlan.name] {
					side.vlans = append(side.vlans, vlan)
				}
			}
			sides = append(sides, side)
		}
	}
	return sides, nil
}

// interfacePrefixes answers the prefix of each address on an enabled interface of
// an active configuration, whatever its kind.
func interfacePrefixes(active *config.Tree) ([]netip.Prefix, error) {
	kinds, err := schemaInterfaceKinds()
	if err != nil {
		return nil, err
	}
	ifaceTree := active.GetContainer(interfaceRoot)
	var prefixes []netip.Prefix
	for _, kind := range kinds {
		entries := ifaceTree.GetList(kind)
		for _, name := range activeEntryNames(ifaceTree, kind) {
			for _, unit := range enabledUnits(entries[name]) {
				prefixes = append(prefixes, unitPrefixes(unit)...)
			}
		}
	}
	return prefixes, nil
}

func enabledUnits(entry *config.Tree) []*config.Tree {
	units := entry.GetList("unit")
	enabled := make([]*config.Tree, 0, len(units))
	for _, name := range sortedKeys(units) {
		if !isInterfaceEntryDisabled(units[name]) {
			enabled = append(enabled, units[name])
		}
	}
	return enabled
}

// unitVLAN answers the VLAN id of a unit, and false for a unit without a tag. An
// id that is no number is refused when the file is read.
func unitVLAN(unit *config.Tree) (id int, tagged bool) {
	written, _ := unit.Get("vlan-id")
	id, err := strconv.Atoi(written)
	if err != nil {
		return 0, false
	}
	return id, id > 0
}

// unitPrefixes answers the addresses of a unit with their prefix lengths. Text
// that is no prefix is left out: the interface configuration refuses it.
func unitPrefixes(unit *config.Tree) []netip.Prefix {
	var prefixes []netip.Prefix
	for _, family := range []string{familyIPv4, familyIPv6} {
		addressing := unit.GetContainer(family)
		if addressing == nil {
			continue
		}
		for _, written := range activeLeafListMembers(addressing, "address") {
			if prefix, err := netip.ParsePrefix(written); err == nil {
				prefixes = append(prefixes, prefix)
			}
		}
	}
	return prefixes
}

func prefixAddresses(prefixes []netip.Prefix) []netip.Addr {
	addresses := make([]netip.Addr, 0, len(prefixes))
	for _, prefix := range prefixes {
		addresses = append(addresses, prefix.Addr())
	}
	return addresses
}

// bgpSessions answers the sessions an active configuration has, in the order of
// their names: each peer, with the values of its group where it has none, and each
// dynamic group, whose members have no address of their own in the file.
func bgpSessions(active *config.Tree) []bgpSession {
	bgp := active.GetContainer(bgpRoot)
	if bgp == nil {
		return nil
	}
	var sessions []bgpSession
	addPeers := func(owner *config.Tree, group map[string]any) {
		peers := owner.GetList("peer")
		for _, name := range sortedKeys(peers) {
			peer := peers[name].ToMap()
			var tb textbuf.Buffer
			sessions = append(sessions, bgpSession{
				title: tb.Str("neighbor ").Quoted(name).String(),
				local: firstAddress(bgpLocalIP, peer, group), remote: firstAddress(config.BGPRemoteIP, peer, group),
			})
		}
	}
	addPeers(bgp, nil)
	groups := bgp.GetList("group")
	for _, name := range sortedKeys(groups) {
		group := groups[name].ToMap()
		if config.IsDynamicBGPGroup(group) {
			var tb textbuf.Buffer
			sessions = append(sessions, bgpSession{
				title: tb.Str("the neighbors of group ").Quoted(name).String(), local: firstAddress(bgpLocalIP, group),
			})
		}
		addPeers(groups[name], group)
	}
	return sessions
}

// firstAddress answers the address in the first of sources that holds the leaf
// read reads. It is not valid when none does, or when the value is no address.
func firstAddress(read func(map[string]any) (string, bool), sources ...map[string]any) netip.Addr {
	for _, source := range sources {
		written, held := read(source)
		if !held {
			continue
		}
		address, err := netip.ParseAddr(written)
		if err != nil {
			return netip.Addr{} // `auto` or `dynamic`: no address to judge.
		}
		return address.Unmap().WithZone("")
	}
	return netip.Addr{}
}

// bgpLocalIP answers the `connection > local > ip` value of a peer or a group, as
// config.BGPRemoteIP does for the other end.
func bgpLocalIP(source map[string]any) (string, bool) {
	connection, ok := source["connection"].(map[string]any)
	if !ok {
		return "", false
	}
	local, ok := connection["local"].(map[string]any)
	if !ok {
		return "", false
	}
	written, ok := local["ip"].(string)
	return written, ok && written != ""
}
