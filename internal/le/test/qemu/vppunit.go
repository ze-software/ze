// Design: docs/research/vpp-deployment-reference.md -- systemd template unit, polkit template rule, hugepages, and /dev/vhost-net ACL proof.
// Overview: actions.go -- `test qemu vpp-unit` action table entry reaching runVPPUnitHere.
// Detail: vppunitipsec.go -- an IPsec tunnel around a planned restart and a kill of ze, in a guest of its own.
// Related: debianguest.go -- Debian 13 pinned cloud image and ensureDebianImage cache helper.

package testqemu

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
	"github.com/ze-software/ze/internal/plugins/systemd"
)

// vppUnitMemoryExe is what Linux shows as the program of a VPP that ze started from
// memory: the memory file of the loader.
const vppUnitMemoryExe = "/memfd:vpp (deleted)"

const (
	vppUnitVerb          = "vpp-unit"
	vppUnitAdminUser     = "cloudadmin"
	vppUnitZeUser        = "ze"
	vppUnitRelease       = "26.50.31"
	vppUnitUnitName      = "ze-vpp@" + vppUnitRelease + ".service"
	vppUnitGuestAll      = "all"
	vppUnitGuestUbuntu   = "ubuntu"
	vppUnitGuestDebian   = "debian"
	vppUnitGuestKey      = "guest"
	vppUnitMemoryMiB     = "2048"
	vppUnitCPUs          = "2"
	vppUnitPrefix        = "/usr/local"
	vppUnitLauncherPath  = vppUnitPrefix + "/bin/ze"
	vppUnitVersionDir    = vppUnitPrefix + "/lib/ze/" + vppUnitRelease
	vppUnitBinaryPath    = vppUnitVersionDir + "/ze"
	vppUnitBundlePath    = vppUnitVersionDir + "/vpp"
	vppUnitRunDir        = "/run/ze-vpp"
	vppUnitLogDir        = "/var/log/ze-vpp"
	vppUnitCardsDir      = "/run/ze-vpp-cards"
	vppUnitCardHelper    = vppUnitPrefix + "/libexec/ze-vpp-cards"
	vppUnitVhostTmpfiles = "/usr/local/libexec/ze-vhost-net.tmpfiles"
	vppUnitPeerMAC       = "52:54:00:12:34:01"
	vppUnitDPDKMAC       = "52:54:00:12:34:02"
	vppUnitCidataMeta    = "meta-data"
	vppUnitCidataUser    = "user-data"
	vppUnitCurlProgress  = "--progress-bar"
	vppUnitCurlFlags     = "-fSL"
	vppUnitCurlBin       = "curl"
)

const (
	ubuntuImageDir   = "https://cloud-images.ubuntu.com/releases/noble/release-20261213/"
	vppUnitCapsWant  = "0000000000007000"
	vppUnitPolkitRx  = systemd.VPPPolkitUnitPattern
	vppUnitBootWait  = 3 * time.Minute
	vppUnitWorkLimit = 15 * time.Minute
	vppUnitNextRel   = "26.50.32"
)

var vppUnitReleaseRegex = regexp.MustCompile(vppUnitPolkitRx)

type ubuntuImagePin struct {
	url    string
	sha256 string
}

var ubuntuImagePins = map[string]ubuntuImagePin{
	ArchAMD64: {
		url:    ubuntuImageDir + "ubuntu-24.04-server-cloudimg-amd64.img",
		sha256: "ce8aacfc51dca2628edf87901336f21d0443bb9961d8523e727f33d76c2c77e2",
	},
	ArchARM64: {
		url:    ubuntuImageDir + "ubuntu-24.04-server-cloudimg-arm64.img",
		sha256: "ea34206e23c020547e9545654f3ac9369bfd6e02b5d29e0686b143a14cbe73a7",
	},
}

var vppUnitParameters = []leaction.Parameter{
	{
		Keyword: vppUnitGuestKey,
		Kind:    leaction.KindEnum,
		Help:    "which systemd guest to prove (default all)",
		Value:   "distro",
		Values:  []string{vppUnitGuestAll, vppUnitGuestUbuntu, vppUnitGuestDebian},
		ValueHelp: map[string]string{
			vppUnitGuestAll:    "run both Ubuntu 24.04 and Debian 13",
			vppUnitGuestUbuntu: "run only Ubuntu 24.04",
			vppUnitGuestDebian: "run only Debian 13",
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

// VPPUnitGuestReport holds the proof results for one systemd guest distribution.
type VPPUnitGuestReport struct {
	Guest            string              `json:"guest"`
	Image            string              `json:"image"`
	Accelerator      string              `json:"accelerator"`
	Console          string              `json:"console"`
	SystemdVersion   string              `json:"systemd-version,omitempty"`
	PolkitVersion    string              `json:"polkit-version,omitempty"`
	PolkitPreinstall bool                `json:"polkit-preinstalled"`
	Verdict          RunVerdict          `json:"verdict"`
	Reason           string              `json:"reason,omitempty"`
	Checks           []DebianCheckReport `json:"checks"`
}

// VPPUnitReport aggregates the systemd guest proof results for `./le test qemu vpp-unit`.
type VPPUnitReport struct {
	BundleKey string               `json:"bundle-key"`
	Version   string               `json:"version"`
	Verdict   RunVerdict           `json:"verdict"`
	Guests    []VPPUnitGuestReport `json:"guests"`
}

// Text formats the vpp-unit report including every guest check result and failure detail.
func (r VPPUnitReport) Text() string {
	var tb textbuf.Buffer
	tb.Str("vpp-unit (").Str(r.Version).Str(", key=").Str(r.BundleKey).Str("): ").Str(r.Verdict.String()).Byte('\n')
	for i := range r.Guests {
		g := &r.Guests[i]
		tb.Str("  ").Str(g.Guest).Str(" [").Str(g.Verdict.String()).Str("] ")
		tb.Str(g.SystemdVersion).Str(" | ").Str(g.PolkitVersion).Str(" | preinstalled=")
		if g.PolkitPreinstall {
			tb.Str("true")
		} else {
			tb.Str("false")
		}
		tb.Byte('\n')
		for j := range g.Checks {
			c := &g.Checks[j]
			tb.Str("    ").Str(c.Verdict.String()).Str("  ").Str(c.Name)
			if c.Reason != "" {
				tb.Str(": ").Str(c.Reason)
			}
			tb.Byte('\n')
		}
		if g.Reason != "" {
			tb.Str("    detail: ").Str(g.Reason).Byte('\n')
		}
		tb.Str("    console: ").Str(g.Console).Byte('\n')
	}
	return tb.String()
}

func vppUnitLine(guest string) string {
	var tb textbuf.Buffer
	tb.Str("./le ").Str(area).Byte(' ').Str(vppUnitVerb)
	if guest != "" && guest != vppUnitGuestAll {
		tb.Str(" ").Str(vppUnitGuestKey).Byte(' ').Str(guest)
	}
	return tb.String()
}

func runVPPUnitHere(args leaction.Arguments) (any, int) {
	guest := args.One(vppUnitGuestKey)
	if guest == "" {
		guest = vppUnitGuestAll
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot find the Ze checkout for vpp-unit",
			"Run from the Ze repository checkout or set ZE_REPO_ROOT.",
			vppUnitLine(guest)))
		return nil, 1
	}
	runArgs := leaction.Arguments{keywordCommand: {"true"}}
	if timeout := args.One(keywordTimeout); timeout != "" {
		runArgs[keywordTimeout] = []string{timeout}
	}
	options, err := parseRunArguments(runArgs)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"invalid vpp-unit test arguments",
			"Check the vpp-unit parameters (guest, timeout) and retry.",
			vppUnitLine(guest)))
		return nil, 1
	}
	run := NewRun(root, options)
	if err := run.vppUnitAdmits(guest); err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"host prerequisites for vpp-unit are not satisfied",
			"Ensure QEMU and host architecture requirements are met before retrying.",
			vppUnitLine(guest)))
		return nil, 1
	}
	ctx, cancel := guestContext()
	defer cancel()
	return admitQEMURun(ctx, root, typedArgv(vppUnitVerb, vppUnitParameters, args), func() (any, int) {
		report, err := run.vppUnitInSlot(ctx, guest)
		if err != nil {
			leaction.ReportError(opererr.Wrap(err,
				"the vpp-unit systemd proof did not finish",
				"Inspect the reported guest console and setup failure before retrying.",
				vppUnitLine(guest)))
			return report, 1
		}
		if report.Verdict != RunVerdictPass {
			return report, 1
		}
		return report, 0
	})
}

func (r *Run) vppUnitAdmits(guest string) error {
	if _, pinned := ubuntuImagePins[r.ops.GOARCH]; !pinned {
		return opererr.New("vpp-unit does not support "+r.ops.GOARCH,
			"Pinned Ubuntu and Debian cloud images exist only for amd64 and arm64.",
			"uname -m")
	}
	if _, pinned := debianImagePins[r.ops.GOARCH]; !pinned {
		return opererr.New("vpp-unit lacks a Debian image pin for "+r.ops.GOARCH,
			"Use an amd64 or arm64 host.",
			"uname -m")
	}
	switch guest {
	case vppUnitGuestAll, vppUnitGuestUbuntu, vppUnitGuestDebian:
	default:
		return opererr.New("unsupported guest "+strconv.Quote(guest),
			"Choose one of: all, ubuntu, debian.",
			vppUnitLine(vppUnitGuestAll))
	}
	if _, err := appliance.CachedVPPBundle(r.Tree, r.ops.GOARCH, appliance.VPPBundlePlatformDefault); err != nil {
		return opererr.Wrap(err,
			"the cached VPP bundle for "+r.ops.GOARCH+" is absent",
			"Build the self-contained VPP bundle before running vpp-unit.",
			appliance.VPPBundleBuildCommand(r.ops.GOARCH, appliance.VPPBundlePlatformDefault))
	}
	if _, err := r.ops.Look(runQEMUBinary(r.ops.GOARCH)); err != nil {
		return opererr.Wrap(err, "QEMU is not installed: "+runQEMUBinary(r.ops.GOARCH)+" is missing",
			"vpp-unit boots Linux systemd virtual machines; run setup check to inspect prerequisites.",
			"./le setup check")
	}
	return nil
}

func (r *Run) vppUnitInSlot(ctx context.Context, guest string) (*VPPUnitReport, error) {
	entry, err := appliance.CachedVPPBundle(r.Tree, r.ops.GOARCH, appliance.VPPBundlePlatformDefault)
	if err != nil {
		return nil, err
	}
	manifest, err := programbundle.ValidateArchive(entry.ArchivePath)
	if err != nil {
		return nil, err
	}
	report := &VPPUnitReport{
		BundleKey: entry.Key.Key,
		Version:   entry.Key.Version,
		Verdict:   RunVerdictFail,
	}

	debs, err := r.buildVPPUnitDebPackages(ctx, entry, manifest)
	if err != nil {
		return nil, err
	}

	guests := vppUnitSelectedGuests(guest)
	allPassed := true
	for _, g := range guests {
		gr, err := r.runOneVPPUnitGuest(ctx, g, entry.ArchivePath, manifest, debs)
		if gr != nil {
			report.Guests = append(report.Guests, *gr)
			if gr.Verdict != RunVerdictPass {
				allPassed = false
			}
		} else {
			allPassed = false
		}
		if err != nil {
			return report, err
		}
	}
	if allPassed {
		report.Verdict = RunVerdictPass
	}
	return report, nil
}

