// Design: docs/architecture/testing/runner-architecture.md -- compiled fixtures that a .ci drives
// Related: plugin_fixture_end_of_rib_table.go -- the driver this file registers

package fixture

func init() {
	Register("plugin/end-of-rib-follows-table", endOfRIBFollowsTable)
}
