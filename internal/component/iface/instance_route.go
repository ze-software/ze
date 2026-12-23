// Design: docs/architecture/iface/management.md -- the table a learned default route goes to
// Related: register.go -- the DHCP and router handlers that write these routes
// Related: instance_backend.go -- InstanceBackend, which writes a route in the table of an instance
// Related: running_config.go -- runningConfig, which says where an interface belongs
// Related: pppoe_instance.go -- the default route of a PPPoE session

package iface

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/ze"
)

// mainRouteTable stands for the main table, which the route methods of Backend write. It is
// the zero value, so an entry that names no table is one of the default network instance.
const mainRouteTable uint32 = 0

const (
	defaultRouteV4 = "0.0.0.0/0"
	defaultRouteV6 = "::/0"
)

// errOutsideInstance is the answer for a device that is not where the running config puts
// it. Its learned routes wait: in any table, one would send the packets of another instance.
var errOutsideInstance = errors.New("the interface is not in the network instance of its configuration")

// errRouteOfMember is the answer for a route of the main table over a device that is in a
// named network instance.
var errRouteOfMember = errors.New("the interface is in a named network instance, and the main table holds the routes of the default one")

// instanceOf answers the network instance that cfg puts the interface name in. A unit with a
// VLAN has its own name, such as uplink.100.
func (cfg *ifaceConfig) instanceOf(name string) instancePlace {
	if cfg == nil {
		return instancePlace{}
	}
	for _, instance := range cfg.Instances.Named() {
		if slices.Contains(instance.Interfaces, name) {
			return instancePlace{Instance: instance.Name, Table: instance.TableID}
		}
	}
	return instancePlace{}
}

// InDefaultInstance reports whether the running config has the interface name in the default
// network instance. The router itself lives there, so it uses no DNS server that was learned
// on another interface. Safe for concurrent use.
func InDefaultInstance(name string) bool {
	return runningConfig.Load().instanceOf(name) == instancePlace{}
}

// kernelPlaces is one reading of the devices and of the network instances they are in.
type kernelPlaces struct {
	infos   []InterfaceInfo
	devices []InstanceDevice
}

// readPlaces reads where the devices are. It answers false, and asks the kernel nothing, on
// a router that has no named network instance.
func readPlaces(b Backend) (places kernelPlaces, named bool, err error) {
	if !vrfnet.InUse() {
		return kernelPlaces{}, false, nil
	}
	kernel, holdsInstances := b.(InstanceBackend)
	if !holdsInstances {
		return kernelPlaces{}, false, nil
	}
	if places.infos, err = b.ListInterfaces(); err != nil {
		return kernelPlaces{}, false, fmt.Errorf("read the interfaces to find the network instance of one: %w", err)
	}
	if places.devices, err = kernel.ListInstanceDevices(); err != nil {
		return kernelPlaces{}, false, fmt.Errorf("read the network instances to find that of an interface: %w", err)
	}
	return places, true, nil
}

// tableOf answers the table of the instance that device is in. A VRF device that is not of
// Ze is no network instance.
func (p *kernelPlaces) tableOf(device string) uint32 {
	links := newLinkTable(p.infos)
	link, present := links.byName[device]
	if !present {
		return mainRouteTable
	}
	for i := range p.devices {
		if p.devices[i].Index == link.MasterIndex && isInstanceOfZe(&p.devices[i]) {
			return p.devices[i].Table
		}
	}
	return mainRouteTable
}

// tableNow answers the table the kernel routes the packets of device with, whatever the
// config says.
func tableNow(b Backend, device string) (uint32, error) {
	places, named, err := readPlaces(b)
	if err != nil {
		return mainRouteTable, err
	}
	// refuse-by-default: guards kernelDefaultRoutes -- a router with no named instance has the main table alone
	if !named {
		return mainRouteTable, nil
	}
	return places.tableOf(device), nil
}

