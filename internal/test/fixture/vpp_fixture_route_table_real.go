// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- one prefix in two route tables on a real VPP
// Related: register_route_table.go -- the fixture name this file serves
// Related: route_table_plugin.go -- the plugin that writes the table on the wire
// Related: vpp_fixture_route_table.go -- the same routes against the VPP stub

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	realVPPStepAttempts = 1800
	realVPPStepDelay    = 100 * time.Millisecond
)

// realVPPTableProducer implements `le test fixture vpp/real-vpp-route-tables
// <instance table> <prefix> <main gateway> <instance gateway> <crossed prefix>
// <withdraw file> <clear file>`, the plugin of the fib-vrf-table scenario of
// `./le test deployment vpp` (internal/le/test/deployment/vppevidencefibtable.go).
// The harness reads VPP itself, so this plugin judges nothing. It installs:
//   - prefix in the main table through the main gateway
//   - prefix in the instance table through the instance gateway
//   - crossed prefix in the instance table through the main gateway, looked up
//     in the main table
//
// It withdraws the second route once the withdraw file exists, and the other two
// once the clear file does. It then keeps its connection until the daemon stops,
// because a disconnect would withdraw routes by itself.
func realVPPTableProducer(ctx context.Context, args []string) error {
	if len(args) != 7 {
		return errors.New("vpp/real-vpp-route-tables takes the instance table, the prefix, the main gateway, " +
			"the instance gateway, the crossed prefix, the withdraw file and the clear file")
	}
	instance, err := vppTableArgument(args[0])
	if err != nil {
		return err
	}
	main := routeInTable(networkinstance.DefaultTableID, args[2], "")
	main.Prefix = args[1]
	other := routeInTable(instance, args[3], "")
	other.Prefix = args[1]
	crossed := routeInTable(instance, args[2], "")
	crossed.Prefix = args[4]
	crossed.NextHopTableID = networkinstance.DefaultTableID

	return runRouteTablePlugin(ctx, func(ctx context.Context, p routeTablePlugin) error {
		if err := p.install(ctx, main, other, crossed); err != nil {
			return err
		}
		if err := awaitHarnessStep(ctx, p, args[5]); err != nil {
			return err
		}
		if err := p.remove(ctx, other); err != nil {
			return err
		}
		if err := awaitHarnessStep(ctx, p, args[6]); err != nil {
			return err
		}
		if err := p.remove(ctx, main, crossed); err != nil {
			return err
		}
		select {
		case <-p.mux.Done():
		case <-ctx.Done():
		}
		return nil
	})
}

// awaitHarnessStep waits until the harness creates the file at path. It ends
// with an error when the daemon closes the connection first.
func awaitHarnessStep(ctx context.Context, p routeTablePlugin, path string) error {
	var stopped error
	if !Poll(ctx, realVPPStepAttempts, realVPPStepDelay, func() bool {
		select {
		case <-p.mux.Done():
			stopped = fmt.Errorf("the daemon closed the connection before the harness created %s", path)
			return true
		default:
		}
		_, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return false
		}
		stopped = err
		return true
	}) {
		return fmt.Errorf("the harness did not create %s", path)
	}
	return stopped
}
