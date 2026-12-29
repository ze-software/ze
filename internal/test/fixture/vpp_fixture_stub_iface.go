// Design: docs/architecture/vpp-host-tuning.md -- VPP interface stub functional fixtures

package fixture

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppMsgCreateLoop         = "create_loopback"
	vppMsgSetMTU             = "sw_interface_set_mtu"
	vppMsgAddDelAddr         = "sw_interface_add_del_address"
	vppMsgIfaceDump          = "sw_interface_dump"
	vppMsgWantIfaceEvents    = "want_interface_events"
	vppMsgGREAddDel          = "gre_tunnel_add_del"
	vppMsgGREDump            = "gre_tunnel_dump"
	vppMsgIPIPAdd            = "ipip_add_tunnel"
	vppMsgIPIPDel            = "ipip_del_tunnel"
	vppMsgIPIPDump           = "ipip_tunnel_dump"
	vppMsgVXLANAddDel        = "vxlan_add_del_tunnel_v3"
	vppMsgVXLANDump          = "vxlan_tunnel_v2_dump"
	vppMsgWGCreate           = "wireguard_interface_create"
	vppMsgWGDelete           = "wireguard_interface_delete"
	vppMsgWGPeerAdd          = "wireguard_peer_add"
	vppMsgWGPeerRemove       = "wireguard_peer_remove"
	vppMsgWGIfaceDump        = "wireguard_interface_dump"
	vppMsgWGPeersDump        = "wireguard_peers_dump"
	vppMsgSpanEnableDisable  = "sw_interface_span_enable_disable"
	vppMsgLCPAddDel          = "lcp_itf_pair_add_del"
	vppMsgLCPGetV2           = "lcp_itf_pair_get_v2"
	vppFieldIsAdd            = "is_add"
	vppFieldMTU              = "mtu"
	vppFieldHasPrivateKey    = "has_private_key"
	vppFieldHasPublicKey     = "has_public_key"
	vppFieldPeerIndex        = "peer_index"
	vppFieldHostIfName       = "host_if_name"
	vppFieldVNI              = "vni"
	vppStubIfacePollDelay    = 100 * time.Millisecond
	vppStubIfaceNameLo0      = "lo0"
	vppStubIfaceTunnelMTURef = "10.30.0.2"
	vppStubWGPrivateKey      = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
	vppStubWGPrivateKeyHex   = "0101010101010101"
	vppStubWGPeerPublicKey   = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI="
)

func vppBoolField(entry plugin16VPPEntry, key string) (bool, bool) {
	v, ok := entry.Fields[key].(bool)
	return v, ok
}

func vppDistinctPositiveIndices(a, b, c int) bool {
	return a > 0 && b > 0 && c > 0 && a != b && a != c && b != c
}

func vppNumberField(entry plugin16VPPEntry, key string) (int, bool) {
	v, ok := entry.Fields[key].(float64)
	return int(v), ok
}

func vppEntriesAfter(logPath string, offset int) ([]plugin16VPPEntry, error) {
	entries, err := plugin16ReadVPPLog(logPath)
	if err != nil {
		return nil, err
	}
	if offset >= len(entries) {
		return nil, nil
	}
	return entries[offset:], nil
}

func vppWaitEntryAfter(ctx context.Context, logPath string, offset, percent, fallback int, what string, pred func(plugin16VPPEntry) bool) (plugin16VPPEntry, error) {
	const delay = 100 * time.Millisecond
	var matched plugin16VPPEntry
	var readErr error
	found := Poll(ctx, WaitAttempts(percent, delay, fallback), delay, func() bool {
		slice, err := vppEntriesAfter(logPath, offset)
		if err != nil {
			readErr = err
			return true
		}
		for _, entry := range slice {
			if pred(entry) {
				matched = entry
				return true
			}
		}
		return false
	})
	if readErr != nil {
		return plugin16VPPEntry{}, readErr
	}
	if !found {
		entries, _ := plugin16ReadVPPLog(logPath)
		return plugin16VPPEntry{}, fmt.Errorf("timed out waiting for %s (log entries=%d)", what, len(entries))
	}
	return matched, nil
}

