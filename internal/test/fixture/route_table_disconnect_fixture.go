// Design: docs/architecture/forked-route-install.md -- a plugin's disconnect withdraws its routes from every table
// Related: route_table_plugin.go -- the plugin both drivers here are built on
// Related: route_table_fixture.go -- the route-table scenarios beside this one
// Related: register_route_table_disconnect.go -- the fixture names this file serves
//
// Two plugins hold one prefix in table 1001, and the one that is selected also
// holds it in the main table. It ends its connection without a route-remove, so
// the daemon alone can take its routes away.

package fixture

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	disconnectLeavesFixture = "plugin/forked-route-disconnect-leaves"
	disconnectStaysFixture  = "plugin/forked-route-disconnect-stays"

	// disconnectMarkerPrefix is the route the staying plugin installs to tell
	// the leaving one that the state before its departure was checked.
	disconnectMarkerPrefix = "198.18.83.0/24"
	// disconnectLeavesOther is the leaving plugin's next hop in table 1001. It
	// differs from its main-table one, so each row names the entry it came from.
	disconnectLeavesOther = "203.0.113.1"

	// disconnectLeaveAttempts outlasts the staying plugin's own wait, which
	// runs before it installs the marker.
	disconnectLeaveAttempts = 2 * routeTablePollAttempts
)

// disconnectRoute is an IPv4 unicast route of protocol. The protocol is part of
// a route's identity, so the two plugins' routes for one prefix stay apart.
func disconnectRoute(protocol, prefix string, table uint32, gateway string) tableRoute {
	return tableRoute{
		Protocol: protocol, AFI: 1, SAFI: 1, Prefix: prefix, TableID: table, NextHop: gateway,
	}
}

// disconnectLeavesDriver implements `le test fixture
// plugin/forked-route-disconnect-leaves`. It installs routeTablePrefix in tables
// 254 and 1001 as OSPF, which outranks the staying plugin's BGP route, waits for
// the marker, and ends its connection and its process. It sends no route-remove
// and never asks the daemon to stop.
func disconnectLeavesDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New(disconnectLeavesFixture + " takes no arguments")
	}
	registration := mergeObserverSends(&sdk.Registration{ProtocolVersion: rpc.ProtocolVersion})
	if declared, err := answerQuery(registration); declared {
		return err
	}
	name := env.Get("ze.plugin.name")
	conn, err := sdk.DialTLSEnvRaw(name)
	if err != nil {
		return fmt.Errorf("connect %s: %w", name, err)
	}
	plugin := routeTablePlugin{mux: rpc.NewMuxConn(rpc.NewConn(conn, conn))}
	defer plugin.mux.Close() //nolint:errcheck // the scenario result carries the useful error
	if err := plugin.start(ctx, registration); err != nil {
		return err
	}

	serveCtx, stopServing := context.WithCancel(ctx)
	served := make(chan struct{})
	go plugin.serveCallbacks(serveCtx, served)
	defer func() {
		stopServing()
		<-served
	}()

	if err := plugin.install(ctx,
		disconnectRoute(protocolOSPF, routeTablePrefix, networkinstance.DefaultTableID, routeTableMainGateway),
		disconnectRoute(protocolOSPF, routeTablePrefix, routeTableInstance, disconnectLeavesOther),
	); err != nil {
		return err
	}
	var last error
	if Poll(ctx, disconnectLeaveAttempts, routeTablePollDelay, func() bool {
		last = requireShownCount(ctx, plugin, disconnectMarkerPrefix, 1)
		return last == nil
	}) {
		return nil
	}
	return fmt.Errorf("the other plugin never asked this one to leave: %w", last)
}

// disconnectStaysDriver implements `le test fixture
// plugin/forked-route-disconnect-stays internal|external`: the argument is the
// process mode the system RIB MUST run in.
func disconnectStaysDriver(ctx context.Context, args []string) error {
	mode, err := sysRIBModeArg(disconnectStaysFixture, args)
	if err != nil {
		return err
	}
	return runRouteTablePlugin(ctx, func(ctx context.Context, p routeTablePlugin) error {
		if err := requireSysRIBMode(ctx, p, mode); err != nil {
			return err
		}
		return disconnectScenario(ctx, p)
	})
}

