//go:build integration && linux && ze_vpp

// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- live VPP v26.06 FibPath.Preference primary/backup failover proof
// Related: backend.go -- govppBackend.addRichRoute, fibPathPreferencePrimary, fibPathPreferenceBackup
// Related: l3vpn_deployment_integration_linux_test.go -- shared VPP container and packet-generator helpers

package fibvpp

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"

	"github.com/ze-software/ze/internal/component/iface"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	vppBackupIngressPG = "pg0"
	vppBackupPrimaryPG = "pg1"
	vppBackupAltPG     = "pg2"

	vppBackupIngressMAC = "02:fe:00:00:00:01"
	vppBackupSenderMAC  = "02:fe:00:00:00:02"
	vppBackupPrimaryMAC = "02:fe:00:00:00:11"
	vppBackupPriNHMAC   = "02:fe:00:00:00:12"
	vppBackupAltMAC     = "02:fe:00:00:00:21"
	vppBackupAltNHMAC   = "02:fe:00:00:00:22"
)

// TestVPPFibBackupFailoverDeployment proves live VPP v26.06 LFA backup
// programming and data-plane failover via FibPath.Preference against
// ze-vpp-deployment:latest:
//  1. ip_route_add_del_v2 installs both Preference=0 primary (10.10.1.2 on pg1)
//     and Preference=1 backup (10.10.2.2 on pg2) for 198.51.100.0/24.
//  2. Steady-state probe packets injected on pg0 forward ONLY out pg1 (zero
//     packets out pg2).
//  3. After SwInterfaceSetFlags(pg1, down) with ZERO control-plane route rewrite,
//     injected probe packets forward out pg2.
//  4. After SwInterfaceSetFlags(pg1, up), forwarding returns to pg1.
//
// VALIDATES: spec-fib-nexthop-objects-vpp-metric AC-12 and A-3 (live VPP
// v26.06 FibPath.Preference steady-state primary selection and automatic
// data-plane failover/failback without control-plane rewrite).
// PREVENTS: VPP load-sharing across Preference 0 and Preference 1 in steady
// state, or failing to shift forwarding onto the backup path when primary link
// goes admin down.
func TestVPPFibBackupFailoverDeployment(t *testing.T) {
	docker := interoplab.NewDocker()
	if err := docker.Probe(t.Context()); err != nil {
		t.Fatalf("docker is required for %s: %v", t.Name(), err)
	}

	sockDir := t.TempDir()
	startupPath := filepath.Join(sockDir, "startup.conf")
	settings := &vppcomp.VPPSettings{
		Enabled:   true,
		APISocket: vppcomp.DefaultAPISocket,
		Memory: vppcomp.MemorySettings{
			MainHeap:     "256M",
			HugepageSize: "default",
			Buffers:      16384,
		},
		Stats: vppcomp.StatsSettings{
			SegmentSize:  "64M",
			SocketPath:   vppcomp.DefaultStatsSocket,
			PollInterval: 30,
		},
		LCP: vppcomp.LCPSettings{
			Enabled: false,
		},
		Plugins: vppcomp.PluginSettings{
			DPDK: new(false),
		},
	}
	var startupBuf bytes.Buffer
	require.NoError(t, vppcomp.GenerateStartupConf(&startupBuf, settings, vppcomp.CPUInventory{}))
	require.NoError(t, os.WriteFile(startupPath, startupBuf.Bytes(), 0o600))

	ctx := t.Context()
	container := "ze-vpp-backup-" + strconv.Itoa(os.Getpid())
	t.Cleanup(func() {
		if t.Failed() {
			if logBytes, lErr := os.ReadFile(filepath.Join(sockDir, "vpp.log")); lErr == nil { //nolint:gosec // test-owned log file in t.TempDir()
				t.Logf("vpp.log:\n%s", logBytes)
			}
		}
		rmCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := docker.RemoveContainer(rmCtx, container); err != nil {
			t.Errorf("remove %s: %v", container, err)
		}
	})
	if err := docker.RunDetached(ctx, interoplab.DetachedContainer{
		Name:         container,
		Image:        vppL3VPNDeploymentImage,
		Capabilities: []string{"NET_ADMIN", "SYS_ADMIN", "IPC_LOCK"},
		Mounts: []interoplab.Mount{
			{Source: sockDir, Target: vppcomp.DefaultRunDir},
			{Source: sockDir, Target: "/var/log/ze-vpp"},
		},
		Entrypoint: "/usr/bin/vpp",
		Command:    []string{"-c", vppcomp.DefaultRunDir + "/startup.conf"},
	}); err != nil {
		t.Fatalf("start %s: %v. Fix: `./le build vpp deployment` builds the image", vppL3VPNDeploymentImage, err)
	}

	vppctl := func(args ...string) string {
		t.Helper()
		result, execErr := docker.Exec(ctx, container, append([]string{"vppctl", "-s", vppL3VPNCLISocket}, args...), nil)
		if execErr != nil {
			t.Fatalf("vppctl %v: %v (%s)", args, execErr, result.Stdout)
		}
		return result.Stdout
	}
	execShell := func(script string) {
		t.Helper()
		result, execErr := docker.Exec(ctx, container, []string{"sh", "-c", script}, nil)
		if execErr != nil {
			t.Fatalf("container sh %q: %v (stdout=%q stderr=%q)", script, execErr, result.Stdout, result.Stderr)
		}
	}

	apiSock := filepath.Join(sockDir, "api.sock")
	cliSock := filepath.Join(sockDir, "cli.sock")
	waitForVPPL3VPNSockets(t, apiSock, cliSock, 30*time.Second)
	execShell("chmod 0666 " + vppcomp.DefaultAPISocket)
	t.Logf("VPP version: %s", strings.TrimSpace(vppctl("show", "version")))

	conn := vppcomp.NewConnector(apiSock)
	require.NoError(t, conn.Connect(ctx, 10, 200*time.Millisecond))
	t.Cleanup(func() { conn.Close() })

	ch, err := conn.NewChannel()
	require.NoError(t, err)
	t.Cleanup(func() { ch.Close() })

	require.NoError(t, ch.CheckCompatiblity(
		&ip.IPRouteAddDelV2{},
		&ip.IPRouteAddDelV2Reply{},
		&ip.IPRouteV2Dump{},
		&ip.IPRouteV2Details{},
		&ip.IPTableDump{},
		&ip.IPTableDetails{},
		&interfaces.SwInterfaceDump{},
		&interfaces.SwInterfaceDetails{},
		&interfaces.SwInterfaceSetFlags{},
		&interfaces.SwInterfaceSetFlagsReply{},
	))

	for _, cmd := range []string{
		"create packet-generator interface " + vppBackupIngressPG + " hw-addr " + vppBackupIngressMAC,
		"set interface ip address " + vppBackupIngressPG + " 192.0.2.1/24",
		"set interface state " + vppBackupIngressPG + " up",
		"set ip neighbor " + vppBackupIngressPG + " 192.0.2.2 " + vppBackupSenderMAC + " static",
		"create packet-generator interface " + vppBackupPrimaryPG + " hw-addr " + vppBackupPrimaryMAC,
		"set interface ip address " + vppBackupPrimaryPG + " 10.10.1.1/24",
		"set interface state " + vppBackupPrimaryPG + " up",
		"set ip neighbor " + vppBackupPrimaryPG + " 10.10.1.2 " + vppBackupPriNHMAC + " static",
		"create packet-generator interface " + vppBackupAltPG + " hw-addr " + vppBackupAltMAC,
		"set interface ip address " + vppBackupAltPG + " 10.10.2.1/24",
		"set interface state " + vppBackupAltPG + " up",
		"set ip neighbor " + vppBackupAltPG + " 10.10.2.2 " + vppBackupAltNHMAC + " static",
	} {
		vppctl(strings.Fields(cmd)...)
	}

	pg1Idx := resolveVPPL3VPNSwIfIndex(t, ch, vppBackupPrimaryPG)
	pg2Idx := resolveVPPL3VPNSwIfIndex(t, ch, vppBackupAltPG)

	require.NoError(t, registerTableIface())
	require.NoError(t, iface.LoadBackend("vpp"))
	testVPPIfaceIndices.Store(vppBackupPrimaryPG, int(pg1Idx))
	testVPPIfaceIndices.Store(vppBackupAltPG, int(pg2Idx))
	t.Cleanup(func() {
		testVPPIfaceIndices.Delete(vppBackupPrimaryPG)
		testVPPIfaceIndices.Delete(vppBackupAltPG)
		if closeErr := iface.CloseBackend(); closeErr != nil {
			t.Errorf("close test iface backend: %v", closeErr)
		}
	})

	source, err := openRouteSource(ch)
	require.NoError(t, err)
	backend := newGovppBackend(ch, 0, source)

	dstPrefix := netip.MustParsePrefix("198.51.100.0/24")
	primaryNH := netip.MustParseAddr("10.10.1.2")
	backupNH := netip.MustParseAddr("10.10.2.2")

	// (1) Install 198.51.100.0/24 via govppBackend.addRichRoute with primary
	// (Preference=0 on pg1) and Backup (Preference=1 on pg2).
	require.NoError(t, backend.addRichRoute(vppRichRoute{
		Prefix:    dstPrefix,
		NextHop:   primaryNH,
		Interface: vppBackupPrimaryPG,
		RouteType: sysribevents.RouteTypeUnicast,
		TableID:   0,
		Backup: []sysribevents.ECMPPath{{
			NextHop:   backupNH,
			Interface: vppBackupAltPG,
		}},
	}))

	fibShow := vppctl("show", "ip", "fib", "table", "0", dstPrefix.String())
	t.Logf("show ip fib table 0 %s:\n%s", dstPrefix, fibShow)

	var dumpedRoute *ip.IPRouteV2
	require.NoError(t, dumpSourceRoutes(ch, source.id, func(key ipRouteKey, route *ip.IPRouteV2) {
		if key.table == 0 && key.prefix == dstPrefix {
			cp := *route
			dumpedRoute = &cp
		}
	}))
	require.NotNil(t, dumpedRoute, "route %s missing from ip_route_v2_dump under source %d", dstPrefix, source.id)
	assert.Equal(t, uint8(2), dumpedRoute.NPaths)
	require.Len(t, dumpedRoute.Paths, 2)

	var sawPrimary, sawBackup bool
	for _, p := range dumpedRoute.Paths {
		switch p.Preference {
		case fibPathPreferencePrimary:
			sawPrimary = true
			assert.Equal(t, uint32(pg1Idx), p.SwIfIndex)
			assert.Equal(t, primaryNH.As4(), [4]byte(p.Nh.Address.GetIP4()))
		case fibPathPreferenceBackup:
			sawBackup = true
			assert.Equal(t, uint32(pg2Idx), p.SwIfIndex)
			assert.Equal(t, backupNH.As4(), [4]byte(p.Nh.Address.GetIP4()))
		default:
			t.Fatalf("unexpected FibPath.Preference=%d in %+v", p.Preference, p)
		}
	}
	assert.True(t, sawPrimary, "primary Preference=0 path missing from VPP dump")
	assert.True(t, sawBackup, "backup Preference=1 path missing from VPP dump")

	// (2) Steady-state probe packets injected on pg0 forward ONLY out pg1 (zero out pg2).
	steadyPayload := []byte("ze-vpp-backup-steady")
	steadyFrame := buildEtherIPv4Frame(t, vppBackupIngressMAC, vppBackupSenderMAC,
		netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("198.51.100.5"), steadyPayload)
	steadyOut := runVPPBackupProbe(t, vppctl, sockDir, "backup-steady",
		vppBackupIngressPG, vppBackupPrimaryPG, vppBackupAltPG, steadyFrame, steadyPayload)
	assert.Equal(t, parseColonMAC(t, vppBackupPriNHMAC), [6]byte(steadyOut[0:6]))
	assert.Equal(t, parseColonMAC(t, vppBackupPrimaryMAC), [6]byte(steadyOut[6:12]))

	// (3) Set pg1 admin down via SwInterfaceSetFlags with ZERO control-plane route rewrite;
	// verify probe packets fail over in VPP data plane to pg2.
	downReply := &interfaces.SwInterfaceSetFlagsReply{}
	require.NoError(t, ch.SendRequest(&interfaces.SwInterfaceSetFlags{
		SwIfIndex: pg1Idx,
		Flags:     0,
	}).ReceiveReply(downReply))
	require.Equal(t, int32(0), downReply.Retval)

	t.Logf("show ip fib after pg1 down:\n%s", vppctl("show", "ip", "fib", "table", "0", dstPrefix.String()))
	failoverPayload := []byte("ze-vpp-backup-failover")
	failoverFrame := buildEtherIPv4Frame(t, vppBackupIngressMAC, vppBackupSenderMAC,
		netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("198.51.100.5"), failoverPayload)
	failoverOut := runVPPBackupProbe(t, vppctl, sockDir, "backup-failover",
		vppBackupIngressPG, vppBackupAltPG, vppBackupPrimaryPG, failoverFrame, failoverPayload)
	assert.Equal(t, parseColonMAC(t, vppBackupAltNHMAC), [6]byte(failoverOut[0:6]))
	assert.Equal(t, parseColonMAC(t, vppBackupAltMAC), [6]byte(failoverOut[6:12]))

	// (4) Restore pg1 admin up via SwInterfaceSetFlags; verify traffic returns to pg1.
	upReply := &interfaces.SwInterfaceSetFlagsReply{}
	require.NoError(t, ch.SendRequest(&interfaces.SwInterfaceSetFlags{
		SwIfIndex: pg1Idx,
		Flags:     interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
	}).ReceiveReply(upReply))
	require.Equal(t, int32(0), upReply.Retval)

	t.Logf("show ip fib after pg1 up:\n%s", vppctl("show", "ip", "fib", "table", "0", dstPrefix.String()))
	failbackPayload := []byte("ze-vpp-backup-failback")
	failbackFrame := buildEtherIPv4Frame(t, vppBackupIngressMAC, vppBackupSenderMAC,
		netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("198.51.100.5"), failbackPayload)
	failbackOut := runVPPBackupProbe(t, vppctl, sockDir, "backup-failback",
		vppBackupIngressPG, vppBackupPrimaryPG, vppBackupAltPG, failbackFrame, failbackPayload)
	assert.Equal(t, parseColonMAC(t, vppBackupPriNHMAC), [6]byte(failbackOut[0:6]))
	assert.Equal(t, parseColonMAC(t, vppBackupPrimaryMAC), [6]byte(failbackOut[6:12]))

	// Clean teardown.
	require.NoError(t, backend.delRichRoute(dstPrefix, 0))
	var stillPresent bool
	require.NoError(t, dumpSourceRoutes(ch, source.id, func(key ipRouteKey, _ *ip.IPRouteV2) {
		if key.table == 0 && key.prefix == dstPrefix {
			stillPresent = true
		}
	}))
	assert.False(t, stillPresent, "route %s must be absent after delRichRoute", dstPrefix)
}

