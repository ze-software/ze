// Design: docs/architecture/core-design.md -- the qemu area, as one command
// Detail: hugepages.go -- the proof this table reaches
// Detail: mplsboot.go -- the appliance MPLS boot proof
// Detail: containerboot.go -- the appliance container boot proof
// Detail: container_store.go -- the appliance container capped-storage proof
// Detail: hostname.go -- the appliance kernel host name proof
// Detail: crashcapture.go -- the two kernel crash-capture proofs
// Detail: vppdeferred.go -- live DPDK baseline and 0107/0108 counterfactual proofs
// Detail: run.go -- the host harness this table reaches
// Detail: install.go -- the four import-linked installer proofs
// Detail: install_storage_grow.go -- the appliance storage growth proof
//
// actions.go is the table. The dispatch, the listing, the help line and the two
// refusals are internal/le/le/action, which every ported area shares.
//
// THE AREA IS THE GATE-NAME FAMILY, not its former script directory.
// `ze-qemu-vpp-hugepages-test` begins ze-qemu-. leaction removes `ze-<area>-`
// and nothing else to derive each verb. This gate therefore cannot be a row of
// internal/le/test/integration unless it is typed as its own whole name. The qemu
// and deployment families remain separate because they own separate evidence
// concerns.
//
// Host-side and guest-side evidence actions share this native area and its
// explicit verbs.

package testqemu

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// The run and install actions share these keywords, and the code that reads an
// argument names the same constant the action declares.
const (
	keywordCommand  = "command"
	keywordKernel   = "kernel"
	keywordPackages = "packages"
	keywordTimeout  = "timeout"
	// keywordWithoutGo is the switch of `test qemu run` for a command that
	// compiles nothing (RunOptions.WithoutGo).
	keywordWithoutGo = "without-go"
)

// valueDuration is the value placeholder every timeout keyword shows in help.
const valueDuration = "duration"

// helpGuestTimeout is the help line of every timeout keyword a guest action
// declares.
const helpGuestTimeout = "how long the guest may run"

// zeMainPackage is the package path of the ze binary each build here compiles.
const zeMainPackage = "./cmd/ze"

// area is the name this command is typed as, and the prefix leaction removes
// from each gate name to derive its verb.
const area = "test qemu"

// doesRun is the vocabulary verb every suite name of this area performs.
const doesRun = "run"

// onlyKeyword types the population an in-VM run covers, so the name of that
// population never sits in an untyped positional slot (ai/rules/cli.md).
const onlyKeyword = "only"

// testKeyword names the one .ci a test qemu all run narrows to.
const testKeyword = "test"

// saveKeyword forwards the selected CI's complete output directory to its runner.
const saveKeyword = "save"

