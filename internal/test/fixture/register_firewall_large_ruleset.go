// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- registration of the large ruleset config writer and kernel judge
// Related: firewall_large_ruleset_fixture.go -- the two fixtures

package fixture

func init() {
	Register("firewall/large-ruleset-config", largeRulesetConfig)
	Register("firewall/large-ruleset-check", largeRulesetCheck)
}
