// Design: docs/architecture/testing/ci-format.md -- VPP VRF table binding, rebind, underlay separation, and pipe cross-connect stub fixtures
// Related: docs/research/vpp-deployment-reference.md -- VPP IP tables, sw_interface_set_table, pipe, and underlay separation

package fixture

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppMsgIPTableAddDel  = "ip_table_add_del"
	vppMsgIPTableDump    = "ip_table_dump"
	vppMsgSetTable       = "sw_interface_set_table"
	vppMsgGetTable       = "sw_interface_get_table"
	vppMsgPipeCreate     = "pipe_create"
	vppMsgPipeDelete     = "pipe_delete"
	vppMsgPipeDump       = "pipe_dump"
	vppMsgIPRouteV2Dump  = "ip_route_v2_dump"
	vppFieldTableID      = "table_id"
	vppFieldVRFID        = "vrf_id"
	vppFieldIsIP6        = "is_ip6"
	vppFieldIsIPv6       = "is_ipv6"
	vppFieldOuterTableID = "outer_table_id"
	vppFieldEncapVrfID   = "encap_vrf_id"
	vppFieldPipeSwIfIdx  = "pipe_sw_if_index"
	vrfJSONNameBlue      = "\"name\":\"blue\""
	vrfJSONNameRed       = "\"name\":\"red\""
)

func vppFindEntryIndex(entries []plugin16VPPEntry, start int, pred func(plugin16VPPEntry) bool) int {
	for i := start; i < len(entries); i++ {
		if pred(entries[i]) {
			return i
		}
	}
	return -1
}

func vppIsTableAddDel(e plugin16VPPEntry, tableID int, isIP6, isAdd bool) bool {
	if e.Message != vppMsgIPTableAddDel {
		return false
	}
	gotAdd, addOK := vppBoolField(e, vppFieldIsAdd)
	if !addOK {
		return false
	}
	if gotAdd != isAdd {
		return false
	}
	gotID, idOK := vppNumberField(e, vppFieldTableID)
	if !idOK {
		return false
	}
	if gotID != tableID {
		return false
	}
	gotIP6, ip6OK := vppBoolField(e, vppFieldIsIP6)
	if !ip6OK {
		return false
	}
	if gotIP6 != isIP6 {
		return false
	}
	rv, rvOK := vppNumberField(e, vppFieldRetval)
	if !rvOK {
		return false
	}
	return rv == 0
}

func vppIsSetTableOK(e plugin16VPPEntry, swIdx, vrfID int, isIP6 bool) bool {
	if e.Message != vppMsgSetTable {
		return false
	}
	gotSw, swOK := vppNumberField(e, vppFieldSwIfIndex)
	if !swOK {
		return false
	}
	if swIdx > 0 && gotSw != swIdx {
		return false
	}
	gotVRF, vrfOK := vppNumberField(e, vppFieldVRFID)
	if !vrfOK {
		return false
	}
	if gotVRF != vrfID {
		return false
	}
	gotIP6, ip6OK := vppBoolField(e, vppFieldIsIPv6)
	if !ip6OK {
		return false
	}
	if gotIP6 != isIP6 {
		return false
	}
	rv, rvOK := vppNumberField(e, vppFieldRetval)
	if !rvOK {
		return false
	}
	return rv == 0
}

func vppIsAddrDelta(e plugin16VPPEntry, swIdx int, isAdd bool) bool {
	if e.Message != vppMsgAddDelAddr {
		return false
	}
	gotSw, swOK := vppNumberField(e, vppFieldSwIfIndex)
	if !swOK {
		return false
	}
	if gotSw != swIdx {
		return false
	}
	gotAdd, addOK := vppBoolField(e, vppFieldIsAdd)
	if !addOK {
		return false
	}
	if gotAdd != isAdd {
		return false
	}
	rv, rvOK := vppNumberField(e, vppFieldRetval)
	if !rvOK {
		return false
	}
	return rv == 0
}

func vppIsRoutePrefixTable(e plugin16VPPEntry, prefix string, tableID int, isAdd bool) bool {
	if e.Message != vppMsgIPRouteAddDelV2 {
		return false
	}
	gotAdd, addOK := vppBoolField(e, vppFieldIsAdd)
	if !addOK {
		return false
	}
	if gotAdd != isAdd {
		return false
	}
	gotTable, tableOK := vppNumberField(e, vppFieldTableID)
	if !tableOK {
		return false
	}
	if gotTable != tableID {
		return false
	}
	gotPrefix, _ := e.Fields[vppFieldPrefix].(string)
	return gotPrefix == prefix
}

func vppAssertNoSetTableErrors(entries []plugin16VPPEntry) error {
	for i := range entries {
		e := entries[i]
		if e.Message != vppMsgSetTable {
			continue
		}
		rv, ok := vppNumberField(e, vppFieldRetval)
		if !ok {
			continue
		}
		if rv != 0 {
			return fmt.Errorf("unexpected sw_interface_set_table error retval=%d at entry %d (%v)", rv, i, e.Fields)
		}
	}
	return nil
}

func vppAssertNoAddressErrors(entries []plugin16VPPEntry) error {
	for i := range entries {
		e := entries[i]
		if e.Message != vppMsgAddDelAddr {
			continue
		}
		rv, ok := vppNumberField(e, vppFieldRetval)
		if !ok {
			continue
		}
		if rv != 0 {
			return fmt.Errorf("unexpected sw_interface_add_del_address error retval=%d at entry %d (%v)", rv, i, e.Fields)
		}
	}
	return nil
}

