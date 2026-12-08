// Design: docs/architecture/testing/interop.md -- the Docker host kernel check
// Related: register.go -- registers this area, a member of the `setup` namespace
// Related: ../../../interoplab/kernelcheck.go -- DockerKernel, the check `check` runs
// Related: ../../../test/qemu/dockerlab.go -- the macOS route, which runs `check` in the guest, and BuildLinuxZe, the ze `check` probes with
// Related: ../../../test/deployment/gokrazyimage.go -- RuntimeKernelCacheDir, the kernel `install` places
// Related: hostdeps.go -- what the host relies on its kernel for, which `install` refuses a kernel lacking
//
// dockerkernel.go is `le setup docker kernel`: the Docker daemon's kernel must
// carry every feature Ze enrolls (owner D-4). `check` asks the daemon in hand.
// `install` puts Ze's runtime kernel on a Linux Docker host and makes it GRUB's
// default, through sudo, one stated step at a time, and never reboots (D-6). It
// runs no root step until the operator confirms the release by name, and it
// installs only a release carrying the CONFIG_LOCALVERSION suffix the runtime
// kernel config declares, so a reinstall replaces Ze's own tree and nothing
// else. On
// macOS the labs run inside the Ze-kernel QEMU guest instead, so `install`
// refuses there and names that route.

package dockerkernel

import (
	"context"
	"debug/elf"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	buildhostdriver "github.com/ze-software/ze/internal/le/build/hostdriver"
	"github.com/ze-software/ze/internal/le/interoplab"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	testdeployment "github.com/ze-software/ze/internal/le/test/deployment"
	testqemu "github.com/ze-software/ze/internal/le/test/qemu"
)

// dockerKernelArea is the name this area is typed as.
const dockerKernelArea = "setup docker kernel"

const (
	dockerKernelCheckVerb   = "check"
	dockerKernelInstallVerb = "install"
	dockerKernelZeKeyword   = "ze"
	// dockerKernelConfirmKeyword takes the release the operator is about to
	// install. Passwordless sudo asks nothing, so this is the one question
	// every root step waits on.
	dockerKernelConfirmKeyword = "confirm"
	// dockerKernelBuilderKeyword takes the backend (docker or qemu) the cached
	// kernel was built with. The backend is part of the cache key, and without
	// it ze-host names the entry a build here would fill: docker's whenever the
	// docker binary is on PATH.
	dockerKernelBuilderKeyword = "builder"
	// dockerKernelCheckTimeout bounds the release query and the probe
	// container, whose own bound is two minutes.
	dockerKernelCheckTimeout = 3 * time.Minute
	grubConfigPath           = "/boot/grub/grub.cfg"
	grubDefaultsPath         = "/etc/default/grub"
)

var dockerKernelActions = leaction.New(dockerKernelArea,
	leaction.Action{
		Verb:    dockerKernelCheckVerb,
		Summary: "check the Docker kernel carries every Ze feature",
		Why: "ask the Docker daemon in hand whether its kernel carries every feature Ze enrolls," +
			" probing with the linux ze at `ze`, or without `ze` with the one it cross-builds for the" +
			" daemon's architecture at tmp/qemu/linux-<arch>/ze; exits 1 naming each missing feature",
		Parameters: []leaction.Parameter{
			{Keyword: dockerKernelZeKeyword, Kind: leaction.KindPath, Help: "the linux-ze checkout whose feature list is read", Value: "linux-ze-path", Requirement: leaction.Optional},
		},
		AnswerArgs: runDockerKernelCheck,
	},
	leaction.Action{
		Verb:    dockerKernelInstallVerb,
		Heavy:   true,
		Writes:  true,
		Summary: "install Ze's runtime kernel on this Linux host",
		Why: "Linux only: install Ze's cached runtime kernel for this host's architecture under /boot" +
			" and /lib/modules, rebuild the initramfs and the GRUB menu, and make it GRUB's saved" +
			" default by title. `builder <docker|qemu>` names the backend the kernel was built with, which" +
			" the cache entry is keyed by (default: docker when the docker binary is on PATH, else qemu)." +
			" Without `confirm <release>` it prints the steps and runs none; every step" +
			" runs through sudo and is printed first; it never reboots. " +
			"On macOS the labs run on the `ze` Colima profile, booted on Ze's kernel: ./le setup docker host start",
		Parameters: []leaction.Parameter{
			{Keyword: dockerKernelBuilderKeyword, Kind: leaction.KindString, Help: "the build backend that resolves the cached kernel", Value: "backend", Requirement: leaction.Optional},
			{Keyword: dockerKernelConfirmKeyword, Kind: leaction.KindString, Help: "the kernel release this install places, typed to confirm it", Value: "release", Requirement: leaction.Optional},
		},
		AnswerArgs: runDockerKernelInstall,
	},
	leaction.Action{
		Verb:    dockerKernelAppArmorVerb,
		Heavy:   true,
		Does:    "install",
		Writes:  true,
		Summary: "install and load Ze's AppArmor lab profile",
		Why: "Linux only: install and load a Ze AppArmor profile, which a lab container runs under on a daemon" +
			" applying AppArmor where docker-default denies what it does (" + kernelcap.ProbeAppArmorProfileName +
			" for the Docker kernel check's probe). Without `confirm <profile>` naming a registered profile it" +
			" prints every profile's steps and runs none; every step runs through sudo and is printed first",
		Parameters: []leaction.Parameter{
			{Keyword: dockerKernelConfirmKeyword, Kind: leaction.KindString, Help: "the AppArmor profile this install loads, typed to confirm it", Value: "profile", Requirement: leaction.Optional},
		},
		AnswerArgs: runDockerKernelAppArmor,
	},
)