// tableFor answers the table that a learned route of device belongs in. It answers
// errOutsideInstance when the kernel and the running config disagree: between two operations
// of a commit, or while a device waits for its instance.
func tableFor(b Backend, device string) (uint32, error) {
	places, named, err := readPlaces(b)
	if err != nil {
		return mainRouteTable, err
	}
	// refuse-by-default: guards settledRouter -- a router with no named instance has the main table alone
	if !named {
		return mainRouteTable, nil
	}
	wanted := mainRouteTable
	cfg := runningConfig.Load()
	members := cfg.instanceMembers(cfg.bindDevices(places.infos))
	for i := range members {
		if members[i].Device == device {
			wanted = members[i].Table
		}
	}
	if held := places.tableOf(device); held != wanted {
		return mainRouteTable, errOutsideInstance
	}
	return wanted, nil
}

// deviceRoute is one route over a kernel device.
type deviceRoute struct {
	device      string
	destination string
	gateway     string
	metric      int
	proto       rtproto.Proto
}

// add writes the route in the table of the instance that the device is in, and answers that
// table. A commit can move the device during the write, so add looks again after it and
// takes the route back when the place changed.
func (r *deviceRoute) add(b Backend) (uint32, error) {
	table, err := tableFor(b, r.device)
	if err != nil {
		return mainRouteTable, err
	}
	return table, r.addTo(b, table)
}

// addMain writes the route in the main table, and refuses a device of a named instance.
func (r *deviceRoute) addMain(b Backend) error {
	table, err := tableFor(b, r.device)
	if err != nil {
		return err
	}
	if table != mainRouteTable {
		return errRouteOfMember
	}
	return r.addTo(b, table)
}

func (r *deviceRoute) addTo(b Backend, table uint32) error {
	if err := r.write(b, table); err != nil {
		return err
	}
	after, err := tableFor(b, r.device)
	if err == nil && after == table {
		return nil
	}
	if err == nil {
		err = errOutsideInstance
	}
	return errors.Join(err, r.remove(b, table))
}

func (r *deviceRoute) write(b Backend, table uint32) error {
	if table == mainRouteTable {
		return b.AddRoute(r.device, r.destination, r.gateway, r.metric, r.proto)
	}
	kernel, holdsInstances := b.(InstanceBackend)
	if !holdsInstances {
		return errOutsideInstance
	}
	return kernel.AddRouteInTable(r.device, r.destination, r.gateway, r.metric, r.proto, table)
}

// remove removes the route from table, wherever the device is by now.
func (r *deviceRoute) remove(b Backend, table uint32) error {
	if table == mainRouteTable {
		return b.RemoveRoute(r.device, r.destination, r.gateway, r.metric, r.proto)
	}
	kernel, holdsInstances := b.(InstanceBackend)
	// refuse-by-default: guards removeRouterRoute -- the backend changed, and the new one holds no table of an instance
	if !holdsInstances {
		return nil
	}
	return kernel.RemoveRouteInTable(r.device, r.destination, r.gateway, r.metric, r.proto, table)
}

func listRoutesOf(b Backend, device, destination string, table uint32) ([]RouteInfo, error) {
	kernel, holdsInstances := b.(InstanceBackend)
	if table == mainRouteTable {
		return b.ListRoutes(device, destination)
	}
	if !holdsInstances {
		return nil, errOutsideInstance
	}
	return kernel.ListRoutesInTable(device, destination, table)
}

// deviceOf answers the active backend and the kernel device of the interface name.
func deviceOf(name string) (Backend, string, error) {
	b, err := backendOrErr()
	if err != nil {
		return nil, "", err
	}
	device, err := ResolveDevice(name)
	if err != nil {
		return nil, "", err
	}
	return b, device, nil
}

// routerRoute is the default route through the router of key.
func routerRoute(key routerKey, device string, metric int) deviceRoute {
	return deviceRoute{device: device, destination: defaultRouteV6, gateway: key.routerIP, metric: metric, proto: rtproto.Iface}
}

// addRouterRoute writes the default route through the router of key, and answers its table.
func addRouterRoute(key routerKey, metric int) (uint32, error) {
	b, device, err := deviceOf(key.ifaceName)
	if err != nil {
		return mainRouteTable, err
	}
	route := routerRoute(key, device, metric)
	return route.add(b)
}

// removeRouterRoute removes the route that entry tracks from the table it was written to. A
// route that still waits for its instance is in no table.
func removeRouterRoute(key routerKey, entry *routerEntry, metric int) {
	if entry.waits {
		return
	}
	b, device, err := deviceOf(key.ifaceName)
	if err != nil {
		return // The device is gone, and the kernel removed its routes with it.
	}
	route := routerRoute(key, device, metric)
	_ = route.remove(b, entry.table)
}

