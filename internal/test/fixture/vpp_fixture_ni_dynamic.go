// Design: docs/architecture/testing/ci-format.md -- VPP dynamic network-instance lifecycle and NO_SUCH_FIB stub fixture
// Related: vpp_fixture_vrf.go -- shared VPP VRF stub helpers
// Related: register_vpp_stub_scenarios.go -- registers vpp/ni-vpp-dynamic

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
	vppDynamicDefaultPrefix = "10.90.0.0/24"
	vppDynamicRedPrefix     = "10.91.0.0/24"
	vppDynamicLoop1JSON     = "\"lo1\""
	vppDynamicActiveJSON    = "\"state\":\"active\""
	vppDynamicTable1001JSON = "\"table-id\":1001"
	vppDynamicRedTableID    = 1001
	vppDynamicRefusedField  = "refused"
	vppDynamicNoSuchFIBCode = -3
	vppDynamicNoSuchFIBLog  = "ignoring NO_SUCH_FIB on route withdrawal"
)

func vppIsRouteAddDelOK(e plugin16VPPEntry, prefix string, tableID int, isAdd bool) bool {
	if !vppIsRoutePrefixTable(e, prefix, tableID, isAdd) {
		return false
	}
	if refused, ok := vppBoolField(e, vppDynamicRefusedField); ok && refused {
		return false
	}
	if rv, ok := vppNumberField(e, vppFieldRetval); ok && rv != 0 {
		return false
	}
	return true
}

func vppDynamicConfig(socket string, sshPort int, withRed bool) string {
	var body textbuf.Buffer
	body.Str(`connected {
}

fib {
	vpp {
	}
}

interface {
	backend vpp;
	dummy lo0 {
		unit 0 {
			ipv4 {
				address [ 10.10.0.1/24 ];
			}
		}
	}
	dummy lo1 {
		unit 0 {
			ipv4 {
				address [ 10.20.0.1/24 ];
			}
		}
	}
}

static {
	table default {
		route 10.90.0.0/24 {
			next {
				hop 10.10.0.2 {
				}
			}
		}
	}
}
`)
	if withRed {
		body.Str(`
network {
	instance red {
		table 1001;
		interface [ lo1 ];
		static {
			route 10.91.0.0/24 {
				next {
					hop 10.20.0.2 {
					}
				}
			}
		}
	}
}
`)
	}
	return vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, body.String())
}