// DockerKernelActions answers the area's command surface as data.
func DockerKernelActions() leaction.List { return dockerKernelActions.Actions() }

// DockerKernelSubs is the one-line hint help renders under the command.
func DockerKernelSubs() string { return dockerKernelActions.Subs() }

// DockerKernelAnswer is the `le setup docker kernel` command.
func DockerKernelAnswer(args []string) (any, int) { return dockerKernelActions.Answer(args) }

// runDockerKernelCheck runs the one Docker kernel check every Docker run that
// runs Ze makes, against the daemon this process reaches, probing with a linux
// ze for that daemon's architecture.
//
// SIGINT and SIGTERM cancel the check's root, so a Ctrl-C ends its docker
// clients: each heads a process group of its own and never sees the signal
// (interoplab.systemProcessRunner).
func runDockerKernelCheck(args leaction.Arguments) (any, int) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return dockerKernelCheck(ctx, interoplab.NewDocker(), args.One(dockerKernelZeKeyword))
}

// dockerKernelCheck is the check under the verb's root ctx, against docker,
// probing with the ze named, or with one built for the daemon when named is
// empty.
func dockerKernelCheck(ctx context.Context, docker *interoplab.Docker, named string) (any, int) {
	ze, err := dockerKernelCheckZe(ctx, docker, named)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}

	ctx, cancel := context.WithTimeout(ctx, dockerKernelCheckTimeout)
	defer cancel()

	if err := interoplab.DockerKernel(ze)(ctx, docker); err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return map[string]string{"verdict": "pass", "ze": ze}, 0
}

// dockerKernelCheckZe asks the daemon its architecture, then answers the ze to
// mount. The build runs outside the check's own bound, because a cold
// cross-compile can outlast it.
//
// The build takes the verb's root ctx itself, not the probe's bounded one.
func dockerKernelCheckZe(ctx context.Context, docker *interoplab.Docker, named string) (string, error) {
	probe, cancel := context.WithTimeout(ctx, dockerKernelCheckTimeout)
	defer cancel()

	goarch, err := docker.ServerArchitecture(probe)
	if err != nil {
		return "", err
	}
	return dockerKernelProbeZe(named, goarch, func(goarch string) (string, error) {
		return buildLinuxZe(ctx, goarch)
	})
}

// buildLinuxZe is the producer docker-lab uses, bound to this checkout, under
// the verb's root ctx.
func buildLinuxZe(ctx context.Context, goarch string) (string, error) {
	root, err := lepath.Root()
	if err != nil {
		return "", err
	}
	return linuxZe(ctx, root, goarch)
}

// linuxZe is testqemu.BuildLinuxZe, a variable so a test can see the ctx the
// check builds under without cross-compiling a ze.
var linuxZe = testqemu.BuildLinuxZe

