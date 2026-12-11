// Design: docs/architecture/testing/interop.md -- the Docker host kernel check
// Related: docker.go -- the Docker client the probe runs through
//
// A Docker lab runs Ze on the Docker daemon's kernel, so a kernel feature Ze
// needs and the daemon's kernel lacks fails scenarios for a host fact. The
// required set is not listed here: the staged ze answers it, by running
// `ze doctor kernel-capabilities | json` on the daemon's kernel, which probes
// every capability Ze enrolls (internal/component/kernelcap). A capability a
// package enrolls later is required with no change to this file.

package interoplab

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/textbuf"
	buildhostdriver "github.com/ze-software/ze/internal/le/build/hostdriver"
	"github.com/ze-software/ze/internal/le/dockerhost"
)

// StaticBinaryImage is the image a one-shot container runs a staged static Go
// binary in. The binary references no libc, so any Linux userland answers the
// same; the site build runs a linux le in it to read the Linux plugin registry.
const StaticBinaryImage = "alpine:3.24.3"

const (
	// The probe image is StaticBinaryImage (stagedBinaryContainer): any Linux
	// userland that runs a static binary answers the same, because the probes
	// ask the kernel, not the image.
	kernelProbeTimeout = 2 * time.Minute
	// kernelProbeMount is where the staged ze appears inside the probe container.
	kernelProbeMount = "/ze"
)

// dockerKernelInstallCommand is the command the Linux route names: the install
// action of `le setup docker kernel`. A test that proves another route omits
// the Linux-only install bans this constant, so a rename of the action cannot
// leave it banning a string no route produces.
const dockerKernelInstallCommand = "./le setup docker kernel install"

// DockerKernelRoute answers the next step a refusal names for a reader on goos
// (owner D-6), its command on a line of its own (user-facing-errors.md). On
// Linux the labs run on the host's Docker, so the step is a kernel with the
// feature or Ze's own (D-5) through the install action, which never reboots.
// On macOS the labs run on the `ze` Colima profile, which boots Ze's
// docker-host image on Ze's runtime kernel (owner decision,
// dockerhost.Environment), so the step is that profile: unset a DOCKER_HOST
// naming another daemon, or extend the runtime kernel and rebuild the image,
// then start the profile. Elsewhere the labs run from the host le against the
// Docker daemon of the QEMU guest `./le test qemu docker-lab` boots on Ze's
// docker-host image, and the Linux-only install would refuse: the command
// reruns lab, the le words of the run that was refused, under that guest,
// with environment, the NAME=value selector assignments that chose its
// scenario, through the verb's `env` keyword. Without them the rerun would run
// the whole suite. With no lab, or a lab or an assignment the `lab` and `env`
// keywords cannot carry intact, the command boots the guest and runs its
// kernel check only, which is still a command the reader can run as printed.
//
// A refusal that read the daemon's kernel release answers through
// dockerKernelRouteFor instead, which names the runtime kernel's own fix when
// the daemon already runs Ze's kernel.
func DockerKernelRoute(goos string, lab, environment []string) string {
	if goos == "linux" {
		return "Run Docker on a kernel with every feature, or install Ze's kernel and reboot." +
			" The install prints its steps and runs none until you confirm the release:\n" +
			"  " + dockerKernelInstallCommand
	}
	if goos == hostGOOSDarwin {
		return "On macOS the labs run on the `ze` Colima profile, which boots Ze's docker-host image on Ze's runtime kernel." +
			" If DOCKER_HOST names another daemon, unset it so the labs reach the profile." +
			" If the profile's kernel lacks the feature, add its options to deploy/kernel/runtime/runtime.config" +
			" and deploy/kernel/runtime/runtime.require, then rebuild the image with `./le setup docker host build`." +
			" Start the profile, recreated on a rebuilt image, with:\n" +
			"  " + dockerhost.DockerHostStart
	}
	quotedLab, labOK := quotedGuestWords(lab)
	quotedEnvironment, environmentOK := quotedGuestWords(environment)
	if labOK && (environmentOK || len(environment) == 0) {
		command := "  ./le test qemu docker-lab lab " + quotedLab
		if environmentOK {
			command += " env " + quotedEnvironment
		}
		return "On " + goos + " the labs run against the Docker daemon of the Ze-kernel QEMU guest. Run the same lab there with:\n" + command
	}
	return "On " + goos + " the labs run against the Docker daemon of the Ze-kernel QEMU guest. Boot it and check its kernel with:\n" +
		"  ./le test qemu docker-lab"
}