func vppUnitSelectedGuests(guest string) []string {
	switch guest {
	case vppUnitGuestUbuntu:
		return []string{vppUnitGuestUbuntu}
	case vppUnitGuestDebian:
		return []string{vppUnitGuestDebian}
	default:
		return []string{vppUnitGuestUbuntu, vppUnitGuestDebian}
	}
}

type vppUnitDebPair struct {
	debOld []byte
	debNew []byte
}

func (r *Run) runOneVPPUnitGuest(ctx context.Context, guest, archivePath string, manifest *programbundle.Manifest, debs vppUnitDebPair) (*VPPUnitGuestReport, error) {
	var imagePath string
	var label string
	if guest == vppUnitGuestUbuntu {
		label = "Ubuntu 24.04"
		p, err := r.ensureUbuntuImage(ctx, ubuntuImagePins[r.ops.GOARCH], vppUnitLine(guest))
		if err != nil {
			return nil, err
		}
		imagePath = p
	} else {
		label = "Debian 13"
		p, err := r.ensureDebianImage(ctx, debianImagePins[r.ops.GOARCH], vppUnitLine(guest))
		if err != nil {
			return nil, err
		}
		imagePath = p
	}

	// The IPsec checks boot first, in a guest of their own, so no other failure hides them.
	var ipsec []DebianCheckReport
	err := r.inVPPUnitGuest(ctx, vppUnitGuestSpec{
		name: vppUnitVerb + "-ipsec-" + guest, label: label, image: imagePath, limit: vppUnitIPsecWorkLimit,
	}, func(workCtx context.Context, session dockerLabSession, _ *dockerLabVM) error {
		ipsec = r.proveVPPUnitIPsec(workCtx, session, debs.debNew)
		return nil
	})
	if err != nil {
		if stopped := ctx.Err(); stopped != nil {
			return nil, stopped
		}
		ipsec = []DebianCheckReport{{Name: vppUnitIPsecSetup, Verdict: RunVerdictFail, Reason: err.Error()}}
	}

	report := &VPPUnitGuestReport{Guest: label, Image: imagePath, Verdict: RunVerdictFail}
	err = r.inVPPUnitGuest(ctx, vppUnitGuestSpec{
		name: vppUnitVerb + "-" + guest, label: label, image: imagePath, limit: vppUnitWorkLimit,
	}, func(workCtx context.Context, session dockerLabSession, vm *dockerLabVM) error {
		report.Accelerator, report.Console = vm.accelerator, vm.console
		return r.runVPPUnitChecks(workCtx, session, guest, archivePath, manifest, debs, report)
	})
	addVPPUnitIPsec(report, ipsec)
	return report, err
}

// vppUnitGuestSpec is one guest to boot from a fresh copy of image. limit bounds the work in it.
type vppUnitGuestSpec struct {
	name, label, image string
	limit              time.Duration
}

// inVPPUnitGuest boots the guest, runs work in it, and removes it.
func (r *Run) inVPPUnitGuest(ctx context.Context, spec vppUnitGuestSpec, work func(context.Context, dockerLabSession, *dockerLabVM) error) error {
	vm, dir, err := r.prepareGuest(ctx, guestSeed{
		name: spec.name, system: spec.label, image: spec.image, cidata: vppUnitCidata,
	})
	if dir != "" {
		defer r.ops.FS.RemoveAll(dir) //nolint:errcheck // per-run directory
	}
	if err != nil {
		return err
	}
	vm.imageFormat = "qcow2"
	vm.serialConsole = true
	vm.memory = vppUnitMemoryMiB
	vm.cpus = vppUnitCPUs
	vm.emulatedIOMMU = r.ops.GOARCH == ArchAMD64

	stop, err := r.dockerLabBoot(vm, dir)
	if err != nil {
		return err
	}
	defer stop()

	session := dockerLabSession{run: r, key: filepath.Join(dir, "id_ed25519"), port: vm.sshPort, user: vppUnitAdminUser}
	bootCtx, cancelBoot := context.WithTimeout(ctx, vppUnitBootWait)
	defer cancelBoot()
	if err := session.waitSSH(bootCtx, vppUnitBootWait); err != nil {
		return dockerLabBootFailure(err, dir, vm.console)
	}

	workCtx, cancelWork := context.WithTimeout(ctx, spec.limit)
	defer cancelWork()
	return work(workCtx, session, &vm)
}

func vppUnitCidata(instanceID, publicKey string, _ []dockerLabShare) []cidataFile {
	var meta, user textbuf.Buffer
	meta.Str("instance-id: ").Str(instanceID).Str("\nlocal-hostname: vpp-unit-guest\n")
	user.Str("#cloud-config\nssh_pwauth: false\ndisable_root: true\nusers:\n  - name: ").Str(vppUnitAdminUser).
		Str("\n    lock_passwd: true\n    shell: /bin/bash\n    sudo: \"ALL=(ALL) NOPASSWD:ALL\"\n    ssh_authorized_keys:\n      - ").
		Str(strconv.Quote(publicKey)).Byte('\n')
	return []cidataFile{
		{name: vppUnitCidataMeta, body: []byte(meta.String())},
		{name: vppUnitCidataUser, body: []byte(user.String())},
	}
}

func (r *Run) ensureUbuntuImage(ctx context.Context, pin ubuntuImagePin, rerun string) (string, error) {
	cache, err := r.durableCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "ubuntu-image")
	if err := r.ops.FS.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("create Ubuntu image cache %s: %w", dir, err)
	}
	image := filepath.Join(dir, filepath.Base(pin.url))
	if r.regularFile(image) {
		got, err := r.sha256File(image)
		if err != nil {
			return "", err
		}
		if got == pin.sha256 {
			return image, nil
		}
		_, _ = os.Stderr.WriteString("The cached Ubuntu image " + image + " has a mismatched SHA-256; downloading again.\n")
	}
	part, err := r.ops.FS.CreateTemp(dir, filepath.Base(image)+".part-*")
	if err != nil {
		return "", fmt.Errorf("create Ubuntu image staging file in %s: %w", dir, err)
	}
	defer r.ops.FS.Remove(part.Name()) //nolint:errcheck // cleaned after rename or failure
	if err := part.Close(); err != nil {
		return "", fmt.Errorf("close Ubuntu image staging file %s: %w", part.Name(), err)
	}
	_, _ = os.Stderr.WriteString("Downloading " + pin.url + "...\n")
	result, err := r.runCommand(ctx, commandSpec{
		Name: vppUnitCurlBin, Args: []string{vppUnitCurlFlags, vppUnitCurlProgress, "-o", part.Name(), pin.url},
		Env: r.ops.Environ(), Stdout: os.Stderr, Stderr: os.Stderr,
	})
	if err != nil {
		return "", opererr.Wrap(err, "the Ubuntu cloud image could not be downloaded",
			"Install curl if missing and retry.",
			rerun)
	}
	if result.Code != 0 {
		return "", opererr.New("curl exited "+strconv.Itoa(result.Code)+" downloading "+pin.url,
			"Verify network reachability and SHA256SUMS pin.",
			ubuntuImageDir+"SHA256SUMS")
	}
	got, err := r.sha256File(part.Name())
	if err != nil {
		return "", err
	}
	if got != pin.sha256 {
		return "", opererr.New("downloaded Ubuntu image SHA-256 "+got+" does not match "+pin.sha256,
			"Compare with Ubuntu's release-20261213 SHA256SUMS.",
			ubuntuImageDir+"SHA256SUMS")
	}
	if err := r.ops.FS.Rename(part.Name(), image); err != nil {
		return "", fmt.Errorf("publish Ubuntu image %s: %w", image, err)
	}
	return image, nil
}

func (r *Run) runVPPUnitChecks(ctx context.Context, session dockerLabSession, guest, archivePath string, manifest *programbundle.Manifest, debs vppUnitDebPair, report *VPPUnitGuestReport) error {
	zeBytes, err := r.buildVPPUnitGuestZe(ctx)
	if err != nil {
		return err
	}
	if err := r.provisionGuestSystemd(ctx, session, archivePath, manifest, zeBytes, report); err != nil {
		return err
	}

	probe := &DebianGuestReport{Verdict: RunVerdictFail, Console: report.Console}
	checks := vppUnitFirstBootChecks(guest)
	passed, err := probe.ask(ctx, session, checks)
	report.Checks = append(report.Checks, probe.Checks...)
	if err != nil {
		return err
	}
	if !passed {
		report.Reason = r.collectVPPUnitFailureReason(ctx, session, probe.Checks)
		return nil
	}

	if err := r.verifyRebootPersistence(ctx, session, report); err != nil {
		return err
	}
	iommuOK, err := r.verifyIOMMUCardLifecycle(ctx, session, manifest, report)
	if err != nil {
		return err
	}
	if !iommuOK {
		report.Reason = r.collectVPPUnitFailureReason(ctx, session, report.Checks)
		return nil
	}
	if err := r.verifyUninstallCleanup(ctx, session, zeBytes, report); err != nil {
		return err
	}
	if err := r.verifyDebPackageLifecycle(ctx, session, manifest, debs, report); err != nil {
		return err
	}
	for i := range report.Checks {
		if report.Checks[i].Verdict != RunVerdictPass {
			if report.Reason == "" {
				report.Reason = r.collectVPPUnitFailureReason(ctx, session, report.Checks)
			}
			return nil
		}
	}
	report.Verdict = RunVerdictPass
	return nil
}

func (r *Run) buildVPPUnitGuestZe(ctx context.Context) ([]byte, error) {
	if _, err := yangglue.EnsureBuildCache(ctx, r.Tree); err != nil {
		return nil, fmt.Errorf("prepare YANG glue cache for vpp-unit guest ze: %w", err)
	}
	tags, err := repofeaturetags.DaemonBuildTags(r.Tree, repofeaturetags.DaemonBase)
	if err != nil {
		return nil, fmt.Errorf("resolve daemon build tags for vpp-unit guest ze: %w", err)
	}
	tc, err := gotoolchain.New(r.Tree)
	if err != nil {
		return nil, fmt.Errorf("resolve Go toolchain for vpp-unit guest ze: %w", err)
	}
	tmpDir, err := r.ops.FS.MkdirTemp("", "ze-vppunit-guest-*")
	if err != nil {
		return nil, fmt.Errorf("create temp build dir for vpp-unit guest ze: %w", err)
	}
	defer r.ops.FS.RemoveAll(tmpDir) //nolint:errcheck // temp build dir cleanup
	outBin := filepath.Join(tmpDir, "ze")
	environ := tc.Environment(gotoolchain.EnvOptions{GOOS: linuxTag, GOARCH: r.ops.GOARCH})
	argv := []string{"go", "build", tagsFlag, tags, "-o", outBin, "./cmd/ze"}
	if gaterun.Stream(argv, r.Tree, environ) != 0 {
		return nil, fmt.Errorf("cross-build guest ze binary (%s) failed", tags)
	}
	return r.ops.FS.ReadFile(outBin)
}

