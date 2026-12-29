// Design: docs/research/vpp-deployment-reference.md -- live deferred VPP counterfactual, least-privilege, and DPDK baseline proofs.
// Overview: actions.go -- `test qemu vpp-deferred` action table entry reaching runVPPDeferredHere.
// Related: vppunit.go -- guest image cache, DPDK startup.conf builder, and IOMMU/vfio-pci helpers.
// Related: dockerlab.go -- QEMU VM builder supporting emulatedIOMMU and hostMTU.

package testqemu

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	buildvpp "github.com/ze-software/ze/internal/le/build/vpp"
	"github.com/ze-software/ze/internal/le/interoplab"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	vppDeferredVerb          = "vpp-deferred"
	vppDeferredProofKey      = "proof"
	vppDeferredProofAllWord  = "all"
	vppDeferredProofDPDKWord = "dpdk-baseline"
	vppDeferredProof0107Word = "patch-0107"
	vppDeferredProof0108Word = "patch-0108"

	vppDeferredVariantBaseline    = "baseline"
	vppDeferredVariantWithout0107 = "without-0107"
	vppDeferredVariantWithout0108 = "without-0108"

	vppDeferredDefaultTimeout        = 45 * time.Minute
	vppDeferredBootWait              = 3 * time.Minute
	vppDeferredSocketWait            = 30 * time.Second
	vppDeferredSocketPoll            = 100 * time.Millisecond
	vppDeferredHostMTU        uint16 = 1500
	vppDeferredMinHugepages          = 128
	vppDeferredContainerCap          = "NET_ADMIN"
	vppDeferred0108Mount             = "/run/vpp"
	vppDeferred0108CLISock           = "/run/vpp/cli.sock"
	vppDeferred0108LogPath           = "/run/vpp/vpp.log"
	vppDeferred0108HostIf            = "zelcp0"
	vppDeferredDPDKHostIf            = "zedpdk0"
	vppDeferredDPDKPeerNS            = "ze-dpdk-peer"

	vppDeferred0107LimitedPrefix = "MTU limited to"
	vppDeferred0107Limited1500   = "MTU limited to 1500"
	vppDeferred0107ConfigureErr  = "rte_eth_dev_configure failed (mtu"

	vppDeferred0108FailedLog   = "Synchronization with the kernel failed"
	vppDeferred0108CompleteLog = "Synchronization complete after"

	vppDeferredDefaultGuest     = "Debian 13"
	vppDeferredImageFormatQCOW2 = "qcow2"
)

// vppDeferredProof selects which deferred VPP proof(s) to run.
type vppDeferredProof uint8

const (
	vppDeferredProofUnspecified vppDeferredProof = iota
	vppDeferredProofAll
	vppDeferredProofDPDKBaseline
	vppDeferredProofPatch0107
	vppDeferredProofPatch0108
)

// String returns the CLI/JSON spelling of the selected proof.
func (p vppDeferredProof) String() string {
	switch p {
	case vppDeferredProofAll:
		return vppDeferredProofAllWord
	case vppDeferredProofDPDKBaseline:
		return vppDeferredProofDPDKWord
	case vppDeferredProofPatch0107:
		return vppDeferredProof0107Word
	case vppDeferredProofPatch0108:
		return vppDeferredProof0108Word
	case vppDeferredProofUnspecified:
		return verdictWordUnspecified
	default:
		panic("BUG: invalid vpp-deferred proof selector")
	}
}

// MarshalJSON encodes the proof selector as its kebab-case string.
func (p vppDeferredProof) MarshalJSON() ([]byte, error) {
	var tb textbuf.Buffer
	return []byte(tb.Quoted(p.String()).String()), nil
}

func (p vppDeferredProof) usesQEMU() bool {
	// Only QEMU-backed proofs need a local QEMU binary and Debian image pin.
	//exhaustive:ignore
	switch p {
	case vppDeferredProofAll, vppDeferredProofDPDKBaseline, vppDeferredProofPatch0107:
		return true
	default:
		return false
	}
}

func (p vppDeferredProof) runsDPDKBaseline() bool {
	return p == vppDeferredProofAll || p == vppDeferredProofDPDKBaseline
}

func (p vppDeferredProof) runsPatch0107() bool {
	return p == vppDeferredProofAll || p == vppDeferredProofPatch0107
}

func (p vppDeferredProof) runsPatch0108() bool {
	return p == vppDeferredProofAll || p == vppDeferredProofPatch0108
}

type vppDeferredOptions struct {
	Proof   vppDeferredProof
	Timeout time.Duration
}

// VPPDeferredDPDKBaselineReport holds the measured non-loopback DPDK hugepage forwarding baseline.
type VPPDeferredDPDKBaselineReport struct {
	Arch                   string     `json:"arch"`
	Accelerator            string     `json:"accelerator"`
	Guest                  string     `json:"guest"`
	BundleKey              string     `json:"bundle-key"`
	DPDKInterface          string     `json:"dpdk-interface"`
	DPDKPCI                string     `json:"dpdk-pci"`
	HugepagesTotal         uint64     `json:"hugepages-total"`
	HugepagesFree          uint64     `json:"hugepages-free"`
	PacketsSent            uint64     `json:"packets-sent"`
	PacketsReceived        uint64     `json:"packets-received"`
	RxPacketsDelta         uint64     `json:"rx-packets-delta"`
	TxPacketsDelta         uint64     `json:"tx-packets-delta"`
	RxBytesDelta           uint64     `json:"rx-bytes-delta"`
	TxBytesDelta           uint64     `json:"tx-bytes-delta"`
	RxErrors               uint64     `json:"rx-errors"`
	TxErrors               uint64     `json:"tx-errors"`
	DurationSeconds        float64    `json:"duration-seconds"`
	PacketsPerSecond       float64    `json:"packets-per-second"`
	ThroughputMbps         float64    `json:"throughput-mbps"`
	RTTMinMs               float64    `json:"rtt-min-ms"`
	RTTAvgMs               float64    `json:"rtt-avg-ms"`
	RTTMaxMs               float64    `json:"rtt-max-ms"`
	ShowBuffers            string     `json:"show-buffers,omitempty"`
	ShowHardwareInterfaces string     `json:"show-hardware-interfaces,omitempty"`
	Verdict                RunVerdict `json:"verdict"`
	Reason                 string     `json:"reason,omitempty"`
	Console                string     `json:"console,omitempty"`
}

// VPPDeferredCounterfactualArm captures one counterfactual arm (unpatched RED or baseline GREEN).
type VPPDeferredCounterfactualArm struct {
	Variant  string   `json:"variant"`
	Passed   bool     `json:"passed"`
	Detail   string   `json:"detail"`
	Observed string   `json:"observed,omitempty"`
	LogTail  []string `json:"log-tail,omitempty"`
}

// VPPDeferredCounterfactualReport captures the paired RED-vs-GREEN outcome for one patch proof.
type VPPDeferredCounterfactualReport struct {
	Patch     string                        `json:"patch"`
	Verdict   RunVerdict                    `json:"verdict"`
	Reason    string                        `json:"reason,omitempty"`
	Unpatched *VPPDeferredCounterfactualArm `json:"unpatched,omitempty"`
	Baseline  *VPPDeferredCounterfactualArm `json:"baseline,omitempty"`
	Console   string                        `json:"console,omitempty"`
}

// VPPDeferredReport aggregates all requested deferred VPP proof results.
type VPPDeferredReport struct {
	Proof        vppDeferredProof                 `json:"proof"`
	Arch         string                           `json:"arch"`
	Verdict      RunVerdict                       `json:"verdict"`
	DPDKBaseline *VPPDeferredDPDKBaselineReport   `json:"dpdk-baseline,omitempty"`
	Patch0107    *VPPDeferredCounterfactualReport `json:"patch-0107,omitempty"`
	Patch0108    *VPPDeferredCounterfactualReport `json:"patch-0108,omitempty"`
}

// Text formats the deferred VPP proof report including measured baseline throughput and counterfactual verdicts.
func (r VPPDeferredReport) Text() string {
	var tb textbuf.Buffer
	tb.Str("vpp-deferred (proof=").Str(r.Proof.String()).Str(", arch=").Str(r.Arch).Str("): ").Str(r.Verdict.String()).Byte('\n')
	if r.DPDKBaseline != nil {
		b := r.DPDKBaseline
		tb.Str("  dpdk-baseline [").Str(b.Verdict.String()).Str("] guest=").Str(b.Guest).
			Str(" accel=").Str(b.Accelerator).Str(" iface=").Str(b.DPDKInterface).Str(" pci=").Str(b.DPDKPCI).Byte('\n')
		tb.Str("    hugepages total=").Uint(b.HugepagesTotal).Str(" free=").Uint(b.HugepagesFree).
			Str(" rx_pkts=").Uint(b.RxPacketsDelta).Str(" tx_pkts=").Uint(b.TxPacketsDelta).
			Str(" rx_bytes=").Uint(b.RxBytesDelta).Str(" tx_bytes=").Uint(b.TxBytesDelta).
			Str(" rx_err=").Uint(b.RxErrors).Str(" tx_err=").Uint(b.TxErrors).Byte('\n')
		tb.Str("    perf pps=").Str(strconv.FormatFloat(b.PacketsPerSecond, 'f', 1, 64)).
			Str(" throughput_mbps=").Str(strconv.FormatFloat(b.ThroughputMbps, 'f', 2, 64)).
			Str(" rtt_ms=").Str(strconv.FormatFloat(b.RTTMinMs, 'f', 3, 64)).Byte('/').
			Str(strconv.FormatFloat(b.RTTAvgMs, 'f', 3, 64)).Byte('/').
			Str(strconv.FormatFloat(b.RTTMaxMs, 'f', 3, 64)).Byte('\n')
		if b.Reason != "" {
			tb.Str("    reason: ").Str(b.Reason).Byte('\n')
		}
		if b.Console != "" {
			tb.Str("    console: ").Str(b.Console).Byte('\n')
		}
	}
	appendCounterfactualText(&tb, r.Patch0107)
	appendCounterfactualText(&tb, r.Patch0108)
	return tb.String()
}

