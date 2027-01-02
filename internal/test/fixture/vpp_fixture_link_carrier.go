// Design: docs/functional-tests.md -- fixture driver for spec-vpp-link-follows-the-cable AC-14
// Related: vpp_fixture_firewall_wait.go -- shared stub/daemon rig and external EventBus observer
// Related: vpp_fixture_firewall_mac_match.go -- stub revealed-port index lookup
// Related: register_vpp_firewall_wait.go -- registers vpp/vpp-link-follows-the-cable

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
)

const vppMsgAddDelAddress = "sw_interface_add_del_address"

func vppLinkFollowsTheCable(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "vpp-link-follows-the-cable"); err != nil {
		return err
	}
	carrierDir, err := os.MkdirTemp("", "vpp-link-carrier-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(carrierDir) //nolint:errcheck // fixture cleanup
	carrierFile := filepath.Join(carrierDir, "no-carrier")

	const body = `interface {
	backend vpp;
	ethernet uplink {
		unit 0 { ipv4 { address [ 203.0.113.10/24 ]; } }
		unit 100 { vlan-id 100; }
	}
	ethernet lan0 {
		unit 0 { ipv4 { unnumbered uplink; } }
	}
}
`
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{
		ports:        []vppFWStubPort{{name: vppFWNameUplink}, {name: "lan0"}},
		noCarriers:   []string{vppFWNameUplink + ":while=" + carrierFile},
		withObserver: true,
		body:         body,
	})
	if err != nil {
		return err
	}
	defer stop()

	bootEntries, err := rig.awaitLog(ctx, 25, 250, "waiting for uplink, uplink.100, and borrowed /32 on lan0", func(log []plugin16VPPEntry) bool {
		uplinkIdx, hasUplink := vppRevealedPortIndex(log, vppFWNameUplink)
		if !hasUplink {
			return false
		}
		lan0Idx, hasLan0 := vppRevealedPortIndex(log, "lan0")
		if !hasLan0 {
			return false
		}
		vlanIdx, hasVLAN := vppFWLastCreatedIndex(log, vppMsgCreateVLANSubif, 0)
		if !hasVLAN {
			return false
		}
		if !vppFWAllAdminUp(log, uplinkIdx, vlanIdx, lan0Idx) {
			return false
		}
		return vppHasAddrDelta(log, lan0Idx, true)
	})
	if err != nil {
		return err
	}
	uplinkIdx, _ := vppRevealedPortIndex(bootEntries, vppFWNameUplink)
	lan0Idx, _ := vppRevealedPortIndex(bootEntries, "lan0")

	if err := rig.awaitInterfaceState(ctx, vppFWNameUplink, "up"); err != nil {
		return err
	}
	if err := rig.awaitInterfaceState(ctx, "uplink.100", "up"); err != nil {
		return err
	}
	afterBootLog := len(bootEntries)

	// Pull the cable on uplink: expect one down each for uplink and uplink.100,
	// show interface state down for both, and removal of the borrowed /32 on lan0.
	if err := os.WriteFile(carrierFile, []byte("down\n"), 0o600); err != nil {
		return err
	}
	downEvents, err := rig.awaitIfaceEvents(ctx, "waiting for down events on uplink and uplink.100", func(evs []vppFWIfaceEvent) bool {
		return vppCountEvents(evs, ifaceevents.EventDown, vppFWNameUplink) >= 1 &&
			vppCountEvents(evs, ifaceevents.EventDown, "uplink.100") >= 1
	})
	if err != nil {
		return err
	}
	if got := vppCountEvents(downEvents, ifaceevents.EventDown, vppFWNameUplink); got != 1 {
		return fmt.Errorf("uplink down count = %d, want 1 (%v)", got, downEvents)
	}
	if got := vppCountEvents(downEvents, ifaceevents.EventDown, "uplink.100"); got != 1 {
		return fmt.Errorf("uplink.100 down count = %d, want 1 (%v)", got, downEvents)
	}
	if err := rig.awaitInterfaceState(ctx, vppFWNameUplink, "down"); err != nil {
		return err
	}
	if err := rig.awaitInterfaceState(ctx, "uplink.100", "down"); err != nil {
		return err
	}

	pullEntries, err := rig.awaitLog(ctx, 20, 200, "waiting for borrowed /32 removal from lan0", func(log []plugin16VPPEntry) bool {
		return vppHasAddrDelta(log[afterBootLog:], lan0Idx, false)
	})
	if err != nil {
		return err
	}
	if vppHasAddrDelta(pullEntries[afterBootLog:], uplinkIdx, false) {
		return fmt.Errorf("uplink lost its own address when cable went out (%v)", pullEntries[afterBootLog:])
	}
	afterPullLog := len(pullEntries)
	afterPullEvents := len(downEvents)

	// Restore the cable on uplink: expect one up each for uplink and uplink.100
	// (no second down), show interface state up for both, and borrowed /32 back on lan0.
	if err := os.Remove(carrierFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	restoreEvents, err := rig.awaitIfaceEvents(ctx, "waiting for up events on uplink and uplink.100", func(evs []vppFWIfaceEvent) bool {
		if len(evs) <= afterPullEvents {
			return false
		}
		tail := evs[afterPullEvents:]
		return vppCountEvents(tail, ifaceevents.EventUp, vppFWNameUplink) >= 1 &&
			vppCountEvents(tail, ifaceevents.EventUp, "uplink.100") >= 1
	})
	if err != nil {
		return err
	}
	tail := restoreEvents[afterPullEvents:]
	if got := vppCountEvents(tail, ifaceevents.EventDown, vppFWNameUplink); got != 0 {
		return fmt.Errorf("unexpected uplink down after cable return (%v)", tail)
	}
	if got := vppCountEvents(tail, ifaceevents.EventDown, "uplink.100"); got != 0 {
		return fmt.Errorf("unexpected uplink.100 down after cable return (%v)", tail)
	}
	if got := vppCountEvents(tail, ifaceevents.EventUp, vppFWNameUplink); got != 1 {
		return fmt.Errorf("uplink up count = %d, want 1 (%v)", got, tail)
	}
	if got := vppCountEvents(tail, ifaceevents.EventUp, "uplink.100"); got != 1 {
		return fmt.Errorf("uplink.100 up count = %d, want 1 (%v)", got, tail)
	}
	if err := rig.awaitInterfaceState(ctx, vppFWNameUplink, "up"); err != nil {
		return err
	}
	if err := rig.awaitInterfaceState(ctx, "uplink.100", "up"); err != nil {
		return err
	}
	if _, err := rig.awaitLog(ctx, 20, 200, "waiting for borrowed /32 restore on lan0", func(log []plugin16VPPEntry) bool {
		return vppHasAddrDelta(log[afterPullLog:], lan0Idx, true)
	}); err != nil {
		return err
	}
	return importSay("VPP link state, VLANs, and unnumbered address follow the cable")
}

