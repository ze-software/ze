// Design: docs/architecture/forked-route-install.md -- an SRv6 route in the table of a network instance, from a plugin to the kernel
// Related: register_route_table.go -- the fixture name this file serves
// Related: route_table_plugin.go -- the plugin that writes the table on the wire
// Related: route_table_fixture.go -- the devices and the kernel reads

package fixture

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	srv6TableGateway    = "fc00:77::1"
	srv6TableSID        = "2001:db8:5::1"
	srv6TableSIDCover   = "2001:db8:5::/48"
	srv6TablePlain      = "2001:db8:77::/48"
	srv6TableMain       = "2001:db8:78::/48"
	srv6TableInstance   = "2001:db8:79::/48"
	srv6TableEncap      = " encap seg6 "
	srv6TableWarning    = "doctor-srv6-instance-route"
	srv6TableWarnings   = "show warnings | limit source fib"
	srv6TableRefused    = "refused"
	srv6TableProgrammed = "installed"
)

// srv6TableLinks holds the network of the gateway.
var srv6TableLinks = []dummyLink{{routeTableMainLink, "fc00:77::2/64"}}

// srv6TableRoute is an IPv6 route in table. An empty sid makes it a plain one.
func srv6TableRoute(prefix string, table uint32, sid string) tableRoute {
	return tableRoute{
		Protocol: namespaceBGP, AFI: 2, SAFI: 1, Prefix: prefix, TableID: table,
		NextHop: srv6TableGateway, Interface: routeTableMainLink, SRv6SID: sid,
	}
}

// srv6TableCover is the route to the SID, in the main table. The system RIB programs no
// route whose SID nothing covers there (srv6SIDResolvable, internal/component/sysrib).
// It names a device and no gateway, because the RIB holds no route to the gateway.
func srv6TableCover() tableRoute {
	return tableRoute{
		Protocol: namespaceBGP, AFI: 2, SAFI: 1, Prefix: srv6TableSIDCover,
		TableID: networkinstance.DefaultTableID, Interface: routeTableMainLink,
	}
}

// srv6TableDriver implements `le test fixture plugin/fib-srv6-instance-table
// refused|installed`: the argument is what MUST become of an SRv6 route in the table of
// a network instance on the kernel the daemon runs on.
func srv6TableDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("plugin/fib-srv6-instance-table takes what must become of the route: refused or installed")
	}
	want := args[0]
	if want != srv6TableRefused && want != srv6TableProgrammed {
		return fmt.Errorf("plugin/fib-srv6-instance-table: unknown result %q", want)
	}
	return runRouteTablePlugin(ctx, func(ctx context.Context, p routeTablePlugin) error {
		return srv6TableScenario(ctx, p, want)
	})
}

func srv6TableScenario(ctx context.Context, p routeTablePlugin, want string) error {
	cleanup, err := addDummyLinks(ctx, srv6TableLinks)
	if err != nil {
		return err
	}
	defer cleanup()

	if err := p.install(ctx, srv6TableCover()); err != nil {
		return err
	}
	if err := awaitSRv6Table(ctx, srv6TableSIDCover, networkinstance.DefaultTableID, false); err != nil {
		return err
	}

	// The controls: the table takes a plain route, and the main table an SRv6 one. So a
	// refusal after them is about neither the table alone nor the encapsulation alone.
	if err := p.install(ctx,
		srv6TableRoute(srv6TablePlain, routeTableInstance, ""),
		srv6TableRoute(srv6TableMain, networkinstance.DefaultTableID, srv6TableSID),
	); err != nil {
		return err
	}
	if err := awaitSRv6Table(ctx, srv6TablePlain, routeTableInstance, false); err != nil {
		return err
	}
	if err := awaitSRv6Table(ctx, srv6TableMain, networkinstance.DefaultTableID, true); err != nil {
		return err
	}
	if err := importSay("control: a plain route is in kernel table 1001, and an SRv6 route in table 254"); err != nil {
		return err
	}

	tested := srv6TableRoute(srv6TableInstance, routeTableInstance, srv6TableSID)
	if err := p.install(ctx, tested); err != nil {
		return err
	}
	if want == srv6TableProgrammed {
		if err := awaitSRv6Table(ctx, srv6TableInstance, routeTableInstance, true); err != nil {
			return err
		}
		return importSay("the kernel holds the SRv6 route in table 1001")
	}

	// The warning comes after the refusal, so the kernel is read once the decision fell.
	if err := awaitSRv6Warning(ctx, p, true); err != nil {
		return err
	}
	tables, err := kernelTables(ctx, srv6TableInstance)
	if err != nil {
		return err
	}
	if len(tables) != 0 {
		return fmt.Errorf("the kernel holds the refused route: %v", tables)
	}
	if err := importSay("the SRv6 route in table 1001 is reported, and in no kernel table"); err != nil {
		return err
	}
	if err := p.remove(ctx, tested); err != nil {
		return err
	}
	if err := awaitSRv6Warning(ctx, p, false); err != nil {
		return err
	}
	return importSay("the warning goes with the route")
}

// awaitSRv6Table waits until the kernel holds prefix in table alone, as one route of
// Ze, with an SRv6 encapsulation or without one.
func awaitSRv6Table(ctx context.Context, prefix string, table uint32, encapsulated bool) error {
	return awaitKernelPrefix(ctx, prefix, func(tables map[uint32][]string) error {
		return checkSRv6Table(tables, table, encapsulated)
	})
}

func checkSRv6Table(tables map[uint32][]string, table uint32, encapsulated bool) error {
	if err := checkKernelTables(tables, map[uint32]string{table: routeTableMainLink}); err != nil {
		return err
	}
	line := tables[table][0]
	if strings.Contains(line, srv6TableEncap) != encapsulated {
		return fmt.Errorf("the route of table %d is %q, want an SRv6 encapsulation: %t", table, line, encapsulated)
	}
	if encapsulated && !strings.Contains(line, " "+srv6TableSID+" ") {
		return fmt.Errorf("the route of table %d is %q, want the segment %s", table, line, srv6TableSID)
	}
	return nil
}

// awaitSRv6Warning waits until the warning on refused SRv6 routes is there, or gone.
func awaitSRv6Warning(ctx context.Context, p routeTablePlugin, present bool) error {
	var last error
	if Poll(ctx, routeTablePollAttempts, routeTablePollDelay, func() bool {
		data, err := p.command(ctx, srv6TableWarnings)
		if err != nil {
			last = err
			return false
		}
		if strings.Contains(string(data), srv6TableWarning) == present {
			return true
		}
		last = fmt.Errorf("%s answered %s", srv6TableWarnings, data)
		return false
	}) {
		return nil
	}
	return fmt.Errorf("the warning %s never became present=%t: %w", srv6TableWarning, present, last)
}