var actions = leaction.New(area,
	leaction.Action{Verb: "vpp-hugepages", Does: doesRun, Summary: "test boot-time hugepage reservation in QEMU", Why: "boot-time hugepage reservation, end to end: build an appliance carrying" +
		" image.hugepages, boot it, then assert `show host | kernel` and `show host |" +
		" memory` over the Ze CLI. Self-skips when qemu, sshpass, e2fsprogs or go" +
		" are absent; on Linux it needs membership of the kvm group" +
		" (`./le setup check` reports it as kvm-access)",
		Answer: runHugepagesHere},
	leaction.Action{Verb: "mpls-boot", Does: doesRun, Summary: "test the appliance boots with MPLS in use", Why: "the appliance starts with MPLS in use, end to end: build an appliance whose" +
		" seed adds `set fib kernel` and `set ldp`, boot it, then assert `show ldp neighbor`" +
		" answers over the Ze CLI, which a daemon the kernel capability gate refused cannot." +
		" Self-skips like vpp-hugepages",
		Answer: runMPLSBootHere},
	leaction.Action{Verb: "container-boot", Does: doesRun, Summary: "test the appliance exposes container runtime primitives", Why: "the appliance exposes the container runtime host primitives, end to end: build an" +
		" appliance whose seed adds a minimal container instance, boot it, then assert" +
		" `show doctor | json` reports a diagnostics array with no cgroup-unavailable," +
		" seal-copies-binary, or not-privileged container findings. Self-skips like vpp-hugepages",
		Answer: runContainerBootHere},
	leaction.Action{Verb: "container-store", Does: doesRun, Summary: "test appliance container storage quota enforcement", Why: "container writable-layer and volume project quotas, end to end: build an appliance" +
		" with a capped container pulling ze-containerprobe from an in-process host registry," +
		" verify caps-enforced, EDQUOT on writes past layer and volume caps," +
		" doctor-container-storage-full, clear container layer, and survival across reboot." +
		" Self-skips like vpp-hugepages",
		Answer: runContainerStoreHere},
	leaction.Action{Verb: "appliance-hostname", Does: doesRun, Summary: "test the appliance host name follows system host", Why: "the appliance's kernel host name follows `system host`, end to end: build an appliance whose" +
		" seed adds `set system host cpe-lab`, boot it, assert `show host` reports cpe-lab, upload the same" +
		" configuration with cpe-lab2 through the web UI and assert the name changes without a reboot, then boot an" +
		" appliance with `system host` unset and assert it keeps the image's own name. Self-skips like vpp-hugepages",
		Answer: runHostnameHere},
	leaction.Action{Verb: "crash-capture-panic-harvest", Does: doesRun, Summary: "test kernel crash capture survives a panic", Why: "kernel crash capture survives a panic, end to end:" +
		" build an appliance that reserves a crash region, boot it, inject an NMI the seed turns into a" +
		" kernel panic, and assert the next boot harvested a kernel artifact carrying the panic into" +
		" /perm/ze/crash. amd64 only; self-skips like vpp-hugepages",
		Answer: runCrashPanicHarvestHere},
	leaction.Action{Verb: "crash-capture-ota-unaffected", Does: doesRun, Summary: "test an OTA reboot with crash capture active", Why: "an OTA reboot still works with crash capture active:" +
		" build an appliance that reserves a crash region, boot it, ask gokrazy's update server for the" +
		" kexec reboot `gok update` ends with, and assert the next boot is armed again with no kernel" +
		" artifact. amd64 only; self-skips like vpp-hugepages",
		Answer: runCrashOTAUnaffectedHere},
	leaction.Action{
		Verb:    runVerb,
		Summary: "run one command in a QEMU guest sharing the tree",
		Why: "boot an Alpine Linux guest, share this checkout, install the requested" +
			" packages, and run one command over SSH. The host process owns the ISO" +
			" cache, QEMU lifecycle, bounded waits, and cleanup",
		// admitQEMURun holds the qemu-run slot and hands the guest a stand-in
		// parent. The row is heavy by its area (leroot.RegisterHeavy).
		AdmitsItself: true,
		Parameters:   runParameters,
		AnswerArgs:   runQEMUHere,
	},
	leaction.Action{
		Verb:    guestBinariesVerb,
		Does:    "build",
		Summary: "build the daemons a QEMU guest tests against",
		Why: "cross-build ze, ze-stripped, ze-stripped-flow, ze-upgrade, ze-fakefilter and ze-containerprobe for the guest" +
			" architecture into tmp/qemu/linux-<arch>/bin, through the one list a guest run" +
			" needs (PrepareGuest), and answer the ZE_BIN, ZE_STRIPPED_BIN and" +
			" ZE_STRIPPED_FLOW_BIN assignments a `test qemu all` command passes",
		Answer: runGuestBinariesHere,
	},
	leaction.Action{
		Verb:    oneCIVerb,
		Does:    doesRun,
		Summary: "run one .ci test inside Ze's QEMU guest",
		Why: "the host route for a .ci this host skips (option=needs-linux, or a caps= it does not hold):" +
			" cross-build the guest daemons as guest-binaries does, resolve the runtime kernel Ze's image boots," +
			" and boot the own-system carrier with harness, which runs `test qemu all test <path>` as root in the guest." +
			" Refuses, before any build, a path no guest suite walks or a file the checkout does not hold",
		Parameters: []leaction.Parameter{
			{Keyword: testKeyword, Kind: leaction.KindPath, Help: "the .ci test to run, under test/ or test/draft/", Value: "test/<dir>/<name>.ci", Requirement: leaction.Required},
		},
		AnswerArgs: runOneCIHere,
	},
	leaction.Action{
		Verb:    "installer",
		Does:    doesRun,
		Summary: "test the installer over HTTP in QEMU",
		Why:     "build the installer initrd and appliance image, install over HTTP, then prove the installed ZeFS power user over SSH",
		Answer:  runInstallHTTPHere,
	},
	leaction.Action{
		Verb:    "appliance-ota",
		Does:    doesRun,
		Summary: "test an appliance image update and recovery",
		Why:     "build two native-architecture named appliance images, upload the new root and boot files through ze appliance push, then verify the changed runtime, persistent configuration, login and previous root slot in QEMU",
		Answer:  runApplianceOTAHere,
	},
	leaction.Action{
		Verb:    "appliance-storage",
		Does:    doesRun,
		Summary: "test an appliance grows its persistent storage",
		Why:     "copy an appliance image to a larger disk and boot it, read the storage smaller than its disk from ze doctor and show host | storage, grow it with request system storage grow, then verify the sizes, the stored configuration and the state after a reboot",
		Answer:  runApplianceStorageHere,
	},
	leaction.Action{
		Verb:    "appliance-config",
		Does:    doesRun,
		Summary: "test native appliance SSH configuration publication",
		Why:     "build one native credentialed image, run the current host driver's appliance config-push with a private SSH agent and a disk-verified host pin, then check live publication, same-disk reboot retention and three refusal controls",
		Answer:  runApplianceConfigPushHere,
	},
	leaction.Action{
		Verb:    "installer-iso",
		Does:    doesRun,
		Summary: "test the installer ISO in QEMU",
		Why:     "build and boot the appliance installer ISO, prove its embedded image bytes, target, GPT layout, safe poweroff, and SSH login",
		Answer:  runInstallISOHere,
	},
	leaction.Action{
		Verb:    "installer-scenarios",
		Does:    doesRun,
		Summary: "test installer recovery and rescue policies",
		Why:     "prove installer panic recovery, boot-NIC pin and fallback, the three rescue-console policy branches, and the refusal to choose between two fixed disks",
		Answer:  runInstallScenariosHere,
	},
	leaction.Action{
		Verb:    "installer-ventoy",
		Does:    doesRun,
		Summary: "test the installer finds its ISO through Ventoy",
		Why:     "put the appliance ISO on a whole-disk FAT volume and prove the installer finds it through the Ventoy scan",
		Answer:  runInstallVentoyHere,
	},
	leaction.Action{
		Verb:    "vrrp-keepalived",
		Does:    doesRun,
		Summary: "test ze VRRP against keepalived in the guest",
		Why: "run ze VRRP against a real keepalived peer inside the guest, across every" +
			" scenario the lab declares",
		Parameters: []leaction.Parameter{
			// The placeholder is derived from vrrpScenarioNames, the same list
			// the run itself selects from. Spelled out here it went stale the
			// day a fourth scenario was added, and the new one was then
			// undiscoverable from `./le test qemu`.
			{Keyword: "scenarios", Kind: leaction.KindList, Help: "the VRRP scenarios to run; every scenario when absent", Value: "scenario", Values: vrrpScenarioNames,
				ValueHelp: vrrpScenarioHelp, Requirement: leaction.Optional},
		},
		AnswerArgs: runVRRPHere,
	},
	leaction.Action{
		Verb:    "ipsec-mobike",
		Does:    doesRun,
		Summary: "test MOBIKE movement in a QEMU guest",
		Why: "target-build Ze and the native runner, boot the supplied runtime kernel," +
			" and prove both MOBIKE movement scenarios against Alpine strongSwan without Docker",
		Parameters: []leaction.Parameter{
			{Keyword: keywordKernel, Kind: leaction.KindPath, Help: "the runtime kernel image (vmlinuz) to boot", Value: "vmlinuz-path", Requirement: leaction.Required},
			{Keyword: keywordTimeout, Kind: leaction.KindDuration, Help: helpGuestTimeout, Value: valueDuration, Requirement: leaction.Optional},
		},
		AnswerArgs: runIPsecMOBIKEHere,
	},
	leaction.Action{
		Verb:    "vpn-kernel",
		Does:    doesRun,
		Summary: "prove five ESP transforms and WireGuard on Ze's guest kernel",
		Why: "boot Ze's native docker-host image, check its emitted kernel config, disable module loading" +
			" in the disposable guest and remove its modprobe helper before testing five negotiated ESP" +
			" transforms against strongSwan and a WireGuard handshake with received ping traffic",
		Parameters: []leaction.Parameter{
			{Keyword: keywordTimeout, Kind: leaction.KindDuration, Help: helpGuestTimeout, Value: valueDuration, Requirement: leaction.Optional},
		},
		AnswerArgs: runVPNKernelHere,
	},
	leaction.Action{
		Verb:    dockerLabVerb,
		Does:    doesRun,
		Summary: "run a Docker lab or an own-system command on Ze's image",
		Why: "boot Ze's docker-host image under HVF or KVM; command mode also permits TCG for correctness tests. With command," +
			" require an explicit matching runtime kernel and run as the host owner's UID without Docker." +
			" Otherwise require hardware acceleration, forward the guest's Docker socket, run the host Docker kernel check," +
			" then `le <lab>` through DOCKER_HOST under env when given. With no lab stop after the check." +
			" `harness` runs a command the way `test qemu all` needs it: the guest le built, the checkout at /workspace, as root." +
			" A Ctrl-C reaches the command's own teardown before the VM stops",
		Parameters: dockerLabParameters,
		AnswerArgs: runDockerLabHere,
	},
	leaction.Action{
		Verb:    debianGuestVerb,
		Does:    doesRun,
		Summary: "test Ze's module loading on Debian 13's own kernel",
		Why: "boot Debian 13 with Debian's v6.12 kernel, the one guest that does not run Ze's, and answer two questions:" +
			" does ze find the VRF driver absent, load it with `ze kernel module load` and then find it present, and does" +
			" the named test, of one of these packages, pass there: " + strings.Join(debianTestPackages, ", ") +
			". The image is pinned by SHA-512 and cached under ~/.cache/ze/debian-image." +
			" Another kernel, a skipped test and a name that selects no test are failures",
		// admitQEMURun holds the qemu-run slot, as for the run action above.
		AdmitsItself: true,
		Parameters:   debianGuestParameters,
		AnswerArgs:   runDebianGuestHere,
	},
	leaction.Action{
		Verb:    vppUnitVerb,
		Does:    doesRun,
		Summary: "prove ze-vpp@.service systemd/polkit setup in QEMU guests",
		Why: "boot Ubuntu 24.04 and Debian 13 systemd guests, install the cached VPP bundle and first-form ze-vpp@.service/polkit/tmpfiles.d setup, " +
			"and prove polkit template control, capabilities, 2 MB hugepages, start record, /dev/shm coexistence, ReadWritePaths pre-step, and reboot survival of /dev/vhost-net ACL",
		AdmitsItself: true,
		Parameters:   vppUnitParameters,
		AnswerArgs:   runVPPUnitHere,
	},
	leaction.Action{
		Verb:    vppBundleVerb,
		Does:    doesRun,
		Summary: "boot Ze's appliance image with VPP bundle in QEMU",
		Why: "prepare Ze's gokrazy appliance image with the cached VPP bundle placed at /usr/lib/ze/vpp, measure root squashfs size against 500 MiB, " +
			"and boot twice in QEMU (host/max and portable baseline CPU) to prove /etc/machine-id, /LINUX-NOTICE, /usr/lib/ze/vpp, /run/ze-vpp, /var/log/ze-vpp, and bundled VPP execution",
		AdmitsItself: true,
		Parameters:   vppBundleParameters,
		AnswerArgs:   runVPPBundleHere,
	},
	leaction.Action{
		Verb:         vppDeferredVerb,
		Does:         doesRun,
		Summary:      "prove VPP DPDK baseline and 0107/0108 counterfactuals",
		Why:          "run non-loopback DPDK hugepage packet forwarding in a Linux QEMU guest and execute live RED-vs-GREEN counterfactual proofs for VPP patches 0107 (host_mtu=1500) and 0108 (linux-nl resync retention)",
		AdmitsItself: true,
		Parameters:   vppDeferredParameters,
		AnswerArgs:   runVPPDeferredHere,
	},
	leaction.Action{
		Verb:    "pppoe-accel",
		Does:    doesRun,
		Summary: "test the PPPoE client against accel-ppp in netns",
		Why:     "run ze's PPPoE client against accel-ppp inside paired network namespaces",
		Answer:  runPPPoEAccelHere,
	},
	leaction.Action{
		Verb:    "netns",
		Does:    doesRun,
		Summary: "run functional subsets through the netns launcher",
		Why: "run the selected functional subsets through the credential-dropped network" +
			" namespace launcher and prove the guest root nftables state is unchanged",
		Parameters: []leaction.Parameter{
			{Keyword: "suites", Kind: leaction.KindList, Help: "the functional subsets to run", Value: "suite", Values: netnsSuiteNames, ValueHelp: netnsSuiteHelp, Requirement: leaction.Optional},
		},
		AnswerArgs: runNetnsHere,
	},
	leaction.Action{
		Verb:    netnsPPPoE,
		Does:    doesRun,
		Summary: "run the PPPoE subset on ze's runtime kernel",
		Why: "run the PPPoE functional subset through the same guest network-namespace" +
			" engine, on ze's runtime kernel",
		Answer: runPPPoENetnsHere,
	},
	leaction.Action{
		// This action runs inside the VM. Its caller is the command value passed
		// to the host qemu run action.
		Verb:    "all",
		Summary: "run the whole test suite inside the QEMU VM",
		Why: "the whole ze test suite, inside the QEMU Linux VM: every functional suite at a" +
			" VM-appropriate concurrency, the unit pass, and the integration-tagged tests." +
			" Refuses to start outside the guest, or with a suite list that has a hole in it." +
			" `only needs-linux` narrows the functional suites to the .ci tests marked" +
			" option=needs-linux, which is the tight loop for a change to a Linux-only path." +
			" `test <path>` runs that one .ci through the suite that walks its directory, and nothing else;" +
			" a draft, test/draft/<dir>/<name>.ci, runs through the same suite with --draft." +
			" Add save <directory> to retain complete logs from one ordinary selected CI." +
			" Add stress <iterations> for 1..1000 counted repetitions, and stress-parallel <workers> for 1..4 workers (default 1)",
		Parameters: []leaction.Parameter{
			{Keyword: onlyKeyword, Kind: leaction.KindEnum, Help: "run only the tests that need Linux", Value: "selection", Values: []string{linuxOnlySelection},
				ValueHelp: map[string]string{
					linuxOnlySelection: "only the .ci tests marked option=needs-linux",
				},
				Requirement: leaction.Optional},
			{Keyword: testKeyword, Kind: leaction.KindPath, Help: "one .ci test to run, under test/ or test/draft/", Value: "test/<dir>/<name>.ci", Requirement: leaction.Optional},
			{Keyword: saveKeyword, Kind: leaction.KindPath, Help: "save complete logs for one ordinary selected CI", Value: "directory", Requirement: leaction.Optional},
			{Keyword: stressKeyword, Kind: leaction.KindUint, Help: "repeat the selected .ci 1..1000 times under load", Value: "iterations", Requirement: leaction.Optional},
			{Keyword: stressParallelKeyword, Kind: leaction.KindUint, Help: "selected stress workers, 1..4; default 1", Value: "workers", Requirement: leaction.Optional},
		},
		AnswerArgs: runAllTestsHere,
	},
	stressAction(),
)