func appendCounterfactualText(tb *textbuf.Buffer, rep *VPPDeferredCounterfactualReport) {
	if rep == nil {
		return
	}
	tb.Str("  ").Str(rep.Patch).Str(" [").Str(rep.Verdict.String()).Str("]\n")
	if rep.Unpatched != nil {
		tb.Str("    unpatched (").Str(rep.Unpatched.Variant).Str("): passed=").Str(strconv.FormatBool(rep.Unpatched.Passed)).
			Str(" -- ").Str(rep.Unpatched.Detail).Byte('\n')
		appendFailedArmLogTail(tb, "unpatched", rep.Unpatched)
	}
	if rep.Baseline != nil {
		tb.Str("    baseline (").Str(rep.Baseline.Variant).Str("): passed=").Str(strconv.FormatBool(rep.Baseline.Passed)).
			Str(" -- ").Str(rep.Baseline.Detail).Byte('\n')
		appendFailedArmLogTail(tb, "baseline", rep.Baseline)
	}
	if rep.Reason != "" {
		tb.Str("    reason: ").Str(rep.Reason).Byte('\n')
	}
	if rep.Console != "" {
		tb.Str("    console: ").Str(rep.Console).Byte('\n')
	}
}

func appendFailedArmLogTail(tb *textbuf.Buffer, label string, arm *VPPDeferredCounterfactualArm) {
	if arm == nil {
		return
	}
	if arm.Passed {
		return
	}
	if len(arm.LogTail) == 0 {
		return
	}
	const maxPrinted = 40
	lines := arm.LogTail
	if len(lines) > maxPrinted {
		lines = lines[len(lines)-maxPrinted:]
	}
	tb.Str("    ").Str(label).Str(" log:\n")
	for _, line := range lines {
		tb.Str("      ").Str(line).Byte('\n')
	}
}

var vppDeferredParameters = []leaction.Parameter{
	{
		Keyword: vppDeferredProofKey,
		Kind:    leaction.KindEnum,
		Help:    "which deferred VPP proof to run (default all)",
		Value:   "proof",
		Values:  []string{vppDeferredProofAllWord, vppDeferredProofDPDKWord, vppDeferredProof0107Word, vppDeferredProof0108Word},
		ValueHelp: map[string]string{
			vppDeferredProofAllWord:  "run all deferred VPP proofs supported on this host",
			vppDeferredProofDPDKWord: "measure non-loopback DPDK hugepage forwarding in QEMU",
			vppDeferredProof0107Word: "run live 0107 counterfactual on x86_64 QEMU host_mtu=1500",
			vppDeferredProof0108Word: "run live 0108 counterfactual in Docker linux-nl",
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

func vppDeferredLine(proof vppDeferredProof) string {
	var tb textbuf.Buffer
	tb.Str("./le ").Str(area).Byte(' ').Str(vppDeferredVerb)
	if proof != vppDeferredProofUnspecified {
		if proof != vppDeferredProofAll {
			tb.Str(" ").Str(vppDeferredProofKey).Byte(' ').Str(proof.String())
		}
	}
	return tb.String()
}

func parseVPPDeferredArgs(args leaction.Arguments) (vppDeferredOptions, error) {
	opts := vppDeferredOptions{
		Proof:   vppDeferredProofAll,
		Timeout: vppDeferredDefaultTimeout,
	}
	if rawProof := args.One(vppDeferredProofKey); rawProof != "" {
		switch rawProof {
		case vppDeferredProofAllWord:
			opts.Proof = vppDeferredProofAll
		case vppDeferredProofDPDKWord:
			opts.Proof = vppDeferredProofDPDKBaseline
		case vppDeferredProof0107Word:
			opts.Proof = vppDeferredProofPatch0107
		case vppDeferredProof0108Word:
			opts.Proof = vppDeferredProofPatch0108
		default:
			return vppDeferredOptions{}, opererr.New(
				"unknown vpp-deferred proof "+strconv.Quote(rawProof),
				"Choose one of: all, dpdk-baseline, patch-0107, patch-0108.",
				vppDeferredLine(vppDeferredProofAll),
			)
		}
	}
	if rawTimeout := args.One(keywordTimeout); rawTimeout != "" {
		timeout, err := positiveWholeSeconds(keywordTimeout, rawTimeout)
		if err != nil {
			return vppDeferredOptions{}, opererr.Wrap(err,
				"invalid vpp-deferred timeout "+strconv.Quote(rawTimeout),
				"Specify a positive duration in whole seconds (for example 30m or 1800s).",
				vppDeferredLine(opts.Proof),
			)
		}
		opts.Timeout = timeout
	}
	return opts, nil
}

func runVPPDeferredHere(args leaction.Arguments) (any, int) {
	opts, err := parseVPPDeferredArgs(args)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot locate the Ze checkout for vpp-deferred",
			"Run from the Ze repository checkout or set ZE_REPO_ROOT.",
			vppDeferredLine(opts.Proof)))
		return nil, 1
	}
	runOpts := RunOptions{
		Command: vppBundleCommandStub,
		Timeout: opts.Timeout,
		Memory:  vppUnitMemoryMiB,
		CPUs:    vppUnitCPUs,
		Boot:    vppDeferredBootWait,
	}
	run := NewRun(root, runOpts)
	if err := run.vppDeferredAdmits(opts.Proof); err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"host prerequisites for vpp-deferred are not satisfied",
			"Ensure Docker, QEMU, and architecture prerequisites are met before retrying.",
			vppDeferredLine(opts.Proof)))
		return nil, 1
	}
	ctx, cancel := guestContext()
	defer cancel()
	return admitQEMURun(ctx, root, typedArgv(vppDeferredVerb, vppDeferredParameters, args), func() (any, int) {
		report, runErr := run.vppDeferredInSlot(ctx, opts)
		if runErr != nil {
			leaction.ReportError(opererr.Wrap(runErr,
				"the vpp-deferred proof did not finish",
				"Inspect the reported guest console, VPP logs, or Docker output before retrying.",
				vppDeferredLine(opts.Proof)))
			return report, 1
		}
		if report.Verdict != RunVerdictPass {
			return report, 1
		}
		return report, 0
	})
}

func (r *Run) vppDeferredAdmits(proof vppDeferredProof) error {
	if _, err := r.ops.Look(interoplab.DockerExecutable); err != nil {
		return opererr.Wrap(err,
			"docker is required to build or run VPP proof artifacts",
			"Install Docker or start the Docker daemon before running vpp-deferred.",
			"./le setup check")
	}
	if proof.usesQEMU() {
		if _, pinned := debianImagePins[r.ops.GOARCH]; !pinned {
			return opererr.New(
				"vpp-deferred lacks a pinned Linux guest image for "+r.ops.GOARCH,
				"Pinned Debian 13 guest images exist only for amd64 and arm64.",
				"uname -m",
			)
		}
		if _, err := r.ops.Look(runQEMUBinary(r.ops.GOARCH)); err != nil {
			return opererr.Wrap(err,
				"QEMU is not installed: "+runQEMUBinary(r.ops.GOARCH)+" is missing",
				"Install QEMU so Linux guest VMs can boot with emulated IOMMU.",
				"./le setup check")
		}
	}
	if proof.runsPatch0107() {
		if r.ops.GOARCH != ArchAMD64 {
			return opererr.New(
				"patch-0107 requires an amd64 host to build and boot x86_64 QEMU with host_mtu=1500",
				"Ze builds native VPP bundles without CPU emulation; run dpdk-baseline on arm64 and run patch-0107/all on amd64.",
				vppDeferredLine(vppDeferredProofDPDKBaseline),
			)
		}
	}
	return nil
}

func (r *Run) vppDeferredInSlot(ctx context.Context, opts vppDeferredOptions) (*VPPDeferredReport, error) {
	report := &VPPDeferredReport{
		Proof:   opts.Proof,
		Arch:    r.ops.GOARCH,
		Verdict: RunVerdictFail,
	}
	workCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	allPassed := true
	if opts.Proof.runsDPDKBaseline() {
		dpdkRep, err := r.runDPDKBaseline(workCtx)
		report.DPDKBaseline = dpdkRep
		if err != nil {
			return report, err
		}
		if dpdkRep == nil {
			allPassed = false
		} else if dpdkRep.Verdict != RunVerdictPass {
			allPassed = false
		}
	}
	if opts.Proof.runsPatch0107() {
		p0107Rep, err := r.runPatch0107(workCtx)
		report.Patch0107 = p0107Rep
		if err != nil {
			return report, err
		}
		if p0107Rep == nil {
			allPassed = false
		} else if p0107Rep.Verdict != RunVerdictPass {
			allPassed = false
		}
	}
	if opts.Proof.runsPatch0108() {
		p0108Rep, err := r.runPatch0108(workCtx)
		report.Patch0108 = p0108Rep
		if err != nil {
			return report, err
		}
		if p0108Rep == nil {
			allPassed = false
		} else if p0108Rep.Verdict != RunVerdictPass {
			allPassed = false
		}
	}
	if allPassed {
		report.Verdict = RunVerdictPass
	}
	return report, nil
}

