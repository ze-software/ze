// Design: docs/architecture/api/process-protocol.md -- interface event types

// Package events defines event constants for the interface component.
// This is a core leaf package, safe to import from any component or plugin.
package events

// Namespace is the event namespace for the interface component.
const Namespace = "interface"

// Interface event types.
const (
	EventCreated              = "created"
	EventUp                   = "up"
	EventDown                 = "down"
	EventAddrAdded            = "addr-added"
	EventAddrRemoved          = "addr-removed"
	EventAddressReplayRequest = "address-replay-request"
	EventDHCPAcquired         = "dhcp-acquired"
	EventDHCPRenewed          = "dhcp-renewed"
	EventDHCPExpired          = "dhcp-expired"
	// EventDHCPHeld repeats a lease a DHCP client holds, with the payload of its
	// last dhcp-acquired or dhcp-renewed event. EventDHCPReplayRequest asks for it.
	EventDHCPHeld          = "dhcp-held"
	EventDHCPReplayRequest = "dhcp-replay-request"
	EventRollback          = "rollback"
	EventRouterDiscovered  = "router-discovered"
	EventRouterLost        = "router-lost"
	// EventNDUserOption carries one Neighbor Discovery option the kernel
	// handed to userspace from a Router Advertisement it accepted
	// (RTM_NEWNDUSEROPT): RDNSS among them.
	EventNDUserOption = "nd-user-option"
)

// Address events of the named network instances. EventAddrAdded and
// EventAddrRemoved speak for the default instance only, so a consumer that knows
// no instance never takes the address of a member as the router's own. Their
// payload is AddrPayload, and that of this pair is InstanceAddrPayload.
const (
	EventInstanceAddrAdded   = "instance-addr-added"
	EventInstanceAddrRemoved = "instance-addr-removed"
)

// AddrPayload is the JSON payload of EventAddrAdded and EventAddrRemoved.
type AddrPayload struct {
	Name         string `json:"name"`
	Unit         int    `json:"unit"`
	Index        int    `json:"index"`
	Address      string `json:"address"`
	PrefixLength int    `json:"prefix-length"`
	Family       string `json:"family"`
	// Origin classifies the address as static, slaac, temporary or dynamic, so a
	// consumer can tell an address the kernel learned from one an operator wrote.
	Origin string `json:"origin,omitempty"`
}

// InstanceAddrPayload is the JSON payload of EventInstanceAddrAdded and
// EventInstanceAddrRemoved: the fields of AddrPayload, and the kernel route table
// of the instance the address is announced in. A removal names the table its
// addition named, also when the interface has left that instance since.
type InstanceAddrPayload struct {
	AddrPayload
	TableID uint32 `json:"table-id"`
}
