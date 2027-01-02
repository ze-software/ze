//go:build integration && linux && ze_vpp && ze_vrrp

// Design: docs/research/vpp-deployment-reference.md -- real VPP v26.06 vrrp_plugin.so deployment proof
// Related: driver.go -- Driver reconcile, event bridge, and live show/statistics readback
// Related: ops.go -- goVPPvrrpOps binary API operations seam
// Related: register_startup.go -- declares the 11 binapi/vrrp messages verified here

package vrrpvpp

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	vppiface "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	vrrpbinapi "go.fd.io/govpp/binapi/vrrp"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/plugins/vrrp"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// vppVRRPDeploymentImage is the VPP image `./le build vpp deployment` builds.
	vppVRRPDeploymentImage = "ze-vpp-deployment:latest"
	// vppVRRPCLISocket is VPP's command-line socket inside the container.
	vppVRRPCLISocket = vppcomp.DefaultCLISocket

	vppVRRPHostIface = "host-vpp0"
	vppVRRPLoopIface = "loop0"
	vppVRRPLogicEth  = "eth0"
	vppVRRPGroupV4   = "gw4"
	vppVRRPGroupV6   = "gw6"
	vppVRRPStateMst  = "master"

	vppVRRPPrimaryV4  = "192.0.2.2"
	vppVRRPVIPv4      = "192.0.2.1"
	vppVRRPLoopAddrV4 = "198.51.100.1/32"
	vppVRRPPrimaryLL  = "fe80::2"
	vppVRRPPrimaryV6  = "2001:db8:42::2"
	vppVRRPVIPv6LL    = "fe80::42"
	vppVRRPVIPv6Glob  = "2001:db8:42::1"

	vppVRRPVRID          uint8  = 42
	vppVRRPInitPrioV4    uint8  = 150
	vppVRRPInitPrioV6    uint8  = 140
	vppVRRPTrackDec      uint8  = 40
	vppVRRPUpdatedPrioV4 uint8  = 180
	vppVRRPAdvertMs      uint32 = 100
	vppVRRPAdvertCS      uint16 = 10

	vppVRRPPollTimeout  = 10 * time.Second
	vppVRRPPollInterval = 50 * time.Millisecond

	etherHeaderLen   = 14
	etherTypeIPv4    = 0x0800
	ipv4MinHeaderLen = 20
)

type recordedVRRPStateChange struct {
	group  string
	old    fsm.State
	next   fsm.State
	reason string
}

type vrrpEventRecorder struct {
	mu          sync.Mutex
	transitions map[string][]fsm.State
	changes     []recordedVRRPStateChange
}

func newVRRPEventRecorder() *vrrpEventRecorder {
	return &vrrpEventRecorder{
		transitions: make(map[string][]fsm.State),
	}
}

func (r *vrrpEventRecorder) recordTransition(spec vrrp.GroupSpec, state fsm.State) {
	r.mu.Lock()
	r.transitions[spec.Name] = append(r.transitions[spec.Name], state)
	r.mu.Unlock()
}

func (r *vrrpEventRecorder) publishStateChange(spec vrrp.GroupSpec, old, next fsm.State, reason string) {
	r.mu.Lock()
	r.changes = append(r.changes, recordedVRRPStateChange{
		group:  spec.Name,
		old:    old,
		next:   next,
		reason: reason,
	})
	r.mu.Unlock()
}

func (r *vrrpEventRecorder) reachedState(group string, want fsm.State) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Contains(r.transitions[group], want) {
		return false
	}
	return slices.ContainsFunc(r.changes, func(ev recordedVRRPStateChange) bool {
		return ev.group == group && ev.next == want
	})
}

func newGoVPPvrrpOpsWithConnector(conn *vppcomp.Connector) *goVPPvrrpOps {
	return newGoVPPvrrpOps(func() *vppcomp.Connector { return conn })
}

