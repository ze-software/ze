// Design: docs/architecture/testing/qemu-integration.md -- first-form QEMU appliance proof for the VPP bundle.
// Overview: actions.go -- `test qemu vpp-bundle` action table entry reaching runVPPBundleHere.
// Related: boot.go -- raw appliance QEMU launch arguments and stopVM lifecycle.

package testqemu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/instance"
	"github.com/ze-software/ze/internal/appliance/permformat"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	vppBundleVerb             = "vpp-bundle"
	vppBundleProbePkg         = "github.com/ze-software/ze/internal/le/test/qemu/vppbundleprobe"
	vppBundleZePkg            = "github.com/ze-software/ze/cmd/ze"
	vppBundleDest             = "/usr/lib/ze/vpp"
	vppBundleDebugFSTool      = "debugfs"
	vppBundleProofPrefix      = "ZE_VPP_BUNDLE_PROOF="
	vppBundleTargetBytes      = 2 << 30
	vppBundleRootMaxBytes     = 500 << 20
	vppBundleBootWait         = 120 * time.Second
	vppBundleBootPoll         = 200 * time.Millisecond
	vppBundleMemoryMiB        = 1024
	vppBundleArchKey          = "arch"
	vppBundleCommandStub      = "true"
	vppBundleProcessComm      = "vpp_main"
	vppBundleProcessCommShort = "vpp"
	vppBundleProcessArgv0     = "vpp"
	vppBundleAdminUser        = "admin"
	vppBundleAdminPass        = "vpp-bundle-probe" //nolint:gosec // G101: isolated QEMU test credential
)

const vppBundleSeedConfig = `system {
  log {
    level info;
  }
}
environment {
  ssh {
    enabled true;
    server {
      default {
        ip 127.0.0.1;
        port 2222;
      }
    }
  }
}
vpp {
  enabled true;
  memory {
    main-heap 128M;
    hugepage-size default;
    buffers 16384;
  }
  plugins {
    dpdk false;
  }
}
interface {
  backend vpp;
  dummy dummy0 {
  }
}
firewall {
  backend vpp;
  table edge {
    family inet;
    chain input {
      type filter;
      hook input;
      priority 0;
      policy accept;
      term block-probe {
        when {
          source-address 198.51.100.0/24;
        }
        then {
          drop;
        }
      }
    }
  }
}
`

// cachedVPPBundleFn is the VPP bundle cache lookup called before building an
// appliance image; overridden in unit tests to verify cold-cache refusal.
var cachedVPPBundleFn = appliance.CachedVPPBundle

var vppBundleParameters = []leaction.Parameter{
	{
		Keyword: vppBundleArchKey,
		Kind:    leaction.KindEnum,
		Help:    "target architecture for the appliance image (default host)",
		Value:   "arch",
		Values:  []string{ArchAMD64, ArchARM64},
		ValueHelp: map[string]string{
			ArchAMD64: "build and boot linux/amd64 appliance image",
			ArchARM64: "build and boot linux/arm64 appliance image",
		},
		Requirement: leaction.Optional,
	},
	{
		Keyword:     keywordTimeout,
		Kind:        leaction.KindDuration,
		Help:        helpGuestTimeout,
		Value:       valueDuration,
		Requirement: leaction.Optional,
	},
}

// VPPBundleProbeReport mirrors the JSON report emitted on serial console by vppbundleprobe.
type VPPBundleProbeReport struct {
	Passed             bool     `json:"passed"`
	MachineIDPresent   bool     `json:"machine-id-present"`
	LinuxNoticePresent bool     `json:"linux-notice-present"`
	BundlePresent      bool     `json:"bundle-present"`
	ManifestVersion    string   `json:"manifest-version,omitempty"`
	ManifestCommit     string   `json:"manifest-commit,omitempty"`
	NoAutoStart        bool     `json:"no-auto-start"`
	RunDirWritable     bool     `json:"run-dir-writable"`
	LogDirWritable     bool     `json:"log-dir-writable"`
	ProcessComm        string   `json:"process-comm,omitempty"`
	ProcessArgv0       string   `json:"process-argv0,omitempty"`
	VPPVersion         string   `json:"vpp-version,omitempty"`
	LoadedPlugins      []string `json:"loaded-plugins,omitempty"`
	LoopbackCreated    bool     `json:"loopback-created"`
	ZeFolderEnvPresent bool     `json:"ze-folder-env-present"`
	ZeStartedVPP       bool     `json:"ze-started-vpp"`
	ZeConnected        bool     `json:"ze-connected"`
	FirewallACLApplied bool     `json:"firewall-acl-applied"`
	DoctorClean        bool     `json:"doctor-clean"`
	Error              string   `json:"error,omitempty"`
	StartupLogs        string   `json:"startup-logs,omitempty"`
}

