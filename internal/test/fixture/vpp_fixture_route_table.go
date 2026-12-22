// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- one prefix in two route tables on VPP
// Related: register_route_table.go -- the fixture names this file serves
// Related: route_table_plugin.go -- the plugin that writes the table on the wire
// Related: misc_fixture_vpp.go -- shared VPP stub, ze launcher and stub log helpers

package fixture

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const vppRouteTableOKLine = "fib-vpp programmed one prefix in two VPP tables and withdrew one of them"

// vppRouteTableConfig is a daemon on the VPP stub whose main table is the VPP
// table named. Table 0 is the default, so the leaf is left out for it.
func vppRouteTableConfig(socket, logPath string, mainTable uint32) string {
	var config textbuf.Buffer
	config.Str("bus {\n    endpoint rib { internal rib; }\n").
		Str("    endpoint route-table {\n        external { run \"le test fixture vpp/vpp-fib-vrf-table-producer ").
		Str(logPath).Byte(' ').Uint32(mainTable).
		Str("\"; }\n        encoding json;\n    }\n}\n").
		Str("vpp { enabled true; external true; api-socket ").Str(socket).Str("; lcp { enabled false; } }\n").
		Str("interface { backend vpp; }\n").
		Str("fib { vpp { ")
	if mainTable != 0 {
		config.Str("table-id ").Uint32(mainTable).Str("; ")
	}
	return config.Str("} }\n").String()
}

// vppTableArgument reads the VPP table of the main table.
func vppTableArgument(word string) (uint32, error) {
	table, err := strconv.ParseUint(word, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("read the VPP table of the main table: %w", err)
	}
	return uint32(table), nil
}

// vppRouteTableDriver implements `le test fixture vpp/vpp-fib-vrf-table
// <vpp table of the main table>`.
func vppRouteTableDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("vpp/vpp-fib-vrf-table takes the VPP table of the main table")
	}
	mainTable, err := vppTableArgument(args[0])
	if err != nil {
		return err
	}
	dir, socket, logPath, err := vppWorkPaths("vpp-table-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup
	stub, err := startVPPStub(ctx, socket, logPath, 60)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(stub, 2*time.Second)
	if !waitForFile(ctx, socket, 100, 50*time.Millisecond) {
		return errors.New("stub socket did not appear")
	}
	ze, err := startVPPZe(ctx, vppRouteTableConfig(socket, logPath, mainTable), map[string]string{
		envConfigDir: dir,
		envLogVPP:    logLevelInfo,
		envLogFIBVPP: logLevelDebug,
	})
	if err != nil {
		return err
	}
	if err := waitFixtureProcess(ctx, ze, 45*time.Second); err != nil {
		stopFixtureProcess(ze, 3*time.Second)
		dumpVPPStubLog(logPath)
		return fmt.Errorf("ze did not exit cleanly within 45s: %w", err)
	}
	if !strings.Contains(ze.output.String(), vppRouteTableOKLine) {
		dumpVPPStubLog(logPath)
		return fmt.Errorf("the producer did not see one route per VPP table: %s", ze.output.String())
	}
	return importSay(vppRouteTableOKLine)
}

// vppRouteTableProducer implements `le test fixture
// vpp/vpp-fib-vrf-table-producer <stub log> <vpp table of the main table>`.
func vppRouteTableProducer(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("vpp/vpp-fib-vrf-table-producer takes the stub log and the VPP table of the main table")
	}
	mainTable, err := vppTableArgument(args[1])
	if err != nil {
		return err
	}
	return runRouteTablePlugin(ctx, routeTablePlugName, func(ctx context.Context, p routeTablePlugin) error {
		return vppRouteTableScenario(ctx, p, args[0], mainTable)
	})
}

func vppRouteTableScenario(ctx context.Context, p routeTablePlugin, logPath string, mainTable uint32) error {
	main := routeInTable(networkinstance.DefaultTableID, routeTableMainGateway, "")
	other := routeInTable(routeTableInstance, routeTableOtherGateway, "")
	want := vppTableRequests{added: map[uint32]bool{mainTable: true}, removed: map[uint32]bool{}}

	// The control: with one table the route reaches VPP.
	if err := p.install(ctx, main); err != nil {
		return err
	}
	if err := awaitVPPTables(ctx, logPath, want); err != nil {
		return err
	}
	if err := importSay("control: the main-table route is in the VPP table of the main table"); err != nil {
		return err
	}

	if err := p.install(ctx, other); err != nil {
		return err
	}
	want.added[routeTableInstance] = true
	if err := awaitVPPTables(ctx, logPath, want); err != nil {
		return err
	}
	if err := p.remove(ctx, other); err != nil {
		return err
	}
	want.removed[routeTableInstance] = true
	if err := awaitVPPTables(ctx, logPath, want); err != nil {
		return err
	}
	return importSay(vppRouteTableOKLine)
}

// vppTableRequests holds the VPP tables Ze added routeTablePrefix to, and those
// it removed it from, over the whole run.
type vppTableRequests struct {
	added, removed map[uint32]bool
}

// awaitVPPTables waits until the stub's log holds route requests for exactly
// the tables want names.
func awaitVPPTables(ctx context.Context, logPath string, want vppTableRequests) error {
	var got vppTableRequests
	var readErr error
	if Poll(ctx, 100, 100*time.Millisecond, func() bool {
		got, readErr = readVPPTables(logPath)
		if readErr != nil {
			return false
		}
		if !maps.Equal(got.added, want.added) {
			return false
		}
		return maps.Equal(got.removed, want.removed)
	}) {
		return nil
	}
	if readErr != nil {
		return readErr
	}
	return fmt.Errorf("VPP was asked to add %s in tables %v and to remove it from %v, want %v and %v",
		routeTablePrefix, got.added, got.removed, want.added, want.removed)
}

func readVPPTables(logPath string) (vppTableRequests, error) {
	requests := vppTableRequests{added: map[uint32]bool{}, removed: map[uint32]bool{}}
	var malformed error
	// The predicate records and never matches, so every line is read.
	_, err := vppLogMatches(logPath, func(entry map[string]any) bool {
		if entry["msg"] != vppMsgIPRouteAddDelV2 {
			return false
		}
		fields, ok := entry["fields"].(map[string]any)
		if !ok {
			malformed = fmt.Errorf("the stub logged a route request with no fields: %v", entry)
			return false
		}
		if fields["prefix"] != routeTablePrefix {
			return false
		}
		table, ok := fields["table_id"].(float64)
		if !ok {
			malformed = fmt.Errorf("the stub logged a route request with no table: %v", fields)
			return false
		}
		if fields["is_add"] == true {
			requests.added[uint32(table)] = true
		} else {
			requests.removed[uint32(table)] = true
		}
		return false
	})
	return requests, errors.Join(err, malformed)
}