// Actions answers the command surface as data, so the listing, the Subs line
// help renders, and the test that checks them all read one table.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le test qemu` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }

// runHugepagesHere proves the reservation over the checkout this command was
// run in.
func runHugepagesHere() (any, int) {
	ctx, stop := guestContext()
	defer stop()
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return runHugepages(ctx, newHugepages(root))
}

// runHugepages answers the proof over one run.
//
// A step that the run cannot perform is an error. It answers 1 with no verdict.
// A SKIP answers 0. This is the self-skip contract that the functional suite and
// CI both rely on. A machine without QEMU has not disproved anything.
func runHugepages(ctx context.Context, run *Hugepages) (any, int) {
	report, err := run.Run(ctx)
	err = errors.Join(err, ctx.Err())
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	if report.Verdict == VerdictFail || report.Verdict == VerdictUnspecified {
		return report, 1
	}
	return report, 0
}

// runMPLSBootHere proves the appliance starts with MPLS in use, over the
// checkout this command was run in.
func runMPLSBootHere() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	report, err := newMPLSBoot(root).Run()
	if err != nil {
		leaction.ReportError(err)
		return report, 1
	}
	if report.Verdict == VerdictFail || report.Verdict == VerdictUnspecified {
		return report, 1
	}
	return report, 0
}