func vppAssertBindBeforeAddr(entries []plugin16VPPEntry, swIdx, vrfID int, isIP6 bool, label string) error {
	bindPos := vppFindEntryIndex(entries, 0, func(e plugin16VPPEntry) bool {
		return vppIsSetTableOK(e, swIdx, vrfID, isIP6)
	})
	if bindPos < 0 {
		return fmt.Errorf("%s: missing sw_interface_set_table sw=%d vrf=%d ip6=%v", label, swIdx, vrfID, isIP6)
	}
	addrPos := vppFindEntryIndex(entries, 0, func(e plugin16VPPEntry) bool {
		return vppIsAddrDelta(e, swIdx, true)
	})
	if addrPos < 0 {
		return fmt.Errorf("%s: missing sw_interface_add_del_address sw=%d", label, swIdx)
	}
	if bindPos > addrPos {
		return fmt.Errorf("%s: sw_interface_set_table (%d) must precede addresses (%d) for sw=%d", label, bindPos, addrPos, swIdx)
	}
	return nil
}

func vppAssertTableBeforeBind(entries []plugin16VPPEntry, swIdx, tableID int, isIP6 bool, label string) error {
	tblPos := vppFindEntryIndex(entries, 0, func(e plugin16VPPEntry) bool {
		return vppIsTableAddDel(e, tableID, isIP6, true)
	})
	if tblPos < 0 {
		return fmt.Errorf("%s: missing ip_table_add_del table=%d ip6=%v", label, tableID, isIP6)
	}
	bindPos := vppFindEntryIndex(entries, 0, func(e plugin16VPPEntry) bool {
		return vppIsSetTableOK(e, swIdx, tableID, isIP6)
	})
	if bindPos < 0 {
		return fmt.Errorf("%s: missing sw_interface_set_table sw=%d table=%d ip6=%v", label, swIdx, tableID, isIP6)
	}
	if tblPos > bindPos {
		return fmt.Errorf("%s: ip_table_add_del (%d) must precede sw_interface_set_table (%d) for table=%d", label, tblPos, bindPos, tableID)
	}
	return nil
}

func vppAssertFieldZero(entry plugin16VPPEntry, field, label string) error {
	got, ok := vppNumberField(entry, field)
	if !ok {
		return fmt.Errorf("%s: missing numeric field %s in %v", label, field, entry.Fields)
	}
	if got != 0 {
		return fmt.Errorf("%s: %s=%d, want 0", label, field, got)
	}
	return nil
}

func vppPipeIndices(e plugin16VPPEntry) (int, int, int, bool) {
	if e.Message != vppMsgPipeCreate {
		return 0, 0, 0, false
	}
	parentIdx, ok := vppNumberField(e, vppFieldSwIfIndex)
	if !ok {
		return 0, 0, 0, false
	}
	if parentIdx <= 0 {
		return 0, 0, 0, false
	}
	ends, ok := e.Fields[vppFieldPipeSwIfIdx].([]any)
	if !ok {
		return 0, 0, 0, false
	}
	if len(ends) != 2 {
		return 0, 0, 0, false
	}
	end0f, ok0 := ends[0].(float64)
	if !ok0 {
		return 0, 0, 0, false
	}
	end1f, ok1 := ends[1].(float64)
	if !ok1 {
		return 0, 0, 0, false
	}
	return parentIdx, int(end0f), int(end1f), true
}

func vppVRFSSHStartEnv(dir string) map[string]string {
	return map[string]string{
		envConfigDir:         dir,
		vppEnvXDGDataHome:    dir,
		envLogVPP:            logLevelInfo,
		envLogInterface:      logLevelInfo,
		envLogBGP:            logLevelWarn,
		envSSHPasswordDotted: valueTestPassword,
		envSSHUsername:       vppBatchingAdminUser,
	}
}

func vppPollSSHContains(ctx context.Context, cliEnv []string, cmd string, wants, rejects []string) error {
	var lastOut string
	ok := Poll(ctx, WaitAttempts(20, vppStubIfacePollDelay, 120), vppStubIfacePollDelay, func() bool {
		code, stdout, stderr, runErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", cmd)
		if runErr != nil {
			lastOut = runErr.Error()
			return false
		}
		if code != 0 {
			var tb textbuf.Buffer
			lastOut = tb.Str("exit=").Int(int64(code)).Str(" stdout=").Str(stdout).Str(" stderr=").Str(stderr).String()
			return false
		}
		lastOut = stdout
		for _, want := range wants {
			if !strings.Contains(stdout, want) {
				return false
			}
		}
		for _, reject := range rejects {
			if strings.Contains(stdout, reject) {
				return false
			}
		}
		return true
	})
	if !ok {
		return fmt.Errorf("cli command %q did not match expected output (wants=%v rejects=%v): %s", cmd, wants, rejects, lastOut)
	}
	return nil
}

