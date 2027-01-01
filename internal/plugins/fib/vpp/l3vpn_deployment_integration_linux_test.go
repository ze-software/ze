//go:build integration && linux && ze_vpp

// Design: docs/research/vpp-deployment-reference.md -- real VPP v26.06 L3VPN MPLS DEAG pop and multi-label push proof
// Related: mpls.go -- govppMPLSBackend.addLabelRoutes, delLabelRoutes, addMPLSRoute, delMPLSRoute
// Related: mplsentry.go -- addLabelEntryLocked VRF TableID mapping
// Related: mplsforwarding.go -- dumpLabelForwarding, dumpPushForwarding

package fibvpp

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/mpls"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	vppL3VPNDeploymentImage = "ze-vpp-deployment:latest"
	vppL3VPNCLISocket       = vppcomp.DefaultCLISocket

	vppL3VPNTableID   uint32 = 1000
	vppL3VPNLabelV4   uint32 = 80000
	vppL3VPNLabelV6   uint32 = 80001
	vppL3VPNTransport uint32 = 16001

	vppL3VPNCorePG  = "pg0"
	vppL3VPNVRFPG   = "pg1"
	vppL3VPNCoreMAC = "02:fe:00:00:00:01"
	vppL3VPNPeerMAC = "02:fe:00:00:00:02"
	vppL3VPNVRFMAC  = "02:fe:00:00:00:11"
	vppL3VPNCEMAC   = "02:fe:00:00:00:12"

	vppL3VPNPollTimeout  = 5 * time.Second
	vppL3VPNPollInterval = 25 * time.Millisecond
)