type vppIfaceConfigOpts struct {
	sshPort         int
	lcpEnabled      bool
	wireguardPlugin bool
	mtuReference    string
}

func appendVPPEnvAndSSHHeader(tb *textbuf.Buffer, sshPort int) {
	appendVPPEnvHeader(tb, sshPort, "")
}

func appendVPPEnvHeader(tb *textbuf.Buffer, sshPort int, mtuReference string) {
	if sshPort > 0 {
		tb.Str("system {\n\tauthentication {\n\t\tuser ").Str(vppBatchingAdminUser).
			Str(" {\n\t\t\tpassword \"").Str(lsTestPasswordHash).
			Str("\";\n\t\t}\n\t}\n}\nenvironment {\n\tssh {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip ").
			Str(addrLoopback).Str(";\n\t\t\tport ").Int(int64(sshPort)).
			Str(";\n\t\t}\n\t}\n")
		if mtuReference != "" {
			tb.Str("\tmtu {\n\t\treference-address ").Str(mtuReference).Str(";\n\t}\n")
		}
		tb.Str("}\n\n")
		return
	}
	if mtuReference != "" {
		tb.Str("environment {\n\tmtu {\n\t\treference-address ").Str(mtuReference).Str(";\n\t}\n}\n\n")
		return
	}
	tb.Str("environment {\n}\n\n")
}

func vppIfaceBaseConfig(socket string, opts vppIfaceConfigOpts, body string) string {
	var tb textbuf.Buffer
	appendVPPEnvHeader(&tb, opts.sshPort, opts.mtuReference)
	tb.Str("bgp {\n\trouter-id 10.0.0.1;\n\tsession { asn { local 65533; } }\n}\n\n")
	tb.Str("vpp {\n\tenabled true;\n\tapi-socket ").Str(socket).
		Str(";\n\tlcp { enabled ")
	if opts.lcpEnabled {
		tb.Str("true")
	} else {
		tb.Str("false")
	}
	tb.Str("; }\n")
	if opts.wireguardPlugin {
		tb.Str("\tplugins { wireguard true; }\n")
	}
	tb.Str("}\n\n").Str(body)
	return tb.String()
}

func vppBundleZeEnv(bundle *vppStubBundle, overrides map[string]string) map[string]string {
	merged := make(map[string]string, len(overrides)+4)
	if bundle != nil {
		maps.Copy(merged, bundle.envValues())
	}
	maps.Copy(merged, overrides)
	return merged
}