// dockerKernelRouteFor is DockerKernelRoute for a daemon whose kernel release
// was read. A daemon on Linux already running Ze's kernel (the QEMU guest of
// `./le test qemu docker-lab`, or a host after `./le setup docker kernel
// install`) gains nothing from installing Ze's kernel again: what it lacks is
// missing from the runtime kernel's config, so the step is that config and the
// kernel cache rebuild. macOS keeps its own route, which already names that
// config for the profile's image.
func dockerKernelRouteFor(goos, release string, lab, environment []string) string {
	if goos == hostGOOSDarwin {
		return DockerKernelRoute(goos, lab, environment)
	}
	if !kernelrelease.IsZe(release) {
		return DockerKernelRoute(goos, lab, environment)
	}
	return "The Docker daemon already runs Ze's own kernel (" + release + "), so installing Ze's kernel changes nothing:" +
		" Ze's runtime kernel lacks the feature. Add its options to deploy/kernel/runtime/runtime.config" +
		" and deploy/kernel/runtime/runtime.require, then rebuild the kernel cache entry with:\n" +
		buildhostdriver.RuntimeKernelBuild(runtime.GOARCH, "")
}

// quotedGuestWords answers words as one single-quoted shell word for the
// guest's `lab` or `env` keyword, and false when there are none or a word is
// empty or holds white space or a quote: the guest splits the value with
// strings.Fields (testqemu dockerlab.go), which breaks on every unicode.IsSpace
// rune, so such a word would not arrive as typed.
func quotedGuestWords(words []string) (string, bool) {
	if len(words) == 0 {
		return "", false
	}
	for _, word := range words {
		if word == "" {
			return "", false
		}
		if strings.IndexFunc(word, unicode.IsSpace) >= 0 {
			return "", false
		}
		if strings.ContainsAny(word, "'\"") {
			return "", false
		}
	}
	return "'" + strings.Join(words, " ") + "'", true
}

// selectorVariables holds the name of every scenario selector variable a suite
// in this process declared to ReadEnvironment, so the route reruns a refused
// lab under the same selection. The suites declare the names; nothing here
// lists them.
var selectorVariables sync.Map

// selectorEnvironment answers the NAME=value selector assignments of this
// process's run. A var so a unit test names an environment.
var selectorEnvironment = invokedSelectorEnvironment

// invokedSelectorEnvironment answers NAME=value, sorted by name, for every
// declared selector variable set to a non-empty value in this process's
// environment.
func invokedSelectorEnvironment() []string {
	var assignments []string
	selectorVariables.Range(func(key, _ any) bool {
		name, _ := key.(string)
		if value, ok := os.LookupEnv(name); ok && strings.TrimSpace(value) != "" {
			assignments = append(assignments, name+"="+strings.TrimSpace(value))
		}
		return true
	})
	slices.Sort(assignments)
	return assignments
}

// leWords answers the le words of the command line this process runs, the
// words `./le <words>` repeats, and nil when this process is not le (a unit
// test binary). A var so a unit test names a command line.
var leWords = invokedLeWords

// invokedLeWords reads the words from os.Args: after the program for `le`
// (bin/builds/<name>/le, which ./le execs), after `le` for `ze le`.
func invokedLeWords() []string {
	if len(os.Args) == 0 {
		return nil
	}
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if name == "le" {
		return os.Args[1:]
	}
	if name == "ze" && len(os.Args) > 1 && os.Args[1] == "le" {
		return os.Args[2:]
	}
	return nil
}

// dockerSecurityOptionsFormat asks the daemon which security modules it applies
// to a container; a daemon applying AppArmor lists "name=apparmor".
const dockerSecurityOptionsFormat = "{{json .SecurityOptions}}"

