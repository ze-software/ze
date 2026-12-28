//go:build integration && linux

// Design: docs/architecture/testing/interop.md -- live VPP v26.06 3-NI cross-connect bridge deployment proof
// Related: vppiface_cc_bridge.go -- declarative 3-NI cross-connect and bridge configurations
// Related: docs/research/vpp-deployment-reference.md -- VPP bridge domain with BVI loopback design

package testdeployment

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// TestVPPIfaceCrossConnectBridge3NIDeployment proves on live
// ze-vpp-deployment:latest (VPP v26.06) that three network instances (`red`,
// `blue`, `green`) joined via three `cross-connect` pipes into `bridge br0`
// create a learning VPP bridge domain with a BVI loopback, populate L2FIB entries
// for all three pipe ends after warm-up, forward 20 steady-state unicast pings
// between `red` and `blue` with ZERO flood frames transmitted out `green`'s
// bridged pipe end, and tear down cleanly on reload.
//
// VALIDATES: spec-vrf-vpp-advanced Phase 3, AC-2, R-3: 3-NI VPP bridge L2
// learning with zero steady-state unicast flooding on the uninvolved instance.
// PREVENTS: broken VPP bridge learning (flood=1 without learn=1), BVI/port
// teardown leaks, or silent L2 broadcast/unicast flooding across VRF spokes.
func TestVPPIfaceCrossConnectBridge3NIDeployment(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("real VPP proof requires Docker: ", err)
	}
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	v := newVPPIface(root)
	v.ctx = t.Context()
	if err := v.prepareDaemon(); err != nil {
		t.Fatal(err)
	}
	work, err := scratchDir(root, "vpp-cc-bridge-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "startup.conf"), []byte(standaloneStartupConfig(false)), 0o644); err != nil { //nolint:gosec // scratch file VPP reads inside the container
		t.Fatal(err)
	}
	cfgDir := filepath.Join(work, "ze", "cc-bridge")
	if err := os.MkdirAll(cfgDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "ze.conf"), []byte(vppCCBridge3NIInitialConfig()), 0o644); err != nil { //nolint:gosec // scratch file ze reads inside the container
		t.Fatal(err)
	}

	container := joined(vppEvidenceContainerName(), "-cc-bridge")
	spec := v.containerSpec(container, work)
	spec.Capabilities = append(spec.Capabilities, bgpCapabilitySysAdmin)
	spec.LockedMemoryBytes = 512 << 20
	remove, err := startProofContainer(v.ctx, v.Docker, spec)
	if remove != nil {
		defer func() {
			if removal := remove(); removal != "" {
				t.Error("remove cc-bridge container:", removal)
			}
		}()
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := v.startVPP(container, work); err != nil {
		t.Fatal(err)
	}

	endpoints := []ccVLANEndpoint{
		{netns: "ns-red", hostDev: "r-host", vppDev: "r-vpp", v4Addr: "10.10.1.2/24", v4GW: "10.10.1.1", v6Addr: "fd00:10:1::2/64", v6GW: "fd00:10:1::1"},
		{netns: "ns-blue", hostDev: "b-host", vppDev: "b-vpp", v4Addr: "10.10.2.2/24", v4GW: "10.10.2.1", v6Addr: "fd00:10:2::2/64", v6GW: "fd00:10:2::1"},
		{netns: "ns-green", hostDev: "g-host", vppDev: "g-vpp", v4Addr: "10.10.3.2/24", v4GW: "10.10.3.1", v6Addr: "fd00:10:3::2/64", v6GW: "fd00:10:3::1"},
	}
	setupCCVLANEndpoints(t, v, container, endpoints)

	if err := v.stageConfig(container, "cc-bridge"); err != nil {
		t.Fatal(err)
	}
	daemon, seen, err := v.startReloadable(container, "cc-bridge")
	if err != nil {
		t.Fatal(err)
	}
	defer v.stopVPPProcess(daemon, seen)
	if !await(seen, vppDaemonReadyLine, daemon, v.ScenarioWait) {
		t.Fatalf("ze did not become ready:\n%s", seen.tailLines())
	}

	var redBrEnd, blueBrEnd, greenBrEnd string
	awaitCCVLANCondition(t, v, daemon, 20*time.Second, "VPP bridge domain, BVI loopback, 3 pipes, and VRF routes up", func() (string, error) {
		out, ok := v.vppctl(container, "show interface")
		if !ok {
			return "show interface failed", nil
		}
		for _, want := range []string{"pipe1", "pipe2", "pipe3", "loop0"} {
			if !strings.Contains(out, want) {
				return joined("waiting for ", want, " in show interface: ", out), nil
			}
		}
		redBrEnd = findTaggedPipeEnd(v, container, "ze:xc-r-br")
		blueBrEnd = findTaggedPipeEnd(v, container, "ze:xc-b-br")
		greenBrEnd = findTaggedPipeEnd(v, container, "ze:xc-g-br")
		if redBrEnd == "" || blueBrEnd == "" || greenBrEnd == "" {
			return "waiting for ze:xc-*-br pipe tags", nil
		}
		bdOut, ok := v.vppctl(container, "show bridge-domain 1 detail")
		if !ok {
			return "waiting for bridge-domain 1", nil
		}
		for _, want := range []string{redBrEnd, blueBrEnd, greenBrEnd, "loop0"} {
			if !strings.Contains(bdOut, want) {
				return joined("waiting for ", want, " in bridge-domain 1: ", bdOut), nil
			}
		}
		if !strings.Contains(strings.ToLower(bdOut), "learn") {
			return joined("bridge-domain 1 missing learn state: ", bdOut), nil
		}
		for _, check := range []struct {
			table  string
			prefix string
		}{
			{table: "1001", prefix: "10.10.2.0/24"},
			{table: "1002", prefix: "10.10.3.0/24"},
			{table: "1003", prefix: "10.10.1.0/24"},
		} {
			fibOut, ok := v.vppctl(container, joined("show ip fib table ", check.table))
			if !ok {
				return joined("show ip fib table ", check.table, " failed"), nil
			}
			if !strings.Contains(fibOut, check.prefix) {
				return joined("waiting for ", check.prefix, " in table ", check.table), nil
			}
		}
		return "", nil
	})

	// Warm up all three paths so VPP L2FIB learns all three pipe-BVI MACs.
	mustBridgePing(t, v, container, "ns-red", "10.10.2.2")
	mustBridgePing(t, v, container, "ns-blue", "10.10.3.2")
	mustBridgePing(t, v, container, "ns-green", "10.10.1.2")

	awaitCCVLANCondition(t, v, daemon, 10*time.Second, "VPP L2FIB learned all 3 pipe MACs", func() (string, error) {
		l2Out, ok := v.vppctl(container, "show l2fib verbose")
		if !ok {
			return "show l2fib verbose failed", nil
		}
		for _, want := range []string{redBrEnd, blueBrEnd, greenBrEnd} {
			if !strings.Contains(l2Out, want) {
				return joined("waiting for ", want, " in L2FIB: ", l2Out), nil
			}
		}
		return "", nil
	})

	// Record post-warmup baseline TX packet counters on green and blue bridged pipe ends.
	greenBefore := readVPPInterfaceTxPackets(t, v, container, greenBrEnd)
	blueBefore := readVPPInterfaceTxPackets(t, v, container, blueBrEnd)

	// Send 20 steady-state unicast pings red -> blue; L2FIB switches directly to blue.
	if out, ok := v.containerText(container, "ip", "netns", "exec", "ns-red", "ping", "-c", "20", "-i", "0.02", "-W", "1", "10.10.2.2"); !ok {
		t.Fatalf("steady-state 20 unicast pings ns-red -> 10.10.2.2 failed:\n%s", out)
	}

	greenAfter := readVPPInterfaceTxPackets(t, v, container, greenBrEnd)
	blueAfter := readVPPInterfaceTxPackets(t, v, container, blueBrEnd)

	if greenDelta := greenAfter - greenBefore; greenDelta != 0 {
		l2Out, _ := v.vppctl(container, "show l2fib verbose")
		bdOut, _ := v.vppctl(container, "show bridge-domain 1 detail")
		t.Fatalf("expected 0 steady-state flood packets on green (%s), got delta=%d (before=%d after=%d)\nL2FIB:\n%s\nBD:\n%s",
			greenBrEnd, greenDelta, greenBefore, greenAfter, l2Out, bdOut)
	}
	if blueDelta := blueAfter - blueBefore; blueDelta < 20 {
		t.Fatalf("expected >=20 unicast packets forwarded to blue (%s), got delta=%d (before=%d after=%d)",
			blueBrEnd, blueDelta, blueBefore, blueAfter)
	}

	// Reload tearing down bridge and cross-connects -> verify BD, loop0, and pipes removed.
	if err := v.reloadConfig(container, "cc-bridge", vppCCBridge3NITornDownConfig(), daemon); err != nil {
		t.Fatalf("reload teardown: %v", err)
	}
	awaitCCVLANCondition(t, v, daemon, 15*time.Second, "bridge BD, loopback, and pipes removed on teardown", func() (string, error) {
		out, ok := v.vppctl(container, "show interface")
		if !ok {
			return "show interface failed", nil
		}
		for _, gone := range []string{"pipe1", "pipe2", "pipe3", "loop0", "loop1", "loop2", "loop3"} {
			if strings.Contains(out, gone) {
				return joined("unexpected ", gone, " still present: ", out), nil
			}
		}
		if bdOut, ok := v.vppctl(container, "show bridge-domain"); ok && strings.Contains(bdOut, "ze:br0") {
			return joined("bridge domain still present: ", bdOut), nil
		}
		return "", nil
	})
}

