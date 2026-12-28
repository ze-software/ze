// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP stub verification of cross-instance leak and static next-table routes
// Related: register_next_table.go -- registers the fixture names this file serves
// Related: vpp_fixture_route_table.go -- shared VPP route-table driver and stub log scanner
// Related: route_table_plugin.go -- route-install/route-remove RPC plugin helper

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppNextTableLeakOKLine   = "fib-vpp programmed leaked and next-table routes across VPP tables and withdrew selectively"
	vppNextTableBounceOKLine = "fib-vpp programmed overlapping two-way next-table routes across VPP tables without error"

	vppLeakPrefix           = "10.32.0.0/24"
	vppLeakNextHop          = "10.32.98.1"
	vppDefaultPrefix        = "0.0.0.0/0"
	vppOverlapPrefix        = "10.99.0.0/16"
	vppZeroNextHop          = "0.0.0.0"
	vppNextTablePollAttempt = 100
	vppNextTablePollDelay   = 100 * time.Millisecond
)

type vppNextTableExpect struct {
	prefix  string
	tableID uint32
	isAdd   bool
	nextHop string
}

func vppNextTableConfig(socket, producerCmd string, mainTable uint32) string {
	var config textbuf.Buffer
	config.Str("bus {\n    endpoint rib { internal rib; }\n").
		Str("    endpoint next-table {\n        external { run \"").Str(producerCmd).
		Str("\"; }\n        encoding json;\n    }\n}\n").
		Str("vpp { enabled true; external true; api-socket ").Str(socket).Str("; lcp { enabled false; } }\n").
		Str("interface { backend vpp; }\n").
		Str("fib { vpp { ")
	if mainTable != 0 {
		config.Str("table-id ").Uint32(mainTable).Str("; ")
	}
	return config.Str("} }\n").String()
}

func runVPPNextTableHarness(ctx context.Context, workPrefix string, mainTable uint32, okLine string, producerArgs func(logPath string) string) error {
	dir, socket, logPath, err := vppWorkPaths(workPrefix)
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

	ze, err := startVPPZe(ctx, vppNextTableConfig(socket, producerArgs(logPath), mainTable), map[string]string{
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
	if !strings.Contains(ze.output.String(), okLine) {
		dumpVPPStubLog(logPath)
		return fmt.Errorf("producer did not report %q: %s", okLine, ze.output.String())
	}
	return importSay(okLine)
}

func vppNextTableDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("vpp/vpp-ni-leak-next-table takes the VPP table of the main table")
	}
	mainTable, err := vppTableArgument(args[0])
	if err != nil {
		return err
	}
	return runVPPNextTableHarness(ctx, "vpp-next-table-", mainTable, vppNextTableLeakOKLine, func(logPath string) string {
		var cmd textbuf.Buffer
		return cmd.Str("le test fixture vpp/vpp-ni-leak-next-table-producer ").
			Str(logPath).Byte(' ').Uint32(mainTable).String()
	})
}

func vppNextTableProducer(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("vpp/vpp-ni-leak-next-table-producer takes the stub log and the VPP table of the main table")
	}
	mainTable, err := vppTableArgument(args[1])
	if err != nil {
		return err
	}
	logPath := args[0]
	return runRouteTablePlugin(ctx, func(ctx context.Context, p routeTablePlugin) error {
		leaked := tableRoute{
			Protocol: namespaceBGP, AFI: 1, SAFI: 1, Prefix: vppLeakPrefix,
			TableID: routeTableInstance, NextHop: vppLeakNextHop, NextHopTableID: networkinstance.DefaultTableID,
		}
		staticRedirect := tableRoute{
			Protocol: busTagSourceStatic, AFI: 1, SAFI: 1, Prefix: vppDefaultPrefix,
			TableID: routeTableInstance, NextHopTableID: networkinstance.DefaultTableID,
		}
		reverseRedirect := tableRoute{
			Protocol: busTagSourceStatic, AFI: 1, SAFI: 1, Prefix: vppOverlapPrefix,
			TableID: networkinstance.DefaultTableID, NextHopTableID: routeTableInstance,
		}

		if err := p.install(ctx, leaked, staticRedirect, reverseRedirect); err != nil {
			return err
		}
		want := []vppNextTableExpect{
			{prefix: vppLeakPrefix, tableID: routeTableInstance, isAdd: true, nextHop: vppLeakNextHop},
			{prefix: vppDefaultPrefix, tableID: routeTableInstance, isAdd: true, nextHop: vppZeroNextHop},
			{prefix: vppOverlapPrefix, tableID: mainTable, isAdd: true, nextHop: vppZeroNextHop},
		}
		if err := awaitVPPNextTableEvents(ctx, logPath, want, nil); err != nil {
			return err
		}

		if err := p.remove(ctx, staticRedirect); err != nil {
			return err
		}
		wantRemoved := []vppNextTableExpect{
			{prefix: vppDefaultPrefix, tableID: routeTableInstance, isAdd: false},
		}
		if err := awaitVPPNextTableEvents(ctx, logPath, want, wantRemoved); err != nil {
			return err
		}
		return importSay(vppNextTableLeakOKLine)
	})
}

func vppNextTableBounceDropDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-next-table-bounce-drop takes no arguments")
	}
	return runVPPNextTableHarness(ctx, "vpp-next-table-bounce-", 0, vppNextTableBounceOKLine, func(logPath string) string {
		var cmd textbuf.Buffer
		return cmd.Str("le test fixture vpp/vpp-next-table-bounce-drop-producer ").Str(logPath).String()
	})
}

