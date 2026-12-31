// Design: docs/architecture/fleet-config.md -- centralized hub fleet task functional fixture registration
// Related: misc_fixture_managed_fleet_task.go -- managedFleetTaskShowDriver

package fixture

func init() {
	Register("managed/fleet-task-show", managedFleetTaskShowDriver)
}
