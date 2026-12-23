// Design: docs/architecture/iface/management.md -- the device of a network instance, its members, rules and routes
// Overview: ifacenetlink.go -- package hub
// Related: instance_create_linux.go -- a new device that joins before it is up
// Related: instance_rules_linux.go -- the routing rules an instance needs
// Related: manage_linux.go -- the route methods of the main table
// Related: ../../../core/vrfnet/vrfnet.go -- what a named network instance is

//go:build linux

package ifacenetlink

import (
	"errors"
	"fmt"
	"net/netip"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// The interface component finds the capability by type assertion, which says nothing when
// a method is missing.
var _ iface.InstanceBackend = (*netlinkBackend)(nil)

// asInstanceDevice refuses a link that is no VRF device.
func asInstanceDevice(name string, link netlink.Link) (*netlink.Vrf, error) {
	if link == nil {
		return nil, fmt.Errorf("the kernel answered no device for network instance %q", name)
	}
	device, isVRF := link.(*netlink.Vrf)
	if !isVRF {
		return nil, fmt.Errorf("interface %q is of type %s, not the VRF device of a network instance", name, link.Type())
	}
	return device, nil
}

// instanceDevice reads the VRF device with this name. Its error never wraps
// iface.ErrInterfaceNotFound, which tells a caller that a member is absent.
func instanceDevice(name string) (*netlink.Vrf, error) {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return nil, fmt.Errorf("find the device of network instance %q: %w", name, err)
	}
	return asInstanceDevice(name, link)
}

// instanceTable refuses a table that is not held for network instances, so that no call
// of this capability writes in the main table or in that of another owner.
func instanceTable(table uint32) (int, error) {
	if !iprule.VRFTables.Contains(table) {
		return 0, fmt.Errorf("iface: table %d is not one of a network instance, which has %d to %d",
			table, iprule.VRFTables.First, iprule.VRFTables.Last)
	}
	return int(table), nil
}

func (b *netlinkBackend) ListInstanceDevices() ([]iface.InstanceDevice, error) {
	links, err := listLinks()
	if err != nil {
		return nil, fmt.Errorf("iface: list the devices of network instances: %w", err)
	}
	var devices []iface.InstanceDevice
	for _, link := range links {
		if device, isVRF := link.(*netlink.Vrf); isVRF {
			attrs := device.Attrs()
			devices = append(devices, iface.InstanceDevice{Name: attrs.Name, Index: attrs.Index, Alias: attrs.Alias, Table: device.Table})
		}
	}
	return devices, nil
}

func (b *netlinkBackend) CreateInstanceDevice(name string, table uint32, alias string) error {
	if !qosMapMu.TryLock() {
		return iface.ErrNativeAccessPending
	}
	defer qosMapMu.Unlock()
	if err := b.nativeVLANs.legacyAdmissionLocked(); err != nil {
		return err
	}
	if err := iface.ValidateIfaceName(name); err != nil {
		return fmt.Errorf("create the device of network instance %q: %w", name, err)
	}
	if _, err := instanceTable(table); err != nil {
		return err
	}
	if alias == "" {
		return fmt.Errorf("iface: create the device of network instance %q: no alias, so nothing would tell that Ze made it", name)
	}
	// Before the device: a reader of addresses then looks for the instance of each one.
	vrfnet.MarkInUse()
	attrs := netlink.NewLinkAttrs()
	attrs.Name = name
	device := &netlink.Vrf{LinkAttrs: attrs, Table: table}
	if err := netlink.LinkAdd(device); err != nil {
		if errors.Is(err, unix.EOPNOTSUPP) {
			return fmt.Errorf("iface: create the device of network instance %q: this kernel has no VRF driver (CONFIG_NET_VRF): %w", name, err)
		}
		return fmt.Errorf("iface: create the device of network instance %q with table %d: %w", name, table, err)
	}
	// The kernel ignores IFLA_IFALIAS in RTM_NEWLINK (Linux limitation
	// LL-RTNL-NEWLINK-NO-ALIAS, docs/architecture/linux-limitations.md).
	if err := netlink.LinkSetAlias(device, alias); err != nil {
		return fmt.Errorf("iface: mark the device of network instance %q: %w", name, b.rollbackNativeCreate(device, name, "vrf", "set alias", err))
	}
	return nil
}

func (b *netlinkBackend) MarkInstanceDevice(name, alias string) error {
	if err := iface.ValidateIfaceName(name); err != nil {
		return fmt.Errorf("mark the device of network instance %q: %w", name, err)
	}
	device, err := instanceDevice(name)
	if err != nil {
		return fmt.Errorf("iface: mark the device of network instance %q: %w", name, err)
	}
	if device.Alias == alias {
		return nil
	}
	vrfnet.MarkInUse()
	if err := netlink.LinkSetAlias(device, alias); err != nil {
		return fmt.Errorf("iface: mark the device of network instance %q: %w", name, err)
	}
	return nil
}

