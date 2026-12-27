// Design: docs/architecture/mpls/mpls-kernel.md -- VPP stub L3VPN dataplane functional fixture
// Related: register_l3vpn_dataplane.go -- fixture registrations
// Related: l3vpn_dataplane_fixture.go -- shared L3VPN route and MPLS entry helpers

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	vppL3VPNDriverName   = "vpp/vpp-ni-l3vpn-dataplane"
	vppL3VPNProducerName = "vpp/vpp-ni-l3vpn-dataplane-producer"
	vppL3VPNEndpointName = "l3vpn-vpp-producer"
)

func vppL3VPNConfig(socket, triggerFile, doneFile string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n").
		Str("bus {\n").
		Str("\tendpoint rib { internal rib; }\n").
		Str("\tendpoint ").Str(vppL3VPNEndpointName).Str(" {\n").
		Str("\t\texternal {\n").
		Str("\t\t\trun \"le test fixture ").Str(vppL3VPNProducerName).Byte(' ').
		Str(triggerFile).Byte(' ').Str(doneFile).Str("\";\n").
		Str("\t\t}\n").
		Str("\t\tencoding json;\n").
		Str("\t}\n").
		Str("}\n").
		Str("vpp { enabled true; external true; api-socket ").Str(socket).Str("; lcp { enabled false; } }\n").
		Str("interface { backend vpp; }\n").
		Str("fib { vpp { } }\n")
	return tb.String()
}

func vppL3VPNDataplaneProducer(ctx context.Context, args []string) error {
	if sdk.QueryModeRequested() {
		return busRunPlugin(ctx, vppL3VPNEndpointName, l3vpnProducerReg(), nil, nil)
	}
	if len(args) != 2 {
		return errors.New("usage: vpp/vpp-ni-l3vpn-dataplane-producer <trigger-file> <done-file>")
	}
	triggerFile, doneFile := args[0], args[1]
	return busRunPlugin(ctx, vppL3VPNEndpointName, l3vpnProducerReg(), nil, func(ctx context.Context, p *sdk.Plugin) error {
		if err := l3vpnInstallRoutes(ctx, p, l3vpnVPPTable, "", true); err != nil {
			return err
		}
		if err := busPollFile(ctx, triggerFile); err != nil {
			return fmt.Errorf("wait for VPP L3VPN trigger: %w", err)
		}
		if err := l3vpnEmitVRFPop(ctx, p, l3vpnVPPTable, l3vpnPopLabel, l3vpnVRFFECPrefix); err != nil {
			return err
		}
		return busWriteAtomicFile(doneFile, "done\n")
	})
}

func vppL3VPNDataplaneDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-ni-l3vpn-dataplane takes no arguments")
	}
	dir, socket, logPath, err := vppWorkPaths("vpp-l3vpn-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	login, err := vppForwardingShowLogin(ctx)
	if err != nil {
		return err
	}
	stub, err := startVPPStub(ctx, socket, logPath, 60)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(stub, 2*time.Second)
	if !waitForFile(ctx, socket, WaitAttempts(20, 50*time.Millisecond, 100), 50*time.Millisecond) {
		return errors.New("stub socket did not appear")
	}

	triggerFile := filepath.Join(dir, "l3vpn-pop.trigger")
	doneFile := filepath.Join(dir, "l3vpn-pop.done")
	addressPath := filepath.Join(dir, "ssh.addr")

	ze, err := startVPPZe(ctx, vppL3VPNConfig(socket, triggerFile, doneFile)+login, map[string]string{
		envConfigDir:    dir,
		envSSHEphemeral: addressPath,
		envLogVPP:       logLevelInfo,
		envLogFIBVPP:    logLevelDebug,
		envLogBGP:       logLevelWarn,
	})
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	// Wait for sysrib -> fib-vpp to install VRF table 1000 push with stacked
	// [100, 200] labels; this also proves fib-vpp's VPP writer and mplsBackend
	// are open before we trigger the (mpls-fib, entry) VRF OpPop emit.
	wantLabels := []int{int(l3vpnTransportLabel), int(l3vpnVPNLabel)}
	_, pushSeen, err := vppWaitLogEntry(ctx, logPath, 30, 100*time.Millisecond, 150, func(entry plugin16VPPEntry) bool {
		return vppEntryIsVRFStackedPush(entry, l3vpnVPPTable, l3vpnVRFFECPrefix, wantLabels)
	})
	if err != nil {
		return err
	}
	if !pushSeen {
		dumpVPPStubLog(logPath)
		return fmt.Errorf("stub never observed ip_route_add_del_v2 in table %d for %s with labels %v",
			l3vpnVPPTable, l3vpnVRFFECPrefix, wantLabels)
	}
	var pushOK textbuf.Buffer
	pushOK.Str("OK: fib-vpp installed VRF table ").Uint32(l3vpnVPPTable).Str(" push ").Str(l3vpnVRFFECPrefix).
		Str(" with stacked labels [").Uint32(l3vpnTransportLabel).Str(", ").Uint32(l3vpnVPNLabel).Str("]\n")
	if err := pushOK.StdErr(); err != nil {
		return err
	}

	if err := busWriteAtomicFile(triggerFile, "go\n"); err != nil {
		return err
	}
	if err := busPollFile(ctx, doneFile); err != nil {
		return err
	}

	if err := awaitVPPStubMPLSDEAGPop(ctx, logPath, l3vpnPopLabel); err != nil {
		dumpVPPStubLog(logPath)
		return err
	}
	var popOK textbuf.Buffer
	popOK.Str("OK: fib-vpp installed VRF ").Uint32(l3vpnVPPTable).Str(" DEAG pop label ").Uint32(l3vpnPopLabel).
		Str(" (eos 1 and eos 0 in table 0)\n")
	if err := popOK.StdErr(); err != nil {
		return err
	}

	if !waitForFile(ctx, addressPath, WaitAttempts(20, 50*time.Millisecond, 100), 50*time.Millisecond) {
		return fmt.Errorf("ze never wrote its SSH address to %s", addressPath)
	}
	entries, err := vppForwardingShowEntries(ctx, addressPath, dir)
	if err != nil {
		return err
	}
	if !vppEntriesHaveVRFPop(entries, l3vpnPopLabel, l3vpnVPPTable) {
		return fmt.Errorf("show mpls forwarding on vpp did not return pop in-label=%d table-id=%d: %v",
			l3vpnPopLabel, l3vpnVPPTable, entries)
	}
	var showOK textbuf.Buffer
	showOK.Str("OK: show mpls forwarding returned VRF pop in-label=").Uint32(l3vpnPopLabel).
		Str(" table-id=").Uint32(l3vpnVPPTable).Byte('\n')
	return showOK.StdErr()
}