// vppVRFStubEnslaveDriver verifies VPP IPv4+IPv6 table creation precedes
// sw_interface_set_table, binding precedes address assignment, and `show
// network instance` commands query VPP state.
func vppVRFStubEnslaveDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vpp/vpp-vrf-enslave <ssh-port>, got %d args", len(args))
	}
	sshPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[0], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-vrf-enslave-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 90, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	cliEnv, err := vppInitSSHCLI(ctx, dir, sshPort)
	if err != nil {
		return err
	}

	body := `interface {
	backend vpp;
	dummy lo0 {
		unit 0 {
			ipv4 {
				address [ 10.10.1.1/24 ];
			}
			ipv6 {
				address [ 2001:db8:1::1/64 ];
			}
		}
	}
	dummy lo1 {
		unit 0 {
			ipv4 {
				address [ 10.20.1.1/24 ];
			}
		}
	}
}

network {
	instance red {
		table 1001;
		interface [ lo0 ];
	}
	instance blue {
		table 1002;
		interface [ lo1 ];
	}
}
`
	ze, err := startVPPZe(ctx, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, body), vppBundleZeEnv(bundle, vppVRFSSHStartEnv(dir)))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}

	redBind, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "sw_interface_set_table vrf=1001", func(e plugin16VPPEntry) bool {
		return vppIsSetTableOK(e, 0, 1001, false)
	})
	if err != nil {
		return err
	}
	blueBind, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "sw_interface_set_table vrf=1002", func(e plugin16VPPEntry) bool {
		return vppIsSetTableOK(e, 0, 1002, false)
	})
	if err != nil {
		return err
	}
	redIdx, _ := vppNumberField(redBind, vppFieldSwIfIndex)
	blueIdx, _ := vppNumberField(blueBind, vppFieldSwIfIndex)
	if redIdx <= 0 {
		return fmt.Errorf("expected positive sw_if_index for red lo0: got %d", redIdx)
	}
	if blueIdx <= 0 {
		return fmt.Errorf("expected positive sw_if_index for blue lo1: got %d", blueIdx)
	}
	if redIdx == blueIdx {
		return fmt.Errorf("expected distinct sw_if_index for red (%d) and blue (%d)", redIdx, blueIdx)
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "sw_interface_set_table v6 vrf=1001", func(e plugin16VPPEntry) bool {
		return vppIsSetTableOK(e, redIdx, 1001, true)
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "sw_interface_add_del_address red", func(e plugin16VPPEntry) bool {
		return vppIsAddrDelta(e, redIdx, true)
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "sw_interface_add_del_address blue", func(e plugin16VPPEntry) bool {
		return vppIsAddrDelta(e, blueIdx, true)
	}); err != nil {
		return err
	}

	entries, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	if err := vppAssertNoSetTableErrors(entries); err != nil {
		return err
	}
	for _, check := range []struct {
		swIdx   int
		tableID int
		isIP6   bool
		label   string
	}{
		{redIdx, 1001, false, "red-v4"},
		{redIdx, 1001, true, "red-v6"},
		{blueIdx, 1002, false, "blue-v4"},
		{blueIdx, 1002, true, "blue-v6"},
	} {
		if err := vppAssertTableBeforeBind(entries, check.swIdx, check.tableID, check.isIP6, check.label); err != nil {
			return err
		}
		if err := vppAssertBindBeforeAddr(entries, check.swIdx, check.tableID, check.isIP6, check.label); err != nil {
			return err
		}
	}

	if err := vppPollSSHContains(ctx, cliEnv, "show network instance | json compact",
		[]string{vrfJSONNameRed, `"table-id":1001`, vrfJSONNameBlue, `"table-id":1002`, `"state":"active"`},
		nil); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show network instance red | json compact",
		[]string{vrfJSONNameRed, `"table-id":1001`, `"lo0"`},
		[]string{vrfJSONNameBlue, `"lo1"`}); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show network instance | limit table 1002 | json compact",
		[]string{vrfJSONNameBlue, `"table-id":1002`, `"lo1"`},
		[]string{vrfJSONNameRed}); err != nil {
		return err
	}

	beforeRouteDump, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	routeDumpOffset := len(beforeRouteDump)
	if err := vppPollSSHContains(ctx, cliEnv, "show network instance red route | json compact",
		[]string{"["},
		nil); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, routeDumpOffset, 10, 60, "ip_route_v2_dump table_id=1001", func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgIPRouteV2Dump {
			return false
		}
		tid, ok := vppNumberField(e, vppFieldTableID)
		return ok && tid == 1001
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VPP VRF table creation, ordered binding before addressing, show network instance CLI queries, and ip_route_v2_dump verified with zero unhandled")
	return nil
}