func findTaggedPipeEnd(v *vppIface, container, wantTag string) string {
	for _, pipeName := range []string{"pipe1", "pipe2", "pipe3"} {
		for _, slot := range []string{".0", ".1"} {
			end := joined(pipeName, slot)
			tagOut, ok := v.vppctl(container, joined("show interface tag ", end))
			if ok && strings.Contains(tagOut, wantTag) {
				return end
			}
		}
	}
	return ""
}

func readVPPInterfaceTxPackets(t *testing.T, v *vppIface, container, ifName string) uint64 {
	t.Helper()
	out, ok := v.vppctl(container, joined("show interface ", ifName))
	if !ok {
		t.Fatalf("show interface %s failed: %s", ifName, out)
	}
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 3 && fields[len(fields)-3] == "tx" && fields[len(fields)-2] == "packets" {
			n, err := strconv.ParseUint(fields[len(fields)-1], 10, 64)
			if err != nil {
				t.Fatalf("parse tx packets on %s from %q: %v", ifName, line, err)
			}
			return n
		}
	}
	t.Fatalf("tx packets counter not found for %s in:\n%s", ifName, out)
	return 0
}

func mustBridgePing(t *testing.T, v *vppIface, container, netns, dst string) {
	t.Helper()
	out, ok := v.containerText(container, "ip", "netns", "exec", netns, "ping", "-c", "2", "-W", "1", dst)
	if ok {
		return
	}
	logs, _ := exec.CommandContext(v.ctx, "docker", "logs", "--tail", "80", container).CombinedOutput()
	hwOut, _ := v.vppctl(container, "show hardware-interfaces")
	l2Out, _ := v.vppctl(container, "show l2fib verbose")
	bdOut, _ := v.vppctl(container, "show bridge-domain 1 detail")
	t.Fatalf("ping from %s to %s failed:\n%s\ndocker logs:\n%s\nhw:\n%s\nl2fib:\n%s\nbd:\n%s",
		netns, dst, out, string(logs), hwOut, l2Out, bdOut)
}
