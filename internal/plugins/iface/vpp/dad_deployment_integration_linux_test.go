//go:build integration && linux && ze_vpp

// Design: docs/research/vpp-deployment-reference.md -- real VPP v26.06 IPv6 DAD deployment proof
// Related: dad.go -- dadTracker, startDAD, handleDADEvent, removeDuplicateAddress
// Related: monitor.go -- StartMonitor, StopMonitor
// Related: ifacevpp.go -- ReplaceAddressWithLifetime, RemoveAddress

package ifacevpp

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"
)

const (
	// vppDADDeploymentImage is the VPP image `./le build vpp deployment` builds.
	vppDADDeploymentImage = "ze-vpp-deployment:latest"
	// vppDADCLISocket is VPP's command-line socket inside the container.
	vppDADCLISocket = vppcomp.DefaultCLISocket

	vppDADHostIface  = "host-vpp0"
	vppDADUniqueAddr = "2001:db8:dad::10"
	vppDADUniqueCIDR = "2001:db8:dad::10/64"
	vppDADDupAddr    = "2001:db8:dad::2"
	vppDADDupCIDR    = "2001:db8:dad::2/64"

	vppDADPollTimeout  = 5 * time.Second
	vppDADPollInterval = 50 * time.Millisecond
)

// TestVPPDHCPv6DADDeployment proves live VPP v26.06 core ip6_dad binary API
// compatibility, unique IPv6 address tentative-to-preferred transitions with
// idempotent renewal, duplicate address detection against a defending Linux
// veth peer Neighbor Advertisement, automatic VPP duplicate removal, and clean
// monitor teardown against ze-vpp-deployment:latest.
//
// VALIDATES: A-1/AC-4 (all 7 ip6_dad message CRCs via CheckCompatiblity),
// AC-5/AC-1/A-3 (refuse-by-default before StartMonitor and after StopMonitor,
// Tentative -> preferred transition on a unique IPv6 address, idempotent
// ReplaceAddressWithLifetime renewal), and AC-6/A-4 (duplicate IPv6 address
// defended by peer NA removed from VPP, EventAddrRemoved emitted, unique
// address preserved, RemoveAddress wraps os.ErrNotExist).
// PREVENTS: ip6_dad CRC drift against VPP v26.06, unverified IPv6 addresses
// reported as unique, lease renewals failing with DUPLICATE_IF_ADDRESS, or VPP
// retaining duplicate IPv6 addresses after an ICMPv6 Neighbor Advertisement
// conflict.
func TestVPPDHCPv6DADDeployment(t *testing.T) {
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
			DPDK:     new(false),
			AFPacket: new(true),
		},
	}
	var startupBuf bytes.Buffer
	if err := vppcomp.GenerateStartupConf(&startupBuf, settings, vppcomp.CPUInventory{}); err != nil {
		t.Fatalf("GenerateStartupConf: %v", err)
	}
	if err := os.WriteFile(startupPath, startupBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("write startup.conf: %v", err)
	}

	ctx := t.Context()
	container := "ze-vpp-dad-" + strconv.Itoa(os.Getpid())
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
		Image:        vppDADDeploymentImage,
		Capabilities: []string{"NET_ADMIN", "SYS_ADMIN", "IPC_LOCK"},
		Mounts: []interoplab.Mount{
			{Source: sockDir, Target: vppcomp.DefaultRunDir},
			{Source: sockDir, Target: "/var/log/ze-vpp"},
		},
		Entrypoint: "/usr/bin/vpp",
		Command:    []string{"-c", vppcomp.DefaultRunDir + "/startup.conf"},
	}); err != nil {
		t.Fatalf("start %s: %v. Fix: `./le build vpp deployment` builds the image", vppDADDeploymentImage, err)
	}

	vppctl := func(args ...string) string {
		t.Helper()
		result, execErr := docker.Exec(ctx, container, append([]string{"vppctl", "-s", vppDADCLISocket}, args...), nil)
		if execErr != nil {
			t.Fatalf("vppctl %v: %v (%s)", args, execErr, result.Stdout)
		}
		return result.Stdout
	}
	execShell := func(script string) string {
		t.Helper()
		result, execErr := docker.Exec(ctx, container, []string{"sh", "-c", script}, nil)
		if execErr != nil {
			t.Fatalf("container sh %q: %v (%s)", script, execErr, result.Stdout)
		}
		return result.Stdout
	}

	apiSock := filepath.Join(sockDir, "api.sock")
	cliSock := filepath.Join(sockDir, "cli.sock")
	waitForVPPSockets(t, apiSock, cliSock, 30*time.Second)
	execShell("chmod 0666 " + vppcomp.DefaultAPISocket)

	versionOut := strings.TrimSpace(vppctl("show", "version"))
	t.Logf("VPP version: %s", versionOut)

	// Create a Linux veth pair with peer0 defending vppDADDupCIDR via nodad
	// so Linux immediately answers VPP's DAD NS with an ICMPv6 NA.
	execShell("ip link add vpp0 type veth peer name peer0 && ip link set vpp0 up && ip link set peer0 up")
	execShell("sysctl -w net.ipv6.conf.peer0.disable_ipv6=0 && ip -6 addr add " + vppDADDupCIDR + " dev peer0 nodad")
	pollDADDeployment(t, "peer0 "+vppDADDupAddr+" non-tentative", func() bool {
		out := execShell("ip -6 addr show dev peer0")
		if !strings.Contains(out, vppDADDupAddr) {
			return false
		}
		return !strings.Contains(out, "tentative")
	})

	vppctl("create", "host-interface", "name", "vpp0")
	vppctl("set", "interface", "state", vppDADHostIface, "up")

	conn := vppcomp.NewConnector(apiSock)
	if err := conn.Connect(ctx, 10, 200*time.Millisecond); err != nil {
		t.Fatalf("connect GoVPP: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	ch, err := conn.NewChannel()
	if err != nil {
		t.Fatalf("NewChannel: %v", err)
	}

	origLCP := getActiveLCPSettings
	origMethod := getActiveVPPStartMethod
	t.Cleanup(func() {
		getActiveLCPSettings = origLCP
		getActiveVPPStartMethod = origMethod
	})
	getActiveLCPSettings = func() (vppcomp.LCPSettings, bool) { return vppcomp.LCPSettings{Enabled: false}, true }
	getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return vppcomp.StartMethodExec, true }

	// Wrap ch in channelSet so concurrent requests from the test polling loop
	// and monitor's duplicate-removal worker never contend on one GoVPP channel.
	b := &vppBackendImpl{
		ch: newChannelSet(ch, conn.NewChannel),
		backendState: &backendState{
			chReady:       true,
			names:         newNameMap(),
			bridgeDomains: make(map[string]uint32),
			deleters:      make(map[string]deleter),
		},
	}
	t.Cleanup(func() {
		if err := b.Close(); err != nil {
			t.Errorf("close vpp backend: %v", err)
		}
	})

	infos, err := b.ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces: %v", err)
	}
	foundHostVPP := false
	for i := range infos {
		if infos[i].Name == vppDADHostIface {
			foundHostVPP = true
			break
		}
	}
	if !foundHostVPP {
		t.Fatalf("ListInterfaces did not include %q", vppDADHostIface)
	}

	// Compatibility proof (A-1 / AC-4): verify every ip6_dad message CRC
	// against the live VPP v26.06 API table.
	if err := ch.CheckCompatiblity(
		&ip6_dad.IP6DadEnableDisable{},
		&ip6_dad.IP6DadEnableDisableReply{},
		&ip6_dad.WantIP6DadEvents{},
		&ip6_dad.WantIP6DadEventsReply{},
		&ip6_dad.IP6DadEvent{},
		&ip6_dad.IP6DadDump{},
		&ip6_dad.IP6DadDetails{},
	); err != nil {
		t.Fatalf("CheckCompatiblity(ip6_dad): %v", err)
	}

	// Pre-monitor refuse-by-default check.
	preInfo, err := b.GetInterface(vppDADHostIface)
	if err != nil {
		t.Fatalf("GetInterface(%q) before StartMonitor: %v", vppDADHostIface, err)
	}
	if preInfo.DADReported {
		t.Fatal("DADReported = true before StartMonitor, want false (refuse-by-default)")
	}

	bus := &recordingBus{}
	if err := b.StartMonitor(bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}

	// Unique address + idempotent renewal (AC-5, AC-1, A-3).
	if err := b.ReplaceAddressWithLifetime(vppDADHostIface, vppDADUniqueCIDR, 3600, 7200); err != nil {
		t.Fatalf("ReplaceAddressWithLifetime(%q, %q): %v", vppDADHostIface, vppDADUniqueCIDR, err)
	}
	afterAdd, err := b.GetInterface(vppDADHostIface)
	if err != nil {
		t.Fatalf("GetInterface(%q) after unique add: %v", vppDADHostIface, err)
	}
	if !afterAdd.DADReported {
		t.Fatal("DADReported = false immediately after ReplaceAddressWithLifetime, want true")
	}
	uniqueAddr, ok := findAddrInfo(afterAdd, vppDADUniqueAddr)
	if !ok {
		t.Fatalf("%s missing from GetInterface(%q) immediately after add: %+v", vppDADUniqueAddr, vppDADHostIface, afterAdd.Addresses)
	}
	if !uniqueAddr.Tentative {
		t.Fatalf("%s Tentative = false immediately after add, want true: %+v", vppDADUniqueAddr, uniqueAddr)
	}
	if uniqueAddr.DADFailed {
		t.Fatalf("%s DADFailed = true immediately after add, want false: %+v", vppDADUniqueAddr, uniqueAddr)
	}

	pollDADDeployment(t, vppDADUniqueAddr+" DAD preferred", func() bool {
		cur, getErr := b.GetInterface(vppDADHostIface)
		if getErr != nil {
			return false
		}
		if !cur.DADReported {
			return false
		}
		a, found := findAddrInfo(cur, vppDADUniqueAddr)
		if !found {
			return false
		}
		return !a.Tentative && !a.DADFailed
	})

	// Renewal of the same unique address must succeed idempotently without
	// re-marking the address tentative.
	if err := b.ReplaceAddressWithLifetime(vppDADHostIface, vppDADUniqueCIDR, 3600, 7200); err != nil {
		t.Fatalf("renewal ReplaceAddressWithLifetime(%q, %q): %v", vppDADHostIface, vppDADUniqueCIDR, err)
	}
	afterRenew, err := b.GetInterface(vppDADHostIface)
	if err != nil {
		t.Fatalf("GetInterface(%q) after renewal: %v", vppDADHostIface, err)
	}
	if !afterRenew.DADReported {
		t.Fatal("DADReported = false after renewal, want true")
	}
	renewedAddr, ok := findAddrInfo(afterRenew, vppDADUniqueAddr)
	if !ok {
		t.Fatalf("%s missing after renewal: %+v", vppDADUniqueAddr, afterRenew.Addresses)
	}
	if renewedAddr.Tentative {
		t.Fatalf("%s Tentative = true after renewal, want false: %+v", vppDADUniqueAddr, renewedAddr)
	}
	if renewedAddr.DADFailed {
		t.Fatalf("%s DADFailed = true after renewal, want false: %+v", vppDADUniqueAddr, renewedAddr)
	}

	// Duplicate address defended by peer0 NA (AC-6, A-4, RFC 4862 Section 5.4.5).
	if err := b.ReplaceAddressWithLifetime(vppDADHostIface, vppDADDupCIDR, 3600, 7200); err != nil {
		t.Fatalf("ReplaceAddressWithLifetime(%q, %q): %v", vppDADHostIface, vppDADDupCIDR, err)
	}
	pollDADDeployment(t, vppDADDupAddr+" removed after DAD duplicate", func() bool {
		cur, getErr := b.GetInterface(vppDADHostIface)
		if getErr != nil {
			return false
		}
		_, stillPresent := findAddrInfo(cur, vppDADDupAddr)
		return !stillPresent
	})

	vppAddrs := vppctl("show", "interface", "address", vppDADHostIface)
	t.Logf("show interface address %s:\n%s", vppDADHostIface, vppAddrs)
	if strings.Contains(vppAddrs, vppDADDupAddr) {
		t.Fatalf("duplicate address %s still configured in VPP:\n%s", vppDADDupAddr, vppAddrs)
	}
	if !strings.Contains(vppAddrs, vppDADUniqueAddr) {
		t.Fatalf("unique address %s missing from VPP after duplicate removal:\n%s", vppDADUniqueAddr, vppAddrs)
	}

	pollDADDeployment(t, "EventAddrRemoved for "+vppDADDupAddr, func() bool {
		for i := range bus.len() {
			ev := bus.at(i)
			if ev.Type == ifaceevents.EventAddrRemoved && strings.Contains(ev.Payload, vppDADDupAddr) {
				return true
			}
		}
		return false
	})

	removeErr := b.RemoveAddress(vppDADHostIface, vppDADDupCIDR)
	if !errors.Is(removeErr, os.ErrNotExist) {
		t.Fatalf("RemoveAddress(%q, %q) = %v, want errors.Is(_, os.ErrNotExist)", vppDADHostIface, vppDADDupCIDR, removeErr)
	}

	// StopMonitor cleanup resets DADReported back to refuse-by-default false.
	b.StopMonitor()
	postInfo, err := b.GetInterface(vppDADHostIface)
	if err != nil {
		t.Fatalf("GetInterface(%q) after StopMonitor: %v", vppDADHostIface, err)
	}
	if postInfo.DADReported {
		t.Fatal("DADReported = true after StopMonitor, want false")
	}
}

func pollDADDeployment(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	if cond() {
		return
	}
	ctx := t.Context()
	ticker := time.NewTicker(vppDADPollInterval)
	defer ticker.Stop()
	timer := time.NewTimer(vppDADPollTimeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("context canceled waiting for %s: %v", desc, ctx.Err())
		case <-timer.C:
			t.Fatalf("timed out after %s waiting for %s", vppDADPollTimeout, desc)
		case <-ticker.C:
			if cond() {
				return
			}
		}
	}
}