// runContainerBootHere proves the appliance exposes healthy container runtime
// primitives, over the checkout this command was run in.
func runContainerBootHere() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	report, err := newContainerBoot(root).Run()
	if err != nil {
		leaction.ReportError(err)
		return report, 1
	}
	if report.Verdict == VerdictFail {
		return report, 1
	}
	if report.Verdict == VerdictUnspecified {
		return report, 1
	}
	return report, 0
}

// runContainerStoreHere proves appliance container storage caps end to end,
// over the checkout this command was run in.
func runContainerStoreHere() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot locate the repository root for the container-store proof",
			"the proof builds the host binary and probe from the checkout",
			"cd <ze-checkout> && ./le test qemu container-store"))
		return nil, 1
	}
	report, err := newContainerStore(root).Run()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"the container-store QEMU proof did not finish",
			"the image build, probe registry, or QEMU boot encountered an unexpected error",
			"./le test qemu container-store"))
		return report, 1
	}
	if report.Verdict == VerdictFail {
		return report, 1
	}
	if report.Verdict == VerdictUnspecified {
		return report, 1
	}
	return report, 0
}

// runHostnameHere proves the appliance's kernel host name follows system host,
// over the checkout this command was run in.
func runHostnameHere() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	report, err := newHostname(root).Run()
	if err != nil {
		leaction.ReportError(err)
		return report, 1
	}
	if report.Verdict == VerdictFail || report.Verdict == VerdictUnspecified {
		return report, 1
	}
	return report, 0
}

