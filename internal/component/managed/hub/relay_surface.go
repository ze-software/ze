// Design: docs/architecture/fleet-config.md -- what a device lets its hub run

package hub

// RelaySurface is the surface of a command a hub sent to a device it manages:
// what the audit log and the accounting record of the device name, and what the
// handler of a command reads when it must refuse the hub. Nobody can type it.
const RelaySurface = "fleet-relay"