func vppRevealedPortIndex(entries []plugin16VPPEntry, name string) (uint32, bool) {
	for _, entry := range entries {
		ports, _ := entry.Fields[vppFieldRevealed].([]any)
		for _, item := range ports {
			port, _ := item.(map[string]any)
			if port[vppFieldPortName] != name {
				continue
			}
			index, ok := port[vppFieldSwIfIndex].(float64)
			if !ok {
				continue
			}
			return uint32(index), true
		}
	}
	return 0, false
}

func vppHasAddrDelta(entries []plugin16VPPEntry, swIfIndex uint32, isAdd bool) bool {
	return slices.ContainsFunc(entries, func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgAddDelAddress {
			return false
		}
		if vppEntryFaulted(e) {
			return false
		}
		idx, ok := vppEntryUint32(e, vppFieldSwIfIndex)
		if !ok {
			return false
		}
		if idx != swIfIndex {
			return false
		}
		gotAdd, ok := vppBoolField(e, vppFieldIsAdd)
		return ok && gotAdd == isAdd
	})
}

func vppCountEvents(events []vppFWIfaceEvent, kind, name string) int {
	count := 0
	for _, ev := range events {
		if ev.Event == kind && ev.Name == name {
			count++
		}
	}
	return count
}

func (rig *vppFWRig) awaitInterfaceState(ctx context.Context, name, want string) error {
	var last string
	var lastErr error
	if Poll(ctx, WaitAttempts(20, vppFWPollDelay, 200), vppFWPollDelay, func() bool {
		answer, err := rig.ask(ctx, "show interface | limit name "+name+" | json")
		if err != nil {
			lastErr = err
			return false
		}
		rows, err := wedgedRows(answer, "interfaces")
		if err != nil {
			lastErr = err
			return false
		}
		for _, row := range rows {
			if rowName, _ := row[fieldName].(string); rowName == name {
				state, _ := row["state"].(string)
				last = state
				return state == want
			}
		}
		last = "<absent>"
		return false
	}) {
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("show interface name %s: %w", name, lastErr)
	}
	return fmt.Errorf("show interface name %s state = %q, want %q", name, last, want)
}
