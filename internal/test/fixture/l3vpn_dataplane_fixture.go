// Design: docs/architecture/mpls/mpls-kernel.md -- L3VPN MPLS dataplane functional test fixtures
// Related: register_l3vpn_dataplane.go -- fixture registrations
// Related: l3vpn_dataplane_fixture_linux.go -- Linux kernel netlink checks and VRF OpPop fixture
// Related: l3vpn_dataplane_fixture_other.go -- non-Linux stub for cross-platform builds
// Related: vpp_l3vpn_dataplane_fixture.go -- VPP stub L3VPN dataplane fixture

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	l3vpnKernelDriverName      = "plugin/ni-l3vpn-dataplane"
	l3vpnCheckForwardingName   = "plugin/ni-l3vpn-check-forwarding"
	l3vpnKernelEndpointName    = "l3vpn-dataplane"
	l3vpnKernelVRFTable        = uint32(1001)
	l3vpnVPPTable              = uint32(1000)
	l3vpnTransportLabel        = uint32(100)
	l3vpnVPNLabel              = uint32(200)
	l3vpnPopLabel              = uint32(80000)
	l3vpnTransportPrefix       = "203.0.113.1/32"
	l3vpnTransportNextHop      = "192.0.2.1"
	l3vpnTransportSubnetPrefix = "192.0.2.0/24"
	l3vpnVRFFECPrefix          = "10.99.0.0/24"
	l3vpnVRFRouteNextHop       = "203.0.113.1"
	l3vpnKernelDummyLink       = "zel3vpn0"
	l3vpnEntrySource           = uint16(3)
	l3vpnOpPop                 = "pop"
	l3vpnOpPush                = "push"
)

func l3vpnProducerReg() *sdk.Registration {
	sends := mergeSendDecls(defaultObserverSends, []sdk.MessageSendDecl{
		{Message: mplsfib.Namespace + ":" + mplsfib.EventEntry},
		{Message: "system-rib:route-remove"},
		{Message: observerSendQuiesce},
		{Message: observerSendShutdown},
	})
	return &sdk.Registration{Sends: sends}
}

func l3vpnInstallRoutes(ctx context.Context, p *sdk.Plugin, vrfTable uint32, ifaceName string, onLink bool) error {
	transport := rpc.RouteInstallEntry{
		Protocol:  namespaceBGP,
		AFI:       1,
		SAFI:      1,
		Prefix:    l3vpnTransportPrefix,
		TableID:   networkinstance.DefaultTableID,
		NextHop:   l3vpnTransportNextHop,
		Interface: ifaceName,
		OnLink:    onLink,
		Labels:    []uint32{l3vpnTransportLabel},
	}
	vrf := rpc.RouteInstallEntry{
		Protocol:       namespaceBGP,
		AFI:            1,
		SAFI:           1,
		Prefix:         l3vpnVRFFECPrefix,
		TableID:        vrfTable,
		NextHopTableID: networkinstance.DefaultTableID,
		NextHop:        l3vpnVRFRouteNextHop,
		Labels:         []uint32{l3vpnVPNLabel},
	}
	installed, err := p.RouteInstall(ctx, []rpc.RouteInstallEntry{transport, vrf})
	if err != nil {
		return fmt.Errorf("route-install L3VPN routes: %w", err)
	}
	if installed != 2 {
		return fmt.Errorf("route-install applied %d of 2 L3VPN routes", installed)
	}
	return nil
}

func l3vpnEmitVRFPop(ctx context.Context, p *sdk.Plugin, vrfTable, inLabel uint32, fec string) error {
	prefix, err := netip.ParsePrefix(fec)
	if err != nil {
		return fmt.Errorf("parse L3VPN pop FEC %q: %w", fec, err)
	}
	batch := mplsfib.EntryBatch{
		Entries: []mplsfib.Entry{{
			Action:  mplsfib.ActionAdd,
			Op:      mplsfib.OpPop,
			InLabel: inLabel,
			TableID: vrfTable,
			FEC:     prefix,
			Source:  l3vpnEntrySource,
		}},
	}
	raw, err := json.Marshal(&batch)
	if err != nil {
		return fmt.Errorf("marshal mpls-fib entry batch: %w", err)
	}
	delivered, err := p.EmitEvent(ctx, mplsfib.Namespace, mplsfib.EventEntry, "", "", string(raw))
	if err != nil {
		return fmt.Errorf("emit mpls-fib entry: %w", err)
	}
	if delivered < 1 {
		return fmt.Errorf("emit mpls-fib entry delivered to %d subscribers, want at least 1", delivered)
	}
	return nil
}