// vppVRFStubRebindDriver exercises live address-preserving rebinding across
// default -> red (1001) -> blue (1002) -> default, restart adoption, and
// ordered teardown on loopback and WireGuard interfaces.
func vppVRFStubRebindDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: vpp/vpp-vrf-rebind, got %d args", len(args))
	}
	dir, socket, log, err := vppWorkPaths("vpp-vrf-rebind-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 120, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	makeConfig := func(netBlock string) string {
		var body textbuf.Buffer
		body.Str("interface {\n\tbackend vpp;\n\tdummy lo0 {\n\t\tunit 0 {\n\t\t\tipv4 {\n\t\t\t\taddress [ 10.10.1.1/24 ];\n\t\t\t}\n\t\t\tipv6 {\n\t\t\t\taddress [ 2001:db8:1::1/64 ];\n\t\t\t}\n\t\t}\n\t}\n")
		body.Str("\twireguard wg0 {\n\t\tsource-address 10.10.1.1;\n\t\tlisten-port 51820;\n\t\tprivate-key ").
			Quoted(vppStubWGPrivateKey).Str(";\n\t\tpeer p1 {\n\t\t\tpublic-key ").
			Quoted(vppStubWGPeerPublicKey).Str(";\n\t\t\tendpoint {\n\t\t\t\tip 192.0.2.2;\n\t\t\t\tport 51820;\n\t\t\t}\n\t\t\tallowed-ips [ 10.50.0.2/32 ];\n\t\t}\n\t\tunit 0 {\n\t\t\tipv4 {\n\t\t\t\taddress [ 10.50.0.1/30 ];\n\t\t\t}\n\t\t}\n\t}\n}\n").
			Str(netBlock)
		return vppIfaceBaseConfig(socket, vppIfaceConfigOpts{wireguardPlugin: true}, body.String())
	}

	cfgDefault := makeConfig("")
	cfgRed := makeConfig("\nnetwork {\n\tinstance red {\n\t\ttable 1001;\n\t\tinterface [ lo0 wg0 ];\n\t}\n}\n")
	cfgBlue := makeConfig("\nnetwork {\n\tinstance red {\n\t\ttable 1001;\n\t}\n\tinstance blue {\n\t\ttable 1002;\n\t\tinterface [ lo0 wg0 ];\n\t}\n}\n")
	cfgBackDefault := makeConfig("\nnetwork {\n\tinstance red {\n\t\ttable 1001;\n\t}\n\tinstance blue {\n\t\ttable 1002;\n\t}\n}\n")
	cfgTeardown := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{wireguardPlugin: true}, `interface {
	backend vpp;
	dummy lo0 {
		unit 0 {
			ipv4 {
				address [ 10.10.1.1/24 ];
			}
		}
	}
}
`)

	ze, err := startVPPZe(ctx, cfgDefault, vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:    dir,
		envLogVPP:       logLevelInfo,
		envLogInterface: logLevelInfo,
		envLogBGP:       logLevelWarn,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}
	loEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgCreateLoop, func(e plugin16VPPEntry) bool {
		idx, ok := vppNumberField(e, vppFieldSwIfIndex)
		return e.Message == vppMsgCreateLoop && ok && idx > 0
	})
	if err != nil {
		return err
	}
	wgEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgWGCreate, func(e plugin16VPPEntry) bool {
		idx, ok := vppNumberField(e, vppFieldSwIfIndex)
		return e.Message == vppMsgWGCreate && ok && idx > 0
	})
	if err != nil {
		return err
	}
	loIdx, _ := vppNumberField(loEntry, vppFieldSwIfIndex)
	wgIdx, _ := vppNumberField(wgEntry, vppFieldSwIfIndex)

	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "wg peer route table=0", func(e plugin16VPPEntry) bool {
		return vppIsRoutePrefixTable(e, "10.50.0.2/32", 0, true)
	}); err != nil {
		return err
	}

	assertRebindStep := func(offset, targetVRF int, name string) (int, error) {
		for _, swIdx := range []int{loIdx, wgIdx} {
			curIdx := swIdx
			if _, err := vppWaitEntryAfter(ctx, log, offset, 20, 120, name+" set_table", func(e plugin16VPPEntry) bool {
				return vppIsSetTableOK(e, curIdx, targetVRF, false)
			}); err != nil {
				return 0, err
			}
			if _, err := vppWaitEntryAfter(ctx, log, offset, 20, 120, name+" addr restore", func(plugin16VPPEntry) bool {
				entries, readErr := plugin16ReadVPPLog(log)
				if readErr != nil {
					return false
				}
				setPos := vppFindEntryIndex(entries, offset, func(x plugin16VPPEntry) bool {
					return vppIsSetTableOK(x, curIdx, targetVRF, false)
				})
				if setPos < 0 {
					return false
				}
				return vppFindEntryIndex(entries, setPos+1, func(x plugin16VPPEntry) bool {
					return vppIsAddrDelta(x, curIdx, true)
				}) >= 0
			}); err != nil {
				return 0, err
			}
		}
		if _, err := vppWaitEntryAfter(ctx, log, offset, 20, 120, name+" wg route", func(e plugin16VPPEntry) bool {
			return vppIsRoutePrefixTable(e, "10.50.0.2/32", targetVRF, true)
		}); err != nil {
			return 0, err
		}

		entries, err := plugin16ReadVPPLog(log)
		if err != nil {
			return 0, err
		}
		for _, swIdx := range []int{loIdx, wgIdx} {
			delPos := vppFindEntryIndex(entries, offset, func(e plugin16VPPEntry) bool {
				return vppIsAddrDelta(e, swIdx, false)
			})
			if delPos < 0 {
				return 0, fmt.Errorf("%s sw=%d missing address strip before set_table", name, swIdx)
			}
			setPos := vppFindEntryIndex(entries, offset, func(e plugin16VPPEntry) bool {
				return vppIsSetTableOK(e, swIdx, targetVRF, false)
			})
			if setPos < 0 {
				return 0, fmt.Errorf("%s sw=%d missing sw_interface_set_table", name, swIdx)
			}
			addPos := vppFindEntryIndex(entries, setPos+1, func(e plugin16VPPEntry) bool {
				return vppIsAddrDelta(e, swIdx, true)
			})
			if addPos < 0 {
				return 0, fmt.Errorf("%s sw=%d missing address restore after set_table", name, swIdx)
			}
			if delPos > setPos {
				return 0, fmt.Errorf("%s sw=%d address strip (%d) must precede set_table (%d)", name, swIdx, delPos, setPos)
			}
		}
		return len(entries), nil
	}

	beforeRed, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	if err := vppReloadConfig(ctx, ze, dir, cfgRed, false); err != nil {
		return err
	}
	nextOff, err := assertRebindStep(len(beforeRed), 1001, "default->red")
	if err != nil {
		return err
	}

	if err := vppReloadConfig(ctx, ze, dir, cfgBlue, false); err != nil {
		return err
	}
	nextOff, err = assertRebindStep(nextOff, 1002, "red->blue")
	if err != nil {
		return err
	}

	if err := vppReloadConfig(ctx, ze, dir, cfgBackDefault, false); err != nil {
		return err
	}
	nextOff, err = assertRebindStep(nextOff, 0, "blue->default")
	if err != nil {
		return err
	}

	if err := vppReloadConfig(ctx, ze, dir, cfgRed, false); err != nil {
		return err
	}
	if _, err := assertRebindStep(nextOff, 1001, "default->red-pre-restart"); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, nextOff, 20, 120, "ip_table_add_del del 1002", func(e plugin16VPPEntry) bool {
		return vppIsTableAddDel(e, 1002, false, false)
	}); err != nil {
		return err
	}
	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	firstEntries, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	if err := vppAssertNoSetTableErrors(firstEntries); err != nil {
		return err
	}
	if err := vppAssertNoAddressErrors(firstEntries); err != nil {
		return err
	}

	log2 := filepath.Join(dir, "vpp-requests-2.jsonl")
	if err := bundle.setLogAndArgs(log2); err != nil {
		return err
	}
	ze2, err := startVPPZe(ctx, cfgRed, vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:    dir,
		envLogVPP:       logLevelInfo,
		envLogInterface: logLevelInfo,
		envLogBGP:       logLevelWarn,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze2, 3*time.Second)
	if err := vppWaitConnected(ctx, ze2, log2); err != nil {
		return err
	}
	for _, msg := range []string{vppMsgIPTableDump, vppMsgGetTable} {
		target := msg
		if _, err := vppWaitEntryAfter(ctx, log2, 0, 20, 120, "restart "+target, func(e plugin16VPPEntry) bool {
			return e.Message == target
		}); err != nil {
			return err
		}
	}
	wgEntry2, err := vppWaitEntryAfter(ctx, log2, 0, 20, 120, "restart "+vppMsgWGCreate, func(e plugin16VPPEntry) bool {
		idx, ok := vppNumberField(e, vppFieldSwIfIndex)
		return e.Message == vppMsgWGCreate && ok && idx > 0
	})
	if err != nil {
		return err
	}
	wgIdx2, _ := vppNumberField(wgEntry2, vppFieldSwIfIndex)

	beforeTeardown, err := plugin16ReadVPPLog(log2)
	if err != nil {
		return err
	}
	teardownOff := len(beforeTeardown)
	if err := vppReloadConfig(ctx, ze2, dir, cfgTeardown, false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log2, teardownOff, 20, 120, vppMsgWGDelete, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgWGDelete
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log2, teardownOff, 20, 120, "ip_table_add_del del 1001", func(e plugin16VPPEntry) bool {
		return vppIsTableAddDel(e, 1001, false, false)
	}); err != nil {
		return err
	}

	allEntries, err := plugin16ReadVPPLog(log2)
	if err != nil {
		return err
	}
	if err := vppAssertNoSetTableErrors(allEntries); err != nil {
		return err
	}
	if err := vppAssertNoAddressErrors(allEntries); err != nil {
		return err
	}
	detachPos := vppFindEntryIndex(allEntries, teardownOff, func(e plugin16VPPEntry) bool {
		return vppIsSetTableOK(e, wgIdx2, 0, false)
	})
	if detachPos < 0 {
		return fmt.Errorf("teardown missing sw_interface_set_table wg0->0 before table 1001 delete")
	}
	wgDelPos := vppFindEntryIndex(allEntries, teardownOff, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgWGDelete
	})
	if wgDelPos < 0 {
		return fmt.Errorf("teardown missing %s", vppMsgWGDelete)
	}
	tbl1001DelPos := vppFindEntryIndex(allEntries, teardownOff, func(e plugin16VPPEntry) bool {
		return vppIsTableAddDel(e, 1001, false, false)
	})
	if tbl1001DelPos < 0 {
		return fmt.Errorf("teardown missing ip_table_add_del del 1001")
	}
	if detachPos > tbl1001DelPos {
		return fmt.Errorf("wg detach (%d) must precede table 1001 delete (%d)", detachPos, tbl1001DelPos)
	}
	if badZero := vppFindEntryIndex(allEntries, 0, func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgIPTableAddDel {
			return false
		}
		isAdd, addOK := vppBoolField(e, vppFieldIsAdd)
		if !addOK {
			return false
		}
		if isAdd {
			return false
		}
		tid, idOK := vppNumberField(e, vppFieldTableID)
		return idOK && tid == 0
	}); badZero >= 0 {
		return fmt.Errorf("unexpected deletion attempt on main table 0 at log entry %d", badZero)
	}

	stopFixtureProcess(ze2, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log2); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VPP live VRF rebinds without -114, WG peer route table moves, restart adoption, and ordered teardown verified with zero unhandled")
	return nil
}

