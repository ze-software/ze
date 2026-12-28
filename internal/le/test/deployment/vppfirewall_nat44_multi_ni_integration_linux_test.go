//go:build integration && linux

// Design: docs/architecture/testing/interop.md -- live VPP v26.06 multi-instance NAT44-ED proof
// Related: vppfirewall_nat44_multi_ni.go -- declarative multi-VRF overlapping NAT44 configurations

package testdeployment

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// TestVPPFirewallNAT44MultiNIDeployment proves on live
// ze-vpp-deployment:latest (VPP v26.06) that two non-default network instances
// (`red` table 1001, `blue` table 1002) with identical overlapping 10.0.0.0/24
// LAN subnets run isolated NAT44-ED SNAT, reactive masquerade, and DNAT with
// separate VPP NAT VRF tables/routes, translate packets to each instance's
// pool/outside IP on the wire without cross-VRF leakage, shrink cleanly on
// reload, and tear down VRF tables/pools/mappings cleanly.
//
// VALIDATES: spec-vrf-vpp-advanced Phase 4, AC-5.
// PREVENTS: overlapping private subnets collapsing into global VRF 0, leaking
// sessions across instances, or leaving orphaned NAT VRF tables after reload.
func TestVPPFirewallNAT44MultiNIDeployment(t *testing.T) {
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
	work, err := scratchDir(root, "vpp-nat44-multi-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "startup.conf"), []byte(standaloneStartupConfig(false)), 0o644); err != nil { //nolint:gosec // scratch file VPP reads inside the container
		t.Fatal(err)
	}
	cfgDir := filepath.Join(work, "ze", "nat44-multi")
	if err := os.MkdirAll(cfgDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "ze.conf"), []byte(vppFirewallNAT44MultiNIInitialConfig()), 0o644); err != nil { //nolint:gosec // scratch file ze reads inside the container
		t.Fatal(err)
	}

	container := joined(vppEvidenceContainerName(), "-nat44-multi")
	spec := v.containerSpec(container, work)
	spec.Capabilities = append(spec.Capabilities, bgpCapabilitySysAdmin)
	spec.LockedMemoryBytes = 512 << 20
	remove, err := startProofContainer(v.ctx, v.Docker, spec)
	if remove != nil {
		defer func() {
			if removal := remove(); removal != "" {
				t.Error("remove nat44-multi container:", removal)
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
		{netns: "ns-r-lan", hostDev: "r-lan-host", vppDev: "r-lan", v4Addr: "10.0.0.2/24", v4GW: "10.0.0.1", v6Addr: "fd00:10:1::2/64", v6GW: "fd00:10:1::1"},
		{netns: "ns-r-wan", hostDev: "r-wan-host", vppDev: "r-wan", v4Addr: "198.51.100.2/24", v4GW: "198.51.100.1", v6Addr: "fd00:51:100::2/64", v6GW: "fd00:51:100::1"},
		{netns: "ns-b-lan", hostDev: "b-lan-host", vppDev: "b-lan", v4Addr: "10.0.0.2/24", v4GW: "10.0.0.1", v6Addr: "fd00:20:1::2/64", v6GW: "fd00:20:1::1"},
		{netns: "ns-b-wan", hostDev: "b-wan-host", vppDev: "b-wan", v4Addr: "203.0.113.2/24", v4GW: "203.0.113.20", v6Addr: "fd00:113:20::2/64", v6GW: "fd00:113:20::1"},
	}
	setupCCVLANEndpoints(t, v, container, endpoints)

	if err := v.stageConfig(container, "nat44-multi"); err != nil {
		t.Fatal(err)
	}
	daemon, seen, err := v.startReloadable(container, "nat44-multi")
	if err != nil {
		t.Fatal(err)
	}
	defer v.stopVPPProcess(daemon, seen)
	if !await(seen, vppDaemonReadyLine, daemon, v.ScenarioWait) {
		t.Fatalf("ze did not become ready:\n%s", seen.tailLines())
	}

	awaitCCVLANCondition(t, v, daemon, 20*time.Second, "VPP NAT44-ED VRF 1001/1002 pools, mappings, and output features", func() (string, error) {
		addrsOut, ok := v.vppctl(container, "show nat44 addresses")
		if !ok {
			return "show nat44 addresses failed", nil
		}
		for _, want := range []string{"198.51.100.10", "198.51.100.11", "tenant VRF: 1001", "203.0.113.20", "tenant VRF: 1002"} {
			if !strings.Contains(addrsOut, want) {
				return joined("waiting for ", want, " in show nat44 addresses:\n", addrsOut), nil
			}
		}
		mapOut, ok := v.vppctl(container, "show nat44 static mappings")
		if !ok {
			return "show nat44 static mappings failed", nil
		}
		for _, want := range []string{"198.51.100.10:8080", "203.0.113.20:8080", "vrf 1001", "vrf 1002"} {
			if !strings.Contains(mapOut, want) {
				return joined("waiting for ", want, " in show nat44 static mappings:\n", mapOut), nil
			}
		}
		ifacesOut, ok := v.vppctl(container, "show nat44 interfaces")
		if !ok {
			return "show nat44 interfaces failed", nil
		}
		if !strings.Contains(ifacesOut, "output-feature") {
			return joined("waiting for output-feature:\n", ifacesOut), nil
		}
		return "", nil
	})

	// Send traffic from both overlapping 10.0.0.2 hosts concurrently/sequentially
	// and verify translated WAN source IPs and separate VRF NAT sessions.
	if out, ok := v.containerText(container, "ip", "netns", "exec", "ns-r-wan", "ip", "route", "replace", "198.51.100.0/24", "dev", "r-wan-host"); !ok {
		t.Fatalf("prepare red WAN route failed:\n%s", out)
	}
	if out, ok := v.containerText(container, "ip", "netns", "exec", "ns-b-wan", "ip", "route", "replace", "203.0.113.0/24", "dev", "b-wan-host"); !ok {
		t.Fatalf("prepare blue WAN route failed:\n%s", out)
	}
	// Delete default route on WAN netns so ONLY translated SNAT IPs in the directly
	// connected WAN subnet can receive replies (untranslated 10.0.0.2 replies fail!).
	_, _ = v.containerText(container, "ip", "netns", "exec", "ns-r-wan", "ip", "route", "del", "default")
	_, _ = v.containerText(container, "ip", "netns", "exec", "ns-b-wan", "ip", "route", "del", "default")

	if out, ok := v.containerText(container, "ip", "netns", "exec", "ns-r-lan", "ping", "-c", "3", "-W", "2", "198.51.100.2"); !ok {
		sessOut, _ := v.vppctl(container, "show nat44 sessions")
		t.Fatalf("red overlapping 10.0.0.2 -> 198.51.100.2 SNAT ping failed:\n%s\nsessions:\n%s", out, sessOut)
	}
	if out, ok := v.containerText(container, "ip", "netns", "exec", "ns-b-lan", "ping", "-c", "3", "-W", "2", "203.0.113.2"); !ok {
		sessOut, _ := v.vppctl(container, "show nat44 sessions")
		t.Fatalf("blue overlapping 10.0.0.2 -> 203.0.113.2 masquerade ping failed:\n%s\nsessions:\n%s", out, sessOut)
	}

	sessOut, ok := v.vppctl(container, "show nat44 sessions")
	if !ok {
		t.Fatalf("show nat44 sessions failed")
	}
	for _, want := range []string{"198.51.100.", "203.0.113.20"} {
		if !strings.Contains(sessOut, want) {
			t.Fatalf("expected %q in VPP NAT44 sessions:\n%s", want, sessOut)
		}
	}

	// Reload removing instance blue -> verify VRF 1002 pool/mapping removed while VRF 1001 stays.
	if err := v.reloadConfig(container, "nat44-multi", vppFirewallNAT44MultiNIRedOnlyConfig(), daemon); err != nil {
		t.Fatalf("reload to red-only: %v", err)
	}
	awaitCCVLANCondition(t, v, daemon, 15*time.Second, "VRF 1002 NAT removed while VRF 1001 remains", func() (string, error) {
		addrsOut, ok := v.vppctl(container, "show nat44 addresses")
		if !ok {
			return "show nat44 addresses failed", nil
		}
		if strings.Contains(addrsOut, "203.0.113.20") || strings.Contains(addrsOut, "1002") {
			return joined("VRF 1002 pool still present:\n", addrsOut), nil
		}
		if !strings.Contains(addrsOut, "198.51.100.10") || !strings.Contains(addrsOut, "1001") {
			return joined("VRF 1001 pool missing:\n", addrsOut), nil
		}
		return "", nil
	})

	// Full teardown -> verify zero addresses and zero static mappings remain.
	if err := v.reloadConfig(container, "nat44-multi", vppFirewallNAT44MultiNITornDownConfig(), daemon); err != nil {
		t.Fatalf("reload teardown: %v", err)
	}
	awaitCCVLANCondition(t, v, daemon, 15*time.Second, "all VPP NAT44 pools, mappings, and output features removed", func() (string, error) {
		addrsOut, ok := v.vppctl(container, "show nat44 addresses")
		if !ok {
			return "show nat44 addresses failed", nil
		}
		if strings.Contains(addrsOut, "198.51.100.") {
			return joined("SNAT pool still present:\n", addrsOut), nil
		}
		mapOut, ok := v.vppctl(container, "show nat44 static mappings")
		if !ok {
			return "show nat44 static mappings failed", nil
		}
		if strings.Contains(mapOut, "127.0.0.1:65535") || strings.Contains(mapOut, "vrf 1001") || strings.Contains(mapOut, "vrf 1002") {
			return joined("static mappings still present:\n", mapOut), nil
		}
		return "", nil
	})
}