// TestVPPL3VPNDeployment proves live VPP v26.06 VRF DEAG MPLS pop (IPv4 and
// IPv6), dumpLabelForwarding readback, multi-label [16001, 80000] VRF egress
// push, packet-level forwarding inside VRF table 1000 vs table 0, and clean
// delLabelRoutes teardown against ze-vpp-deployment:latest.
//
// VALIDATES: spec-vrf-8a-l3vpn-dataplane AC-3 and A-3 (live VPP v26.06
// ip_table_add_del, MplsTableAddDel, MplsRouteAddDel DEAG pop into VRF 1000,
// dumpLabelForwarding TableID=1000 readback, real IPv4/IPv6 MPLS pop packet
// delivery via VRF table 1000 while table 0 holds no route, multi-label
// [16001, 80000] VRF push forwarding, and delLabelRoutes cleanup).
// PREVENTS: VPP v26.06 MPLS DEAG pop routing into table 0 instead of VRF 1000,
// dumpLabelForwarding omitting VRF TableID, or multi-label VRF push failing
// cross-table next-hop lookup.
func TestVPPL3VPNDeployment(t *testing.T) {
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
	container := "ze-vpp-l3vpn-" + strconv.Itoa(os.Getpid())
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
		&ip.IPTableAddDel{},
		&ip.IPTableAddDelReply{},
		&ip.IPTableDump{},
		&ip.IPTableDetails{},
		&ip.IPRouteAddDelV2{},
		&ip.IPRouteAddDelV2Reply{},
		&ip.IPRouteDump{},
		&ip.IPRouteDetails{},
		&mpls.MplsTableAddDel{},
		&mpls.MplsTableAddDelReply{},
		&mpls.MplsRouteAddDel{},
		&mpls.MplsRouteAddDelReply{},
		&mpls.MplsRouteDump{},
		&mpls.MplsRouteDetails{},
		&mpls.SwInterfaceSetMplsEnable{},
		&mpls.SwInterfaceSetMplsEnableReply{},
	))

	// Create VPP IPv4 and IPv6 VRF table 1000 via ip_table_add_del.
	for _, isIP6 := range []bool{false, true} {
		req := &ip.IPTableAddDel{
			IsAdd: true,
			Table: ip.IPTable{TableID: vppL3VPNTableID, IsIP6: isIP6, Name: "vrf-1000"},
		}
		reply := &ip.IPTableAddDelReply{}
		require.NoError(t, ch.SendRequest(req).ReceiveReply(reply))
	}

	source, err := openRouteSource(ch)
	require.NoError(t, err)
	mplsB := newGovppMPLSBackend(ch, 0, source)
	require.NoError(t, mplsB.createMPLSTable())

	// Create pg0 (core, table 0, MPLS enabled) and pg1 (CE, VRF table 1000).
	for _, cmd := range []string{
		"create packet-generator interface " + vppL3VPNCorePG + " hw-addr " + vppL3VPNCoreMAC,
		"set interface ip address " + vppL3VPNCorePG + " 192.0.2.1/24",
		"set interface ip address " + vppL3VPNCorePG + " 2001:db8:2::1/64",
		"set interface state " + vppL3VPNCorePG + " up",
		"set ip neighbor " + vppL3VPNCorePG + " 192.0.2.2 " + vppL3VPNPeerMAC + " static",
		"create packet-generator interface " + vppL3VPNVRFPG + " hw-addr " + vppL3VPNVRFMAC,
		"set interface ip table " + vppL3VPNVRFPG + " 1000",
		"set interface ip6 table " + vppL3VPNVRFPG + " 1000",
		"set interface ip address " + vppL3VPNVRFPG + " 10.10.10.1/24",
		"set interface ip address " + vppL3VPNVRFPG + " 2001:db8:10::1/64",
		"set interface state " + vppL3VPNVRFPG + " up",
		"set ip neighbor " + vppL3VPNVRFPG + " 10.10.10.2 " + vppL3VPNCEMAC + " static",
		"set ip neighbor " + vppL3VPNVRFPG + " 2001:db8:10::2 " + vppL3VPNCEMAC + " static",
	} {
		vppctl(strings.Fields(cmd)...)
	}

	coreIdx := resolveVPPL3VPNSwIfIndex(t, ch, vppL3VPNCorePG)
	mplsEnableReply := &mpls.SwInterfaceSetMplsEnableReply{}
	require.NoError(t, ch.SendRequest(&mpls.SwInterfaceSetMplsEnable{
		SwIfIndex: coreIdx,
		Enable:    true,
	}).ReceiveReply(mplsEnableReply))

	// Confirm table 0 holds neither VRF subnet while table 1000 holds both.
	fib4Table0 := vppctl("show", "ip", "fib", "table", "0")
	assert.Contains(t, fib4Table0, "ipv4-VRF:0,")
	assert.NotContains(t, fib4Table0, "10.10.10.0/24")
	fib4Table1000 := vppctl("show", "ip", "fib", "table", "1000")
	assert.Contains(t, fib4Table1000, "vrf-1000,")
	assert.Contains(t, fib4Table1000, "10.10.10.0/24")

	fib6Table0 := vppctl("show", "ip6", "fib", "table", "0")
	assert.Contains(t, fib6Table0, "ipv6-VRF:0,")
	assert.NotContains(t, fib6Table0, "2001:db8:10::/64")
	fib6Table1000 := vppctl("show", "ip6", "fib", "table", "1000")
	assert.Contains(t, fib6Table1000, "vrf-1000,")
	assert.Contains(t, fib6Table1000, "2001:db8:10::/64")

	// Install VPP VRF DEAG OpPop for IPv4 (80000) and IPv6 (80001) through
	// fibVPP.handleMPLSEntry -> addLabelEntryLocked -> addLabelRoutes.
	writer := newFibVPPWithMPLS(newGovppBackend(ch, 0, source), mplsB)
	writer.srv6TableID = 0
	writer.ipTableID = 0
	writer.labelTableReady = true
	writer.labelReplayToken = mplsfib.NewReplayToken()

	var ackErr error
	writer.handleMPLSEntry(&mplsfib.EntryBatch{
		Entries: []mplsfib.Entry{
			{
				Action:  mplsfib.ActionAdd,
				Op:      mplsfib.OpPop,
				InLabel: vppL3VPNLabelV4,
				FEC:     netip.MustParsePrefix("10.10.10.0/24"),
				TableID: vppL3VPNTableID,
				Source:  1,
			},
			{
				Action:  mplsfib.ActionAdd,
				Op:      mplsfib.OpPop,
				InLabel: vppL3VPNLabelV6,
				FEC:     netip.MustParsePrefix("2001:db8:10::/64"),
				TableID: vppL3VPNTableID,
				Source:  1,
			},
		},
		Acknowledge: func(err error) { ackErr = err },
	})
	require.NoError(t, ackErr)

	// Verify VPP CLI shows DEAG pop entries and dumpLabelForwarding reports TableID 1000.
	mplsFib80000 := vppctl("show", "mpls", "fib", strconv.FormatUint(uint64(vppL3VPNLabelV4), 10))
	t.Logf("show mpls fib 80000:\n%s", mplsFib80000)
	assert.Contains(t, mplsFib80000, "80000:eos")
	assert.Contains(t, mplsFib80000, "deag")
	assert.Contains(t, mplsFib80000, "ip4")

	mplsFib80001 := vppctl("show", "mpls", "fib", strconv.FormatUint(uint64(vppL3VPNLabelV6), 10))
	t.Logf("show mpls fib 80001:\n%s", mplsFib80001)
	assert.Contains(t, mplsFib80001, "80001:eos")
	assert.Contains(t, mplsFib80001, "deag")
	assert.Contains(t, mplsFib80001, "ip6")

	dumped, err := dumpLabelForwarding(ch)
	require.NoError(t, err)
	byLabel := make(map[int]mplsfib.ForwardingEntry, len(dumped))
	for _, r := range dumped {
		byLabel[r.entry.InLabel] = r.entry
	}
	for _, lbl := range []int{int(vppL3VPNLabelV4), int(vppL3VPNLabelV6)} {
		entry, ok := byLabel[lbl]
		require.True(t, ok, "label %d missing from dumpLabelForwarding", lbl)
		assert.Equal(t, "pop", entry.Operation, "label %d", lbl)
		assert.Empty(t, entry.OutLabels, "label %d", lbl)
		assert.Empty(t, entry.NextHop, "label %d", lbl)
		require.NotNil(t, entry.TableID, "label %d TableID", lbl)
		assert.Equal(t, vppL3VPNTableID, *entry.TableID, "label %d", lbl)
	}

	// Live packet proof 1: MPLS label 80000 + IPv4 packet on pg0 -> DEAG pop -> lookup table 1000 -> pg1.
	pop4Payload := []byte("ze-l3vpn-v4-pop")
	pop4Frame := buildMPLSEtherIPv4Frame(t, vppL3VPNCoreMAC, vppL3VPNPeerMAC,
		[]uint32{vppL3VPNLabelV4},
		netip.MustParseAddr("198.51.100.1"), netip.MustParseAddr("10.10.10.2"), pop4Payload)
	pop4Captured, pop4Trace := runVPPPGRoundTrip(t, vppctl, sockDir, "l3vpn-pop4", vppL3VPNCorePG, vppL3VPNVRFPG, pop4Frame, pop4Payload)
	assert.Equal(t, uint16(0x0800), binary.BigEndian.Uint16(pop4Captured[12:14]), "MPLS header must be popped to IPv4")
	assert.Equal(t, netip.AddrFrom4([4]byte(pop4Captured[14+16:14+20])), netip.MustParseAddr("10.10.10.2"))
	assert.Contains(t, pop4Trace, "mpls-lookup")
	assert.Contains(t, pop4Trace, vppL3VPNVRFPG+"-tx")

	// Live packet proof 2: MPLS label 80001 + IPv6 packet on pg0 -> DEAG pop -> lookup table 1000 -> pg1.
	pop6Payload := []byte("ze-l3vpn-v6-pop")
	pop6Frame := buildMPLSEtherIPv6Frame(t, vppL3VPNCoreMAC, vppL3VPNPeerMAC,
		[]uint32{vppL3VPNLabelV6},
		netip.MustParseAddr("2001:db8:99::1"), netip.MustParseAddr("2001:db8:10::2"), pop6Payload)
	pop6Captured, pop6Trace := runVPPPGRoundTrip(t, vppctl, sockDir, "l3vpn-pop6", vppL3VPNCorePG, vppL3VPNVRFPG, pop6Frame, pop6Payload)
	assert.Equal(t, uint16(0x86dd), binary.BigEndian.Uint16(pop6Captured[12:14]), "MPLS header must be popped to IPv6")
	assert.Equal(t, netip.AddrFrom16([16]byte(pop6Captured[14+24:14+40])), netip.MustParseAddr("2001:db8:10::2"))
	assert.Contains(t, pop6Trace, "mpls-lookup")
	assert.Contains(t, pop6Trace, vppL3VPNVRFPG+"-tx")

	// Live packet proof 3: Multi-label [16001, 80000] VRF push in table 1000 -> pg0.
	// sysrib resolves VRF L3VPN routes through table 254 all the way to the
	// connected egress interface, so c.Interface names pg0 and toFibPath sets
	// SwIfIndex to coreIdx rather than noInterface (~0).
	require.NoError(t, registerTableIface())
	require.NoError(t, iface.LoadBackend("vpp"))
	testVPPIfaceIndices.Store(vppL3VPNCorePG, int(coreIdx))
	t.Cleanup(func() {
		testVPPIfaceIndices.Delete(vppL3VPNCorePG)
		_ = iface.CloseBackend()
	})
	pushPrefix := netip.MustParsePrefix("10.20.20.0/24")
	pushNextHop := netip.MustParseAddr("192.0.2.2")
	require.NoError(t, mplsB.addMPLSRoute(mplsPush{
		prefix:         pushPrefix,
		nextHop:        pushNextHop,
		device:         vppL3VPNCorePG,
		labels:         []uint32{vppL3VPNTransport, vppL3VPNLabelV4},
		tableID:        vppL3VPNTableID,
		nextHopTableID: 0,
	}))

	pushes, err := dumpPushForwarding(ch)
	require.NoError(t, err)
	var foundPush bool
	for _, r := range pushes {
		if r.entry.FEC != pushPrefix.String() {
			continue
		}
		foundPush = true
		assert.Equal(t, "push", r.entry.Operation)
		assert.Equal(t, []int{int(vppL3VPNTransport), int(vppL3VPNLabelV4)}, r.entry.OutLabels)
		assert.Equal(t, pushNextHop.String(), r.entry.NextHop)
		require.NotNil(t, r.entry.TableID)
		assert.Equal(t, vppL3VPNTableID, *r.entry.TableID)
	}
	assert.True(t, foundPush, "multi-label VRF push missing from dumpPushForwarding")

	t.Logf("show ip fib table 1000 10.20.20.0/24:\n%s", vppctl("show", "ip", "fib", "table", "1000", "10.20.20.0/24"))
	t.Logf("show ip fib table 0 192.0.2.2:\n%s", vppctl("show", "ip", "fib", "table", "0", "192.0.2.2"))
	pushPayload := []byte("ze-l3vpn-push")
	pushFrame := buildEtherIPv4Frame(t, vppL3VPNVRFMAC, vppL3VPNCEMAC,
		netip.MustParseAddr("10.10.10.2"), netip.MustParseAddr("10.20.20.5"), pushPayload)
	pushCaptured, pushTrace := runVPPPGRoundTrip(t, vppctl, sockDir, "l3vpn-push", vppL3VPNVRFPG, vppL3VPNCorePG, pushFrame, pushPayload)
	require.GreaterOrEqual(t, len(pushCaptured), 14+8+20)
	assert.Equal(t, uint16(0x8847), binary.BigEndian.Uint16(pushCaptured[12:14]), "egress push must emit MPLS EtherType")
	lse0 := binary.BigEndian.Uint32(pushCaptured[14:18])
	lse1 := binary.BigEndian.Uint32(pushCaptured[18:22])
	assert.Equal(t, vppL3VPNTransport, lse0>>12, "outer label must be transport 16001")
	assert.Equal(t, uint32(0), (lse0>>8)&1, "outer label S bit must be 0")
	assert.Equal(t, vppL3VPNLabelV4, lse1>>12, "inner label must be VPN 80000")
	assert.Equal(t, uint32(1), (lse1>>8)&1, "inner label S bit must be 1")
	assert.Contains(t, pushTrace, vppL3VPNCorePG+"-tx")

	// Clean delLabelRoutes & delMPLSRoute teardown.
	require.NoError(t, mplsB.delLabelRoutes(vppL3VPNLabelV4))
	require.NoError(t, mplsB.delLabelRoutes(vppL3VPNLabelV6))
	require.NoError(t, mplsB.delMPLSRoute(pushPrefix, vppL3VPNTableID))

	afterLabels, err := dumpLabelForwarding(ch)
	require.NoError(t, err)
	for _, r := range afterLabels {
		assert.NotEqual(t, int(vppL3VPNLabelV4), r.entry.InLabel)
		assert.NotEqual(t, int(vppL3VPNLabelV6), r.entry.InLabel)
	}
	afterPushes, err := dumpPushForwarding(ch)
	require.NoError(t, err)
	for _, r := range afterPushes {
		assert.NotEqual(t, pushPrefix.String(), r.entry.FEC)
	}
}