func (r *Run) collectVPPUnitFailureReason(ctx context.Context, session dockerLabSession, checks []DebianCheckReport) string {
	var tb textbuf.Buffer
	for i := range checks {
		c := &checks[i]
		if c.Verdict == RunVerdictPass {
			continue
		}
		tb.Str(c.Name)
		if c.Reason != "" {
			tb.Str(": ").Str(c.Reason)
		}
		if c.Observed != "" {
			tb.Str(" [stdout=").Str(c.Observed).Byte(']')
		}
		break
	}
	diagCmd := "sudo systemctl status " + vppUnitUnitName + " --no-pager -l 2>&1 || true; echo ---JOURNAL---; sudo journalctl -u " + vppUnitUnitName + " -u polkit.service -u dbus --no-pager -n 40 2>&1 || true"
	if diagRes, err := session.remote(ctx, diagCmd, nil); err == nil {
		combined := strings.TrimSpace(diagRes.Stdout + "\n" + diagRes.Stderr)
		if combined != "" {
			tb.Str("\n").Str(combined)
		}
	}
	return tb.String()
}

func (r *Run) provisionGuestSystemd(ctx context.Context, session dockerLabSession, archivePath string, manifest *programbundle.Manifest, zeBytes []byte, report *VPPUnitGuestReport) error {
	// Stream compiled Linux ze binary into /usr/local/lib/ze/<release>/ze and launcher.
	zeUploadCmd := "sudo mkdir -p " + shellQuote(filepath.Dir(vppUnitLauncherPath)) + " " + shellQuote(vppUnitVersionDir) +
		" && sudo tee " + shellQuote(vppUnitBinaryPath) + " >/dev/null" +
		" && sudo chmod 0755 " + shellQuote(vppUnitBinaryPath)
	zeRes, err := r.runCommand(ctx, commandSpec{
		Name:     sshProgram,
		Args:     append(session.args(), zeUploadCmd),
		Env:      r.ops.Environ(),
		Stdin:    bytes.NewReader(zeBytes),
		OwnGroup: true,
	})
	if err != nil {
		return fmt.Errorf("stream guest ze binary into guest: %w", err)
	}
	if zeRes.Code != 0 {
		return fmt.Errorf("write guest ze binary exited %d: %s", zeRes.Code, strings.TrimSpace(zeRes.Stderr))
	}

	launcherCmd := "sudo tee " + shellQuote(vppUnitLauncherPath) + " >/dev/null && sudo chmod 0755 " + shellQuote(vppUnitLauncherPath)
	launcherRes, err := r.runCommand(ctx, commandSpec{
		Name:     sshProgram,
		Args:     append(session.args(), launcherCmd),
		Env:      r.ops.Environ(),
		Stdin:    bytes.NewReader(installlayout.LauncherScript),
		OwnGroup: true,
	})
	if err != nil {
		return fmt.Errorf("stream launcher into guest: %w", err)
	}
	if launcherRes.Code != 0 {
		return fmt.Errorf("write launcher exited %d: %s", launcherRes.Code, strings.TrimSpace(launcherRes.Stderr))
	}

	// Stream decompressed tar into the guest so guests need no zstd package.
	tarStream, err := decompressZstdTarBytes(archivePath)
	if err != nil {
		return err
	}
	uploadCmd := "sudo mkdir -p " + shellQuote(vppUnitBundlePath) +
		" && sudo tar -xf - -C " + shellQuote(vppUnitBundlePath)
	res, err := r.runCommand(ctx, commandSpec{
		Name:     sshProgram,
		Args:     append(session.args(), uploadCmd),
		Env:      r.ops.Environ(),
		Stdin:    bytes.NewReader(tarStream),
		OwnGroup: true,
	})
	if err != nil {
		return fmt.Errorf("stream VPP bundle tarball into guest: %w", err)
	}
	if res.Code != 0 {
		return fmt.Errorf("extract VPP bundle in guest exited %d: %s", res.Code, strings.TrimSpace(res.Stderr))
	}

	nonDPDK, err := vppUnitNonDPDKPlugins(manifest)
	if err != nil {
		return err
	}
	setupScript := vppUnitSetupScript(manifest, nonDPDK)
	setupRes, err := r.runCommand(ctx, commandSpec{
		Name:     sshProgram,
		Args:     append(session.args(), "sudo bash -euo pipefail -s"),
		Env:      r.ops.Environ(),
		Stdin:    strings.NewReader(setupScript),
		OwnGroup: true,
	})
	if err != nil {
		return fmt.Errorf("provision systemd setup in guest: %w", err)
	}
	if setupRes.Code != 0 {
		return fmt.Errorf("guest setup failed (%d): %s\n%s", setupRes.Code, strings.TrimSpace(setupRes.Stdout), strings.TrimSpace(setupRes.Stderr))
	}

	for line := range strings.SplitSeq(setupRes.Stdout, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			switch k {
			case "SYSTEMD_VERSION":
				report.SystemdVersion = v
			case "POLKIT_VERSION":
				report.PolkitVersion = v
			case "POLKIT_PREINSTALLED":
				report.PolkitPreinstall = v == "true"
			}
		}
	}
	return nil
}

func (r *Run) verifyRebootPersistence(ctx context.Context, session dockerLabSession, report *VPPUnitGuestReport) error {
	preBootRes, err := session.remote(ctx, "cat /proc/sys/kernel/random/boot_id", nil)
	if err != nil {
		return err
	}
	if preBootRes.Code != 0 {
		return answerFailure(preBootRes)
	}
	preBootID := strings.TrimSpace(preBootRes.Stdout)

	// Trigger guest reboot; ignore ssh transport drop (255).
	_, _ = session.remote(ctx, "sudo systemctl reboot", nil)
	if err := r.ops.Sleep(ctx, 4*time.Second); err != nil {
		return err
	}
	if err := session.waitSSH(ctx, vppUnitBootWait); err != nil {
		return fmt.Errorf("guest did not return after reboot: %w (console: %s)", err, report.Console)
	}

	probe := &DebianGuestReport{Verdict: RunVerdictFail, Console: report.Console}
	rebootChecks := []debianCheck{
		{
			name:    "guest completed real reboot with new boot_id",
			command: "cat /proc/sys/kernel/random/boot_id",
			judge: func(res commandResult) error {
				if res.Code != 0 {
					return answerFailure(res)
				}
				after := strings.TrimSpace(res.Stdout)
				if after == "" {
					return errors.New("empty boot_id after reboot")
				}
				if after == preBootID {
					return fmt.Errorf("boot_id unchanged after reboot (%s)", after)
				}
				return nil
			},
		},
		{
			name: "tmpfiles.d recreated runtime dirs and /dev/vhost-net ACL after reboot preserving group access (A-21)",
			command: `set -e
stat -c '%U:%G:%a' /run/ze-vpp
stat -c '%U:%G:%a' /var/log/ze-vpp
stat -c '%U:%G:%a' /run/ze-vpp-cards
stat -c '%U:%G:%a' /dev/vhost-net
sudo python3 - <<'PY'
import os, struct
try:
    raw = os.getxattr("/dev/vhost-net", "system.posix_acl_access")
    for off in range(4, len(raw), 8):
        tag, perm, uid = struct.unpack_from("<HHI", raw, off)
        print(f"acl:{tag}:{perm:o}:{uid}")
except Exception as exc:
    print("acl_read_err:", exc)
PY
sudo -u ze -- python3 -c 'import os; fd=os.open("/dev/vhost-net", os.O_RDWR); os.close(fd); print("ze_vhost_ok")'
sudo -u vhostgrpprobe -- python3 -c 'import os; fd=os.open("/dev/vhost-net", os.O_RDWR); os.close(fd); print("grp_vhost_ok")'
sudo udevadm trigger --action=change /dev/vhost-net
sudo udevadm settle
sudo -u ze -- python3 -c 'import os; fd=os.open("/dev/vhost-net", os.O_RDWR); os.close(fd); print("ze_vhost_after_udev_ok")'
sudo -u vhostgrpprobe -- python3 -c 'import os; fd=os.open("/dev/vhost-net", os.O_RDWR); os.close(fd); print("grp_vhost_after_udev_ok")'`,
			judge: judgeAllSubstrings("ze:ze:750", "root:root:700", "ze_vhost_ok", "grp_vhost_ok", "ze_vhost_after_udev_ok", "grp_vhost_after_udev_ok"),
		},
	}
	_, err = probe.ask(ctx, session, rebootChecks)
	report.Checks = append(report.Checks, probe.Checks...)
	return err
}