func (r *Run) bootIOMMUDebianGuest(ctx context.Context, name string, hostMTU uint16) (dockerLabVM, dockerLabSession, func(), error) {
	pin, pinned := debianImagePins[r.ops.GOARCH]
	if !pinned {
		return dockerLabVM{}, dockerLabSession{}, nil, fmt.Errorf("no Debian 13 image pin for %s", r.ops.GOARCH)
	}
	imagePath, err := r.ensureDebianImage(ctx, pin, vppDeferredLine(vppDeferredProofAll))
	if err != nil {
		return dockerLabVM{}, dockerLabSession{}, nil, err
	}
	vm, dir, err := r.prepareGuest(ctx, guestSeed{
		name: name, system: vppDeferredDefaultGuest, image: imagePath, cidata: vppUnitCidata,
	})
	if err != nil {
		if dir != "" {
			_ = r.ops.FS.RemoveAll(dir) //nolint:errcheck // per-run directory cleanup
		}
		return dockerLabVM{}, dockerLabSession{}, nil, err
	}
	vm.imageFormat = vppDeferredImageFormatQCOW2
	vm.serialConsole = true
	vm.memory = vppUnitMemoryMiB
	vm.cpus = vppUnitCPUs
	vm.emulatedIOMMU = true
	vm.hostMTU = hostMTU

	stopVMOnce, err := r.dockerLabBoot(vm, dir)
	if err != nil {
		_ = r.ops.FS.RemoveAll(dir) //nolint:errcheck // per-run directory cleanup
		return dockerLabVM{}, dockerLabSession{}, nil, err
	}
	cleanup := func() {
		stopVMOnce()
		_ = r.ops.FS.RemoveAll(dir) //nolint:errcheck // per-run directory cleanup
	}

	session := dockerLabSession{run: r, key: filepath.Join(dir, "id_ed25519"), port: vm.sshPort, user: vppUnitAdminUser}
	bootCtx, cancelBoot := context.WithTimeout(ctx, vppDeferredBootWait)
	defer cancelBoot()
	if err := session.waitSSH(bootCtx, vppDeferredBootWait); err != nil {
		bootErr := dockerLabBootFailure(err, dir, vm.console)
		cleanup()
		return dockerLabVM{}, dockerLabSession{}, nil, bootErr
	}
	if r.ops.GOARCH == ArchAMD64 {
		if err := r.ensureGuestAMD64IOMMU(ctx, session, vm.console); err != nil {
			cleanup()
			return dockerLabVM{}, dockerLabSession{}, nil, err
		}
	}
	return vm, session, cleanup, nil
}

func (r *Run) ensureGuestAMD64IOMMU(ctx context.Context, session dockerLabSession, console string) error {
	checkRes, err := session.remote(ctx, "grep -q 'intel_iommu=on' /proc/cmdline", nil)
	if err != nil {
		return err
	}
	if checkRes.Code == 0 {
		return nil
	}
	grubCmd := `set -e
sudo mkdir -p /etc/default/grub.d
printf 'GRUB_CMDLINE_LINUX_DEFAULT="$GRUB_CMDLINE_LINUX_DEFAULT intel_iommu=on iommu=pt"\n' | sudo tee /etc/default/grub.d/99-ze-iommu.cfg >/dev/null
sudo update-grub
sudo systemctl reboot`
	_, _ = session.remote(ctx, grubCmd, nil) //nolint:errcheck // reboot drops SSH connection cleanly
	if err := r.ops.Sleep(ctx, 4*time.Second); err != nil {
		return err
	}
	if err := session.waitSSH(ctx, vppDeferredBootWait); err != nil {
		return fmt.Errorf("guest did not return after enabling intel_iommu=on: %w (console: %s)", err, console)
	}
	verifyRes, err := session.remote(ctx, "grep -q 'intel_iommu=on' /proc/cmdline", nil)
	if err != nil {
		return err
	}
	if verifyRes.Code != 0 {
		return fmt.Errorf("guest rebooted without intel_iommu=on in /proc/cmdline (console: %s)", console)
	}
	return nil
}

