// Design: docs/architecture/meta/role.md -- fail-closed RFC 9234 OPEN validation probe
// Related: plugin_fixture_role_open_probe.go -- the BGP OPEN wire probe this file registers

package fixture

func init() {
	Register("plugin/bgp-role-open-probe", bgpRoleOpenProbeDriver)
}