func waitForVPPL3VPNSockets(t *testing.T, apiSock, cliSock string, timeout time.Duration) {
	t.Helper()
	ctx := t.Context()
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(apiSock); err == nil {
			if _, err := os.Stat(cliSock); err == nil {
				return
			}
		}
		if time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("context canceled waiting for VPP sockets: %v", ctx.Err())
		case <-ticker.C:
		}
	}
	_, apiErr := os.Stat(apiSock)
	require.NoError(t, apiErr, "VPP api.sock did not appear at %s", apiSock)
	_, cliErr := os.Stat(cliSock)
	require.NoError(t, cliErr, "VPP cli.sock did not appear at %s", cliSock)
}

func resolveVPPL3VPNSwIfIndex(t *testing.T, ch api.Channel, wantName string) interface_types.InterfaceIndex {
	t.Helper()
	rctx := ch.SendMultiRequest(&interfaces.SwInterfaceDump{SwIfIndex: interface_types.InterfaceIndex(noInterface)})
	for {
		details := &interfaces.SwInterfaceDetails{}
		last, err := rctx.ReceiveReply(details)
		require.NoError(t, err)
		if last {
			break
		}
		if strings.TrimRight(details.InterfaceName, "\x00") == wantName {
			return details.SwIfIndex
		}
	}
	t.Fatalf("VPP interface %q not found in SwInterfaceDump", wantName)
	return 0
}

