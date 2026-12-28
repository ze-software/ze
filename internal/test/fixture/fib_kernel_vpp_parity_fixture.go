// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- Kernel vs VPP FIB parity functional fixture
// Related: register_fib_kernel_vpp_parity.go -- registers plugin/fib-kernel-vpp-parity and observer
// Related: fib_kernel_vpp_parity_linux.go -- Linux kernel netlink route and RTM_GETNEXTHOP reader
// Related: fib_kernel_vpp_parity_other.go -- non-Linux stub

package fixture

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	parityObserverPlugin   = "fib-kernel-vpp-parity-observer"
	parityDummyLink        = "zekp0"
	parityDummyCIDR        = "10.220.0.2/24"
	parityConnectedNet     = "10.220.0.0/24"
	parityNextHopOne       = "10.220.0.11"
	parityNextHopTwo       = "10.220.0.12"
	parityPrefixUnicast    = "198.18.231.0/24"
	parityPrefixECMP       = "198.18.232.0/24"
	parityPrefixBlackhole  = "198.18.233.0/24"
	parityPrefixWithdraw   = "198.18.234.0/24"
	parityRouteTypeUnicast = "unicast"
	parityRouteTypeDrop    = "blackhole"
	parityBackendKernel    = "kernel"
	parityBackendVPP       = "vpp"
	parityFieldWeight      = "weight"
	parityPollDelay        = 100 * time.Millisecond
	parityOKLine           = "OK: kernel and VPP FIB effective forwarding tables match across unicast, ECMP, blackhole, and withdrawal"
)

type parityEffectiveHop struct {
	nextHop string
	weight  uint8
}

type parityEffectiveRoute struct {
	routeType string
	hops      []parityEffectiveHop
}

func parityScenarioPrefixes() []string {
	return []string{
		parityPrefixUnicast,
		parityPrefixECMP,
		parityPrefixBlackhole,
		parityPrefixWithdraw,
	}
}

func parityExpectedSurvivingPrefixes() []string {
	return []string{
		parityPrefixUnicast,
		parityPrefixECMP,
		parityPrefixBlackhole,
	}
}

func parityInitialInstallEntries() []rpc.RouteInstallEntry {
	return []rpc.RouteInstallEntry{
		{
			TableID:   networkinstance.DefaultTableID,
			Protocol:  protocolStatic,
			AFI:       1,
			SAFI:      1,
			Prefix:    parityPrefixUnicast,
			Instance:  1,
			NextHop:   parityNextHopOne,
			Weight:    1,
			Metric:    10,
			RouteType: uint8(sysribevents.RouteTypeUnicast),
		},
		{
			TableID:   networkinstance.DefaultTableID,
			Protocol:  protocolStatic,
			AFI:       1,
			SAFI:      1,
			Prefix:    parityPrefixECMP,
			Instance:  2,
			NextHop:   parityNextHopOne,
			Weight:    2,
			Metric:    10,
			RouteType: uint8(sysribevents.RouteTypeUnicast),
			ECMP: []rpc.RouteNextHop{
				{NextHop: parityNextHopTwo, Weight: 3},
			},
		},
		{
			TableID:   networkinstance.DefaultTableID,
			Protocol:  protocolStatic,
			AFI:       1,
			SAFI:      1,
			Prefix:    parityPrefixBlackhole,
			Instance:  3,
			Metric:    10,
			RouteType: uint8(sysribevents.RouteTypeBlackhole),
		},
		{
			TableID:   networkinstance.DefaultTableID,
			Protocol:  protocolStatic,
			AFI:       1,
			SAFI:      1,
			Prefix:    parityPrefixWithdraw,
			Instance:  4,
			NextHop:   parityNextHopOne,
			Weight:    1,
			Metric:    10,
			RouteType: uint8(sysribevents.RouteTypeUnicast),
		},
	}
}