func (r *Run) verifyIOMMUCardLifecycle(ctx context.Context, session dockerLabSession, manifest *programbundle.Manifest, report *VPPUnitGuestReport) (bool, error) {
	if r.ops.GOARCH != ArchAMD64 {
		return true, nil
	}
	allPlugins, err := vppUnitAllPlugins(manifest)
	if err != nil {
		return false, err
	}
	confTemplate := buildVPPUnitStartupConfWithDPDK(manifest.PluginDir, allPlugins, "__DPDK_PCI__")

	isolateCmd := `set -e
grep -q 'intel_iommu=on' /proc/cmdline
sudo python3 - <<'PY'
import glob, os
peer_pci = peer_if = dpdk_pci = dpdk_if = ""
seen = []
for addr_path in sorted(glob.glob("/sys/class/net/*/address")):
    mac = open(addr_path).read().strip().lower()
    iface = os.path.basename(os.path.dirname(addr_path))
    dev_link = os.path.join("/sys/class/net", iface, "device")
    if not os.path.exists(dev_link):
        continue
    cur = os.path.realpath(dev_link)
    pci = ""
    while cur != "/":
        base = os.path.basename(cur)
        if os.path.exists(os.path.join(cur, "vendor")) and len(base) == 12:
            pci = base
            break
        cur = os.path.dirname(cur)
    seen.append((iface, mac, pci))
    if mac == "` + vppUnitPeerMAC + `":
        peer_pci, peer_if = pci, iface
    elif mac == "` + vppUnitDPDKMAC + `":
        dpdk_pci, dpdk_if = pci, iface
assert peer_pci and dpdk_pci, f"missing expected IOMMU test NICs: peer={peer_pci} dpdk={dpdk_pci} seen={seen}"
dpdk_grp = os.path.basename(os.readlink(f"/sys/bus/pci/devices/{dpdk_pci}/iommu_group"))
peer_grp = os.path.basename(os.readlink(f"/sys/bus/pci/devices/{peer_pci}/iommu_group"))
assert dpdk_grp and peer_grp and dpdk_grp != peer_grp, f"groups not isolated: dpdk={dpdk_grp} peer={peer_grp}"
for dev in sorted(os.listdir(f"/sys/kernel/iommu_groups/{dpdk_grp}/devices")):
    cls = open(f"/sys/bus/pci/devices/{dev}/class").read().strip()
    if cls.startswith("0x0604"):
        continue
    assert dev == dpdk_pci, f"mixed IOMMU group {dpdk_grp}: unexpected device {dev} ({cls})"
ovr = open(f"/sys/bus/pci/devices/{dpdk_pci}/driver_override").read().strip()
raw_exists = os.path.exists(f"/sys/bus/pci/devices/{dpdk_pci}/driver_override_raw")
print(f"A27_DRIVER_OVERRIDE={ovr} A27_RAW_EXISTS={raw_exists}")
with open("/tmp/ze-iommu-env.sh", "w") as f:
    f.write(f"PEER_PCI={peer_pci}\nPEER_IF={peer_if}\nDPDK_PCI={dpdk_pci}\nDPDK_IF={dpdk_if}\nDPDK_GRP={dpdk_grp}\nPEER_GRP={peer_grp}\n")
PY
. /tmp/ze-iommu-env.sh
sudo rm -f /run/ze-vpp/cards
sudo ` + vppUnitCardHelper + ` start
drv=$(basename "$(readlink "/sys/bus/pci/devices/$DPDK_PCI/driver")")
test "$drv" = "virtio-pci"
sudo test ! -e "/run/ze-vpp-cards/$DPDK_PCI"
if sudo -u ` + vppUnitZeUser + ` -- python3 -c "import os; os.open('/dev/vfio/' + '$DPDK_GRP', os.O_RDWR)" 2>/dev/null; then
  echo "UNEXPECTED_ZE_VFIO_OPEN"
  exit 1
fi
echo RED_VFIO_DENIED
if [ ! -e "/sys/bus/pci/devices/$DPDK_PCI/driver_override_raw" ] && [ "$(cat "/sys/bus/pci/devices/$DPDK_PCI/driver_override")" = "(null)" ]; then
  printf '%s\n' "$DPDK_PCI" | sudo tee /run/ze-vpp/cards >/dev/null
  sudo chmod 0644 /run/ze-vpp/cards
  a27_err=""
  if a27_err=$(sudo ` + vppUnitCardHelper + ` start 2>&1); then
    echo "UNEXPECTED_A27_ALLOW"
    exit 1
  fi
  echo "$a27_err" | grep -q 'driver_override_raw'
  test "$(basename "$(readlink "/sys/bus/pci/devices/$DPDK_PCI/driver")")" = "virtio-pci"
  sudo test ! -e "/run/ze-vpp-cards/$DPDK_PCI"
  sudo rm -f /run/ze-vpp/cards
  echo A27_REFUSAL_OK
else
  echo A27_RAW_PRESENT_OK
fi`

	startCardCmd := `set -e
. /tmp/ze-iommu-env.sh
sudo -u ` + vppUnitZeUser + ` -- systemctl --no-ask-password stop ` + vppUnitUnitName + ` 2>/dev/null || true
echo 128 | sudo tee /sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages >/dev/null
cat <<'CONF' | sed "s/__DPDK_PCI__/$DPDK_PCI/g" | sudo tee ` + vppUnitRunDir + `/startup.conf >/dev/null
` + confTemplate + `CONF
sudo chown ` + vppUnitZeUser + `:` + vppUnitZeUser + ` ` + vppUnitRunDir + `/startup.conf
sudo chmod 0640 ` + vppUnitRunDir + `/startup.conf
printf 'virtio-pci' | sudo tee "/sys/bus/pci/devices/$DPDK_PCI/driver_override" >/dev/null
printf '%s\n' "$DPDK_PCI" | sudo tee /run/ze-vpp/cards >/dev/null
sudo chmod 0644 /run/ze-vpp/cards
sudo -u ` + vppUnitZeUser + ` -- systemctl --no-ask-password start ` + vppUnitUnitName + `
for _i in $(seq 1 50); do
  sudo test -S ` + vppUnitRunDir + `/cli.sock && break
  sleep 0.2
done
sudo test -S ` + vppUnitRunDir + `/cli.sock
test "$(systemctl is-active ` + vppUnitUnitName + `)" = "active"
pid=$(systemctl show -p MainPID --value ` + vppUnitUnitName + `)
test -n "$pid" && test "$pid" -gt 0
uid_ze=$(id -u ` + vppUnitZeUser + `)
awk -v want_uid="$uid_ze" '/^Uid:/ { if ($2 != want_uid) { print "BAD_UID:" $2; exit 1 } }' "/proc/$pid/status"
grep '^CapEff:' "/proc/$pid/status"
awk '/^CapEff:/ { if ($2 != "` + vppUnitCapsWant + `") { print "BAD_CAPEFF:" $2; exit 1 } }' "/proc/$pid/status"
drv=$(basename "$(readlink "/sys/bus/pci/devices/$DPDK_PCI/driver")")
test "$drv" = "vfio-pci"
peer_drv=$(basename "$(readlink "/sys/bus/pci/devices/$PEER_PCI/driver")")
test "$peer_drv" = "virtio-pci"
sudo grep -q '^ORIG_DRIVER=virtio-pci$' "/run/ze-vpp-cards/$DPDK_PCI"
sudo grep -q '^ORIG_OVERRIDE=virtio-pci$' "/run/ze-vpp-cards/$DPDK_PCI"
sudo python3 - "$pid" "/dev/vfio/$DPDK_GRP" <<'PY'
import glob, os, sys
pid, want = sys.argv[1], sys.argv[2]
fds = []
for p in glob.glob(f"/proc/{pid}/fd/*"):
    try:
        fds.append(os.readlink(p))
    except OSError:
        pass
assert want in fds, f"VPP pid {pid} does not hold {want}: {fds}"
PY
sudo -u ` + vppUnitZeUser + ` -- python3 -c "import os, struct; os.close(os.open('/dev/vfio/vfio', os.O_RDWR)); p = '/dev/vfio/$DPDK_GRP'; assert os.access(p, os.R_OK | os.W_OK); raw = os.getxattr(p, 'system.posix_acl_access'); entries = [struct.unpack_from('<HHI', raw, o) for o in range(4, len(raw), 8)]; assert (2, 6, $uid_ze) in entries, entries; print('ZE_VFIO_ACL_OK')"
sudo udevadm trigger --action=change "/dev/vfio/$DPDK_GRP"
sudo udevadm settle
sudo -u ` + vppUnitZeUser + ` -- python3 -c "import os, struct; p = '/dev/vfio/$DPDK_GRP'; assert os.access(p, os.R_OK | os.W_OK); raw = os.getxattr(p, 'system.posix_acl_access'); entries = [struct.unpack_from('<HHI', raw, o) for o in range(4, len(raw), 8)]; assert (2, 6, $uid_ze) in entries, entries; print('ZE_VFIO_UDEV_OK')"
if sudo -u ` + vppUnitZeUser + ` -- python3 -c "import os; os.open('/dev/vfio/$PEER_GRP', os.O_RDWR)" 2>/dev/null; then
  echo "UNEXPECTED_PEER_VFIO_ACL"
  exit 1
fi
echo CARD_START_ACL_OK`

	forwardCmd := `set -e
. /tmp/ze-iommu-env.sh
cleanup_dpdk_peer() {
  sudo ip -n ze-dpdk-peer addr flush dev "$PEER_IF" 2>/dev/null || true
  sudo ip -n ze-dpdk-peer link set dev "$PEER_IF" netns 1 2>/dev/null || true
  sudo ip netns del ze-dpdk-peer 2>/dev/null || true
}
trap cleanup_dpdk_peer EXIT
for _i in $(seq 1 50); do
  sudo test -S ` + vppUnitRunDir + `/cli.sock && break
  sleep 0.2
done
sudo ip addr flush dev "$PEER_IF" || true
sudo ip netns del ze-dpdk-peer 2>/dev/null || true
sudo ip netns add ze-dpdk-peer
sudo ip netns exec ze-dpdk-peer ip link set lo up
sudo ip link set dev "$PEER_IF" netns ze-dpdk-peer
if command -v ethtool >/dev/null 2>&1; then
  sudo ip netns exec ze-dpdk-peer ethtool -K "$PEER_IF" tx off rx off >/dev/null 2>&1 || true
fi
sudo ip -n ze-dpdk-peer link set dev "$PEER_IF" up
sudo ip -n ze-dpdk-peer addr add 192.0.2.1/30 dev "$PEER_IF"
vpp_if=$(sudo -u ` + vppUnitZeUser + ` -- python3 - <<'PY'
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
assert found, f"no DPDK interface found in:\n{hw}"
cli(f"lcp create {found} host-if zedpdk0")
cli(f"set interface state {found} up")
cli(f"set interface ip address {found} 192.0.2.2/30")
print(found)
PY
)
for _i in $(seq 1 25); do
  ip link show dev zedpdk0 >/dev/null 2>&1 && break
  sleep 0.2
done
ip link show dev zedpdk0 >/dev/null 2>&1
sudo ip link set dev zedpdk0 up
sudo ip addr replace 192.0.2.2/30 dev zedpdk0
sleep 1
if ! sudo ip netns exec ze-dpdk-peer ping -c 3 -W 2 192.0.2.2; then
  echo "VPP_IF=$vpp_if PEER_IF=$PEER_IF"
  ip -n ze-dpdk-peer -br link show dev "$PEER_IF" || true
  ip -n ze-dpdk-peer -br addr show dev "$PEER_IF" || true
  ip -n ze-dpdk-peer neigh show dev "$PEER_IF" || true
  ip -br link show dev zedpdk0 || true
  ip -br addr show dev zedpdk0 || true
  ip neigh show dev zedpdk0 || true
  sudo -u ` + vppUnitZeUser + ` env "VPP_IF=$vpp_if" python3 - <<'PY'
import os, socket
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
print("=== VPP IF ===\n" + cli("show interface"))
print("=== VPP HW ===\n" + cli("show hardware-interfaces"))
print("=== VPP LCP ===\n" + cli("show lcp"))
print("=== VPP ERR ===\n" + cli("show errors"))
PY
  exit 1
fi
sudo -u ` + vppUnitZeUser + ` env "VPP_IF=$vpp_if" python3 - <<'PY'
import os, re, socket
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
stats = cli("show interface " + os.environ["VPP_IF"])
rx_m = re.search(r'rx packets\s+(\d+)', stats)
tx_m = re.search(r'tx packets\s+(\d+)', stats)
assert rx_m and int(rx_m.group(1)) >= 3, stats
assert tx_m and int(tx_m.group(1)) >= 3, stats
print("IOMMU_DPDK_PING_OK")
PY`

	stopRestoreCmd := `set -e
. /tmp/ze-iommu-env.sh
hold_pid=""
cleanup_vfio_hold() {
  if [ -n "$hold_pid" ]; then
    sudo kill "$hold_pid" 2>/dev/null || true
  fi
  sudo rm -f /tmp/vfio-hold.ready /tmp/vfio-hold.pid
}
trap cleanup_vfio_hold EXIT
sudo -u ` + vppUnitZeUser + ` -- systemctl --no-ask-password stop ` + vppUnitUnitName + `
sudo test ! -e "/run/ze-vpp-cards/$DPDK_PCI"
test "$(basename "$(readlink "/sys/bus/pci/devices/$DPDK_PCI/driver")")" = "virtio-pci"
test "$(cat "/sys/bus/pci/devices/$DPDK_PCI/driver_override")" = "virtio-pci"
sudo ` + vppUnitCardHelper + ` start
test "$(basename "$(readlink "/sys/bus/pci/devices/$DPDK_PCI/driver")")" = "vfio-pci"
sudo -u ` + vppUnitZeUser + ` test -r "/dev/vfio/$DPDK_GRP"
sudo -u ` + vppUnitZeUser + ` test -w "/dev/vfio/$DPDK_GRP"
sudo rm -f /tmp/vfio-hold.ready /tmp/vfio-hold.pid
sudo sh -c "echo \$\$ > /tmp/vfio-hold.pid; exec python3 -c \"import os, time; fd = os.open('/dev/vfio/$DPDK_GRP', os.O_RDWR); open('/tmp/vfio-hold.ready', 'w').write('ready\\n'); time.sleep(30)\"" >/dev/null 2>&1 &
for _i in $(seq 1 25); do
  test -f /tmp/vfio-hold.ready && test -f /tmp/vfio-hold.pid && break
  sleep 0.2
done
test -f /tmp/vfio-hold.ready
hold_pid=$(cat /tmp/vfio-hold.pid)
if sudo ` + vppUnitCardHelper + ` stop; then
  echo "UNEXPECTED_BUSY_STOP_OK"
  exit 1
fi
sudo test -f "/run/ze-vpp-cards/$DPDK_PCI"
drv=$(basename "$(readlink "/sys/bus/pci/devices/$DPDK_PCI/driver")")
test "$drv" = "vfio-pci"
if sudo -u ` + vppUnitZeUser + ` test -r "/dev/vfio/$DPDK_GRP" || sudo -u ` + vppUnitZeUser + ` test -w "/dev/vfio/$DPDK_GRP"; then
  echo "UNEXPECTED_ACL_AFTER_STOP"
  exit 1
fi
echo A28_RECEIPT_RETAINED
sudo kill "$hold_pid" 2>/dev/null || true
for _i in $(seq 1 25); do
  sudo test ! -e "/proc/$hold_pid" && break
  sleep 0.2
done
hold_pid=""
sudo rm -f /tmp/vfio-hold.ready /tmp/vfio-hold.pid /run/ze-vpp/cards
sudo ` + vppUnitCardHelper + ` stop
sudo systemctl reset-failed ` + vppUnitUnitName + ` 2>/dev/null || true
sudo test ! -e "/run/ze-vpp-cards/$DPDK_PCI"
drv_after=$(basename "$(readlink "/sys/bus/pci/devices/$DPDK_PCI/driver")")
test "$drv_after" = "virtio-pci"
test "$(cat "/sys/bus/pci/devices/$DPDK_PCI/driver_override")" = "virtio-pci"
printf '\n' | sudo tee "/sys/bus/pci/devices/$DPDK_PCI/driver_override" >/dev/null
sudo rm -f /tmp/ze-iommu-env.sh
echo CARD_STOP_RESTORE_OK`

	probe := &DebianGuestReport{Verdict: RunVerdictFail, Console: report.Console}
	passed, err := probe.ask(ctx, session, []debianCheck{
		{
			name:    "IOMMU groups isolate peer and DPDK virtio NICs and A-27 kernel driver_override probes cleanly",
			command: isolateCmd,
			judge:   judgeAllSubstrings("RED_VFIO_DENIED", "A27_"),
		},
		{
			name:    "vpp-cards binds PCI NIC to vfio-pci, grants u:ze:rw ACL surviving udevadm change (A-25), and user ze starts VPP DPDK (A-17)",
			command: startCardCmd,
			judge:   judgeAllSubstrings("ZE_VFIO_ACL_OK", "ZE_VFIO_UDEV_OK", "CARD_START_ACL_OK"),
		},
		{
			name:    "VPP DPDK forwards ICMP over virtio-pci VFIO/IOMMU link as user ze (A-17, AC-38)",
			command: forwardCmd,
			judge:   judgeAllSubstrings("IOMMU_DPDK_PING_OK"),
		},
		{
			name:    "A-28 keeps receipt while /dev/vfio/G is held open on stop, then clean stop restores virtio-pci (AC-38)",
			command: stopRestoreCmd,
			judge:   judgeAllSubstrings("A28_RECEIPT_RETAINED", "CARD_STOP_RESTORE_OK"),
		},
	})
	report.Checks = append(report.Checks, probe.Checks...)
	return passed, err
}

