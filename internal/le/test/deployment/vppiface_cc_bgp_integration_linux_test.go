//go:build integration && linux

// Design: docs/architecture/testing/interop.md -- live VPP v26.06 cross-connect BGP & LCP deployment proof
// Related: vppiface_cc_bgp.go -- declarative cross-connect BGP and teardown configurations
// Related: docs/research/vpp-deployment-reference.md -- BVI loopback wrapper for pipe LCP & L2 forwarding

package testdeployment

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// TestVPPIfaceCrossConnectBGPDeployment proves on live ze-vpp-deployment:latest
// (VPP v26.06 with linux-cp enabled) that unbridged `cross-connect` base ports
// (`xc-a`/`xc-b`) and per-VLAN units (`xc-a.10`/`xc-b.10`) receive BVI-wrapped
// LCP TAPs enslaved in mirrored Linux VRFs (`red` table 1001, `blue` table
// 1002), establish single-hop eBGP (TTL=1) across VPP, exchange connected host
// prefixes (`10.10.1.0/24` <-> `10.10.2.0/24`) into VPP FIB tables, forward
// end-to-end host pings and both TTL=1 and TTL=255 packets across the
// cross-connect without decrementing IP TTL inside VPP, and tear down cleanly
// on reload.
//
// VALIDATES: spec-vrf-vpp-advanced Phase 5, AC-4: BGP and LCP TAP mirroring across
// VPP cross-connect ports and per-VLAN cross-connect units.
// PREVENTS: crashing VPP via raw-pipe LCP pairing, failing TTL=1 eBGP or
// TTL=255 GTSM packets across pipe BVI+LCP, missing Linux VRF enslavement,
// or leaked BVI/LCP/pipe state on reload teardown.
func TestVPPIfaceCrossConnectBGPDeployment(t *testing.T) {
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
	work, err := scratchDir(root, "vpp-cc-bgp-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "startup.conf"), []byte(standaloneStartupConfig(true)), 0o644); err != nil { //nolint:gosec // scratch file VPP reads inside the container
		t.Fatal(err)
	}
	cfgDir := filepath.Join(work, "ze", "cc-bgp")
	if err := os.MkdirAll(cfgDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "ze.conf"), []byte(vppCCBGPInitialConfig()), 0o644); err != nil { //nolint:gosec // scratch file ze reads inside the container
		t.Fatal(err)
	}

	container := joined(vppEvidenceContainerName(), "-cc-bgp")
	spec := v.containerSpec(container, work)
	spec.Capabilities = append(spec.Capabilities, bgpCapabilitySysAdmin)
	spec.LockedMemoryBytes = 512 << 20
	remove, err := startProofContainer(v.ctx, v.Docker, spec)
	if remove != nil {
		defer func() {
			if removal := remove(); removal != "" {
				t.Error("remove cc-bgp container:", removal)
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
	}
	setupCCVLANEndpoints(t, v, container, endpoints)

	loginCfg, err := (&VPP{vppIface: v}).vppShowLogin(container)
	if err != nil {
		t.Fatal(err)
	}
	sshLoginCfg := vrfSSHConfig("", "", "") + loginCfg
	if err := os.WriteFile(filepath.Join(cfgDir, "ze.conf"), []byte(vppCCBGPInitialConfig()+sshLoginCfg), 0o644); err != nil { //nolint:gosec // scratch file ze reads inside the container
		t.Fatal(err)
	}

	if err := v.stageConfig(container, "cc-bgp"); err != nil {
		t.Fatal(err)
	}
	daemon, seen, err := v.startReloadable(container, "cc-bgp")
	if err != nil {
		t.Fatal(err)
	}
	defer v.stopVPPProcess(daemon, seen)
	if !await(seen, vppDaemonReadyLine, daemon, v.ScenarioWait) {
		t.Fatalf("ze did not become ready:\n%s", seen.tailLines())
	}

	zeBin := joined("/src/", filepath.ToSlash(daemonRel(v.Goarch)))
	zeEnv := []interoplab.EnvironmentVariable{
		{Name: fwWaitEnvSSHHost, Value: "127.0.0.1"},
		{Name: fwWaitEnvSSHPort, Value: vrfSSHMainPort},
		{Name: fwWaitEnvSSHUser, Value: vppShowUser},
		{Name: fwWaitEnvSSHPass, Value: vppShowCredential},
		{Name: "ZE_SSH_INSECURE", Value: vrfSSHInsecureTrue},
		{Name: zeConfigDirVariable, Value: filepath.Join(zeRunDir, "cc-bgp")},
		{Name: "XDG_DATA_HOME", Value: filepath.Join(zeRunDir, "cc-bgp")},
	}

	awaitCCVLANCondition(t, v, daemon, 25*time.Second, "VPP pipe BVIs, LCP pairs, mirrored Linux VRFs, Established eBGP, and VPP FIB routes", func() (string, error) {
		lcpOut, ok := v.vppctl(container, "show lcp")
		if !ok {
			return "vppctl show lcp failed", nil
		}
		for _, want := range []string{ccBGPPortA, ccBGPPortB, ccBGPPortA10, ccBGPPortB10} {
			if !strings.Contains(lcpOut, want) {
				return joined("waiting for ", want, " in show lcp: ", lcpOut), nil
			}
		}

		for _, tap := range []struct {
			dev string
			vrf string
		}{
			{ccBGPPortA, "red"},
			{ccBGPPortA10, "red"},
			{ccBGPPortB, "blue"},
			{ccBGPPortB10, "blue"},
		} {
			linkOut, ok := v.containerText(container, "ip", "-d", "link", "show", "dev", tap.dev)
			if !ok {
				return joined("waiting for Linux LCP TAP ", tap.dev, ": ", linkOut), nil
			}
			if !strings.Contains(linkOut, joined("master ", tap.vrf)) {
				return joined("waiting for ", tap.dev, " master ", tap.vrf, ": ", linkOut), nil
			}
		}

		redRes, redErr := v.Docker.Exec(v.ctx, container, []string{zeBin, "cli", "-c", "show network instance red bgp peer | json compact"}, zeEnv)
		if redErr != nil {
			return joined("show network instance red bgp peer failed: ", redErr.Error(), " stderr: ", redRes.Stderr), nil
		}
		if !strings.Contains(redRes.Stdout, "to-blue") || !strings.Contains(redRes.Stdout, `"state":"established"`) {
			return joined("waiting for red BGP peer to-blue Established: ", redRes.Stdout), nil
		}
		blueRes, blueErr := v.Docker.Exec(v.ctx, container, []string{zeBin, "cli", "-c", "show network instance blue bgp peer | json compact"}, zeEnv)
		if blueErr != nil {
			return joined("show network instance blue bgp peer failed: ", blueErr.Error(), " stderr: ", blueRes.Stderr), nil
		}
		if !strings.Contains(blueRes.Stdout, "to-red") || !strings.Contains(blueRes.Stdout, `"state":"established"`) {
			return joined("waiting for blue BGP peer to-red Established: ", blueRes.Stdout), nil
		}

		fibRed, ok := v.vppctl(container, "show ip fib table 1001 10.10.2.0/24")
		if !ok || !strings.Contains(fibRed, "10.254.0.2") {
			return joined("waiting for BGP-learned 10.10.2.0/24 via 10.254.0.2 in table 1001: ", fibRed), nil
		}
		fibBlue, ok := v.vppctl(container, "show ip fib table 1002 10.10.1.0/24")
		if !ok || !strings.Contains(fibBlue, "10.254.0.1") {
			return joined("waiting for BGP-learned 10.10.1.0/24 via 10.254.0.1 in table 1002: ", fibBlue), nil
		}
		return "", nil
	})

	// End-to-end host traffic forwarded via BGP-installed VPP FIB routes across xc0.
	assertCCVLANPing(t, v, container, "ns-red", false, "10.10.2.2", true)
	assertCCVLANPing(t, v, container, "ns-blue", false, "10.10.1.2", true)

	// Prove both TTL=1 (eBGP) and TTL=255 (GTSM) traverse the BVI+pipe+LCP TAPs intact across xc0.10.
	// Bind to VRF device `red` (-I red) rather than `ip vrf exec` because container /sys/fs/cgroup is read-only.
	for _, ttl := range []string{"1", "255"} {
		out, ok := v.containerText(container, "ping", "-I", "red", "-c", "2", "-W", "1", "-t", ttl, "10.254.10.2")
		if !ok {
			t.Fatalf("expected TTL=%s ping across xc-a.10 -> xc-b.10 LCP TAPs to succeed:\n%s", ttl, out)
		}
	}

	// Reload teardown -> verify pipes, BVI loopbacks, and LCP pairs removed cleanly.
	if err := v.reloadConfig(container, "cc-bgp", vppCCBGPTornDownConfig()+sshLoginCfg, daemon); err != nil {
		t.Fatalf("reload teardown: %v", err)
	}
	awaitCCVLANCondition(t, v, daemon, 20*time.Second, "cross-connect pipes, BVIs, and LCP pairs removed on teardown", func() (string, error) {
		ifaceOut, ok := v.vppctl(container, "show interface")
		if !ok {
			return "show interface failed", nil
		}
		for _, gone := range []string{"pipe1", "pipe2", "loop0", "loop1", "loop2", "loop3"} {
			if strings.Contains(ifaceOut, gone) {
				return joined(gone, " still present after teardown: ", ifaceOut), nil
			}
		}
		lcpOut, ok := v.vppctl(container, "show lcp")
		if !ok {
			return "show lcp failed", nil
		}
		for _, gone := range []string{"xc-a", "xc-b"} {
			if strings.Contains(lcpOut, gone) {
				return joined("LCP pair ", gone, " still present after teardown: ", lcpOut), nil
			}
		}
		return "", nil
	})
}