func runVPPPGRoundTrip(
	t *testing.T,
	vppctl func(...string) string,
	sockDir, name, inPG, outPG string,
	frame, marker []byte,
) ([]byte, string) {
	t.Helper()
	inHost := filepath.Join(sockDir, name+"-in.pcap")
	outHost := filepath.Join(sockDir, name+"-out.pcap")
	inContainer := vppcomp.DefaultRunDir + "/" + name + "-in.pcap"
	outContainer := vppcomp.DefaultRunDir + "/" + name + "-out.pcap"

	f, err := os.Create(inHost) //nolint:gosec // test scratch pcap in t.TempDir()
	require.NoError(t, err)
	require.NoError(t, errors.Join(
		pcap.WriteFileHeader(f, 65535, pcap.LinkTypeEthernet),
		pcap.WriteRecord(f, time.Now(), frame, len(frame)),
		f.Close(),
	))

	vppctl("packet-generator", "capture", outPG, "pcap", outContainer, "count", "64")
	defer vppctl("packet-generator", "capture", outPG, "disable")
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
	pollVPPL3VPN(t, "captured frame on "+outPG+" for "+name, func() bool {
		pkt, ok, readErr := readCapturedPGFrame(outHost, marker)
		if readErr != nil {
			t.Fatalf("readCapturedPGFrame(%s): %v", outHost, readErr)
		}
		if !ok {
			return false
		}
		matched = pkt
		return true
	})

	trace := vppctl("show", "trace")
	return matched, trace
}

