// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- VPP network-instance ACL expansion, selective SwIfIndex binding, and live reload fixture

package fixture

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"time"
)

const (
	vppFieldTag = "tag"

	vppNIFWTagEdgeDefault = "ze/ze_edge/in/default"
	vppNIFWTagEdgeRed     = "ze/ze_edge/in/red"
	vppNIFWTagEdgeBlue    = "ze/ze_edge/in/blue"
	vppNIFWTagOutRed      = "ze/ze_out_red/out/red"
	vppNIFWTagOutBlue     = "ze/ze_out_red/out/blue"
	vppNIFWTagOutDefault  = "ze/ze_out_red/out/default"
)

type vppNIFWACLState struct {
	byTag    map[string]uint32
	bindings map[int]vppNIFWBinding
}

type vppNIFWBinding struct {
	nInput int
	acls   []uint32
}

func vppNIFWExtractState(entries []plugin16VPPEntry) vppNIFWACLState {
	state := vppNIFWACLState{
		byTag:    make(map[string]uint32),
		bindings: make(map[int]vppNIFWBinding),
	}
	for i := range entries {
		e := entries[i]
		if vppEntryFaulted(e) {
			continue
		}
		switch e.Message {
		case vppMsgACLAddReplace:
			tag, ok := e.Fields[vppFieldTag].(string)
			if !ok {
				continue
			}
			if tag == "" {
				continue
			}
			idx, ok := vppEntryUint32(e, vppFieldACLIndex)
			if !ok {
				continue
			}
			state.byTag[tag] = idx
		case vppMsgACLDel:
			idx, ok := vppEntryUint32(e, vppFieldACLIndex)
			if !ok {
				continue
			}
			for tag, existing := range state.byTag {
				if existing == idx {
					delete(state.byTag, tag)
				}
			}
		case vppMsgACLSetList:
			swIdx, ok := vppNumberField(e, vppFieldSwIfIndex)
			if !ok {
				continue
			}
			nIn, ok := vppNumberField(e, vppFieldNInput)
			if !ok {
				continue
			}
			acls, ok := vppEntryACLs(e)
			if !ok {
				continue
			}
			if len(acls) == 0 {
				delete(state.bindings, swIdx)
				continue
			}
			state.bindings[swIdx] = vppNIFWBinding{nInput: nIn, acls: acls}
		}
	}
	return state
}

func vppNIFWBindingMatches(got vppNIFWBinding, wantACLs ...uint32) bool {
	if got.nInput != 1 {
		return false
	}
	return slices.Equal(got.acls, wantACLs)
}

func vppNIFWHasInitialBindings(state vppNIFWACLState, defIdx, redIdx, blueIdx int) bool {
	defIn, ok := state.bindings[defIdx]
	if !ok {
		return false
	}
	redBind, ok := state.bindings[redIdx]
	if !ok {
		return false
	}
	blueBind, ok := state.bindings[blueIdx]
	if !ok {
		return false
	}
	defACL, ok := state.byTag[vppNIFWTagEdgeDefault]
	if !ok {
		return false
	}
	redInACL, ok := state.byTag[vppNIFWTagEdgeRed]
	if !ok {
		return false
	}
	redOutACL, ok := state.byTag[vppNIFWTagOutRed]
	if !ok {
		return false
	}
	blueInACL, ok := state.byTag[vppNIFWTagEdgeBlue]
	if !ok {
		return false
	}
	if !vppNIFWBindingMatches(defIn, defACL) {
		return false
	}
	if !vppNIFWBindingMatches(redBind, redInACL, redOutACL) {
		return false
	}
	return vppNIFWBindingMatches(blueBind, blueInACL)
}

func vppNIFWConfig(socket string, sshPort int, fwBlock string) string {
	body := `interface {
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
	dummy lo2 {
		unit 0 {
			ipv4 {
				address [ 10.30.0.1/24 ];
			}
		}
	}
}

network {
	instance red {
		table 1001;
		interface [ lo1 ];
	}
	instance blue {
		table 1002;
		interface [ lo2 ];
	}
}

` + fwBlock
	return vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, body)
}

func vppNIFWFindLoopbackIndices(ctx context.Context, log string) (defIdx, redIdx, blueIdx int, err error) {
	redBind, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "sw_interface_set_table vrf=1001", func(e plugin16VPPEntry) bool {
		return vppIsSetTableOK(e, 0, 1001, false)
	})
	if err != nil {
		return 0, 0, 0, err
	}
	blueBind, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "sw_interface_set_table vrf=1002", func(e plugin16VPPEntry) bool {
		return vppIsSetTableOK(e, 0, 1002, false)
	})
	if err != nil {
		return 0, 0, 0, err
	}
	redIdx, _ = vppNumberField(redBind, vppFieldSwIfIndex)
	blueIdx, _ = vppNumberField(blueBind, vppFieldSwIfIndex)

	defEntry, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "default create_loopback", func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgCreateLoop {
			return false
		}
		idx, ok := vppNumberField(e, vppFieldSwIfIndex)
		if !ok {
			return false
		}
		if idx <= 0 {
			return false
		}
		return idx != redIdx && idx != blueIdx
	})
	if err != nil {
		return 0, 0, 0, err
	}
	defIdx, _ = vppNumberField(defEntry, vppFieldSwIfIndex)
	return defIdx, redIdx, blueIdx, nil
}

