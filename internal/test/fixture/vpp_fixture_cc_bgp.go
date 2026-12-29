// Design: docs/research/vpp-deployment-reference.md -- VPP cross-connect BGP/LCP BVI stub scenario
// Related: vpp_fixture_bridge.go -- shared strict VPP stub and BD/BVI inspection helpers
// Related: vpp_fixture_vrf.go -- pipe create/delete inspection helpers

package fixture

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

// vppCCBGPStubDriver verifies that under `vpp { lcp { enabled true; } }`, Ze
// promotes unbridged cross-connect base ports and per-VLAN cross-connect units
// to private BVI loopbacks (`ze-xc-bvi:<port>`) before querying/pairing LCP,
// never promotes or issues `lcp_itf_pair_add_del` on bridged cross-connect
// ports (`xc-c`, `xc-e`) or raw pipe sub-interfaces, adopts pipes/BVI BDs across
// daemon restart without duplicate creates, and tears everything down cleanly
// on reload. (Full kernel TAP creation and BGP convergence run in
// TestVPPPipeCrossConnectLCPBVIPromotionAndLifecycle and live
// TestVPPIfaceCrossConnectBGPDeployment.)
func vppCCBGPStubDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vpp/vpp-cc-bgp <ssh-port>, got %d args", len(args))
	}
	sshPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[0], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-cc-bgp-")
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

	ccBGPBody := `firewall {
	backend vpp;
}
interface {
	backend vpp;
	cross-connect xc0 {
		port xc-a {
			unit 0 {
				ipv4 {
					address [ 10.254.0.1/30 ];
				}
			}
			unit 10 {
				vlan-id 10;
				ipv4 {
					address [ 10.254.10.1/30 ];
				}
			}
		}
		port xc-b {
			unit 0 {
				ipv4 {
					address [ 10.254.0.2/30 ];
				}
			}
			unit 10 {
				vlan-id 10;
				ipv4 {
					address [ 10.254.10.2/30 ];
				}
			}
		}
	}
	cross-connect xc1 {
		port xc-c {
		}
		port xc-d {
		}
	}
	cross-connect xc2 {
		port xc-e {
		}
		port xc-f {
		}
	}
	bridge br0 {
		member [ xc-c xc-e ];
	}
}

	network {
	instance red {
		table 1001;
		interface [ xc-a xc-a.10 ];
		bgp {
			router-id 10.254.0.1;
			session {
				asn {
					local 65001;
				}
			}
			peer to-blue {
				session {
					asn {
						local 65001;
						remote 65002;
					}
				}
				connection {
					local {
						ip 10.254.0.1;
					}
					remote {
						ip 10.254.0.2;
					}
				}
			}
		}
	}
	instance blue {
		table 1002;
		interface [ xc-b xc-b.10 ];
		bgp {
			router-id 10.254.0.2;
			session {
				asn {
					local 65002;
				}
			}
			peer to-red {
				session {
					asn {
						local 65002;
						remote 65001;
					}
				}
				connection {
					local {
						ip 10.254.0.2;
					}
					remote {
						ip 10.254.0.1;
					}
				}
			}
		}
	}
}
`
	cfgWithCCBGP := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort, lcpEnabled: true}, ccBGPBody)
	cfgWithoutCC := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort, lcpEnabled: true}, `firewall {
	backend vpp;
}
interface {
	backend vpp;
}
`)

	ze, err := startVPPZe(ctx, cfgWithCCBGP, vppBundleZeEnv(bundle, vppVRFSSHStartEnv(dir)))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}

	wantBVIHosts := []string{"xc-a", "xc-b", "xc-a.10", "xc-b.10", "xc-d", "xc-f"}
	for _, host := range wantBVIHosts {
		target := host
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "pipe BVI BD "+target, func(e plugin16VPPEntry) bool {
			if e.Message != vppMsgBridgeDomainAddDel {
				return false
			}
			isAdd, ok := vppBoolField(e, vppFieldIsAdd)
			tag, _ := e.Fields[vppFieldBridgeTag].(string)
			return ok && isAdd && tag == "ze-xc-bvi:"+target
		}); err != nil {
			return err
		}
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "startup lcp_itf_pair_get_v2", func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgLCPGetV2
	}); err != nil {
		return err
	}
	const (
		ccBGPPortAJSON   = `"xc-a"`
		ccBGPPortBJSON   = `"xc-b"`
		ccBGPPortA10JSON = `"xc-a.10"`
		ccBGPPortB10JSON = `"xc-b.10"`
		ccBGPBridgeJSON  = `"br0"`
	)
	wantCCBGPJSON := []string{ccBGPPortAJSON, ccBGPPortBJSON, ccBGPPortA10JSON, ccBGPPortB10JSON, ccBGPBridgeJSON}
	if err := vppPollSSHContains(ctx, cliEnv, "show interface | json compact",
		wantCCBGPJSON, nil); err != nil {
		return err
	}

	// Stop ze before sampling pre-restart log entries so no late shutdown/boot writes race.
	stopFixtureProcess(ze, 3*time.Second)

	entries, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	var pipeSwIfs []int
	for i := range entries {
		e := entries[i]
		if e.Message == vppMsgPipeCreate {
			_, e0, e1, ok := vppPipeIndices(e)
			if ok {
				pipeSwIfs = append(pipeSwIfs, e0, e1)
			}
		}
		if e.Message == vppMsgBridgeDomainAddDel {
			tag, _ := e.Fields[vppFieldBridgeTag].(string)
			switch tag {
			case "ze-xc-bvi:xc-c", "ze-xc-bvi:xc-e":
				return fmt.Errorf("unexpected pipe BVI promotion on bridged port tag %q", tag)
			}
		}
	}
	for i := range entries {
		e := entries[i]
		if e.Message != vppMsgLCPAddDel {
			continue
		}
		isAdd, _ := vppBoolField(e, vppFieldIsAdd)
		if !isAdd {
			continue
		}
		hostName, _ := e.Fields[vppFieldHostIfName].(string)
		switch hostName {
		case "xc-c", "xc-e":
			return fmt.Errorf("unexpected lcp_itf_pair_add_del on bridged port %q", hostName)
		}
		swIdx, _ := vppNumberField(e, vppFieldSwIfIndex)
		if slices.Contains(pipeSwIfs, swIdx) {
			return fmt.Errorf("lcp_itf_pair_add_del targeted raw pipe sub-interface sw_if_index=%d (%q)", swIdx, hostName)
		}
	}

	// Restart daemon with a rotated stub log: dumps run and objects create once without duplicates.
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}

	firstLoops := 0
	firstPipes := 0
	firstBDAdds := 0
	firstLCPAdds := 0
	for i := range entries {
		e := entries[i]
		if e.Message == vppMsgCreateLoop {
			firstLoops++
		}
		if e.Message == vppMsgPipeCreate {
			firstPipes++
		}
		if isAdd, ok := vppBoolField(e, vppFieldIsAdd); ok && isAdd {
			switch e.Message {
			case vppMsgBridgeDomainAddDel:
				firstBDAdds++
			case vppMsgLCPAddDel:
				firstLCPAdds++
			}
		}
	}

	log2 := filepath.Join(dir, "vpp-requests-2.jsonl")
	if err := bundle.setLogAndArgs(log2); err != nil {
		return err
	}
	ze2, err := startVPPZe(ctx, cfgWithCCBGP, vppBundleZeEnv(bundle, vppVRFSSHStartEnv(dir)))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze2, 3*time.Second)

	if err := vppWaitConnected(ctx, ze2, log2); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log2, 0, 20, 120, "restart pipe_dump", func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgPipeDump
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log2, 0, 20, 120, "restart bridge_domain_dump", func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgBridgeDomainDump
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log2, 0, 20, 120, "restart lcp_itf_pair_get_v2", func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgLCPGetV2
	}); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show interface | json compact",
		wantCCBGPJSON, nil); err != nil {
		return err
	}
	afterRestart, err := plugin16ReadVPPLog(log2)
	if err != nil {
		return err
	}
	restartLoops := 0
	restartPipes := 0
	restartBDAdds := 0
	restartLCPAdds := 0
	for i := range afterRestart {
		e := afterRestart[i]
		if e.Message == vppMsgCreateLoop {
			restartLoops++
		}
		if e.Message == vppMsgPipeCreate {
			restartPipes++
		}
		if isAdd, ok := vppBoolField(e, vppFieldIsAdd); ok && isAdd {
			switch e.Message {
			case vppMsgBridgeDomainAddDel:
				restartBDAdds++
			case vppMsgLCPAddDel:
				restartLCPAdds++
			}
		}
	}
	if restartLoops != firstLoops {
		return fmt.Errorf("create_loopback count after restart = %d, want %d", restartLoops, firstLoops)
	}
	if restartPipes != firstPipes {
		return fmt.Errorf("pipe_create count after restart = %d, want %d", restartPipes, firstPipes)
	}
	if restartBDAdds != firstBDAdds {
		return fmt.Errorf("bridge_domain_add_del_v2 add count after restart = %d, want %d", restartBDAdds, firstBDAdds)
	}
	if restartLCPAdds != firstLCPAdds {
		return fmt.Errorf("lcp_itf_pair_add_del add count after restart = %d, want %d", restartLCPAdds, firstLCPAdds)
	}

	// Reload removing all cross-connects and bridge: delete BVI BDs and pipes.
	teardownOffset := len(afterRestart)
	if err := vppReloadConfig(ctx, ze2, dir, cfgWithoutCC, false); err != nil {
		return err
	}
	for range wantBVIHosts {
		if _, err := vppWaitEntryAfter(ctx, log2, teardownOffset, 20, 120, "teardown bridge_domain delete", func(e plugin16VPPEntry) bool {
			isAdd, ok := vppBoolField(e, vppFieldIsAdd)
			return e.Message == vppMsgBridgeDomainAddDel && ok && !isAdd
		}); err != nil {
			return err
		}
	}
	if _, err := vppWaitEntryAfter(ctx, log2, teardownOffset, 20, 120, "teardown pipe_delete", func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgPipeDelete
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze2, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log2); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VPP cross-connect BGP LCP BVI wrapping, bridged-port exclusion, restart adoption, and teardown verified with zero unhandled")
	return nil
}