func pollVPPL3VPN(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	if cond() {
		return
	}
	ctx := t.Context()
	ticker := time.NewTicker(vppL3VPNPollInterval)
	defer ticker.Stop()
	timer := time.NewTimer(vppL3VPNPollTimeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("context canceled waiting for %s: %v", desc, ctx.Err())
		case <-timer.C:
			t.Fatalf("timed out after %s waiting for %s", vppL3VPNPollTimeout, desc)
		case <-ticker.C:
			if cond() {
				return
			}
		}
	}
}

func readCapturedPGFrame(path string, marker []byte) ([]byte, bool, error) {
	data, err := os.ReadFile(path) //nolint:gosec // test capture in t.TempDir()
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	reader, err := pcap.NewReader(bytes.NewReader(data))
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var rec pcap.Record
	for {
		if err := reader.Next(&rec); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil, false, nil
			}
			return nil, false, err
		}
		if bytes.Contains(rec.Data, marker) {
			return bytes.Clone(rec.Data), true, nil
		}
	}
}

func parseColonMAC(t *testing.T, mac string) [6]byte {
	t.Helper()
	parts := strings.Split(mac, ":")
	require.Len(t, parts, 6)
	var out [6]byte
	for i, p := range parts {
		v, err := strconv.ParseUint(p, 16, 8)
		require.NoError(t, err)
		out[i] = byte(v)
	}
	return out
}

func buildEtherIPv4Frame(t *testing.T, dstMAC, srcMAC string, srcIP, dstIP netip.Addr, payload []byte) []byte {
	t.Helper()
	return buildMPLSEtherIPv4Frame(t, dstMAC, srcMAC, nil, srcIP, dstIP, payload)
}