func (r *Run) verifyUninstallCleanup(ctx context.Context, session dockerLabSession, zeBytes []byte, report *VPPUnitGuestReport) error {
	// First remove without --purge while ze-vpp is stopped/stopping, keeping /etc/ze and user ze intact.
	noPurgeCmd := `set -e
sudo systemctl stop ze.service 2>/dev/null || true
sudo ` + vppUnitLauncherPath + ` uninstall all --yes
for p in /etc/systemd/system/ze.service /etc/systemd/system/ze-vpp@.service /etc/polkit-1/rules.d/50-ze-vpp.rules /etc/tmpfiles.d/ze-vpp.conf /etc/udev/rules.d/99-ze-vhost-net.rules /usr/local/libexec/ze-vhost-net.tmpfiles ` + vppUnitCardHelper + ` /run/ze-vpp /var/log/ze-vpp /run/ze-vpp-cards /usr/local/lib/ze ` + vppUnitLauncherPath + `; do
  if test -e "$p"; then echo "LEFTOVER:$p"; exit 1; fi
done
test -d /etc/ze
id -u ze >/dev/null 2>&1
echo UNINSTALL_NO_PURGE_OK`

	probe := &DebianGuestReport{Verdict: RunVerdictFail, Console: report.Console}
	passed, err := probe.ask(ctx, session, []debianCheck{{
		name:    "ze uninstall all removes VPP unit/polkit/tmpfiles/udev/versions/launcher while keeping /etc/ze and user ze",
		command: noPurgeCmd,
		judge:   judgeAllSubstrings("UNINSTALL_NO_PURGE_OK"),
	}})
	report.Checks = append(report.Checks, probe.Checks...)
	if err != nil {
		return err
	}
	if !passed {
		return nil
	}

	// Re-place launcher + binary + dummy vpp folder, run ze install systemd, then verify ze uninstall all --yes --purge removes /etc/ze and user/group ze LAST.
	reinstallCmd := "set -e; umask 022; sudo mkdir -p " + shellQuote(filepath.Dir(vppUnitLauncherPath)) + " " + shellQuote(vppUnitBundlePath) +
		" && sudo tee " + shellQuote(vppUnitBinaryPath) + " >/dev/null && sudo chmod 0755 " + shellQuote(vppUnitBinaryPath)
	reRes, err := r.runCommand(ctx, commandSpec{
		Name:     sshProgram,
		Args:     append(session.args(), reinstallCmd),
		Env:      r.ops.Environ(),
		Stdin:    bytes.NewReader(zeBytes),
		OwnGroup: true,
	})
	if err != nil {
		return fmt.Errorf("re-stream guest ze for purge check: %w", err)
	}
	if reRes.Code != 0 {
		return fmt.Errorf("re-write guest ze exited %d: %s", reRes.Code, strings.TrimSpace(reRes.Stderr))
	}
	reLauncherRes, err := r.runCommand(ctx, commandSpec{
		Name:     sshProgram,
		Args:     append(session.args(), "sudo tee "+shellQuote(vppUnitLauncherPath)+" >/dev/null && sudo chmod 0755 "+shellQuote(vppUnitLauncherPath)),
		Env:      r.ops.Environ(),
		Stdin:    bytes.NewReader(installlayout.LauncherScript),
		OwnGroup: true,
	})
	if err != nil {
		return fmt.Errorf("re-stream launcher for purge check: %w", err)
	}
	if reLauncherRes.Code != 0 {
		return fmt.Errorf("re-write launcher exited %d: %s", reLauncherRes.Code, strings.TrimSpace(reLauncherRes.Stderr))
	}

	purgeProbe := &DebianGuestReport{Verdict: RunVerdictFail, Console: report.Console}
	purgeCmd := `set -e
sudo touch ` + vppUnitBundlePath + `/manifest.json
sudo ` + vppUnitLauncherPath + ` install systemd
sudo systemctl stop ze.service 2>/dev/null || true
sudo ` + vppUnitLauncherPath + ` uninstall all --yes --purge
test ! -e /etc/ze
if id -u ze >/dev/null 2>&1; then echo "USER_ZE_REMAINS"; exit 1; fi
if getent group ze >/dev/null 2>&1; then echo "GROUP_ZE_REMAINS"; exit 1; fi
echo UNINSTALL_PURGE_OK`
	_, err = purgeProbe.ask(ctx, session, []debianCheck{{
		name:    "ze uninstall all --purge removes /etc/ze, vpp files, and ze user/group last",
		command: purgeCmd,
		judge:   judgeAllSubstrings("UNINSTALL_PURGE_OK"),
	}})
	report.Checks = append(report.Checks, purgeProbe.Checks...)
	return err
}

// VPPTestDebRequest describes a Linux .deb package built for QEMU systemd
// upgrade/rollback/remove lifecycle verification (`vpp-unit`).
type VPPTestDebRequest struct {
	Tag        string
	Arch       string
	BinaryPath string
	License    []byte
	Readme     []byte
	Launcher   []byte
	CommitTime time.Time
	Licences   []programbundle.ManifestLicence
	DestPath   string
}

var vppTestDebWriter func(req VPPTestDebRequest) error

// RegisterVPPTestDebWriter installs the release .deb assembler used by
// `vpp-unit` without creating a testqemu -> buildrelease import cycle.
func RegisterVPPTestDebWriter(fn func(req VPPTestDebRequest) error) {
	vppTestDebWriter = fn
}

func (r *Run) buildVPPUnitDebPackages(ctx context.Context, entry appliance.VPPBundleEntry, manifest *programbundle.Manifest) (vppUnitDebPair, error) {
	if vppTestDebWriter == nil {
		return vppUnitDebPair{}, errors.New("vpp-unit deb builder callback is not registered")
	}
	if _, err := yangglue.EnsureBuildCache(ctx, r.Tree); err != nil {
		return vppUnitDebPair{}, fmt.Errorf("prepare YANG glue cache for vpp-unit deb packages: %w", err)
	}
	tags, err := repofeaturetags.DaemonBuildTags(r.Tree, repofeaturetags.DaemonBase)
	if err != nil {
		return vppUnitDebPair{}, fmt.Errorf("resolve daemon build tags for vpp-unit deb packages: %w", err)
	}
	tags = tags + " " + appliance.VPPRuntimeBuildTag

	tmpDir, err := r.ops.FS.MkdirTemp("", "ze-vppunit-deb-*")
	if err != nil {
		return vppUnitDebPair{}, err
	}
	defer r.ops.FS.RemoveAll(tmpDir) //nolint:errcheck // temp deb build workspace

	stagingSrc := filepath.Join(tmpDir, "src")
	if err := appliance.StageCheckoutWithEmbeddedVPP(r.Tree, stagingSrc, entry.ManifestPath, entry.ArchivePath); err != nil {
		return vppUnitDebPair{}, fmt.Errorf("stage checkout with VPP bundle for deb packages: %w", err)
	}

	licenseBytes, err := r.ops.FS.ReadFile(filepath.Join(r.Tree, "LICENSE"))
	if err != nil {
		licenseBytes = []byte("Apache License 2.0\n")
	}
	readmeBytes, err := r.ops.FS.ReadFile(filepath.Join(r.Tree, "README.md"))
	if err != nil {
		readmeBytes = []byte("# Ze Network OS\n")
	}
	stamp := time.Now().UTC().Truncate(time.Second)

	buildOneDeb := func(tag string) ([]byte, error) {
		tc, err := gotoolchain.NewRelease(stagingSrc, tag, "0123456789abcdef0123456789abcdef01234567", stamp.Format(time.RFC3339))
		if err != nil {
			return nil, fmt.Errorf("resolve release Go toolchain for %s: %w", tag, err)
		}
		binPath := filepath.Join(tmpDir, "ze-"+tag)
		environ := tc.Environment(gotoolchain.EnvOptions{GOOS: linuxTag, GOARCH: r.ops.GOARCH})
		args := make([]string, 0, 12)
		args = append(args, "go", "build", "-mod=vendor", tagsFlag, tags)
		args = append(args, tc.ReleaseBuildFlags()...)
		args = append(args, "-o", binPath, "./cmd/ze")
		if gaterun.Stream(args, stagingSrc, environ) != 0 {
			return nil, fmt.Errorf("build release ze (%s) failed", tag)
		}
		var debNameBuf textbuf.Buffer
		debNameBuf.Str("ze-").Str(tag).Str(".deb")
		debPath := filepath.Join(tmpDir, debNameBuf.String())
		req := VPPTestDebRequest{
			Tag:        tag,
			Arch:       r.ops.GOARCH,
			BinaryPath: binPath,
			License:    licenseBytes,
			Readme:     readmeBytes,
			Launcher:   installlayout.LauncherScript,
			CommitTime: stamp,
			Licences:   manifest.Licences,
			DestPath:   debPath,
		}
		if err := vppTestDebWriter(req); err != nil {
			return nil, err
		}
		return r.ops.FS.ReadFile(debPath)
	}

	debOld, err := buildOneDeb(vppUnitRelease)
	if err != nil {
		return vppUnitDebPair{}, err
	}
	debNew, err := buildOneDeb(vppUnitNextRel)
	if err != nil {
		return vppUnitDebPair{}, err
	}
	return vppUnitDebPair{debOld: debOld, debNew: debNew}, nil
}

