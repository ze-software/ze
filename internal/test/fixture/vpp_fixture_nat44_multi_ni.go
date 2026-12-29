// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Per-network-instance VPP NAT44-ED stub fixture

package fixture

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"
)

const (
	vppMsgNat44VRFTable   = "nat44_ed_add_del_vrf_table"
	vppMsgNat44VRFRoute   = "nat44_ed_add_del_vrf_route"
	vppFieldTableVrfID    = "table_id"
	vppFieldVrfID         = "vrf_id"
	vppFieldNatIsAdd      = "is_add"
	vppNATMultiNISNATTag  = "ze-nat/outside"
	vppNATMultiNIPoolTag  = "ze-nat/pool"
	vppNATMultiNIRedDNAT  = "ze/ze_nat/pre/red-dnat"
	vppNATMultiNIBlueDNAT = "ze/ze_nat/pre/blue-dnat"
)

func vppNATMultiNIConfig(socket string, sshPort int, includeBlue bool) string {
	blueIface := ""
	blueInst := ""
	blueNATPost := ""
	blueNATPre := ""
	if includeBlue {
		blueIface = `
	dummy wan-blue {
		unit 0 {
			ipv4 {
				address [ 203.0.113.20/24 ];
			}
		}
	}
	dummy lan-blue {
		unit 0 {
			ipv4 {
				address [ 10.0.0.1/24 ];
			}
		}
	}`
		blueInst = `
	instance blue {
		table 1002;
		interface [ lan-blue wan-blue ];
	}`
		blueNATPost = `
			term blue-masq {
				when {
					output-interface wan-blue;
					output-network-instance blue;
				}
				then { masquerade; }
			}`
		blueNATPre = `
			term blue-dnat {
				when {
					input-interface wan-blue;
					input-network-instance blue;
					destination-address 203.0.113.20/32;
					protocol tcp;
					destination-port 443;
				}
				then { dnat { to "10.0.0.2:9443"; } }
			}`
	}

	body := `interface {
	backend vpp;
	dummy wan-red {
		unit 0 {
			ipv4 {
				address [ 198.51.100.1/24 ];
			}
		}
	}
	dummy lan-red {
		unit 0 {
			ipv4 {
				address [ 10.0.0.1/24 ];
			}
		}
	}` + blueIface + `
}

network {
	instance red {
		table 1001;
		interface [ lan-red wan-red ];
	}` + blueInst + `
}

firewall {
	backend vpp;
	table nat {
		family ip;
		chain post {
			type nat;
			hook postrouting;
			priority 100;
			policy accept;
			term red-snat {
				when {
					output-interface wan-red;
					output-network-instance red;
				}
				then { snat { to "198.51.100.10-198.51.100.11"; } }
			}` + blueNATPost + `
		}
		chain pre {
			type nat;
			hook prerouting;
			priority -100;
			policy accept;
			term red-dnat {
				when {
					input-interface wan-red;
					input-network-instance red;
					destination-address 198.51.100.10/32;
					protocol tcp;
					destination-port 443;
				}
				then { dnat { to "10.0.0.2:8443"; } }
			}` + blueNATPre + `
		}
	}
}
`
	return vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, body)
}

func vppHasNATVRFTable(entries []plugin16VPPEntry, tableID uint32, isAdd bool) bool {
	for i := range entries {
		e := entries[i]
		if vppEntryFaulted(e) {
			continue
		}
		if e.Message != vppMsgNat44VRFTable {
			continue
		}
		gotID, ok := vppEntryUint32(e, vppFieldTableVrfID)
		if !ok {
			continue
		}
		if gotID != tableID {
			continue
		}
		gotAdd, ok := e.Fields[vppFieldNatIsAdd].(bool)
		if ok && gotAdd == isAdd {
			return true
		}
	}
	return false
}

func vppHasNATVRFRoute(entries []plugin16VPPEntry, tableID, vrfID uint32, isAdd bool) bool {
	for i := range entries {
		e := entries[i]
		if vppEntryFaulted(e) {
			continue
		}
		if e.Message != vppMsgNat44VRFRoute {
			continue
		}
		gotTable, okT := vppEntryUint32(e, vppFieldTableVrfID)
		gotVrf, okV := vppEntryUint32(e, vppFieldVrfID)
		gotAdd, okA := e.Fields[vppFieldNatIsAdd].(bool)
		if okT && okV && okA && gotTable == tableID && gotVrf == vrfID && gotAdd == isAdd {
			return true
		}
	}
	return false
}

func vppHasNATPoolRange(entries []plugin16VPPEntry, vrfID uint32, isAdd bool) bool {
	for i := range entries {
		e := entries[i]
		if vppEntryFaulted(e) {
			continue
		}
		if e.Message != vppMsgNat44AddrRange {
			continue
		}
		gotVrf, okV := vppEntryUint32(e, vppFieldVrfID)
		gotAdd, okA := e.Fields[vppFieldNatIsAdd].(bool)
		if okV && okA && gotVrf == vrfID && gotAdd == isAdd {
			return true
		}
	}
	return false
}

func vppNATMultiNIStubDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vpp/vpp-nat44-multi-ni <ssh-port>, got %d args", len(args))
	}
	sshPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[0], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-nat44-multi-")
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

	startEnv := vppBundleZeEnv(bundle, vppVRFSSHStartEnv(dir))
	startEnv[vppFWEnvLogFirewall] = logLevelInfo
	ze, err := startVPPZe(ctx, vppNATMultiNIConfig(socket, sshPort, true), startEnv)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}

	if _, err := vppWaitEntryAfter(ctx, log, 0, 25, 150, "multi-NI VRF tables, routes, and pools", func(plugin16VPPEntry) bool {
		entries, readErr := plugin16ReadVPPLog(log)
		if readErr != nil {
			return false
		}
		return vppHasNATVRFTable(entries, 1001, true) &&
			vppHasNATVRFTable(entries, 1002, true) &&
			vppHasNATVRFRoute(entries, 1001, 1001, true) &&
			vppHasNATVRFRoute(entries, 1002, 1002, true) &&
			vppHasNATPoolRange(entries, 1001, true) &&
			vppHasNATPoolRange(entries, 1002, true)
	}); err != nil {
		return err
	}

	entriesBefore, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show config running | json compact",
		[]string{`"output-network-instance":"red"`, `"output-network-instance":"blue"`},
		nil); err != nil {
		return err
	}

	// Reload removing instance blue: VRF 1002 table/route/pool must be deleted while 1001 remains.
	reloadOffset := len(entriesBefore)
	if err := vppReloadConfig(ctx, ze, dir, vppNATMultiNIConfig(socket, sshPort, false), false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, reloadOffset, 25, 150, "blue VRF 1002 teardown", func(plugin16VPPEntry) bool {
		entries, readErr := plugin16ReadVPPLog(log)
		if readErr != nil {
			return false
		}
		after := entries[reloadOffset:]
		return vppHasNATVRFRoute(after, 1002, 1002, false) &&
			vppHasNATVRFTable(after, 1002, false) &&
			vppHasNATPoolRange(after, 1002, false)
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VPP multi-instance NAT44-ED tables, routes, pools, and teardown verified with zero unhandled")
	return nil
}
