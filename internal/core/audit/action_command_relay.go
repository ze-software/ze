// Design: docs/architecture/fleet-config.md -- audit commands a hub runs on a managed device.

package audit

// ActionCommandRelay records a command attempt a hub sent to a managed device,
// or an attempt refused on the hub before the relay ran.
const ActionCommandRelay = "command.relay"
