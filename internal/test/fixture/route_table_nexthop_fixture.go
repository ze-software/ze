// Design: docs/architecture/forked-route-install.md -- the table a route's next hop is looked up in, read from the kernel
// Related: route_table_fixture.go -- the devices, the kernel reader and the placement check
// Related: route_table_plugin.go -- the plugin that writes both tables on the wire
// Related: register_route_table.go -- the fixture name this file serves

package fixture

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	// nextHopCover holds routeTableOtherGateway in both tables, through a
	// different device in each.
	nextHopCover = "198.51.100.0/24"

	nextHopOwnPrefix       = "198.18.82.0/24"
	nextHopCrossedPrefix   = "198.18.83.0/24"
	nextHopRecursivePrefix = "198.18.89.0/24"
	// nextHopRecursiveGateway is inside nextHopOwnPrefix.
	nextHopRecursiveGateway = "198.18.82.1"
)

// nextHopLinks hold addresses outside nextHopCover. A connected route for the
// gateway would let the kernel accept it with no cover from Ze.
var nextHopLinks = []dummyLink{
	{routeTableMainLink, "192.0.2.254/24"},
	{routeTableOtherLink, "203.0.113.254/24"},
}

// nextHopTableDriver implements `le test fixture plugin/fib-vrf-nexthop-table
// internal|external`: the argument is the process mode the system RIB MUST run
// in.
func nextHopTableDriver(ctx context.Context, args []string) error {
	mode, err := sysRIBModeArg("plugin/fib-vrf-nexthop-table", args)
	if err != nil {
		return err
	}
	return runRouteTablePlugin(ctx, func(ctx context.Context, p routeTablePlugin) error {
		if err := requireSysRIBMode(ctx, p, mode); err != nil {
			return err
		}
		return nextHopTableScenario(ctx, p)
	})
}

// nextHopRoute is a route of table 1001 for prefix that names its gateway and
// no device, so the device it gets is the one its gateway resolved to.
func nextHopRoute(prefix, gateway string) tableRoute {
	return tableRoute{
		Protocol: namespaceBGP, AFI: 1, SAFI: 1, Prefix: prefix,
		TableID: routeTableInstance, NextHop: gateway,
	}
}

func nextHopTableScenario(ctx context.Context, p routeTablePlugin) error {
	cleanup, err := addDummyLinks(ctx, nextHopLinks)
	if err != nil {
		return err
	}
	defer cleanup()

	mainCover := routeInTable(networkinstance.DefaultTableID, "", routeTableMainLink)
	otherCover := routeInTable(routeTableInstance, "", routeTableOtherLink)
	mainCover.Prefix, otherCover.Prefix = nextHopCover, nextHopCover
	if err := p.install(ctx, mainCover, otherCover); err != nil {
		return err
	}
	if err := awaitKernelPrefix(ctx, nextHopCover, func(tables map[uint32][]string) error {
		return checkKernelTables(tables, map[uint32]string{
			networkinstance.DefaultTableID: routeTableMainLink,
			routeTableInstance:             routeTableOtherLink,
		})
	}); err != nil {
		return err
	}
	if err := importSay("control: tables 254 and 1001 cover the gateway through different devices"); err != nil {
		return err
	}

	// The same gateway in the same route table: only the table the gateway is
	// looked up in differs between these two routes, and so the device.
	if err := p.install(ctx, nextHopRoute(nextHopOwnPrefix, routeTableOtherGateway)); err != nil {
		return err
	}
	if err := awaitNextHopDevice(ctx, nextHopOwnPrefix, routeTableOtherLink); err != nil {
		return err
	}
	if err := importSay("a next hop that names no table resolves in the route's own table"); err != nil {
		return err
	}

	crossed := nextHopRoute(nextHopCrossedPrefix, routeTableOtherGateway)
	crossed.NextHopTableID = networkinstance.DefaultTableID
	if err := p.install(ctx, crossed); err != nil {
		return err
	}
	if err := awaitNextHopDevice(ctx, nextHopCrossedPrefix, routeTableMainLink); err != nil {
		return err
	}
	if err := importSay("a next hop that names table 254 resolves in the main table"); err != nil {
		return err
	}

	// Handed an unresolved gateway, the kernel looks it up in the route's own
	// table and picks the first route's device by itself. It never follows a
	// gateway through a second gateway, so this route shows Ze resolved it.
	if err := p.install(ctx, nextHopRoute(nextHopRecursivePrefix, nextHopRecursiveGateway)); err != nil {
		return err
	}
	if err := awaitNextHopDevice(ctx, nextHopRecursivePrefix, routeTableOtherLink); err != nil {
		return err
	}
	if err := importSay("a next hop covered only by a route of table 1001 resolves through it"); err != nil {
		return err
	}
	if err := requireLookupTables(ctx, p); err != nil {
		return err
	}
	return importSay("show rib nexthop lists the gateway once per table it is looked up in")
}

// requireLookupTables checks that `show rib nexthop` lists
// routeTableOtherGateway once under each table, resolved, with the one route
// that looks it up there.
func requireLookupTables(ctx context.Context, p routeTablePlugin) error {
	data, err := p.command(ctx, cmdShowRIBNHops)
	if err != nil {
		return err
	}
	type dependent struct {
		Prefix  string `json:"prefix"`
		TableID uint32 `json:"table-id"`
	}
	var answer struct {
		NextHops []struct {
			NextHop    string      `json:"next-hop"`
			TableID    uint32      `json:"table-id"`
			Resolved   bool        `json:"resolved"`
			Dependents []dependent `json:"dependents"`
		} `json:"next-hops"`
	}
	if err := decode02(data, &answer); err != nil {
		return fmt.Errorf("decode the answer of %s: %w", cmdShowRIBNHops, err)
	}
	want := map[uint32]dependent{
		networkinstance.DefaultTableID: {Prefix: nextHopCrossedPrefix, TableID: routeTableInstance},
		routeTableInstance:             {Prefix: nextHopOwnPrefix, TableID: routeTableInstance},
	}
	for _, row := range answer.NextHops {
		if row.NextHop != routeTableOtherGateway {
			continue
		}
		route, expected := want[row.TableID]
		if !expected {
			return fmt.Errorf("%s lists %s twice or in table %d: %s", cmdShowRIBNHops, row.NextHop, row.TableID, data)
		}
		if !row.Resolved {
			return fmt.Errorf("%s says %s does not resolve in table %d", cmdShowRIBNHops, row.NextHop, row.TableID)
		}
		if !slices.Equal(row.Dependents, []dependent{route}) {
			return fmt.Errorf("%s in table %d has dependents %v, want %v alone", row.NextHop, row.TableID, row.Dependents, route)
		}
		delete(want, row.TableID)
	}
	if len(want) != 0 {
		return fmt.Errorf("%s does not list %s for the routes %v: %s", cmdShowRIBNHops, routeTableOtherGateway, want, data)
	}
	return nil
}

// awaitNextHopDevice waits until the kernel holds prefix in table 1001 alone,
// as Ze's route via routeTableOtherGateway through link.
func awaitNextHopDevice(ctx context.Context, prefix, link string) error {
	const via = ipWordVia + " " + routeTableOtherGateway + " "
	return awaitKernelPrefix(ctx, prefix, func(tables map[uint32][]string) error {
		if err := checkKernelTables(tables, map[uint32]string{routeTableInstance: link}); err != nil {
			return err
		}
		if route := tables[routeTableInstance][0]; !strings.Contains(route, via) {
			return fmt.Errorf("the route of table %d is %q, want %q in it", routeTableInstance, route, via)
		}
		return nil
	})
}
