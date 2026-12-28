// Design: docs/architecture/mpls/mpls-kernel.md -- VPP stub L3VPN PE control-plane functional fixture
// Design: docs/architecture/plugin/rib-storage-design.md -- dual-stack PE VRF OpPop and ::ffff: next-hop unmapping
// Related: register_l3vpn_pe.go -- fixture registrations
// Related: l3vpn_pe_fixture.go -- shared BGP backbone peer and CLI JSON verification helpers

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppL3VPNPEDriverName  = "vpp/vpp-ni-l3vpn-pe"
	vppL3VPNPETable       = uint32(1000)
	vppL3VPNPEV4Prefix    = "10.99.0.0/24"
	vppL3VPNPEV6Prefix    = "2001:db8:99::/48"
	vppL3VPNPEUnmatched   = fibWithholdPrefix
	vppMsgMPLSTableAddDel = "mpls_table_add_del"
	vppMsgMPLSRouteAddDel = "mpls_route_add_del"
)

func vppL3VPNPEConfig(socket string, bgpPort int) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n").
		Str("bus {\n").
		Str("\tendpoint bgp-rib { internal bgp-rib; }\n").
		Str("\tendpoint rib { internal rib; }\n").
		Str("}\n").
		Str("vpp { enabled true; external true; api-socket ").Str(socket).Str("; lcp { enabled false; } }\n").
		Str("connected {}\n").
		Str("interface {\n").
		Str("\tbackend vpp;\n").
		Str("\tdummy vpp-core0 { unit 0 { ipv4 { address [ 192.0.2.254/24 ]; } } }\n").
		Str("\tdummy vpp-cust0 { unit 0 { ipv4 { address [ 192.0.10.254/24 ]; } } }\n").
		Str("}\n").
		Str("fib { vpp { } }\n").
		Str("network {\n").
		Str("\tinstance ").Str(l3vpnPEVRFNameCustA).Str(" {\n").
		Str("\t\ttable ").Uint32(vppL3VPNPETable).Str(";\n").
		Str("\t\troute-distinguisher ").Str(l3vpnPERDCustA).Str(";\n").
		Str("\t\troute-target { both [ ").Str(l3vpnPERTCustA).Str(" ]; }\n").
		Str("\t\tinterface [ vpp-cust0 ];\n").
		Str("\t\tbgp { router-id 10.1.0.1; session { asn { local ").Uint32(l3vpnPEASLocal).Str("; } } }\n").
		Str("\t}\n").
		Str("}\n").
		Str("bgp {\n").
		Str("\trouter-id 10.0.0.1;\n").
		Str("\tsession { asn { local ").Uint32(l3vpnPEASLocal).Str("; } }\n").
		Str("\tpeer bb {\n").
		Str("\t\tconnection {\n").
		Str("\t\t\tlocal { ip 127.0.0.1; accept false; }\n").
		Str("\t\t\tremote { ip 127.0.0.1; port ").Int(int64(bgpPort)).Str("; }\n").
		Str("\t\t}\n").
		Str("\t\tsession {\n").
		Str("\t\t\tasn { remote ").Uint32(l3vpnPEASLocal).Str("; }\n").
		Str("\t\t\tfamily {\n").
		Str("\t\t\t\tipv4/unicast { prefix { maximum 1000; } }\n").
		Str("\t\t\t\tipv4/mpls-label { prefix { maximum 1000; } }\n").
		Str("\t\t\t\tipv4/mpls-vpn { prefix { maximum 1000; } }\n").
		Str("\t\t\t\tipv6/mpls-vpn { prefix { maximum 1000; } }\n").
		Str("\t\t\t}\n").
		Str("\t\t\tcapability { graceful-restart disable; }\n").
		Str("\t\t}\n").
		Str("\t\tfilter { import { final accept; } export { final accept; } }\n").
		Str("\t}\n").
		Str("}\n")
	return tb.String()
}