func parityWithdrawEntry() rpc.RouteInstallEntry {
	return rpc.RouteInstallEntry{
		TableID:  networkinstance.DefaultTableID,
		Protocol: protocolStatic,
		AFI:      1,
		SAFI:     1,
		Prefix:   parityPrefixWithdraw,
		Instance: 4,
	}
}

func paritySortRoute(r *parityEffectiveRoute) {
	slices.SortFunc(r.hops, func(a, b parityEffectiveHop) int {
		if c := cmp.Compare(a.nextHop, b.nextHop); c != 0 {
			return c
		}
		return cmp.Compare(a.weight, b.weight)
	})
}

func parityVPPConfig(socket, withdrawTrigger, doneTrigger string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n").
		Str("bus {\n").
		Str("\tendpoint ").Str(parityObserverPlugin).Str(" {\n").
		Str("\t\texternal {\n").
		Str("\t\t\trun \"le test fixture plugin/fib-kernel-vpp-parity-observer ").
		Str(parityBackendVPP).Byte(' ').Str(withdrawTrigger).Byte(' ').Str(doneTrigger).Str("\";\n").
		Str("\t\t}\n").
		Str("\t\tencoding json;\n").
		Str("\t}\n").
		Str("\tendpoint rib {\n").
		Str("\t\tinternal rib;\n").
		Str("\t}\n").
		Str("}\n").
		Str("vpp {\n").
		Str("\tenabled true;\n").
		Str("\texternal true;\n").
		Str("\tapi-socket ").Str(socket).Str(";\n").
		Str("\tlcp { enabled false; }\n").
		Str("}\n").
		Str("connected {}\n").
		Str("interface {\n").
		Str("\tbackend vpp;\n").
		Str("\tdummy ").Str(parityDummyLink).Str(" {\n").
		Str("\t\tunit 0 { ipv4 { address [ ").Str(parityDummyCIDR).Str(" ]; } }\n").
		Str("\t}\n").
		Str("}\n").
		Str("fib { vpp {} }\n")
	return tb.String()
}

func fibKernelVPPParityDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/fib-kernel-vpp-parity takes no arguments")
	}

	kernelTable, err := runKernelParityRun(ctx)
	if err != nil {
		return fmt.Errorf("kernel parity run: %w", err)
	}
	vppTable, err := runVPPParityRun(ctx)
	if err != nil {
		return fmt.Errorf("vpp parity run: %w", err)
	}
	if err := assertParityTablesEqual(kernelTable, vppTable); err != nil {
		return err
	}

	var ok textbuf.Buffer
	ok.Str(parityOKLine).Byte('\n')
	return ok.StdErr()
}

func runVPPParityRun(ctx context.Context) (map[string]parityEffectiveRoute, error) {
	dir, socket, logPath, err := vppWorkPaths("fib-parity-vpp-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	withdrawTrigger := filepath.Join(dir, "withdraw.trigger")
	doneTrigger := filepath.Join(dir, "done.trigger")

	stub, err := startStrictVPPStub(ctx, socket, logPath, 40)
	if err != nil {
		return nil, err
	}
	stubStopped := false
	defer func() {
		if !stubStopped {
			stopFixtureProcess(stub, 2*time.Second)
		}
	}()

	ze, err := startVPPZe(ctx, parityVPPConfig(socket, withdrawTrigger, doneTrigger), map[string]string{
		envConfigDir: dir,
		envLogVPP:    logLevelInfo,
		envLogFIBVPP: logLevelDebug,
	})
	if err != nil {
		return nil, err
	}
	zeStopped := false
	defer func() {
		if !zeStopped {
			stopFixtureProcess(ze, 3*time.Second)
		}
	}()

	var table map[string]parityEffectiveRoute
	var scanErr error
	installed := Poll(ctx, WaitAttempts(40, parityPollDelay, 120), parityPollDelay, func() bool {
		table, scanErr = readVPPParityTable(logPath)
		if scanErr != nil {
			return true
		}
		return hasAllParityPrefixes(table, parityScenarioPrefixes())
	})
	if scanErr != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return nil, scanErr
	}
	if !installed {
		dumpVPPFailureEvidence(ze, logPath)
		return nil, fmt.Errorf("VPP stub did not receive all 4 initial routes: got %+v", table)
	}

	if err := busWriteAtomicFile(withdrawTrigger, "withdraw\n"); err != nil {
		return nil, err
	}

	withdrawn := Poll(ctx, WaitAttempts(40, parityPollDelay, 120), parityPollDelay, func() bool {
		table, scanErr = readVPPParityTable(logPath)
		if scanErr != nil {
			return true
		}
		_, stillPresent := table[parityPrefixWithdraw]
		return !stillPresent && hasAllParityPrefixes(table, parityExpectedSurvivingPrefixes())
	})
	if scanErr != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return nil, scanErr
	}
	if !withdrawn {
		dumpVPPFailureEvidence(ze, logPath)
		return nil, fmt.Errorf("VPP stub did not reflect withdrawal of %s: got %+v", parityPrefixWithdraw, table)
	}

	if err := busWriteAtomicFile(doneTrigger, "done\n"); err != nil {
		return nil, err
	}
	if err := waitFixtureProcess(ctx, ze, 20*time.Second); err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return nil, fmt.Errorf("VPP ze did not exit cleanly: %w", err)
	}
	zeStopped = true

	if err := stopStrictVPPStub(stub, logPath); err != nil {
		return nil, err
	}
	stubStopped = true
	return table, nil
}