// vppVRFStubWireguardDriver verifies tunnel and WireGuard overlay interfaces
// enter VRF 1001 while their underlay encap/endpoint tables stay in main (0).
func vppVRFStubWireguardDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: vpp/vpp-vrf-wireguard, got %d args", len(args))
	}
	dir, socket, log, err := vppWorkPaths("vpp-vrf-wireguard-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 90, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	var body textbuf.Buffer
	body.Str(`interface {
	backend vpp;
	dummy lo0 {
		unit 0 {
			ipv4 {
				address [ 10.30.0.1/24 ];
			}
		}
	}
	wireguard wg0 {
		source-address 10.30.0.1;
		listen-port 51820;
		private-key `).Quoted(vppStubWGPrivateKey).Str(`;
		peer p1 {
			public-key `).Quoted(vppStubWGPeerPublicKey).Str(`;
			endpoint {
				ip 10.30.0.2;
				port 51820;
			}
			allowed-ips [ 10.50.0.2/32 ];
		}
		unit 0 {
			ipv4 {
				address [ 10.50.0.1/30 ];
			}
		}
	}
	tunnel gre0 {
		encapsulation {
			gre {
				local { ip 10.30.0.1; }
				remote { ip 10.30.0.2; }
			}
		}
		unit 0 {
			ipv4 {
				address [ 10.31.0.1/30 ];
			}
		}
	}
	tunnel ipip0 {
		encapsulation {
			ipip {
				local { ip 10.30.0.1; }
				remote { ip 10.30.0.3; }
			}
		}
		unit 0 {
			ipv4 {
				address [ 10.32.0.1/30 ];
			}
		}
	}
	tunnel vxlan0 {
		encapsulation {
			vxlan {
				local { ip 10.30.0.1; }
				remote { ip 10.30.0.4; }
				vni 100;
			}
		}
		unit 0 {
			ipv4 {
				address [ 10.33.0.1/30 ];
			}
		}
	}
}

network {
	instance red {
		table 1001;
		interface [ wg0 gre0 ipip0 vxlan0 ];
	}
}
`)

	ze, err := startVPPZe(ctx, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{wireguardPlugin: true}, body.String()), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:    dir,
		envLogVPP:       logLevelInfo,
		envLogInterface: logLevelInfo,
		envLogBGP:       logLevelWarn,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}

	wgPeerEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgWGPeerAdd, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgWGPeerAdd
	})
	if err != nil {
		return err
	}
	greEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgGREAddDel, func(e plugin16VPPEntry) bool {
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		return e.Message == vppMsgGREAddDel && ok && isAdd
	})
	if err != nil {
		return err
	}
	ipipEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgIPIPAdd, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgIPIPAdd
	})
	if err != nil {
		return err
	}
	vxlanEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgVXLANAddDel, func(e plugin16VPPEntry) bool {
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		return e.Message == vppMsgVXLANAddDel && ok && isAdd
	})
	if err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "wg peer route table=1001", func(e plugin16VPPEntry) bool {
		return vppIsRoutePrefixTable(e, "10.50.0.2/32", 1001, true)
	}); err != nil {
		return err
	}

	if err := vppAssertFieldZero(wgPeerEntry, vppFieldTableID, vppMsgWGPeerAdd); err != nil {
		return err
	}
	if err := vppAssertFieldZero(greEntry, vppFieldOuterTableID, vppMsgGREAddDel); err != nil {
		return err
	}
	if err := vppAssertFieldZero(ipipEntry, vppFieldTableID, vppMsgIPIPAdd); err != nil {
		return err
	}
	if err := vppAssertFieldZero(vxlanEntry, vppFieldEncapVrfID, vppMsgVXLANAddDel); err != nil {
		return err
	}

	wgIdx, _ := vppNumberField(wgPeerEntry, vppFieldSwIfIndex)
	greIdx, _ := vppNumberField(greEntry, vppFieldSwIfIndex)
	ipipIdx, _ := vppNumberField(ipipEntry, vppFieldSwIfIndex)
	vxlanIdx, _ := vppNumberField(vxlanEntry, vppFieldSwIfIndex)
	for _, swIdx := range []int{wgIdx, greIdx, ipipIdx, vxlanIdx} {
		target := swIdx
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "overlay sw_interface_set_table vrf=1001", func(e plugin16VPPEntry) bool {
			return vppIsSetTableOK(e, target, 1001, false)
		}); err != nil {
			return err
		}
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "overlay sw_interface_add_del_address", func(e plugin16VPPEntry) bool {
			return vppIsAddrDelta(e, target, true)
		}); err != nil {
			return err
		}
	}

	entries, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	if err := vppAssertNoSetTableErrors(entries); err != nil {
		return err
	}
	for _, swIdx := range []int{wgIdx, greIdx, ipipIdx, vxlanIdx} {
		if err := vppAssertBindBeforeAddr(entries, swIdx, 1001, false, "overlay"); err != nil {
			return err
		}
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VPP overlay VRF 1001 binding, underlay MainTableID(0) separation (WG/GRE/IPIP/VXLAN), and WG peer route VRF 1001 verified with zero unhandled")
	return nil
}