func (r *Run) stageBundleIntoGuest(ctx context.Context, session dockerLabSession, archivePath string) (*programbundle.Manifest, []string, error) {
	manifest, err := programbundle.ValidateArchive(archivePath)
	if err != nil {
		return nil, nil, err
	}
	allPlugins, err := vppUnitAllPlugins(manifest)
	if err != nil {
		return nil, nil, err
	}
	tarBytes, err := decompressZstdTarBytes(archivePath)
	if err != nil {
		return nil, nil, err
	}
	uploadCmd := "sudo rm -rf " + shellQuote(vppUnitBundlePath) + " " + shellQuote(vppUnitRunDir) + " " + shellQuote(vppUnitLogDir) +
		" && sudo mkdir -p " + shellQuote(vppUnitBundlePath) + " " + shellQuote(vppUnitRunDir) + " " + shellQuote(vppUnitLogDir) +
		" && getent group " + vppUnitZeUser + " >/dev/null || sudo groupadd --system " + vppUnitZeUser +
		" && sudo tar -xf - -C " + shellQuote(vppUnitBundlePath)
	res, err := r.runCommand(ctx, commandSpec{
		Name:     sshProgram,
		Args:     append(session.args(), uploadCmd),
		Env:      r.ops.Environ(),
		Stdin:    strings.NewReader(string(tarBytes)),
		OwnGroup: true,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("stream VPP bundle into guest: %w", err)
	}
	if res.Code != 0 {
		return nil, nil, fmt.Errorf("extract VPP bundle in guest exited %d: %s", res.Code, strings.TrimSpace(res.Stderr))
	}
	return manifest, allPlugins, nil
}

func guestBindDPDKVFIOCommand(hostMTU uint16) string {
	var tb textbuf.Buffer
	tb.Str("set -e\n")
	tb.Str("diag_iommu() {\n")
	tb.Str("  echo '=== IOMMU_DIAG ==='\n")
	tb.Str("  cat /proc/cmdline || true\n")
	tb.Str("  uname -a || true\n")
	tb.Str("  ls -la /sys/kernel/iommu_groups || true\n")
	tb.Str("  lsmod | grep -iE 'vfio|iommu|virtio' || true\n")
	tb.Str("  dmesg | grep -iE 'iommu|smmu|vfio|dmar' | tail -n 40 || true\n")
	tb.Str("}\n")
	tb.Str("if ! sudo modprobe vfio || ! sudo modprobe vfio_pci || ! sudo modprobe vfio_iommu_type1; then\n")
	tb.Str("  echo 'VFIO_MODPROBE_FAILED'\n")
	tb.Str("  diag_iommu\n")
	tb.Str("  exit 1\n")
	tb.Str("fi\n")
	tb.Str("echo ").Str(strconv.Itoa(vppDeferredMinHugepages)).Str(" | sudo tee /sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages >/dev/null\n")
	tb.Str("hp_tot=$(awk '/^HugePages_Total:/ { print $2 }' /proc/meminfo)\n")
	tb.Str("if [ -z \"$hp_tot\" ] || [ \"$hp_tot\" -lt ").Str(strconv.Itoa(vppDeferredMinHugepages)).Str(" ]; then\n")
	tb.Str("  echo \"HUGEPAGES_FAILED:$hp_tot\"\n")
	tb.Str("  grep '^HugePages_' /proc/meminfo || true\n")
	tb.Str("  exit 1\n")
	tb.Str("fi\n")
	tb.Str("sudo python3 - <<'PY'\n")
	tb.Str("import glob, os, sys\n")
	tb.Str("peer_pci = peer_if = dpdk_pci = dpdk_if = ''\n")
	tb.Str("for addr_path in sorted(glob.glob('/sys/class/net/*/address')):\n")
	tb.Str("    mac = open(addr_path).read().strip().lower()\n")
	tb.Str("    iface = os.path.basename(os.path.dirname(addr_path))\n")
	tb.Str("    dev_link = os.path.join('/sys/class/net', iface, 'device')\n")
	tb.Str("    if not os.path.exists(dev_link):\n")
	tb.Str("        continue\n")
	tb.Str("    cur = os.path.realpath(dev_link)\n")
	tb.Str("    pci = ''\n")
	tb.Str("    while cur != '/':\n")
	tb.Str("        base = os.path.basename(cur)\n")
	tb.Str("        if os.path.exists(os.path.join(cur, 'vendor')) and len(base) == 12:\n")
	tb.Str("            pci = base\n")
	tb.Str("            break\n")
	tb.Str("        cur = os.path.dirname(cur)\n")
	tb.Str("    if mac == '").Str(vppUnitPeerMAC).Str("':\n")
	tb.Str("        peer_pci, peer_if = pci, iface\n")
	tb.Str("    elif mac == '").Str(vppUnitDPDKMAC).Str("':\n")
	tb.Str("        dpdk_pci, dpdk_if = pci, iface\n")
	tb.Str("if not peer_pci or not dpdk_pci:\n")
	tb.Str("    print(f'MISSING_PCI peer={peer_pci} dpdk={dpdk_pci}', file=sys.stderr)\n")
	tb.Str("    sys.exit(1)\n")
	tb.Str("grp_link = f'/sys/bus/pci/devices/{dpdk_pci}/iommu_group'\n")
	tb.Str("if not os.path.exists(grp_link):\n")
	tb.Str("    print(f'MISSING_IOMMU_GROUP:{dpdk_pci}', file=sys.stderr)\n")
	tb.Str("    sys.exit(2)\n")
	tb.Str("dpdk_grp = os.path.basename(os.readlink(grp_link))\n")
	tb.Str("mtu_path = f'/sys/class/net/{dpdk_if}/mtu'\n")
	tb.Str("host_mtu = open(mtu_path).read().strip() if os.path.exists(mtu_path) else ''\n")
	tb.Str("with open('/tmp/ze-deferred-env.sh', 'w') as f:\n")
	tb.Str("    f.write(f'PEER_PCI={peer_pci}\\nPEER_IF={peer_if}\\nDPDK_PCI={dpdk_pci}\\nDPDK_IF={dpdk_if}\\nDPDK_GRP={dpdk_grp}\\nKERNEL_MTU={host_mtu}\\n')\n")
	tb.Str("PY\n")
	tb.Str(". /tmp/ze-deferred-env.sh\n")
	if hostMTU > 0 {
		tb.Str("echo \"KERNEL_MTU=$KERNEL_MTU\"\n")
	}
	tb.Str("if [ -L \"/sys/bus/pci/devices/$DPDK_PCI/driver\" ]; then\n")
	tb.Str("  cur_drv=$(basename \"$(readlink \"/sys/bus/pci/devices/$DPDK_PCI/driver\")\")\n")
	tb.Str("  if [ \"$cur_drv\" != 'vfio-pci' ]; then\n")
	tb.Str("    printf '%s' \"$DPDK_PCI\" | sudo tee \"/sys/bus/pci/devices/$DPDK_PCI/driver/unbind\" >/dev/null\n")
	tb.Str("  fi\n")
	tb.Str("fi\n")
	tb.Str("printf 'vfio-pci' | sudo tee \"/sys/bus/pci/devices/$DPDK_PCI/driver_override\" >/dev/null\n")
	tb.Str("if ! printf '%s' \"$DPDK_PCI\" | sudo tee /sys/bus/pci/drivers/vfio-pci/bind >/dev/null 2>/tmp/vfio-bind.err; then\n")
	tb.Str("  echo 'VFIO_BIND_FAILED:'\n")
	tb.Str("  cat /tmp/vfio-bind.err || true\n")
	tb.Str("  diag_iommu\n")
	tb.Str("  exit 1\n")
	tb.Str("fi\n")
	tb.Str("drv=$(basename \"$(readlink \"/sys/bus/pci/devices/$DPDK_PCI/driver\")\")\n")
	tb.Str("if [ \"$drv\" != 'vfio-pci' ]; then\n")
	tb.Str("  echo \"VFIO_DRIVER_MISMATCH:$drv\"\n")
	tb.Str("  diag_iommu\n")
	tb.Str("  exit 1\n")
	tb.Str("fi\n")
	tb.Str("echo \"DPDK_PCI=$DPDK_PCI PEER_IF=$PEER_IF DPDK_GRP=$DPDK_GRP\"\n")
	return tb.String()
}

func guestVPPStartCommand(manifest *programbundle.Manifest, allPlugins []string) (string, error) {
	confTemplate := buildVPPUnitStartupConfWithDPDK(manifest.PluginDir, allPlugins, "__DPDK_PCI__")
	loaderBin, loaderArgs, err := programbundle.Command(vppUnitBundlePath, manifest, "-c", vppUnitRunDir+"/startup.conf")
	if err != nil {
		return "", err
	}
	var cmdTB textbuf.Buffer
	cmdTB.Str(shellQuote(loaderBin))
	for _, arg := range loaderArgs {
		cmdTB.Byte(' ').Str(shellQuote(arg))
	}
	var tb textbuf.Buffer
	tb.Str("set -e\n")
	tb.Str(". /tmp/ze-deferred-env.sh\n")
	tb.Str("sudo pkill -9 -x vpp 2>/dev/null || sudo pkill -9 -x vpp_main 2>/dev/null || true\n")
	tb.Str("sudo rm -f ").Str(vppUnitRunDir).Str("/cli.sock ").Str(vppUnitRunDir).Str("/api.sock ").Str(vppUnitRunDir).Str("/stats.sock ").Str(vppUnitLogDir).Str("/vpp.log\n")
	tb.Str("cat <<'CONF' | sed \"s/__DPDK_PCI__/$DPDK_PCI/g\" | sudo tee ").Str(vppUnitRunDir).Str("/startup.conf >/dev/null\n")
	tb.Str(confTemplate)
	tb.Str("CONF\n")
	tb.Str("sudo nohup ").Str(cmdTB.String()).Str(" >/tmp/vpp-deferred.stdout 2>&1 &\n")
	tb.Str("for _i in $(seq 1 50); do\n")
	tb.Str("  sudo test -S ").Str(vppUnitRunDir).Str("/cli.sock && break\n")
	tb.Str("  sleep 0.2\n")
	tb.Str("done\n")
	tb.Str("if ! sudo test -S ").Str(vppUnitRunDir).Str("/cli.sock; then\n")
	tb.Str("  echo 'VPP_CLI_SOCK_MISSING'\n")
	tb.Str("  cat /tmp/vpp-deferred.stdout || true\n")
	tb.Str("  sudo cat ").Str(vppUnitLogDir).Str("/vpp.log 2>/dev/null || true\n")
	tb.Str("  exit 1\n")
	tb.Str("fi\n")
	return tb.String(), nil
}

func (r *Run) runDPDKBaseline(ctx context.Context) (*VPPDeferredDPDKBaselineReport, error) {
	bundle, err := buildvpp.BuildBundleVariant(ctx, r.Tree, r.ops.GOARCH, appliance.VPPBundlePlatformDefault, vppDeferredVariantBaseline)
	if err != nil {
		return nil, fmt.Errorf("ensure baseline VPP bundle for dpdk-baseline: %w", err)
	}
	report := &VPPDeferredDPDKBaselineReport{
		Arch:      r.ops.GOARCH,
		Guest:     vppDeferredDefaultGuest,
		BundleKey: bundle.Key,
		Verdict:   RunVerdictFail,
	}
	vm, session, cleanup, err := r.bootIOMMUDebianGuest(ctx, vppDeferredProofDPDKWord, 0)
	if err != nil {
		return report, err
	}
	defer cleanup()
	report.Accelerator = vm.accelerator
	report.Console = vm.console

	manifest, allPlugins, err := r.stageBundleIntoGuest(ctx, session, bundle.Archive)
	if err != nil {
		return report, err
	}
	bindRes, err := session.remote(ctx, guestBindDPDKVFIOCommand(0), nil)
	if err != nil {
		return report, err
	}
	if bindRes.Code != 0 {
		report.Reason = "IOMMU or vfio-pci bind failed: " + strings.TrimSpace(bindRes.Stdout+"\n"+bindRes.Stderr)
		return report, nil
	}
	for line := range strings.SplitSeq(bindRes.Stdout, "\n") {
		if rest, ok := strings.CutPrefix(line, "DPDK_PCI="); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				report.DPDKPCI = fields[0]
			}
		}
	}

	startCmd, err := guestVPPStartCommand(manifest, allPlugins)
	if err != nil {
		return report, err
	}
	startRes, err := session.remote(ctx, startCmd, nil)
	if err != nil {
		return report, err
	}
	if startRes.Code != 0 {
		report.Reason = "VPP DPDK startup failed: " + strings.TrimSpace(startRes.Stdout+"\n"+startRes.Stderr)
		return report, nil
	}

	burstRes, err := session.remote(ctx, dpdkBaselineTrafficScript(), nil)
	if err != nil {
		return report, err
	}
	if burstRes.Code != 0 {
		report.Reason = "DPDK forwarding burst failed: " + strings.TrimSpace(burstRes.Stdout+"\n"+burstRes.Stderr)
		return report, nil
	}

	parsed, err := parseDPDKBaselineSections(burstRes.Stdout)
	if err != nil {
		report.Reason = err.Error()
		return report, nil
	}
	parsed.Arch = report.Arch
	parsed.Accelerator = report.Accelerator
	parsed.Guest = report.Guest
	parsed.BundleKey = report.BundleKey
	if parsed.DPDKPCI == "" {
		parsed.DPDKPCI = report.DPDKPCI
	}
	parsed.Console = report.Console
	if failure := validateDPDKBaselineResult(&parsed); failure != "" {
		parsed.Reason = failure
		return &parsed, nil
	}
	parsed.Verdict = RunVerdictPass
	return &parsed, nil
}

func validateDPDKBaselineResult(parsed *VPPDeferredDPDKBaselineReport) string {
	var tb textbuf.Buffer
	if parsed.HugepagesTotal < vppDeferredMinHugepages {
		return tb.Str("expected at least ").Int(vppDeferredMinHugepages).Str(" hugepages total, got ").Uint(parsed.HugepagesTotal).String()
	}
	if parsed.HugepagesFree >= parsed.HugepagesTotal {
		return tb.Str("VPP did not allocate hugepages (total=").Uint(parsed.HugepagesTotal).Str(" free=").Uint(parsed.HugepagesFree).Byte(')').String()
	}
	if parsed.RxErrors > 0 {
		return tb.Str("non-zero VPP RX errors (").Uint(parsed.RxErrors).Byte(')').String()
	}
	if parsed.TxErrors > 0 {
		return tb.Str("non-zero VPP TX errors (").Uint(parsed.TxErrors).Byte(')').String()
	}
	if parsed.RxPacketsDelta == 0 {
		return "expected non-zero RX packet delta"
	}
	if parsed.TxPacketsDelta == 0 {
		return "expected non-zero TX packet delta"
	}
	if parsed.PacketsReceived == 0 {
		return "zero packets received in DPDK forwarding burst"
	}
	return ""
}