func hasAllParityPrefixes(table map[string]parityEffectiveRoute, prefixes []string) bool {
	for _, pfx := range prefixes {
		if _, ok := table[pfx]; !ok {
			return false
		}
	}
	return true
}

func readVPPParityTable(logPath string) (map[string]parityEffectiveRoute, error) {
	entries, err := plugin16ReadVPPLog(logPath)
	if err != nil {
		return nil, err
	}
	watched := make(map[string]bool, len(parityScenarioPrefixes()))
	for _, pfx := range parityScenarioPrefixes() {
		watched[pfx] = true
	}
	table := make(map[string]parityEffectiveRoute)
	for _, entry := range entries {
		if entry.Message != vppMsgIPRouteAddDelV2 {
			continue
		}
		prefix, _ := entry.Fields[vppStubFieldPrefix].(string)
		if !watched[prefix] {
			continue
		}
		isAdd, ok := vppBoolField(entry, vppStubFieldIsAdd)
		if !ok {
			continue
		}
		if !isAdd {
			delete(table, prefix)
			continue
		}
		route, err := decodeVPPParityRoute(entry)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", prefix, err)
		}
		table[prefix] = route
	}
	return table, nil
}

func decodeVPPParityRoute(entry plugin16VPPEntry) (parityEffectiveRoute, error) {
	rawPaths, ok := entry.Fields[vppBlackholeFieldPaths].([]any)
	if !ok {
		return parityEffectiveRoute{}, errors.New("missing paths")
	}
	if len(rawPaths) == 0 {
		return parityEffectiveRoute{}, errors.New("empty paths")
	}
	firstMap, ok := rawPaths[0].(map[string]any)
	if !ok {
		return parityEffectiveRoute{}, fmt.Errorf("unexpected path[0] type %T", rawPaths[0])
	}
	pathType, _ := firstMap[vppBlackholeFieldType].(string)
	if pathType == vppBlackholePathTypeDrop {
		return parityEffectiveRoute{routeType: parityRouteTypeDrop}, nil
	}
	if pathType != vppBlackholePathTypeNormal {
		return parityEffectiveRoute{}, fmt.Errorf("unexpected VPP path type %q", pathType)
	}
	hops := make([]parityEffectiveHop, 0, len(rawPaths))
	for _, raw := range rawPaths {
		m, ok := raw.(map[string]any)
		if !ok {
			return parityEffectiveRoute{}, fmt.Errorf("unexpected path element type %T", raw)
		}
		nh, ok := m[vppBlackholeFieldNextHop].(string)
		if !ok {
			return parityEffectiveRoute{}, errors.New("missing path next_hop")
		}
		wNum, ok := m[parityFieldWeight].(float64)
		if !ok {
			return parityEffectiveRoute{}, errors.New("missing path weight")
		}
		hops = append(hops, parityEffectiveHop{nextHop: nh, weight: uint8(wNum)}) //nolint:gosec // VPP wire weight fits in uint8
	}
	route := parityEffectiveRoute{routeType: parityRouteTypeUnicast, hops: hops}
	paritySortRoute(&route)
	return route, nil
}

