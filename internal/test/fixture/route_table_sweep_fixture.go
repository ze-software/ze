// Design: docs/architecture/fib/README.md -- the startup sweep of routes a killed daemon left, per table
// Related: route_table_fixture.go -- the devices, the prefix and the kernel reader
// Related: route_table_plugin.go -- the plugin both daemons of the test run
// Related: register_route_table.go -- the fixture names this file serves

package fixture

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	// The foreign route: the swept prefix in the swept table, with a protocol
	// number that is not Ze's.
	sweepForeignProto  = "42"
	sweepForeignMetric = "4242"

	// sweepPollAttempts of routeTablePollDelay outlast the sweep-delay the test
	// configures, 20 s, by 40 s.
	sweepPollAttempts = 240

	cmdShowFIBKernel = "show fib kernel"
)

// sweepBothTables is what the first daemon leaves, and sweepMainTable what the
// second one keeps: the device of Ze's route in each table.
var (
	sweepBothTables = map[uint32]string{
		networkinstance.DefaultTableID: routeTableMainLink,
		routeTableInstance:             routeTableOtherLink,
	}
	sweepMainTable = map[uint32]string{networkinstance.DefaultTableID: routeTableMainLink}
)

// sweepSetupDriver implements `le test fixture plugin/fib-vrf-table-sweep-setup`:
// it creates the devices, which outlive the first daemon, and the foreign route.
// sweepScenario removes them.
func sweepSetupDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/fib-vrf-table-sweep-setup takes no arguments")
	}
	cleanup, err := routeTableLinks(ctx)
	if err != nil {
		return err
	}
	if _, _, err := runCommand08(ctx, true, "ip", ipObjectRoute, argAdd, routeTablePrefix,
		ipWordVia, routeTableOtherGateway, ipWordDev, routeTableOtherLink, ipKeywordTable, tableWord(routeTableInstance),
		ipWordProto, sweepForeignProto, ipWordMetric, sweepForeignMetric); err != nil {
		cleanup()
		return err
	}
	return nil
}

// sweepLeftoverDriver implements `le test fixture
// plugin/fib-vrf-table-sweep-leftover`: with no daemon running, the kernel still
// holds what the killed one installed.
func sweepLeftoverDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/fib-vrf-table-sweep-leftover takes no arguments")
	}
	if err := requireSweepKernel(ctx, sweepBothTables); err != nil {
		return err
	}
	return importSay("the killed daemon left its routes in tables 254 and 1001")
}

// sweepSeedDriver implements `le test fixture plugin/fib-vrf-table-sweep-seed`,
// the plugin of the first daemon. It holds its routes until that daemon is
// killed, and asks the daemon to stop only when it cannot install them.
func sweepSeedDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/fib-vrf-table-sweep-seed takes no arguments")
	}
	return runRouteTablePlugin(ctx, func(ctx context.Context, p routeTablePlugin) error {
		if err := p.install(ctx,
			routeInTable(networkinstance.DefaultTableID, routeTableMainGateway, routeTableMainLink),
			routeInTable(routeTableInstance, routeTableOtherGateway, routeTableOtherLink)); err != nil {
			return err
		}
		if err := awaitSweepKernel(ctx, routeTablePollAttempts, sweepBothTables); err != nil {
			return err
		}
		if err := importSay("the first daemon put the prefix in tables 254 and 1001"); err != nil {
			return err
		}
		select {
		case <-p.mux.Done():
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
}

// sweepDriver implements `le test fixture plugin/fib-vrf-table-sweep`, the
// plugin of the second daemon.
func sweepDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/fib-vrf-table-sweep takes no arguments")
	}
	return runRouteTablePlugin(ctx, sweepScenario)
}

