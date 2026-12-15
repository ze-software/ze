// Design: docs/architecture/address-group-owner.md -- registration of the sourced policy address-group functional-test fixtures.
// Related: netfilter_fixture_address_group.go, netfilter_fixture_address_group_restart.go -- the drivers registered here.

package fixture

// The four drivers register here rather than in netfilter_fixture.go's init,
// because three of them serve the `plugin` suite and one the `firewall` suite,
// and one feature's fixtures belong together. The name is the path a `.ci`
// file spells after `le test fixture`.
func init() {
	Register("plugin/address-group-dns-update", addressGroupDNSUpdate)
	Register("plugin/address-group-clear", addressGroupClear)
	Register("plugin/address-group-restart-keeps-answers", addressGroupRestartKeepsAnswers)
	Register("firewall/firewall-cli-address-group-show", addressGroupShow)
}