// VPPBundleBootReport records one QEMU boot verdict (default or portable CPU model).
type VPPBundleBootReport struct {
	Name        string                `json:"name"`
	CPUModel    string                `json:"cpu-model"`
	Accelerator string                `json:"accelerator"`
	Console     string                `json:"console"`
	Verdict     RunVerdict            `json:"verdict"`
	Reason      string                `json:"reason,omitempty"`
	Probe       *VPPBundleProbeReport `json:"probe,omitempty"`
}

// VPPBundleReport summarizes the `./le test qemu vpp-bundle` build and dual-CPU proof.
type VPPBundleReport struct {
	Arch               string                `json:"arch"`
	BundleKey          string                `json:"bundle-key"`
	BundleArchiveBytes int64                 `json:"bundle-archive-bytes"`
	RootBytes          uint64                `json:"root-bytes"`
	RootPartitionBytes uint64                `json:"root-partition-bytes"`
	ImagePath          string                `json:"image-path"`
	Verdict            RunVerdict            `json:"verdict"`
	Boots              []VPPBundleBootReport `json:"boots"`
}

// Text formats the vpp-bundle report with root size and per-CPU boot details.
func (r VPPBundleReport) Text() string {
	var tb textbuf.Buffer
	tb.Str("vpp-bundle (arch=").Str(r.Arch).Str(", key=").Str(r.BundleKey).Str("): ").Str(r.Verdict.String()).Byte('\n')
	tb.Str("  bundle archive bytes: ").Int(r.BundleArchiveBytes).Str(" | root squashfs bytes: ").Uint(r.RootBytes).Str(" / ").Uint(r.RootPartitionBytes).Byte('\n')
	for i := range r.Boots {
		b := &r.Boots[i]
		tb.Str("  ").Str(b.Name).Str(" (cpu=").Str(b.CPUModel).Str(", accel=").Str(b.Accelerator).Str("): ").Str(b.Verdict.String())
		if b.Reason != "" {
			tb.Str(": ").Str(b.Reason)
		}
		tb.Byte('\n')
		if b.Probe != nil {
			tb.Str("    argv0=").Str(b.Probe.ProcessArgv0).Str(" comm=").Str(b.Probe.ProcessComm).Str(" vpp=").Str(b.Probe.VPPVersion).Str(" plugins=").Int(int64(len(b.Probe.LoadedPlugins))).Byte('\n')
		}
		tb.Str("    console: ").Str(b.Console).Byte('\n')
	}
	return tb.String()
}

type vppBundleProbeWire struct {
	Passed             bool     `json:"passed"`
	MachineIDPresent   bool     `json:"machine_id_present"`
	LinuxNoticePresent bool     `json:"linux_notice_present"`
	BundlePresent      bool     `json:"bundle_present"`
	ManifestVersion    string   `json:"manifest_version,omitempty"`
	ManifestCommit     string   `json:"manifest_commit,omitempty"`
	NoAutoStart        bool     `json:"no_auto_start"`
	RunDirWritable     bool     `json:"run_dir_writable"`
	LogDirWritable     bool     `json:"log_dir_writable"`
	ProcessComm        string   `json:"process_comm,omitempty"`
	ProcessArgv0       string   `json:"process_argv0,omitempty"`
	VPPVersion         string   `json:"vpp_version,omitempty"`
	LoadedPlugins      []string `json:"loaded_plugins,omitempty"`
	LoopbackCreated    bool     `json:"loopback_created"`
	ZeFolderEnvPresent bool     `json:"ze_folder_env_present"`
	ZeStartedVPP       bool     `json:"ze_started_vpp"`
	ZeConnected        bool     `json:"ze_connected"`
	FirewallACLApplied bool     `json:"firewall_acl_applied"`
	DoctorClean        bool     `json:"doctor_clean"`
	Error              string   `json:"error,omitempty"`
	StartupLogs        string   `json:"startup_logs,omitempty"`
}