// l3vpnCheckForwardingDriver implements
// `le test fixture plugin/ni-l3vpn-check-forwarding <table-id> <pop-label> <push-fec> <label1> <label2> [<pop-device>]`.
func l3vpnCheckForwardingDriver(ctx context.Context, args []string) error {
	if len(args) < 5 {
		return errors.New("usage: plugin/ni-l3vpn-check-forwarding <table-id> <pop-label> <push-fec> <label1> <label2> [<pop-device>]")
	}
	if len(args) > 6 {
		return errors.New("usage: plugin/ni-l3vpn-check-forwarding <table-id> <pop-label> <push-fec> <label1> <label2> [<pop-device>]")
	}
	tableVal, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil {
		return fmt.Errorf("invalid table-id %q: %w", args[0], err)
	}
	popLabelVal, err := strconv.ParseUint(args[1], 10, 32)
	if err != nil {
		return fmt.Errorf("invalid pop-label %q: %w", args[1], err)
	}
	lbl1, err := strconv.ParseInt(args[3], 10, 32)
	if err != nil {
		return fmt.Errorf("invalid label1 %q: %w", args[3], err)
	}
	lbl2, err := strconv.ParseInt(args[4], 10, 32)
	if err != nil {
		return fmt.Errorf("invalid label2 %q: %w", args[4], err)
	}
	popDevice := ""
	if len(args) == 6 {
		popDevice = args[5]
	}

	cli := exec.CommandContext(ctx, "ze", "cli", "-c", "show mpls forwarding | json")
	var diagnostics bytes.Buffer
	cli.Stderr = &diagnostics
	output, err := cli.Output()
	if err != nil {
		return fmt.Errorf("ze cli -c \"show mpls forwarding | json\": %w: %s%s", err, output, diagnostics.Bytes())
	}
	var entries []mplsfib.ForwardingEntry
	if err := json.Unmarshal(output, &entries); err != nil {
		return fmt.Errorf("decode show mpls forwarding | json: %w: %s", err, output)
	}

	if err := verifyL3VPNForwardingEntries(entries, uint32(tableVal), int(popLabelVal), popDevice, args[2], []int{int(lbl1), int(lbl2)}); err != nil {
		return fmt.Errorf("%w (entries=%s)", err, strings.TrimSpace(string(output)))
	}

	var ok textbuf.Buffer
	ok.Str("OK: show mpls forwarding returned pop in-label=").Uint32(uint32(popLabelVal)).
		Str(" table-id=").Uint32(uint32(tableVal)).
		Str(" and push fec=").Str(args[2]).
		Str(" out-labels=[").Int(lbl1).Byte(' ').Int(lbl2).
		Str("] table-id=").Uint32(uint32(tableVal)).Byte('\n')
	return ok.StdOut()
}

func verifyL3VPNForwardingEntries(
	entries []mplsfib.ForwardingEntry,
	wantTable uint32,
	wantPopLabel int,
	wantPopDevice string,
	wantPushFEC string,
	wantPushLabels []int,
) error {
	var foundPop, foundPush bool
	for i := range entries {
		e := &entries[i]
		if e.Operation == l3vpnOpPop && e.InLabel == wantPopLabel {
			if e.TableID == nil {
				return fmt.Errorf("pop in-label %d has table-id nil, want %d", wantPopLabel, wantTable)
			}
			if *e.TableID != wantTable {
				return fmt.Errorf("pop in-label %d has table-id %d, want %d", wantPopLabel, *e.TableID, wantTable)
			}
			if len(e.OutLabels) != 0 {
				return fmt.Errorf("pop in-label %d unexpectedly carries out-labels %v", wantPopLabel, e.OutLabels)
			}
			if e.NextHop != "" {
				return fmt.Errorf("pop in-label %d unexpectedly carries next-hop %q", wantPopLabel, e.NextHop)
			}
			if wantPopDevice != "" && e.Device != wantPopDevice {
				return fmt.Errorf("pop in-label %d has device %q, want %q", wantPopLabel, e.Device, wantPopDevice)
			}
			foundPop = true
		}
		if wantPushFEC != "" && e.Operation == l3vpnOpPush && e.FEC == wantPushFEC && e.TableID != nil && *e.TableID == wantTable {
			if !slices.Equal(e.OutLabels, wantPushLabels) {
				return fmt.Errorf("push %s table %d has out-labels %v, want %v", wantPushFEC, wantTable, e.OutLabels, wantPushLabels)
			}
			foundPush = true
		}
	}
	if !foundPop {
		return fmt.Errorf("missing pop entry for in-label %d in table %d", wantPopLabel, wantTable)
	}
	if wantPushFEC != "" && !foundPush {
		return fmt.Errorf("missing push entry for %s in table %d", wantPushFEC, wantTable)
	}
	return nil
}
