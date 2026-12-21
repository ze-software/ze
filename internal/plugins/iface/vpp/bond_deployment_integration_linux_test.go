//go:build integration && linux && ze_vpp

// Design: docs/research/vpp-deployment-reference.md -- real VPP v26.06 bond/LACP deployment proof
// Related: bond.go -- CreateBond, BondAddMember, BondDelMember, fillBondInfos, ShouldDrainBonds

package ifacevpp

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

const vppBondDeploymentImage = "ze-vpp-deployment:latest"

func TestVPPBondLACPDeployment(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatalf("docker is required for %s: %v", t.Name(), err)
	}
	sockDir := t.TempDir()
	startupPath := filepath.Join(sockDir, "startup.conf")
	settings := &vppcomp.VPPSettings{
		Enabled:   true,
		APISocket: "/run/vpp/api.sock",
		Memory: vppcomp.MemorySettings{
			MainHeap:     "256M",
			HugepageSize: "default",
			Buffers:      16384,
		},
		Stats: vppcomp.StatsSettings{
			SegmentSize:  "64M",
			SocketPath:   "/run/vpp/stats.sock",
			PollInterval: 30,
		},
		LCP: vppcomp.LCPSettings{
			Enabled:    true,
			Sync:       true,
			AutoSubint: true,
			Netns:      "",
		},
		Plugins: vppcomp.PluginSettings{
			DPDK:     new(false),
			AFPacket: new(true),
			LACP:     true,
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
	// #nosec G204 -- fixed test image and freshly created temp socket dir
	out, err := exec.CommandContext(ctx, "docker", "run", "--rm", "-d", "--privileged",
		"-v", sockDir+":/run/vpp",
		"-v", sockDir+":/var/log/vpp",
		vppBondDeploymentImage,
		"/usr/bin/vpp", "-c", "/run/vpp/startup.conf",
	).CombinedOutput()
	if err != nil {
		t.Fatalf("start %s: %v (%s)", vppBondDeploymentImage, err, out)
	}
	cid := strings.TrimSpace(string(out))
	t.Cleanup(func() {
		if t.Failed() {
			if logBytes, lErr := os.ReadFile(filepath.Join(sockDir, "vpp.log")); lErr == nil { //nolint:gosec // test-owned log file in t.TempDir()
				t.Logf("vpp.log:\n%s", logBytes)
			}
		}
		rmCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = exec.CommandContext(rmCtx, "docker", "rm", "-f", cid).Run() //nolint:gosec // test-owned container ID
	})

	vppctl := func(args ...string) string {
		t.Helper()
		cmdArgs := append([]string{"exec", cid, "vppctl", "-s", "/run/vpp/cli.sock"}, args...)
		res, cmdErr := exec.CommandContext(ctx, "docker", cmdArgs...).CombinedOutput() //nolint:gosec // fixed container ID and test args
		if cmdErr != nil {
			t.Fatalf("vppctl %v: %v (%s)", args, cmdErr, res)
		}
		return string(res)
	}
	execShell := func(script string) {
		t.Helper()
		res, cmdErr := exec.CommandContext(ctx, "docker", "exec", cid, "sh", "-c", script).CombinedOutput() //nolint:gosec // fixed container ID and constant test script
		if cmdErr != nil {
			t.Fatalf("container sh %q: %v (%s)", script, cmdErr, res)
		}
	}

	apiSock := filepath.Join(sockDir, "api.sock")
	cliSock := filepath.Join(sockDir, "cli.sock")
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(apiSock); err == nil {
			if _, err := os.Stat(cliSock); err == nil {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := os.Stat(apiSock); err != nil {
		t.Fatalf("VPP api.sock did not appear at %s: %v", apiSock, err)
	}
	execShell("chmod 0666 /run/vpp/api.sock")

	pluginsOut := vppctl("show", "plugins")
	for _, want := range []string{"lacp_plugin.so", "tap_plugin.so", "linux_cp_plugin.so"} {
		if !strings.Contains(pluginsOut, want) {
			t.Fatalf("%s missing from VPP show plugins:\n%s", want, pluginsOut)
		}
	}
	versionOut := strings.TrimSpace(vppctl("show", "version"))
	t.Logf("VPP version: %s", versionOut)

	execShell("ip link add veth0 type veth peer name veth0p && ip link set veth0 up && ip link set veth0p up && ip link add veth1 type veth peer name veth1p && ip link set veth1 up && ip link set veth1p up")
	vppctl("create", "host-interface", "name", "veth0")
	vppctl("create", "host-interface", "name", "veth1")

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

	origLCP := getActiveLCPSettings
	origExt := getActiveVPPExternal
	t.Cleanup(func() {
		getActiveLCPSettings = origLCP
		getActiveVPPExternal = origExt
	})
	getActiveLCPSettings = func() (vppcomp.LCPSettings, bool) { return vppcomp.LCPSettings{Enabled: true, Netns: ""}, true }
	getActiveVPPExternal = func() (bool, bool) { return false, true }

	b := &vppBackendImpl{ch: ch, chReady: true, names: newNameMap()}
	if err := b.populateNameMap(); err != nil {
		t.Fatalf("populateNameMap: %v", err)
	}

	spec := iface.BondSpec{
		Name:       "bond0",
		Mode:       iface.BondMode8023AD,
		HashPolicy: iface.BondHashPolicyLayer34,
		LACPRate:   iface.BondLACPRateFast,
		LACPMode:   iface.BondLACPModeActive,
	}
	if err := b.CreateBond(spec); err != nil {
		t.Fatalf("CreateBond: %v", err)
	}
	bondDetails := vppctl("show", "bond", "details")
	t.Logf("show bond details:\n%s", bondDetails)
	if !strings.Contains(bondDetails, "BondEthernet0") || !strings.Contains(bondDetails, "lacp") {
		t.Fatalf("expected BondEthernet0 in lacp mode, got:\n%s", bondDetails)
	}

	if err := b.BondAddMember("bond0", "host-veth0", spec); err != nil {
		t.Fatalf("BondAddMember host-veth0: %v", err)
	}
	if err := b.BondAddMember("bond0", "host-veth1", spec); err != nil {
		t.Fatalf("BondAddMember host-veth1: %v", err)
	}
	lacpOut := vppctl("show", "lacp")
	t.Logf("show lacp:\n%s", lacpOut)
	if !strings.Contains(lacpOut, "host-veth0") || !strings.Contains(lacpOut, "host-veth1") {
		t.Fatalf("expected both members in show lacp, got:\n%s", lacpOut)
	}

	infos, err := b.ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces: %v", err)
	}
	var gotBond *iface.InterfaceInfo
	for i := range infos {
		if infos[i].Name == "bond0" {
			gotBond = &infos[i]
		}
	}
	if gotBond == nil || gotBond.Type != iface.TypeBond || gotBond.Bond == nil {
		t.Fatalf("expected bond0 InterfaceInfo with Bond payload, got %+v", gotBond)
	}
	t.Logf("ListInterfaces bond0: os=%s type=%s bond=%+v", gotBond.OsName, gotBond.Type, gotBond.Bond)
	if gotBond.Bond.Mode != "802.3ad" || gotBond.Bond.HashPolicy != "layer3+4" || gotBond.Bond.LACPRate != "fast" || gotBond.Bond.LACPMode != "active" {
		t.Fatalf("unexpected BondInfo: %+v", gotBond.Bond)
	}
	if len(gotBond.Bond.Members) != 2 {
		t.Fatalf("expected 2 members, got %+v", gotBond.Bond.Members)
	}
	for _, m := range gotBond.Bond.Members {
		if m.ActorSystemID == "" || m.ActorState == "" {
			t.Fatalf("member missing LACP actor state: %+v", m)
		}
		if m.LACPDURx != nil || m.LACPDUTx != nil {
			t.Fatalf("expected omitted LACPDU counters on VPP, got %+v", m)
		}
	}

	if err := b.SetupLCPPair("bond0", "bond0"); err != nil {
		t.Fatalf("SetupLCPPair on bond0: %v", err)
	}
	if err := b.SetupLCPPair("host-veth0", "host-veth0"); err == nil {
		t.Fatal("expected SetupLCPPair on enslaved member host-veth0 to be refused")
	}

	// Simulate OnDrain graceful withdrawal.
	if err := b.BondDelMember("host-veth0"); err != nil {
		t.Fatalf("BondDelMember host-veth0: %v", err)
	}
	if err := b.BondDelMember("host-veth1"); err != nil {
		t.Fatalf("BondDelMember host-veth1: %v", err)
	}
	afterDetach := vppctl("show", "bond", "details")
	if strings.Contains(afterDetach, "host-veth0") || strings.Contains(afterDetach, "host-veth1") {
		t.Fatalf("expected members detached, got:\n%s", afterDetach)
	}

	if err := b.DeleteInterface("bond0"); err != nil {
		t.Fatalf("DeleteInterface bond0: %v", err)
	}
	afterDelete := vppctl("show", "bond")
	if strings.Contains(afterDelete, "BondEthernet0") {
		t.Fatalf("expected BondEthernet0 deleted, got:\n%s", afterDelete)
	}
}