// runCrashPanicHarvestHere proves a kernel panic is harvested on the next
// boot, over the checkout this command was run in.
func runCrashPanicHarvestHere() (any, int) { return runCrashCaptureHere(CrashLabPanicHarvest) }

// runCrashOTAUnaffectedHere proves an OTA reboot still works with crash capture
// active, over the checkout this command was run in.
func runCrashOTAUnaffectedHere() (any, int) { return runCrashCaptureHere(CrashLabOTAUnaffected) }

// runCrashCaptureHere runs one crash-capture proof over the checkout this
// command was run in.
func runCrashCaptureHere(lab crashLab) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	report, err := newCrashCapture(root, lab).Run()
	if err != nil {
		leaction.ReportError(err)
		return report, 1
	}
	if report.Verdict == VerdictFail || report.Verdict == VerdictUnspecified {
		return report, 1
	}
	return report, 0
}

// runParameters are the keywords `test qemu run` takes. The action declares
// them, and runArgv spells a parsed line back from the same list, so the run a
// claimed slot re-executes is the run that was typed (run_admit.go).
var runParameters = []leaction.Parameter{
	// A run needs command or keep-alive, and parseRunArguments is
	// what refuses one carrying neither. The keyword is optional
	// because the switch beside it can answer for it.
	{Keyword: keywordCommand, Kind: leaction.KindString, Help: "the shell command to run in the guest", Value: "command", Requirement: leaction.Optional},
	{Keyword: keywordPackages, Kind: leaction.KindString, Help: "Alpine packages to install first, separated by spaces", Value: "space-separated-packages", Requirement: leaction.Optional},
	{Keyword: keywordTimeout, Kind: leaction.KindDuration, Help: helpGuestTimeout, Value: valueDuration, Requirement: leaction.Optional},
	{Keyword: keywordKernel, Kind: leaction.KindPath, Help: "the kernel image to boot instead of the default", Value: "path", Requirement: leaction.Optional},
	{Keyword: "keep-alive", Kind: leaction.KindSwitch, Help: "leave the guest running after the command"},
	{Keyword: keywordWithoutGo, Kind: leaction.KindSwitch, Help: "install no Go in the guest: the command compiles nothing"},
}