func vppBundleLine(arch string) string {
	var tb textbuf.Buffer
	tb.Str("./le ").Str(area).Byte(' ').Str(vppBundleVerb)
	if arch != "" {
		tb.Str(" ").Str(vppBundleArchKey).Byte(' ').Str(arch)
	}
	return tb.String()
}

func runVPPBundleHere(args leaction.Arguments) (any, int) {
	arch := args.One(vppBundleArchKey)
	if arch == "" {
		arch = hostArch()
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot find the Ze checkout for vpp-bundle",
			"Run from the Ze repository checkout or set ZE_REPO_ROOT.",
			vppBundleLine(arch)))
		return nil, 1
	}
	runArgs := leaction.Arguments{keywordCommand: {vppBundleCommandStub}}
	if timeout := args.One(keywordTimeout); timeout != "" {
		runArgs[keywordTimeout] = []string{timeout}
	}
	options, err := parseRunArguments(runArgs)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"invalid vpp-bundle arguments",
			"Check the vpp-bundle parameters (arch, timeout) and retry.",
			vppBundleLine(arch)))
		return nil, 1
	}
	run := NewRun(root, options)
	if err := run.vppBundleAdmits(arch); err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"host prerequisites for vpp-bundle are not satisfied",
			"Ensure QEMU, e2fsprogs, and cached kernel/bundle inputs are present before retrying.",
			vppBundleLine(arch)))
		return nil, 1
	}

	ctx, cancel := guestContext()
	defer cancel()
	return admitQEMURun(ctx, root, typedArgv(vppBundleVerb, vppBundleParameters, args), func() (any, int) {
		report, err := run.vppBundleInSlot(ctx, arch)
		if err != nil {
			leaction.ReportError(opererr.Wrap(err,
				"the vpp-bundle appliance proof did not finish",
				"Inspect the build output or QEMU console log named above before retrying.",
				vppBundleLine(arch)))
			return report, 1
		}
		if report.Verdict != RunVerdictPass {
			leaction.ReportError(opererr.New(
				"the vpp-bundle appliance proof failed",
				"one or more QEMU boot checks reported failure",
				"inspect the boot console logs listed in the report before retrying"))
			return report, 1
		}
		return report, 0
	})
}

func (r *Run) vppBundleAdmits(arch string) error {
	if arch != ArchAMD64 && arch != ArchARM64 {
		return opererr.New("unsupported vpp-bundle arch "+strconv.Quote(arch),
			"vpp-bundle supports amd64 and arm64 appliance images only",
			vppBundleLine(hostArch()))
	}
	if _, err := r.ops.Look(qemuBinary(arch)); err != nil {
		return opererr.Wrap(err,
			"QEMU is not installed: "+qemuBinary(arch)+" is missing",
			"Install QEMU for this host architecture.",
			vppBundleLine(arch))
	}
	if arch == ArchARM64 {
		if _, err := r.arm64BIOS(); err != nil {
			return opererr.Wrap(err,
				"arm64 UEFI firmware is missing",
				"Install QEMU edk2 aarch64 firmware before retrying.",
				vppBundleLine(arch))
		}
	}
	for _, tool := range []string{permformat.FormatTool, vppBundleDebugFSTool, permformat.QuotaTool, permformat.CheckTool} {
		if e2fsToolFn(tool) == "" {
			return opererr.New("missing e2fsprogs tool "+tool,
				"formatting the appliance /perm partition requires "+tool,
				"install e2fsprogs (brew install e2fsprogs on macOS)")
		}
	}
	if err := requireCachedRuntimeKernel(r.Tree, arch); err != nil {
		return err
	}
	if _, err := cachedVPPBundleFn(r.Tree, arch, ""); err != nil {
		return err
	}
	return nil
}

