// Design: docs/functional-tests.md -- VPP telemetry stat-groups functional fixture registration.
// Related: vpp_telemetry_groups.go -- end-to-end driver proving AC-1 through AC-8 against the VPP memfd statseg stub.
// Related: vpp_telemetry_groups_prom.go -- Prometheus exposition parser and show vpp payload assertions.

package fixture

func init() {
	Register(vppTelemetryGroupsDriverName, vppTelemetryGroupsDriver)
}