// streamGuestFile hands body to command, which writes it into the guest as remotePath.
func (r *Run) streamGuestFile(ctx context.Context, session dockerLabSession, command, remotePath string, body []byte) error {
	uploadRes, err := r.runCommand(ctx, commandSpec{
		Name:     sshProgram,
		Args:     append(session.args(), command),
		Env:      r.ops.Environ(),
		Stdin:    bytes.NewReader(body),
		OwnGroup: true,
	})
	if err != nil {
		return fmt.Errorf("stream %s to guest: %w", remotePath, err)
	}
	if uploadRes.Code != 0 {
		return fmt.Errorf("write %s exited %d: %s", remotePath, uploadRes.Code, strings.TrimSpace(uploadRes.Stderr))
	}
	return nil
}

func (r *Run) verifyDebPackageLifecycle(ctx context.Context, session dockerLabSession, manifest *programbundle.Manifest, debs vppUnitDebPair, report *VPPUnitGuestReport) error {
	nonDPDK, err := vppUnitNonDPDKPlugins(manifest)
	if err != nil {
		return err
	}
	// The ze of a package carries VPP, and this folder name means "from memory".
	conf := buildVPPUnitStartupConfAt(path.Join(programbundle.MemoryRoot, manifest.PluginDir), nonDPDK)

	uploadGuestFile := func(remotePath string, body []byte) error {
		return r.streamGuestFile(ctx, session, "cat >"+shellQuote(remotePath), remotePath, body)
	}

	debOldPath := "/dev/shm/ze-" + vppUnitRelease + ".deb"
	debNewPath := "/dev/shm/ze-" + vppUnitNextRel + ".deb"
	defer func() {
		_, _ = session.remote(ctx, "rm -f "+debOldPath+" "+debNewPath+" /tmp/ze-dpkg.out", nil)
	}()

	installCmd := `set -e
` + vppUnitDpkgHelper + `
sudo systemctl stop apt-daily.timer apt-daily-upgrade.timer apt-daily.service apt-daily-upgrade.service unattended-upgrades.service >/dev/null 2>&1 || true
sudo apt-get clean >/dev/null 2>&1 || true
sudo rm -rf /var/lib/apt/lists/*
echo 64 | sudo tee /sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages >/dev/null
sudo rm -rf /usr/lib/ze /etc/systemd/system/ze-test-pkg.service /etc/udev/rules.d/60-ze-test-vhost-kvm.rules
sudo systemctl daemon-reload
run_dpkg -i ` + debOldPath + `
rm -f ` + debOldPath + `
systemctl is-active --quiet ze.service
test -f /usr/lib/systemd/system/ze-vpp@.service
test -f /usr/share/polkit-1/rules.d/50-ze-vpp.rules
test -f /usr/lib/tmpfiles.d/ze-vpp.conf
test -f /usr/lib/udev/rules.d/99-ze-vhost-net.rules
test -f /usr/lib/ze/vpp-vhost-net.tmpfiles
grep -q '^ExecStartPre=+/usr/bin/ze kernel module load$' /usr/lib/systemd/system/ze.service
if grep '^ReadWritePaths=.*/usr/lib/ze' /usr/lib/systemd/system/ze.service; then echo "RELEASE_FOLDER_WRITABLE"; exit 1; fi
sudo test ! -e /usr/lib/ze/` + vppUnitRelease + `/vpp
sudo -u ze -- /usr/lib/ze/` + vppUnitRelease + `/ze vpp bundle info --json | grep -q '"carried":true'
cat <<'CONF' | sudo tee /run/ze-vpp/startup.conf >/dev/null
` + conf + `CONF
sudo chown ze:ze /run/ze-vpp/startup.conf
sudo -u ze -- systemctl --no-ask-password start ze-vpp@` + vppUnitRelease + `.service
for _i in $(seq 1 50); do sudo test -S /run/ze-vpp/cli.sock && break; sleep 0.2; done
systemctl is-active --quiet ze-vpp@` + vppUnitRelease + `.service
vpp_pid=$(systemctl show --property=MainPID --value ze-vpp@` + vppUnitRelease + `.service)
test "$(sudo readlink /proc/$vpp_pid/exe)" = "` + vppUnitMemoryExe + `"
sudo test ! -e /usr/lib/ze/` + vppUnitRelease + `/vpp
echo DEB_INSTALL_VPP_OK`

	// An upgrade deletes the ze that VPP was started from. VPP runs on, because its
	// files are in memory, and nothing of the package touches it.
	upgradeCmd := `set -e
` + vppUnitDpkgHelper + `
old_pid=$(systemctl show --property=MainPID --value ze-vpp@` + vppUnitRelease + `.service)
run_dpkg -i ` + debNewPath + `
rm -f ` + debNewPath + `
sudo test -x /usr/lib/ze/` + vppUnitNextRel + `/ze
sudo test ! -e /usr/lib/ze/` + vppUnitNextRel + `/vpp
sudo test ! -e /usr/lib/ze/` + vppUnitRelease + `
systemctl is-active --quiet ze-vpp@` + vppUnitRelease + `.service
test "$(systemctl show --property=MainPID --value ze-vpp@` + vppUnitRelease + `.service)" = "$old_pid"
test "$(sudo readlink /proc/$old_pid/exe)" = "` + vppUnitMemoryExe + `"
echo DEB_UPGRADE_KEPT_VPP`

	nextReleaseCmd := `set -e
sudo -u ze -- systemctl --no-ask-password stop ze-vpp@` + vppUnitRelease + `.service
sudo rm -f /run/ze-vpp/cli.sock /run/ze-vpp/api.sock /run/ze-vpp/stats.sock
cat <<'CONF' | sudo tee /run/ze-vpp/startup.conf >/dev/null
` + conf + `CONF
sudo chown ze:ze /run/ze-vpp/startup.conf
sudo -u ze -- systemctl --no-ask-password start ze-vpp@` + vppUnitNextRel + `.service
for _i in $(seq 1 50); do sudo test -S /run/ze-vpp/cli.sock && break; sleep 0.2; done
systemctl is-active --quiet ze-vpp@` + vppUnitNextRel + `.service
new_pid=$(systemctl show --property=MainPID --value ze-vpp@` + vppUnitNextRel + `.service)
test "$(sudo readlink /proc/$new_pid/exe)" = "` + vppUnitMemoryExe + `"
sudo test ! -e /usr/lib/ze/` + vppUnitNextRel + `/vpp
echo DEB_NEXT_RELEASE_OK`

	// Here the ze of the package runs VPP itself. A stop ends VPP. A planned restart and a
	// killed ze leave the process, and the next ze uses it. VPP runs again at the end, so
	// the removal of the package still has one to stop.
	stopWithZeCmd := `set -e
` + vppUnitZeHelpers + `conf=/run/ze-vpp-stop/candidate.conf
fail() { echo "FAIL:$1"; as_ze ze show vpp 2>&1 | head -30; sudo journalctl -u ze.service --no-pager -n 30; sudo journalctl -u "$unit" --no-pager -n 30; sudo tail -n 40 /run/ze-vpp/vpp-output /var/log/ze-vpp/vpp.log; sudo cat /run/ze-vpp/startup.conf; free -m; exit 1; }
used() {
  for _i in $(seq 1 120); do
    _now=$(ze_pid)
    if [ "$_now" != "$1" ] && [ "$_now" != 0 ] && as_ze ze show vpp 2>/dev/null | grep -qE '^connected +true'; then return 0; fi
    sleep 0.5
  done
  fail "$2: ze does not use VPP"
}
sudo -u ze -- systemctl --no-ask-password stop $unit
sudo sysctl -q -w net.core.rmem_max=67108864
sudo install -d -o ze -g ze /run/ze-vpp-stop
as_ze ze config list
name=$(as_ze ze config list | grep -oE '[A-Za-z0-9._-]+[.]conf' | head -n 1)
test -n "$name"
as_ze ze config cat "$name" | sudo tee $conf >/dev/null
echo 'vpp { enabled true; memory { hugepage-size default; main-heap 256M; buffers 16384; } stats { segment-size 32M; } }' | sudo tee -a $conf >/dev/null
sudo systemctl stop ze.service
as_ze ze config import --yes --name "$name" $conf
sudo systemctl start ze.service
used 0 start
v=$(vpp_pid); z=$(ze_pid)
as_ze ze request restart || fail "ze request restart is refused"
used "$z" "planned restart"
[ "$(vpp_pid)" = "$v" ] || fail "a planned restart replaced VPP"
z=$(ze_pid)
sudo kill -KILL "$z"
used "$z" "killed ze"
[ "$(vpp_pid)" = "$v" ] || fail "VPP ended with a killed ze"
z=$(ze_pid)
sudo systemctl restart ze.service
used "$z" "systemctl restart"
[ "$(vpp_pid)" != "$v" ] || fail "systemctl restart left VPP running"
v=$(vpp_pid)
sudo systemctl stop ze.service
[ "$(systemctl show --property=ActiveState --value $unit)" = inactive ] || fail "VPP runs on after the stop of ze"
if sudo kill -0 "$v" 2>/dev/null; then fail "the process of VPP is still there"; fi
sudo systemctl start ze.service
used 0 "last start"
sudo rm -r /run/ze-vpp-stop
echo VPP_STOPS_WITH_ZE`

	removeCmd := `set -e
` + vppUnitDpkgHelper + `
run_dpkg -r ze
if systemctl is-active --quiet ze-vpp@` + vppUnitNextRel + `.service; then echo VPP_STILL_ACTIVE; exit 1; fi
for p in /run/ze-vpp /var/log/ze-vpp /run/ze-vpp-cards /usr/lib/ze; do
  if sudo test -e "$p"; then echo "LEFTOVER:$p"; exit 1; fi
done
sudo test -d /etc/ze
run_dpkg -P ze
sudo test ! -e /etc/ze
echo DEB_REMOVE_PURGE_OK`

	if err := uploadGuestFile(debOldPath, debs.debOld); err != nil {
		return err
	}
	debProbe := &DebianGuestReport{Verdict: RunVerdictFail, Console: report.Console}
	installOK, checkErr := debProbe.ask(ctx, session, []debianCheck{
		{
			name:    "DEB install keeps the kernel pre-step, writes no vpp folder, and ze-vpp@release runs VPP from memory (AC-1, AC-12)",
			command: installCmd,
			judge:   judgeAllSubstrings("DEB_INSTALL_VPP_OK"),
		},
	})
	if checkErr != nil {
		report.Checks = append(report.Checks, debProbe.Checks...)
		return checkErr
	}
	if !installOK {
		report.Checks = append(report.Checks, debProbe.Checks...)
		return nil
	}
	if err := uploadGuestFile(debNewPath, debs.debNew); err != nil {
		return err
	}
	_, checkErr = debProbe.ask(ctx, session, []debianCheck{
		{
			name:    "DEB upgrade deletes the old ze and the VPP started from it runs on with the same PID (AC-12)",
			command: upgradeCmd,
			judge:   judgeAllSubstrings("DEB_UPGRADE_KEPT_VPP"),
		},
		{
			name:    "the new release starts VPP from its own ze, with no vpp folder (AC-11, AC-12)",
			command: nextReleaseCmd,
			judge:   judgeAllSubstrings("DEB_NEXT_RELEASE_OK"),
		},
		{
			name:    "VPP stops with ze, and runs on through a planned restart and a killed ze",
			command: stopWithZeCmd,
			judge:   judgeAllSubstrings("VPP_STOPS_WITH_ZE"),
		},
		{
			name:    "DEB remove stops ze-vpp and removes /usr/lib/ze and runtime dirs while keeping /etc/ze (AC-35)",
			command: removeCmd,
			judge:   judgeAllSubstrings("DEB_REMOVE_PURGE_OK"),
		},
	})
	report.Checks = append(report.Checks, debProbe.Checks...)
	return checkErr
}

