// Design: docs/architecture/iface/management.md -- the device of a network instance, its members, rules and routes
// Related: instance_place.go -- the one caller that orders these writes
// Related: backend.go -- Backend, which this capability completes
// Related: device_owner.go -- the alias that marks a device as Ze's

package iface

import (
	"errors"

	"github.com/ze-software/ze/internal/core/rtproto"
)

// ErrAddressFamilyAbsent is the answer of InstanceBackend.InstanceRules and
// InstanceBackend.HasUnreachableDefault for a family the kernel does not have, such as IPv6
// with ipv6.disable=1. It is no failed read: such a kernel holds no rule and no route of
// that family, and refuses each write of one.
var ErrAddressFamilyAbsent = errors.New("iface: the kernel does not have this address family")

// InstanceBackend is what a backend offers beside Backend when it can hold named network
// instances. A caller asks for it by type assertion: the kernel backend on Linux has it,
// and a backend without it holds the default instance only.
//
// A device of an instance is a Linux VRF device with the name of the instance. It is
// deleted with Backend.DeleteInterface, and set up and down as every other device. The
// instance a device is in is the InstanceDevice whose Index is the MasterIndex of its
// InterfaceInfo.
//
// Each method reads the kernel before it writes, so a call whose result is there already
// writes nothing and answers nil. The table of each call MUST be one of the range that
// iprule.VRFTables holds for instances, and any other is refused.
type InstanceBackend interface {
	// ListInstanceDevices answers every VRF device, those that Ze did not make included.
	ListInstanceDevices() ([]InstanceDevice, error)
	// CreateInstanceDevice makes the device and marks it with alias. It fails when a
	// device has the name already. The device stays down: the caller writes the
	// unreachable default route of its table first, and then sets it up. A crash between
	// the two writes leaves a device with no alias.
	CreateInstanceDevice(name string, table uint32, alias string) error
	// MarkInstanceDevice gives a VRF device that is there the alias. An empty alias takes
	// the mark away, which undoes the adoption of a device that Ze did not make.
	MarkInstanceDevice(name, alias string) error

	// JoinInstance puts member in instance. A member that is in another instance, or that
	// is a port of a bridge or a bond, is refused: the caller releases it first. An absent
	// member answers ErrInterfaceNotFound, and an absent instance does not.
	//
	// The kernel takes a running member down and up. Its IPv6 addresses can go with that,
	// and between the two the member runs with the routes it had. A member that must not
	// run in the default instance is set down by the caller before the call.
	JoinInstance(member, instance string) error
	// LeaveInstance puts member back in the default instance. A device with no master, and
	// a port of a bridge or a bond, is in no instance of its own and stays as it is. An
	// absent member answers ErrInterfaceNotFound.
	LeaveInstance(member string) error
	// SetVLANLoose says whether a VLAN goes its own way: a loose one stays down when its parent
	// goes up, and up when its parent goes down. A change leaves the VLAN up or down as it is.
	// An absent VLAN answers ErrInterfaceNotFound, and a device of another kind is refused.
	SetVLANLoose(vlan string, loose bool) error
	// CreatorIn answers a creator whose new devices never are up outside their instance:
	// each one joins before it is set up. instanceOf gets the kernel name of the device,
	// each end of a veth pair by itself, and answers the name of its instance, or "" for
	// the default one. The device of that instance MUST be there. A device that cannot
	// join is deleted again, but for a VLAN, which stays down until it is created again.
	CreatorIn(instanceOf func(device string) string) DeviceCreator

	// ReplaceUnreachableDefault writes the default route that ends each lookup in table
	// which finds no other route (iprule.UnreachableDefaultMetric), for IPv6 or for IPv4.
	ReplaceUnreachableDefault(table uint32, v6 bool) error
	// DeleteUnreachableDefault removes that route. It names no device, so the deletion of
	// the instance device leaves it in the table.
	DeleteUnreachableDefault(table uint32, v6 bool) error
	// HasUnreachableDefault reports whether table holds the route that
	// ReplaceUnreachableDefault writes, whoever wrote it.
	HasUnreachableDefault(table uint32, v6 bool) (bool, error)

	// InstanceRules answers every routing rule of the family in the order of the kernel.
	InstanceRules(v6 bool) ([]InstalledRule, error)
	// AddInstanceRule adds the rule unless it is there. LocalRule is there when any rule
	// does the same. The two others are there only with the protocol that Ze writes: one
	// of another program does not count, because that program can remove it.
	AddInstanceRule(rule InstanceRule, v6 bool) error
	// DeleteInstanceRule deletes each rule that AddInstanceRule would take for rule, and
	// no other. It refuses before the first delete when the kernel would take a rule with
	// a selector in its place. For LocalRuleWithInstance it then leaves the rule, which
	// does no harm, says so in the log and answers nil.
	//
	// The caller of a delete of LocalRule or LocalRuleWithInstance MUST have added the
	// other one before, and the delete is refused without it: no packet would reach the
	// router's own addresses.
	DeleteInstanceRule(rule InstanceRule, v6 bool) error

	// AddRouteInTable, RemoveRouteInTable and ListRoutesInTable are the route methods of
	// Backend for the table of an instance. ifaceName is a member of that instance.
	AddRouteInTable(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto, table uint32) error
	RemoveRouteInTable(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto, table uint32) error
	ListRoutesInTable(ifaceName, destCIDR string, table uint32) ([]RouteInfo, error)
}