// vppVRFStubDynamicDriver verifies live VPP network-instance add, pre-teardown
// route withdrawal preceding DeleteInstanceTable (ip_table_add_del is_add=0),
// idempotent NO_SUCH_FIB route-withdrawal cleanup, and clean table 1001 reuse
// while leaving default table 0 routes undisturbed.
func vppVRFStubDynamicDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vpp/ni-vpp-dynamic <ssh-port>, got %d args", len(args))
	}
	sshPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[0], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-ni-dynamic-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	noSuchFIBFlag := filepath.Join(dir, "inject-no-such-fib.flag")
	injectRule := "ip_route_add_del_v2:retval=-3:after=0:while=" + noSuchFIBFlag
	stub, err := startStrictVPPStub(ctx, socket, log, 120, "--inject", injectRule)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(stub, 2*time.Second)

	cliEnv, err := vppInitSSHCLI(ctx, dir, sshPort)
	if err != nil {
		return err
	}

	cfgDefault := vppDynamicConfig(socket, sshPort, false)
	cfgWithRed := vppDynamicConfig(socket, sshPort, true)

	zeEnv := vppVRFSSHStartEnv(dir)
	zeEnv[envLogFIBVPP] = logLevelInfo
	ze, err := startVPPZe(ctx, cfgDefault, zeEnv)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}

	// Step 1: Default table 0 static route installed cleanly.
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "default route table=0 add", func(e plugin16VPPEntry) bool {
		return vppIsRouteAddDelOK(e, vppDynamicDefaultPrefix, 0, true)
	}); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show fib vpp | json compact",
		[]string{vppDynamicDefaultPrefix, `"table-id":0`},
		[]string{vppDynamicRedPrefix}); err != nil {
		return err
	}

	// Step 2: Live-add `red` (table 1001, lo1, 10.91.0.0/24).
	beforeAdd, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	addOff := len(beforeAdd)
	if err := vppReloadConfig(ctx, ze, dir, cfgWithRed, false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, addOff, 20, 120, "table 1001 v4 add", func(e plugin16VPPEntry) bool {
		return vppIsTableAddDel(e, vppDynamicRedTableID, false, true)
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, addOff, 20, 120, "lo1 bind table 1001", func(e plugin16VPPEntry) bool {
		return vppIsSetTableOK(e, 0, vppDynamicRedTableID, false)
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, addOff, 20, 120, "red route table=1001 add", func(e plugin16VPPEntry) bool {
		return vppIsRouteAddDelOK(e, vppDynamicRedPrefix, vppDynamicRedTableID, true)
	}); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show network instance red | json compact",
		[]string{vrfJSONNameRed, vppDynamicTable1001JSON, vppDynamicActiveJSON, vppDynamicLoop1JSON},
		nil); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show fib vpp | json compact",
		[]string{vppDynamicDefaultPrefix, vppDynamicRedPrefix, vppDynamicTable1001JSON},
		nil); err != nil {
		return err
	}

	// Step 3: Live-delete `red` and verify route withdrawal precedes ip_table_add_del is_add=0.
	beforeDel1, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	del1Off := len(beforeDel1)
	if err := vppReloadConfig(ctx, ze, dir, cfgDefault, false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, del1Off, 20, 120, "red route table=1001 withdraw", func(e plugin16VPPEntry) bool {
		return vppIsRouteAddDelOK(e, vppDynamicRedPrefix, vppDynamicRedTableID, false)
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, del1Off, 20, 120, "table 1001 v4 del", func(e plugin16VPPEntry) bool {
		return vppIsTableAddDel(e, vppDynamicRedTableID, false, false)
	}); err != nil {
		return err
	}
	entriesAfterDel1, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	withdrawPos := vppFindEntryIndex(entriesAfterDel1, del1Off, func(e plugin16VPPEntry) bool {
		return vppIsRouteAddDelOK(e, vppDynamicRedPrefix, vppDynamicRedTableID, false)
	})
	tableDelPos := vppFindEntryIndex(entriesAfterDel1, del1Off, func(e plugin16VPPEntry) bool {
		return vppIsTableAddDel(e, vppDynamicRedTableID, false, false)
	})
	if withdrawPos < 0 {
		return fmt.Errorf("del1 missing withdraw (%d)", withdrawPos)
	}
	if tableDelPos < 0 {
		return fmt.Errorf("del1 missing table delete (%d)", tableDelPos)
	}
	if withdrawPos > tableDelPos {
		return fmt.Errorf("pre-teardown route withdrawal (%d) must precede ip_table_add_del is_add=0 (%d)", withdrawPos, tableDelPos)
	}
	if defDel := vppFindEntryIndex(entriesAfterDel1, addOff, func(e plugin16VPPEntry) bool {
		return vppIsRoutePrefixTable(e, vppDynamicDefaultPrefix, 0, false)
	}); defDel >= 0 {
		return fmt.Errorf("default table 0 route %s was unexpectedly withdrawn at log entry %d", vppDynamicDefaultPrefix, defDel)
	}

	// Step 4: Recreate `red` reusing table 1001, then delete while stub injects NO_SUCH_FIB (-3).
	beforeAdd2 := len(entriesAfterDel1)
	if err := vppReloadConfig(ctx, ze, dir, cfgWithRed, false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, beforeAdd2, 20, 120, "recreate red route table=1001", func(e plugin16VPPEntry) bool {
		return vppIsRouteAddDelOK(e, vppDynamicRedPrefix, vppDynamicRedTableID, true)
	}); err != nil {
		return err
	}

	beforeDel2, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	del2Off := len(beforeDel2)
	if err := os.WriteFile(noSuchFIBFlag, []byte("1\n"), 0o600); err != nil {
		return fmt.Errorf("arm NO_SUCH_FIB flag: %w", err)
	}
	reloadErr := vppReloadConfig(ctx, ze, dir, cfgDefault, false)
	_ = os.Remove(noSuchFIBFlag) //nolint:errcheck // disarm fault flag immediately after reload
	if reloadErr != nil {
		return fmt.Errorf("reload deleting red under NO_SUCH_FIB failed: %w", reloadErr)
	}
	if _, err := vppWaitEntryAfter(ctx, log, del2Off, 20, 120, "injected NO_SUCH_FIB on route withdrawal", func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgIPRouteAddDelV2 {
			return false
		}
		refused, rOK := vppBoolField(e, vppDynamicRefusedField)
		rv, rvOK := vppNumberField(e, vppFieldRetval)
		return rOK && refused && rvOK && rv == vppDynamicNoSuchFIBCode
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, del2Off, 20, 120, "del2 table 1001 v4 del", func(e plugin16VPPEntry) bool {
		return vppIsTableAddDel(e, vppDynamicRedTableID, false, false)
	}); err != nil {
		return err
	}
	if !Poll(ctx, WaitAttempts(20, vppStubIfacePollDelay, 60), vppStubIfacePollDelay, func() bool {
		return strings.Contains(ze.output.String(), vppDynamicNoSuchFIBLog)
	}) {
		return fmt.Errorf("expected fib-vpp log %q after NO_SUCH_FIB withdrawal: %s", vppDynamicNoSuchFIBLog, ze.output.String())
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show fib vpp | json compact",
		[]string{vppDynamicDefaultPrefix},
		[]string{vppDynamicRedPrefix, "NO_SUCH_FIB", outcomeFailed, vppDynamicRefusedField}); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show doctor | json compact",
		[]string{"diagnostics"},
		[]string{"\"severity\":\"error\"", "doctor-fib-vpp-", "doctor-instance-"}); err != nil {
		return err
	}

	// Step 5: Recreate `red` cleanly after NO_SUCH_FIB purge reusing table 1001.
	beforeAdd3, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	add3Off := len(beforeAdd3)
	if err := vppReloadConfig(ctx, ze, dir, cfgWithRed, false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, add3Off, 20, 120, "post-purge red route table=1001", func(e plugin16VPPEntry) bool {
		return vppIsRouteAddDelOK(e, vppDynamicRedPrefix, vppDynamicRedTableID, true)
	}); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show network instance red | json compact",
		[]string{vrfJSONNameRed, vppDynamicTable1001JSON, vppDynamicActiveJSON},
		nil); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show fib vpp | json compact",
		[]string{vppDynamicDefaultPrefix, vppDynamicRedPrefix, vppDynamicTable1001JSON},
		[]string{"NO_SUCH_FIB", outcomeFailed}); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show doctor | json compact",
		[]string{"diagnostics"},
		[]string{"\"severity\":\"error\"", "doctor-fib-vpp-", "doctor-instance-"}); err != nil {
		return err
	}

	allEntries, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	if err := vppAssertNoSetTableErrors(allEntries); err != nil {
		return err
	}
	if err := vppAssertNoAddressErrors(allEntries); err != nil {
		return err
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

	stopFixtureProcess(ze, 3*time.Second)
	if err := stopStrictVPPStub(stub, log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VPP dynamic VRF add, pre-teardown withdrawal before DeleteInstanceTable, NO_SUCH_FIB cleanup, and clean table 1001 recreate verified with zero unhandled")
	return nil
}