// dockerKernelProbeZe answers the ze the probe container mounts: named when the
// operator gave one, else what build writes for goarch. Either way the file must
// be a linux executable for goarch, because the container runs it on the
// daemon's kernel and anything else answers only exit 127 or "exec format
// error" (owner's Linux run, 2026-10-10: the checkout itself was mounted).
func dockerKernelProbeZe(named, goarch string, build func(goarch string) (string, error)) (string, error) {
	ze := named
	if ze == "" {
		built, err := build(goarch)
		if err != nil {
			return "", err
		}
		ze = built
	}
	absolute, err := filepath.Abs(ze)
	if err != nil {
		return "", err
	}
	if err := linuxExecutableFor(absolute, goarch); err != nil {
		var refusal textbuf.Buffer
		return "", errors.New(refusal.Str("the Docker kernel check mounts ").Str(absolute).
			Str(" as the ze it probes with, and ").Err(err).
			Str("; omit `ze` and the check builds ").Str(testqemu.GuestZeRel(goarch)).
			Str(" for the daemon's ").Str(goarch).String())
	}
	return absolute, nil
}

// GOARCH names this package spells in more than one file; every other
// elfMachines key appears once.
const (
	goarchAMD64 = "amd64"
	goarchARM64 = "arm64"
)

// installBinary is coreutils install(1), which places each boot file with its
// mode in one step. It is not the `install` verb of this action.
const installBinary = "install"

// sudoBin is the route to root every install step takes. Each step runs
// through it on its own, so the operator sees one root command at a time.
const sudoBin = "sudo"

// osLinux is the one platform either root action runs on, spelled the way
// runtime.GOOS does.
const osLinux = "linux"

// elfMachines maps the GOARCH a Docker daemon reports to the ELF machine a Go
// build for it carries. An architecture missing here is refused by name, never
// passed unchecked.
var elfMachines = map[string]elf.Machine{
	"386":       elf.EM_386,
	goarchAMD64: elf.EM_X86_64,
	"arm":       elf.EM_ARM,
	goarchARM64: elf.EM_AARCH64,
	"loong64":   elf.EM_LOONGARCH,
	"ppc64le":   elf.EM_PPC64,
	"riscv64":   elf.EM_RISCV,
	"s390x":     elf.EM_S390,
}

// linuxExecutableFor answers why path is not an ELF executable for goarch, or
// nil when it is one.
func linuxExecutableFor(path, goarch string) error {
	want, known := elfMachines[goarch]
	if !known {
		var unknown textbuf.Buffer
		return errors.New(unknown.Str("the daemon's architecture ").Str(goarch).
			Str(" has no ELF machine this check knows").String())
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("it is a directory, not a program")
	}
	file, err := elf.Open(path)
	if err != nil {
		var unread textbuf.Buffer
		return errors.New(unread.Str("it is not an ELF executable (").Err(err).Str(")").String())
	}
	defer file.Close() //nolint:errcheck // read-only; nothing to flush

	if file.Machine == want {
		return nil
	}
	var other textbuf.Buffer
	return errors.New(other.Str("it is built for ").Str(file.Machine.String()).Str(", not the daemon's ").
		Str(goarch).Str(" (").Str(want.String()).Str(")").String())
}

// installStep is one root step of the install, with the reason printed before
// it runs.
type installStep struct {
	Why  string
	Argv []string
}

// installKernel is the installer body, replaceable only by an isolated fixture
// process that exercises the real signal entry without changing the host.
var installKernel = dockerKernelInstall

// runDockerKernelInstall refuses off Linux, without GRUB_DEFAULT=saved, for a
// cache entry whose release is not the pinned kernel.version with Ze's suffix,
// for a kernel lacking what this host relies on (hostdeps.go), and without the
// release confirmed, before any step; then it places the kernel, rebuilds the
// boot files, and selects the new GRUB entry by title. The reboot is the
// operator's.
//
// SIGINT and SIGTERM cancel the install's root. The ze-host compile behind the
// cache query heads a process group of its own (buildcompile.BuildHost), so
// the root's cancel is the only stop it gets; a root step still running is
// sent SIGTERM, which sudo relays, and no later step starts.
// The entry MUST release its root on every return; the first signal restores
// default handling before cancellation can enter a wedged sudo wait.
func runDockerKernelInstall(args leaction.Arguments) (any, int) {
	ctx, stop := installSignalContext()
	defer stop()

	return installKernel(ctx, args)
}