// DeviceCreator is the part of Backend that makes the devices a configuration names. A
// Backend is one, and makes them in the default network instance.
type DeviceCreator interface {
	CreateDummy(name string) error
	CreateVeth(name, peerName string) error
	CreateBridge(name string) error
	CreateVLAN(spec VLANSpec) error
	CreateTunnel(spec TunnelSpec) error
	CreateWireguardDevice(name string) error
	CreateXFRM(spec XFRMSpec) error
	CreateBond(spec BondSpec) error
}

// InstanceDevice is a VRF device the kernel holds, whoever made it. Alias tells whose it
// is: one that Ze made has the mark of an owned device.
type InstanceDevice struct {
	Name  string
	Index int
	Alias string
	Table uint32
}

// InstanceRule is one of the routing rules the interface component moves, adds or deletes
// for named network instances.
type InstanceRule uint8

const (
	// InstanceRuleUnspecified is a rule that is none of the others.
	InstanceRuleUnspecified InstanceRule = iota
	// LocalRule is the rule of the local table where the kernel puts it
	// (iprule.LocalPriority).
	LocalRule
	// LocalRuleWithInstance is the rule of the local table where it belongs while a named
	// instance exists (iprule.LocalPriorityWithInstance).
	LocalRuleWithInstance
	// L3mdevRule sends a packet of an instance to the table of that instance
	// (iprule.L3mdevPriority). The kernel adds it with the first VRF device of a network
	// namespace, and never again there.
	L3mdevRule
)

// InstalledRule is a routing rule the kernel holds. Rule tells whether it does the same as
// one of those of InstanceRule. Table is 0 for a rule that names none, InputInterface is
// empty for a rule that names none, and a Mask of 0 means that the rule asks for no mark.
type InstalledRule struct {
	Rule           InstanceRule
	Priority       int
	Table          uint32
	Mark           uint32
	Mask           uint32
	InputInterface string
	Protocol       uint8
}

// InstanceTable is one FIB table reported by a TableInstanceBackend (such as
// VPP's IPv4 and IPv6 FIB tables).
type InstanceTable struct {
	TableID uint32
	IsIP6   bool
	Name    string
}

// InterfaceTableBinding records the VPP IPv4 and IPv6 table IDs currently
// bound to one interface.
type InterfaceTableBinding struct {
	Name   string
	OsName string
	Table4 uint32
	Table6 uint32
}

// TableInstanceBackend is what a table-based data plane (VPP) implements
// beside Backend when it isolates network instances using per-AF FIB tables
// and sw_interface_set_table instead of Linux kernel VRF devices.
//
// Each mutating method reads current state first and is idempotent. Table 0 and
// MainTableID are owned by the default instance and fib-vpp and MUST never be
// created or deleted by EnsureInstanceTable or DeleteInstanceTable.
type TableInstanceBackend interface {
	// SetMainTableID configures the VPP table ID representing the default
	// network instance (from fib.vpp.table-id; 0 when omitted).
	SetMainTableID(tableID uint32)
	// MainTableID answers the currently configured main VPP table ID.
	MainTableID() uint32
	// ListInstanceTables returns every IPv4 and IPv6 FIB table currently
	// present in the data plane (via ip_table_dump).
	ListInstanceTables() ([]InstanceTable, error)
	// EnsureInstanceTable creates any missing IPv4/IPv6 FIB table for
	// (tableID, name). Refuses tableID == 0 or tableID == MainTableID().
	EnsureInstanceTable(tableID uint32, name string) error
	// DeleteInstanceTable deletes the IPv4 and IPv6 FIB tables for tableID
	// when present. Refuses tableID == 0 or tableID == MainTableID().
	DeleteInstanceTable(tableID uint32) error
	// ListInterfaceTableBindings returns the current IPv4 and IPv6 table ID
	// for every live interface (excluding local0).
	ListInterfaceTableBindings() ([]InterfaceTableBinding, error)
	// SetInterfaceTable binds both IPv4 and IPv6 for ifaceName to tableID.
	// If either AF already has addresses on VPP while changing table, it
	// temporarily removes them before sw_interface_set_table and re-adds them
	// afterward so VPP never returns VNET_API_ERROR_ADDRESS_FOUND_FOR_INTERFACE.
	SetInterfaceTable(ifaceName string, tableID uint32) error
	// TableCreatorIn wraps DeviceCreator so newly created devices join their
	// target VPP table (or mainTableID when tableOf returns 0) immediately
	// after creation, before any address is installed.
	TableCreatorIn(mainTableID uint32, tableOf func(device string) uint32) DeviceCreator
}