func vppUnitFirstBootChecks(guest string) []debianCheck {
	var polkitProbeCmd textbuf.Buffer
	polkitProbeCmd.Str("set -e\n").
		Str("echo ===ALLOW_START===\n").
		Str("sudo -u ").Str(vppUnitZeUser).Str(" -- systemctl --no-ask-password start ").Str(vppUnitUnitName).Str("\n").
		Str("sudo -u ").Str(vppUnitZeUser).Str(" -- systemctl --no-ask-password is-active ").Str(vppUnitUnitName).Str("\n").
		Str("echo ===ALLOW_RESTART===\n").
		Str("sudo -u ").Str(vppUnitZeUser).Str(" -- systemctl --no-ask-password restart ").Str(vppUnitUnitName).Str("\n").
		Str("sudo -u ").Str(vppUnitZeUser).Str(" -- systemctl --no-ask-password stop ").Str(vppUnitUnitName).Str("\n").
		Str("sudo -u ").Str(vppUnitZeUser).Str(" -- systemctl --no-ask-password start ").Str(vppUnitUnitName).Str("\n").
		Str("sudo -u ").Str(vppUnitZeUser).Str(" -- systemctl --no-ask-password kill --kill-whom=main --signal=SIGKILL ").Str(vppUnitUnitName).Str("\n").
		Str("for _i in $(seq 1 25); do systemctl is-failed --quiet ").Str(vppUnitUnitName).Str(" && break; sleep 0.2; done\n").
		Str("systemctl is-failed --quiet ").Str(vppUnitUnitName).Str("\n").
		Str("sudo -u ").Str(vppUnitZeUser).Str(" -- systemctl --no-ask-password reset-failed ").Str(vppUnitUnitName).Str("\n").
		Str("sudo -u ").Str(vppUnitZeUser).Str(" -- systemctl --no-ask-password start ").Str(vppUnitUnitName).Str("\n").
		Str("sudo -u ").Str(vppUnitZeUser).Str(" -- systemctl --no-ask-password is-active ").Str(vppUnitUnitName).Str("\n")

	hostileCmd := `set +e
deny_check() {
  label="$1"; shift
  out=$("$@" 2>&1)
  rc=$?
  if [ "$rc" -eq 0 ]; then
    echo "UNEXPECTED_ALLOW:$label:$out"
    exit 1
  fi
  echo "DENIED:$label:rc=$rc"
}
deny_check ssh-restart sudo -u ze -- systemctl --no-ask-password restart ssh.service
deny_check template-bare sudo -u ze -- systemctl --no-ask-password start ze-vpp@.service
deny_check invalid-week sudo -u ze -- systemctl --no-ask-password start ze-vpp@26.99.31.service
deny_check invalid-day sudo -u ze -- systemctl --no-ask-password start ze-vpp@26.50.81.service
deny_check crafted-instance sudo -u ze -- systemctl --no-ask-password start ze-vpp@bad..rel.service
deny_check transient-unit sudo -u ze -- systemd-run --unit=ze-vpp@26.50.32.service /bin/true
deny_check transient-probe sudo -u ze -- systemd-run --unit=ze-transient-probe /bin/true
echo HOSTILE_ALL_DENIED`

	capsCmd := `set -e
for _i in $(seq 1 50); do
  sudo test -S ` + vppUnitRunDir + `/cli.sock && break
  sleep 0.2
done
sudo test -S ` + vppUnitRunDir + `/cli.sock
pid=$(systemctl show -p MainPID --value ` + vppUnitUnitName + `)
test -n "$pid" && test "$pid" -gt 0
uid_ze=$(id -u ze)
awk -v want_uid="$uid_ze" '/^Uid:/ { if ($2 != want_uid) { print "BAD_UID:" $2; exit 1 } }' "/proc/$pid/status"
grep '^CapEff:' "/proc/$pid/status"
echo "PROC_COMM=$(cat "/proc/$pid/comm")"
cat "/proc/$pid/cmdline" | tr '\0' ' '; echo`

	vppAndHugepagesCmd := `set -e
grep '^HugePages_' /proc/meminfo
for _i in $(seq 1 50); do
  sudo test -S /run/ze-vpp/cli.sock && break
  sleep 0.2
done
sudo -u ze -- python3 - <<'PY'
import socket
def cli(cmd):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(5)
    s.connect("/run/ze-vpp/cli.sock")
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
ver = cli("show version")
assert "vpp v26.06-release" in ver, ver
plugs = cli("show plugins")
for p in ["acl_plugin.so", "nat_plugin.so", "pppoe_plugin.so", "linux_cp_plugin.so", "linux_nl_plugin.so", "wireguard_plugin.so"]:
    assert p in plugs, f"missing {p}: {plugs}"
cli("create loopback interface")
cli("create tap")
cli("lcp create loop0 host-if ze0")
lcp = cli("show lcp")
assert "ze0" in lcp, lcp
print("VPP_UNIT_LCP_OK")
PY
awk '/^HugePages_Total:/ { tot=$2 } /^HugePages_Free:/ { free=$2 } END { print "HP_TOTAL=" tot " HP_FREE=" free; if (tot <= 0 || free >= tot) exit 1 }' /proc/meminfo`

	startRecordCmd := `set -e
pid=$(systemctl show -p MainPID --value ` + vppUnitUnitName + `)
sudo cat /run/ze-vpp/start-record
sudo python3 - "$pid" "` + vppUnitRelease + `" <<'PY'
import json, sys
want_pid = int(sys.argv[1])
with open("/run/ze-vpp/start-record") as f:
    rec = json.load(f)
assert rec["pid"] == want_pid, rec
assert rec["pidfd_inode"] > 0, rec
assert len(rec["manifest_sha256"]) == 64, rec
assert rec["version"], rec
PY
sudo -u ze -- kill -0 "$pid"
echo START_RECORD_SIGNAL_OK`

	shmCoexistCmd := `sudo bash -eu <<'ROOTSH'
cat >/tmp/second-vpp.conf <<'CONF'
unix {
  nodaemon
  cli-no-pager
  log /tmp/second-vpp.log
  cli-listen /run/vpp/cli.sock
  runtime-dir /run/vpp
}
api-segment { prefix vpp }
socksvr { socket-name /run/vpp/api.sock }
statseg {
  size 32M
  page-size 4K
  socket-name /run/vpp/stats.sock
}
buffers {
  buffers-per-numa 8192
  default data-size 2048
  page-size 4K
}
memory { main-heap-size 64M }
plugins {
  path ` + vppUnitBundlePath + `/lib/vpp_plugins
  plugin default { disable }
  plugin acl_plugin.so { enable }
}
CONF
mkdir -p /run/vpp
` + vppUnitBundlePath + `/lib/ld-linux-x86-64.so.2 --library-path ` + vppUnitBundlePath + `/lib --argv0 vpp ` + vppUnitBundlePath + `/bin/vpp -c /tmp/second-vpp.conf >/tmp/second-vpp.stderr 2>&1 &
spid=$!
trap 'kill "$spid" 2>/dev/null || true; wait "$spid" 2>/dev/null || true; rm -rf /run/vpp /tmp/second-vpp.*' EXIT
for i in $(seq 1 50); do
  [ -S /run/vpp/cli.sock ] && break
  sleep 0.2
done
test -S /run/vpp/cli.sock
test -S /run/ze-vpp/cli.sock
python3 - <<'PY'
import socket
for path in ["/run/ze-vpp/cli.sock", "/run/vpp/cli.sock"]:
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(5)
    s.connect(path)
    s.sendall(b"show version\nquit\n")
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
    out = b"".join(chunks).decode(errors="replace")
    assert "vpp v26.06-release" in out, (path, out)
print("SHM_COEXIST_OK")
PY
ls -la /dev/shm
ROOTSH`

	roPreStepCmd := `set -e
sudo systemctl start ze-test-pkg.service
sudo test -f /run/ze-prestep-proof
sudo test ! -e /usr/lib/ze/` + vppUnitRelease + `/write-forbidden
echo PACKAGE_RO_PRESTEP_OK`

	return []debianCheck{
		{
			name:    guest + " guest os, systemd, and polkit identity",
			command: `. /etc/os-release && printf '%s %s\n' "$ID" "$VERSION_ID"; systemctl --version | head -n 1; pkcheck --version`,
			judge:   judgeAllSubstrings(guest),
		},
		{
			name:    "polkit allows user ze start/stop/restart/kill/reset-failed on " + vppUnitUnitName + " (A-19)",
			command: polkitProbeCmd.String(),
			judge:   judgeAllSubstrings("active"),
		},
		{
			name:    "polkit rejects ssh, uninstantiated template, crafted instances, and transient units (A-19, A-24)",
			command: hostileCmd,
			judge:   judgeAllSubstrings("HOSTILE_ALL_DENIED"),
		},
		{
			name:    "ze-vpp runs as user ze with exact CAP_NET_ADMIN|CAP_NET_RAW|CAP_IPC_LOCK (A-16)",
			command: capsCmd,
			judge:   judgeAllSubstrings("CapEff:\t" + vppUnitCapsWant),
		},
		{
			name:    "user ze VPP uses 2MB hugepages and creates loopback+tap+LCP interfaces (A-16, A-18)",
			command: vppAndHugepagesCmd,
			judge:   judgeAllSubstrings("VPP_UNIT_LCP_OK"),
		},
		{
			name:    "start record matches MainPID across exec and user ze signals VPP (A-20)",
			command: startRecordCmd,
			judge:   judgeAllSubstrings("START_RECORD_SIGNAL_OK"),
		},
		{
			name:    "ze-vpp coexists with default /run/vpp VPP via api-segment prefix ze-vpp (A-26)",
			command: shmCoexistCmd,
			judge:   judgeAllSubstrings("SHM_COEXIST_OK"),
		},
		{
			name:    "a package unit keeps its root pre-step, and ze writes nothing in the release folder (AC-12)",
			command: roPreStepCmd,
			judge:   judgeAllSubstrings("PACKAGE_RO_PRESTEP_OK"),
		},
	}
}