func vppEntryIsVRFStackedPush(entry plugin16VPPEntry, wantTable uint32, wantPrefix string, wantLabels []int) bool {
	if entry.Message != vppMsgIPRouteAddDelV2 {
		return false
	}
	if entry.Fields["is_add"] != true {
		return false
	}
	if entry.Fields["table_id"] != float64(wantTable) {
		return false
	}
	if entry.Fields["prefix"] != wantPrefix {
		return false
	}
	rawLabels, ok := entry.Fields["labels"].([]any)
	if !ok {
		return false
	}
	if len(rawLabels) != len(wantLabels) {
		return false
	}
	gotLabels := make([]int, len(rawLabels))
	for i, v := range rawLabels {
		num, isNum := v.(float64)
		if !isNum {
			return false
		}
		gotLabels[i] = int(num)
	}
	return slices.Equal(gotLabels, wantLabels)
}

func awaitVPPStubMPLSDEAGPop(ctx context.Context, logPath string, label uint32) error {
	var eos1, eos0, table0 bool
	var readErr error
	matched := Poll(ctx, WaitAttempts(30, 100*time.Millisecond, 150), 100*time.Millisecond, func() bool {
		entries, err := plugin16ReadVPPLog(logPath)
		if err != nil {
			readErr = err
			return true
		}
		eos1, eos0, table0 = false, false, false
		for _, entry := range entries {
			if entry.Fields["is_add"] != true {
				continue
			}
			if entry.Message == "mpls_table_add_del" && entry.Fields["table_id"] == float64(0) {
				table0 = true
				continue
			}
			if entry.Message != "mpls_route_add_del" {
				continue
			}
			if entry.Fields["table_id"] != float64(0) {
				continue
			}
			if entry.Fields["label"] != float64(label) {
				continue
			}
			switch entry.Fields["eos"] {
			case float64(1):
				eos1 = true
			case float64(0):
				eos0 = true
			}
		}
		return table0 && eos1 && eos0
	})
	if readErr != nil {
		return readErr
	}
	if !matched {
		return fmt.Errorf("stub missing VPP MPLS DEAG pop for label %d (table0=%v eos1=%v eos0=%v)",
			label, table0, eos1, eos0)
	}
	return nil
}

func vppEntriesHaveVRFPop(entries []map[string]any, label, vrfTable uint32) bool {
	for _, entry := range entries {
		if entry["in-label"] != float64(label) {
			continue
		}
		if entry["operation"] != l3vpnOpPop {
			continue
		}
		if entry["table-id"] != float64(vrfTable) {
			continue
		}
		if out, hasOut := entry["out-labels"]; hasOut && out != nil {
			continue
		}
		return true
	}
	return false
}