func buildMPLSEtherIPv4Frame(t *testing.T, dstMAC, srcMAC string, labels []uint32, srcIP, dstIP netip.Addr, payload []byte) []byte {
	t.Helper()
	etherType := uint16(0x0800)
	if len(labels) > 0 {
		etherType = 0x8847
	}
	udpLen := 8 + len(payload)
	ipLen := 20 + udpLen
	frameLen := max(14+len(labels)*4+ipLen, 60)
	frame := make([]byte, frameLen)

	dmac := parseColonMAC(t, dstMAC)
	smac := parseColonMAC(t, srcMAC)
	copy(frame[0:6], dmac[:])
	copy(frame[6:12], smac[:])
	binary.BigEndian.PutUint16(frame[12:14], etherType)

	off := 14
	for i, lbl := range labels {
		var bos uint32
		if i == len(labels)-1 {
			bos = 1
		}
		binary.BigEndian.PutUint32(frame[off:off+4], lbl<<12|bos<<8|64)
		off += 4
	}

	ipHdr := frame[off : off+20]
	ipHdr[0] = 0x45
	binary.BigEndian.PutUint16(ipHdr[2:4], uint16(ipLen)) //nolint:gosec // small synthetic test packet
	ipHdr[8] = 64
	ipHdr[9] = 17
	s4 := srcIP.As4()
	d4 := dstIP.As4()
	copy(ipHdr[12:16], s4[:])
	copy(ipHdr[16:20], d4[:])
	binary.BigEndian.PutUint16(ipHdr[10:12], l3vpnIPv4Checksum(ipHdr))

	udp := frame[off+20 : off+20+udpLen]
	binary.BigEndian.PutUint16(udp[0:2], 4000)
	binary.BigEndian.PutUint16(udp[2:4], 4000)
	binary.BigEndian.PutUint16(udp[4:6], uint16(udpLen)) //nolint:gosec // small synthetic test packet
	copy(udp[8:], payload)
	return frame
}

func buildMPLSEtherIPv6Frame(t *testing.T, dstMAC, srcMAC string, labels []uint32, srcIP, dstIP netip.Addr, payload []byte) []byte {
	t.Helper()
	udpLen := 8 + len(payload)
	frameLen := 14 + len(labels)*4 + 40 + udpLen
	frame := make([]byte, frameLen)

	dmac := parseColonMAC(t, dstMAC)
	smac := parseColonMAC(t, srcMAC)
	copy(frame[0:6], dmac[:])
	copy(frame[6:12], smac[:])
	binary.BigEndian.PutUint16(frame[12:14], 0x8847)

	off := 14
	for i, lbl := range labels {
		var bos uint32
		if i == len(labels)-1 {
			bos = 1
		}
		binary.BigEndian.PutUint32(frame[off:off+4], lbl<<12|bos<<8|64)
		off += 4
	}

	ipHdr := frame[off : off+40]
	ipHdr[0] = 0x60
	binary.BigEndian.PutUint16(ipHdr[4:6], uint16(udpLen)) //nolint:gosec // small synthetic test packet
	ipHdr[6] = 17
	ipHdr[7] = 64
	s16 := srcIP.As16()
	d16 := dstIP.As16()
	copy(ipHdr[8:24], s16[:])
	copy(ipHdr[24:40], d16[:])

	udp := frame[off+40 : off+40+udpLen]
	binary.BigEndian.PutUint16(udp[0:2], 4000)
	binary.BigEndian.PutUint16(udp[2:4], 4000)
	binary.BigEndian.PutUint16(udp[4:6], uint16(udpLen)) //nolint:gosec // small synthetic test packet
	copy(udp[8:], payload)
	binary.BigEndian.PutUint16(udp[6:8], l3vpnIPv6UDPChecksum(srcIP, dstIP, udp))
	return frame
}

func l3vpnIPv4Checksum(hdr []byte) uint16 {
	var sum uint32
	for i := 0; i < len(hdr); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(hdr[i : i+2]))
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func l3vpnIPv6UDPChecksum(src, dst netip.Addr, udp []byte) uint16 {
	var sum uint32
	s16 := src.As16()
	d16 := dst.As16()
	for i := 0; i < 16; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(s16[i : i+2]))
		sum += uint32(binary.BigEndian.Uint16(d16[i : i+2]))
	}
	sum += uint32(len(udp))
	sum += 17
	for i := 0; i+1 < len(udp); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(udp[i : i+2]))
	}
	if len(udp)%2 == 1 {
		sum += uint32(udp[len(udp)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	csum := ^uint16(sum)
	if csum == 0 {
		return 0xffff
	}
	return csum
}