func disconnectScenario(ctx context.Context, p routeTablePlugin) error {
	mainTable := networkinstance.DefaultTableID
	if err := p.install(ctx,
		disconnectRoute(namespaceBGP, routeTablePrefix, routeTableInstance, routeTableOtherGateway),
	); err != nil {
		return err
	}

	// The control: both of the leaving plugin's routes are programmed, and this
	// plugin's route for the prefix is held in table 1001 without being selected.
	if err := awaitForwarded(ctx, p, map[forwardedKey]string{
		{mainTable, routeTablePrefix}:          routeTableMainGateway,
		{routeTableInstance, routeTablePrefix}: disconnectLeavesOther,
	}); err != nil {
		return fmt.Errorf("before the disconnect: %w", err)
	}
	if err := requireCandidates(ctx, p, routeTableInstance, map[string]bool{
		disconnectLeavesOther: true, routeTableOtherGateway: false,
	}); err != nil {
		return fmt.Errorf("before the disconnect: %w", err)
	}
	if err := importSay("control: the plugin that leaves is selected in tables 254 and 1001"); err != nil {
		return err
	}

	if err := p.install(ctx,
		disconnectRoute(namespaceBGP, disconnectMarkerPrefix, mainTable, routeTableOtherGateway),
	); err != nil {
		return err
	}

	// The marker stays in the main table: the disconnect takes the routes of
	// one plugin, never the table.
	if err := awaitForwarded(ctx, p, map[forwardedKey]string{
		{mainTable, disconnectMarkerPrefix}:    routeTableOtherGateway,
		{routeTableInstance, routeTablePrefix}: routeTableOtherGateway,
	}); err != nil {
		return fmt.Errorf("after the disconnect: %w", err)
	}
	if err := requireCandidates(ctx, p, mainTable, map[string]bool{}); err != nil {
		return fmt.Errorf("after the disconnect: %w", err)
	}
	if err := requireCandidates(ctx, p, routeTableInstance, map[string]bool{routeTableOtherGateway: true}); err != nil {
		return fmt.Errorf("after the disconnect: %w", err)
	}
	return importSay("the disconnect withdrew one plugin's routes from both tables and left the other plugin's selected")
}

// forwardedKey is the table and prefix of one route fib-dummy holds.
type forwardedKey struct {
	table  uint32
	prefix string
}

// awaitForwarded waits until fib-dummy holds exactly the routes of want, each
// through the next hop given.
func awaitForwarded(ctx context.Context, p routeTablePlugin, want map[forwardedKey]string) error {
	var last error
	if Poll(ctx, routeTablePollAttempts, routeTablePollDelay, func() bool {
		held, err := forwardedRoutes(ctx, p)
		if err != nil {
			last = err
			return false
		}
		if maps.Equal(held, want) {
			return true
		}
		last = fmt.Errorf("it holds %v, want %v", held, want)
		return false
	}) {
		return nil
	}
	return fmt.Errorf("%s never answered the routes expected: %w", cmdShowFIBDummy, last)
}

// forwardedRoutes answers the next hop of every route fib-dummy holds.
func forwardedRoutes(ctx context.Context, p routeTablePlugin) (map[forwardedKey]string, error) {
	data, err := p.command(ctx, cmdShowFIBDummy)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Table   uint32 `json:"table"`
		Prefix  string `json:"prefix"`
		NextHop string `json:"next-hop"`
	}
	if err := decode02(data, &rows); err != nil {
		return nil, fmt.Errorf("decode the answer of %s: %w", cmdShowFIBDummy, err)
	}
	held := make(map[forwardedKey]string, len(rows))
	for _, row := range rows {
		held[forwardedKey{row.Table, row.Prefix}] = row.NextHop
	}
	return held, nil
}

// requireCandidates checks that `show rib` lists exactly the paths of want for
// routeTablePrefix in table: the next hop of each, and whether it is selected.
func requireCandidates(ctx context.Context, p routeTablePlugin, table uint32, want map[string]bool) error {
	line := showTableCommand(table)
	data, err := p.command(ctx, line)
	if err != nil {
		return err
	}
	var answer struct {
		Routes []struct {
			Prefix   string `json:"prefix"`
			NextHop  string `json:"next-hop"`
			Selected bool   `json:"selected"`
		} `json:"routes"`
	}
	if err := decode02(data, &answer); err != nil {
		return fmt.Errorf("decode the answer of %s: %w", line, err)
	}
	if answer.Routes == nil {
		return fmt.Errorf("%s answered no routes list: %s", line, data)
	}
	paths := make(map[string]bool)
	for _, route := range answer.Routes {
		if route.Prefix == routeTablePrefix {
			paths[route.NextHop] = route.Selected
		}
	}
	if maps.Equal(paths, want) {
		return nil
	}
	return fmt.Errorf("%s lists %s through %v (next hop: selected), want %v", line, routeTablePrefix, paths, want)
}