func vppUnitSetupScript(manifest *programbundle.Manifest, nonDPDKPlugins []string) string {
	startupConf := buildVPPUnitStartupConf(manifest.PluginDir, nonDPDKPlugins)
	pkgTestUnit := buildPackageTestUnit()

	var tb textbuf.Buffer
	tb.Str("umask 022\n")
	tb.Str("preinstalled=true\n")
	tb.Str("if ! command -v pkcheck >/dev/null 2>&1; then\n")
	tb.Str("  preinstalled=false\n")
	tb.Str("  DEBIAN_FRONTEND=noninteractive apt-get update -qq\n")
	tb.Str("  DEBIAN_FRONTEND=noninteractive apt-get install -y -qq polkitd acl\n")
	tb.Str("fi\n")
	tb.Str("modprobe vhost_net\n")
	tb.Str("printf 'vhost_net\\n' > /etc/modules-load.d/ze-vpp-test.conf\n")
	tb.Str("chown -R root:root /usr/local/lib/ze /usr/local/bin/ze\n")
	tb.Str("chmod 0755 /usr/local/lib/ze ").Str(vppUnitVersionDir).Byte(' ').Str(vppUnitVersionDir).Str("/vpp\n")
	tb.Str(vppUnitLauncherPath).Str(" init --automatic\n")
	// The installation refuses a release folder that holds links, and the loose
	// files of VPP hold some. They come back once user ze has the folder.
	tb.Str("mv ").Str(vppUnitBundlePath).Str(" /var/tmp/ze-vpp-files\n")
	tb.Str(vppUnitLauncherPath).Str(" install systemd\n")
	tb.Str("mv /var/tmp/ze-vpp-files ").Str(vppUnitBundlePath).Byte('\n')
	tb.Str("chown -hR ").Str(vppUnitZeUser).Byte(':').Str(vppUnitZeUser).Byte(' ').Str(vppUnitBundlePath).Byte('\n')
	tb.Str("mkdir -p /usr/lib/ze/").Str(vppUnitRelease).Byte('\n')
	tb.Str("chown root:root /usr/lib/ze /usr/lib/ze/").Str(vppUnitRelease).Byte('\n')
	tb.Str("chmod 0755 /usr/lib/ze /usr/lib/ze/").Str(vppUnitRelease).Byte('\n')
	tb.Str("printf 'KERNEL==\"vhost-net\", GROUP=\"kvm\", MODE=\"0660\"\\n' > /etc/udev/rules.d/60-ze-test-vhost-kvm.rules\n")
	tb.Str("chmod 0644 /etc/udev/rules.d/60-ze-test-vhost-kvm.rules\n")
	tb.Str("udevadm control --reload && udevadm trigger --action=change /dev/vhost-net && udevadm settle\n")
	tb.Str("id -u vhostgrpprobe >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin -g kvm vhostgrpprobe\n")
	tb.Str("cat >/etc/systemd/system/ze-test-pkg.service <<'PKGUNIT'\n").Str(pkgTestUnit).Str("PKGUNIT\n")
	tb.Str("chmod 0644 /etc/systemd/system/ze-test-pkg.service\n")
	tb.Str("systemctl restart polkit.service || true\n")
	tb.Str("systemctl daemon-reload\n")
	tb.Str("if [ \"$(uname -m)\" = \"x86_64\" ] && command -v update-grub >/dev/null 2>&1; then\n")
	tb.Str("  mkdir -p /etc/default/grub.d\n")
	tb.Str("  printf 'GRUB_CMDLINE_LINUX_DEFAULT=\"$GRUB_CMDLINE_LINUX_DEFAULT intel_iommu=on iommu=pt\"\\n' > /etc/default/grub.d/99-ze-iommu.cfg\n")
	tb.Str("  update-grub\n")
	tb.Str("fi\n")
	tb.Str("printf 'vm.nr_hugepages = 128\\n' > /etc/sysctl.d/99-ze-vpp-hugepages.conf\n")
	tb.Str("echo 128 > /sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages\n")

	tb.Str("cat >").Str(vppUnitRunDir).Str("/startup.conf <<'CONF'\n").Str(startupConf).Str("CONF\n")
	tb.Str("chown ").Str(vppUnitZeUser).Byte(':').Str(vppUnitZeUser).Byte(' ').Str(vppUnitRunDir).Str("/startup.conf\n")

	tb.Str("printf 'SYSTEMD_VERSION=%s\\n' \"$(systemctl --version | head -n 1)\"\n")
	tb.Str("printf 'POLKIT_VERSION=%s\\n' \"$(pkcheck --version)\"\n")
	tb.Str("printf 'POLKIT_PREINSTALLED=%s\\n' \"$preinstalled\"\n")
	return tb.String()
}

func buildVPPUnitText() string {
	return systemd.BuildVPPUnitFile(systemd.StandaloneVPPSetupLayout(vppUnitLauncherPath))
}

func buildVPPCardHelperSpec() (string, uint32) {
	layout := systemd.StandaloneVPPSetupLayout(vppUnitLauncherPath)
	for _, f := range systemd.BuildVPPSetupFiles(layout) {
		if f.Path == layout.CardHelperPath {
			return f.Body, f.Mode
		}
	}
	return "", 0
}

func buildVPPPolkitRule() string {
	return systemd.BuildVPPPolkitRule()
}

func buildVPPTmpfilesText() string {
	return systemd.BuildVPPTmpfiles()
}

func buildVPPVhstTmpfilesText() string {
	return systemd.BuildVPPVhstTmpfiles()
}

func buildVPPVhstUdevRule() string {
	return systemd.BuildVPPVhstUdevRule(systemd.StandaloneVPPSetupLayout(vppUnitLauncherPath))
}

func buildPackageTestUnit() string {
	return `[Unit]
Description=Ze Package Release Folder Proof

[Service]
Type=oneshot
User=ze
Group=ze
ProtectSystem=true
ExecStartPre=+/bin/sh -c 'echo ok > /run/ze-prestep-proof'
ExecStart=/bin/sh -c '! touch /usr/lib/ze/` + vppUnitRelease + `/write-forbidden 2>/dev/null'
`
}

func buildVPPUnitStartupConf(pluginDir string, plugins []string) string {
	return buildVPPUnitStartupConfAt(filepath.ToSlash(filepath.Join(vppUnitBundlePath, pluginDir)), plugins)
}

func buildVPPUnitStartupConfWithDPDK(pluginDir string, plugins []string, pciAddr string) string {
	return buildVPPUnitStartupConfBody(filepath.ToSlash(filepath.Join(vppUnitBundlePath, pluginDir)), plugins, pciAddr)
}

func buildVPPUnitStartupConfAt(pluginPath string, plugins []string) string {
	return buildVPPUnitStartupConfBody(pluginPath, plugins, "")
}

func buildVPPUnitStartupConfBody(pluginPath string, plugins []string, pciAddr string) string {
	var tb textbuf.Buffer
	tb.Str("unix {\n")
	tb.Str("  nodaemon\n")
	tb.Str("  cli-no-pager\n")
	tb.Str("  log ").Str(vppUnitLogDir).Str("/vpp.log\n")
	tb.Str("  cli-listen ").Str(vppUnitRunDir).Str("/cli.sock\n")
	tb.Str("  runtime-dir ").Str(vppUnitRunDir).Str("\n")
	tb.Str("  gid ze\n")
	tb.Str("}\n")
	tb.Str("api-segment {\n  prefix ze-vpp\n}\n")
	tb.Str("socksvr {\n  socket-name ").Str(vppUnitRunDir).Str("/api.sock\n}\n")
	tb.Str("statseg {\n  size 32M\n  page-size default-hugepage\n  socket-name ").Str(vppUnitRunDir).Str("/stats.sock\n}\n")
	tb.Str("buffers {\n  buffers-per-numa 16384\n  default data-size 2048\n  page-size default-hugepage\n}\n")
	tb.Str("memory {\n  main-heap-size 128M\n}\n")
	if pciAddr != "" {
		tb.Str("dpdk {\n  dev ").Str(pciAddr).Str("\n}\n")
	}
	tb.Str("plugins {\n")
	tb.Str("  path ").Str(pluginPath).Str("\n")
	tb.Str("  plugin default { disable }\n")
	for _, plug := range plugins {
		tb.Str("  plugin ").Str(plug).Str(" { enable }\n")
	}
	tb.Str("}\n")
	return tb.String()
}

func vppUnitAllPlugins(manifest *programbundle.Manifest) ([]string, error) {
	prefix := manifest.PluginDir + "/"
	var plugins []string
	for _, f := range manifest.Files {
		if !strings.HasPrefix(f.Path, prefix) {
			continue
		}
		plugins = append(plugins, strings.TrimPrefix(f.Path, prefix))
	}
	if len(plugins) == 0 {
		return nil, errors.New("bundle manifest lists no plugins")
	}
	return plugins, nil
}

func vppUnitNonDPDKPlugins(manifest *programbundle.Manifest) ([]string, error) {
	prefix := manifest.PluginDir + "/"
	var plugins []string
	for _, f := range manifest.Files {
		if !strings.HasPrefix(f.Path, prefix) {
			continue
		}
		name := strings.TrimPrefix(f.Path, prefix)
		if name == "dpdk_plugin.so" {
			continue
		}
		plugins = append(plugins, name)
	}
	if len(plugins) == 0 {
		return nil, errors.New("bundle manifest lists no non-DPDK plugins")
	}
	return plugins, nil
}

func decompressZstdTarBytes(archivePath string) ([]byte, error) {
	f, err := os.Open(archivePath) //nolint:gosec // G304: verified cache archive path
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	zr, err := zstd.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

func judgeAllSubstrings(needles ...string) func(commandResult) error {
	return func(res commandResult) error {
		if res.Code != 0 {
			return answerFailure(res)
		}
		combined := res.Stdout + "\n" + res.Stderr
		for _, needle := range needles {
			if !strings.Contains(combined, needle) {
				return fmt.Errorf("missing expected output %q in:\n%s", needle, strings.TrimSpace(combined))
			}
		}
		return nil
	}
}
