// Design: docs/architecture/fleet-config.md -- the registry of managed devices
// Related: misc_fixture_managed_fleet_shorthand.go -- the shorthand comparison through the hub CLI

package fixture

func init() {
	Register("managed/fleet-device-shorthand", managedFleetDeviceShorthandDriver)
}