// dockerLabParameters are the keywords `test qemu docker-lab` takes. The action
// declares them, and dockerLabArgv spells a parsed line back from the same list.
var dockerLabParameters = []leaction.Parameter{
	{Keyword: keywordLab, Kind: leaction.KindWords, Help: "the le command line of the Docker lab to run in the guest", Value: "le-words", Requirement: leaction.Optional},
	{Keyword: keywordEnv, Kind: leaction.KindString, Help: "NAME=value pairs the lab runs with", Value: "NAME=value ...", Requirement: leaction.Optional},
	{Keyword: keywordCommand, Kind: leaction.KindString, Help: "one guest shell command; root with harness or root; no lab", Value: "shell-command", Requirement: leaction.Optional},
	{Keyword: keywordKernel, Kind: leaction.KindPath, Help: "matching runtime vmlinuz; only with command", Value: "vmlinuz-path", Requirement: leaction.Optional},
	{Keyword: KeywordHarness, Kind: leaction.KindSwitch, Help: "run command as root with the guest le at /workspace"},
	{Keyword: KeywordRoot, Kind: leaction.KindSwitch, Help: "run command as root, with no guest le or /workspace"},
	{Keyword: KeywordGuestLe, Kind: leaction.KindPath, Help: "a prebuilt guest le in the checkout; only with harness", Value: "checkout-path", Requirement: leaction.Optional},
	{Keyword: KeywordImage, Kind: leaction.KindPath, Help: "a prebuilt docker-host image; only with command", Value: "image-path", Requirement: leaction.Optional},
	{Keyword: keywordTimeout, Kind: leaction.KindDuration, Help: helpGuestTimeout, Value: valueDuration, Requirement: leaction.Optional},
}