func vppL3VPNPEDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: vpp/vpp-ni-l3vpn-pe <bgp-port>")
	}
	bgpPort, err := parsePort(args, 0)
	if err != nil {
		return fmt.Errorf("invalid bgp port: %w", err)
	}

	dir, socket, logPath, err := vppWorkPaths("vpp-l3vpn-pe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	login, err := vppForwardingShowLogin(ctx)
	if err != nil {
		return err
	}
	stub, err := startVPPStub(ctx, socket, logPath, 90)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(stub, 2*time.Second)
	if !waitForFile(ctx, socket, WaitAttempts(20, 50*time.Millisecond, 100), 50*time.Millisecond) {
		return errors.New("stub socket did not appear")
	}

	peerSrv, err := startL3VPNPEPeerServer(ctx, l3vpnPEPeerConfig{
		port:    bgpPort,
		vppOnly: true,
	})
	if err != nil {
		return err
	}
	defer peerSrv.stop()

	addressPath := filepath.Join(dir, "ssh.addr")
	ze, err := startVPPZe(ctx, vppL3VPNPEConfig(socket, bgpPort)+login, map[string]string{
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

	popLabels, err := awaitVPPL3VPNPEStubEvidence(ctx, logPath)
	if err != nil {
		dumpVPPStubSummary(logPath)
		return err
	}

	var stubOK textbuf.Buffer
	stubOK.Str("OK: VPP stub observed dual-stack DEAG pop labels ").
		Uint32(popLabels[0]).Str(", ").Uint32(popLabels[1]).
		Str(" and table ").Uint32(vppL3VPNPETable).Str(" stacked [100, 200] + [100, 300] pushes\n")
	if err := stubOK.StdErr(); err != nil {
		return err
	}

	if !waitForFile(ctx, addressPath, WaitAttempts(20, 50*time.Millisecond, 100), 50*time.Millisecond) {
		return fmt.Errorf("ze never wrote its SSH address to %s", addressPath)
	}
	cliEnv, err := vppL3VPNPECLIEnv(addressPath, dir)
	if err != nil {
		return err
	}

	var niRows []l3vpnNetworkInstanceRow
	if err := l3vpnCLIRunJSON(ctx, cliEnv, "show network instance | json", &niRows); err != nil {
		return err
	}
	if err := l3vpnVerifyNetworkInstanceRow(niRows, l3vpnPEVRFNameCustA, vppL3VPNPETable, l3vpnPERDCustA, []string{l3vpnPERTCustA}, []string{l3vpnPERTCustA}); err != nil {
		return err
	}

	var fwd []mplsfib.ForwardingEntry
	if err := l3vpnCLIRunJSON(ctx, cliEnv, "show mpls forwarding | json", &fwd); err != nil {
		return err
	}
	gotPops, err := l3vpnVerifyForwardingVRFPops(fwd, vppL3VPNPETable, "", 2)
	if err != nil {
		return fmt.Errorf("show mpls forwarding VRF pops: %w", err)
	}
	slices.Sort(gotPops)
	if !slices.Equal(gotPops, popLabels) {
		return fmt.Errorf("show mpls forwarding pop labels %v != stub labels %v", gotPops, popLabels)
	}
	if err := l3vpnVerifyForwardingPush(fwd, vppL3VPNPETable, vppL3VPNPEV4Prefix, []int{int(l3vpnPECoreTransportV4Lbl), int(l3vpnPECustAV4Lbl)}); err != nil {
		return err
	}
	if err := l3vpnVerifyForwardingPush(fwd, vppL3VPNPETable, vppL3VPNPEV6Prefix, []int{int(l3vpnPECoreTransportV4Lbl), int(l3vpnPECustAV6Lbl)}); err != nil {
		return err
	}

	var showOK textbuf.Buffer
	showOK.Str("OK: VPP show network instance + show mpls forwarding verified dual-stack DEAG pops and stacked pushes in table ").
		Uint32(vppL3VPNPETable).Byte('\n')
	return showOK.StdErr()
}

func vppL3VPNPECLIEnv(addressPath, configDir string) ([]string, error) {
	address, err := os.ReadFile(addressPath) //nolint:gosec // fixture workdir file
	if err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(string(address)))
	if err != nil {
		return nil, fmt.Errorf("SSH address %q: %w", address, err)
	}
	return miscEnvironment(map[string]string{
		envSSHHost:     host,
		envSSHPort:     port,
		envSSHUsername: vppForwardingShowUser,
		envSSHPassword: valueSecret,
		envConfigDir:   configDir,
	}), nil
}

func awaitVPPL3VPNPEStubEvidence(ctx context.Context, logPath string) ([]uint32, error) {
	var popLabels []uint32
	var lastErr error
	wantV4Labels := []int{int(l3vpnPECoreTransportV4Lbl), int(l3vpnPECustAV4Lbl)}
	wantV6Labels := []int{int(l3vpnPECoreTransportV4Lbl), int(l3vpnPECustAV6Lbl)}

	ok := Poll(ctx, WaitAttempts(60, 100*time.Millisecond, 150), 100*time.Millisecond, func() bool {
		entries, err := plugin16ReadVPPLog(logPath)
		if err != nil {
			lastErr = err
			return false
		}
		var sawTable0, sawV4Push, sawV6Push bool
		eosMap := make(map[uint32][2]bool)

		for _, entry := range entries {
			if entry.Fields["is_add"] != true {
				continue
			}
			switch entry.Message {
			case vppMsgMPLSTableAddDel:
				if entry.Fields["table_id"] == float64(0) {
					sawTable0 = true
				}
			case vppMsgMPLSRouteAddDel:
				if entry.Fields["table_id"] != float64(0) {
					continue
				}
				lblVal, ok := entry.Fields["label"].(float64)
				if !ok {
					continue
				}
				lbl := uint32(lblVal)
				if lbl < l3vpnPELabelMin {
					continue
				}
				if lbl > l3vpnPELabelMax {
					continue
				}
				seen := eosMap[lbl]
				switch entry.Fields["eos"] {
				case float64(1):
					seen[0] = true
				case float64(0):
					seen[1] = true
				}
				eosMap[lbl] = seen
			case vppMsgIPRouteAddDelV2:
				if entry.Fields["table_id"] == float64(vppL3VPNPETable) && entry.Fields["prefix"] == vppL3VPNPEUnmatched {
					lastErr = fmt.Errorf("unmatched RT prefix %s leaked into VPP table %d", vppL3VPNPEUnmatched, vppL3VPNPETable)
					return false
				}
				if vppEntryIsVRFStackedPush(entry, vppL3VPNPETable, vppL3VPNPEV4Prefix, wantV4Labels) {
					sawV4Push = true
				}
				if vppEntryIsVRFStackedPush(entry, vppL3VPNPETable, vppL3VPNPEV6Prefix, wantV6Labels) {
					sawV6Push = true
				}
			}
		}

		var complete []uint32
		for lbl, pair := range eosMap {
			if pair[0] && pair[1] {
				complete = append(complete, lbl)
			}
		}
		slices.Sort(complete)

		if !sawTable0 {
			lastErr = errors.New("stub missing mpls_table_add_del table 0")
			return false
		}
		if len(complete) < 2 {
			lastErr = fmt.Errorf("stub saw %d complete per-AF DEAG OpPop labels (%v), want 2", len(complete), complete)
			return false
		}
		if !sawV4Push {
			lastErr = fmt.Errorf("stub missing VPP table %d IPv4 stacked push %s %v", vppL3VPNPETable, vppL3VPNPEV4Prefix, wantV4Labels)
			return false
		}
		if !sawV6Push {
			lastErr = fmt.Errorf("stub missing VPP table %d IPv6 stacked push %s %v", vppL3VPNPETable, vppL3VPNPEV6Prefix, wantV6Labels)
			return false
		}
		popLabels = complete
		lastErr = nil
		return true
	})
	if !ok {
		return nil, lastErr
	}
	return popLabels, nil
}

func dumpVPPStubSummary(logPath string) {
	entries, err := plugin16ReadVPPLog(logPath)
	if err != nil {
		return
	}
	var dump textbuf.Buffer
	dump.Str("--- stub non-polling summary (max 200 entries) ---\n")
	printed := 0
	for _, entry := range entries {
		switch entry.Message {
		case "control_ping", "sw_interface_dump", "ip_address_dump":
			continue
		}
		if printed >= 200 {
			dump.Str("... (truncated after 200 non-polling entries)\n")
			break
		}
		dump.Str(entry.Message).Byte(' ')
		if encoded, err := entryFieldsJSON(entry.Fields); err == nil {
			dump.Str(encoded)
		}
		dump.Byte('\n')
		printed++
	}
	dump.Str("--- end stub summary ---\n")
	_ = dump.StdErr() //nolint:errcheck // diagnostic output for an error already being returned
}

func entryFieldsJSON(fields map[string]any) (string, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