func vppNextTableBounceDropProducer(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("vpp/vpp-next-table-bounce-drop-producer takes the stub log path")
	}
	logPath := args[0]
	return runRouteTablePlugin(ctx, func(ctx context.Context, p routeTablePlugin) error {
		fwdRed := tableRoute{
			Protocol: "static", AFI: 1, SAFI: 1, Prefix: vppDefaultPrefix,
			TableID: routeTableInstance, NextHopTableID: networkinstance.DefaultTableID,
		}
		fwdDefault := tableRoute{
			Protocol: "static", AFI: 1, SAFI: 1, Prefix: vppOverlapPrefix,
			TableID: networkinstance.DefaultTableID, NextHopTableID: routeTableInstance,
		}
		if err := p.install(ctx, fwdRed, fwdDefault); err != nil {
			return err
		}
		wantAdd := []vppNextTableExpect{
			{prefix: vppDefaultPrefix, tableID: routeTableInstance, isAdd: true, nextHop: vppZeroNextHop},
			{prefix: vppOverlapPrefix, tableID: 0, isAdd: true, nextHop: vppZeroNextHop},
		}
		if err := awaitVPPNextTableEvents(ctx, logPath, wantAdd, nil); err != nil {
			return err
		}
		if err := p.remove(ctx, fwdRed, fwdDefault); err != nil {
			return err
		}
		wantDel := []vppNextTableExpect{
			{prefix: vppDefaultPrefix, tableID: routeTableInstance, isAdd: false},
			{prefix: vppOverlapPrefix, tableID: 0, isAdd: false},
		}
		if err := awaitVPPNextTableEvents(ctx, logPath, wantAdd, wantDel); err != nil {
			return err
		}
		return importSay(vppNextTableBounceOKLine)
	})
}

type vppNextTableStatus struct {
	seenAdds      []bool
	seenDels      []bool
	unexpectedDel string
}

func (s vppNextTableStatus) complete() bool {
	if s.unexpectedDel != "" {
		return false
	}
	for _, ok := range s.seenAdds {
		if !ok {
			return false
		}
	}
	for _, ok := range s.seenDels {
		if !ok {
			return false
		}
	}
	return true
}

func (s vppNextTableStatus) missingError(wantAdded, wantRemoved []vppNextTableExpect) error {
	if s.unexpectedDel != "" {
		return errors.New(s.unexpectedDel)
	}
	for i, w := range wantAdded {
		if !s.seenAdds[i] {
			return fmt.Errorf("missing VPP add for %s in table %d (nh=%q)", w.prefix, w.tableID, w.nextHop)
		}
	}
	for i, w := range wantRemoved {
		if !s.seenDels[i] {
			return fmt.Errorf("missing VPP withdraw for %s in table %d", w.prefix, w.tableID)
		}
	}
	return errors.New("timed out waiting for VPP next-table stub events")
}

func awaitVPPNextTableEvents(ctx context.Context, logPath string, wantAdded, wantRemoved []vppNextTableExpect) error {
	var seen vppNextTableStatus
	var scanErr error
	if Poll(ctx, vppNextTablePollAttempt, vppNextTablePollDelay, func() bool {
		seen, scanErr = scanVPPNextTableEvents(logPath, wantAdded, wantRemoved)
		return scanErr == nil && seen.complete()
	}) {
		return nil
	}
	if scanErr != nil {
		return scanErr
	}
	return seen.missingError(wantAdded, wantRemoved)
}

func scanVPPNextTableEvents(logPath string, wantAdded, wantRemoved []vppNextTableExpect) (vppNextTableStatus, error) {
	status := vppNextTableStatus{
		seenAdds: make([]bool, len(wantAdded)),
		seenDels: make([]bool, len(wantRemoved)),
	}
	var malformed error

	_, err := vppLogMatches(logPath, func(entry map[string]any) bool {
		if entry["msg"] != vppMsgIPRouteAddDelV2 {
			return false
		}
		fields, ok := entry["fields"].(map[string]any)
		if !ok {
			malformed = fmt.Errorf("stub logged route request with no fields: %v", entry)
			return false
		}
		prefix, _ := fields["prefix"].(string)
		table, ok := fields["table_id"].(float64)
		if !ok {
			return false
		}
		isAdd, _ := fields["is_add"].(bool)
		nextHop, _ := fields["next_hop"].(string)
		tableU32 := uint32(table)

		if isAdd {
			for i, w := range wantAdded {
				if w.prefix == prefix && w.tableID == tableU32 && (w.nextHop == "" || w.nextHop == nextHop) {
					status.seenAdds[i] = true
				}
			}
			return false
		}

		matched := false
		for i, w := range wantRemoved {
			if w.prefix == prefix && w.tableID == tableU32 {
				status.seenDels[i] = true
				matched = true
			}
		}
		if !matched && (prefix == vppLeakPrefix || prefix == vppDefaultPrefix || prefix == vppOverlapPrefix) {
			var tb textbuf.Buffer
			tb.Str("unexpected withdrawal for ").Str(prefix).Str(" in table ").Uint32(tableU32)
			status.unexpectedDel = tb.String()
		}
		return false
	})
	return status, errors.Join(err, malformed)
}
