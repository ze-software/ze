// Design: docs/architecture/iface/management.md -- When a router is lost
// Related: router_lifetime.go -- RouterBackend, which routerKernel is

package iface

import (
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/rtproto"
)

// routerKernel is a tableKernel that learns default routers from advertisements, and that says
// how long each lives.
type routerKernel struct {
	*tableKernel
	learnedRoutes map[uint32][]DefaultRoute
	// readErr fails each reading. onRead runs before each one, with its number from 1.
	readErr error
	onRead  func(n int)
	reads   int
	writes  int
}

func newRouterKernel(t *testing.T, links ...fakeIface) *routerKernel {
	t.Helper()
	k := &routerKernel{tableKernel: newTableKernel(t, links...), learnedRoutes: map[uint32][]DefaultRoute{}}
	installBackend(t, k)
	return k
}

// advertise has the kernel learn router, or refresh the lifetime of its route.
func (k *routerKernel) advertise(table uint32, router string, metric uint32, left time.Duration) {
	k.forget(table, router)
	k.learnedRoutes[table] = append(k.learnedRoutes[table], DefaultRoute{Gateway: router, Metric: metric, Proto: rtproto.RA, Left: left})
}

// forget deletes the route of the kernel through router.
func (k *routerKernel) forget(table uint32, router string) {
	k.learnedRoutes[table] = slices.DeleteFunc(k.learnedRoutes[table], func(r DefaultRoute) bool { return r.Gateway == router })
}

// bounce drops every route, as the kernel does when the link is set down.
func (k *routerKernel) bounce() {
	clear(k.routes)
	clear(k.learnedRoutes)
}

func (k *routerKernel) ListDefaultRoutes(_ string, table uint32) ([]DefaultRoute, error) {
	k.reads++
	if k.onRead != nil {
		k.onRead(k.reads)
	}
	if k.readErr != nil {
		return nil, k.readErr
	}
	held := slices.Clone(k.learnedRoutes[table])
	for _, r := range k.routes[table] {
		if r.destCIDR == defaultRouteV6 {
			held = append(held, DefaultRoute{Gateway: r.gateway, Metric: uint32(r.metric), Proto: r.proto}) //nolint:gosec // a metric of a test
		}
	}
	return held, nil
}

func (k *routerKernel) AddRoute(device, destination, gateway string, metric int, proto rtproto.Proto) error {
	return k.AddRouteInTable(device, destination, gateway, metric, proto, mainRouteTable)
}

// AddRouteInTable replaces a route of the same destination and metric, as the kernel does.
func (k *routerKernel) AddRouteInTable(device, destination, gateway string, metric int, proto rtproto.Proto, table uint32) error {
	k.writes++
	if k.addRouteErr != nil {
		return k.addRouteErr
	}
	k.routes[table] = slices.DeleteFunc(k.routes[table], func(r routeCall) bool {
		return r.destCIDR == destination && r.metric == metric
	})
	return k.tableKernel.AddRouteInTable(device, destination, gateway, metric, proto, table)
}

func (k *routerKernel) RemoveRoute(device, destination, gateway string, metric int, proto rtproto.Proto) error {
	return k.RemoveRouteInTable(device, destination, gateway, metric, proto, mainRouteTable)
}

func (k *routerKernel) RemoveRouteInTable(device, destination, gateway string, metric int, proto rtproto.Proto, table uint32) error {
	if proto == rtproto.RA || proto == rtproto.Any {
		k.learnedRoutes[table] = slices.DeleteFunc(k.learnedRoutes[table], func(r DefaultRoute) bool {
			return r.Gateway == gateway && int(r.Metric) == metric
		})
	}
	return k.tableKernel.RemoveRouteInTable(device, destination, gateway, metric, proto, table)
}

func (k *routerKernel) ListRoutes(device, destination string) ([]RouteInfo, error) {
	return k.ListRoutesInTable(device, destination, mainRouteTable)
}

func (k *routerKernel) ListRoutesInTable(device, destination string, table uint32) ([]RouteInfo, error) {
	held, err := k.tableKernel.ListRoutesInTable(device, destination, table)
	if destination != defaultRouteV6 {
		return held, err
	}
	for _, r := range k.learnedRoutes[table] {
		held = append(held, RouteInfo{Destination: destination, Gateway: r.Gateway, Metric: int(r.Metric)})
	}
	return held, err
}
