//go:build linux

// Design: docs/architecture/iface/management.md -- bond and LACP functional fixture registration
// Related: iface_bond_helpers_linux.go -- shared pure-netlink helpers and daemon lifecycle
// Related: iface_bond_fixture_linux.go -- LACP apply, MTU/MAC, min-links, member move, and reload drivers
// Related: iface_bond_dhcp_linux.go -- bond composition driver with in-process DHCPv4 DORA responder

package fixture

func init() {
	Register("plugin/iface-bond-lacp-apply", ifaceBondLACPApply)
	Register("plugin/iface-bond-lacp-apply-observer", ifaceBondLACPApplyObserver, StopsDaemon)
	Register("plugin/iface-bond-member-mtu-mac", ifaceBondMemberMTUMAC)
	Register("plugin/iface-bond-min-links-partner-refused", ifaceBondMinLinksPartnerRefused)
	Register("plugin/iface-bond-member-move", ifaceBondMemberMove)
	Register("plugin/iface-bond-reload", ifaceBondReload)
	Register("plugin/iface-bond-composition", ifaceBondComposition)
}