// vppIfaceLoopbackStubDriver exercises dummy loopback create, MTU, flags,
// address assignment, and `show interface` readback via sw_interface_dump.
func vppIfaceLoopbackStubDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vpp/vpp-iface-loopback <ssh-port>, got %d args", len(args))
	}
	sshPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[0], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-iface-loopback-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 60, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	cliEnv, err := vppInitSSHCLI(ctx, dir, sshPort)
	if err != nil {
		return err
	}

	cfg := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, `interface {
	backend vpp;
	dummy lo0 {
		mtu 1500;
		unit 0 {
			ipv4 {
				address [ 10.1.0.1/24 ];
			}
		}
	}
}
`)
	ze, err := startVPPZe(ctx, cfg, vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:         dir,
		vppEnvXDGDataHome:    dir,
		envLogVPP:            logLevelInfo,
		envLogInterface:      logLevelInfo,
		envLogBGP:            logLevelWarn,
		envSSHPasswordDotted: valueTestPassword,
		envSSHUsername:       vppBatchingAdminUser,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgCreateLoop, func(e plugin16VPPEntry) bool {
		idx, ok := vppNumberField(e, vppFieldSwIfIndex)
		return e.Message == vppMsgCreateLoop && ok && idx > 0
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgSetMTU, func(e plugin16VPPEntry) bool {
		if e.Message != vppMsgSetMTU {
			return false
		}
		mtus, ok := e.Fields[vppFieldMTU].([]any)
		if !ok {
			return false
		}
		if len(mtus) == 0 {
			return false
		}
		l3, ok := mtus[0].(float64)
		return ok && int(l3) == 1500
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgSetFlags, func(e plugin16VPPEntry) bool {
		f, ok := vppNumberField(e, vppFieldFlags)
		return e.Message == vppMsgSetFlags && ok && f == 1
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgAddDelAddr, func(e plugin16VPPEntry) bool {
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		return e.Message == vppMsgAddDelAddr && ok && isAdd
	}); err != nil {
		return err
	}

	var showOut string
	if !Poll(ctx, WaitAttempts(20, vppStubIfacePollDelay, 120), vppStubIfacePollDelay, func() bool {
		code, stdout, _, runErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", "show interface | json")
		if runErr != nil {
			return false
		}
		if code != 0 {
			return false
		}
		showOut = stdout
		return strings.Contains(stdout, vppStubIfaceNameLo0) && strings.Contains(stdout, "10.1.0.1")
	}) {
		return fmt.Errorf("show interface did not report lo0 with 10.1.0.1: %s", showOut)
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 10, 50, vppMsgIfaceDump, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgIfaceDump
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: dummy loopback lifecycle, MTU, flags, address, and sw_interface_dump verified with zero unhandled")
	return nil
}

// vppIfaceTunnelStubDriver verifies GRE, IPIP, and VXLAN tunnel creation with
// distinct sw_if_index allocation, dump reconciliation on reload, and deletion.
func vppIfaceTunnelStubDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-iface-tunnel takes no arguments")
	}
	dir, socket, log, err := vppWorkPaths("vpp-iface-tunnel-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 90, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	tunnelsStanzas := `interface {
	backend vpp;
	dummy lo0 {
		unit 0 {
			ipv4 {
				address [ 10.30.0.1/24 ];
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
	}`
	tunnelsBody := tunnelsStanzas + "\n}\n"
	tunnelsReloadBody := tunnelsStanzas + `
	dummy lo-reload {
		unit 0 {
			ipv4 {
				address [ 10.39.0.1/24 ];
			}
		}
	}
}
`
	loginCfg, err := vppForwardingShowLogin(ctx)
	if err != nil {
		return err
	}
	readyFile := filepath.Join(dir, "ready")
	sshAddrFile := filepath.Join(dir, "ssh.addr")
	tunnelsConfig := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{mtuReference: vppStubIfaceTunnelMTURef}, tunnelsBody) + loginCfg
	ze, err := startVPPZe(ctx, tunnelsConfig, vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:    dir,
		envReadyFile:    readyFile,
		envSSHEphemeral: sshAddrFile,
		envLogVPP:       logLevelInfo,
		envLogInterface: logLevelInfo,
		envLogBGP:       logLevelWarn,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	for _, file := range []string{readyFile, sshAddrFile} {
		if !waitForFile(ctx, file, WaitAttempts(30, vppStubIfacePollDelay, 250), vppStubIfacePollDelay) {
			return fmt.Errorf("ze did not write %s (output=%s)", file, ze.output.String())
		}
	}
	if err := vppWaitConnected(ctx, ze, log); err != nil {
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
		vni, vniOK := vppNumberField(e, vppFieldVNI)
		return e.Message == vppMsgVXLANAddDel && ok && isAdd && vniOK && vni == 100
	})
	if err != nil {
		return err
	}

	greIdx, _ := vppNumberField(greEntry, vppFieldSwIfIndex)
	ipipIdx, _ := vppNumberField(ipipEntry, vppFieldSwIfIndex)
	vxlanIdx, _ := vppNumberField(vxlanEntry, vppFieldSwIfIndex)
	if !vppDistinctPositiveIndices(greIdx, ipipIdx, vxlanIdx) {
		return fmt.Errorf("expected distinct non-zero sw_if_index values: gre=%d ipip=%d vxlan=%d", greIdx, ipipIdx, vxlanIdx)
	}

	// Reload on the live daemon + live stub adding an unrelated loopback (no
	// duplicate tunnel creates), then query `show mtu` over SSH so GetTunnelInfo
	// exercises gre_tunnel_dump / ipip_tunnel_dump / vxlan_tunnel_v2_dump.
	beforeReload, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	reloadOff := len(beforeReload)
	if err := vppReloadConfig(ctx, ze, dir, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{mtuReference: vppStubIfaceTunnelMTURef}, tunnelsReloadBody)+loginCfg, false); err != nil {
		return err
	}
	rawAddr, err := os.ReadFile(sshAddrFile) //nolint:gosec // fixture-owned ephemeral SSH address file
	if err != nil {
		return err
	}
	sshHost, sshPort, err := net.SplitHostPort(strings.TrimSpace(string(rawAddr)))
	if err != nil {
		return fmt.Errorf("parse ssh address %q: %w", rawAddr, err)
	}
	cliEnv := childEnvironment(daemonEnvironment(os.Environ(), dir, daemonStoreMemory), map[string]string{
		vppEnvXDGDataHome: dir,
		envSSHHost:        sshHost,
		envSSHPort:        sshPort,
		envSSHUsername:    vppForwardingShowUser,
		envSSHPassword:    valueSecret,
	})
	if code, stdout, stderr, runErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", "show mtu"); runErr != nil {
		return fmt.Errorf("show mtu: %w (%s)", runErr, stderr)
	} else if code != 0 {
		return fmt.Errorf("show mtu exited %d: %s%s", code, stdout, stderr)
	}
	for _, msg := range []string{vppMsgGREDump, vppMsgIPIPDump, vppMsgVXLANDump} {
		target := msg
		if _, err := vppWaitEntryAfter(ctx, log, reloadOff, 15, 100, target, func(e plugin16VPPEntry) bool {
			return e.Message == target
		}); err != nil {
			return err
		}
	}

	// Reload removing gre0, ipip0, and vxlan0 while keeping replacement GRE and
	// VXLAN tunnels so gre_plugin.so and vxlan_plugin.so stay loaded without a
	// VPP manager restart.
	beforeDel, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	delOffset := len(beforeDel)
	noTunnelsBody := `interface {
	backend vpp;
	dummy lo0 {
		unit 0 {
			ipv4 {
				address [ 10.30.0.1/24 ];
			}
		}
	}
	tunnel gre1 {
		encapsulation {
			gre {
				local { ip 10.30.0.1; }
				remote { ip 10.30.0.5; }
			}
		}
		unit 0 {
			ipv4 {
				address [ 10.34.0.1/30 ];
			}
		}
	}
	tunnel vxlan1 {
		encapsulation {
			vxlan {
				local { ip 10.30.0.1; }
				remote { ip 10.30.0.6; }
				vni 200;
			}
		}
		unit 0 {
			ipv4 {
				address [ 10.35.0.1/30 ];
			}
		}
	}
}
`
	if err := vppReloadConfig(ctx, ze, dir, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{mtuReference: vppStubIfaceTunnelMTURef}, noTunnelsBody)+loginCfg, false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, delOffset, 15, 100, "gre delete", func(e plugin16VPPEntry) bool {
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		return e.Message == vppMsgGREAddDel && ok && !isAdd
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, delOffset, 15, 100, "ipip delete", func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgIPIPDel
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, delOffset, 15, 100, "vxlan delete", func(e plugin16VPPEntry) bool {
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		return e.Message == vppMsgVXLANAddDel && ok && !isAdd
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: GRE, IPIP, and VXLAN create, dump reconciliation, and delete verified with zero unhandled")
	return nil
}

// vppIfaceWireguardStubDriver verifies WireGuard interface creation, peer add,
// dumps, clean teardown, and that private key secret material never enters JSONL.
func vppIfaceWireguardStubDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-iface-wireguard takes no arguments")
	}
	dir, socket, log, err := vppWorkPaths("vpp-iface-wg-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 90, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	var wgBuf textbuf.Buffer
	wgBuf.Str("interface {\n\tbackend vpp;\n\tdummy lo0 {\n\t\tunit 0 {\n\t\t\tipv4 {\n\t\t\t\taddress [ 10.40.0.1/24 ];\n\t\t\t}\n\t\t}\n\t}\n\twireguard wg0 {\n\t\tsource-address 10.40.0.1;\n\t\tlisten-port 51820;\n\t\tprivate-key ").
		Quoted(vppStubWGPrivateKey).Str(";\n\t\tpeer p1 {\n\t\t\tpublic-key ").
		Quoted(vppStubWGPeerPublicKey).Str(";\n\t\t\tendpoint {\n\t\t\t\tip 10.40.0.2;\n\t\t\t\tport 51820;\n\t\t\t}\n\t\t\tallowed-ips [ 10.41.0.0/24 ];\n\t\t}\n\t}\n")
	wgBody := wgBuf.String() + "}\n"

	readyFile := filepath.Join(dir, "ready")
	ze, err := startVPPZe(ctx, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{wireguardPlugin: true}, wgBody), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:    dir,
		envReadyFile:    readyFile,
		envLogVPP:       logLevelInfo,
		envLogInterface: logLevelInfo,
		envLogBGP:       logLevelWarn,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if !waitForFile(ctx, readyFile, WaitAttempts(30, vppStubIfacePollDelay, 250), vppStubIfacePollDelay) {
		return fmt.Errorf("ze did not write %s (output=%s)", readyFile, ze.output.String())
	}
	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgWGCreate, func(e plugin16VPPEntry) bool {
		hasPriv, ok := vppBoolField(e, vppFieldHasPrivateKey)
		return e.Message == vppMsgWGCreate && ok && hasPriv
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgWGPeerAdd, func(e plugin16VPPEntry) bool {
		_, peerIdxOK := vppNumberField(e, vppFieldPeerIndex)
		hasPub, pubOK := vppBoolField(e, vppFieldHasPublicKey)
		return e.Message == vppMsgWGPeerAdd && peerIdxOK && pubOK && hasPub
	}); err != nil {
		return err
	}

	// Reload removing peer p1 while keeping wg0 -> wireguardNeedsWrite exercises
	// wireguard_interface_dump and wireguard_peers_dump, then ConfigureWireguardDevice
	// issues wireguard_peer_remove.
	beforePeerDel, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	peerDelOffset := len(beforePeerDel)
	var noPeerBuf textbuf.Buffer
	noPeerBuf.Str("interface {\n\tbackend vpp;\n\tdummy lo0 {\n\t\tunit 0 {\n\t\t\tipv4 {\n\t\t\t\taddress [ 10.40.0.1/24 ];\n\t\t\t}\n\t\t}\n\t}\n\twireguard wg0 {\n\t\tsource-address 10.40.0.1;\n\t\tlisten-port 51820;\n\t\tprivate-key ").
		Quoted(vppStubWGPrivateKey).Str(";\n\t}\n}\n")
	if err := vppReloadConfig(ctx, ze, dir, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{wireguardPlugin: true}, noPeerBuf.String()), false); err != nil {
		return err
	}
	for _, msg := range []string{vppMsgWGIfaceDump, vppMsgWGPeersDump, vppMsgWGPeerRemove} {
		target := msg
		if _, err := vppWaitEntryAfter(ctx, log, peerDelOffset, 15, 100, target, func(e plugin16VPPEntry) bool {
			return e.Message == target
		}); err != nil {
			return err
		}
	}

	// Reload removing wg0 completely -> assert wireguard_interface_delete.
	beforeDel, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	delOffset := len(beforeDel)
	noWGBody := `interface {
	backend vpp;
	dummy lo0 {
		unit 0 {
			ipv4 {
				address [ 10.40.0.1/24 ];
			}
		}
	}
}
`
	if err := vppReloadConfig(ctx, ze, dir, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{wireguardPlugin: true}, noWGBody), false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, delOffset, 15, 100, vppMsgWGDelete, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgWGDelete
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}

	rawLog, readErr := os.ReadFile(log) //nolint:gosec // fixture scratch log
	if readErr != nil {
		return readErr
	}
	logText := string(rawLog)
	if strings.Contains(logText, vppStubWGPrivateKey) {
		return errors.New("WireGuard base64 private key leaked into stub JSONL log")
	}
	if strings.Contains(strings.ToLower(logText), vppStubWGPrivateKeyHex) {
		return errors.New("WireGuard raw private key bytes leaked into stub JSONL log")
	}
	fmt.Fprintln(os.Stderr, "OK: WireGuard create, peer add, dumps, teardown, and key-secrecy verified with zero unhandled")
	return nil
}

// vppIfaceMirrorLCPStubDriver verifies SPAN mirror programming and LCP pair
// creation/readback on Linux.
func vppIfaceMirrorLCPStubDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-iface-mirror-lcp takes no arguments")
	}
	dir, socket, log, err := vppWorkPaths("vpp-iface-mirror-lcp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 60, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	mirrorBody := `interface {
	backend vpp;
	dummy lo0 {
		unit 0 {
			mirror {
				ingress span0;
			}
			ipv4 {
				address [ 10.70.0.1/24 ];
			}
		}
	}
	dummy span0 {
		unit 0 {
			ipv4 {
				address [ 10.70.1.1/24 ];
			}
		}
	}
}
`
	ze, err := startVPPZe(ctx, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{lcpEnabled: true}, mirrorBody), vppBundleZeEnv(bundle, map[string]string{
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
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgSpanEnableDisable, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgSpanEnableDisable
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgLCPAddDel, func(e plugin16VPPEntry) bool {
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		hostName, nameOK := e.Fields[vppFieldHostIfName].(string)
		return e.Message == vppMsgLCPAddDel && ok && isAdd && nameOK && hostName != ""
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 15, 100, vppMsgLCPGetV2, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgLCPGetV2
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: SPAN mirror and LCP pair add/get verified with zero unhandled")
	return nil
}

// vppIfaceMonitorEventStubDriver proves want_interface_events arms the VPP
// stub and sw_interface_event drives Ze's EventBus interface up/down events.
func vppIfaceMonitorEventStubDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-iface-monitor-event takes no arguments")
	}
	dir, socket, log, err := vppWorkPaths("vpp-iface-monitor-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 90, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	eventLog := filepath.Join(dir, "iface-events.jsonl")
	var busBuf textbuf.Buffer
	busBuf.Str("bus { endpoint iface-mon-obs { external { run \"le test fixture ").
		Str(vppFWObserverFixture).Byte(' ').Str(eventLog).
		Str("\"; } encoding json; } }\n\n")
	busLine := busBuf.String()
	upBody := busLine + `interface {
	backend vpp;
	dummy lo0 {
		unit 0 {
			ipv4 {
				address [ 10.60.0.1/24 ];
			}
		}
	}
}
`
	downBody := busLine + `interface {
	backend vpp;
	dummy lo0 {
		disable;
		unit 0 {
			ipv4 {
				address [ 10.60.0.1/24 ];
			}
		}
	}
}
`
	ze, err := startVPPZe(ctx, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{}, downBody), vppBundleZeEnv(bundle, map[string]string{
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
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgWantIfaceEvents, func(e plugin16VPPEntry) bool {
		enabled, ok := vppBoolField(e, "enable")
		return e.Message == vppMsgWantIfaceEvents && ok && enabled
	}); err != nil {
		return err
	}

	// Enable lo0 via reload -> stub pushes sw_interface_event(ADMIN_UP) -> EventBus emits interface/up.
	if err := vppReloadConfig(ctx, ze, dir, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{}, upBody), false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 15, 100, "flags=1", func(e plugin16VPPEntry) bool {
		f, ok := vppNumberField(e, vppFieldFlags)
		return e.Message == vppMsgSetFlags && ok && f == 1
	}); err != nil {
		return err
	}
	if !Poll(ctx, WaitAttempts(20, vppStubIfacePollDelay, 120), vppStubIfacePollDelay, func() bool {
		events, readErr := vppFWReadIfaceEvents(eventLog)
		if readErr != nil {
			return false
		}
		for _, ev := range events {
			if ev.Event == "up" && ev.Name == vppStubIfaceNameLo0 {
				return true
			}
		}
		return false
	}) {
		events, _ := vppFWReadIfaceEvents(eventLog)
		return fmt.Errorf("observer never recorded interface/up for lo0 after enable (%v)", events)
	}

	// Disable lo0 via reload -> verify delete_loopback tears down cleanly
	// (Ze intentionally suppresses EventDown on its own DeleteInterface via consumeReleased).
	beforeDown, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	downOffset := len(beforeDown)
	if err := vppReloadConfig(ctx, ze, dir, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{}, downBody), false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, downOffset, 15, 100, vppMsgDeleteLoopback, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgDeleteLoopback
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: want_interface_events armed and sw_interface_event interface/up propagation verified with zero unhandled")
	return nil
}