// runQEMUHere admits the run on the host, then runs the host harness over this
// checkout inside that slot (admitQEMURun, run_admit.go).
func runQEMUHere(args leaction.Arguments) (any, int) {
	options, err := parseRunArguments(args)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	// One root owns admission, the guest build and the VM. Establish it before
	// any of those phases, including a wait behind another host job.
	ctx, cancel := context.WithCancel(context.Background())
	signals := make(chan os.Signal, 1)
	received := make(chan os.Signal, 1)
	done := make(chan struct{})
	// SIGHUP too: a closed terminal stops the run the same way (guestContext).
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer func() {
		signal.Stop(signals)
		cancel()
		<-done
	}()
	go func() {
		defer close(done)
		select {
		case caught := <-signals:
			received <- caught
			cancel()
		case <-ctx.Done():
		}
	}()

	report, code := admitQEMURun(ctx, root, runArgv(args), func() (any, int) {
		return runQEMUInSlot(ctx, root, options)
	})
	select {
	case caught := <-received:
		return nil, signalExitCode(caught)
	default:
		return report, code
	}
}

// runQEMUInSlot runs the host harness over this checkout under the caller's
// invocation root. The caller holds the job slot or runs inside its parent's.
func runQEMUInSlot(ctx context.Context, root string, options RunOptions) (any, int) {
	// The guest runs every harness command as `le test <name>` from this
	// build, so the harness it runs is the harness of this checkout.
	if err := buildGuestLe(ctx, root, GuestArch()); err != nil {
		leaction.ReportError(err)
		return nil, 1
	}

	report, runErr := NewRun(root, options).Execute(ctx)
	if runErr != nil {
		leaction.ReportError(opererr.Wrap(runErr,
			"the QEMU guest run did not finish",
			"the guest harness or VM execution returned an error",
			"./le test qemu run"))
		return nil, 1
	}
	return &report, runExitCode(&report)
}

func runInstallHTTPHere() (any, int)      { return runInstallerHere(InstallKindHTTP) }
func runInstallISOHere() (any, int)       { return runInstallerHere(InstallKindISO) }
func runInstallScenariosHere() (any, int) { return runInstallerHere(InstallKindScenarios) }
func runInstallVentoyHere() (any, int)    { return runInstallerHere(InstallKindVentoy) }

func runApplianceOTAHere() (any, int) {
	options, err := DefaultInstallOptions(InstallKindHTTP)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot configure the appliance OTA proof",
			"a ZE_INSTALL setting is invalid; correct the named setting before retrying the two-image update proof",
			"./le test qemu appliance-ota"))
		return nil, 1
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot find the Ze checkout for the appliance OTA proof",
			"the proof builds its images from the source checkout; set ZE_REPO_ROOT to that checkout before retrying",
			"ZE_REPO_ROOT=/path/to/ze ./le test qemu appliance-ota"))
		return nil, 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	report, err := NewInstaller(root, options).executeApplianceOTA(ctx)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"the appliance OTA proof did not finish",
			"the image build, update or recovery checks failed; correct the reported phase failure, then rerun while retaining the guest disk and serial log for diagnosis",
			"ZE_INSTALL_KEEP=1 ./le test qemu appliance-ota"))
		return &report, 1
	}
	return &report, installExitCode(&report)
}

