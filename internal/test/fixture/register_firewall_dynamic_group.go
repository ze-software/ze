// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- registration of dynamic policy address-group functional fixture.
// Related: netfilter_fixture_firewall_dynamic_group.go -- end-to-end multi-chain learning, saturation, readback, drift, and reload fixture.

package fixture

func init() {
	Register("firewall/dynamic-group", firewallDynamicGroup)
}
