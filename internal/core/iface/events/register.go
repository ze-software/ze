// Design: docs/architecture/api/process-protocol.md -- interface address replay

package events

import "github.com/ze-software/ze/internal/core/events"

// AddressReplayRequest asks an active interface monitor to publish its current
// usable addresses, as addr-added events for the default network instance and as
// instance-addr-added events for the named ones. A consumer MUST subscribe before it
// emits this signal. The request never starts an inactive backend.
var AddressReplayRequest = events.RegisterSignal(Namespace, EventAddressReplayRequest)

// DHCPReplayRequest asks every DHCP client to publish the leases it holds now, each
// as a dhcp-held event. A consumer MUST subscribe to dhcp-held before it emits this
// signal. Live events and the answer are not ordered, so a consumer MUST NOT let a
// dhcp-held event replace what a dhcp-acquired or dhcp-renewed event told it. Nobody
// answers while no client holds a lease.
var DHCPReplayRequest = events.RegisterSignal(Namespace, EventDHCPReplayRequest)