// installSignalContext owns one signal worker. The caller MUST call the returned
// release to unregister signals, cancel the root and join that worker.
func installSignalContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go cancelInstallOnSignal(ctx, signals, cancel, done)
	return ctx, func() {
		signal.Stop(signals)
		cancel()
		<-done
	}
}

// cancelInstallOnSignal retires interception before waking command cancellation:
// a second interrupt must retain its default action even if sudo ignores TERM.
func cancelInstallOnSignal(ctx context.Context, signals chan os.Signal, cancel context.CancelFunc, done chan<- struct{}) {
	defer close(done)
	select {
	case <-signals:
		signal.Stop(signals)
		cancel()
	case <-ctx.Done():
	}
}

// dockerKernelInstall is the install under the verb's root ctx, on this host.
func dockerKernelInstall(ctx context.Context, args leaction.Arguments) (any, int) {
	return dockerKernelInstallOn(ctx, args, runtime.GOOS, "/")
}

// dockerKernelInstallOn is the install for a host of goos whose own files sit
// under hostRoot ("/" outside tests). hostRoot is where the refusals before
// the first step read the host: GRUB's defaults, and what the host relies on
// its kernel for (cachedKernelServesHost). The root steps and the GRUB menu
// read name the real host's paths whatever hostRoot is, so a test that reaches
// them MUST stand its own `sudo` at the head of PATH.
func dockerKernelInstallOn(ctx context.Context, args leaction.Arguments, goos, hostRoot string) (any, int) {
	if err := dockerKernelInstallPlatform(goos); err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	defaults, err := os.ReadFile(filepath.Join(hostRoot, grubDefaultsPath)) //nolint:gosec // GRUB's defaults under the host root
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	if err := grubDefaultSaved(string(defaults)); err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	builder := args.One(dockerKernelBuilderKeyword)
	cache, err := installCache(ctx, root, builder)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	version, err := testdeployment.PinnedKernelVersion(root)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	release, err := cachedKernelRelease(cache, version, builder)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	if err := cachedKernelServesHost(cache, release, hostRoot, builder); err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	steps := dockerKernelInstallSteps(cache, release)
	if err := installConfirmed(args, release); err != nil {
		if planErr := printInstallPlan(steps); planErr != nil {
			leaction.ReportError(planErr)
		}
		leaction.ReportError(err)
		return nil, 1
	}
	return runKernelInstallPlan(ctx, args, release, steps, os.ReadFile)
}

// runKernelInstallPlan executes the confirmed plan and selects its boot entry.
// Production reads the host's GRUB menu; controlled fixtures provide only that
// read and unprivileged step commands, leaving the real command runner in use.
func runKernelInstallPlan(ctx context.Context, args leaction.Arguments, release string, steps []installStep, read func(string) ([]byte, error)) (any, int) {
	for i, step := range steps {
		notStarted := ctx.Err() != nil
		if err := runInstallStep(ctx, step); err != nil {
			leaction.ReportError(installPlanFailure(args, release, steps, i, notStarted, err))
			return nil, 1
		}
	}
	grubCfg, err := readGrubConfig(read, func(step installStep) ([]byte, error) {
		return runInstallStepOutput(ctx, step)
	})
	if err != nil {
		leaction.ReportError(installPlanFailure(args, release, steps, len(steps), false, err))
		return nil, 1
	}
	step, err := grubDefaultStep(string(grubCfg), release)
	if err != nil {
		leaction.ReportError(installPlanFailure(args, release, steps, len(steps), false, err))
		return nil, 1
	}
	if err := runInstallStep(ctx, step); err != nil {
		leaction.ReportError(installPlanFailure(args, release, steps, len(steps), false, err))
		return nil, 1
	}
	return map[string]string{
		"release": release,
		"next":    "reboot when ready, then: ./le setup docker kernel check",
	}, 0
}

