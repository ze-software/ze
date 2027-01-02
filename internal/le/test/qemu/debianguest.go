// Design: docs/architecture/testing/qemu-integration.md -- The Debian 13 guest
// Detail: debianguest_checks.go -- what each answer of the guest has to say
// Related: dockerlab.go -- prepareGuest, dockerLabBoot and dockerLabSession, the boot this guest reuses
// Related: ../../../component/kernelcap/loader/cmd_kernel_module.go -- the module loader this guest proves
//
// debianguest.go boots Debian 13 with Debian's own v6.12 kernel. Every other
// guest runs Ze's kernel, where the VRF driver is built in, so no other guest
// can show Ze loading it. This guest answers two questions and no other: does Ze
// find the module `vrf` absent, load it and then find it present, and does one
// named test, of one of debianTestPackages, pass on that kernel.

package testqemu

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	testintegrationspec "github.com/ze-software/ze/internal/le/test/integration/spec"
)

const debianGuestVerb = "debian-guest"

// debianImagePin is one cloud image: where Debian publishes it and the SHA-512
// it has to have.
type debianImagePin struct {
	url    string
	sha512 string
}

// debianImageDir is one dated build, so its files never change under the pins.
const debianImageDir = "https://cloud.debian.org/images/cloud/trixie/20261217-2695/"

// debianImagePins holds the image for each guest architecture. The flavor is
// `generic`: it has Debian's ordinary kernel, and it runs cloud-init, which
// gives the guest the run's own SSH key. The sums are those of SHA512SUMS in
// debianImageDir.
var debianImagePins = map[string]debianImagePin{
	ArchAMD64: {
		url: debianImageDir + "debian-13-generic-amd64-20261217-2695.qcow2",
		sha512: "9f1a8c1fbca490070086a4c815400a9e6da6815aabe14cc855f295177feb51b4" +
			"d24eb88beeafcd8979231f7b0571b03cea264aa4a1c4eb8e18fcbcf8fb953c96",
	},
	ArchARM64: {
		url: debianImageDir + "debian-13-generic-arm64-20261217-2695.qcow2",
		sha512: "659b0c994ed75fc74aeeb1b199b25c584caac2128726546343165e9b5bf5598f" +
			"838cd6ed72c0a8114498722b796bb5cb3b39fce2a7c435f7f431b3ba03b10a9d",
	},
}

// debianGuestParameters are the keywords `test qemu debian-guest` takes.
var debianGuestParameters = []leaction.Parameter{
	{Keyword: testKeyword, Kind: leaction.KindString, Help: "the policy routing or nftables Go test to run", Value: "TestName", Requirement: leaction.Required},
	{Keyword: keywordTimeout, Kind: leaction.KindDuration, Help: helpGuestTimeout, Value: valueDuration, Requirement: leaction.Optional},
}

// debianGuestLine is the command line of this action, for a fix.
func debianGuestLine(test string) string {
	return "./le " + area + " " + debianGuestVerb + " " + testKeyword + " " + test
}

// runDebianGuestHere is `le test qemu debian-guest` over this checkout. It
// refuses a test that not exactly one of debianTestPackages holds, and a missing
// QEMU, before it downloads or builds anything.
func runDebianGuestHere(args leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot find the Ze checkout for the Debian guest",
			"the guest runs a daemon and a test binary built from the source checkout; set ZE_REPO_ROOT to that checkout",
			"ZE_REPO_ROOT=/path/to/ze "+debianGuestLine(args.One(testKeyword))))
		return nil, 1
	}
	test := args.One(testKeyword)
	runArgs := leaction.Arguments{keywordCommand: {debianTestCommand(test)}}
	if timeout := args.One(keywordTimeout); timeout != "" {
		runArgs[keywordTimeout] = []string{timeout}
	}
	options, err := parseRunArguments(runArgs)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"the Debian guest cannot use these arguments",
			"the time limit and the settings of the guest are read before it starts, and one of them is wrong",
			debianGuestLine(test)))
		return nil, 1
	}
	run := NewRun(root, options)
	pkg, err := run.debianGuestAdmits(test)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"the Debian guest cannot run "+test,
			"the test, the image and QEMU are checked before anything is downloaded or built; the reason and its own fix follow",
			debianGuestLine(test)))
		return nil, 1
	}
	ctx, cancel := guestContext()
	defer cancel()
	return admitQEMURun(ctx, root, typedArgv(debianGuestVerb, debianGuestParameters, args), func() (any, int) {
		report, err := run.debianGuestInSlot(ctx, test, pkg)
		if err != nil {
			leaction.ReportError(opererr.Wrap(err,
				"the run of "+test+" in the Debian guest did not finish",
				"the image download, a build, the boot or the test run stopped early",
				debianGuestLine(test)))
			return nil, 1
		}
		if report.Verdict != RunVerdictPass {
			return report, 1
		}
		return report, 0
	})
}