func dpdkBaselineTrafficScript() string {
	return `set -e
. /tmp/ze-deferred-env.sh
cleanup_dpdk_peer() {
  sudo pkill -9 -x vpp 2>/dev/null || sudo pkill -9 -x vpp_main 2>/dev/null || true
  sudo ip -n ` + vppDeferredDPDKPeerNS + ` addr flush dev "$PEER_IF" 2>/dev/null || true
  sudo ip -n ` + vppDeferredDPDKPeerNS + ` link set dev "$PEER_IF" netns 1 2>/dev/null || true
  sudo ip netns del ` + vppDeferredDPDKPeerNS + ` 2>/dev/null || true
}
trap cleanup_dpdk_peer EXIT
sudo ip addr flush dev "$PEER_IF" 2>/dev/null || true
sudo ip netns del ` + vppDeferredDPDKPeerNS + ` 2>/dev/null || true
sudo ip netns add ` + vppDeferredDPDKPeerNS + `
sudo ip netns exec ` + vppDeferredDPDKPeerNS + ` ip link set lo up
sudo ip link set dev "$PEER_IF" netns ` + vppDeferredDPDKPeerNS + `
if command -v ethtool >/dev/null 2>&1; then
  sudo ip netns exec ` + vppDeferredDPDKPeerNS + ` ethtool -K "$PEER_IF" tx off rx off >/dev/null 2>&1 || true
fi
sudo ip -n ` + vppDeferredDPDKPeerNS + ` link set dev "$PEER_IF" up
sudo ip -n ` + vppDeferredDPDKPeerNS + ` addr add 192.0.2.1/30 dev "$PEER_IF"
vpp_if=$(sudo python3 - <<'PY'
import re, socket
def cli(cmd):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(5)
    s.connect("` + vppUnitRunDir + `/cli.sock")
    s.sendall((cmd + "\nquit\n").encode())
    chunks = []
    while True:
        try:
            d = s.recv(4096)
        except socket.timeout:
            break
        if not d:
            break
        chunks.append(d)
    s.close()
    return b"".join(chunks).decode(errors="replace")
hw = cli("show hardware-interfaces")
cur = ""
found = ""
for line in hw.splitlines():
    line = line.removeprefix("vpp# ")
    m = re.match(r'^([A-Za-z0-9./_-]+)\s+\d+\s+', line)
    if m:
        cur = m.group(1)
        if cur != "local0" and not found:
            found = cur
    if "` + vppUnitDPDKMAC + `" in line.lower() and cur and cur != "local0":
        found = cur
        break
assert found, f"no DPDK interface found:\n{hw}"
cli(f"lcp create {found} host-if ` + vppDeferredDPDKHostIf + `")
cli(f"set interface state {found} up")
cli(f"set interface ip address {found} 192.0.2.2/30")
print(found)
PY
)
for _i in $(seq 1 25); do
  ip link show dev ` + vppDeferredDPDKHostIf + ` >/dev/null 2>&1 && break
  sleep 0.2
done
ip link show dev ` + vppDeferredDPDKHostIf + ` >/dev/null 2>&1
sudo ip link set dev ` + vppDeferredDPDKHostIf + ` up
sudo ip addr replace 192.0.2.2/30 dev ` + vppDeferredDPDKHostIf + `
sleep 1
sudo ip netns exec ` + vppDeferredDPDKPeerNS + ` ping -c 5 -W 2 192.0.2.2 >/dev/null
echo "===DPDK_IF==="
echo "$vpp_if"
echo "===DPDK_PCI==="
echo "$DPDK_PCI"
echo "===IF_BEFORE==="
sudo python3 -c 'import socket; s=socket.socket(socket.AF_UNIX,socket.SOCK_STREAM); s.settimeout(5); s.connect("` + vppUnitRunDir + `/cli.sock"); s.sendall(("show interface '"$vpp_if"'\nquit\n").encode()); print(s.recv(16384).decode(errors="replace")); s.close()'
echo "===PING==="
sudo python3 - <<'PY'
import subprocess, time
t0 = time.monotonic()
proc = subprocess.run(
    ["ip", "netns", "exec", "` + vppDeferredDPDKPeerNS + `", "ping", "-f", "-c", "200", "-s", "1400", "-W", "5", "192.0.2.2"],
    capture_output=True, text=True, check=False,
)
if proc.returncode != 0:
    t0 = time.monotonic()
    proc = subprocess.run(
        ["ip", "netns", "exec", "` + vppDeferredDPDKPeerNS + `", "ping", "-i", "0.002", "-c", "200", "-s", "1400", "-W", "5", "192.0.2.2"],
        capture_output=True, text=True, check=True,
    )
dt = time.monotonic() - t0
print(f"BURST_SECONDS={dt:.6f}")
print(proc.stdout)
PY
echo "===IF_AFTER==="
sudo python3 -c 'import socket; s=socket.socket(socket.AF_UNIX,socket.SOCK_STREAM); s.settimeout(5); s.connect("` + vppUnitRunDir + `/cli.sock"); s.sendall(("show interface '"$vpp_if"'\nquit\n").encode()); print(s.recv(16384).decode(errors="replace")); s.close()'
echo "===SHOW_BUFFERS==="
sudo python3 -c 'import socket; s=socket.socket(socket.AF_UNIX,socket.SOCK_STREAM); s.settimeout(5); s.connect("` + vppUnitRunDir + `/cli.sock"); s.sendall(b"show buffers\nquit\n"); print(s.recv(16384).decode(errors="replace")); s.close()'
echo "===SHOW_HW==="
sudo python3 -c 'import socket; s=socket.socket(socket.AF_UNIX,socket.SOCK_STREAM); s.settimeout(5); s.connect("` + vppUnitRunDir + `/cli.sock"); s.sendall(("show hardware-interfaces '"$vpp_if"'\nquit\n").encode()); print(s.recv(16384).decode(errors="replace")); s.close()'
echo "===MEMINFO==="
grep '^HugePages_' /proc/meminfo
`
}

func splitTaggedSections(output string) map[string]string {
	sections := make(map[string]string)
	current := ""
	var body strings.Builder
	for line := range strings.SplitSeq(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		if afterPrefix, hasPrefix := strings.CutPrefix(line, "==="); hasPrefix {
			if tag, hasSuffix := strings.CutSuffix(afterPrefix, "==="); hasSuffix && tag != "" {
				if current != "" {
					sections[current] = strings.TrimSpace(body.String())
				}
				current = tag
				body.Reset()
				continue
			}
		}
		if current != "" {
			body.WriteString(line)
			body.WriteByte('\n')
		}
	}
	if current != "" {
		sections[current] = strings.TrimSpace(body.String())
	}
	return sections
}

var (
	rxPacketsRegex = regexp.MustCompile(`rx packets\s+(\d+)`)
	txPacketsRegex = regexp.MustCompile(`tx packets\s+(\d+)`)
	rxBytesRegex   = regexp.MustCompile(`rx bytes\s+(\d+)`)
	txBytesRegex   = regexp.MustCompile(`tx bytes\s+(\d+)`)
	rxErrorsRegex  = regexp.MustCompile(`rx errors\s+(\d+)`)
	txErrorsRegex  = regexp.MustCompile(`tx errors\s+(\d+)`)
	pingStatsRegex = regexp.MustCompile(`(\d+)\s+packets transmitted,\s+(\d+)\s+received`)
	pingRTTRegex   = regexp.MustCompile(`rtt min/avg/max/mdev\s*=\s*([0-9.]+)/([0-9.]+)/([0-9.]+)/([0-9.]+)\s*ms`)
)

func parseDPDKBaselineSections(output string) (VPPDeferredDPDKBaselineReport, error) {
	sections := splitTaggedSections(output)
	return parseDPDKBaselineMetrics(
		sections["DPDK_IF"],
		sections["DPDK_PCI"],
		sections["IF_BEFORE"],
		sections["IF_AFTER"],
		sections["PING"],
		sections["MEMINFO"],
		sections["SHOW_BUFFERS"],
		sections["SHOW_HW"],
	)
}

func parseDPDKBaselineMetrics(ifaceName, pciAddr, ifBefore, ifAfter, pingOut, meminfo, buffers, hw string) (VPPDeferredDPDKBaselineReport, error) {
	rep := VPPDeferredDPDKBaselineReport{
		DPDKInterface:          strings.TrimSpace(ifaceName),
		DPDKPCI:                strings.TrimSpace(pciAddr),
		ShowBuffers:            strings.TrimSpace(buffers),
		ShowHardwareInterfaces: strings.TrimSpace(hw),
		Verdict:                RunVerdictFail,
	}
	if rep.DPDKInterface == "" {
		return rep, errors.New("missing DPDK interface name in baseline output")
	}

	tot, free, err := parseHugepagesMeminfo(meminfo)
	if err != nil {
		return rep, err
	}
	rep.HugepagesTotal = tot
	rep.HugepagesFree = free

	rxBefore := extractRegexpUint(rxPacketsRegex, ifBefore)
	rxAfter := extractRegexpUint(rxPacketsRegex, ifAfter)
	txBefore := extractRegexpUint(txPacketsRegex, ifBefore)
	txAfter := extractRegexpUint(txPacketsRegex, ifAfter)
	rxbBefore := extractRegexpUint(rxBytesRegex, ifBefore)
	rxbAfter := extractRegexpUint(rxBytesRegex, ifAfter)
	txbBefore := extractRegexpUint(txBytesRegex, ifBefore)
	txbAfter := extractRegexpUint(txBytesRegex, ifAfter)

	if rxAfter >= rxBefore {
		rep.RxPacketsDelta = rxAfter - rxBefore
	}
	if txAfter >= txBefore {
		rep.TxPacketsDelta = txAfter - txBefore
	}
	if rxbAfter >= rxbBefore {
		rep.RxBytesDelta = rxbAfter - rxbBefore
	}
	if txbAfter >= txbBefore {
		rep.TxBytesDelta = txbAfter - txbBefore
	}
	rep.RxErrors = extractRegexpUint(rxErrorsRegex, ifAfter)
	rep.TxErrors = extractRegexpUint(txErrorsRegex, ifAfter)

	m := pingStatsRegex.FindStringSubmatch(pingOut)
	if len(m) < 3 {
		return rep, fmt.Errorf("missing ping packet summary in output:\n%s", pingOut)
	}
	sent, err := strconv.ParseUint(m[1], 10, 64)
	if err != nil {
		return rep, err
	}
	rcvd, err := strconv.ParseUint(m[2], 10, 64)
	if err != nil {
		return rep, err
	}
	rep.PacketsSent = sent
	rep.PacketsReceived = rcvd

	for line := range strings.SplitSeq(pingOut, "\n") {
		if val, ok := strings.CutPrefix(strings.TrimSpace(line), "BURST_SECONDS="); ok {
			secs, parseErr := strconv.ParseFloat(val, 64)
			if parseErr == nil {
				if secs > 0 {
					rep.DurationSeconds = secs
				}
			}
		}
	}
	if rep.DurationSeconds > 0 {
		totalFrames := float64(rep.RxPacketsDelta + rep.TxPacketsDelta)
		if totalFrames == 0 {
			totalFrames = float64(rep.PacketsSent + rep.PacketsReceived)
		}
		rep.PacketsPerSecond = totalFrames / rep.DurationSeconds
		totalBytes := float64(rep.RxBytesDelta + rep.TxBytesDelta)
		rep.ThroughputMbps = (totalBytes * 8) / (rep.DurationSeconds * 1e6)
	}

	if rtt := pingRTTRegex.FindStringSubmatch(pingOut); len(rtt) >= 4 {
		rep.RTTMinMs, _ = strconv.ParseFloat(rtt[1], 64) //nolint:errcheck // regex constrains digits
		rep.RTTAvgMs, _ = strconv.ParseFloat(rtt[2], 64) //nolint:errcheck // regex constrains digits
		rep.RTTMaxMs, _ = strconv.ParseFloat(rtt[3], 64) //nolint:errcheck // regex constrains digits
	}
	return rep, nil
}