// appArmorProfilesPath lists the AppArmor profiles a Linux kernel has loaded,
// one "name (mode)" per line.
const appArmorProfilesPath = "/sys/kernel/security/apparmor/profiles"

// appArmorProfiles answers the local kernel's loaded profile list, and false
// when it cannot be read: off Linux, or without AppArmor. A var so a unit test
// fakes the host.
var appArmorProfiles = readAppArmorProfiles

func readAppArmorProfiles() (string, bool) {
	if runtime.GOOS != "linux" {
		return "", false
	}
	data, err := os.ReadFile(appArmorProfilesPath)
	if err != nil {
		return "", false
	}
	return string(data), true
}

// appArmorProfileLoaded reports whether profiles, in the kernel's
// "name (mode)" lines, lists name.
func appArmorProfileLoaded(profiles, name string) bool {
	for line := range strings.SplitSeq(profiles, "\n") {
		if strings.HasPrefix(line, name+" (") {
			return true
		}
	}
	return false
}

// kernelProbeArguments is what the staged ze is asked, after its own path and
// before any `subsystem <selector>` words; kernelProbeChain follows them all,
// because the pipe chain ends the command line.
var kernelProbeArguments = []string{"doctor", "kernel-capabilities"}

// kernelProbeChain renders the probe's answer as JSON (`ze doctor
// kernel-capabilities '|' json`); the retired `--json` flag is refused.
var kernelProbeChain = []string{"|", "json"}

// kernelRow is one row of `ze doctor kernel-capabilities | json`, read at this
// boundary as JSON. The producer is kernelcap.Row (internal/component/kernelcap).
type kernelRow struct {
	Subsystem string `json:"subsystem"`
	Kernel    string `json:"kernel"`
	State     string `json:"state"`
	Reason    string `json:"reason"`
}

type kernelAnswer struct {
	Ready        bool        `json:"ready"`
	Capabilities []kernelRow `json:"capabilities"`
}

// kernelCheckMode selects which enrolled kernel capabilities a Docker lab
// requires. The zero value (kernelCheckAll) is the strictest mode so a suite
// that forgets to declare its needs fails closed rather than skipping.
type kernelCheckMode uint8

const (
	kernelCheckAll kernelCheckMode = iota
	kernelCheckNone
	kernelCheckSelected
)

// KernelCapabilities declares the kernel capabilities a Docker suite or lab
// requires from the Docker daemon's host kernel. The zero value checks every
// enrolled capability (fail-closed).
type KernelCapabilities struct {
	mode       kernelCheckMode
	subsystems []string
}

// KernelCapabilitiesAll requires every enrolled kernel capability on the host.
func KernelCapabilitiesAll() KernelCapabilities {
	return KernelCapabilities{mode: kernelCheckAll}
}

// KernelCapabilitiesNone declares that a suite requires no special kernel
// capability by default. Individual scenarios in that suite may still add
// requirements through ScenarioPlan.KernelCapabilities.
func KernelCapabilitiesNone() KernelCapabilities {
	return KernelCapabilities{mode: kernelCheckNone}
}

// KernelCapabilitiesRequired requires the named enrolled kernel capability
// selectors (exact subsystem names or trailing-wildcard prefixes such as
// "ipsec-esp-*"). An empty list fails closed to KernelCapabilitiesAll.
func KernelCapabilitiesRequired(subsystems ...string) KernelCapabilities {
	cleaned := normalizeKernelSelectors(subsystems)
	if len(cleaned) == 0 {
		return KernelCapabilitiesAll()
	}
	return KernelCapabilities{mode: kernelCheckSelected, subsystems: cleaned}
}

// IsNone reports whether no kernel capability is required.
func (k KernelCapabilities) IsNone() bool {
	return k.mode == kernelCheckNone
}

// Subsystems returns a copy of the required subsystem selectors when scoped.
func (k KernelCapabilities) Subsystems() []string {
	if k.mode != kernelCheckSelected {
		return nil
	}
	return append([]string(nil), k.subsystems...)
}