// installPlanFailure records only successful commands as completed. A failed
// command can have changed files even when it exited, so its work stays unfinished
// and a partial module replacement never becomes permission to reboot.
func installPlanFailure(args leaction.Arguments, release string, steps []installStep, completed int, notStarted bool, err error) error {
	var tb textbuf.Buffer
	tb.Str("kernel installation did not finish: ").Err(err).
		Str("\nCompleted install steps (").Int(int64(completed)).Byte('/').
		Int(int64(len(steps) + 1)).Str("):")
	for i := range completed {
		tb.Str("\n  ").Int(int64(i + 1)).Str(". ").Str(steps[i].Why)
	}
	tb.Str("\nUnfinished install work:")
	for i := completed; i < len(steps); i++ {
		tb.Str("\n  ").Int(int64(i + 1)).Str(". ").Str(steps[i].Why)
	}
	tb.Str("\n  ").Int(int64(len(steps) + 1)).Str(". read the GRUB menu and select its saved default.")
	if completed == 0 {
		if notStarted {
			tb.Str("\nNo install step started.")
		}
	}
	tb.Str("\nNo automatic reboot was requested.")
	if completed > 0 || !notStarted {
		tb.Str(" Files for ").Str(release).
			Str(" may be incomplete. Do not reboot until the installation finishes.")
	}
	tb.Str("\nEvery install step can be repeated. Finish with:\n  ./le setup docker kernel install ")
	if builder := args.One(dockerKernelBuilderKeyword); builder != "" {
		tb.Str(dockerKernelBuilderKeyword).Byte(' ').Str(builder).Byte(' ')
	}
	return errors.New(tb.Str(dockerKernelConfirmKeyword).Byte(' ').Str(release).String())
}

// dockerKernelInstallPlatform refuses every platform but Linux, naming the
// route the Mac takes instead (D-6).
func dockerKernelInstallPlatform(goos string) error {
	if goos == osLinux {
		return nil
	}
	var tb textbuf.Buffer
	return errors.New(tb.Str("`le setup docker kernel install` changes a Linux Docker host's boot kernel and runs on Linux only. ").
		Str(interoplab.DockerKernelRoute(goos, nil, nil)).String())
}

// runtimeKernelCacheDir is testdeployment.RuntimeKernelCacheDir, a variable so
// a test can see the backend the install asks ze-host for.
var runtimeKernelCacheDir = testdeployment.RuntimeKernelCacheDir

// installCache answers the runtime-kernel cache entry the install places: the
// one ze-host keys by this host's architecture and by builder, the backend the
// operator named after `builder`, or ze-host's own choice when none.
//
// ctx is the install verb's signal root, so a Ctrl-C ends the ze-host compile
// behind the query and the query itself.
func installCache(ctx context.Context, root, builder string) (string, error) {
	return runtimeKernelCacheDir(ctx, root, runtime.GOARCH, builder, os.Stderr)
}

// runtimeKernelRebuild is what every refusal of a cache entry tells the
// operator to run, one command per line (buildhostdriver.RuntimeKernelBuild),
// building with the backend whose entry the install resolved.
func runtimeKernelRebuild(builder string) string {
	return buildhostdriver.RuntimeKernelBuild(runtime.GOARCH, builder)
}

// cachedKernelRelease answers the release every installed path is named for:
// the release version builds (testdeployment.KernelRelease), where version is
// the kernel this checkout pins (testdeployment.KernelVersionFile), followed by
// the CONFIG_LOCALVERSION suffix the entry's own config declares.
// The entry's one lib/modules directory MUST be that release. A bare upstream
// release such as 7.2.0 names files another kernel of that release owns, and a
// reinstall removes the trees it replaces; an entry built before a
// kernel.version bump would install a kernel the checkout no longer pins.
func cachedKernelRelease(cache, version, builder string) (string, error) {
	modules := filepath.Join(cache, "lib", "modules")
	entries, err := os.ReadDir(modules)
	if err != nil {
		return "", err
	}
	if len(entries) != 1 {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str(modules).Str(" holds ").Int(int64(len(entries))).
			Str(" entries, want one release directory").String())
	}
	release := entries[0].Name()

	config, err := cachedKernelConfig(cache, release, builder)
	if err != nil {
		return "", err
	}
	suffix, err := kernelLocalVersion(config)
	if err != nil {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("the runtime kernel in ").Str(cache).Str(" is release ").Str(release).
			Str(": ").Err(err).Str("; installed under a bare release it would replace another kernel of that name.").
			Str(" deploy/kernel/runtime/runtime.config declares the suffix. Rebuild it with:\n").Str(runtimeKernelRebuild(builder)).String())
	}
	if suffix != kernelrelease.Suffix {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("the runtime kernel in ").Str(cache).Str(" is release ").Str(release).
			Str(", whose CONFIG_LOCALVERSION is ").Str(suffix).Str(", not ").Str(kernelrelease.Suffix).
			Str(" (deploy/kernel/runtime/runtime.config). Rebuild it with:\n").Str(runtimeKernelRebuild(builder)).String())
	}
	if !kernelrelease.IsZe(release) {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("the runtime kernel in ").Str(cache).Str(" is release ").Str(release).
			Str(", which does not end with its CONFIG_LOCALVERSION ").Str(suffix).
			Str(" (deploy/kernel/runtime/runtime.config). Rebuild it with:\n").Str(runtimeKernelRebuild(builder)).String())
	}
	if want := testdeployment.KernelRelease(version) + suffix; release != want {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("the runtime kernel in ").Str(cache).Str(" is release ").Str(release).
			Str(", not ").Str(want).Str(", the kernel ").Str(testdeployment.KernelVersionFile).
			Str(" pins. Rebuild it with:\n").Str(runtimeKernelRebuild(builder)).String())
	}
	return release, nil
}