// kernelDefaultRoutes answers the IPv6 default routes over the interface name in the table
// that the kernel puts its own in, and that table.
func kernelDefaultRoutes(name string) ([]RouteInfo, uint32, error) {
	b, device, err := deviceOf(name)
	if err != nil {
		return nil, mainRouteTable, err
	}
	table, err := tableNow(b, device)
	if err != nil {
		return nil, mainRouteTable, err
	}
	routes, err := listRoutesOf(b, device, defaultRouteV6, table)
	return routes, table, err
}

// removeKernelDefaultRoute removes one route that kernelDefaultRoutes answered.
func removeKernelDefaultRoute(name string, held RouteInfo, table uint32) {
	b, device, err := deviceOf(name)
	if err != nil {
		return // The device is gone, and the kernel removed its routes with it.
	}
	route := deviceRoute{device: device, destination: defaultRouteV6, gateway: held.Gateway, metric: held.Metric, proto: rtproto.Any}
	_ = route.remove(b, table)
}

// moveRouterRoute moves the route of entry from one metric to another. After an error the
// route is at neither, and entry says so.
func moveRouterRoute(key routerKey, entry *routerEntry, from, to int) error {
	removeRouterRoute(key, entry, from)
	table, err := addRouterRoute(key, to)
	if err != nil {
		entry.metricState = routeMetricUnknown
		entry.waits = errors.Is(err, errOutsideInstance)
		return err
	}
	entry.table, entry.waits = table, false
	return nil
}

// refreshRouterRoutes brings each default route learned from a router to the table of the
// instance that its interface is in now, and to the priority the config gives. The route
// leaves its old table first. A device that joins or leaves an instance also loses its
// routes in the kernel, so a route that is not there is written again.
//
// It does nothing on a router that never had a named network instance. The caller MUST hold
// dhcpMu.
func refreshRouterRoutes(routers map[routerKey]routerEntry, priorities map[string]int, log *slog.Logger) {
	if !vrfnet.InUse() {
		return
	}
	for key, entry := range routers {
		if metric := priorities[key.ifaceName]; metric > 0 {
			routers[key] = settledRouter(key, entry, metric, log)
		}
	}
}

// settledRouter puts the route of entry where it belongs, and answers the entry after that.
func settledRouter(key routerKey, entry routerEntry, metric int, log *slog.Logger) routerEntry {
	b, device, err := deviceOf(key.ifaceName)
	if err != nil {
		return entry
	}
	table, err := tableFor(b, device)
	outside := errors.Is(err, errOutsideInstance)
	if err != nil && !outside {
		log.Debug("interface: the network instance of an IPv6 default route is not known", "iface", key.ifaceName, "err", err)
		return entry
	}
	old := effectiveMetric(entry.metric, entry.metricState)
	same := !outside && table == entry.table && metric == entry.metric
	if same && !entry.waits && entry.metricState != routeMetricUnknown && holdsRoute(b, device, defaultRouteV6, table, key.routerIP, old) {
		return entry
	}
	if !same {
		removeRouterRoute(key, &entry, old)
	}
	entry.metric = metric
	if outside {
		entry.metricState, entry.waits = routeMetricUnknown, true
		return entry
	}
	state := entry.metricState
	if state == routeMetricUnknown {
		state = routeMetricBase
	}
	written, err := addRouterRoute(key, effectiveMetric(metric, state))
	if err != nil {
		entry.metricState, entry.waits = routeMetricUnknown, errors.Is(err, errOutsideInstance)
		log.Debug("interface: IPv6 default route not written again", "iface", key.ifaceName, "router", key.routerIP, "err", err)
		return entry
	}
	entry.table, entry.metricState, entry.waits = written, state, false
	log.Info("interface: IPv6 default route written again", "iface", key.ifaceName, "router", key.routerIP,
		"metric", effectiveMetric(metric, state), "table", written)
	return entry
}