func (k KernelCapabilities) mergeScenarioSelectors(plans []ScenarioPlan) KernelCapabilities {
	if k.mode == kernelCheckAll {
		return k
	}
	var merged []string
	if k.mode == kernelCheckSelected {
		merged = append(merged, k.subsystems...)
	}
	for index := range plans {
		merged = append(merged, plans[index].KernelCapabilities...)
	}
	cleaned := normalizeKernelSelectors(merged)
	if len(cleaned) == 0 {
		return KernelCapabilitiesNone()
	}
	return KernelCapabilities{mode: kernelCheckSelected, subsystems: cleaned}
}

func normalizeKernelSelectors(raw []string) []string {
	var cleaned []string
	for _, selector := range raw {
		trimmed := strings.TrimSpace(selector)
		if trimmed == "" {
			continue
		}
		cleaned = append(cleaned, trimmed)
	}
	slices.Sort(cleaned)
	return slices.Compact(cleaned)
}

func kernelProbeArgsFor(required KernelCapabilities) []string {
	if required.mode != kernelCheckSelected {
		return append(append([]string(nil), kernelProbeArguments...), kernelProbeChain...)
	}
	args := make([]string, 0, len(kernelProbeArguments)+2*len(required.subsystems)+len(kernelProbeChain))
	args = append(args, kernelProbeArguments...)
	for _, selector := range required.subsystems {
		args = append(args, "subsystem", selector)
	}
	return append(args, kernelProbeChain...)
}

func kernelProbeNeedsTUN(required KernelCapabilities) bool {
	if required.mode == kernelCheckAll {
		return true
	}
	for _, selector := range required.subsystems {
		if strings.HasPrefix(selector, "srv6") {
			return true
		}
	}
	return false
}

// DockerKernel returns the preflight that refuses a Docker daemon whose kernel
// lacks any kernel feature Ze enrolls. zePath is the staged linux ze for the
// daemon's architecture, so it runs after StageBinaries.
func DockerKernel(zePath string) PreflightCheck {
	return DockerKernelFor(zePath, KernelCapabilitiesAll())
}

// DockerKernelFor returns the preflight that verifies only the kernel
// capabilities required by a suite or scenario. When required is
// KernelCapabilitiesNone, no kernel-capability probe runs.
func DockerKernelFor(zePath string, required KernelCapabilities) PreflightCheck {
	return func(ctx context.Context, docker *Docker) error {
		return checkDockerKernelFor(ctx, docker, zePath, required)
	}
}

// StagedZePath answers the absolute path of the binary named ze among the
// binaries a lab stages, which is what Suite.StagedZe names. A lab that stages
// no ze answers empty, and Suite.Run refuses that answer rather than skipping.
func StagedZePath(root string, binaries []LabBinary) string {
	for _, binary := range binaries {
		if binary.Name == "ze" {
			return filepath.Join(root, binary.Output)
		}
	}
	return ""
}

// kernelProbeContainer is the probe container. It grants NET_ADMIN
// for the netlink socket probes and SYS_ADMIN for the probes that unshare a network
// namespace, gives the container its own network so nothing it creates
// reaches the host's, and passes /dev/net/tun (TUNDeviceArguments) for the
// SRv6 TUN behavioral probe. On a daemon applying AppArmor it runs under Ze's
// profile, because docker-default denies the probes' /proc/sys mount and
// sysctl writes (D-7). It runs through RunOneShot, so it carries the owner
// labels and a canceled probe is removed by name.
func kernelProbeContainer(zePath string, appArmor bool) OneShotContainer {
	return kernelProbeContainerFor(zePath, appArmor, KernelCapabilitiesAll())
}