// TestVPPVRRPDeployment proves live VPP v26.06 vrrp_plugin.so binary API
// compatibility, IPv4 and IPv6 virtual router creation and MASTER election via
// VrrpVrEvent, wire-level RFC 5798 pseudo-header checksum and virtual-MAC
// advertisement emission, tracked-interface priority decrement/recovery,
// in-place priority update, and zero-leak Stop teardown against
// ze-vpp-deployment:latest.
//
// VALIDATES: spec-vrrp-7 A-1 (all 11 binapi/vrrp CRCs via CheckCompatiblity),
// startup.conf emission of vrrp_plugin.so, live Driver Apply/Snapshots/Statistics,
// live VrrpVrEvent MASTER notifications for IPv4 and IPv6, wire advertisement
// Src MAC 00:00:5e:00:01:2a + TTL 255 + RFC 5798 checksum passing while RFC 9568
// fails (proving vrrp_adv_csum live), VrrpVrTrackIfAddDel priority decrement and
// recovery, in-place priority update, and clean Stop leaving zero VRs in VPP.
// PREVENTS: binapi/vrrp CRC drift against VPP v26.06, broken startup plugin
// enablement, silent RFC 9568 vs RFC 5798 checksum mismatch on wire, broken
// tracked-interface decrement readback, or leaked VPP virtual routers on Stop.
func TestVPPVRRPDeployment(t *testing.T) {
	docker := interoplab.NewDocker()
	if err := docker.Probe(t.Context()); err != nil {
		t.Fatalf("docker is required for %s: %v", t.Name(), err)
	}

	sockDir := t.TempDir()
	startupPath := filepath.Join(sockDir, "startup.conf")
	startupConf := generateVPPVRRPDeploymentStartupConf(t)
	if err := os.WriteFile(startupPath, []byte(startupConf), 0o600); err != nil {
		t.Fatalf("write startup.conf: %v", err)
	}

	ctx := t.Context()
	container := "ze-vpp-vrrp-" + strconv.Itoa(os.Getpid())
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
		Image:        vppVRRPDeploymentImage,
		Capabilities: []string{"NET_ADMIN", "SYS_ADMIN", "IPC_LOCK"},
		Mounts: []interoplab.Mount{
			{Source: sockDir, Target: vppcomp.DefaultRunDir},
			{Source: sockDir, Target: "/var/log/ze-vpp"},
		},
		Entrypoint: "/usr/bin/vpp",
		Command:    []string{"-c", vppcomp.DefaultRunDir + "/startup.conf"},
	}); err != nil {
		t.Fatalf("start %s: %v. Fix: `./le build vpp deployment` builds the image", vppVRRPDeploymentImage, err)
	}

	vppctl := func(args ...string) string {
		t.Helper()
		result, execErr := docker.Exec(ctx, container, append([]string{"vppctl", "-s", vppVRRPCLISocket}, args...), nil)
		if execErr != nil {
			t.Fatalf("vppctl %v: %v (%s)", args, execErr, result.Stdout)
		}
		return result.Stdout
	}
	execShell := func(script string) string {
		t.Helper()
		result, execErr := docker.Exec(ctx, container, []string{"sh", "-c", script}, nil)
		if execErr != nil {
			t.Fatalf("container sh %q: %v (stdout=%q stderr=%q)", script, execErr, result.Stdout, result.Stderr)
		}
		return result.Stdout
	}

	setIfaceState := func(ifaceName, state string) {
		t.Helper()
		vppctl("set", interfaceRoot, "state", ifaceName, state)
	}
	addIfaceAddr := func(ifaceName, cidr string) {
		t.Helper()
		vppctl("set", interfaceRoot, "ip", "address", ifaceName, cidr)
	}

	apiSock := filepath.Join(sockDir, "api.sock")
	cliSock := filepath.Join(sockDir, "cli.sock")
	waitForVPPVRRPSockets(t, apiSock, cliSock, 30*time.Second)
	execShell("chmod 0666 " + vppcomp.DefaultAPISocket)

	versionOut := strings.TrimSpace(vppctl("show", "version"))
	t.Logf("VPP version: %s", versionOut)

	// Step 2: Create Linux veth pair and VPP host-interface + tracked loopback.
	execShell("ip link add vpp0 type veth peer name peer0 && ip link set vpp0 up && ip link set peer0 up && sysctl -w net.ipv6.conf.peer0.disable_ipv6=0")
	vppctl("create", "host-interface", "name", "vpp0")
	setIfaceState(vppVRRPHostIface, "up")
	addIfaceAddr(vppVRRPHostIface, vppVRRPPrimaryV4+"/24")
	addIfaceAddr(vppVRRPHostIface, vppVRRPPrimaryLL+"/64")
	addIfaceAddr(vppVRRPHostIface, vppVRRPPrimaryV6+"/64")
	vppctl("create", "loopback", interfaceRoot)
	setIfaceState(vppVRRPLoopIface, "up")
	// VPP's vrrp_intf_is_up requires admin_up && link_up && ip_up; without an
	// IPv4 address on loop0, vrrp_intf_ip_up treats the tracked interface as down.
	addIfaceAddr(vppVRRPLoopIface, vppVRRPLoopAddrV4)

	// Step 3: Connect GoVPP and prove live CheckCompatiblity on all 11 declared
	// binapi/vrrp messages.
	conn := vppcomp.NewConnector(apiSock)
	if err := conn.Connect(ctx, 10, 200*time.Millisecond); err != nil {
		t.Fatalf("connect GoVPP: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	ch, err := conn.NewChannel()
	if err != nil {
		t.Fatalf("NewChannel: %v", err)
	}
	t.Cleanup(func() { ch.Close() })

	if err := ch.CheckCompatiblity(
		&vrrpbinapi.VrrpVrAddDel{},
		&vrrpbinapi.VrrpVrAddDelReply{},
		&vrrpbinapi.VrrpVrStartStop{},
		&vrrpbinapi.VrrpVrStartStopReply{},
		&vrrpbinapi.VrrpVrTrackIfAddDel{},
		&vrrpbinapi.VrrpVrTrackIfAddDelReply{},
		&vrrpbinapi.VrrpVrDump{},
		&vrrpbinapi.VrrpVrDetails{},
		&vrrpbinapi.WantVrrpVrEvents{},
		&vrrpbinapi.WantVrrpVrEventsReply{},
		&vrrpbinapi.VrrpVrEvent{},
	); err != nil {
		t.Fatalf("CheckCompatiblity(binapi/vrrp): %v", err)
	}

	// Step 4: Resolve real VPP sw_if_index for host-vpp0 and loop0.
	hostVppIdx := resolveVPPSwIfIndex(t, ch, vppVRRPHostIface)
	loopIdx := resolveVPPSwIfIndex(t, ch, vppVRRPLoopIface)
	t.Logf("resolved sw_if_index: %s=%d, %s=%d", vppVRRPHostIface, hostVppIdx, vppVRRPLoopIface, loopIdx)

	// Step 5: Drive the real vrrpvpp.Driver with IPv4 + IPv6 + tracked loop0.
	ops := newGoVPPvrrpOpsWithConnector(conn)
	recorder := newVRRPEventRecorder()
	resolveIdx := func(name string) (interface_types.InterfaceIndex, error) {
		switch name {
		case vppVRRPLogicEth:
			return hostVppIdx, nil
		case vppVRRPLoopIface:
			return loopIdx, nil
		default:
			return 0, fmt.Errorf("unexpected interface resolution %q", name)
		}
	}
	driver, err := newDriverWith(
		vrrp.BackendDeps{
			RecordTransition:   recorder.recordTransition,
			PublishStateChange: recorder.publishStateChange,
		},
		ops,
		resolveIdx,
		nil,
	)
	if err != nil {
		t.Fatalf("newDriverWith: %v", err)
	}
	t.Cleanup(func() { driver.Stop() })

	g4 := vrrp.GroupSpec{
		IfType:           "ethernet",
		Interface:        vppVRRPLogicEth,
		Unit:             "0",
		Family:           vrrp.FamilyIPv4,
		Name:             vppVRRPGroupV4,
		VRID:             vppVRRPVRID,
		VIPs:             []netip.Addr{netip.MustParseAddr(vppVRRPVIPv4)},
		Priority:         vppVRRPInitPrioV4,
		Preempt:          true,
		AcceptMode:       true,
		AdvertIntervalMs: vppVRRPAdvertMs,
		Version:          vrrp.VersionV3,
		Checksum:         packet.ChecksumRFC5798Compatible,
		TrackedInterfaces: []vrrp.TrackedInterface{
			{Name: vppVRRPLoopIface, PriorityDecrement: vppVRRPTrackDec},
		},
	}
	g6 := vrrp.GroupSpec{
		IfType:    "ethernet",
		Interface: vppVRRPLogicEth,
		Unit:      "0",
		Family:    vrrp.FamilyIPv6,
		Name:      vppVRRPGroupV6,
		VRID:      vppVRRPVRID,
		VIPs: []netip.Addr{
			netip.MustParseAddr(vppVRRPVIPv6LL),
			netip.MustParseAddr(vppVRRPVIPv6Glob),
		},
		Priority:         vppVRRPInitPrioV6,
		Preempt:          true,
		AcceptMode:       true,
		AdvertIntervalMs: vppVRRPAdvertMs,
		Version:          vrrp.VersionV3,
	}

	if err := driver.Apply([]vrrp.GroupSpec{g4, g6}); err != nil {
		t.Fatalf("driver.Apply: %v", err)
	}

	// Step 6: Wait for live VrrpVrEvent MASTER transitions and verify Snapshots
	// and Statistics.
	pollVPPVRRP(t, "gw4 and gw6 VrrpVrEvent MASTER", func() bool {
		if !recorder.reachedState(vppVRRPGroupV4, fsm.StateMaster) {
			return false
		}
		return recorder.reachedState(vppVRRPGroupV6, fsm.StateMaster)
	})

	snaps := driver.Snapshots()
	if len(snaps) != 2 {
		t.Fatalf("Snapshots() returned %d groups, want 2: %+v", len(snaps), snaps)
	}
	snapV4 := mustFindVRRPSnapshot(t, snaps, vppVRRPGroupV4)
	assertVRRPSnapshot(t, snapV4, vppVRRPStateMst, vppVRRPInitPrioV4, vppVRRPInitPrioV4, int(vppVRRPAdvertMs), []string{vppVRRPVIPv4})

	snapV6 := mustFindVRRPSnapshot(t, snaps, vppVRRPGroupV6)
	assertVRRPSnapshot(t, snapV6, vppVRRPStateMst, vppVRRPInitPrioV6, vppVRRPInitPrioV6, int(vppVRRPAdvertMs), []string{vppVRRPVIPv6LL, vppVRRPVIPv6Glob})

	stats := driver.Statistics()
	if len(stats) != 2 {
		t.Fatalf("Statistics() returned %d groups, want 2: %+v", len(stats), stats)
	}
	for _, groupName := range []string{vppVRRPGroupV4, vppVRRPGroupV6} {
		st := mustFindVRRPStats(t, stats, groupName)
		if st.State != vppVRRPStateMst {
			t.Errorf("Statistics(%s).State = %q, want %q", groupName, st.State, vppVRRPStateMst)
		}
		if st.MasterDownMicroseconds <= 0 {
			t.Errorf("Statistics(%s).MasterDownMicroseconds = %d, want > 0", groupName, st.MasterDownMicroseconds)
		}
		if st.SkewTimeMicroseconds <= 0 {
			t.Errorf("Statistics(%s).SkewTimeMicroseconds = %d, want > 0", groupName, st.SkewTimeMicroseconds)
		}
	}

	// Step 7: Capture a live IPv4 VRRP advertisement on peer0 and verify virtual
	// MAC, IPv4 header, VRRP payload fields, and RFC 5798 vs RFC 9568 checksum.
	captureOut := execShell(`timeout 5 tcpdump -i peer0 -c 1 -xx -n -U "ip proto 112"`)
	frame, err := parseTCPDumpHex(captureOut)
	if err != nil {
		t.Fatalf("parseTCPDumpHex: %v\nraw output:\n%s", err, captureOut)
	}
	verifyLiveVRRPv4Advertisement(t, frame)

	// Step 8: Tracked-interface priority decrement and recovery.
	setIfaceState(vppVRRPLoopIface, "down")
	wantDecremented := vppVRRPInitPrioV4 - vppVRRPTrackDec
	pollVPPVRRP(t, "gw4 EffectivePriority decremented to 110", func() bool {
		cur, found := findVRRPSnapshot(driver.Snapshots(), vppVRRPGroupV4)
		if !found {
			return false
		}
		return cur.EffectivePriority == wantDecremented
	})

	setIfaceState(vppVRRPLoopIface, "up")
	pollVPPVRRP(t, "gw4 EffectivePriority restored to 150", func() bool {
		cur, found := findVRRPSnapshot(driver.Snapshots(), vppVRRPGroupV4)
		if !found {
			return false
		}
		return cur.EffectivePriority == vppVRRPInitPrioV4
	})

	// Step 9: In-place priority update on gw4 while preserving gw6.
	g4.Priority = vppVRRPUpdatedPrioV4
	if err := driver.Apply([]vrrp.GroupSpec{g4, g6}); err != nil {
		t.Fatalf("driver.Apply(updated priority): %v", err)
	}
	pollVPPVRRP(t, "gw4 MASTER with updated Priority 180", func() bool {
		cur, found := findVRRPSnapshot(driver.Snapshots(), vppVRRPGroupV4)
		if !found {
			return false
		}
		if cur.State != vppVRRPStateMst {
			return false
		}
		if cur.Priority != vppVRRPUpdatedPrioV4 {
			return false
		}
		return cur.EffectivePriority == vppVRRPUpdatedPrioV4
	})
	afterUpdateV6 := mustFindVRRPSnapshot(t, driver.Snapshots(), vppVRRPGroupV6)
	assertVRRPSnapshot(t, afterUpdateV6, vppVRRPStateMst, vppVRRPInitPrioV6, vppVRRPInitPrioV6, int(vppVRRPAdvertMs), []string{vppVRRPVIPv6LL, vppVRRPVIPv6Glob})

	// Step 10: Clean Stop removal leaves zero virtual routers in VPP.
	driver.Stop()
	remaining, err := ops.DumpVRs(invalidSwIfIndex)
	if err != nil {
		t.Fatalf("DumpVRs after Stop: %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("DumpVRs after Stop returned %d leaked VRs, want 0: %+v", len(remaining), remaining)
	}
}

func generateVPPVRRPDeploymentStartupConf(t *testing.T) string {
	t.Helper()
	tree := parseVRRPRoleTree(t, vppVRRPConfig)
	ifaceData, err := json.Marshal(map[string]any{interfaceRoot: tree.GetContainer(interfaceRoot).ToPluginMap()})
	if err != nil {
		t.Fatalf("marshal interface section: %v", err)
	}
	sections := []sdk.ConfigSection{
		{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`},
		{Root: interfaceRoot, Data: string(ifaceData)},
	}
	settings, err := vppcomp.ParseConfigSections(sections)
	if err != nil {
		t.Fatalf("ParseConfigSections: %v", err)
	}
	settings.APISocket = vppcomp.DefaultAPISocket
	settings.Memory = vppcomp.MemorySettings{
		MainHeap:     "256M",
		HugepageSize: "default",
		Buffers:      16384,
	}
	settings.Stats = vppcomp.StatsSettings{
		SegmentSize:  "64M",
		SocketPath:   vppcomp.DefaultStatsSocket,
		PollInterval: 30,
	}
	settings.LCP = vppcomp.LCPSettings{
		Enabled: false,
	}
	settings.Plugins.DPDK = new(false)
	settings.Plugins.AFPacket = new(true)

	var startupBuf bytes.Buffer
	if err := vppcomp.GenerateStartupConf(&startupBuf, settings, vppcomp.CPUInventory{}); err != nil {
		t.Fatalf("GenerateStartupConf: %v", err)
	}
	conf := startupBuf.String()
	if !strings.Contains(conf, vrrpPluginBlock) {
		t.Fatalf("generated startup.conf missing %q:\n%s", vrrpPluginBlock, conf)
	}
	return conf
}

func waitForVPPVRRPSockets(t *testing.T, apiSock, cliSock string, timeout time.Duration) {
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
	if _, err := os.Stat(apiSock); err != nil {
		t.Fatalf("VPP api.sock did not appear at %s: %v", apiSock, err)
	}
	if _, err := os.Stat(cliSock); err != nil {
		t.Fatalf("VPP cli.sock did not appear at %s: %v", cliSock, err)
	}
}

func resolveVPPSwIfIndex(t *testing.T, ch api.Channel, wantName string) interface_types.InterfaceIndex {
	t.Helper()
	rctx := ch.SendMultiRequest(&vppiface.SwInterfaceDump{SwIfIndex: invalidSwIfIndex})
	var seen []string
	for {
		details := &vppiface.SwInterfaceDetails{}
		last, err := rctx.ReceiveReply(details)
		if err != nil {
			t.Fatalf("SwInterfaceDump: %v", err)
		}
		if last {
			break
		}
		name := strings.TrimRight(details.InterfaceName, "\x00")
		seen = append(seen, name)
		if name == wantName {
			if !isValidSwIfIndex(details.SwIfIndex) {
				t.Fatalf("SwInterfaceDump(%q) returned invalid sw_if_index %d", wantName, details.SwIfIndex)
			}
			return details.SwIfIndex
		}
	}
	t.Fatalf("VPP interface %q not found in SwInterfaceDump (seen: %v)", wantName, seen)
	return 0
}

func pollVPPVRRP(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	if cond() {
		return
	}
	ctx := t.Context()
	ticker := time.NewTicker(vppVRRPPollInterval)
	defer ticker.Stop()
	timer := time.NewTimer(vppVRRPPollTimeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("context canceled waiting for %s: %v", desc, ctx.Err())
		case <-timer.C:
			t.Fatalf("timed out after %s waiting for %s", vppVRRPPollTimeout, desc)
		case <-ticker.C:
			if cond() {
				return
			}
		}
	}
}

func findVRRPSnapshot(snaps []vrrp.InstanceView, group string) (vrrp.InstanceView, bool) {
	for i := range snaps {
		if snaps[i].Group == group {
			return snaps[i], true
		}
	}
	return vrrp.InstanceView{}, false
}

func mustFindVRRPSnapshot(t *testing.T, snaps []vrrp.InstanceView, group string) vrrp.InstanceView {
	t.Helper()
	snap, ok := findVRRPSnapshot(snaps, group)
	if !ok {
		t.Fatalf("group %q missing from Snapshots(): %+v", group, snaps)
	}
	return snap
}

func assertVRRPSnapshot(
	t *testing.T,
	snap vrrp.InstanceView,
	wantState string,
	wantPriority, wantEffective uint8,
	wantIntervalMs int,
	wantVIPs []string,
) {
	t.Helper()
	if snap.State != wantState {
		t.Errorf("Snapshots(%s).State = %q, want %q", snap.Group, snap.State, wantState)
	}
	if snap.Priority != wantPriority {
		t.Errorf("Snapshots(%s).Priority = %d, want %d", snap.Group, snap.Priority, wantPriority)
	}
	if snap.EffectivePriority != wantEffective {
		t.Errorf("Snapshots(%s).EffectivePriority = %d, want %d", snap.Group, snap.EffectivePriority, wantEffective)
	}
	if snap.ActiveIntervalMs != wantIntervalMs {
		t.Errorf("Snapshots(%s).ActiveIntervalMs = %d, want %d", snap.Group, snap.ActiveIntervalMs, wantIntervalMs)
	}
	if !slices.Equal(snap.VIPs, wantVIPs) {
		t.Errorf("Snapshots(%s).VIPs = %v, want %v", snap.Group, snap.VIPs, wantVIPs)
	}
}

func mustFindVRRPStats(t *testing.T, stats []vrrp.StatisticsView, group string) vrrp.StatisticsView {
	t.Helper()
	for i := range stats {
		if stats[i].Group == group {
			return stats[i]
		}
	}
	t.Fatalf("group %q missing from Statistics(): %+v", group, stats)
	return vrrp.StatisticsView{}
}

// parseTCPDumpHex decodes one raw Ethernet frame from `tcpdump -xx` output.
func parseTCPDumpHex(out string) ([]byte, error) {
	var frame []byte
	for line := range strings.SplitSeq(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "0x") {
			continue
		}
		offsetStr, hexPart, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		offset, err := strconv.ParseUint(offsetStr, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid tcpdump offset %q: %w", offsetStr, err)
		}
		if offset != uint64(len(frame)) {
			return nil, fmt.Errorf("unexpected tcpdump offset %d after %d bytes", offset, len(frame))
		}
		for group := range strings.FieldsSeq(hexPart) {
			chunk, err := hex.DecodeString(group)
			if err != nil {
				return nil, fmt.Errorf("invalid hex group %q at offset 0x%x: %w", group, offset, err)
			}
			frame = append(frame, chunk...)
		}
	}
	if len(frame) == 0 {
		return nil, errors.New("no hex frame lines found in tcpdump output")
	}
	return frame, nil
}

func verifyLiveVRRPv4Advertisement(t *testing.T, frame []byte) {
	t.Helper()
	if len(frame) < etherHeaderLen+ipv4MinHeaderLen {
		t.Fatalf("captured frame too short (%d bytes): %x", len(frame), frame)
	}

	wantSrcMAC := packet.VirtualMAC(packet.V4, vppVRRPVRID)
	if !bytes.Equal(frame[6:12], wantSrcMAC[:]) {
		t.Fatalf("Ethernet Src MAC = %x, want %x (RFC 9568 Section 7.3 virtual MAC for VRID %d)", frame[6:12], wantSrcMAC, vppVRRPVRID)
	}
	etherType := binary.BigEndian.Uint16(frame[12:14])
	if etherType != etherTypeIPv4 {
		t.Fatalf("EtherType = 0x%04x, want 0x%04x", etherType, etherTypeIPv4)
	}

	ipRaw := frame[etherHeaderLen:]
	if ipRaw[0]>>4 != 4 {
		t.Fatalf("IP version = %d, want 4", ipRaw[0]>>4)
	}
	ipTotalLen := int(binary.BigEndian.Uint16(ipRaw[2:4]))
	if ipTotalLen < ipv4MinHeaderLen {
		t.Fatalf("IPv4 total length %d < %d", ipTotalLen, ipv4MinHeaderLen)
	}
	if ipTotalLen > len(ipRaw) {
		t.Fatalf("IPv4 total length %d exceeds captured payload %d", ipTotalLen, len(ipRaw))
	}
	ipDatagram := ipRaw[:ipTotalLen]
	if ipDatagram[9] != packet.ProtoNumber {
		t.Fatalf("IPv4 protocol = %d, want %d", ipDatagram[9], packet.ProtoNumber)
	}

	payload, meta, err := packet.StripIPv4Header(ipDatagram)
	if err != nil {
		t.Fatalf("StripIPv4Header: %v", err)
	}
	if meta.TTL != 255 {
		t.Fatalf("IPv4 TTL = %d, want 255", meta.TTL)
	}
	wantSrcIP := netip.MustParseAddr(vppVRRPPrimaryV4)
	if meta.Src != wantSrcIP {
		t.Fatalf("IPv4 Src = %s, want %s", meta.Src, wantSrcIP)
	}
	if meta.Dst != packet.MulticastV4 {
		t.Fatalf("IPv4 Dst = %s, want %s", meta.Dst, packet.MulticastV4)
	}
	if len(payload) < packet.HeaderLen {
		t.Fatalf("VRRP payload too short (%d bytes)", len(payload))
	}
	if msgType := payload[0] & 0x0F; msgType != packet.TypeAdvertisement {
		t.Fatalf("VRRP Type = %d, want %d", msgType, packet.TypeAdvertisement)
	}
	wireCS := uint16(payload[4]&0x0F)<<8 | uint16(payload[5])
	if wireCS != vppVRRPAdvertCS {
		t.Fatalf("VRRP wire Max Adver Int = %d centiseconds, want %d", wireCS, vppVRRPAdvertCS)
	}

	lookupWithMode := func(mode packet.ChecksumMode) packet.Lookup {
		return func(vrid uint8) (packet.Local, bool) {
			if vrid != vppVRRPVRID {
				return packet.Local{}, false
			}
			return packet.Local{
				Version:         packet.VersionV3,
				AdverIntervalMS: vppVRRPAdvertMs,
				Checksum:        mode,
			}, true
		}
	}

	// Prove VPP v26.06 vrrp_adv_csum transmits RFC 5798 pseudo-header checksum.
	adv, err := packet.Decode(payload, meta, lookupWithMode(packet.ChecksumRFC5798Compatible))
	if err != nil {
		t.Fatalf("packet.Decode(ChecksumRFC5798Compatible) failed: %v (payload=%x)", err, payload)
	}
	if adv.Version != packet.VersionV3 {
		t.Errorf("VRRP Version = %d, want %d", adv.Version, packet.VersionV3)
	}
	if adv.VRID != vppVRRPVRID {
		t.Errorf("VRRP VRID = %d, want %d", adv.VRID, vppVRRPVRID)
	}
	if adv.Priority != vppVRRPInitPrioV4 {
		t.Errorf("VRRP Priority = %d, want %d", adv.Priority, vppVRRPInitPrioV4)
	}
	if adv.AdverIntervalMS != vppVRRPAdvertMs {
		t.Errorf("VRRP AdverIntervalMS = %d, want %d", adv.AdverIntervalMS, vppVRRPAdvertMs)
	}
	if adv.VIPCount() != 1 {
		t.Fatalf("VRRP VIPCount = %d, want 1", adv.VIPCount())
	}
	wantVIP := netip.MustParseAddr(vppVRRPVIPv4)
	if gotVIP := adv.VIPAt(0); gotVIP != wantVIP {
		t.Errorf("VRRP VIP[0] = %s, want %s", gotVIP, wantVIP)
	}

	// Prove the exact same wire advertisement FAILS RFC 9568 message-only checksum.
	if _, rfc9568Err := packet.Decode(payload, meta, lookupWithMode(packet.ChecksumRFC9568)); !errors.Is(rfc9568Err, packet.ErrChecksum) {
		t.Fatalf("packet.Decode(ChecksumRFC9568) = %v, want errors.Is(_, packet.ErrChecksum)", rfc9568Err)
	}
}
