//go:build integration && linux

// Design: docs/architecture/testing/interop.md -- live VPP v26.06 cross-connect VLAN multiplexing deployment proof
// Related: vppiface_cc_vlan.go -- declarative cross-connect VLAN and multi-VRF configurations
// Related: docs/research/vpp-deployment-reference.md -- VPP pipe UserInstance >= 1 MAC and per-VLAN pipe design

package testdeployment

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

type ccVLANEndpoint struct {
	netns   string
	hostDev string
	vppDev  string
	v4Addr  string
	v4GW    string
	v6Addr  string
	v6GW    string
}

// TestVPPIfaceCrossConnectVLANDeployment proves on live ze-vpp-deployment:latest
// (VPP v26.06) that one cross-connect (`xc0`: `xc-a` <-> `xc-b`) multiplexes
// `vlan-id 10` (`red-10`/`blue-10`) and `vlan-id 20` (`red-20`/`blue-20`) over
// separate UserInstance >= 1 pipes with distinct non-zero MACs, carries
// isolated IPv4 and IPv6 traffic across each VLAN with zero cross-VLAN leak,
// and tears down partially and atomically on reload.
//
// VALIDATES: spec-vrf-vpp-advanced Phase 2: per-VLAN pipe multiplexing on real
// VPP v26.06 with VRF isolation and atomic pipe teardown.
// PREVENTS: pipe0 all-zero MAC collisions, cross-VLAN VRF leakage, or leaked
// per-VLAN VPP pipes after reload removal.
func TestVPPIfaceCrossConnectVLANDeployment(t *testing.T) {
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
	work, err := scratchDir(root, "vpp-cc-vlan-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "startup.conf"), []byte(standaloneStartupConfig(false)), 0o644); err != nil { //nolint:gosec // scratch file VPP reads inside the container
		t.Fatal(err)
	}
	cfgDir := filepath.Join(work, "ze", "cc-vlan")
	if err := os.MkdirAll(cfgDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "ze.conf"), []byte(vppCCVLANInitialConfig()), 0o644); err != nil { //nolint:gosec // scratch file ze reads inside the container
		t.Fatal(err)
	}

	container := joined(vppEvidenceContainerName(), "-cc-vlan")
	spec := v.containerSpec(container, work)
	spec.Capabilities = append(spec.Capabilities, bgpCapabilitySysAdmin)
	spec.LockedMemoryBytes = 512 << 20
	remove, err := startProofContainer(v.ctx, v.Docker, spec)
	if remove != nil {
		defer func() {
			if removal := remove(); removal != "" {
				t.Error("remove cc-vlan container:", removal)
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
		{netns: "ns-r10", hostDev: "r10-host", vppDev: "r10-vpp", v4Addr: "10.10.1.2/24", v4GW: "10.10.1.1", v6Addr: "fd00:10:1::2/64", v6GW: "fd00:10:1::1"},
		{netns: "ns-b10", hostDev: "b10-host", vppDev: "b10-vpp", v4Addr: "10.10.2.2/24", v4GW: "10.10.2.1", v6Addr: "fd00:10:2::2/64", v6GW: "fd00:10:2::1"},
		{netns: "ns-r20", hostDev: "r20-host", vppDev: "r20-vpp", v4Addr: "10.20.1.2/24", v4GW: "10.20.1.1", v6Addr: "fd00:20:1::2/64", v6GW: "fd00:20:1::1"},
		{netns: "ns-b20", hostDev: "b20-host", vppDev: "b20-vpp", v4Addr: "10.20.2.2/24", v4GW: "10.20.2.1", v6Addr: "fd00:20:2::2/64", v6GW: "fd00:20:2::1"},
	}
	setupCCVLANEndpoints(t, v, container, endpoints)

	if err := v.stageConfig(container, "cc-vlan"); err != nil {
		t.Fatal(err)
	}
	daemon, seen, err := v.startReloadable(container, "cc-vlan")
	if err != nil {
		t.Fatal(err)
	}
	defer v.stopVPPProcess(daemon, seen)
	if !await(seen, vppDaemonReadyLine, daemon, v.ScenarioWait) {
		t.Fatalf("ze did not become ready:\n%s", seen.tailLines())
	}

	awaitCCVLANCondition(t, v, daemon, 15*time.Second, "VPP pipe1/pipe2/pipe3 up with isolated IPv4/IPv6 routes", func() (string, error) {
		out, ok := v.vppctl(container, "show interface")
		if !ok {
			return "show interface failed", nil
		}
		if strings.Contains(out, "pipe0") {
			return "", fmt.Errorf("unexpected pipe0 with all-zero MAC in VPP: %s", out)
		}
		for _, want := range []string{"pipe1", "pipe2", "pipe3"} {
			if !strings.Contains(out, want) {
				return joined("waiting for ", want, " in show interface: ", out), nil
			}
		}
		for _, check := range []struct {
			table  string
			prefix string
			isIP6  bool
		}{
			{table: "1001", prefix: "10.254.10.0/30"},
			{table: "1002", prefix: "10.254.10.0/30"},
			{table: "1003", prefix: "10.254.20.0/30"},
			{table: "1004", prefix: "10.254.20.0/30"},
			{table: "1001", prefix: "fd00:254:10::/126", isIP6: true},
			{table: "1002", prefix: "fd00:254:10::/126", isIP6: true},
			{table: "1003", prefix: "fd00:254:20::/126", isIP6: true},
			{table: "1004", prefix: "fd00:254:20::/126", isIP6: true},
		} {
			cmd := joined("show ip fib table ", check.table)
			if check.isIP6 {
				cmd = joined("show ip6 fib table ", check.table)
			}
			fibOut, ok := v.vppctl(container, cmd)
			if !ok {
				return joined(cmd, " failed"), nil
			}
			if !strings.Contains(fibOut, check.prefix) {
				return joined("waiting for ", check.prefix, " in table ", check.table), nil
			}
		}
		return "", nil
	})

	hwOut, ok := v.vppctl(container, "show hardware-interfaces")
	if !ok {
		t.Fatal("vppctl show hardware-interfaces failed")
	}
	if strings.Contains(hwOut, "Ethernet address 00:00:00:00:00:00") {
		t.Fatalf("found all-zero pipe MAC in show hardware-interfaces:\n%s", hwOut)
	}

	assertCCVLANPing(t, v, container, "ns-r10", false, "10.10.2.2", true)
	assertCCVLANPing(t, v, container, "ns-r10", true, "fd00:10:2::2", true)
	assertCCVLANPing(t, v, container, "ns-r20", false, "10.20.2.2", true)
	assertCCVLANPing(t, v, container, "ns-r20", true, "fd00:20:2::2", true)

	assertCCVLANPing(t, v, container, "ns-r10", false, "10.20.2.2", false)
	assertCCVLANPing(t, v, container, "ns-r10", false, "10.254.20.2", false)
	assertCCVLANPing(t, v, container, "ns-r10", true, "fd00:20:2::2", false)

	pipeVLAN10, pipeVLAN20 := ccVLANPipeNames(t, v, container)
	if err := v.reloadConfig(container, "cc-vlan", vppCCVLANOnly10Config(), daemon); err != nil {
		t.Fatalf("reload to VLAN 10 only: %v", err)
	}
	awaitCCVLANCondition(t, v, daemon, 15*time.Second, "VLAN 20 pipe deleted while VLAN 10 pipe remains", func() (string, error) {
		out, ok := v.vppctl(container, "show interface")
		if !ok {
			return "show interface failed", nil
		}
		if strings.Contains(out, pipeVLAN20) {
			return joined(pipeVLAN20, " still present after VLAN 20 removal: ", out), nil
		}
		if !strings.Contains(out, "pipe1") {
			return joined("pipe1 unexpectedly missing: ", out), nil
		}
		if !strings.Contains(out, pipeVLAN10) {
			return joined(pipeVLAN10, " unexpectedly missing: ", out), nil
		}
		return "", nil
	})
	assertCCVLANPing(t, v, container, "ns-r10", false, "10.10.2.2", true)
	assertCCVLANPing(t, v, container, "ns-r10", true, "fd00:10:2::2", true)

	if err := v.reloadConfig(container, "cc-vlan", vppCCVLANTornDownConfig(), daemon); err != nil {
		t.Fatalf("reload teardown: %v", err)
	}
	awaitCCVLANCondition(t, v, daemon, 15*time.Second, "all pipes removed on cross-connect delete", func() (string, error) {
		out, ok := v.vppctl(container, "show interface")
		if !ok {
			return "show interface failed", nil
		}
		if strings.Contains(out, "pipe1") || strings.Contains(out, "pipe2") || strings.Contains(out, "pipe3") {
			return joined("unexpected pipe still present: ", out), nil
		}
		return "", nil
	})
}

func ccVLANPipeNames(t *testing.T, v *vppIface, container string) (vlan10, vlan20 string) {
	t.Helper()
	for _, pipeName := range []string{"pipe2", "pipe3"} {
		tagOut, ok := v.vppctl(container, joined("show interface tag ", pipeName, ".0"))
		if !ok {
			t.Fatalf("show interface tag %s.0 failed: %s", pipeName, tagOut)
		}
		switch {
		case strings.Contains(tagOut, ".10"):
			vlan10 = pipeName
		case strings.Contains(tagOut, ".20"):
			vlan20 = pipeName
		}
	}
	if vlan10 == "" || vlan20 == "" || vlan10 == vlan20 {
		t.Fatalf("could not assign VLAN 10/20 pipes from tags: vlan10=%q vlan20=%q", vlan10, vlan20)
	}
	return vlan10, vlan20
}

func setupCCVLANEndpoints(t *testing.T, v *vppIface, container string, endpoints []ccVLANEndpoint) {
	t.Helper()
	for _, ep := range endpoints {
		argvs := [][]string{
			{"ip", "netns", "add", ep.netns},
			{"ip", "link", "add", ep.hostDev, "type", "veth", "peer", "name", ep.vppDev},
			{"ip", "link", "set", ep.hostDev, "netns", ep.netns},
			{"ip", "link", "set", ep.vppDev, "up"},
			{"ip", "netns", "exec", ep.netns, "ip", "link", "set", "lo", "up"},
			{"ip", "netns", "exec", ep.netns, "ip", "link", "set", ep.hostDev, "up"},
			{"ip", "netns", "exec", ep.netns, "ip", "addr", "add", ep.v4Addr, "dev", ep.hostDev},
			{"ip", "netns", "exec", ep.netns, "ip", "route", "replace", "default", "via", ep.v4GW},
			{"ip", "netns", "exec", ep.netns, "ip", "-6", "addr", "add", ep.v6Addr, "dev", ep.hostDev, "nodad"},
			{"ip", "netns", "exec", ep.netns, "ip", "-6", "route", "replace", "default", "via", ep.v6GW},
		}
		for _, argv := range argvs {
			if out, ok := v.containerText(container, argv...); !ok {
				t.Fatalf("setup %s (%v): %s", ep.netns, argv, out)
			}
		}
		if out, ok := v.vppctl(container, joined("create host-interface name ", ep.vppDev)); !ok {
			t.Fatalf("vppctl create host-interface name %s failed: %s", ep.vppDev, out)
		}
		if out, ok := v.vppctl(container, joined("set interface state host-", ep.vppDev, " up")); !ok {
			t.Fatalf("vppctl set interface state host-%s up failed: %s", ep.vppDev, out)
		}
	}
}

func awaitCCVLANCondition(
	t *testing.T,
	v *vppIface,
	daemon *running,
	timeout time.Duration,
	desc string,
	check func() (string, error),
) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	for {
		if daemon.exited() {
			t.Fatalf("daemon exited while waiting for %s (last=%s)", desc, last)
		}
		pending, err := check()
		if err != nil {
			t.Fatalf("%s: %v", desc, err)
		}
		if pending == "" {
			return
		}
		last = pending
		if !time.Now().Before(deadline) {
			t.Fatalf("timed out waiting for %s: %s", desc, last)
		}
		select {
		case <-v.ctx.Done():
			t.Fatalf("canceled while waiting for %s: %v", desc, v.ctx.Err())
		case <-time.After(vppQueryPoll):
		}
	}
}

func assertCCVLANPing(t *testing.T, v *vppIface, container, netns string, isIP6 bool, dst string, wantOK bool) {
	t.Helper()
	argv := []string{"ip", "netns", "exec", netns, "ping"}
	if isIP6 {
		argv = append(argv, "-6")
	}
	argv = append(argv, "-c", "2", "-W", "1", dst)
	out, ok := v.containerText(container, argv...)
	if wantOK {
		if !ok {
			t.Fatalf("expected ping from %s to %s to succeed:\n%s", netns, dst, out)
		}
		return
	}
	if ok {
		t.Fatalf("expected cross-VLAN ping from %s to %s to fail, but it succeeded:\n%s", netns, dst, out)
	}
}