func kernelProbeContainerFor(zePath string, appArmor bool, required KernelCapabilities) OneShotContainer {
	arguments := make([]string, 0, 10)
	arguments = append(arguments, "--cap-add", "NET_ADMIN", "--cap-add", "SYS_ADMIN", "--network", "none")
	if kernelProbeNeedsTUN(required) {
		arguments = append(arguments, TUNDeviceArguments()...)
	}
	if appArmor {
		arguments = append(arguments, "--security-opt", "apparmor="+kernelcap.ProbeAppArmorProfileName)
	}
	container := stagedBinaryContainer(zePath, kernelProbeMount, kernelProbeArgsFor(required), kernelProbeTimeout)
	container.Arguments = arguments
	return container
}

// stagedBinaryContainer answers the one-shot that runs a staged static linux
// binary: StaticBinaryImage, the binary bind-mounted read-only at target, and
// target followed by arguments as the container's command. The kernel probe
// and the lab start probe (zebuild_probe.go) both run through it, so a darwin
// host runs a linux binary the same way for both, and a caller adds only its
// own docker options to Arguments.
func stagedBinaryContainer(binaryPath, target string, arguments []string, timeout time.Duration) OneShotContainer {
	return OneShotContainer{
		Image:   StaticBinaryImage,
		Mounts:  []Mount{{Source: binaryPath, Target: target, ReadOnly: true}},
		Command: slices.Concat([]string{target}, arguments),
		Timeout: timeout,
	}
}

// dockerAppArmor asks whether the daemon applies AppArmor to its containers. A
// question it cannot answer is an error: the probe's argv depends on it. It
// gates the run, so a slow daemon is given the probe's attempts
// (Docker.dockerInfo).
func dockerAppArmor(ctx context.Context, docker *Docker) (bool, error) {
	argv := []string{DockerExecutable, dockerInfoVerb, dockerFormatFlag, dockerSecurityOptionsFormat}
	result, err := docker.dockerInfo(ctx, argv)
	var problem textbuf.Buffer
	problem.Str("the Docker kernel check could not read the daemon's security options: `").
		Str(strings.Join(argv, " ")).Str("` ")
	if err != nil {
		return false, errors.New(problem.Str("failed: ").Err(err).String())
	}
	if result.ExitCode != 0 {
		return false, errors.New(problem.Str("exit ").Str(strconv.Itoa(result.ExitCode)).
			Str(": ").Str(strings.TrimSpace(result.Stderr)).String())
	}
	var options []string
	if jsonErr := json.Unmarshal([]byte(result.Stdout), &options); jsonErr != nil {
		return false, errors.New(problem.Str("answered unreadable JSON (").Err(jsonErr).Str("): ").
			Str(strings.TrimSpace(result.Stdout)).String())
	}
	for _, option := range options {
		if option == "name=apparmor" || strings.HasPrefix(option, "name=apparmor,") {
			return true, nil
		}
	}
	return false, nil
}

// appArmorProfileMissing answers the refusal for a Linux host whose kernel
// lists its loaded profiles and lacks Ze's, or nil. An unreadable list is no
// answer either way (apparmorfs refuses it to a reader without policy-view
// privilege, such as a non-root user), so it is never read as "loaded": the
// probe runs, and a daemon that cannot apply the profile refuses
// through appArmorProfileUnapplied instead.
func appArmorProfileMissing(goos, release string) error {
	profiles, readable := appArmorProfiles()
	if !readable {
		return nil
	}
	if appArmorProfileLoaded(profiles, kernelcap.ProbeAppArmorProfileName) {
		return nil
	}
	return appArmorRefusal(goos, release, appArmorProfilesPath+" does not list")
}

// runcAppArmorUnapplied is the phrase runc writes when the daemon applies
// AppArmor and cannot put the container under the profile it was asked for,
// which is what a profile the daemon's kernel has not loaded produces
// ("... unable to apply apparmor profile: ... attr/apparmor/exec: no such
// file or directory", Ubuntu 6.8, 2026-10-10).
const runcAppArmorUnapplied = "unable to apply apparmor profile"

// appArmorProfileUnapplied reports whether a probe that exited exit with
// stderr was refused by the daemon because it could not apply Ze's profile.
func appArmorProfileUnapplied(exit int, stderr string) bool {
	if exit == 0 {
		return false
	}
	return strings.Contains(strings.ToLower(stderr), runcAppArmorUnapplied)
}