func (b *netlinkBackend) JoinInstance(member, instance string) error {
	if err := iface.ValidateIfaceName(member); err != nil {
		return fmt.Errorf("put %q in network instance %q: %w", member, instance, err)
	}
	if err := iface.ValidateIfaceName(instance); err != nil {
		return fmt.Errorf("put %q in network instance %q: %w", member, instance, err)
	}
	link, err := netlink.LinkByName(member)
	if err != nil {
		return fmt.Errorf("iface: put %q in network instance %q: %w", member, instance, linkLookupError(err))
	}
	device, err := instanceDevice(instance)
	if err != nil {
		return fmt.Errorf("iface: put %q in network instance %q: %w", member, instance, err)
	}
	master := link.Attrs().MasterIndex
	if master == device.Attrs().Index {
		return nil
	}
	if master != 0 {
		// The kernel would take the device from its bridge, bond or instance without a word.
		return fmt.Errorf("iface: put %q in network instance %q: the interface with index %d has it as a member already; release it there first",
			member, instance, master)
	}
	if err := netlink.LinkSetMaster(link, device); err != nil {
		return fmt.Errorf("iface: put %q in network instance %q: %w", member, instance, err)
	}
	return nil
}

func (b *netlinkBackend) LeaveInstance(member string) error {
	if err := iface.ValidateIfaceName(member); err != nil {
		return fmt.Errorf("release %q from its network instance: %w", member, err)
	}
	link, err := netlink.LinkByName(member)
	if err != nil {
		return fmt.Errorf("iface: release %q from its network instance: %w", member, linkLookupError(err))
	}
	if link.Attrs().MasterIndex == 0 {
		return nil
	}
	master, err := netlink.LinkByIndex(link.Attrs().MasterIndex)
	if err != nil {
		return fmt.Errorf("iface: release %q from its network instance: read its master: %w", member, err)
	}
	if _, isVRF := master.(*netlink.Vrf); isVRF {
		if err := netlink.LinkSetNoMaster(link); err != nil {
			return fmt.Errorf("iface: release %q from network instance %q: %w", member, master.Attrs().Name, err)
		}
	}
	return nil
}

// unreachableDefault is the route that ends each lookup in table which finds no other.
func unreachableDefault(table uint32, v6 bool) (iprule.Route, error) {
	if _, err := instanceTable(table); err != nil {
		return iprule.Route{}, err
	}
	address := netip.IPv4Unspecified()
	if v6 {
		address = netip.IPv6Unspecified()
	}
	return iprule.Route{
		Table:       table,
		Dst:         netip.PrefixFrom(address, 0),
		Unreachable: true,
		Protocol:    rtproto.Iface,
		Metric:      iprule.UnreachableDefaultMetric,
	}, nil
}

func (b *netlinkBackend) ReplaceUnreachableDefault(table uint32, v6 bool) error {
	route, err := unreachableDefault(table, v6)
	if err != nil {
		return err
	}
	if err := route.Replace(); err != nil {
		return fmt.Errorf("write the unreachable default route: %w", err)
	}
	return nil
}

func (b *netlinkBackend) DeleteUnreachableDefault(table uint32, v6 bool) error {
	route, err := unreachableDefault(table, v6)
	if err != nil {
		return err
	}
	if err := route.Delete(); err != nil {
		return fmt.Errorf("delete the unreachable default route: %w", err)
	}
	return nil
}

// HasUnreachableDefault does not compare the protocol: ReplaceUnreachableDefault would
// overwrite the route of another program, and the delete that undoes it would take it away.
func (b *netlinkBackend) HasUnreachableDefault(table uint32, v6 bool) (bool, error) {
	id, err := instanceTable(table)
	if err != nil {
		return false, err
	}
	filter := &netlink.Route{Table: id, Type: unix.RTN_UNREACHABLE}
	routes, err := nldump.Complete(func() ([]netlink.Route, error) {
		return netlink.RouteListFiltered(ruleFamily(v6), filter, netlink.RT_FILTER_TABLE|netlink.RT_FILTER_TYPE)
	})
	if err != nil {
		return false, fmt.Errorf("iface: look for the unreachable default route of table %d: %w", table, err)
	}
	for i := range routes {
		if isUnreachableDefault(&routes[i]) {
			return true, nil
		}
	}
	// A kernel without the family answers the dump of its routes with none, and only the
	// one of its rules with an error.
	if _, err := listRules(v6); err != nil {
		return false, err
	}
	return false, nil
}

// isUnreachableDefault expects a route of type unreachable.
func isUnreachableDefault(route *netlink.Route) bool {
	if uint32(route.Priority) != iprule.UnreachableDefaultMetric { //nolint:gosec // decoded from the 32-bit metric of the kernel
		return false
	}
	if route.Dst == nil {
		return true
	}
	ones, _ := route.Dst.Mask.Size()
	return ones == 0
}

func (b *netlinkBackend) AddRouteInTable(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto, table uint32) error {
	id, err := instanceTable(table)
	if err != nil {
		return err
	}
	if err := b.addRoute(ifaceName, destCIDR, gateway, metric, proto, id); err != nil {
		return fmt.Errorf("table %d: %w", table, err)
	}
	return nil
}

func (b *netlinkBackend) RemoveRouteInTable(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto, table uint32) error {
	id, err := instanceTable(table)
	if err != nil {
		return err
	}
	if err := b.removeRoute(ifaceName, destCIDR, gateway, metric, proto, id); err != nil {
		return fmt.Errorf("table %d: %w", table, err)
	}
	return nil
}

func (b *netlinkBackend) ListRoutesInTable(ifaceName, destCIDR string, table uint32) ([]iface.RouteInfo, error) {
	id, err := instanceTable(table)
	if err != nil {
		return nil, err
	}
	routes, err := b.listRoutes(ifaceName, destCIDR, id)
	if err != nil {
		return nil, fmt.Errorf("table %d: %w", table, err)
	}
	return routes, nil
}
