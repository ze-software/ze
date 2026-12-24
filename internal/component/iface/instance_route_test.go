// Design: docs/architecture/iface/management.md -- the table a learned default route goes to
// Related: instance_place_test.go -- instanceKernel, the kernel with VRF devices

package iface

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

const (
	learnedRouter   = "fe80::1"
	learnedPriority = 100
	redTable        = 1001
	blueTable       = 1002
)

// tableKernel is an instanceKernel that holds routes, one list for each table.
type tableKernel struct {
	*instanceKernel
	routes map[uint32][]routeCall
	// afterAdd runs once, after the next route is written.
	afterAdd func()
}

// newTableKernel makes a kernel with the instances red and blue, and makes it the active
// backend.
func newTableKernel(t *testing.T, links ...fakeIface) *tableKernel {
	t.Helper()
	vrfnet.MarkInUse()
	k := &tableKernel{instanceKernel: newInstanceKernel(t, links...), routes: map[uint32][]routeCall{}}
	k.addVRF("red", redTable, instanceAlias, LinkStateUp)
	k.addVRF("blue", blueTable, instanceAlias, LinkStateUp)
	installBackend(t, k)
	return k
}

// join puts dum0 in instance.
func (k *tableKernel) join(instance string) {
	k.setMaster("dum0", k.ifaces[instance].index)
}

func (k *tableKernel) AddRoute(device, destination, gateway string, metric int, proto rtproto.Proto) error {
	return k.AddRouteInTable(device, destination, gateway, metric, proto, mainRouteTable)
}

func (k *tableKernel) RemoveRoute(device, destination, gateway string, metric int, proto rtproto.Proto) error {
	return k.RemoveRouteInTable(device, destination, gateway, metric, proto, mainRouteTable)
}

func (k *tableKernel) ListRoutes(device, destination string) ([]RouteInfo, error) {
	return k.ListRoutesInTable(device, destination, mainRouteTable)
}

func (k *tableKernel) AddRouteInTable(device, destination, gateway string, metric int, proto rtproto.Proto, table uint32) error {
	k.routes[table] = append(k.routes[table], routeCall{device, destination, gateway, metric, proto})
	if after := k.afterAdd; after != nil {
		k.afterAdd = nil
		after()
	}
	return nil
}

func (k *tableKernel) RemoveRouteInTable(device, destination, gateway string, metric int, proto rtproto.Proto, table uint32) error {
	k.routes[table] = slices.DeleteFunc(k.routes[table], func(r routeCall) bool {
		if proto != rtproto.Any && proto != r.proto {
			return false
		}
		return r.ifaceName == device && r.destCIDR == destination && r.gateway == gateway && r.metric == metric
	})
	return nil
}

func (k *tableKernel) ListRoutesInTable(device, destination string, table uint32) ([]RouteInfo, error) {
	var held []RouteInfo
	for _, r := range k.routes[table] {
		if r.ifaceName == device && r.destCIDR == destination {
			held = append(held, RouteInfo{Destination: r.destCIDR, Gateway: r.gateway, Metric: r.metric})
		}
	}
	return held, nil
}

// wantRoutes checks that table holds these routes, and that no other table holds any.
func (k *tableKernel) wantRoutes(when string, table uint32, want ...routeCall) {
	k.t.Helper()
	for held, routes := range k.routes {
		if held != table && len(routes) > 0 {
			k.t.Fatalf("%s: table %d holds %+v, want none", when, held, routes)
		}
	}
	if got := k.routes[table]; !slices.Equal(got, want) {
		k.t.Fatalf("%s: table %d holds %+v, want %+v", when, table, got, want)
	}
}

func useRunningConfig(t *testing.T, cfg *ifaceConfig) {
	t.Helper()
	before := runningConfig.Load()
	runningConfig.Store(cfg)
	t.Cleanup(func() { runningConfig.Store(before) })
}

func discardLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func routerEvent(t *testing.T, name string) string {
	t.Helper()
	data, err := json.Marshal(RouterEventPayload{Name: name, RouterIP: learnedRouter})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func learnedRoute(device string, metric int) routeCall {
	return routeCall{device, defaultRouteV6, learnedRouter, metric, rtproto.Iface}
}

// TestLearnedRouteTakesUnitTable follows the default route of a router on a member through
// each event that writes or removes it.
//
// VALIDATES: spec-vrf-3 AC-18 -- a route learned from a router advertisement goes to the
// table of the instance, and is removed from there.
// PREVENTS: the default route of a customer uplink in the main table.
// MUTATION: write mainRouteTable instead of table in deviceRoute.add, or remove entry.table
// from removeRouterRoute, and it is red.
func TestLearnedRouteTakesUnitTable(t *testing.T) {
	k := newTableKernel(t, instanceLinks()...)
	k.join("red")
	useRunningConfig(t, instancesConfig(t, instance("red", redTable, "dum0")))
	routers, log := map[routerKey]routerEntry{}, discardLog()

	handleRouterDiscovered(routerEvent(t, "dum0"), routers, map[string]int{"dum0": learnedPriority}, log)
	k.wantRoutes("router found", redTable, learnedRoute("dum0", learnedPriority))
	handleLinkDownIPv6("dum0", routers, log)
	k.wantRoutes("link down", redTable, learnedRoute("dum0", learnedPriority+deprioritizedMetric))
	handleLinkUpIPv6("dum0", routers, log)
	k.wantRoutes("link up", redTable, learnedRoute("dum0", learnedPriority))
	handleRouterLost(routerEvent(t, "dum0"), routers, log)
	k.wantRoutes("router lost", redTable)
}

// TestStaleKernelRouteCleanedInInstance gives a member the default route that the kernel
// installed itself.
//
// VALIDATES: spec-vrf-3 AC-18, the takeover of the IPv6 default routes of a member.
// PREVENTS: the route of the kernel beside that of Ze in the table of the instance.
// MUTATION: answer mainRouteTable from tableNow, and it is red.
func TestStaleKernelRouteCleanedInInstance(t *testing.T) {
	k := newTableKernel(t, instanceLinks()...)
	k.join("red")
	k.routes[redTable] = []routeCall{{"dum0", defaultRouteV6, learnedRouter, 1024, protocolKernel}}
	demoteKernelDefault("dum0", map[string]bool{}, &testEventBus{}, discardLog())
	k.wantRoutes("suppressed", redTable)
}

// TestLearnedRouteFollowsMovedMember moves a member to another instance.
//
// VALIDATES: spec-vrf-3 AC-11 -- after a move the learned route is in the new table, and
// not in the old one.
// PREVENTS: a route that stays in the table the interface left.
// MUTATION: remove the removeRouterRoute call of settleRouter, or the addRouterRoute one,
// and it is red.
func TestLearnedRouteFollowsMovedMember(t *testing.T) {
	k := newTableKernel(t, instanceLinks()...)
	k.join("red")
	useRunningConfig(t, instancesConfig(t, instance("red", redTable, "dum0"), instance("blue", blueTable)))
	routers, priorities, log := map[routerKey]routerEntry{}, map[string]int{"dum0": learnedPriority}, discardLog()
	handleRouterDiscovered(routerEvent(t, "dum0"), routers, priorities, log)

	k.join("blue")
	runningConfig.Store(instancesConfig(t, instance("red", redTable), instance("blue", blueTable, "dum0")))
	refreshRouterRoutes(routers, priorities, log)
	k.wantRoutes("moved to blue", blueTable, learnedRoute("dum0", learnedPriority))

	k.setMaster("dum0", 0)
	runningConfig.Store(instancesConfig(t, instance("red", redTable), instance("blue", blueTable)))
	refreshRouterRoutes(routers, priorities, log)
	k.wantRoutes("moved to the default instance", mainRouteTable, learnedRoute("dum0", learnedPriority))
}

// TestLearnedRouteWaitsForInstance learns a router on an interface that is not in its
// instance yet, and then on one that leaves it while the route is written.
//
// VALIDATES: spec-vrf-3 AC-8 -- nothing is written for a member outside its instance.
// PREVENTS: the route of a customer uplink in the main table until the device joins.
// MUTATION: remove the errOutsideInstance answer of tableFor (first part) or the second
// tableFor call of addTo (second part), and it is red.
func TestLearnedRouteWaitsForInstance(t *testing.T) {
	k := newTableKernel(t, instanceLinks()...)
	useRunningConfig(t, instancesConfig(t, instance("red", redTable, "dum0")))
	routers, priorities, log := map[routerKey]routerEntry{}, map[string]int{"dum0": learnedPriority}, discardLog()

	handleRouterDiscovered(routerEvent(t, "dum0"), routers, priorities, log)
	k.wantRoutes("outside the instance", redTable)
	k.join("red")
	refreshRouterRoutes(routers, priorities, log)
	k.wantRoutes("after the join", redTable, learnedRoute("dum0", learnedPriority))

	clear(routers)
	clear(k.routes)
	k.afterAdd = func() { k.setMaster("dum0", 0) }
	handleRouterDiscovered(routerEvent(t, "dum0"), routers, priorities, log)
	k.wantRoutes("left during the write", redTable)
}

// TestDHCPRouteRefusedInInstance asks for the DHCP route of a device that is in an instance,
// which a commit can cause before the client stops.
//
// VALIDATES: spec-vrf-3 AC-17 and AC-18 -- the route of a DHCP lease is one of the main
// table, and never leads over a member.
// PREVENTS: a main default route over the uplink of an instance.
// MUTATION: remove the errRouteOfMember guard of addMain, and it is red.
func TestDHCPRouteRefusedInInstance(t *testing.T) {
	k := newTableKernel(t, instanceLinks()...)
	k.join("red")
	useRunningConfig(t, instancesConfig(t, instance("red", redTable, "dum0")))
	err := AddRoute("dum0", defaultRouteV4, "192.0.2.1", learnedPriority, rtproto.Iface)
	if !errors.Is(err, errRouteOfMember) {
		t.Fatalf("AddRoute over a member answers %v, want %v", err, errRouteOfMember)
	}
	k.wantRoutes("refused", mainRouteTable)
}

// TestDHCPRouteWrittenAgain drops the route of a lease, as the kernel does when an undone
// commit takes the device to an instance and back.
//
// VALIDATES: spec-vrf-3 AC-8 -- a reload that is undone leaves the default instance as it was.
// PREVENTS: a router with a lease and no default route until the next renewal.
// MUTATION: remove the AddRoute call of settleDHCPRoute, and it is red.
func TestDHCPRouteWrittenAgain(t *testing.T) {
	k := newTableKernel(t, instanceLinks()...)
	useRunningConfig(t, instancesConfig(t, instance("red", redTable)))
	const owner = "instance-route-test"
	if err := RegisterLeasedAddresses("dum0", owner, []string{"192.0.2.2/24"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { UnregisterLeasedAddresses(owner) })
	active := map[dhcpUnitKey]dhcpEntry{{ifaceName: "dum0", unit: "0"}: {
		params: dhcpParams{v4: true, routePriority: learnedPriority}, gateway: "192.0.2.1", metricState: routeMetricBase,
	}}
	want := routeCall{"dum0", defaultRouteV4, "192.0.2.1", learnedPriority, rtproto.Iface}
	refreshDHCPRoutes(active, discardLog())
	k.wantRoutes("written again", mainRouteTable, want)
	refreshDHCPRoutes(active, discardLog())
	k.wantRoutes("still there", mainRouteTable, want)
}

// sysctlsPerCard counts the settings of one takeover (tryDemoteKernelDefault).
const sysctlsPerCard = 2

// TestReturnedCardSuppressedAgain replaces a card by one with the same name, on which the
// kernel installs its own default route.
//
// VALIDATES: spec-vrf-3 step 5 -- demoteKernelDefault returned early for a card that
// came back.
// PREVENTS: the default route of the kernel beside that of Ze.
// MUTATION: remove the delete of suppressReturned, and it is red.
func TestReturnedCardSuppressedAgain(t *testing.T) {
	k := newTableKernel(t, instanceLinks()...)
	useRunningConfig(t, instancesConfig(t))
	bus, log := &testEventBus{}, discardLog()
	suppressed, priorities := map[string]bool{}, map[string]int{"dum0": learnedPriority}
	routers := map[routerKey]routerEntry{}
	var seen raDevices
	resync := func() {
		t.Helper()
		infos, err := k.ListInterfaces()
		if err != nil {
			t.Fatal(err)
		}
		seen.suppressReturned(infos, suppressed, routers, priorities, bus, log)
	}
	demoteKernelDefault("dum0", suppressed, bus, log)
	handleRouterDiscovered(routerEvent(t, "dum0"), routers, priorities, log)
	resync()
	if len(bus.emissions) != sysctlsPerCard {
		t.Fatalf("%d sysctl writes for a card that stayed, want %d", len(bus.emissions), sysctlsPerCard)
	}

	card := k.ifaces["dum0"]
	card.index = 40
	k.ifaces["dum0"] = card
	k.routes[mainRouteTable] = []routeCall{{"dum0", defaultRouteV6, learnedRouter, 1024, protocolKernel}}
	resync()
	if len(bus.emissions) != 2*sysctlsPerCard {
		t.Fatalf("%d sysctl writes after the card came back, want %d", len(bus.emissions), 2*sysctlsPerCard)
	}
	k.wantRoutes("card came back", mainRouteTable, learnedRoute("dum0", learnedPriority))
}

// refusingBus refuses its first events, as the bus does while nothing takes a sysctl.
type refusingBus struct {
	testEventBus
	refuse int
}

func (b *refusingBus) Emit(namespace, event string, payload any) (int, error) {
	if b.refuse > 0 {
		b.refuse--
		return 0, errInstanceWrite
	}
	return b.testEventBus.Emit(namespace, event, payload)
}

// TestFailedSuppressionTriedAgain replaces a card while the sysctl event is refused twice.
//
// VALIDATES: spec-vrf-3 step 5 -- a failed suppression of a returned card is tried again on
// each resync, and only its first failure is a warning.
// PREVENTS: the kernel route beside that of Ze until the next commit, and a warning each second.
// MUTATION: remove the call of retryFailed from suppressReturned, and it is red. Call
// demoteKernelDefault in retryFailed, and the count of warnings is red.
func TestFailedSuppressionTriedAgain(t *testing.T) {
	k := newTableKernel(t, instanceLinks()...)
	useRunningConfig(t, instancesConfig(t))
	var text strings.Builder
	bus, log := &refusingBus{}, slog.New(slog.NewTextHandler(&text, nil))
	suppressed, priorities := map[string]bool{}, map[string]int{"dum0": learnedPriority}
	routers := map[routerKey]routerEntry{}
	var seen raDevices
	resync := func() {
		t.Helper()
		infos, err := k.ListInterfaces()
		if err != nil {
			t.Fatal(err)
		}
		seen.suppressReturned(infos, suppressed, routers, priorities, bus, log)
	}
	demoteKernelDefault("dum0", suppressed, bus, log)
	handleRouterDiscovered(routerEvent(t, "dum0"), routers, priorities, log)
	resync()

	card := k.ifaces["dum0"]
	card.index = 40
	k.ifaces["dum0"] = card
	kernelRoute := routeCall{"dum0", defaultRouteV6, learnedRouter, 1024, protocolKernel}
	k.routes[mainRouteTable] = []routeCall{kernelRoute}
	bus.refuse = 2
	resync()
	resync()
	k.wantRoutes("refused twice", mainRouteTable, kernelRoute)
	resync()
	k.wantRoutes("taken", mainRouteTable, learnedRoute("dum0", learnedPriority))
	resync()
	if len(bus.emissions) != 2*sysctlsPerCard {
		t.Fatalf("%d sysctl writes, want %d for each card", len(bus.emissions), sysctlsPerCard)
	}
	if warnings := strings.Count(text.String(), "level=WARN"); warnings != 1 {
		t.Fatalf("%d warnings, want 1:\n%s", warnings, text.String())
	}
}

// TestCommitSuppressesAfterFailure learns a router while the suppression of the first commit
// is refused, and commits again.
//
// VALIDATES: spec-vrf-3 step 5 -- a suppression removes each default route of the device, so
// a commit that suppresses late writes that of Ze again.
// PREVENTS: an uplink with no IPv6 default route until the next router advertisement.
// MUTATION: remove the loop over fresh in suppressForConfig, and it is red when it runs
// alone. After a test that marked an instance in use, refreshRouterRoutes writes the route too.
func TestCommitSuppressesAfterFailure(t *testing.T) {
	k := &tableKernel{instanceKernel: newInstanceKernel(t, instanceLinks()...), routes: map[uint32][]routeCall{}}
	installBackend(t, k)
	cfg := mustParseIfaceJSON(t, `{"interface":{"dummy":{"dum0":{"unit":{"0":{"route-priority":"100","ipv6":{"accept-ra":"2"}}}}}}}`)
	useRunningConfig(t, cfg)
	bus, log := &refusingBus{refuse: 1}, discardLog()
	suppressed, priorities := map[string]bool{}, map[string]int{}
	routers := map[routerKey]routerEntry{}
	var seen raDevices

	seen.suppressForConfig(cfg, suppressed, routers, priorities, bus, log)
	kernelRoute := routeCall{"dum0", defaultRouteV6, learnedRouter, 1024, protocolKernel}
	k.routes[mainRouteTable] = []routeCall{kernelRoute}
	handleRouterDiscovered(routerEvent(t, "dum0"), routers, priorities, log)
	k.wantRoutes("refused", mainRouteTable, kernelRoute, learnedRoute("dum0", learnedPriority))

	seen.suppressForConfig(cfg, suppressed, routers, priorities, bus, log)
	k.wantRoutes("committed again", mainRouteTable, learnedRoute("dum0", learnedPriority))
}

// TestLearnedRouteWithoutInstance runs the router and DHCP handlers on a backend that fails
// when it is asked for the interface list.
//
// VALIDATES: spec-vrf-3 step 5 -- with no named instance, the calls are those of before.
// PREVENTS: a list of the interfaces, or another route call, on a router with no instance.
// MUTATION: remove the InstanceBackend guard of readPlaces, and it does not compile; read
// the list before that guard, and it is red.
func TestLearnedRouteWithoutInstance(t *testing.T) {
	b := setupFakeBackendForTest(t)
	b.ifaces["eth0"] = fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp}
	b.listErr = errInstanceWrite
	routers, log := map[routerKey]routerEntry{}, discardLog()

	handleRouterDiscovered(routerEvent(t, "eth0"), routers, map[string]int{"eth0": learnedPriority}, log)
	handleLinkDownIPv6("eth0", routers, log)
	handleRouterLost(routerEvent(t, "eth0"), routers, log)
	lease := routeCall{"eth0", defaultRouteV4, "192.0.2.1", learnedPriority, rtproto.Iface}
	if err := AddRoute("eth0", defaultRouteV4, "192.0.2.1", learnedPriority, rtproto.Iface); err != nil {
		t.Fatal(err)
	}
	base, down := learnedRoute("eth0", learnedPriority), learnedRoute("eth0", learnedPriority+deprioritizedMetric)
	if want := []routeCall{base, down, lease}; !slices.Equal(b.routeAdds, want) {
		t.Fatalf("routes added %+v, want %+v", b.routeAdds, want)
	}
	if want := []routeCall{base, down}; !slices.Equal(b.routeRemoves, want) {
		t.Fatalf("routes removed %+v, want %+v", b.routeRemoves, want)
	}
}
