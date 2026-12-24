//go:build linux

// Design: docs/architecture/static-routes.md -- main and named table writers
// Related: backend_linux.go -- buildRoute emits named-table multipath routes
// Related: locrib.go -- staticPath carries the ECMP of a Loc-RIB route to the FIB writer

package static

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/routingtable"
)

func init() {
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "static-table-ipv4", Component: pluginName, Kernel: "CONFIG_IP_MULTIPLE_TABLES",
		ConfigLeaf: "routing table with an IPv4 static route", InUse: staticTableInUse(false),
		CodeAbsent: "doctor-static-table-ipv4-unavailable", CodeUnknown: "doctor-static-table-ipv4-unknown",
	})
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "static-table-ipv6", Component: pluginName, Kernel: "CONFIG_IPV6_MULTIPLE_TABLES",
		ConfigLeaf: "routing table with an IPv6 static route", InUse: staticTableInUse(true),
		CodeAbsent: "doctor-static-table-ipv6-unavailable", CodeUnknown: "doctor-static-table-ipv6-unknown",
	})
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "static-multipath-ipv4", Component: pluginName, Kernel: "CONFIG_IP_ROUTE_MULTIPATH",
		ConfigLeaf: "an IPv4 static route with multiple next hops", InUse: staticMultipathInUse,
		CodeAbsent: "doctor-static-multipath-ipv4-unavailable", CodeUnknown: "doctor-static-multipath-ipv4-unknown",
	})
}

// Named tables go directly to the interface backend, even with a dummy
// main-table FIB. The Linux interface backend defaults to kernel.
func staticKernelBackend(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	if block := tree.GetContainer("interface"); block != nil {
		if backend, set := block.Get("backend"); set {
			return backend == dataPlaneKernel
		}
	}
	return true
}

func staticTableInUse(ipv6 bool) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		if !staticKernelBackend(tree) {
			return false
		}
		return namedStaticRouteMatches(tree, func(prefix netip.Prefix, _ *config.Tree) bool {
			return prefix.Addr().Is6() == ipv6
		})
	}
}

func namedStaticRouteMatches(tree *config.Tree, match func(netip.Prefix, *config.Tree) bool) bool {
	routing := tree.GetContainer(routingtable.ConfigRoot)
	if routing == nil {
		return false
	}
	for _, table := range routing.GetList(routingtable.TableListKey) {
		if staticRouteMatches(table.GetContainer(pluginName), match) {
			return true
		}
	}
	return false
}

func staticRouteMatches(parent *config.Tree, match func(netip.Prefix, *config.Tree) bool) bool {
	if parent == nil {
		return false
	}
	for key, route := range parent.GetList("route") {
		prefix, err := netip.ParsePrefix(key)
		if err != nil {
			// The static route verifier reports malformed prefixes.
			continue
		}
		if match(prefix, route) {
			return true
		}
	}
	return false
}

func staticMultipathInUse(tree *config.Tree) bool {
	if !staticKernelBackend(tree) {
		return false
	}
	if namedStaticRouteMatches(tree, ipv4MultipathRoute) {
		return true
	}
	// The FIB writer installs the routes of the main table and of each network
	// instance. Static selects the plane's writer implicitly unless a FIB was chosen.
	if fib := tree.GetContainer("fib"); fib != nil && len(fib.ContainerNames()) > 0 {
		if fib.GetContainer(dataPlaneKernel) == nil {
			return false
		}
	}
	if block := tree.GetContainer(pluginName); block != nil {
		if staticRouteMatches(block.GetList("table")["default"], ipv4MultipathRoute) {
			return true
		}
	}
	network := tree.GetContainer(ni.ConfigRoot)
	if network == nil {
		return false
	}
	for _, instance := range network.GetList(ni.InstanceListKey) {
		if staticRouteMatches(instance.GetContainer(pluginName), ipv4MultipathRoute) {
			return true
		}
	}
	return false
}

func ipv4MultipathRoute(prefix netip.Prefix, route *config.Tree) bool {
	if !prefix.Addr().Is4() {
		return false
	}
	next := route.GetContainer("next")
	if next == nil {
		return false
	}
	return len(next.GetList("hop"))+len(next.GetList("interface")) > 1
}