func parseHugepagesMeminfo(meminfo string) (total, free uint64, err error) {
	var sawTotal, sawFree bool
	for line := range strings.SplitSeq(meminfo, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[0] == "HugePages_Total:" {
			v, parseErr := strconv.ParseUint(fields[1], 10, 64)
			if parseErr != nil {
				return 0, 0, parseErr
			}
			total = v
			sawTotal = true
		}
		if fields[0] == "HugePages_Free:" {
			v, parseErr := strconv.ParseUint(fields[1], 10, 64)
			if parseErr != nil {
				return 0, 0, parseErr
			}
			free = v
			sawFree = true
		}
	}
	if !sawTotal {
		return 0, 0, errors.New("missing HugePages_Total in /proc/meminfo")
	}
	if !sawFree {
		return 0, 0, errors.New("missing HugePages_Free in /proc/meminfo")
	}
	return total, free, nil
}

func extractRegexpUint(re *regexp.Regexp, text string) uint64 {
	m := re.FindStringSubmatch(text)
	if len(m) < 2 {
		return 0
	}
	v, err := strconv.ParseUint(m[1], 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func (r *Run) runPatch0107(ctx context.Context) (*VPPDeferredCounterfactualReport, error) {
	unpatchedBundle, err := buildvpp.BuildBundleVariant(ctx, r.Tree, ArchAMD64, appliance.VPPBundlePlatformDefault, vppDeferredVariantWithout0107)
	if err != nil {
		return nil, fmt.Errorf("build without-0107 bundle: %w", err)
	}
	baselineBundle, err := buildvpp.BuildBundleVariant(ctx, r.Tree, ArchAMD64, appliance.VPPBundlePlatformDefault, vppDeferredVariantBaseline)
	if err != nil {
		return nil, fmt.Errorf("build baseline bundle: %w", err)
	}

	report := &VPPDeferredCounterfactualReport{
		Patch:   "0107-dpdk-limit-mtu-to-driver-maximum",
		Verdict: RunVerdictFail,
	}
	vm, session, cleanup, err := r.bootIOMMUDebianGuest(ctx, vppDeferredProof0107Word, vppDeferredHostMTU)
	if err != nil {
		return report, err
	}
	defer cleanup()
	report.Console = vm.console

	bindRes, err := session.remote(ctx, guestBindDPDKVFIOCommand(vppDeferredHostMTU), nil)
	if err != nil {
		return report, err
	}
	if bindRes.Code != 0 {
		report.Reason = "IOMMU or vfio-pci bind failed: " + strings.TrimSpace(bindRes.Stdout+"\n"+bindRes.Stderr)
		return report, nil
	}

	uIface, uOut, uLog, err := r.runPatch0107Arm(ctx, session, unpatchedBundle.Archive)
	if err != nil {
		return report, err
	}
	bIface, bOut, bLog, err := r.runPatch0107Arm(ctx, session, baselineBundle.Archive)
	if err != nil {
		return report, err
	}

	evaluated := evaluatePatch0107Pair(uIface, uOut, uLog, bIface, bOut, bLog)
	evaluated.Console = vm.console
	return &evaluated, nil
}

func (r *Run) runPatch0107Arm(ctx context.Context, session dockerLabSession, archivePath string) (ifaceFound bool, cmdOutput, vppLog string, err error) {
	manifest, allPlugins, err := r.stageBundleIntoGuest(ctx, session, archivePath)
	if err != nil {
		return false, "", "", err
	}
	startCmd, err := guestVPPStartCommand(manifest, allPlugins)
	if err != nil {
		return false, "", "", err
	}
	startRes, err := session.remote(ctx, startCmd, nil)
	if err != nil {
		return false, "", "", err
	}
	if startRes.Code != 0 {
		return false, "", startRes.Stdout + "\n" + startRes.Stderr, errors.New("VPP failed to start for 0107 arm")
	}

	probeRes, err := session.remote(ctx, patch0107ProbeScript(), nil)
	if err != nil {
		return false, "", "", err
	}
	sections := splitTaggedSections(probeRes.Stdout)
	ifaceFound = strings.TrimSpace(sections["DPDK_IF"]) != ""
	return ifaceFound, sections["CMD_OUT"] + "\n" + sections["HW_IF"], sections["VPP_LOG"] + "\n" + sections["SHOW_LOG"], nil
}

func patch0107ProbeScript() string {
	return `set +e
sudo python3 - <<'PY'
import re, socket
def cli(cmd):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(5)
    s.connect("` + vppUnitRunDir + `/cli.sock")
    s.sendall((cmd + "\nquit\n").encode())
    chunks = []
    while True:
        try:
            d = s.recv(4096)
        except socket.timeout:
            break
        if not d:
            break
        chunks.append(d)
    s.close()
    return b"".join(chunks).decode(errors="replace")
hw = cli("show hardware-interfaces")
cur = ""
found = ""
for line in hw.splitlines():
    line = line.removeprefix("vpp# ")
    m = re.match(r'^([A-Za-z0-9./_-]+)\s+\d+\s+', line)
    if m:
        cur = m.group(1)
        if cur != "local0" and not found:
            found = cur
    if "` + vppUnitDPDKMAC + `" in line.lower() and cur and cur != "local0":
        found = cur
        break
print("===DPDK_IF===")
print(found)
cmd_out = ""
if found:
    cmd_out += "--- set interface mtu 9000 ---\n" + cli(f"set interface mtu 9000 {found}")
    cmd_out += "\n--- set interface state up ---\n" + cli(f"set interface state {found} up")
print("===CMD_OUT===")
print(cmd_out)
print("===HW_IF===")
print(cli("show hardware-interfaces"))
print("===SHOW_LOG===")
print(cli("show logging"))
PY
echo "===VPP_LOG==="
sudo cat ` + vppUnitLogDir + `/vpp.log 2>/dev/null || true
sudo pkill -9 -x vpp 2>/dev/null || sudo pkill -9 -x vpp_main 2>/dev/null || true
`
}

func evaluatePatch0107Unpatched(ifaceFound bool, cmdOutput, vppLog string) (bool, string) {
	if !ifaceFound {
		return false, "no DPDK hardware interface was discovered in unpatched VPP"
	}
	combined := cmdOutput + "\n" + vppLog
	if strings.Contains(combined, vppDeferred0107LimitedPrefix) {
		return false, "unpatched VPP unexpectedly emitted driver MTU limit log"
	}
	if strings.Contains(combined, vppDeferred0107ConfigureErr) {
		return false, "unpatched VPP unexpectedly emitted patch-0107 configure failure log"
	}
	if !hasPatch0107UnpatchedFailure(combined) {
		return false, "unpatched VPP showed neither driver MTU error nor rejected >1500 MTU setup"
	}
	return true, "without-0107 failed >1500 MTU setup without driver-max-MTU limiting or configure-error log"
}

func hasPatch0107UnpatchedFailure(combined string) bool {
	lowered := strings.ToLower(combined)
	for _, needle := range []string{
		"rte_eth_",
		"rx_queue",
		"tx_queue",
		"invalid argument",
		"not available",
		"errors:",
		"failed",
		"error",
		"down",
	} {
		if strings.Contains(lowered, needle) {
			return true
		}
	}
	return false
}

func evaluatePatch0107Baseline(ifaceFound bool, cmdOutput, vppLog string) (bool, string) {
	if !ifaceFound {
		return false, "no DPDK hardware interface was discovered in baseline VPP"
	}
	combined := cmdOutput + "\n" + vppLog
	if strings.Contains(combined, vppDeferred0107Limited1500) {
		return true, "baseline logged driver maximum MTU limit (MTU limited to 1500)"
	}
	if strings.Contains(combined, vppDeferred0107ConfigureErr) {
		return true, "baseline logged explicit rte_eth_dev_configure MTU refusal"
	}
	return false, "baseline VPP emitted neither \"MTU limited to 1500\" nor \"rte_eth_dev_configure failed (mtu\""
}

func evaluatePatch0107Pair(unpatchedIface bool, unpatchedOut, unpatchedLog string, baselineIface bool, baselineOut, baselineLog string) VPPDeferredCounterfactualReport {
	uOK, uDetail := evaluatePatch0107Unpatched(unpatchedIface, unpatchedOut, unpatchedLog)
	bOK, bDetail := evaluatePatch0107Baseline(baselineIface, baselineOut, baselineLog)
	rep := VPPDeferredCounterfactualReport{
		Patch:   "0107-dpdk-limit-mtu-to-driver-maximum",
		Verdict: RunVerdictFail,
		Unpatched: &VPPDeferredCounterfactualArm{
			Variant: vppDeferredVariantWithout0107,
			Passed:  uOK,
			Detail:  uDetail,
			LogTail: boundedLogTail(unpatchedOut + "\n" + unpatchedLog),
		},
		Baseline: &VPPDeferredCounterfactualArm{
			Variant: vppDeferredVariantBaseline,
			Passed:  bOK,
			Detail:  bDetail,
			LogTail: boundedLogTail(baselineOut + "\n" + baselineLog),
		},
	}
	if uOK {
		if bOK {
			rep.Verdict = RunVerdictPass
			return rep
		}
	}
	if uOK {
		rep.Reason = "GREEN baseline failed: " + bDetail
	} else {
		rep.Reason = "RED counterfactual failed: " + uDetail
	}
	return rep
}

var patch0108Sentinels = buildPatch0108Sentinels()

func buildPatch0108Sentinels() []string {
	const (
		firstOctet = 12
		lastOctet  = 22
		perOctet   = 250
	)
	sentinels := make([]string, 0, (lastOctet-firstOctet+1)*perOctet)
	for a := firstOctet; a <= lastOctet; a++ {
		for b := range perOctet {
			var tb textbuf.Buffer
			sentinels = append(sentinels, tb.Str("10.108.").Int(int64(a)).Byte('.').Int(int64(b)).Str("/32").String())
		}
	}
	return sentinels
}

func (r *Run) runPatch0108(ctx context.Context) (*VPPDeferredCounterfactualReport, error) {
	unpatchedImg, err := buildvpp.BuildDeploymentVariant(ctx, r.Tree, vppDeferredVariantWithout0108)
	if err != nil {
		return nil, fmt.Errorf("build without-0108 deployment image: %w", err)
	}
	baselineImg, err := buildvpp.BuildDeploymentVariant(ctx, r.Tree, vppDeferredVariantBaseline)
	if err != nil {
		return nil, fmt.Errorf("build baseline deployment image: %w", err)
	}

	docker := interoplab.NewDocker()
	uOut, uKernel, uLog, err := r.runPatch0108Arm(ctx, docker, vppDeferredVariantWithout0108, unpatchedImg.Image.Tag)
	if err != nil {
		return nil, err
	}
	bOut, bKernel, bLog, err := r.runPatch0108Arm(ctx, docker, vppDeferredVariantBaseline, baselineImg.Image.Tag)
	if err != nil {
		return nil, err
	}

	evaluated := evaluatePatch0108Pair(patch0108Sentinels, uOut, uKernel, uLog, bOut, bKernel, bLog)
	return &evaluated, nil
}

const patch0108StartupConf = `unix {
  nodaemon
  pidfile /run/vpp/vpp.pid
  cli-listen ` + vppDeferred0108CLISock + `
  log ` + vppDeferred0108LogPath + `
}

api-segment {
  prefix vpp
}

socksvr {
  socket-name /run/vpp/api.sock
}

statseg {
  socket-name /run/vpp/stats.sock
}

plugins {
  plugin dpdk_plugin.so { disable }
  plugin linux_cp_plugin.so { enable }
  plugin linux_nl_plugin.so { enable }
}

linux-cp {
  lcp-auto-subint
}

linux-nl {
  nl-rx-buffer-size 200000
}
`

func (r *Run) runPatch0108Arm(ctx context.Context, docker *interoplab.Docker, variant, imageTag string) (vppAddrs, kernelAddrs, vppLog string, err error) {
	evidenceParent := filepath.Join(r.Tree, "tmp", "evidence")
	if mkErr := os.MkdirAll(evidenceParent, 0o750); mkErr != nil {
		return "", "", "", mkErr
	}
	work, err := os.MkdirTemp(evidenceParent, "vpp-0108-"+variant+"-")
	if err != nil {
		return "", "", "", err
	}
	defer func() {
		_ = os.RemoveAll(work) //nolint:errcheck // per-run scratch cleanup
	}()

	if writeErr := os.WriteFile(filepath.Join(work, "startup.conf"), []byte(patch0108StartupConf), 0o600); writeErr != nil {
		return "", "", "", writeErr
	}
	var cname textbuf.Buffer
	containerName := cname.Str("ze-vpp-0108-").Str(variant).Byte('-').Int(int64(os.Getpid())).String()
	spec := interoplab.DetachedContainer{
		Name:              containerName,
		Image:             imageTag,
		Capabilities:      []string{vppDeferredContainerCap},
		Devices:           []string{"/dev/net/tun", "/dev/vhost-net"},
		WritableNetSysctl: true,
		Mounts:            []interoplab.Mount{{Source: work, Target: vppDeferred0108Mount}},
		Entrypoint:        "sleep",
		Command:           []string{"infinity"},
	}
	if err := docker.RunDetached(ctx, spec); err != nil {
		if interoplab.ContainerMayExist(err) {
			_ = docker.RemoveContainer(context.WithoutCancel(ctx), containerName) //nolint:errcheck // best-effort cleanup
		}
		return "", "", "", fmt.Errorf("start %s container: %w", variant, err)
	}
	defer func() {
		_ = docker.RemoveContainer(context.WithoutCancel(ctx), containerName) //nolint:errcheck // container cleanup
	}()

	if err := docker.ExecDetached(ctx, containerName, []string{vppBundleProcessCommShort, "-c", "/run/vpp/startup.conf"}, nil); err != nil {
		return "", "", "", fmt.Errorf("start VPP in %s container: %w", variant, err)
	}
	if !waitForFilePath(filepath.Join(work, "cli.sock"), vppDeferredSocketWait) {
		logs, logErr := docker.Logs(ctx, containerName, 100)
		if logErr != nil {
			return "", "", "", fmt.Errorf("VPP CLI socket did not appear in %s (log error: %w)", variant, logErr)
		}
		return "", "", "", fmt.Errorf("VPP CLI socket did not appear in %s:\n%s", variant, logs.Text)
	}

	var stdout, stderr textbuf.Buffer
	_, execErr := docker.ExecAttached(ctx, interoplab.ContainerExec{
		Container: containerName,
		Command:   []string{"sh", "-ec", patch0108ContainerScript(variant)},
		Stdout:    &stdout,
		Stderr:    &stderr,
		Timeout:   2 * time.Minute,
	})
	if execErr != nil {
		return "", "", "", fmt.Errorf("run 0108 churn in %s container: %w\nstdout:\n%s\nstderr:\n%s", variant, execErr, stdout.String(), stderr.String())
	}

	sections := splitTaggedSections(stdout.String())
	return sections["VPP_ADDRS"], sections["KERNEL_ADDRS"], sections["VPP_LOG"] + "\n" + sections["SHOW_LOG"], nil
}

func patch0108ContainerScript(variant string) string {
	var tb textbuf.Buffer
	tb.Str("got_variant=$(cat /usr/share/doc/vpp/proof-variant)\n")
	tb.Str("if [ \"$got_variant\" != ").Str(shellQuote(variant)).Str(" ]; then\n")
	tb.Str("  echo \"VARIANT_MISMATCH:$got_variant\" >&2\n")
	tb.Str("  exit 1\n")
	tb.Str("fi\n")
	tb.Str("plugs=$(vppctl -s ").Str(vppDeferred0108CLISock).Str(" show plugins)\n")
	tb.Str("echo \"$plugs\" | grep -q linux_cp_plugin.so\n")
	tb.Str("echo \"$plugs\" | grep -q linux_nl_plugin.so\n")
	tb.Str("vppctl -s ").Str(vppDeferred0108CLISock).Str(" create loopback interface >/dev/null\n")
	tb.Str("vppctl -s ").Str(vppDeferred0108CLISock).Str(" set interface state loop0 up >/dev/null\n")
	tb.Str("vppctl -s ").Str(vppDeferred0108CLISock).Str(" lcp create loop0 host-if ").Str(vppDeferred0108HostIf).Str(" >/dev/null\n")
	tb.Str("for _i in $(seq 1 25); do ip link show dev ").Str(vppDeferred0108HostIf).Str(" >/dev/null 2>&1 && break; sleep 0.2; done\n")
	tb.Str("ip link set dev ").Str(vppDeferred0108HostIf).Str(" up\n")
	tb.Str("ip addr replace 192.0.2.1/30 dev ").Str(vppDeferred0108HostIf).Byte('\n')
	tb.Str("awk 'BEGIN { for (a=10; a<23; a++) for (b=0; b<250; b++) printf \"addr replace 10.108.%d.%d/32 dev ").Str(vppDeferred0108HostIf).Str("\\n\", a, b }' > /tmp/seed_addrs.batch\n")
	tb.Str("ip -batch /tmp/seed_addrs.batch\n")
	tb.Str("for _i in $(seq 1 80); do\n")
	tb.Str("  if vppctl -s ").Str(vppDeferred0108CLISock).Str(" show interface address loop0 | grep -Fq '10.108.22.249/32'; then\n")
	tb.Str("    break\n")
	tb.Str("  fi\n")
	tb.Str("  sleep 0.2\n")
	tb.Str("done\n")
	tb.Str("sleep 1.5\n")
	tb.Str("awk 'BEGIN {\n")
	tb.Str("  for (a=201; a<206; a++) for (b=0; b<240; b++) printf \"route replace 10.%d.%d.0/24 via 192.0.2.2 dev ").Str(vppDeferred0108HostIf).Str("\\n\", a, b\n")
	tb.Str("}' > /tmp/overflow.batch\n")
	tb.Str("awk 'BEGIN {\n")
	tb.Str("  d = 0\n")
	tb.Str("  for (a=10; a<12; a++) {\n")
	tb.Str("    for (b=0; b<250; b++) {\n")
	tb.Str("      w = int(d / 50)\n")
	tb.Str("      printf \"addr del 10.108.%d.%d/32 dev ").Str(vppDeferred0108HostIf).Str("\\n\", a, b > (\"/tmp/del_wave_\" w \".batch\")\n")
	tb.Str("      d++\n")
	tb.Str("    }\n")
	tb.Str("  }\n")
	tb.Str("  for (w=0; w<10; w++) close(\"/tmp/del_wave_\" w \".batch\")\n")
	tb.Str("}'\n")
	tb.Str("prev_sync=$(vppctl -s ").Str(vppDeferred0108CLISock).Str(" show logging | grep -Fc 'Wait before next synchronization attempt' || true)\n")
	tb.Str("vpp_pid=$(cat /run/vpp/vpp.pid 2>/dev/null || true)\n")
	tb.Str("if [ -z \"$vpp_pid\" ]; then\n")
	tb.Str("  for _p in /proc/[0-9]*/comm; do\n")
	tb.Str("    if [ \"$(cat \"$_p\" 2>/dev/null)\" = \"vpp_main\" ]; then\n")
	tb.Str("      vpp_pid=${_p#/proc/}\n")
	tb.Str("      vpp_pid=${vpp_pid%/comm}\n")
	tb.Str("      break\n")
	tb.Str("    fi\n")
	tb.Str("  done\n")
	tb.Str("fi\n")
	tb.Str("if [ -z \"$vpp_pid\" ]; then\n")
	tb.Str("  echo \"VPP_PID_NOT_FOUND\" >&2\n")
	tb.Str("  exit 1\n")
	tb.Str("fi\n")
	tb.Str("kill -STOP \"$vpp_pid\"\n")
	tb.Str("ip -batch /tmp/overflow.batch >/dev/null 2>&1 || true\n")
	tb.Str("kill -CONT \"$vpp_pid\"\n")
	tb.Str("for _i in $(seq 1 250); do\n")
	tb.Str("  cur_sync=$(vppctl -s ").Str(vppDeferred0108CLISock).Str(" show logging | grep -Fc 'Wait before next synchronization attempt' || true)\n")
	tb.Str("  if [ \"$cur_sync\" -gt \"$prev_sync\" ]; then\n")
	tb.Str("    break\n")
	tb.Str("  fi\n")
	tb.Str("  sleep 0.02\n")
	tb.Str("done\n")
	tb.Str("sleep 1.92\n")
	tb.Str("for w in $(seq 0 9); do\n")
	tb.Str("  ip -batch \"/tmp/del_wave_${w}.batch\" >/dev/null 2>&1 || true\n")
	tb.Str("  sleep 0.02\n")
	tb.Str("done\n")
	tb.Str("sleep 3\n")
	tb.Str("for _i in $(seq 1 20); do\n")
	tb.Str("  if vppctl -s ").Str(vppDeferred0108CLISock).Str(" show logging | grep -Fq ").Str(shellQuote(vppDeferred0108CompleteLog)).Str("; then\n")
	tb.Str("    break\n")
	tb.Str("  fi\n")
	tb.Str("  sleep 0.5\n")
	tb.Str("done\n")
	tb.Str("echo '===KERNEL_ADDRS==='\n")
	tb.Str("ip -4 addr show dev ").Str(vppDeferred0108HostIf).Byte('\n')
	tb.Str("echo '===VPP_ADDRS==='\n")
	tb.Str("vppctl -s ").Str(vppDeferred0108CLISock).Str(" show interface address loop0\n")
	tb.Str("echo '===SHOW_LOG==='\n")
	tb.Str("vppctl -s ").Str(vppDeferred0108CLISock).Str(" show logging\n")
	tb.Str("echo '===VPP_LOG==='\n")
	tb.Str("cat ").Str(vppDeferred0108LogPath).Str(" 2>/dev/null || true\n")
	return tb.String()
}

func waitForFilePath(path string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(vppDeferredSocketPoll)
	}
}

func tokenSet(text string) map[string]struct{} {
	tokens := make(map[string]struct{})
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		for field := range strings.FieldsSeq(line) {
			tokens[field] = struct{}{}
		}
	}
	return tokens
}