func runVPPBackupProbe(
	t *testing.T,
	vppctl func(...string) string,
	sockDir, name, inPG, wantOutPG, blockedOutPG string,
	frame, marker []byte,
) []byte {
	t.Helper()
	inHost := filepath.Join(sockDir, name+"-in.pcap")
	wantOutHost := filepath.Join(sockDir, name+"-"+wantOutPG+".pcap")
	blockedOutHost := filepath.Join(sockDir, name+"-"+blockedOutPG+".pcap")
	inContainer := vppcomp.DefaultRunDir + "/" + name + "-in.pcap"
	wantOutContainer := vppcomp.DefaultRunDir + "/" + name + "-" + wantOutPG + ".pcap"
	blockedOutContainer := vppcomp.DefaultRunDir + "/" + name + "-" + blockedOutPG + ".pcap"

	f, err := os.Create(inHost) //nolint:gosec // test scratch pcap in t.TempDir()
	require.NoError(t, err)
	require.NoError(t, errors.Join(
		pcap.WriteFileHeader(f, 65535, pcap.LinkTypeEthernet),
		pcap.WriteRecord(f, time.Now(), frame, len(frame)),
		f.Close(),
	))

	vppctl("packet-generator", "capture", wantOutPG, "pcap", wantOutContainer, "count", "64")
	defer vppctl("packet-generator", "capture", wantOutPG, "disable")
	vppctl("packet-generator", "capture", blockedOutPG, "pcap", blockedOutContainer, "count", "64")
	defer vppctl("packet-generator", "capture", blockedOutPG, "disable")
	vppctl("clear", "trace")
	vppctl("trace", "add", "pg-input", "50")
	vppctl("packet-generator", "new", "{", "name", name, "node", "ethernet-input", "interface", inPG, "pcap", inContainer, "limit", "1", "}")
	defer vppctl("packet-generator", "delete", name)
	vppctl("packet-generator", "enable-stream", name)
	defer func() {
		if t.Failed() {
			t.Logf("show trace (%s) on failure:\n%s", name, vppctl("show", "trace"))
		}
	}()

	pollVPPL3VPN(t, "packet-generator "+name+" generated 1", func() bool {
		out := vppctl("show", "packet-generator")
		for line := range strings.SplitSeq(out, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 3 && fields[0] == name {
				count, convErr := strconv.ParseUint(fields[2], 10, 64)
				if convErr == nil && count == 1 {
					return true
				}
			}
		}
		return false
	})

	var matched []byte
	pollVPPL3VPN(t, "captured frame on "+wantOutPG+" for "+name, func() bool {
		pkt, ok, readErr := readCapturedPGFrame(wantOutHost, marker)
		if readErr != nil {
			t.Fatalf("readCapturedPGFrame(%s): %v", wantOutHost, readErr)
		}
		if !ok {
			return false
		}
		matched = pkt
		return true
	})

	_, leaked, readErr := readCapturedPGFrame(blockedOutHost, marker)
	require.NoError(t, readErr)
	assert.False(t, leaked, "probe %s must emit zero packets on %s", name, blockedOutPG)

	trace := vppctl("show", "trace")
	assert.Contains(t, trace, wantOutPG+"-tx")
	assert.NotContains(t, trace, blockedOutPG+"-tx")
	require.GreaterOrEqual(t, len(matched), 34)
	assert.Equal(t, uint16(0x0800), binary.BigEndian.Uint16(matched[12:14]))
	assert.Equal(t, netip.MustParseAddr("198.51.100.5"), netip.AddrFrom4([4]byte(matched[14+16:14+20])))
	return matched
}