// appArmorRefusal names the profile, what showed it is not in force, the
// command that loads it, and the kernel route for a client on goos. Loading
// the profile lets the probe answer and changes no kernel feature, so the
// operator reads the whole path at once rather than one step per run. A macOS
// client is told the same command, which there loads the profile into the
// Colima VM running the daemon (appArmorColimaLoad). A client on any other
// system is never told to load it, because the load command refuses there
// (appArmorLoadUnreachable): it reads the route alone.
func appArmorRefusal(goos, release, finding string) error {
	var refusal textbuf.Buffer
	refusal.Str("the Docker daemon applies AppArmor, and the kernel probe runs under Ze's profile ").
		Str(kernelcap.ProbeAppArmorProfileName).Str(", which ").Str(finding).
		Str(". Docker's docker-default profile denies the probe's mount and its /proc/sys write.")
	switch clientGOOS(goos) {
	case hostGOOSLinux, hostGOOSDarwin:
		refusal.Str(" Load Ze's profile with:\n  ").
			Str(AppArmorLoadCommandFor(kernelcap.ProbeAppArmorProfileName)).Byte('\n')
		if goos == hostGOOSDarwin {
			refusal.Str(appArmorColimaLoad).Byte('\n')
		}
		refusal.Str("The profile lets the probe answer and adds no kernel feature: every feature the daemon's kernel (").
			Str(release).Str(") lacks, MOBIKE's xfrm migrate for example, is then named.\n")
	default:
		refusal.Byte(' ').Str(appArmorLoadUnreachable(goos)).
			Str(" The profile adds no kernel feature: every feature the daemon's kernel (").
			Str(release).Str(") lacks stays missing either way.\n")
	}
	return errors.New(refusal.Str(dockerKernelRouteFor(goos, release, leWords(), selectorEnvironment())).String())
}

// checkDockerKernel runs the probe and returns nil only when the answer holds at
// least one row and every row is present. Unknown is a refusal (owner D-4: a
// wrong kernel "should not be possible - fail"), and so is a probe that did not
// answer: the check never proceeds on a question it could not ask.
func checkDockerKernel(ctx context.Context, docker *Docker, zePath string) error {
	return checkDockerKernelFor(ctx, docker, zePath, KernelCapabilitiesAll())
}

