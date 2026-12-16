//go:build ze_bgp && ze_ospf && ze_isis && ze_rsvpte

// Design: docs/architecture/config/apply-ordering.md -- routing distance and apply-stage registration invariants
// Related: all.go -- links every compiled-in plugin

package all

import (
	"maps"
	"runtime"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

const (
	applyOrderPluginBGP       = "bgp"
	applyOrderPluginConnected = "connected"
	applyOrderPluginFirewall  = "firewall"
	applyOrderPluginIfaceDHCP = "iface-dhcp"
	applyOrderPluginInterface = "interface"
	applyOrderPluginISIS      = "isis"
)

// TestAllRIBDistanceProtocolsRegisterRoutingDistance verifies that every
// compiled-in routing protocol owning a leaf under rib/distance declares
// RoutingDistance in the plugin registry, that interface plugins declare
// ApplyStageInterface while firewall and routing protocols do not, and that no
// ApplyStageInterface plugin transitively depends on firewall or any routing
// protocol.
//
// VALIDATES: spec-config-apply-order-management-before-routing (C-1=(a), C-2=(a),
// Assumption A-1) -- every rib/distance leaf (except connected, with ebgp/ibgp
// mapped to bgp) maps to a registered plugin declaring RoutingDistance,
// interface and iface-dhcp declare ApplyStageInterface, firewall and routing
// protocols do not, and ApplyStageInterface plugins have no transitive
// Dependencies or OptionalDependencies path to firewall or a routing protocol.
// PREVENTS: a new routing protocol shipping with a rib/distance leaf while
// bypassing the routing-activation barrier, or an interface-stage plugin
// introducing a dependency cycle back into firewall or routing.
func TestAllRIBDistanceProtocolsRegisterRoutingDistance(t *testing.T) {
	distances, err := config.ResolveRIBDistances(map[string]any{}, nil)
	if err != nil {
		t.Fatalf("ResolveRIBDistances: %v", err)
	}
	if len(distances) == 0 {
		t.Fatal("ResolveRIBDistances returned no rib/distance leaves from linked ze-rib-conf.yang")
	}

	regs := make(map[string]*registry.Registration)
	for _, reg := range registry.All() {
		regs[reg.Name] = reg
	}

	connectedReg := regs[applyOrderPluginConnected]
	if connectedReg == nil {
		t.Fatalf("plugin %q is not registered", applyOrderPluginConnected)
	}
	if connectedReg.RoutingDistance.IsDeclared() {
		t.Errorf("plugin %q must not declare RoutingDistance (excluded per C-2=(a))", applyOrderPluginConnected)
	}

	leaves := slices.Sorted(maps.Keys(distances))
	for _, leaf := range leaves {
		if leaf == applyOrderPluginConnected {
			continue
		}
		pluginName := leaf
		if leaf == "ebgp" {
			pluginName = applyOrderPluginBGP
		}
		if leaf == "ibgp" {
			pluginName = applyOrderPluginBGP
		}

		reg := regs[pluginName]
		if reg == nil {
			t.Errorf("rib/distance leaf %q maps to plugin %q which is not registered in registry.All()", leaf, pluginName)
			continue
		}
		if !reg.RoutingDistance.IsDeclared() {
			t.Errorf("plugin %q owns rib/distance leaf %q but does not declare RoutingDistance", pluginName, leaf)
		}
		if reg.RoutingDistance.Key != "" {
			if _, ok := distances[reg.RoutingDistance.Key]; !ok {
				t.Errorf("plugin %q declares RoutingDistance.Key = %q which is not a leaf of rib/distance", pluginName, reg.RoutingDistance.Key)
			}
		}
	}

	routingProtos := make(map[string]bool)
	for _, reg := range regs {
		if !reg.RoutingDistance.IsDeclared() {
			continue
		}
		routingProtos[reg.Name] = true
		if reg.ApplyStage == registry.ApplyStageInterface {
			t.Errorf("routing protocol %q must not declare ApplyStageInterface", reg.Name)
		}
	}
	if len(routingProtos) == 0 {
		t.Fatal("no registered plugin declares RoutingDistance")
	}

	isisReg := regs[applyOrderPluginISIS]
	if isisReg == nil {
		t.Fatalf("plugin %q is not registered", applyOrderPluginISIS)
	}
	if !slices.Contains(isisReg.StartAfter, applyOrderPluginInterface) {
		t.Errorf("plugin %q StartAfter = %v, want %q included", applyOrderPluginISIS, isisReg.StartAfter, applyOrderPluginInterface)
	}

	assertInterfaceStageRegistration(t, regs, routingProtos)
}

// assertInterfaceStageRegistration verifies ApplyStageInterface membership and
// checks Assumption A-1: no ApplyStageInterface plugin has a transitive
// Dependencies or OptionalDependencies path to firewall or any routing protocol.
func assertInterfaceStageRegistration(t *testing.T, regs map[string]*registry.Registration, routingProtos map[string]bool) {
	t.Helper()

	ifaceReg := regs[applyOrderPluginInterface]
	if ifaceReg == nil {
		t.Fatalf("plugin %q is not registered", applyOrderPluginInterface)
	}
	if ifaceReg.ApplyStage != registry.ApplyStageInterface {
		t.Errorf("plugin %q ApplyStage = %q, want %q", applyOrderPluginInterface, ifaceReg.ApplyStage, registry.ApplyStageInterface)
	}

	if runtime.GOOS == "linux" {
		dhcpReg := regs[applyOrderPluginIfaceDHCP]
		if dhcpReg == nil {
			t.Fatalf("plugin %q is not registered on linux", applyOrderPluginIfaceDHCP)
		}
		if dhcpReg.ApplyStage != registry.ApplyStageInterface {
			t.Errorf("plugin %q ApplyStage = %q, want %q", applyOrderPluginIfaceDHCP, dhcpReg.ApplyStage, registry.ApplyStageInterface)
		}
	}

	fwReg := regs[applyOrderPluginFirewall]
	if fwReg == nil {
		t.Fatalf("plugin %q is not registered", applyOrderPluginFirewall)
	}
	if fwReg.ApplyStage == registry.ApplyStageInterface {
		t.Errorf("plugin %q must not declare ApplyStageInterface", applyOrderPluginFirewall)
	}

	forbidden := make(map[string]bool, len(routingProtos)+1)
	forbidden[applyOrderPluginFirewall] = true
	maps.Copy(forbidden, routingProtos)

	interfacePlugins := 0
	for _, name := range slices.Sorted(maps.Keys(regs)) {
		reg := regs[name]
		if reg.ApplyStage != registry.ApplyStageInterface {
			continue
		}
		interfacePlugins++
		if path := findDependencyPath(regs, name, forbidden); len(path) > 0 {
			t.Errorf("ApplyStageInterface plugin %q reaches forbidden target via Dependencies/OptionalDependencies: %v", name, path)
		}
	}
	if interfacePlugins == 0 {
		t.Fatal("no registered plugin declares ApplyStageInterface")
	}
}

// findDependencyPath performs a breadth-first search over Dependencies and
// OptionalDependencies starting from start, returning the first path reaching
// any name in targets, or nil if no such path exists.
func findDependencyPath(regs map[string]*registry.Registration, start string, targets map[string]bool) []string {
	type node struct {
		name string
		path []string
	}
	visited := map[string]bool{start: true}
	queue := []node{{name: start, path: []string{start}}}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		reg := regs[cur.name]
		if reg == nil {
			continue
		}

		neighbors := make([]string, 0, len(reg.Dependencies)+len(reg.OptionalDependencies))
		neighbors = append(neighbors, reg.Dependencies...)
		neighbors = append(neighbors, reg.OptionalDependencies...)

		for _, next := range neighbors {
			nextPath := append(slices.Clone(cur.path), next)
			if targets[next] {
				return nextPath
			}
			if visited[next] {
				continue
			}
			visited[next] = true
			queue = append(queue, node{name: next, path: nextPath})
		}
	}
	return nil
}
