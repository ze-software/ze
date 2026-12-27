// Design: docs/architecture/fleet-config.md -- the divergence commands answer for the devices their caller may read

package fixture

// The driver for the divergence commands under accounts limited to some
// devices. Its body is misc_fixture_managed_fleet_divergence_scope.go.
func init() {
	Register("managed/fleet-divergence-scope", managedFleetDivergenceScopeDriver)
}