func sweepScenario(ctx context.Context, p routeTablePlugin) error {
	defer removeDummyLinks(routeTableGatewayLinks)
	if err := p.install(ctx, routeInTable(networkinstance.DefaultTableID, routeTableMainGateway, routeTableMainLink)); err != nil {
		return err
	}
	// The kernel already holds the main route, so only fib-kernel's own list
	// tells that this daemon took it over.
	var last error
	if !Poll(ctx, routeTablePollAttempts, routeTablePollDelay, func() bool {
		last = requireOnlyMainInstalled(ctx, p)
		return last == nil
	}) {
		return fmt.Errorf("fib-kernel never took over the main-table route: %w", last)
	}
	// Without this the test could pass on a table 1001 route that was gone
	// before the sweep ran.
	if err := requireSweepKernel(ctx, sweepBothTables); err != nil {
		return fmt.Errorf("the table 1001 route must still be there before the sweep: %w", err)
	}
	if err := importSay("the main route is announced again and the table 1001 route is still there"); err != nil {
		return err
	}

	if err := awaitSweepKernel(ctx, sweepPollAttempts, sweepMainTable); err != nil {
		return err
	}
	// The sweep holds fib-kernel's lock to its end (sweepInstance) and this
	// command takes that lock (showInstalled), so once it answers no delete of
	// the sweep is left to come.
	if err := requireOnlyMainInstalled(ctx, p); err != nil {
		return err
	}
	if err := requireSweepKernel(ctx, sweepMainTable); err != nil {
		return fmt.Errorf("after the sweep ended: %w", err)
	}
	if err := requireOneOrphan(ctx, p); err != nil {
		return err
	}
	return importSay("the sweep removed the table 1001 route alone, and kept the main and the foreign routes")
}

// requireSweepKernel checks the kernel once: Ze's routes for the prefix are
// those want names, and the foreign route is in table 1001 alone.
func requireSweepKernel(ctx context.Context, want map[uint32]string) error {
	tables, err := kernelTables(ctx, routeTablePrefix)
	if err != nil {
		return err
	}
	const foreignWord = ipWordProto + " " + sweepForeignProto + " "
	ze := make(map[uint32][]string)
	foreign := make(map[uint32][]string)
	for table, routes := range tables {
		for _, route := range routes {
			if strings.Contains(route, foreignWord) {
				foreign[table] = append(foreign[table], route)
				continue
			}
			ze[table] = append(ze[table], route)
		}
	}
	if len(foreign) != 1 {
		return fmt.Errorf("the foreign route is in %d tables, want 1: %v", len(foreign), tables)
	}
	if len(foreign[routeTableInstance]) != 1 {
		return fmt.Errorf("the foreign route is not once in table %d: %v", routeTableInstance, tables)
	}
	return checkKernelTables(ze, want)
}

// awaitSweepKernel waits until requireSweepKernel accepts the kernel's routes.
func awaitSweepKernel(ctx context.Context, attempts int, want map[uint32]string) error {
	var last error
	if Poll(ctx, attempts, routeTablePollDelay, func() bool {
		last = requireSweepKernel(ctx, want)
		return last == nil
	}) {
		return nil
	}
	return fmt.Errorf("the kernel never held %s as expected: %w", routeTablePrefix, last)
}

// requireOnlyMainInstalled checks that the routes fib-kernel installed in this
// run hold the prefix in the main table and in no other.
func requireOnlyMainInstalled(ctx context.Context, p routeTablePlugin) error {
	data, err := p.command(ctx, cmdShowFIBKernel)
	if err != nil {
		return err
	}
	var rows []struct {
		Prefix  string `json:"prefix"`
		TableID uint32 `json:"table-id"`
	}
	if err := decode02(data, &rows); err != nil {
		return fmt.Errorf("decode the answer of %s: %w", cmdShowFIBKernel, err)
	}
	var tables []uint32
	for _, row := range rows {
		if row.Prefix == routeTablePrefix {
			tables = append(tables, row.TableID)
		}
	}
	if !slices.Equal(tables, []uint32{networkinstance.DefaultTableID}) {
		return fmt.Errorf("%s lists %s in tables %v, want %d alone", cmdShowFIBKernel, routeTablePrefix, tables, networkinstance.DefaultTableID)
	}
	return nil
}

// requireOneOrphan checks the count the sweep reports: one route removed.
func requireOneOrphan(ctx context.Context, p routeTablePlugin) error {
	const line = "show warnings"
	data, err := p.command(ctx, line)
	if err != nil {
		return err
	}
	var answer struct {
		Warnings []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"warnings"`
	}
	if err := decode02(data, &answer); err != nil {
		return fmt.Errorf("decode the answer of %s: %w", line, err)
	}
	for _, warning := range answer.Warnings {
		if warning.Code != "fib-orphan" {
			continue
		}
		if !strings.HasPrefix(warning.Message, "1 orphan routes removed") {
			return fmt.Errorf("the sweep reports %q, want 1 orphan route", warning.Message)
		}
		return nil
	}
	return fmt.Errorf("%s holds no fib-orphan warning: %s", line, data)
}