// cachedKernelConfig reads the kernel config of the cache entry holding
// release. It is the one site that states the unreadable-config refusal, as an
// operator error with the rebuild commands as its fix: cachedKernelRelease
// reads the config first, so that is where an install meets it, and
// cachedKernelServesHost reads it again through the same function.
func cachedKernelConfig(cache, release, builder string) (string, error) {
	config, err := os.ReadFile(filepath.Join(cache, "config")) //nolint:gosec // a file inside the cache entry this command resolved
	if err != nil {
		return "", opererr.Wrap(err,
			"the install was refused and no step ran: the cached Ze kernel "+release+" has no config this user can read",
			"the install reads that config for the release suffix and to check that the kernel carries what this host relies on,"+
				" so that the host does not boot with no network or no firewall; rebuild the cache entry",
			strings.TrimSpace(runtimeKernelRebuild(builder)))
	}
	return string(config), nil
}

// kernelLocalVersion answers the CONFIG_LOCALVERSION a kernel config sets, and
// refuses a config that sets none or sets it empty: the suffix is what makes
// the release Ze's own.
func kernelLocalVersion(config string) (string, error) {
	for line := range strings.SplitSeq(config, "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "CONFIG_LOCALVERSION=")
		if !ok {
			continue
		}
		suffix := strings.Trim(value, `"`)
		if suffix == "" {
			return "", errors.New("its config sets CONFIG_LOCALVERSION empty")
		}
		return suffix, nil
	}
	return "", errors.New("its config sets no CONFIG_LOCALVERSION")
}