func (r *Run) vppBundleInSlot(ctx context.Context, arch string) (VPPBundleReport, error) {
	report := VPPBundleReport{Arch: arch}

	kernelTree, err := cachedRuntimeKernel(r.Tree, arch)
	if err != nil {
		return report, err
	}
	bundle, err := cachedVPPBundleFn(r.Tree, arch, "")
	if err != nil {
		return report, err
	}
	report.BundleKey = bundle.Key.Key
	if info, statErr := os.Stat(bundle.ArchivePath); statErr == nil {
		report.BundleArchiveBytes = info.Size()
	}

	work, err := vppBundleWorkDir(r.Tree)
	if err != nil {
		return report, err
	}
	keepWork := false
	defer func() {
		if !keepWork {
			_ = os.RemoveAll(work)
		}
	}()

	imgPath := filepath.Join(work, "ze-vpp-bundle-"+arch+".img")
	if err := r.buildVPPBundleImage(ctx, arch, kernelTree, bundle, imgPath); err != nil {
		keepWork = true
		return report, err
	}
	report.ImagePath = imgPath

	rootBytes, rootPartBytes, err := appliance.MeasureRootSquashfsBytes(imgPath)
	if err != nil {
		keepWork = true
		return report, err
	}
	report.RootBytes = rootBytes
	report.RootPartitionBytes = rootPartBytes
	if rootBytes > vppBundleRootMaxBytes {
		keepWork = true
		return report, opererr.New(
			"appliance root squashfs exceeds partition budget",
			"root squashfs size exceeds 500 MiB",
			"reduce placed bundle or package binaries before shipping")
	}
	if err := appliance.ValidateRootSize(rootBytes, rootPartBytes, imgPath); err != nil {
		keepWork = true
		return report, err
	}

	accel := accelerator()
	specs := vppBundleCPUProfiles(arch, accel)
	allPassed := true
	for _, spec := range specs {
		bootRes := r.runVPPBundleBoot(ctx, imgPath, work, arch, accel, spec)
		report.Boots = append(report.Boots, bootRes)
		if bootRes.Verdict != RunVerdictPass {
			allPassed = false
		}
	}
	if !allPassed {
		keepWork = true
		report.Verdict = RunVerdictFail
		return report, nil
	}
	report.Verdict = RunVerdictPass
	return report, nil
}

func vppBundleWorkDir(root string) (string, error) {
	parent := filepath.Join(root, "tmp", "vpp-bundle-qemu")
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return "", fmt.Errorf("create vpp-bundle work root %s: %w", parent, err)
	}
	return os.MkdirTemp(parent, "run-")
}

