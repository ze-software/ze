// Design: docs/architecture/testing/qemu-integration.md -- unit checks for first-form QEMU vpp-bundle proof.
package testqemu

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

func TestVPPBundlePatchConfigMergesWithoutClobbering(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	src := `{
  "Hostname": "ze",
  "Packages": ["github.com/ze-software/ze/cmd/ze-serial-shell", "github.com/ze-software/ze/cmd/ze"],
  "PackageConfig": {
    "github.com/ze-software/ze/cmd/ze": {
      "CommandLineFlags": ["start"],
      "Environment": ["ZE_FOLDER=/usr/lib/ze"],
      "ExtraFileContents": {"/etc/linux-gpl-notice": "notice"},
      "ExtraFilePaths": {"/usr/lib/ze/vpp": "/cache/vpp-bundle/vpp-bundle"}
    }
  }
}`
	if err := os.WriteFile(cfgPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := patchVPPBundleConfig(cfgPath); err != nil {
		t.Fatalf("patchVPPBundleConfig: %v", err)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Hostname      string   `json:"Hostname"`
		Packages      []string `json:"Packages"`
		PackageConfig map[string]struct {
			CommandLineFlags  []string          `json:"CommandLineFlags"`
			Environment       []string          `json:"Environment"`
			ExtraFileContents map[string]string `json:"ExtraFileContents"`
			ExtraFilePaths    map[string]string `json:"ExtraFilePaths"`
		} `json:"PackageConfig"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Hostname != "ze" {
		t.Fatalf("Hostname = %q, want ze", parsed.Hostname)
	}
	if !slices.Contains(parsed.Packages, vppBundleProbePkg) {
		t.Fatalf("Packages missing probe %q: %v", vppBundleProbePkg, parsed.Packages)
	}
	zeCfg := parsed.PackageConfig[vppBundleZePkg]
	if zeCfg.ExtraFileContents["/etc/linux-gpl-notice"] != "notice" {
		t.Fatalf("ExtraFileContents clobbered: %v", zeCfg.ExtraFileContents)
	}
	if !slices.Contains(zeCfg.Environment, "ZE_FOLDER=/usr/lib/ze") {
		t.Fatalf("Environment clobbered: %v", zeCfg.Environment)
	}
	if got := zeCfg.ExtraFilePaths[vppBundleDest]; got != "/cache/vpp-bundle/vpp-bundle" {
		t.Fatalf("ExtraFilePaths[%q] = %q, want /cache/vpp-bundle/vpp-bundle", vppBundleDest, got)
	}
}

func TestVPPBundleMeasureRootSquashfsBytes(t *testing.T) {
	img := filepath.Join(t.TempDir(), "disk.img")
	file, err := os.Create(img)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()

	const rootStartLBA = 2048
	const partSectors = 2048
	const rootLastLBA = rootStartLBA + partSectors - 1
	layout := gptfixture.Layout{
		EntryCount:  128,
		FirstUsable: 34,
		DiskSectors: rootLastLBA + 1 + 32 + 1,
		Partitions: []gptfixture.Partition{
			{Type: gptfixture.TypeEFISystem, First: 40, Last: 103},
			{Type: gptfixture.TypeLinuxRootAMD64, First: rootStartLBA, Last: rootLastLBA},
		},
	}
	if err := file.Truncate(int64(layout.DiskSectors * gptfixture.SectorBytes)); err != nil {
		t.Fatal(err)
	}
	if err := layout.Write(file); err != nil {
		t.Fatal(err)
	}
	sb := make([]byte, gptfixture.SectorBytes)
	copy(sb, "hsqs")
	const wantUsed uint64 = 12345678
	binary.LittleEndian.PutUint64(sb[40:], wantUsed)
	if _, err := file.WriteAt(sb, int64(rootStartLBA*gptfixture.SectorBytes)); err != nil {
		t.Fatal(err)
	}

	used, partBytes, err := appliance.MeasureRootSquashfsBytes(img)
	if err != nil {
		t.Fatalf("MeasureRootSquashfsBytes: %v", err)
	}
	if used != wantUsed {
		t.Fatalf("usedBytes = %d, want %d", used, wantUsed)
	}
	if partBytes != partSectors*gptfixture.SectorBytes {
		t.Fatalf("partBytes = %d, want %d", partBytes, partSectors*gptfixture.SectorBytes)
	}
}

func TestVPPBundleColdCacheRefusesBeforeBuild(t *testing.T) {
	coldKernel := errors.New("cold kernel sentinel")
	coldBundle := errors.New("cold bundle sentinel")

	prevKernel := cachedRuntimeKernel
	prevBundle := cachedVPPBundleFn
	t.Cleanup(func() {
		cachedRuntimeKernel = prevKernel
		cachedVPPBundleFn = prevBundle
	})

	run := NewRun(t.TempDir(), RunOptions{})
	run.ops.GOARCH = ArchAMD64
	run.ops.Look = func(string) (string, error) { return "/usr/bin/qemu", nil }
	prevE2FS := e2fsToolFn
	e2fsToolFn = func(name string) string { return "/sbin/" + name }
	t.Cleanup(func() { e2fsToolFn = prevE2FS })

	cachedRuntimeKernel = func(string, string) (string, error) { return "", coldKernel }
	cachedVPPBundleFn = func(string, string, string) (appliance.VPPBundleEntry, error) {
		t.Fatal("cachedVPPBundleFn called when kernel cache was cold")
		return appliance.VPPBundleEntry{}, nil
	}
	if err := run.vppBundleAdmits(ArchAMD64); !errors.Is(err, coldKernel) {
		t.Fatalf("err = %v, want %v", err, coldKernel)
	}

	cachedRuntimeKernel = func(string, string) (string, error) { return "/stub/kernel", nil }
	cachedVPPBundleFn = func(string, string, string) (appliance.VPPBundleEntry, error) {
		return appliance.VPPBundleEntry{}, coldBundle
	}
	if err := run.vppBundleAdmits(ArchAMD64); !errors.Is(err, coldBundle) {
		t.Fatalf("err = %v, want %v", err, coldBundle)
	}
}

func TestVPPBundleProofConsoleParsingAndValidation(t *testing.T) {
	line := "boot banner\n" + vppBundleProofPrefix + `{"passed":true,"machine_id_present":true,"linux_notice_present":true,"bundle_present":true,"no_auto_start":true,"run_dir_writable":true,"log_dir_writable":true,"process_comm":"vpp_main","process_argv0":"vpp","loopback_created":true,"ze_folder_env_present":true,"ze_started_vpp":true,"ze_connected":true,"firewall_acl_applied":true,"doctor_clean":true}` + "\n"
	wire, err := readVPPBundleProbeFromReader(bytes.NewBufferString(line))
	if err != nil {
		t.Fatalf("readVPPBundleProbeFromReader: %v", err)
	}
	if err := validateVPPBundleProbe(wire); err != nil {
		t.Fatalf("validateVPPBundleProbe: %v", err)
	}

	badComm := wire
	badComm.ProcessComm = "ld-linux-x86-64"
	if err := validateVPPBundleProbe(badComm); err == nil || !strings.Contains(err.Error(), "comm") {
		t.Fatalf("expected comm mismatch error, got %v", err)
	}

	badArgv0 := wire
	badArgv0.ProcessArgv0 = "ld-linux-x86-64.so.2"
	if err := validateVPPBundleProbe(badArgv0); err == nil || !strings.Contains(err.Error(), "argv[0]") {
		t.Fatalf("expected argv[0] mismatch error, got %v", err)
	}

	badACL := wire
	badACL.FirewallACLApplied = false
	if err := validateVPPBundleProbe(badACL); err == nil || !strings.Contains(err.Error(), "firewall ACL") {
		t.Fatalf("expected firewall ACL mismatch error, got %v", err)
	}

	badDoc := wire
	badDoc.DoctorClean = false
	if err := validateVPPBundleProbe(badDoc); err == nil || !strings.Contains(err.Error(), "doctor") {
		t.Fatalf("expected doctor mismatch error, got %v", err)
	}
}

func TestVPPBundleCPUProfiles(t *testing.T) {
	amd := vppBundleCPUProfiles(ArchAMD64, acceleratorKVM)
	if len(amd) != 2 || amd[0].cpuModel != "host" || amd[1].cpuModel != "Nehalem" {
		t.Fatalf("unexpected amd64 profiles: %+v", amd)
	}
	arm := vppBundleCPUProfiles(ArchARM64, acceleratorTCG)
	if len(arm) != 2 || arm[0].cpuModel != "max" || arm[1].cpuModel != "cortex-a53" {
		t.Fatalf("unexpected arm64 profiles: %+v", arm)
	}
}

func TestVPPBundleActionRegistered(t *testing.T) {
	for _, action := range Actions().Actions {
		if action.Verb == vppBundleVerb {
			if action.Summary == "" || len(action.Summary) > 60 {
				t.Fatalf("action %q Summary length = %d, want 1..60", vppBundleVerb, len(action.Summary))
			}
			return
		}
	}
	t.Fatalf("action %q not registered in test qemu Actions()", vppBundleVerb)
}

func TestVPPBundleReportTextIncludesRootAndBoots(t *testing.T) {
	rep := VPPBundleReport{
		Arch:               ArchAMD64,
		BundleKey:          "abc123",
		BundleArchiveBytes: 17724463,
		RootBytes:          120000000,
		RootPartitionBytes: 524288000,
		Verdict:            RunVerdictPass,
		Boots: []VPPBundleBootReport{{
			Name:        "portable",
			CPUModel:    "Nehalem",
			Accelerator: acceleratorKVM,
			Verdict:     RunVerdictPass,
			Console:     "/tmp/console.log",
			Probe: &VPPBundleProbeReport{
				ProcessComm:   "vpp_main",
				ProcessArgv0:  "vpp",
				VPPVersion:    "vpp v26.06-release",
				LoadedPlugins: []string{"linux_cp_plugin.so"},
			},
		}},
	}
	txt := rep.Text()
	for _, want := range []string{"120000000 / 524288000", "cpu=Nehalem", "argv0=vpp", "comm=vpp_main"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("Text() missing %q:\n%s", want, txt)
		}
	}
}

func TestReadVPPBundleProofLineWaitsForNewline(t *testing.T) {
	console := filepath.Join(t.TempDir(), "console.log")
	if err := os.WriteFile(console, []byte("boot\n"+vppBundleProofPrefix+"{\"passed\":true"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := readVPPBundleProofLine(console, true); err != nil || ok {
		t.Fatalf("partial line: ok=%v err=%v, want ok=false err=nil", ok, err)
	}
	if err := os.WriteFile(console, []byte("boot\n"+vppBundleProofPrefix+"{\"passed\":true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wire, ok, err := readVPPBundleProofLine(console, true)
	if err != nil {
		t.Fatalf("complete line returned error: %v", err)
	}
	if !ok {
		t.Fatal("complete line returned ok=false")
	}
	if !wire.Passed {
		t.Fatalf("wire.Passed = false, want true")
	}
}