// vppNIFirewallStubDriver exercises VPP per-instance ACL expansion
// (ze/<table>/<chain>/<inst>), selective per-instance SwIfIndex binding,
// LinkHold ordering, and live reload without disturbing default ACLs.
func vppNIFirewallStubDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vpp/vpp-ni-firewall <ssh-port>, got %d args", len(args))
	}
	sshPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[0], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-ni-fw-")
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

	fwInitial := `firewall {
	backend vpp;
	table edge {
		family inet;
		chain in {
			type filter;
			hook input;
			priority 0;
			policy drop;
			term icmp-all {
				when { protocol icmp; }
				then { accept; }
			}
			term red-ssh {
				when {
					input-network-instance red;
					protocol tcp;
					destination-port 22;
				}
				then { accept; }
			}
			term blue-https {
				when {
					input-network-instance blue;
					protocol tcp;
					destination-port 443;
				}
				then { accept; }
			}
		}
	}
	table out_red {
		family inet;
		chain out {
			type filter;
			hook output;
			priority 0;
			policy accept;
			term drop-red-telnet {
				when {
					output-network-instance red;
					protocol tcp;
					destination-port 23;
				}
				then { drop; }
			}
		}
	}
}
`
	startEnv := vppBundleZeEnv(bundle, vppVRFSSHStartEnv(dir))
	startEnv[vppFWEnvLogFirewall] = logLevelInfo
	ze, err := startVPPZe(ctx, vppNIFWConfig(socket, sshPort, fwInitial), startEnv)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}

	defIdx, redIdx, blueIdx, err := vppNIFWFindLoopbackIndices(ctx, log)
	if err != nil {
		return err
	}

	if _, err := vppWaitEntryAfter(ctx, log, 0, 25, 150, "per-instance ACL bindings", func(plugin16VPPEntry) bool {
		entries, readErr := plugin16ReadVPPLog(log)
		if readErr != nil {
			return false
		}
		return vppNIFWHasInitialBindings(vppNIFWExtractState(entries), defIdx, redIdx, blueIdx)
	}); err != nil {
		return err
	}

	initialEntries, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	initialState := vppNIFWExtractState(initialEntries)
	if _, forbidden := initialState.byTag[vppNIFWTagOutBlue]; forbidden {
		return fmt.Errorf("unexpected ACL %q created for scoped output chain", vppNIFWTagOutBlue)
	}
	if _, forbidden := initialState.byTag[vppNIFWTagOutDefault]; forbidden {
		return fmt.Errorf("unexpected ACL %q created for scoped output chain", vppNIFWTagOutDefault)
	}
	defACL := initialState.byTag[vppNIFWTagEdgeDefault]
	redInACL := initialState.byTag[vppNIFWTagEdgeRed]
	redOutACL := initialState.byTag[vppNIFWTagOutRed]

	if err := vppPollSSHContains(ctx, cliEnv, "show config running | json compact",
		[]string{`"input-network-instance":"red"`, `"input-network-instance":"blue"`, `"output-network-instance":"red"`},
		nil); err != nil {
		return err
	}
	if err := vppPollSSHContains(ctx, cliEnv, "show firewall trace table edge chain in protocol tcp source-address 10.20.0.2 destination-address 10.20.0.1 destination-port 22 | json compact",
		[]string{`"unevaluated"`, `input-network-instance red`},
		nil); err != nil {
		return err
	}

	// Reload updating red's port and dropping out_red and blue-https while keeping default intact.
	reloadOffset := len(initialEntries)
	fwReload := `firewall {
	backend vpp;
	table edge {
		family inet;
		chain in {
			type filter;
			hook input;
			priority 0;
			policy drop;
			term icmp-all {
				when { protocol icmp; }
				then { accept; }
			}
			term red-ssh {
				when {
					input-network-instance red;
					protocol tcp;
					destination-port 2222;
				}
				then { accept; }
			}
		}
	}
}
`
	if err := vppReloadConfig(ctx, ze, dir, vppNIFWConfig(socket, sshPort, fwReload), false); err != nil {
		return err
	}

	if _, err := vppWaitEntryAfter(ctx, log, reloadOffset, 20, 120, "acl_del out_red", func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgACLDel {
			return false
		}
		idx, ok := vppEntryUint32(e, vppFieldACLIndex)
		return ok && idx == redOutACL
	}); err != nil {
		return err
	}

	afterEntries, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	afterState := vppNIFWExtractState(afterEntries)
	if _, stillPresent := afterState.byTag[vppNIFWTagOutRed]; stillPresent {
		return fmt.Errorf("departed ACL %q still present after reload", vppNIFWTagOutRed)
	}
	if got := afterState.bindings[defIdx]; !vppNIFWBindingMatches(got, defACL) {
		return fmt.Errorf("default swIfIndex %d binding changed across reload: %+v, want [%d]", defIdx, got, defACL)
	}
	if got := afterState.bindings[redIdx]; !vppNIFWBindingMatches(got, redInACL) {
		return fmt.Errorf("red swIfIndex %d binding after reload = %+v, want [%d]", redIdx, got, redInACL)
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VPP per-instance ACL expansion, selective SwIfIndex binding, and live reload verified with zero unhandled")
	return nil
}