// installConfirmed refuses unless the operator named, after `confirm`, the
// release the install is about to place, and names the command that does,
// keeping the `builder` the operator named so it resolves the same entry.
func installConfirmed(args leaction.Arguments, release string) error {
	if args.One(dockerKernelConfirmKeyword) == release {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("the steps above, then saving its GRUB menu entry as the default, run as root and none ran." +
		" To run them, confirm the release:\n  ./le setup docker kernel install ")
	if builder := args.One(dockerKernelBuilderKeyword); builder != "" {
		tb.Str(dockerKernelBuilderKeyword).Byte(' ').Str(builder).Byte(' ')
	}
	return errors.New(tb.Str(dockerKernelConfirmKeyword).Byte(' ').Str(release).String())
}

// printInstallPlan prints every step and its reason without running any.
func printInstallPlan(steps []installStep) error {
	for _, step := range steps {
		if err := printInstallStep(step); err != nil {
			return err
		}
	}
	return nil
}

// dockerKernelInstallSteps answers the root steps that place the cached kernel
// and rebuild the boot files (Debian and Ubuntu tools). Selecting the entry is
// a separate step, because its title exists only once update-grub has run.
// Every removal is named for release, which carries Ze's suffix
// (cachedKernelRelease), so it reaches only what an earlier install wrote.
func dockerKernelInstallSteps(cache, release string) []installStep {
	return []installStep{
		{Why: "install the kernel image", Argv: []string{sudoBin, installBinary, "-m", "0644",
			filepath.Join(cache, "vmlinuz"), "/boot/vmlinuz-" + release}},
		{Why: "install its config, which update-initramfs reads", Argv: []string{sudoBin, installBinary, "-m", "0644",
			filepath.Join(cache, "config"), "/boot/config-" + release}},
		{Why: "remove the modules an earlier install of this release left, so the copy replaces them rather than nesting inside them",
			Argv: []string{sudoBin, "rm", "-rf", "/lib/modules/" + release}},
		{Why: "install its modules, owned by root rather than by the cache's builder, since root loads them",
			Argv: []string{sudoBin, "cp", "-a", "--no-preserve=ownership",
				filepath.Join(cache, "lib", "modules", release), "/lib/modules/" + release}},
		{Why: "remove the initramfs an earlier install of this release built, which update-initramfs -c does not replace",
			Argv: []string{sudoBin, "rm", "-f", "/boot/initrd.img-" + release}},
		{Why: "build its initramfs", Argv: []string{sudoBin, "update-initramfs", "-c", "-k", release}},
		{Why: "add it to the GRUB menu", Argv: []string{sudoBin, "update-grub"}},
	}
}

// grubDefaultSaved refuses a GRUB_DEFAULT that is not `saved`: a numeric one
// boots whatever entry lands at that index after the next menu change.
func grubDefaultSaved(defaults string) error {
	for line := range strings.SplitSeq(defaults, "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "GRUB_DEFAULT=")
		if !ok {
			continue
		}
		if strings.Trim(value, `"'`) == "saved" {
			return nil
		}
	}
	return errors.New("set GRUB_DEFAULT=saved in " + grubDefaultsPath +
		" and run `sudo update-grub`, then rerun: the install selects Ze's kernel by its menu title")
}

// installRerun answers the install command a refusal before the release is
// known tells the operator to run again, keeping the `builder` the operator
// named so it resolves the same cache entry.
func installRerun(builder string) string {
	command := "./le " + dockerKernelArea + " " + dockerKernelInstallVerb
	if builder == "" {
		return command
	}
	return command + " " + dockerKernelBuilderKeyword + " " + builder
}

// cachedKernelServesHost refuses the cache entry's kernel when it lacks what
// the host under root relies on its running kernel for (hostdeps.go), naming
// the rebuild with builder, the backend whose entry the install resolved. A
// cache entry or a host it cannot read is refused too, never read as a host
// that relies on nothing. Every refusal it answers is an operator error
// (opererr): what was refused with no step run, why, and the command to run
// next as the fix, so the install's ReportError hands the operator all three.
// The rebuild is two commands, and the fix carries both, one per line.
func cachedKernelServesHost(cache, release, root, builder string) error {
	config, configErr := cachedKernelConfig(cache, release, builder)
	if configErr != nil {
		return configErr
	}
	facts, factsErr := readHostFacts(root)
	if factsErr != nil {
		return hostUnreadable(factsErr, installRerun(builder))
	}
	deps, depsErr := hostDependencies(facts)
	if depsErr != nil {
		return depsErr
	}
	if lacks := zeKernelServesHost(release, config, deps); lacks != nil {
		return opererr.New(lacks.Error(),
			"a host that boots this kernel comes up with no network or no firewall; once the options are set, rebuild the cache entry",
			strings.TrimSpace(runtimeKernelRebuild(builder)))
	}
	return nil
}

// readGrubConfig reads grub.cfg with read, and through `sudo cat` with
// readAsRoot where the plain read is refused: some hosts keep the file
// root-only (0600), and the install already runs its steps as root.
func readGrubConfig(read func(string) ([]byte, error), readAsRoot func(installStep) ([]byte, error)) ([]byte, error) {
	grubCfg, err := read(grubConfigPath)
	if err == nil {
		return grubCfg, nil
	}
	if !errors.Is(err, fs.ErrPermission) {
		return nil, err
	}
	return readAsRoot(installStep{Why: "read the GRUB menu, which only root may read on this host",
		Argv: []string{sudoBin, "cat", grubConfigPath}})
}

// grubDefaultStep finds the menu entry that boots release (not its recovery
// entry) in grub.cfg and answers the step that saves it as the default, by
// title, prefixed by its submenu title when it sits in one.
func grubDefaultStep(grubCfg, release string) (installStep, error) {
	submenu := ""
	for line := range strings.SplitSeq(grubCfg, "\n") {
		if strings.HasPrefix(line, "submenu ") {
			submenu = grubTitle(line)
			continue
		}
		if line == "}" {
			submenu = ""
			continue
		}
		title := ""
		if strings.HasPrefix(strings.TrimSpace(line), "menuentry ") {
			title = grubTitle(strings.TrimSpace(line))
		}
		if !strings.HasSuffix(title, "Linux "+release) {
			continue
		}
		if submenu != "" {
			title = submenu + ">" + title
		}
		return installStep{Why: "make it GRUB's saved default", Argv: []string{sudoBin, "grub-set-default", title}}, nil
	}
	return installStep{}, errors.New(grubConfigPath + " has no menu entry ending `Linux " + release + "`")
}

// grubTitle answers the first single-quoted string of a menuentry or submenu
// line, which is its title.
func grubTitle(line string) string {
	_, rest, ok := strings.Cut(line, "'")
	if !ok {
		return ""
	}
	title, _, ok := strings.Cut(rest, "'")
	if !ok {
		return ""
	}
	return title
}

// runInstallStep prints the step and its reason, then runs it with the
// terminal attached, so sudo can ask for a password.
//
// ctx is the verb's signal root: a done ctx starts no step, and a running
// step is sent SIGTERM (installCommand).
func runInstallStep(ctx context.Context, step installStep) error {
	if err := ctx.Err(); err != nil {
		return installStopped(step, err, false)
	}
	if err := printInstallStep(step); err != nil {
		return err
	}
	command := installCommand(ctx, step)
	command.Stdout = os.Stderr
	if err := command.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return installStopped(step, ctxErr, true)
		}
		var tb textbuf.Buffer
		return errors.New(tb.Str(strings.Join(step.Argv, " ")).Str(": ").Err(err).String())
	}
	return nil
}