// holdsRoute reports whether the kernel holds the route. A failed read answers false: the
// caller then writes the route, which replaces an equal one.
func holdsRoute(b Backend, device, destination string, table uint32, gateway string, metrics ...int) bool {
	routes, err := listRoutesOf(b, device, destination, table)
	// refuse-by-default: guards settledRouter -- false makes the caller write the route, which replaces an equal one
	if err != nil {
		return false
	}
	return slices.ContainsFunc(routes, func(r RouteInfo) bool {
		return r.Gateway == gateway && slices.Contains(metrics, r.Metric)
	})
}

// refreshDHCPRoutes writes again a DHCP default route that the kernel dropped, for an
// interface that still holds its lease. A commit that is undone can take a device to an
// instance and back, and no DHCP client hears of it. DHCP runs in the default instance only,
// so the route is always one of the main table.
//
// It does nothing on a router that never had a named network instance. The caller MUST hold
// dhcpMu.
func refreshDHCPRoutes(active map[dhcpUnitKey]dhcpEntry, log *slog.Logger) {
	if !vrfnet.InUse() {
		return
	}
	leased := leasedAddressSet()
	for key := range active {
		entry := active[key]
		if entry.gateway == "" {
			continue
		}
		b, device, err := deviceOf(key.ifaceName)
		if err != nil {
			continue
		}
		if !holdsV4(leased[key.ifaceName]) && !holdsV4(leased[device]) {
			continue
		}
		base := entry.params.routePriority
		if holdsRoute(b, device, defaultRouteV4, mainRouteTable, entry.gateway, base, base+deprioritizedMetric) {
			continue
		}
		metric := effectiveMetric(base, entry.metricState)
		if err := AddRoute(key.ifaceName, defaultRouteV4, entry.gateway, metric, rtproto.Iface); err != nil {
			entry.metricState = routeMetricUnknown
			active[key] = entry
			log.Debug("interface: DHCP default route not written again", "iface", key.ifaceName, "gw", entry.gateway, "err", err)
			continue
		}
		log.Info("interface: DHCP default route written again", "iface", key.ifaceName, "gw", entry.gateway, "metric", metric)
	}
}

func holdsV4(addresses map[string]bool) bool {
	for address := range addresses {
		if prefix, err := netip.ParsePrefix(address); err == nil && prefix.Addr().Is4() {
			return true
		}
	}
	return false
}

// absentDevice is the index of a device that is not there. No device has it.
const absentDevice = -1

// raDevices remembers the kernel index of each device whose own default route Ze suppressed.
// A device that comes back has a new index and the settings of a new device, so the kernel
// installs its own default route on it again. NOT safe for concurrent use.
type raDevices struct{ index map[string]int }

// returned answers the suppressed interfaces whose device is another one than at the last
// call, and remembers the devices of now.
func (d *raDevices) returned(cfg *ifaceConfig, infos []InterfaceInfo, suppressed map[string]bool) []string {
	now := make(map[string]int, len(suppressed))
	var returned []string
	if len(suppressed) > 0 {
		indexOf := cfg.deviceIndexes(infos)
		for name := range suppressed {
			index := indexOf(name)
			before, seen := d.index[name]
			if seen && index != absentDevice && index != before {
				returned = append(returned, name)
			}
			now[name] = index
		}
	}
	d.index = now
	slices.Sort(returned)
	return returned
}

// remember keeps the index of the device of each name, read before Ze suppresses its route. A
// failed read counts as no device: the next resync then suppresses the route once more.
func (d *raDevices) remember(cfg *ifaceConfig, names []string) {
	var infos []InterfaceInfo
	if b := GetBackend(); b != nil {
		if listed, err := b.ListInterfaces(); err == nil {
			infos = listed
		}
	}
	if d.index == nil {
		d.index = make(map[string]int, len(names))
	}
	indexOf := cfg.deviceIndexes(infos)
	for _, name := range names {
		d.index[name] = indexOf(name)
	}
}

// deviceIndexes answers a function that gives the kernel index of the device of an interface
// name, or absentDevice.
func (cfg *ifaceConfig) deviceIndexes(infos []InterfaceInfo) func(name string) int {
	names, links := cfg.kernelNames(infos), newLinkTable(infos)
	return func(name string) int {
		if link, present := links.byName[names[name]]; present {
			return link.Index
		}
		return absentDevice
	}
}