func (r *Run) buildVPPBundleImage(
	ctx context.Context,
	arch, kernelTree string,
	bundle appliance.VPPBundleEntry,
	imgPath string,
) error {
	savedEnv := os.Environ()
	defer func() {
		_ = restoreVPPBundleEnviron(savedEnv)
	}()

	modcache := os.Getenv("GOMODCACHE")
	if modcache == "" {
		modcache = filepath.Join(r.Tree, "third_party", "gokrazy", "modcache")
	}
	absModcache, err := filepath.Abs(modcache)
	if err != nil {
		return fmt.Errorf("resolve GOMODCACHE: %w", err)
	}
	if err := os.Setenv("GOARCH", arch); err != nil {
		return fmt.Errorf("set GOARCH: %w", err)
	}
	if err := os.Setenv("CGO_ENABLED", "0"); err != nil {
		return fmt.Errorf("set CGO_ENABLED: %w", err)
	}
	if err := appliance.SetGokGoEnv(absModcache); err != nil {
		return err
	}
	if err := appliance.CheckGoToolchain(filepath.Join(r.Tree, "go.mod")); err != nil {
		return err
	}
	if _, err := yangglue.EnsureBuildCache(ctx, r.Tree); err != nil {
		return err
	}

	prepared, cleanup, err := instance.Prepare(filepath.Join(r.Tree, "deploy", "appliance"), instance.Options{
		RepoRoot:         r.Tree,
		Instance:         instance.Name,
		KernelTree:       kernelTree,
		Arch:             arch,
		VPPBundleArchive: bundle.ArchivePath,
	})
	if err != nil {
		return fmt.Errorf("prepare appliance instance: %w", err)
	}
	defer cleanup()

	cfgPath := filepath.Join(prepared, instance.Name, "config.json")
	if err := patchVPPBundleConfig(cfgPath); err != nil {
		return err
	}
	var targetBuf textbuf.Buffer
	targetArg := targetBuf.Int(vppBundleTargetBytes).String()
	if err := appliance.ExecuteGok(ctx, []string{
		"--parent_dir", prepared,
		"-i", instance.Name,
		"overwrite",
		"--full", imgPath,
		"--target_storage_bytes", targetArg,
	}); err != nil && !appliance.IsGokHelperCompletion(err) {
		return fmt.Errorf("gok overwrite failed: %w", err)
	}

	passHash, err := bcrypt.GenerateFromPassword([]byte(vppBundleAdminPass), bcrypt.MinCost)
	if err != nil {
		return fmt.Errorf("hash probe password: %w", err)
	}
	seedDBPath := filepath.Join(filepath.Dir(imgPath), "database.zefs")
	defer os.Remove(seedDBPath) //nolint:errcheck // temp database cleanup
	store, err := storage.CreateBlobPopulated(seedDBPath, func(st storage.Storage) error {
		for _, entry := range []struct{ key, value string }{
			{zefs.KeyFileActive.Key("ze.conf"), vppBundleSeedConfig},
			{zefs.KeyLocalAdminUsername.Pattern, vppBundleAdminUser},
			{zefs.KeyLocalAdminPassword.Pattern, string(passHash)},
			{zefs.KeySSHUsername.Key("127.0.0.1", "2222"), vppBundleAdminUser},
			{zefs.KeySSHPassword.Key("127.0.0.1", "2222"), string(passHash)},
			{zefs.KeySSHDefault.Pattern, "127.0.0.1/2222"},
		} {
			if writeErr := st.WriteFile(entry.key, []byte(entry.value), 0); writeErr != nil {
				return writeErr
			}
		}
		return nil
	}, true, zefs.Spare(0))
	if err != nil {
		return fmt.Errorf("create seed ZeFS %s: %w", seedDBPath, err)
	}
	if closeErr := store.Close(); closeErr != nil {
		return fmt.Errorf("close seed ZeFS %s: %w", seedDBPath, closeErr)
	}
	return appliance.InjectDatabase(ctx, imgPath, seedDBPath, execVPPBundleCommand)
}

func execVPPBundleCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // controlled e2fsprogs invocation
	return cmd.Output()
}