func countLiveSentinelAddresses(sentinels []string, kernelAddrs, vppAddrsAfter string) (liveKernel, missingFromVPP, vppTokenCount int) {
	kernelTokens := tokenSet(kernelAddrs)
	vppTokens := tokenSet(vppAddrsAfter)
	for _, prefix := range sentinels {
		if _, ok := kernelTokens[prefix]; !ok {
			continue
		}
		liveKernel++
		if _, ok := vppTokens[prefix]; !ok {
			missingFromVPP++
		}
	}
	return liveKernel, missingFromVPP, len(vppTokens)
}

func evaluatePatch0108Unpatched(sentinels []string, vppAddrsAfter, kernelAddrs, vppLog string) (bool, string) {
	if strings.Contains(vppLog, vppDeferred0108FailedLog) {
		return false, "unpatched VPP unexpectedly logged \"" + vppDeferred0108FailedLog + "\""
	}
	liveKernel, swept, vppTokenCount := countLiveSentinelAddresses(sentinels, kernelAddrs, vppAddrsAfter)
	if liveKernel != len(sentinels) {
		var tb textbuf.Buffer
		tb.Str("kernel retained ").Int(int64(liveKernel)).Byte('/').Int(int64(len(sentinels))).
			Str(" live sentinel addresses")
		return false, tb.String()
	}
	if swept == 0 {
		var tb textbuf.Buffer
		tb.Str("without-0108 retained all ").Int(int64(liveKernel)).
			Str(" sentinel addresses (vpp_tokens=").Int(int64(vppTokenCount)).
			Str(") instead of sweeping after interrupted resync")
		return false, tb.String()
	}
	var tb textbuf.Buffer
	tb.Str("without-0108 swept ").Int(int64(swept)).Byte('/').Int(int64(liveKernel)).
		Str(" live sentinel addresses without logging kernel sync failure")
	return true, tb.String()
}

