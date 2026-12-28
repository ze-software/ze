// Design: docs/research/vpp-deployment-reference.md -- VPP bridge domain with BVI loopback
// Related: vpp_fixture_vrf.go -- shared strict VPP stub and pipe lifecycle helpers

package fixture

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"
)

const (
	vppMsgBridgeDomainAddDel = "bridge_domain_add_del_v2"
	vppMsgSetL2Bridge        = "sw_interface_set_l2_bridge"
	vppMsgBridgeDomainDump   = "bridge_domain_dump"
	vppMsgTagAddDel          = "sw_interface_tag_add_del"
	vppFieldBdID             = "bd_id"
	vppFieldBridgeLearn      = "learn"
	vppFieldBridgeForward    = "forward"
	vppFieldBridgeFlood      = "flood"
	vppFieldBridgeUUFlood    = "uu_flood"
	vppFieldBridgeTag        = "bd_tag"
	vppFieldRxSwIfIndex      = "rx_sw_if_index"
	vppFieldBridgePortType   = "port_type"
)

// vppVRFStubBridge3NIDriver verifies a VPP bridge domain connecting three
// cross-connect pipe ports whose far ends belong to three separate network
// instances (red/blue/green), checking L2 learning flags, BVI loopback
// attachment, JSON interface reporting, restart adoption via bridge_domain_dump
// with zero duplicate BD/loopback creates, and clean teardown on reload.
func vppVRFStubBridge3NIDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vpp/vpp-cc-bridge-3ni <ssh-port>, got %d args", len(args))
	}
	sshPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[0], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-cc-bridge-3ni-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	stub, err := startStrictVPPStub(ctx, socket, log, 90)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(stub, 2*time.Second)

	cliEnv, err := vppInitSSHCLI(ctx, dir, sshPort)
	if err != nil {
		return err
	}

	bridgeBody := `interface {
	backend vpp;
	cross-connect xcr {
		port xc-r-ni {
			unit 0 {
				ipv4 {
					address [ 10.99.0.1/24 ];
				}
			}
		}
		port xc-r-br {
		}
	}
	cross-connect xcb {
		port xc-b-ni {
			unit 0 {
				ipv4 {
					address [ 10.99.0.2/24 ];
				}
			}
		}
		port xc-b-br {
		}
	}
	cross-connect xcg {
		port xc-g-ni {
			unit 0 {
				ipv4 {
					address [ 10.99.0.3/24 ];
				}
			}
		}
		port xc-g-br {
		}
	}
	bridge br0 {
		member [ xc-r-br xc-b-br xc-g-br ];
	}
}

network {
	instance red {
		table 1001;
		interface [ xc-r-ni ];
	}
	instance blue {
		table 1002;
		interface [ xc-b-ni ];
	}
	instance green {
		table 1003;
		interface [ xc-g-ni ];
	}
}
`
	cfgWithBridge := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, bridgeBody)
	cfgWithoutBridge := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, `interface {
	backend vpp;
}
`)

	ze, err := startVPPZe(ctx, cfgWithBridge, vppVRFSSHStartEnv(dir))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}

	// Verify BD creation with learn/forward/flood/uu_flood=true and ze:br0 tag.
	bdEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgBridgeDomainAddDel, func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgBridgeDomainAddDel {
			return false
		}
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		tag, _ := e.Fields[vppFieldBridgeTag].(string)
		return ok && isAdd && tag == "ze:br0"
	})
	if err != nil {
		return err
	}
	bdID, ok := vppNumberField(bdEntry, vppFieldBdID)
	if !ok {
		return fmt.Errorf("bridge_domain_add_del_v2 missing bd_id: %v", bdEntry.Fields)
	}
	if bdID == 0 {
		return fmt.Errorf("bridge_domain_add_del_v2 invalid bd_id: %v", bdEntry.Fields)
	}
	for _, flagField := range []string{vppFieldBridgeLearn, vppFieldBridgeForward, vppFieldBridgeFlood, vppFieldBridgeUUFlood} {
		val, ok := vppBoolField(bdEntry, flagField)
		if !ok {
			return fmt.Errorf("bridge_domain_add_del_v2 missing %s: %v", flagField, bdEntry.Fields)
		}
		if !val {
			return fmt.Errorf("bridge_domain_add_del_v2 %s = false, want true", flagField)
		}
	}

	bviTagEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "bridge BVI tag", func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgTagAddDel {
			return false
		}
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		gotTag, _ := e.Fields["tag"].(string)
		return ok && isAdd && gotTag == "ze:br0"
	})
	if err != nil {
		return err
	}
	bviIdx, ok := vppNumberField(bviTagEntry, vppFieldSwIfIndex)
	if !ok {
		return fmt.Errorf("sw_interface_tag_add_del missing sw_if_index for ze:br0: %v", bviTagEntry.Fields)
	}
	if bviIdx <= 0 {
		return fmt.Errorf("sw_interface_tag_add_del invalid sw_if_index for ze:br0: %v", bviTagEntry.Fields)
	}

	// BVI attachment (port_type == 1) and three bridged pipe member attachments.
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "bridge BVI set_l2_bridge", func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgSetL2Bridge {
			return false
		}
		rx, rxOK := vppNumberField(e, vppFieldRxSwIfIndex)
		bd, bdOK := vppNumberField(e, vppFieldBdID)
		pt, ptOK := vppNumberField(e, vppFieldBridgePortType)
		en, enOK := vppBoolField(e, vppFieldEnable)
		return rxOK && bdOK && ptOK && enOK && rx == bviIdx && bd == bdID && pt == 1 && en
	}); err != nil {
		return err
	}

	for _, tag := range []string{"ze:xc-r-br", "ze:xc-b-br", "ze:xc-g-br"} {
		wantTag := tag
		tagEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "bridge member "+wantTag, func(e plugin16VPPEntry) bool {
			if e.Message != vppMsgTagAddDel {
				return false
			}
			isAdd, addOK := vppBoolField(e, vppFieldIsAdd)
			gotTag, _ := e.Fields["tag"].(string)
			return addOK && isAdd && gotTag == wantTag
		})
		if err != nil {
			return err
		}
		memberIdx, ok := vppNumberField(tagEntry, vppFieldSwIfIndex)
		if !ok {
			return fmt.Errorf("missing sw_if_index for %q: %v", wantTag, tagEntry.Fields)
		}
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "bridge member l2_bridge "+wantTag, func(e plugin16VPPEntry) bool {
			if e.Message != vppMsgSetL2Bridge {
				return false
			}
			rx, rxOK := vppNumberField(e, vppFieldRxSwIfIndex)
			bd, bdOK := vppNumberField(e, vppFieldBdID)
			pt, ptOK := vppNumberField(e, vppFieldBridgePortType)
			en, enOK := vppBoolField(e, vppFieldEnable)
			return rxOK && bdOK && ptOK && enOK && rx == memberIdx && bd == bdID && pt == 0 && en
		}); err != nil {
			return err
		}
	}

	// Verify each far-end cross-connect L3 port promoted into a private 2-port
	// BVI bridge domain (ze-xc-bvi:<port>) so VPP performs ARP/glean instead of
	// point-to-point 00:00:00:00:00:00 destination MACs.
	for _, niBDTag := range []string{"ze-xc-bvi:xc-r-ni", "ze-xc-bvi:xc-b-ni", "ze-xc-bvi:xc-g-ni"} {
		wantBDTag := niBDTag
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "private pipe-BVI BD "+wantBDTag, func(e plugin16VPPEntry) bool {
			if e.Message != vppMsgBridgeDomainAddDel {
				return false
			}
			isAdd, ok := vppBoolField(e, vppFieldIsAdd)
			gotTag, _ := e.Fields[vppFieldBridgeTag].(string)
			return ok && isAdd && gotTag == wantBDTag
		}); err != nil {
			return err
		}
	}

	if err := vppPollSSHContains(ctx, cliEnv, "show interface | json compact",
		[]string{`"br0"`, `"type":"bridge"`}, nil); err != nil {
		return err
	}

	// Restart ze against the running stub -> verify bridge_domain_dump adoption and zero duplicate create.
	stopFixtureProcess(ze, 3*time.Second)
	beforeRestart, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	restartOff := len(beforeRestart)
	ze2, err := startVPPZe(ctx, cfgWithBridge, vppVRFSSHStartEnv(dir))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze2, 3*time.Second)
	if err := vppWaitConnected(ctx, ze2, log); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, restartOff, 20, 120, vppMsgBridgeDomainDump, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgBridgeDomainDump
	}); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show interface | json compact",
		[]string{`"br0"`, `"type":"bridge"`}, nil); err != nil {
		return err
	}
	afterRestart, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	if dupBD := vppFindEntryIndex(afterRestart, restartOff, func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgBridgeDomainAddDel {
			return false
		}
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		return ok && isAdd
	}); dupBD >= 0 {
		return fmt.Errorf("unexpected duplicate bridge_domain_add_del_v2 after restart at entry %d", dupBD)
	}
	if dupLoop := vppFindEntryIndex(afterRestart, restartOff, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgCreateLoop
	}); dupLoop >= 0 {
		return fmt.Errorf("unexpected duplicate create_loopback after restart at entry %d", dupLoop)
	}

	// Reload removing br0 and cross-connects -> verify BD delete and BVI loopback delete.
	delOff := len(afterRestart)
	if err := vppReloadConfig(ctx, ze2, dir, cfgWithoutBridge, false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, delOff, 20, 120, "bridge BD delete", func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgBridgeDomainAddDel {
			return false
		}
		bd, bdOK := vppNumberField(e, vppFieldBdID)
		isAdd, addOK := vppBoolField(e, vppFieldIsAdd)
		return bdOK && addOK && bd == bdID && !isAdd
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, delOff, 20, 120, "bridge BVI delete_loopback", func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgDeleteLoopback {
			return false
		}
		idx, ok := vppNumberField(e, vppFieldSwIfIndex)
		return ok && idx == bviIdx
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze2, 3*time.Second)
	if err := stopStrictVPPStub(stub, log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VPP 3-NI cross-connect bridge domain (learn:true, BVI loopback), restart bridge_domain_dump adoption, and clean teardown verified with zero unhandled")
	return nil
}