func patchVPPBundleConfig(configPath string) error {
	raw, err := os.ReadFile(configPath) //nolint:gosec // G304: prepared temp config.json
	if err != nil {
		return fmt.Errorf("read prepared config.json: %w", err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("parse prepared config.json: %w", err)
	}

	var pkgs []string
	if rawPkgs, ok := doc["Packages"]; ok {
		if err := json.Unmarshal(rawPkgs, &pkgs); err != nil {
			return fmt.Errorf("parse Packages in config.json: %w", err)
		}
	}
	if !slices.Contains(pkgs, vppBundleProbePkg) {
		pkgs = append(pkgs, vppBundleProbePkg)
	}
	encodedPkgs, err := json.Marshal(pkgs)
	if err != nil {
		return err
	}
	doc["Packages"] = encodedPkgs

	out, err := json.MarshalIndent(doc, "", "    ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath, out, 0o600)
}

func restoreVPPBundleEnviron(saved []string) error {
	want := make(map[string]string, len(saved))
	for _, entry := range saved {
		name, value, _ := strings.Cut(entry, "=")
		want[name] = value
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if _, kept := want[name]; kept {
			continue
		}
		if err := os.Unsetenv(name); err != nil {
			return err
		}
	}
	for name, value := range want {
		if os.Getenv(name) == value {
			continue
		}
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return nil
}

type vppBundleCPUProfile struct {
	name     string
	cpuModel string
}

func vppBundleCPUProfiles(arch, accel string) []vppBundleCPUProfile {
	defaultCPU := "max"
	if accel == acceleratorKVM {
		defaultCPU = "host"
	}
	portableCPU := "Nehalem"
	if arch == ArchARM64 {
		portableCPU = "cortex-a53"
	}
	return []vppBundleCPUProfile{
		{name: "default", cpuModel: defaultCPU},
		{name: "portable", cpuModel: portableCPU},
	}
}

func (r *Run) runVPPBundleBoot(
	ctx context.Context,
	imgPath, work, arch, accel string,
	profile vppBundleCPUProfile,
) VPPBundleBootReport {
	res := VPPBundleBootReport{
		Name:        profile.name,
		CPUModel:    profile.cpuModel,
		Accelerator: accel,
		Verdict:     RunVerdictFail,
	}
	consolePath := filepath.Join(work, "console-"+profile.name+".log")
	res.Console = consolePath
	consoleFile, err := os.OpenFile(consolePath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600) //nolint:gosec // G304: bounded run console file
	if err != nil {
		res.Reason = "create console log: " + err.Error()
		return res
	}
	defer func() { _ = consoleFile.Close() }()

	argv, err := r.vppBundleQEMUArgs(imgPath, arch, accel, profile.cpuModel)
	if err != nil {
		res.Reason = err.Error()
		return res
	}

	vm := exec.CommandContext(ctx, qemuBinary(arch), argv...) //nolint:gosec // G204: built QEMU args for verified image
	vm.Stdout = consoleFile
	vm.Stderr = consoleFile
	owner, err := runner.StartServerProcess(vm)
	if err != nil {
		res.Reason = "start QEMU: " + err.Error()
		return res
	}
	stopVMOnce := func() {
		_ = owner.Stop(syscall.SIGINT, shutdownGrace, 0)
	}
	defer stopVMOnce()

	wire, waitErr := waitForVPPBundleProof(ctx, consolePath, owner.Done())
	if waitErr != nil {
		tail := consoleTail(consolePath)
		if len(tail) == 0 {
			res.Reason = waitErr.Error()
		} else {
			res.Reason = waitErr.Error() + "\n" + strings.Join(tail, "\n")
		}
		return res
	}

	probe := VPPBundleProbeReport(wire)
	res.Probe = &probe
	if err := validateVPPBundleProbe(wire); err != nil {
		res.Reason = err.Error()
		return res
	}
	res.Verdict = RunVerdictPass
	return res
}

func (r *Run) vppBundleQEMUArgs(imgPath, arch, accel, cpuModel string) ([]string, error) {
	var tb textbuf.Buffer
	machine := tb.Str("accel=").Str(accel).String()
	argv := make([]string, 0, 16)
	if arch == ArchARM64 {
		bios, err := r.arm64BIOS()
		if err != nil {
			return nil, err
		}
		tb.Reset()
		machine = tb.Str("virt,highmem=off,accel=").Str(accel).String()
		argv = append(argv, "-bios", bios)
	}
	tb.Reset()
	drive := tb.Str("file=").Str(imgPath).Str(",format=raw,snapshot=on").String()
	tb.Reset()
	mem := tb.Int(vppBundleMemoryMiB).String()
	return append(argv,
		"-machine", machine,
		"-cpu", cpuModel,
		"-smp", "2",
		"-m", mem,
		"-drive", drive,
		"-nographic",
		"-serial", "mon:stdio",
	), nil
}

func waitForVPPBundleProof(ctx context.Context, consolePath string, vmDone <-chan struct{}) (vppBundleProbeWire, error) {
	deadline := time.Now().Add(vppBundleBootWait)
	for time.Now().Before(deadline) {
		if wire, ok, err := readVPPBundleProofLine(consolePath, true); err != nil {
			return vppBundleProbeWire{}, err
		} else if ok {
			return wire, nil
		}
		select {
		case <-ctx.Done():
			return vppBundleProbeWire{}, ctx.Err()
		case <-vmDone:
			if wire, ok, parseErr := readVPPBundleProofLine(consolePath, false); parseErr == nil && ok {
				return wire, nil
			}
			return vppBundleProbeWire{}, errors.New("QEMU exited before " + vppBundleProofPrefix + " appeared")
		case <-time.After(vppBundleBootPoll):
		}
	}
	return vppBundleProbeWire{}, errors.New("timed out waiting for " + vppBundleProofPrefix + " on serial console")
}

func readVPPBundleProofLine(consolePath string, completeOnly bool) (vppBundleProbeWire, bool, error) {
	raw, err := os.ReadFile(consolePath) //nolint:gosec // G304: bounded serial console log under work dir
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return vppBundleProbeWire{}, false, nil
		}
		return vppBundleProbeWire{}, false, err
	}
	if completeOnly {
		lastNL := bytes.LastIndexByte(raw, '\n')
		if lastNL < 0 {
			return vppBundleProbeWire{}, false, nil
		}
		raw = raw[:lastNL]
	}
	for line := range bytes.SplitSeq(raw, []byte{'\n'}) {
		trimmed := strings.TrimRight(string(line), "\r")
		_, payload, ok := strings.Cut(trimmed, vppBundleProofPrefix)
		if !ok {
			continue
		}
		var wire vppBundleProbeWire
		if err := json.Unmarshal([]byte(payload), &wire); err != nil {
			return vppBundleProbeWire{}, true, fmt.Errorf("invalid %s JSON: %w (%s)", vppBundleProofPrefix, err, payload)
		}
		return wire, true, nil
	}
	return vppBundleProbeWire{}, false, nil
}

func validateVPPBundleProbe(wire vppBundleProbeWire) error {
	if !wire.Passed {
		if wire.Error != "" {
			return errors.New("guest probe failed: " + wire.Error)
		}
		return errors.New("guest probe reported passed=false")
	}
	if !wire.MachineIDPresent {
		return errors.New("guest missing /etc/machine-id")
	}
	if !wire.LinuxNoticePresent {
		return errors.New("guest missing /etc/linux-gpl-notice")
	}
	if !wire.BundlePresent {
		return errors.New("guest missing VPP bundle under " + vppBundleDest)
	}
	if !wire.NoAutoStart {
		return errors.New("gokrazy unexpectedly started a process from " + vppBundleDest)
	}
	if !wire.RunDirWritable {
		return errors.New("/run/ze-vpp not writable on appliance")
	}
	if !wire.LogDirWritable {
		return errors.New("/var/log/ze-vpp not writable on appliance")
	}
	if wire.ProcessComm != vppBundleProcessComm && wire.ProcessComm != vppBundleProcessCommShort {
		return errors.New("unexpected VPP /proc/<pid>/comm=" + wire.ProcessComm)
	}
	if wire.ProcessArgv0 != vppBundleProcessArgv0 {
		return errors.New("unexpected VPP /proc/<pid>/cmdline argv[0]=" + wire.ProcessArgv0)
	}
	if !wire.LoopbackCreated {
		return errors.New("VPP did not create loopback interface loop0")
	}
	if !wire.ZeFolderEnvPresent {
		return errors.New("/user/ze missing ZE_FOLDER=/usr/lib/ze in environ")
	}
	if !wire.ZeStartedVPP {
		return errors.New("/user/ze did not start VPP as its child process")
	}
	if !wire.ZeConnected {
		return errors.New("ze show vpp did not report connected=true")
	}
	if !wire.FirewallACLApplied {
		return errors.New("firewall ACL rule was not applied and read back from VPP")
	}
	if !wire.DoctorClean {
		return errors.New("ze show doctor reported VPP plugin or version errors")
	}
	return nil
}

func readVPPBundleProbeFromReader(r io.Reader) (vppBundleProbeWire, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return vppBundleProbeWire{}, err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		trimmed := strings.TrimRight(line, "\r")
		_, payload, ok := strings.Cut(trimmed, vppBundleProofPrefix)
		if !ok {
			continue
		}
		var wire vppBundleProbeWire
		if err := json.Unmarshal([]byte(payload), &wire); err != nil {
			return vppBundleProbeWire{}, err
		}
		return wire, nil
	}
	return vppBundleProbeWire{}, errors.New("probe marker missing")
}