// debianGuestAdmits refuses what can be judged before any work starts, and
// answers the package that holds test.
func (r *Run) debianGuestAdmits(test string) (string, error) {
	if _, pinned := debianImagePins[r.ops.GOARCH]; !pinned {
		return "", opererr.New("the Debian guest does not support a "+r.ops.GOARCH+" host",
			"Debian images are pinned for amd64 and arm64, and the guest runs the host's own architecture; use such a host",
			"uname -m")
	}
	pkg, err := debianTestPackage(r.Tree, test)
	if err != nil {
		return "", err
	}
	if _, err := r.ops.Look(runQEMUBinary(r.ops.GOARCH)); err != nil {
		return "", opererr.Wrap(err, "QEMU is not installed: "+runQEMUBinary(r.ops.GOARCH)+" is missing",
			"the Debian guest is a QEMU virtual machine; the command below lists what this host lacks and how to install it",
			"./le setup check")
	}
	return pkg, nil
}

// debianGuestInSlot downloads and builds what the guest needs, then boots it.
// pkg is the package that holds test.
func (r *Run) debianGuestInSlot(ctx context.Context, test, pkg string) (*DebianGuestReport, error) {
	image, err := r.ensureDebianImage(ctx, debianImagePins[r.ops.GOARCH], debianGuestLine(test))
	if err != nil {
		return nil, err
	}
	ze, err := BuildLinuxZe(ctx, r.Tree, r.ops.GOARCH)
	if err != nil {
		return nil, err
	}
	binary, err := buildDebianTest(ctx, r.Tree, r.ops.GOARCH, pkg)
	if err != nil {
		return nil, err
	}
	return r.debianGuest(ctx, debianGuestRequest{image: image, ze: ze, testBinary: binary, test: test})
}

// buildDebianTest cross-builds the test binary of pkg, with the tags the guests
// of `test qemu all` build it with, and answers its path. The path is the same for
// each package: a run builds it again, and only one run holds the slot.
func buildDebianTest(ctx context.Context, root, goarch, pkg string) (string, error) {
	tags, err := testintegrationspec.IntegrationTags(root)
	if err != nil {
		return "", err
	}
	output := filepath.Join(root, filepath.Dir(GuestZeRel(goarch)), filepath.Base(debianGuestTest))
	argv := []string{"go", goTestVerb, "-c", tagsFlag, tags, "-o", output, pkg}
	if err := crossBuildGuest(ctx, root, goarch, "qemu-build-debian-test", "the tests of "+pkg, argv); err != nil {
		return "", err
	}
	return output, nil
}

// ensureDebianImage answers the cached image of pin and downloads it when the
// cache has none. The sum is checked on each run. A cached file with another sum
// is downloaded again, and a download with another sum is refused and removed.
// rerun is the command line of this run, for a fix.
func (r *Run) ensureDebianImage(ctx context.Context, pin debianImagePin, rerun string) (string, error) {
	cache, err := r.durableCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "debian-image")
	if err := r.ops.FS.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("create the Debian image cache %s: %w", dir, err)
	}
	image := filepath.Join(dir, filepath.Base(pin.url))
	if r.regularFile(image) {
		got, err := r.sha512File(image)
		if err != nil {
			return "", err
		}
		if got == pin.sha512 {
			return image, nil
		}
		os.Stderr.WriteString("The cached Debian image " + image + " has the wrong SHA-512. Downloading it again.\n") //nolint:errcheck // progress output
	}

	part, err := r.ops.FS.CreateTemp(dir, filepath.Base(image)+".part-*")
	if err != nil {
		return "", fmt.Errorf("create the Debian image download in %s: %w", dir, err)
	}
	defer r.ops.FS.Remove(part.Name()) //nolint:errcheck // gone after the rename; a refused download must not stay
	if err := part.Close(); err != nil {
		return "", fmt.Errorf("create the Debian image download %s: %w", part.Name(), err)
	}
	os.Stderr.WriteString("Downloading " + pin.url + " (about 415 MB)...\n") //nolint:errcheck // progress output
	result, err := r.runCommand(ctx, commandSpec{
		Name: vppUnitCurlBin, Args: []string{vppUnitCurlFlags, "--progress-bar", "-o", part.Name(), pin.url},
		Env: r.ops.Environ(), Stdout: os.Stderr, Stderr: os.Stderr,
	})
	if err != nil {
		return "", opererr.Wrap(err, "the Debian image could not be downloaded",
			"the guest boots this image, and curl did not finish; install curl if it is missing, then run the command again",
			rerun)
	}
	if result.Code != 0 {
		return "", opererr.New("the Debian image could not be downloaded: curl exited "+strconv.Itoa(result.Code)+" for "+pin.url,
			"the guest boots this image; restore the network and run the command again, or, when Debian no longer has the file, "+
				"pin a newer build in debianImagePins (internal/le/test/qemu/debianguest.go)",
			rerun)
	}
	got, err := r.sha512File(part.Name())
	if err != nil {
		return "", err
	}
	if got != pin.sha512 {
		return "", opererr.New("the downloaded Debian image has the wrong SHA-512: "+got+", want "+pin.sha512,
			"the file is not the image this checkout pins, so the guest does not boot it; compare it with the sums Debian publishes",
			"curl -fsSL "+debianImageDir+"SHA512SUMS")
	}
	if err := r.ops.FS.Rename(part.Name(), image); err != nil {
		return "", fmt.Errorf("publish the Debian image %s: %w", image, err)
	}
	return image, nil
}

