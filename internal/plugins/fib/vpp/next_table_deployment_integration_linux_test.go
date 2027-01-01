//go:build integration && linux && ze_vpp

// Design: docs/research/vpp-deployment-reference.md -- real VPP v26.06 cross-table leak and static next-table bounce-drop proof
// Related: backend.go -- govppBackend.addRichRoute, delRichRoute, resolveNextHopTable
// Related: l3vpn_deployment_integration_linux_test.go -- shared VPP container and packet-generator helpers

package fibvpp

import (
	"bytes"
	"context"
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
	"go.fd.io/govpp/binapi/ip"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	vppNextTableRedID uint32 = 1001

	vppNextTableDefGW  = "02:fe:00:00:00:02"
	vppNextTableRedMAC = "02:fe:00:00:00:11"
	vppNextTableRedCE  = "02:fe:00:00:00:12"
)

// TestVPPNextTableAndLeakDeployment proves live VPP v26.06 packet forwarding for
// cross-instance leaked routes (NextHopTableID Mapped 254 -> VPP table 0),
// static next-table default forwarding (0.0.0.0/0 -> table 0), overlapping
// two-way next-table bounce-drop (0.0.0.0/0 <-> 10.99.0.0/16) without crashing
// or wedging the dataplane, and clean delRichRoute teardown against
// ze-vpp-deployment:latest.
//
// VALIDATES: spec-vrf-6-redistribution AC-1 and AC-3 (live VPP v26.06
// cross-table leaked route lookup, static next-table FibPath lookup, two-way
// next-table loop drop + dataplane survival, and clean teardown).
// PREVENTS: fib-vpp failing to resolve NextHopTableID across VPP tables on
// real VPP v26.06 or an overlapping next-table loop wedging VPP packet processing.
func TestVPPNextTableAndLeakDeployment(t *testing.T) {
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
	container := "ze-vpp-next-table-" + strconv.Itoa(os.Getpid())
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
	))

	reqTable := &ip.IPTableAddDel{
		IsAdd: true,
		Table: ip.IPTable{TableID: vppNextTableRedID, IsIP6: false, Name: "red"},
	}
	replyTable := &ip.IPTableAddDelReply{}
	require.NoError(t, ch.SendRequest(reqTable).ReceiveReply(replyTable))

	for _, cmd := range []string{
		"create packet-generator interface pg0 hw-addr " + vppL3VPNCoreMAC,
		"set interface ip address pg0 192.0.2.1/24",
		"set interface state pg0 up",
		"set ip neighbor pg0 192.0.2.2 " + vppNextTableDefGW + " static",
		"create packet-generator interface pg1 hw-addr " + vppNextTableRedMAC,
		"set interface ip table pg1 1001",
		"set interface ip address pg1 198.51.100.1/24",
		"set interface state pg1 up",
		"set ip neighbor pg1 198.51.100.2 " + vppNextTableRedCE + " static",
	} {
		vppctl(strings.Fields(cmd)...)
	}

	source, err := openRouteSource(ch)
	require.NoError(t, err)
	backend := newGovppBackend(ch, 0, source)

	// AC-1 leaked route packet proof: 10.32.0.0/24 in table 1001 via 192.0.2.2 in table 254 (VPP table 0).
	leakPrefix := netip.MustParsePrefix("10.32.0.0/24")
	require.NoError(t, backend.addRichRoute(vppRichRoute{
		Prefix:         leakPrefix,
		NextHop:        netip.MustParseAddr("192.0.2.2"),
		Weight:         1,
		RouteType:      sysribevents.RouteTypeUnicast,
		TableID:        vppNextTableRedID,
		NextHopTableID: mainRouteTable,
	}))

	leakPayload := []byte("ze-vpp-leak-nhop-table")
	leakFrame := buildEtherIPv4Frame(t, vppNextTableRedMAC, vppNextTableRedCE,
		netip.MustParseAddr("198.51.100.2"), netip.MustParseAddr("10.32.0.5"), leakPayload)
	leakCaptured, leakTrace := runVPPPGRoundTrip(t, vppctl, sockDir, "leak-v4", "pg1", "pg0", leakFrame, leakPayload)
	require.GreaterOrEqual(t, len(leakCaptured), 34)
	assert.Equal(t, netip.MustParseAddr("10.32.0.5"), netip.AddrFrom4([4]byte(leakCaptured[14+16:14+20])))
	assert.Contains(t, leakTrace, "pg0-tx")

	// AC-3 static next-table default forwarding proof:
	// table 0: 10.88.0.0/24 -> 192.0.2.2
	// table 1001: 0.0.0.0/0 -> next-table default (table 254 -> VPP table 0)
	reachPrefix := netip.MustParsePrefix("10.88.0.0/24")
	require.NoError(t, backend.addRichRoute(vppRichRoute{
		Prefix:    reachPrefix,
		NextHop:   netip.MustParseAddr("192.0.2.2"),
		Weight:    1,
		RouteType: sysribevents.RouteTypeUnicast,
		TableID:   0,
	}))
	defaultPrefix := netip.MustParsePrefix("0.0.0.0/0")
	require.NoError(t, backend.addRichRoute(vppRichRoute{
		Prefix:         defaultPrefix,
		Weight:         1,
		RouteType:      sysribevents.RouteTypeUnicast,
		TableID:        vppNextTableRedID,
		NextHopTableID: mainRouteTable,
	}))

	ntPayload := []byte("ze-vpp-next-table-forward")
	ntFrame := buildEtherIPv4Frame(t, vppNextTableRedMAC, vppNextTableRedCE,
		netip.MustParseAddr("198.51.100.2"), netip.MustParseAddr("10.88.0.5"), ntPayload)
	ntCaptured, ntTrace := runVPPPGRoundTrip(t, vppctl, sockDir, "next-table-fwd", "pg1", "pg0", ntFrame, ntPayload)
	require.GreaterOrEqual(t, len(ntCaptured), 34)
	assert.Equal(t, netip.MustParseAddr("10.88.0.5"), netip.AddrFrom4([4]byte(ntCaptured[14+16:14+20])))
	assert.Contains(t, ntTrace, "pg0-tx")

	// AC-3 overlapping two-way next-table bounce-drop + dataplane survival proof:
	// table 0: 10.99.0.0/16 -> next-table red (table 1001) while table 1001: 0.0.0.0/0 -> table 0.
	bouncePrefix := netip.MustParsePrefix("10.99.0.0/16")
	require.NoError(t, backend.addRichRoute(vppRichRoute{
		Prefix:         bouncePrefix,
		Weight:         1,
		RouteType:      sysribevents.RouteTypeUnicast,
		TableID:        0,
		NextHopTableID: vppNextTableRedID,
	}))
	fibTable0 := vppctl("show", "ip", "fib", "table", "0", bouncePrefix.String())
	t.Logf("show ip fib table 0 %s:\n%s", bouncePrefix, fibTable0)
	assert.Contains(t, fibTable0, bouncePrefix.String())

	fibTableRed := vppctl("show", "ip", "fib", "table", "1001", defaultPrefix.String())
	t.Logf("show ip fib table 1001 %s:\n%s", defaultPrefix, fibTableRed)
	assert.Contains(t, fibTableRed, defaultPrefix.String())

	bouncePayload := []byte("ze-vpp-next-table-bounce-drop")
	bounceFrame := buildEtherIPv4Frame(t, vppNextTableRedMAC, vppNextTableRedCE,
		netip.MustParseAddr("198.51.100.2"), netip.MustParseAddr("10.99.0.1"), bouncePayload)
	bounceTrace := runVPPDropCheck(t, vppctl, sockDir, "next-table-drop", "pg1", "pg0", bounceFrame, bouncePayload)
	t.Logf("bounce-drop trace:\n%s", bounceTrace)
	assert.NotContains(t, bounceTrace, "pg0-tx")
	assert.True(t, strings.Contains(bounceTrace, "error-drop") || strings.Contains(bounceTrace, "ip4-drop"),
		"expected bounce-drop packet to terminate at error-drop/ip4-drop, trace:\n%s", bounceTrace)

	// Confirm VPP survived the bounce-drop by forwarding a subsequent valid packet cleanly.
	survivePayload := []byte("ze-vpp-survive-after-drop")
	surviveFrame := buildEtherIPv4Frame(t, vppNextTableRedMAC, vppNextTableRedCE,
		netip.MustParseAddr("198.51.100.2"), netip.MustParseAddr("10.88.0.5"), survivePayload)
	surviveCaptured, surviveTrace := runVPPPGRoundTrip(t, vppctl, sockDir, "survive-fwd", "pg1", "pg0", surviveFrame, survivePayload)
	require.GreaterOrEqual(t, len(surviveCaptured), 34)
	assert.Equal(t, netip.MustParseAddr("10.88.0.5"), netip.AddrFrom4([4]byte(surviveCaptured[14+16:14+20])))
	assert.Contains(t, surviveTrace, "pg0-tx")

	// Clean delRichRoute teardown across both VPP tables.
	require.NoError(t, backend.delRichRoute(leakPrefix, vppNextTableRedID))
	require.NoError(t, backend.delRichRoute(defaultPrefix, vppNextTableRedID))
	require.NoError(t, backend.delRichRoute(bouncePrefix, 0))
	require.NoError(t, backend.delRichRoute(reachPrefix, 0))

	afterTable0 := vppctl("show", "ip", "fib", "table", "0")
	assert.NotContains(t, afterTable0, reachPrefix.String())
	assert.NotContains(t, afterTable0, bouncePrefix.String())

	afterTableRed := vppctl("show", "ip", "fib", "table", "1001")
	assert.NotContains(t, afterTableRed, leakPrefix.String())
	afterDefault := vppctl("show", "ip", "fib", "table", "1001", defaultPrefix.String())
	assert.Contains(t, afterDefault, "dpo-drop ip4")
	assert.NotContains(t, afterDefault, "ze-fib-vpp")
	assert.NotContains(t, afterDefault, "lookup in ipv4-VRF:0")
}

func runVPPDropCheck(
	t *testing.T,
	vppctl func(...string) string,
	sockDir, name, inPG, outPG string,
	frame, marker []byte,
) string {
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

	trace := vppctl("show", "trace")
	_, leakedOut, readErr := readCapturedPGFrame(outHost, marker)
	require.NoError(t, readErr)
	assert.False(t, leakedOut, "bounce-drop packet must never exit %s", outPG)
	return trace
}