// runInstallStepOutput prints the step and its reason, then runs it and
// answers what it wrote to stdout. The terminal stays on stdin, so sudo can ask
// for a password. ctx stops it as it stops runInstallStep.
func runInstallStepOutput(ctx context.Context, step installStep) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, installStopped(step, err, false)
	}
	if err := printInstallStep(step); err != nil {
		return nil, err
	}
	output, err := installCommand(ctx, step).Output()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, installStopped(step, ctxErr, true)
		}
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str(strings.Join(step.Argv, " ")).Str(": ").Err(err).String())
	}
	return output, nil
}

// installCommand answers the command for one root step under ctx, with the
// terminal on stdin and stderr. The step stays in le's process group, so a
// Ctrl-C at the terminal reaches the step's first program itself: sudo on
// Linux, `colima ssh` on macOS (the AppArmor steps run inside Colima's VM). A
// done ctx sends that program SIGTERM rather than the default SIGKILL, because
// sudo relays SIGTERM to the command it runs and cannot relay a SIGKILL; on
// macOS the SIGTERM reaches `colima ssh`, and what then reaches the sudo in
// the VM is ssh's handling of its session, not sudo's relay.
func installCommand(ctx context.Context, step installStep) *exec.Cmd {
	command := exec.CommandContext(ctx, step.Argv[0], step.Argv[1:]...) //nolint:gosec // argv is this file's own; sudo may wait on a password prompt
	command.Cancel = func() error { return command.Process.Signal(syscall.SIGTERM) }
	command.Stdin = os.Stdin
	command.Stderr = os.Stderr
	return command
}

// installStopped reports whether this step could have started. Only the plan
// consumer knows what earlier steps completed and can give recovery guidance.
func installStopped(step installStep, err error, started bool) error {
	var tb textbuf.Buffer
	tb.Str("setup docker kernel was stopped by an interrupt or SIGTERM at the step to ").
		Str(step.Why).Str(" (").Err(err).Str("); ")
	if started {
		return errors.New(tb.Str("this step may be incomplete.").String())
	}
	return errors.New(tb.Str("this step was not started.").String())
}

// printInstallStep prints one step and its reason to stderr.
func printInstallStep(step installStep) error {
	var tb textbuf.Buffer
	line := tb.Str("setup docker kernel: ").Str(step.Why).Str(": ").Str(strings.Join(step.Argv, " ")).Byte('\n').String()
	_, err := os.Stderr.WriteString(line)
	return err
}