func checkDockerKernelFor(ctx context.Context, docker *Docker, zePath string, required KernelCapabilities) error {
	if required.IsNone() {
		return nil
	}
	if docker == nil {
		return errors.New("the Docker kernel check needs a Docker client")
	}
	// No daemon is the labs' (dockerhost.Environment refused), so there is no
	// kernel to judge: the refusal itself names the fix.
	if docker.endpointRefusal != nil {
		return docker.endpointRefusal
	}
	if zePath == "" {
		return errors.New("the Docker kernel check needs the staged ze to probe with, and this suite names none (Suite.StagedZe)")
	}
	// The probe bind-mounts zePath, and Docker answers a missing source by
	// creating a root-owned directory there, which a later staging then cannot
	// replace. So the file is checked before any docker command runs.
	if missing := stagedZeMissing(zePath); missing != nil {
		return missing
	}

	appArmor, err := dockerAppArmor(ctx, docker)
	if err != nil {
		return err
	}
	release := dockerKernelRelease(ctx, docker)
	if appArmor {
		if missing := appArmorProfileMissing(docker.owner.goos, release); missing != nil {
			return missing
		}
	}
	probe := kernelProbeContainerFor(zePath, appArmor, required)
	result, err := docker.RunOneShot(ctx, probe)

	var problem textbuf.Buffer
	problem.Str("the Docker daemon's kernel (").Str(release).Str(") could not be checked: `").
		Str(strings.Join(probe.Command, " ")).Str("` in ").Str(probe.Image).Str(" ")
	if OneShotDidNotExit(err) {
		return errors.New(problem.Str("failed: ").Err(err).String())
	}
	if appArmor && appArmorProfileUnapplied(result.ExitCode, result.Stderr) {
		return appArmorRefusal(docker.owner.goos, release, "the daemon could not apply ("+strings.TrimSpace(result.Stderr)+")")
	}
	var answer kernelAnswer
	if jsonErr := json.Unmarshal([]byte(result.Stdout), &answer); jsonErr != nil {
		return errors.New(problem.Str("exit ").Str(strconv.Itoa(result.ExitCode)).
			Str(", unreadable answer (").Err(jsonErr).Str("): stdout ").Str(strings.TrimSpace(result.Stdout)).
			Str("; stderr ").Str(strings.TrimSpace(result.Stderr)).String())
	}
	if len(answer.Capabilities) == 0 {
		return errors.New(problem.Str("answered no capability, so nothing about the kernel was asked").String())
	}

	var missing textbuf.Buffer
	count := 0
	unknown := false
	denied := false
	deniedBySELinux := false
	for _, row := range answer.Capabilities {
		if row.State == "present" {
			continue
		}
		if row.State == "unknown" {
			unknown = true
		}
		if row.State == "denied" {
			denied = true
			deniedBySELinux = deniedBySELinux || strings.Contains(row.Reason, "SELinux")
		}
		missing.Str("\n  ").Str(row.Subsystem).Str(" (").Str(row.Kernel).Str("): ").Str(row.State)
		if row.Reason != "" {
			missing.Str(": ").Str(row.Reason)
		}
		count++
	}
	if unknown {
		return errors.New(problem.Str("answered an unknown capability; the probe failed to determine kernel support,").
			Str(" not evidence of a missing kernel feature:").Str(missing.String()).
			Str("\nResolve the reported probe failure, then rerun the same doctor probe (`").
			Str(strings.Join(probe.Command, " ")).Str("`) through:\n  ./le setup docker kernel check ze ").
			Str(shellJoin([]string{zePath})).String())
	}
	if count == 0 {
		// Every row reads present, so the probe's own verdict must agree: the
		// producer (doctor writeKernelCapabilities) exits 0 with ready true only
		// then. A disagreement is a probe this check cannot read, never a pass.
		if answer.Ready && result.ExitCode == 0 {
			return nil
		}
		return errors.New(problem.Str("answered every row present but exit ").Str(strconv.Itoa(result.ExitCode)).
			Str(", ready ").Str(strconv.FormatBool(answer.Ready)).Str(", so its verdict disagrees with its rows").String())
	}
	var refusal textbuf.Buffer
	refusal.Str("the Docker daemon's kernel ").Str(release).Str(" lacks ").Str(strconv.Itoa(count)).
		Str(" kernel feature(s) Ze needs (`").Str(strings.Join(probe.Command, " ")).Str("` answered):").
		Str(missing.String()).
		Byte('\n').Str(dockerKernelRouteFor(docker.owner.goos, release, leWords(), selectorEnvironment()))
	if denied {
		refusal.Str("\nA denied row is the host's security policy refusing the probe, not the kernel.").
			Str(deniedFix(docker.owner.goos, appArmor, deniedBySELinux))
	}
	return errors.New(refusal.String())
}

// seLinuxDenialsCommand lists the SELinux denials the audit log recorded
// recently, which name the access the host's policy refused.
const seLinuxDenialsCommand = "sudo ausearch -m avc -ts recent"

// deniedFix answers the fix a denied row's refusal names. Under AppArmor it is
// Ze's profile, loaded or reloaded by one command (D-7), on a Linux client and
// on a macOS client, where the command loads it into Colima's VM
// (appArmorColimaLoad); a client on any other goos cannot run that command
// (appArmorLoadUnreachable) and is sent to the route its refusal already
// printed. Ze ships no policy for
// another module, so a daemon without AppArmor is told which grant the row's
// policy owes, and under SELinux given the command that shows the denial.
func deniedFix(goos string, appArmor, seLinux bool) string {
	if appArmor {
		switch clientGOOS(goos) {
		case hostGOOSLinux:
			return " Load or reload Ze's AppArmor profile with:\n  " +
				AppArmorLoadCommandFor(kernelcap.ProbeAppArmorProfileName)
		case hostGOOSDarwin:
			return " Load or reload Ze's AppArmor profile with:\n  " +
				AppArmorLoadCommandFor(kernelcap.ProbeAppArmorProfileName) + "\n" + appArmorColimaLoad
		}
		return " " + appArmorLoadUnreachable(goos) + " Take the QEMU guest route above."
	}
	fix := " This Docker daemon applies no AppArmor, so Ze's AppArmor profile cannot help:" +
		" the policy the row names must grant the probe what the row says it needs."
	if seLinux {
		fix += " Read the SELinux denials with:\n  " + seLinuxDenialsCommand
	}
	return fix
}