func evaluatePatch0108Baseline(sentinels []string, vppAddrsAfter, kernelAddrs, vppLog string) (bool, string) {
	if !strings.Contains(vppLog, vppDeferred0108FailedLog) {
		return false, "baseline VPP did not log \"" + vppDeferred0108FailedLog + "\""
	}
	if !strings.Contains(vppLog, vppDeferred0108CompleteLog) {
		return false, "baseline VPP did not log \"" + vppDeferred0108CompleteLog + "\" after retry"
	}
	liveKernel, missing, _ := countLiveSentinelAddresses(sentinels, kernelAddrs, vppAddrsAfter)
	if liveKernel != len(sentinels) {
		var tb textbuf.Buffer
		tb.Str("kernel retained ").Int(int64(liveKernel)).Byte('/').Int(int64(len(sentinels))).
			Str(" live sentinel addresses")
		return false, tb.String()
	}
	if missing > 0 {
		var tb textbuf.Buffer
		tb.Str("baseline VPP lost ").Int(int64(missing)).Byte('/').Int(int64(liveKernel)).Str(" live sentinel addresses")
		return false, tb.String()
	}
	var tb textbuf.Buffer
	tb.Str("baseline logged failed resync, retained all ").Int(int64(liveKernel)).Str(" live sentinel addresses, and completed retry")
	return true, tb.String()
}

func evaluatePatch0108Pair(sentinels []string, unpatchedAddrs, unpatchedKernel, unpatchedLog, baselineAddrs, baselineKernel, baselineLog string) VPPDeferredCounterfactualReport {
	uOK, uDetail := evaluatePatch0108Unpatched(sentinels, unpatchedAddrs, unpatchedKernel, unpatchedLog)
	bOK, bDetail := evaluatePatch0108Baseline(sentinels, baselineAddrs, baselineKernel, baselineLog)
	rep := VPPDeferredCounterfactualReport{
		Patch:   "0108-linux-cp-keep-entries-after-failed-resync",
		Verdict: RunVerdictFail,
		Unpatched: &VPPDeferredCounterfactualArm{
			Variant: vppDeferredVariantWithout0108,
			Passed:  uOK,
			Detail:  uDetail,
			LogTail: boundedLogTail(unpatchedLog),
		},
		Baseline: &VPPDeferredCounterfactualArm{
			Variant: vppDeferredVariantBaseline,
			Passed:  bOK,
			Detail:  bDetail,
			LogTail: boundedLogTail(baselineLog),
		},
	}
	if uOK {
		if bOK {
			rep.Verdict = RunVerdictPass
			return rep
		}
	}
	if uOK {
		rep.Reason = "GREEN baseline failed: " + bDetail
	} else {
		rep.Reason = "RED counterfactual failed: " + uDetail
	}
	return rep
}

func boundedLogTail(text string) []string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	const maxLines = 40
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines
}