// vppVRFStubPipeDriver verifies VPP pipe cross-connect creation, per-port
// VRF 1001/1002 binding, daemon restart pipe_dump adoption without duplicate
// pipe_create, and atomic pipe_delete removal on reload.
func vppVRFStubPipeDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vpp/vpp-vrf-pipe <ssh-port>, got %d args", len(args))
	}
	sshPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[0], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-vrf-pipe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 90, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	cliEnv, err := vppInitSSHCLI(ctx, dir, sshPort)
	if err != nil {
		return err
	}

	pipeBody := `interface {
	backend vpp;
	cross-connect xc0 {
		port xc-a {
			unit 0 {
				ipv4 {
					address [ 10.254.0.1/30 ];
				}
			}
		}
		port xc-b {
			unit 0 {
				ipv4 {
					address [ 10.254.0.2/30 ];
				}
			}
		}
	}
}

network {
	instance red {
		table 1001;
		interface [ xc-a ];
	}
	instance blue {
		table 1002;
		interface [ xc-b ];
	}
}
`
	cfgWithPipe := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, pipeBody)
	cfgWithoutPipe := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, `interface {
	backend vpp;
}
`)

	ze, err := startVPPZe(ctx, cfgWithPipe, vppBundleZeEnv(bundle, vppVRFSSHStartEnv(dir)))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}
	pipeEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgPipeCreate, func(e plugin16VPPEntry) bool {
		_, _, _, ok := vppPipeIndices(e)
		return ok
	})
	if err != nil {
		return err
	}
	parentIdx, end0Idx, end1Idx, ok := vppPipeIndices(pipeEntry)
	if !ok {
		return fmt.Errorf("pipe_create did not record parent/end indices: %v", pipeEntry.Fields)
	}

	for _, pair := range []struct {
		idx int
		vrf int
	}{
		{end0Idx, 1001},
		{end1Idx, 1002},
	} {
		cur := pair
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "pipe end sw_interface_set_table", func(e plugin16VPPEntry) bool {
			return vppIsSetTableOK(e, cur.idx, cur.vrf, false)
		}); err != nil {
			return err
		}
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "pipe end sw_interface_add_del_address", func(e plugin16VPPEntry) bool {
			return vppIsAddrDelta(e, cur.idx, true)
		}); err != nil {
			return err
		}
	}

	entries, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	if err := vppAssertNoSetTableErrors(entries); err != nil {
		return err
	}
	for _, pair := range []struct {
		idx int
		vrf int
	}{
		{end0Idx, 1001},
		{end1Idx, 1002},
	} {
		if err := vppAssertBindBeforeAddr(entries, pair.idx, pair.vrf, false, "pipe"); err != nil {
			return err
		}
	}

	if err := vppPollSSHContains(ctx, cliEnv, "show network instance | json compact",
		[]string{vrfJSONNameRed, `"xc-a"`, vrfJSONNameBlue, `"xc-b"`},
		nil); err != nil {
		return err
	}

	// Restart ze with a rotated stub log -> verify pipe_dump runs and xc0 creates once without duplicates.
	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	_ = parentIdx

	log2 := filepath.Join(dir, "vpp-requests-2.jsonl")
	if err := bundle.setLogAndArgs(log2); err != nil {
		return err
	}
	ze2, err := startVPPZe(ctx, cfgWithPipe, vppBundleZeEnv(bundle, vppVRFSSHStartEnv(dir)))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze2, 3*time.Second)
	if err := vppWaitConnected(ctx, ze2, log2); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log2, 0, 20, 120, vppMsgPipeDump, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgPipeDump
	}); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show network instance | json compact",
		[]string{vrfJSONNameRed, `"xc-a"`, vrfJSONNameBlue, `"xc-b"`},
		nil); err != nil {
		return err
	}
	afterRestart, err := plugin16ReadVPPLog(log2)
	if err != nil {
		return err
	}
	pipeCreates := 0
	parentIdx2 := 0
	for _, e := range afterRestart {
		if pIdx, _, _, ok := vppPipeIndices(e); ok {
			pipeCreates++
			parentIdx2 = pIdx
		}
	}
	if pipeCreates != 1 {
		return fmt.Errorf("expected 1 pipe_create after ze restart, got %d", pipeCreates)
	}

	// Reload removing cross-connect xc0 -> verify atomic pipe_delete.
	delOff := len(afterRestart)
	if err := vppReloadConfig(ctx, ze2, dir, cfgWithoutPipe, false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log2, delOff, 20, 120, vppMsgPipeDelete, func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgPipeDelete {
			return false
		}
		idx, ok := vppNumberField(e, vppFieldSwIfIndex)
		return ok && idx == parentIdx2
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze2, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log2); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VPP pipe cross-connect creation, per-port VRF 1001/1002 binding, restart pipe_dump adoption, and atomic pipe_delete verified with zero unhandled")
	return nil
}