func runApplianceConfigPushHere() (any, int) {
	options, err := DefaultInstallOptions(InstallKindHTTP)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot configure the native appliance configuration proof",
			"a ZE_INSTALL setting is invalid; correct that setting before retrying the SSH configuration proof",
			"./le test qemu appliance-config"))
		return nil, 1
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot find the Ze checkout for the native appliance configuration proof",
			"the proof builds its image and host driver from the checkout; set ZE_REPO_ROOT before retrying",
			"ZE_REPO_ROOT=/path/to/ze ./le test qemu appliance-config"))
		return nil, 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	report, err := NewInstaller(root, options).executeApplianceConfigPush(ctx)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"the native appliance configuration proof did not finish",
			"the image, SSH publication, persistence or refusal phase failed; correct the reported cause, then retain the owned disk and serial logs on the next run",
			"ZE_INSTALL_KEEP=1 ./le test qemu appliance-config"))
		return &report, 1
	}
	return &report, installExitCode(&report)
}

func runInstallerHere(kind InstallKind) (any, int) {
	options, err := DefaultInstallOptions(kind)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot configure the installer proof",
			"a ZE_INSTALL setting is invalid; correct the named setting before retrying",
			"./le test qemu installer"))
		return nil, 1
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"cannot locate the repository root",
			"the installer proof needs the checkout root to locate its inputs and build paths",
			"cd <ze-checkout> && ./le test qemu installer"))
		return nil, 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	report, err := NewInstaller(root, options).Execute(ctx)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"the installer proof did not finish",
			"the installer run failed; correct the reported cause and rerun with the work files retained to inspect logs",
			"ZE_INSTALL_KEEP=1 ./le test qemu installer"))
		return &report, 1
	}
	return &report, installExitCode(&report)
}

func installExitCode(report *InstallReport) int {
	if report.Verdict == InstallVerdictPass || report.Verdict == InstallVerdictSkip {
		return 0
	}
	return 1
}

func runExitCode(report *RunReport) int {
	if report.Verdict == RunVerdictPass {
		return 0
	}
	if report.ProofFailure != "" {
		return 1
	}
	if report.GuestExitCode == 0 {
		return 1
	}
	return report.GuestExitCode
}

func signalExitCode(caught os.Signal) int {
	signalNumber, ok := caught.(syscall.Signal)
	if !ok {
		return 1
	}
	return 128 + int(signalNumber)
}

// runAllTestsHere runs every phase inside the guest this command was started in.
//
// It takes no checkout argument, and it does not consult lepath.Root(). The
// guest mounts the repository at one known path. If a run used a checkout from
// another location, it would use the host's tree with the guest's assumptions.
// The mount is the precondition, and the refusal names it.
//
// `only` selects the population the functional suites run over. The one
// population a caller can name is needs-linux, and any other word is refused:
// a value this action cannot honor would otherwise run the whole suite while
// the caller believed it had narrowed it.
func runAllTestsHere(args leaction.Arguments) (any, int) {
	run := newAllTests()
	if args.Has(onlyKeyword) {
		selection := args.One(onlyKeyword)
		if selection != linuxOnlySelection {
			var tb textbuf.Buffer
			leaction.ReportError(errors.New(tb.Str("qemu all only takes ").
				Str(linuxOnlySelection).Str(", got ").Quoted(selection).
				Str(" -- needs-linux runs the .ci tests marked option=needs-linux and no others").String()))
			return nil, 2
		}
		run.LinuxOnly = true
	}

	run.Test = args.One(testKeyword)
	run.SaveDir = args.One(saveKeyword)
	stress, selected, err := selectedStressOf(args)
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	if selected {
		run.Stress = stress
	}

	report, code := run.Execute()
	if len(report.Phases) == 0 {
		// The run never started. Its refusal is already on stderr. A report with
		// no phases does not answer "what did the VM prove". `| json` would put
		// an empty document beside a non-zero code.
		return nil, code
	}
	return report, code
}