func assertParityTablesEqual(kernelTable, vppTable map[string]parityEffectiveRoute) error {
	expected := parityExpectedSurvivingPrefixes()
	if len(kernelTable) != len(expected) {
		return fmt.Errorf("kernel parity table has %d routes, want %d: %+v", len(kernelTable), len(expected), kernelTable)
	}
	if len(vppTable) != len(expected) {
		return fmt.Errorf("VPP parity table has %d routes, want %d: %+v", len(vppTable), len(expected), vppTable)
	}
	if _, leaked := kernelTable[parityPrefixWithdraw]; leaked {
		return fmt.Errorf("kernel parity table still contains withdrawn route %s", parityPrefixWithdraw)
	}
	if _, leaked := vppTable[parityPrefixWithdraw]; leaked {
		return fmt.Errorf("VPP parity table still contains withdrawn route %s", parityPrefixWithdraw)
	}
	for _, pfx := range expected {
		kRoute, ok := kernelTable[pfx]
		if !ok {
			return fmt.Errorf("kernel parity table missing %s", pfx)
		}
		vRoute, ok := vppTable[pfx]
		if !ok {
			return fmt.Errorf("VPP parity table missing %s", pfx)
		}
		if kRoute.routeType != vRoute.routeType {
			return fmt.Errorf("parity mismatch for %s routeType: kernel=%q vpp=%q", pfx, kRoute.routeType, vRoute.routeType)
		}
		if !slices.Equal(kRoute.hops, vRoute.hops) {
			return fmt.Errorf("parity mismatch for %s hops: kernel=%+v vpp=%+v", pfx, kRoute.hops, vRoute.hops)
		}
	}
	return nil
}

func fibKernelVPPParityObserverDriver(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("fib-kernel-vpp-parity-observer requires <backend> <withdraw-trigger> <done-trigger>")
	}
	backend, withdrawTrigger, doneTrigger := args[0], args[1], args[2]
	if backend != parityBackendKernel && backend != parityBackendVPP {
		return fmt.Errorf("unknown parity backend %q", backend)
	}
	return Observe(ctx, parityObserverPlugin, &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
		return runParityObserverScenario(ctx, p, backend, withdrawTrigger, doneTrigger)
	})
}

func runParityObserverScenario(ctx context.Context, p *sdk.Plugin, backend, withdrawTrigger, doneTrigger string) error {
	showCmd := "show fib " + backend
	if !Poll(ctx, WaitAttempts(40, parityPollDelay, 60), parityPollDelay, func() bool {
		return fixture06DispatchDone(ctx, p, showCmd) == nil
	}) {
		return fmt.Errorf("fib-%s writer did not become ready", backend)
	}
	if !Poll(ctx, WaitAttempts(40, parityPollDelay, 60), parityPollDelay, func() bool {
		held, err := ribHolds(ctx, p, parityConnectedNet)
		return err == nil && held
	}) {
		return fmt.Errorf("connected cover %s did not appear in sysrib", parityConnectedNet)
	}

	if err := sysribInstall(ctx, p, parityInitialInstallEntries()...); err != nil {
		return err
	}
	if err := busPollFile(ctx, withdrawTrigger); err != nil {
		return fmt.Errorf("wait for withdraw trigger: %w", err)
	}
	if err := sysribRemove(ctx, p, parityWithdrawEntry()); err != nil {
		return err
	}
	if err := busPollFile(ctx, doneTrigger); err != nil {
		return fmt.Errorf("wait for parity inspection completion: %w", err)
	}
	return nil
}