// vppVRFStubCCVLANDriver verifies VPP per-VLAN pipe cross-connect creation
// (UserInstance >= 1), per-VLAN VRF 1001..1004 table binding before addresses,
// CLI vlan/vlan-id reporting, restart pipe_dump adoption without duplicate
// pipe_create, and atomic child-then-base pipe_delete on teardown.
func vppVRFStubCCVLANDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vpp/vpp-cc-vlan <ssh-port>, got %d args", len(args))
	}
	sshPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[0], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-cc-vlan-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 90, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	cliEnv, err := vppInitSSHCLI(ctx, dir, sshPort)
	if err != nil {
		return err
	}

	ccVLANBody := `interface {
	backend vpp;
	cross-connect xc0 {
		port xc-a {
			unit 10 {
				vlan-id 10;
				ipv4 {
					address [ 10.10.0.1/30 ];
				}
			}
			unit 20 {
				vlan-id 20;
				ipv4 {
					address [ 10.20.0.1/30 ];
				}
			}
		}
		port xc-b {
			unit 10 {
				vlan-id 10;
				ipv4 {
					address [ 10.10.0.2/30 ];
				}
			}
			unit 20 {
				vlan-id 20;
				ipv4 {
					address [ 10.20.0.2/30 ];
				}
			}
		}
	}
}

network {
	instance red-10 {
		table 1001;
		interface [ xc-a.10 ];
	}
	instance blue-10 {
		table 1002;
		interface [ xc-b.10 ];
	}
	instance red-20 {
		table 1003;
		interface [ xc-a.20 ];
	}
	instance blue-20 {
		table 1004;
		interface [ xc-b.20 ];
	}
}
`
	cfgWithCCVLAN := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, ccVLANBody)
	cfgWithoutCCVLAN := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, `interface {
	backend vpp;
}
`)

	ze, err := startVPPZe(ctx, cfgWithCCVLAN, vppBundleZeEnv(bundle, vppVRFSSHStartEnv(dir)))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}

	// Expect three pipe_create RPCs: base xc0 + VLAN 10 + VLAN 20, all with user_instance >= 1.
	type createdPipe struct {
		parent int
		end0   int
		end1   int
	}
	var created []createdPipe
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		entries, rErr := plugin16ReadVPPLog(log)
		if rErr != nil {
			return rErr
		}
		created = created[:0]
		for _, e := range entries {
			if pIdx, e0, e1, ok := vppPipeIndices(e); ok {
				inst, hasInst := vppNumberField(e, "user_instance")
				if !hasInst {
					return fmt.Errorf("pipe_create missing user_instance field: %v", e.Fields)
				}
				if inst < 1 {
					return fmt.Errorf("pipe_create used invalid user_instance %v (want >= 1)", e.Fields["user_instance"])
				}
				created = append(created, createdPipe{parent: pIdx, end0: e0, end1: e1})
			}
		}
		if len(created) >= 3 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(120 * time.Millisecond):
		}
	}
	if len(created) != 3 {
		return fmt.Errorf("expected 3 pipe_create calls (base + VLAN 10 + VLAN 20), got %d", len(created))
	}

	// Resolve each VLAN end's sw_if_index from its active Ze tag instead of assuming
	// pipe_create order (unit config map iteration order is unspecified), then verify
	// all 4 ends belong to created[1]/created[2] and bind VRFs 1001..1004 before addresses.
	waitTagIdx := func(tag string) (int, error) {
		entry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "cc-vlan tag "+tag, func(e plugin16VPPEntry) bool {
			if e.Message != "sw_interface_tag_add_del" {
				return false
			}
			isAdd, addOK := vppBoolField(e, vppFieldIsAdd)
			if !addOK {
				return false
			}
			if !isAdd {
				return false
			}
			gotTag, _ := e.Fields["tag"].(string)
			return gotTag == tag
		})
		if err != nil {
			return 0, err
		}
		idx, ok := vppNumberField(entry, vppFieldSwIfIndex)
		if !ok {
			return 0, fmt.Errorf("sw_interface_tag_add_del missing sw_if_index for %q: %v", tag, entry.Fields)
		}
		return idx, nil
	}
	xcA10, err := waitTagIdx("ze:xc-a.10")
	if err != nil {
		return err
	}
	xcB10, err := waitTagIdx("ze:xc-b.10")
	if err != nil {
		return err
	}
	xcA20, err := waitTagIdx("ze:xc-a.20")
	if err != nil {
		return err
	}
	xcB20, err := waitTagIdx("ze:xc-b.20")
	if err != nil {
		return err
	}
	samePair := func(p createdPipe, a, b int) bool {
		return (p.end0 == a && p.end1 == b) || (p.end0 == b && p.end1 == a)
	}
	switch {
	case samePair(created[1], xcA10, xcB10) && samePair(created[2], xcA20, xcB20):
	case samePair(created[2], xcA10, xcB10) && samePair(created[1], xcA20, xcB20):
	default:
		return fmt.Errorf("unexpected VLAN pipe end assignment: created=%+v xc-a.10=%d xc-b.10=%d xc-a.20=%d xc-b.20=%d", created, xcA10, xcB10, xcA20, xcB20)
	}

	// Each per-VLAN pipe ends in 1001..1004; wait until all 4 VRFs have address installs.
	vlanEnds := []struct {
		idx int
		vrf int
	}{
		{xcA10, 1001},
		{xcB10, 1002},
		{xcA20, 1003},
		{xcB20, 1004},
	}
	for _, pair := range vlanEnds {
		cur := pair
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "cc-vlan sw_interface_set_table", func(e plugin16VPPEntry) bool {
			return vppIsSetTableOK(e, cur.idx, cur.vrf, false)
		}); err != nil {
			return err
		}
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "cc-vlan sw_interface_add_del_address", func(e plugin16VPPEntry) bool {
			return vppIsAddrDelta(e, cur.idx, true)
		}); err != nil {
			return err
		}
	}

	entries, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	if err := vppAssertNoSetTableErrors(entries); err != nil {
		return err
	}
	for _, pair := range vlanEnds {
		if err := vppAssertBindBeforeAddr(entries, pair.idx, pair.vrf, false, "cc-vlan"); err != nil {
			return err
		}
	}

	const (
		ccVLANRed10IfJSON  = `"xc-a.10"`
		ccVLANBlue10IfJSON = `"xc-b.10"`
		ccVLANRed20IfJSON  = `"xc-a.20"`
		ccVLANBlue20IfJSON = `"xc-b.20"`
	)
	if err := vppPollSSHContains(ctx, cliEnv, "show interface | json compact",
		[]string{ccVLANRed10IfJSON, ccVLANBlue10IfJSON, ccVLANRed20IfJSON, ccVLANBlue20IfJSON, `"type":"vlan"`, `"vlan-id":10`, `"vlan-id":20`},
		nil); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show network instance | json compact",
		[]string{`"red-10"`, ccVLANRed10IfJSON, `"blue-10"`, ccVLANBlue10IfJSON, `"red-20"`, ccVLANRed20IfJSON, `"blue-20"`, ccVLANBlue20IfJSON},
		nil); err != nil {
		return err
	}

	// Restart ze with a rotated stub log -> verify pipe_dump runs and zero duplicate pipe_create calls.
	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	_ = created

	log2 := filepath.Join(dir, "vpp-requests-2.jsonl")
	if err := bundle.setLogAndArgs(log2); err != nil {
		return err
	}
	ze2, err := startVPPZe(ctx, cfgWithCCVLAN, vppBundleZeEnv(bundle, vppVRFSSHStartEnv(dir)))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze2, 3*time.Second)
	if err := vppWaitConnected(ctx, ze2, log2); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log2, 0, 20, 120, vppMsgPipeDump, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgPipeDump
	}); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show interface | json compact",
		[]string{ccVLANRed10IfJSON, ccVLANBlue10IfJSON, ccVLANRed20IfJSON, ccVLANBlue20IfJSON, `"type":"vlan"`, `"vlan-id":10`, `"vlan-id":20`},
		nil); err != nil {
		return err
	}
	afterRestart, err := plugin16ReadVPPLog(log2)
	if err != nil {
		return err
	}
	var created2 []createdPipe
	for _, e := range afterRestart {
		if pIdx, e0, e1, ok := vppPipeIndices(e); ok {
			created2 = append(created2, createdPipe{parent: pIdx, end0: e0, end1: e1})
		}
	}
	if len(created2) != 3 {
		return fmt.Errorf("expected 3 pipe_create calls after ze restart, got %d", len(created2))
	}

	// Reload removing cross-connect xc0 -> verify atomic pipe_delete on all 3 pipe parents.
	delOff := len(afterRestart)
	if err := vppReloadConfig(ctx, ze2, dir, cfgWithoutCCVLAN, false); err != nil {
		return err
	}
	for _, pipeItem := range created2 {
		wantParent := pipeItem.parent
		if _, err := vppWaitEntryAfter(ctx, log2, delOff, 20, 120, vppMsgPipeDelete, func(e plugin16VPPEntry) bool {
			if e.Message != vppMsgPipeDelete {
				return false
			}
			idx, idxOK := vppNumberField(e, vppFieldSwIfIndex)
			return idxOK && idx == wantParent
		}); err != nil {
			return err
		}
	}

	stopFixtureProcess(ze2, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log2); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VPP cross-connect VLAN pipe_create (instance >= 1), per-VLAN VRF 1001..1004 binding, json vlan reporting, restart adoption, and atomic pipe_delete verified")
	return nil
}