// dockerKernelRelease reads the daemon's kernel release for the refusal. It is
// context for the reader, never a verdict, so a failed read is spelled out in
// its place rather than stopping the check.
func dockerKernelRelease(ctx context.Context, docker *Docker) string {
	result, err := docker.run(ctx, ProcessCommand{
		Arguments: []string{DockerExecutable, dockerInfoVerb, dockerFormatFlag, "{{.KernelVersion}}"},
		Timeout:   dockerInfoTimeout,
	})
	if err != nil {
		var unread textbuf.Buffer
		return unread.Str("release unread: ").Err(err).String()
	}
	release := strings.TrimSpace(result.Stdout)
	if release == "" {
		return "release unread"
	}
	return release
}

// stagedZeMissing answers the refusal for a staged ze path that holds no
// regular file, or nil. A run that skipped its build (NO_BUILD=1) on a checkout
// that never staged one is the usual cause, so the fix is that build.
func stagedZeMissing(zePath string) error {
	info, err := os.Stat(zePath)
	var problem textbuf.Buffer
	problem.Str("the Docker kernel check cannot run: the linux ze it probes with is not at ").Str(zePath)
	if err != nil {
		return errors.New(problem.Str(" (").Err(err).
			Str(").\nThe check mounts that file into the probe container, so without it nothing is checked.\n").
			Str(stageZeAgain(os.LookupEnv)).String())
	}
	if !info.Mode().IsRegular() {
		return errors.New(problem.Str(": that path is a directory, not the binary").
			Str(" (Docker creates one when it mounts a path that does not exist).").
			Str("\nThe check mounts that file into the probe container, so without it nothing is checked.").
			Str("\nRemove the directory, then run the same command again without NO_BUILD=1:\n").
			Str("  sudo rm -r ").Str(zePath).String())
	}
	return nil
}

// stageZeAgain answers the step that stages the missing ze: the same le
// command run with its build, on a line of its own. A run under NO_BUILD=1
// skipped the build that stages it, so the command unsets it; any other run
// (perf stages before it checks) is run again so its build stages the file.
// lookup reads the environment, a parameter so a unit test names it.
func stageZeAgain(lookup func(string) (string, bool)) string {
	noBuild, _ := lookup("NO_BUILD")
	words := leWords()
	if noBuild == "1" {
		if len(words) == 0 {
			return "This run skipped its build (NO_BUILD=1). Run the same ./le command again without NO_BUILD=1."
		}
		return "This run skipped its build (NO_BUILD=1), which stages it. Run the same command with its build:\n" +
			"  env -u NO_BUILD ./le " + shellJoin(words)
	}
	if len(words) == 0 {
		return "No build staged it there. Run the same ./le command again so its build stages it."
	}
	return "No build staged it there. Run the same command again so its build stages it:\n" +
		"  ./le " + shellJoin(words)
}

// shellJoin joins words into one shell command line, single-quoting a word
// that holds white space, a quote or another character the shell reads, so the
// printed command runs as the words were given.
func shellJoin(words []string) string {
	quoted := make([]string, 0, len(words))
	for _, word := range words {
		if word != "" && !strings.ContainsAny(word, " \t\n'\"\\$`;&|<>()*?[]{}~#!") {
			quoted = append(quoted, word)
			continue
		}
		quoted = append(quoted, "'"+strings.ReplaceAll(word, "'", `'\''`)+"'")
	}
	return strings.Join(quoted, " ")
}
