// Design: docs/architecture/fleet-config.md -- functional test registration for hub-to-device command relay

package fixture

func init() {
	Register("managed/fleet-command-relay", managedFleetCommandRelayDriver)
}
