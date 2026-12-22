//go:build linux

// Design: docs/architecture/iface/logical-name-resolution.md -- a VLAN unit's learned state lives on <entry>.<vlan-id>
// Related: iface_dhcp_vlan_unit_linux.go -- the driver registered here

package fixture

func init() {
	// The daemon creates the veth pair and a VLAN on each end from the .ci
	// config, and its own DHCP server leases to its own client across them.
	Register("plugin/iface-dhcp-vlan-unit",
		observer02("iface-dhcp-vlan-unit-test", ifaceDHCPVLANUnit), StopsDaemon)
}