// kernelNames answers the kernel device of each interface of cfg and of each of its VLANs. An
// interface bound to no device is not in it.
func (cfg *ifaceConfig) kernelNames(infos []InterfaceInfo) map[string]string {
	names := make(map[string]string)
	if cfg == nil {
		return names
	}
	devices, entries := cfg.bindDevices(infos), allIfaceEntries(cfg)
	for i := range entries {
		device, bound := deviceFor(devices, entries[i].Name)
		if !bound {
			continue
		}
		names[entries[i].Name] = device
		for j := range entries[i].Units {
			u := &entries[i].Units[j]
			names[unitOSName(entries[i].Name, u)] = unitOSName(device, u)
		}
	}
	return names
}

// suppressForConfig is suppressRAForConfig for a config that is applied. It remembers each
// device before the suppression, so a card that arrives before the first resync, or between
// two of them, counts as one that came back. The caller MUST hold dhcpMu.
func (d *raDevices) suppressForConfig(cfg *ifaceConfig, suppressed map[string]bool, routers map[routerKey]routerEntry, priorities map[string]int, eb ze.EventBus, log *slog.Logger) {
	var fresh []string
	if eb != nil {
		for name := range writtenRoutePriorities(cfg) {
			if !suppressed[name] {
				fresh = append(fresh, name)
			}
		}
	}
	if len(fresh) > 0 {
		d.remember(cfg, fresh)
	}
	suppressRAForConfig(cfg, suppressed, routers, priorities, eb, log)
	// An earlier suppression can have failed after a router was learned. This one removed
	// each default route of the device, that of Ze included.
	for _, name := range fresh {
		if suppressed[name] {
			settleRoutersOf(name, routers, priorities, log)
		}
	}
}

// suppressReturned takes the IPv6 default routes over from the kernel again for each
// interface whose device came back, and writes those of Ze over the new device. It also tries
// again each suppression that failed before. infos is the interface list of this second. The
// caller MUST hold dhcpMu.
func (d *raDevices) suppressReturned(infos []InterfaceInfo, suppressed map[string]bool, routers map[routerKey]routerEntry, priorities map[string]int, eb ze.EventBus, log *slog.Logger) {
	if eb == nil {
		return
	}
	cfg := runningConfig.Load()
	d.retryFailed(cfg, infos, suppressed, routers, priorities, eb, log)
	for _, name := range d.returned(cfg, infos, suppressed) {
		log.Info("interface: the device came back, so its kernel default routes are suppressed again", "iface", name)
		delete(suppressed, name)
		suppressAcceptRaDefrtr(name, suppressed, eb, log)
		// The kernel keeps its own route when the suppression failed. The next resync tries again.
		if suppressed[name] {
			settleRoutersOf(name, routers, priorities, log)
		}
	}
}

// retryFailed suppresses the kernel default routes of each interface that Ze publishes a
// priority for and could not suppress. The first failure was logged as a warning, and this
// runs each second, so another failure is only a debug line.
func (d *raDevices) retryFailed(cfg *ifaceConfig, infos []InterfaceInfo, suppressed map[string]bool, routers map[routerKey]routerEntry, priorities map[string]int, eb ze.EventBus, log *slog.Logger) {
	var failed []string
	for name := range priorities {
		if !suppressed[name] {
			failed = append(failed, name)
		}
	}
	if len(failed) == 0 {
		return
	}
	indexOf := cfg.deviceIndexes(infos)
	for _, name := range failed {
		index := indexOf(name)
		if index == absentDevice {
			continue
		}
		// refuse-by-default: guards suppressReturned -- the first failure is a warning, and one each second would hide the rest of the log
		if err := trySuppressAcceptRaDefrtr(name, suppressed, eb, log); err != nil {
			log.Debug("interface: accept_ra_defrtr is still not suppressed", "iface", name, "err", err)
			continue
		}
		if d.index == nil {
			d.index = make(map[string]int)
		}
		d.index[name] = index
		settleRoutersOf(name, routers, priorities, log)
	}
}

// settleRoutersOf puts the route of each router of the interface name where it belongs.
func settleRoutersOf(name string, routers map[routerKey]routerEntry, priorities map[string]int, log *slog.Logger) {
	metric := priorities[name]
	if metric <= 0 {
		return
	}
	for key, entry := range routers {
		if key.ifaceName == name {
			routers[key] = settledRouter(key, entry, metric, log)
		}
	}
}