func (r *Run) sha512File(name string) (string, error) {
	file, err := r.ops.FS.Open(name)
	if err != nil {
		return "", fmt.Errorf("open %s for its checksum: %w", name, err)
	}
	defer file.Close() //nolint:errcheck // read-only
	hash := sha512.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("checksum %s: %w", name, err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// debianCidata answers the NoCloud files cloud-init reads at the first boot. The
// only credential is publicKey, whose private half lives for one run, in the
// run's own directory. Every password login is off.
func debianCidata(instanceID, publicKey string, _ []dockerLabShare) []cidataFile {
	var meta, user textbuf.Buffer
	meta.Str("instance-id: ").Str(instanceID).Str("\nlocal-hostname: ").Str(debianGuestVerb).Byte('\n')
	user.Str("#cloud-config\nssh_pwauth: false\ndisable_root: true\nusers:\n  - name: ").Str(dockerLabUser).
		Str("\n    lock_passwd: true\n    shell: /bin/bash\n    sudo: \"ALL=(ALL) NOPASSWD:ALL\"\n    ssh_authorized_keys:\n      - ").
		Str(strconv.Quote(publicKey)).Byte('\n')
	return []cidataFile{
		{name: "meta-data", body: []byte(meta.String())},
		{name: "user-data", body: []byte(user.String())},
	}
}

// debianGuestRequest is one boot: the image, the two linux binaries and the test.
type debianGuestRequest struct {
	image      string
	ze         string
	testBinary string
	test       string
}

// debianGuest boots the image and asks it each question. A step that could not
// run is an error. An answer that is wrong is a failed check in the report.
func (r *Run) debianGuest(ctx context.Context, request debianGuestRequest) (*DebianGuestReport, error) {
	vm, dir, err := r.prepareGuest(ctx, guestSeed{
		name: debianGuestVerb, system: "Debian 13", image: request.image, cidata: debianCidata,
	})
	if dir != "" {
		defer r.ops.FS.RemoveAll(dir) //nolint:errcheck // a per-run directory; the next run makes its own
	}
	if err != nil {
		return nil, err
	}
	vm.imageFormat, vm.serialConsole = "qcow2", true
	stop, err := r.dockerLabBoot(vm, dir)
	if err != nil {
		return nil, err
	}
	defer stop()

	session := dockerLabSession{run: r, key: filepath.Join(dir, "id_ed25519"), port: vm.sshPort}
	boot, endBoot := context.WithTimeout(ctx, r.Options.Boot)
	defer endBoot()
	if err := session.waitSSH(boot, r.Options.Boot); err != nil {
		return nil, dockerLabBootFailure(err, dir, vm.console)
	}
	work, endWork := context.WithTimeout(ctx, r.Options.Timeout)
	defer endWork()
	report := &DebianGuestReport{Image: request.image, Accelerator: vm.accelerator, Console: vm.console, Test: request.test}
	if err := r.debianQuestions(work, session, request, report); err != nil {
		return nil, err
	}
	return report, nil
}

// debianQuestions fills report. The identity checks come first, and a guest that
// fails one is asked nothing more. The module question comes before the test,
// because the test makes a VRF device and the kernel then loads the module by
// itself. A failed module question does not stop the test: they are two proofs.
func (r *Run) debianQuestions(ctx context.Context, session dockerLabSession, request debianGuestRequest, report *DebianGuestReport) error {
	report.Verdict = RunVerdictFail
	identified, err := report.ask(ctx, session, debianIdentityChecks())
	if err != nil {
		return err
	}
	if !identified {
		return nil
	}
	for _, file := range []struct{ local, remote string }{
		{request.ze, debianGuestZe}, {request.testBinary, debianGuestTest},
	} {
		if err := session.send(ctx, file.local, file.remote); err != nil {
			return err
		}
	}
	moduleLoads, err := report.ask(ctx, session, debianModuleChecks())
	if err != nil {
		return err
	}
	testPasses, err := report.ask(ctx, session, []debianCheck{debianTestCheck(request.test)})
	if err != nil {
		return err
	}
	if moduleLoads && testPasses {
		report.Verdict = RunVerdictPass
	}
	return nil
}
