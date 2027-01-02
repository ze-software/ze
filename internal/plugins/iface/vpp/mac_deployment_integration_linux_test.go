//go:build integration && linux && ze_vpp

// Design: docs/research/vpp-deployment-reference.md -- real VPP v26.06 MAC change capability deployment proof
// Related: mac_capability.go -- VerifyMACChange, macChangeRefusal
// Related: query.go -- vppBackendImpl.SetMACAddress, vppBackendImpl.GetMACAddress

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

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// vppMACDeploymentImage is the VPP image `./le build vpp deployment` builds.
const vppMACDeploymentImage = "ze-vpp-deployment:latest"

// vppMACCLISocket is VPP's command-line socket inside the container.
const vppMACCLISocket = vppcomp.DefaultCLISocket

// vppMACTarget is the locally administered unicast MAC tested against VPP.
const vppMACTarget = "02:aa:bb:cc:dd:ee"

// TestVPPMACChangeCapabilityDeployment proves live VPP v26.06 MAC-change
// verification and apply-time refusal behavior against ze-vpp-deployment:latest.
//
// VALIDATES: AC-1, AC-2, AC-3, and A-1 on real VPP v26.06 for a capable
// loopback and zero-L2Address interfaces (local0 and an IPIP tunnel).
// PREVENTS: false verify-time refusals on loopbacks, missed verify-time
// refusals on zero-L2Address VPP interfaces, and opaque retval apply errors.
func TestVPPMACChangeCapabilityDeployment(t *testing.T) {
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
		Plugins: vppcomp.PluginSettings{
			DPDK: new(false),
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
	container := "ze-vpp-mac-" + strconv.Itoa(os.Getpid())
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
		Image:        vppMACDeploymentImage,
		Capabilities: []string{"NET_ADMIN", "SYS_ADMIN", "IPC_LOCK"},
		Mounts: []interoplab.Mount{
			{Source: sockDir, Target: vppcomp.DefaultRunDir},
			{Source: sockDir, Target: "/var/log/ze-vpp"},
		},
		Entrypoint: "/usr/bin/vpp",
		Command:    []string{"-c", vppcomp.DefaultRunDir + "/startup.conf"},
	}); err != nil {
		t.Fatalf("start %s: %v. Fix: `./le build vpp deployment` builds the image", vppMACDeploymentImage, err)
	}

	vppctl := func(args ...string) string {
		t.Helper()
		result, execErr := docker.Exec(ctx, container, append([]string{"vppctl", "-s", vppMACCLISocket}, args...), nil)
		if execErr != nil {
			t.Fatalf("vppctl %v: %v (%s)", args, execErr, result.Stdout)
		}
		return result.Stdout
	}
	execShell := func(script string) {
		t.Helper()
		result, execErr := docker.Exec(ctx, container, []string{"sh", "-c", script}, nil)
		if execErr != nil {
			t.Fatalf("container sh %q: %v (%s)", script, execErr, result.Stdout)
		}
	}

	apiSock := filepath.Join(sockDir, "api.sock")
	cliSock := filepath.Join(sockDir, "cli.sock")
	waitForVPPSockets(t, apiSock, cliSock, 30*time.Second)
	execShell("chmod 0666 " + vppcomp.DefaultAPISocket)

	versionOut := strings.TrimSpace(vppctl("show", "version"))
	t.Logf("VPP version: %s", versionOut)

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

	b := &vppBackendImpl{
		ch: ch,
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
	if err := b.readNames(); err != nil {
		t.Fatalf("readNames: %v", err)
	}

	// (a) Capable loopback (AC-2): verify accepts and SetMACAddress persists.
	const dummyName = "dum0"
	if err := b.CreateDummy(dummyName); err != nil {
		t.Fatalf("CreateDummy(%q): %v", dummyName, err)
	}
	if err := b.VerifyMACChange(dummyName, vppMACTarget, "interface dummy "+dummyName); err != nil {
		t.Fatalf("VerifyMACChange(%q): expected nil on loopback, got %v", dummyName, err)
	}
	if err := b.SetMACAddress(dummyName, vppMACTarget); err != nil {
		t.Fatalf("SetMACAddress(%q, %q): %v", dummyName, vppMACTarget, err)
	}
	gotMAC, err := b.GetMACAddress(dummyName)
	if err != nil {
		t.Fatalf("GetMACAddress(%q): %v", dummyName, err)
	}
	if gotMAC != vppMACTarget {
		t.Fatalf("GetMACAddress(%q) = %q, want %q", dummyName, gotMAC, vppMACTarget)
	}

	// (b) Zero-L2Address built-in local0 (AC-1, AC-3).
	const localName = "local0"
	const localDevClass = "(VPP local)"
	verifyErr := b.VerifyMACChange(localName, vppMACTarget, "interface ethernet "+localName)
	assertMACVerifyRefusal(t, verifyErr, localName, localDevClass, vppMACTarget, "delete interface ethernet local0 mac address")
	t.Logf("local0 VerifyMACChange refusal:\n%s", verifyErr)

	applyErr := b.SetMACAddress(localName, vppMACTarget)
	assertMACApplyUnimplemented(t, applyErr, localName, localDevClass, vppMACTarget, "ze show interface | limit name local0 | extensive")
	t.Logf("local0 SetMACAddress refusal:\n%s", applyErr)

	// (c) Zero-L2Address IPIP tunnel (AC-1, AC-3).
	const ipipName = "ipip0"
	const ipipDevClass = "(VPP IPIP tunnel device)"
	if err := b.CreateTunnel(iface.TunnelSpec{
		Kind:          iface.TunnelKindIPIP,
		Name:          ipipName,
		LocalAddress:  "192.0.2.1",
		RemoteAddress: "192.0.2.2",
	}); err != nil {
		t.Fatalf("CreateTunnel(%q): %v", ipipName, err)
	}
	verifyErr = b.VerifyMACChange(ipipName, vppMACTarget, "interface ethernet "+ipipName)
	assertMACVerifyRefusal(t, verifyErr, ipipName, ipipDevClass, vppMACTarget, "delete interface ethernet ipip0 mac address")
	t.Logf("ipip0 VerifyMACChange refusal:\n%s", verifyErr)

	applyErr = b.SetMACAddress(ipipName, vppMACTarget)
	assertMACApplyUnimplemented(t, applyErr, ipipName, ipipDevClass, vppMACTarget, "ze show interface | limit name ipip0 | extensive")
	t.Logf("ipip0 SetMACAddress refusal:\n%s", applyErr)

	// (d) Clean up created interfaces and close the backend cleanly.
	if err := b.DeleteInterface(ipipName); err != nil {
		t.Fatalf("DeleteInterface(%q): %v", ipipName, err)
	}
	if err := b.DeleteInterface(dummyName); err != nil {
		t.Fatalf("DeleteInterface(%q): %v", dummyName, err)
	}
	if err := b.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func waitForVPPSockets(t *testing.T, apiSock, cliSock string, timeout time.Duration) {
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

func assertMACVerifyRefusal(t *testing.T, err error, ifaceName, wantDevClass, wantMAC, wantFix string) {
	t.Helper()
	if err == nil {
		t.Fatalf("VerifyMACChange(%q): expected refusal, got nil", ifaceName)
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("VerifyMACChange(%q): expected *opererr.Error, got %T: %v", ifaceName, err, err)
	}
	rendered := opErr.Error()
	for _, want := range []string{ifaceName, wantMAC, "interface has no L2 hardware address"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("VerifyMACChange(%q) error missing %q:\n%s", ifaceName, want, rendered)
		}
	}
	if wantDevClass != "" {
		if !strings.Contains(rendered, wantDevClass) {
			t.Errorf("VerifyMACChange(%q) error missing %q:\n%s", ifaceName, wantDevClass, rendered)
		}
	}
	if opErr.Fix() != wantFix {
		t.Errorf("VerifyMACChange(%q) Fix() = %q, want %q", ifaceName, opErr.Fix(), wantFix)
	}
}

func assertMACApplyUnimplemented(t *testing.T, err error, ifaceName, wantDevClass, wantMAC, wantFix string) {
	t.Helper()
	if err == nil {
		t.Fatalf("SetMACAddress(%q): expected refusal, got nil", ifaceName)
	}
	if !errors.Is(err, api.UNIMPLEMENTED) {
		t.Errorf("SetMACAddress(%q): expected errors.Is(err, api.UNIMPLEMENTED), got: %v", ifaceName, err)
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("SetMACAddress(%q): expected *opererr.Error, got %T: %v", ifaceName, err, err)
	}
	rendered := opErr.Error()
	for _, want := range []string{ifaceName, wantMAC, api.UNIMPLEMENTED.Error()} {
		if !strings.Contains(rendered, want) {
			t.Errorf("SetMACAddress(%q) error missing %q:\n%s", ifaceName, want, rendered)
		}
	}
	if wantDevClass != "" {
		if !strings.Contains(rendered, wantDevClass) {
			t.Errorf("SetMACAddress(%q) error missing %q:\n%s", ifaceName, wantDevClass, rendered)
		}
	}
	if strings.Contains(rendered, "retval=") {
		t.Errorf("SetMACAddress(%q) error must not contain bare retval=:\n%s", ifaceName, rendered)
	}
	if opErr.Fix() != wantFix {
		t.Errorf("SetMACAddress(%q) Fix() = %q, want %q", ifaceName, opErr.Fix(), wantFix)
	}
}
