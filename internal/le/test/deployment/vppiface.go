// Design: docs/architecture/testing/interop.md -- ze against a real VPP daemon
// Overview: actions.go -- the area table that reaches this run
// Detail: vppifacescenarios.go -- the features and the configuration each needs
// Detail: vppifacelcp.go -- the LCP pair and derived loopback MAC proof
// Detail: vppifacereport.go -- the payload this run answers
// Detail: vppifacebgp.go -- the scenarios with a BGP neighbor, and the selection
// Related: deployment.go -- the container and the collector
// Related: daemonbuild.go -- the daemon this proof builds
// Related: vppevidence.go -- the eleven-scenario proof that shares this VPP lab
//
// vppiface.go proves that ze programs interface features on a VPP daemon that
// somebody else built. ze sends a GRE tunnel, a SPAN mirror, a wireguard
// interface and an LCP pair through ze's GoVPP binary API. It then asks vppctl
// -- VPP's own command line, not ze's -- whether each object exists. A stub
// proves only that ze agrees with ze. Only the real daemon's own answer proves
// that ze spoke the binary API correctly.
//
// The image determines how much the run can prove. wireguard and linux-cp are
// VPP plugins that the base image CAN ship or omit. Each scenario asks `show
// plugins` first. It records an evidence-backed SKIP when its plugin is absent.
//
// It MUST NOT treat a FAILED plugin query as an absent plugin. That error turns
// a broken container into two silent skips and a passing gate. This port fixes
// that defect. The Python still carries it
// (plan/journal/zero-value-as-valid-answer.md).

package testdeployment

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	buildvpp "github.com/ze-software/ze/internal/le/build/vpp"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// The dot-notation spellings of ZE_VPP_DOCKER_IMAGE, ZE_VPP_DOCKER_PLATFORM
// and ZE_VPP_DOCKER_GOARCH. env.Get matches case-insensitively and treats a dot
// and an underscore as the same character, so these keys read the variables the
// Python original read.
const (
	VPPImageKey    = "ze.vpp.docker.image"
	VPPPlatformKey = "ze.vpp.docker.platform"
	VPPGoarchKey   = "ze.vpp.docker.goarch"
)

// What the run uses when the operator names nothing.
//
// The image is VPP v26.06 built from source with Ze's patches
// (third_party/vpp-patches-v26.06/README.md). Patch 0106 judges unprotected
// inbound traffic against the SPD: upstream VPP forwards it unjudged, and the
// cleartext proof (vppevidencecleartext.go) holds VPP to RFC 4301 Section 5.2.
// The run loads it from the image cache and never builds it (readyImage). The
// plugin probes stay because a build ships only the plugins its libraries allow.
const (
	VPPImage    = buildvpp.DeploymentImageName
	VPPPlatform = "linux/amd64"
	VPPGoarch   = "amd64"
)

var (
	vppImageEntry = stringSetting(VPPImageKey, VPPImage,
		"the container image the VPP interface proof runs the VPP daemon in")
	vppPlatformEntry = stringSetting(VPPPlatformKey, VPPPlatform,
		"the container platform the VPP interface proof runs in")
	vppGoarchEntry = stringSetting(VPPGoarchKey, VPPGoarch,
		"the GOARCH the VPP interface proof cross-compiles the daemon for")
)

// The four plugins the run reports on, whether or not a scenario needs them.
// The report names all four because "the image limits what can be proven" is
// the fact a reader of a green run has to be able to check.
const (
	WireguardPlugin = "wireguard_plugin.so"
	URPFPlugin      = "urpf_plugin.so"
	LinuxCPPlugin   = "linux_cp_plugin.so"
	LinuxNLPlugin   = "linux_nl_plugin.so"
)

// vppReportedPlugins is the order the report lists the four plugins in.
var vppReportedPlugins = []string{WireguardPlugin, LinuxCPPlugin, LinuxNLPlugin, URPFPlugin}

// VPPReportedPlugins names the plugins the interface proof reports on, in report
// order. The returned slice is a copy, so a caller cannot change the run's list.
func VPPReportedPlugins() []string {
	return slices.Clone(vppReportedPlugins)
}

// Where the container sees the run's scratch directory, and the CLI socket VPP
// creates in it. The checkout is mounted separately at /src, because the daemon
// is executed out of it.
const (
	vppMount               = "/run/vpp"
	vppManagedRunDir       = "/run/ze-vpp"
	vppManagedLogDir       = "/var/log/ze-vpp"
	vppManagedAPISock      = vppManagedRunDir + "/api.sock"
	vppManagedCLISock      = vppManagedRunDir + "/cli.sock"
	vppManagedStatsSock    = vppManagedRunDir + "/stats.sock"
	vppManagedStartRecord  = vppManagedRunDir + "/start-record"
	vppManagedFolderTarget = vppMount + "/folder"
	vppManagedLocalFolder  = "/var/lib/ze-vpp-folder"
	vppManagedBackupDir    = zeRunDir + "/backups"
	vppCLISock             = "/run/vpp/cli.sock"
	// zeRunDir is the container-private root under which each daemon's config
	// directory is staged, so the root daemon owns every ancestor of its store.
	zeRunDir = "/run/ze"
	// zeFolderVariable names the folder whose vpp folder holds VPP as files.
	zeFolderVariable = "ZE_FOLDER"
	// sleepForever is the argument of sleep in a container that only waits for
	// the commands of a proof.
	sleepForever   = "infinity"
	sleepProgram   = "sleep"
	catProgram     = "cat"
	tcpdumpProgram = "tcpdump"
	// entrypointFlag and dockerPlatformFlag are the docker run flags shared by
	// standalone and BGP lab containers.
	entrypointFlag     = "--entrypoint"
	dockerPlatformFlag = "--platform"
	pingProgram        = "ping"
	// runScript makes sh run its next argument, and stop at the first failure.
	runScript = "-ec"
)

// The two bounds control the container's own startup. One bounds the time that
// VPP has to create its sockets. The other bounds the response time for one
// vppctl query.
//
// The socket wait is the Python's 30 seconds. Without the query bound, a vppctl
// command that does not return holds the scenario wait open. No process would
// detect it. A local CLI socket round trip takes much less than 30 seconds.
const (
	VPPSocketWait = 30 * time.Second
	vppctlTimeout = 30 * time.Second
)

// VPPScenarioWait bounds one scenario: how long ze gets to program the feature
// and VPP to show it. A feature that has not appeared 25 seconds after the
// daemon started has failed rather than stalled, and it is the Python's bound.
const (
	VPPScenarioWait     = 25 * time.Second
	vppManagedReadyWait = 60 * time.Second
)

// The two poll intervals. Socket appearance is a filesystem event, so the run
// checks it often. A scenario probe costs a container exec. Thus, the run checks
// it less often. Both intervals are the Python's.
const (
	socketPoll   = 100 * time.Millisecond
	scenarioPoll = 500 * time.Millisecond
)

// vppIface is one run of the VPP interface-feature proof.
type vppIface struct {
	// Tree is the checkout: the daemon is built from it, and it is mounted
	// into the container at /src.
	Tree string
	// Image, Platform and Goarch say what VPP runs in and what the daemon is
	// built for.
	Image    string
	Platform string
	Goarch   string
	// SocketWait bounds the wait for VPP's own sockets. ScenarioWait bounds
	// the wait for each feature's appearance.
	SocketWait   time.Duration
	ScenarioWait time.Duration
	// Progress receives the daemon's output as it arrives, and the run's
	// narration. It is stderr for an operator, because the answer is the report
	// and a pipe operator must be able to carry it. It MUST be safe for
	// concurrent use: os.Stderr and io.Discard both are.
	Progress io.Writer
	// Docker is the client every container, exec and removal goes through.
	Docker *interoplab.Docker
	// ctx is the verb's signal root, set by Run (or by an integration test
	// that drives the steps itself): every docker call is bound to it, so a
	// SIGINT ends the run and the deferred removal still runs.
	ctx context.Context
	// stopFailure is the first daemon stop that did not end in a clean exit
	// (stopVPPProcess). It guards the next daemon start and the run's verdict:
	// a daemon that may still own its config store must not be followed by a
	// replacement on the same store, and the run fails with this error.
	stopFailure error
	// cliSock overrides the default managed CLI socket while a legacy
	// external-VPP helper (startVPP) is active.
	cliSock string
	// cliContainer runs vppctl when the container of VPP has none. It sees the
	// run folder of that VPP. Empty means the container of VPP itself.
	cliContainer string
	// version records VPP's `show version` string captured from the first
	// running managed VPP instance during a proof run.
	version string
	// showLogin caches the generated SSH login config block across scenarios.
	showLogin string
}

// newVPPIface answers the run the command performs over tree, with every
// setting taken from the environment or from its default.
func newVPPIface(tree string) *vppIface {
	return &vppIface{
		Tree:         tree,
		Image:        setting(vppImageEntry.Key, VPPImage),
		Platform:     setting(vppPlatformEntry.Key, VPPPlatform),
		Goarch:       setting(vppGoarchEntry.Key, VPPGoarch),
		SocketWait:   VPPSocketWait,
		ScenarioWait: VPPScenarioWait,
		Progress:     os.Stderr,
		Docker:       interoplab.NewDocker(),
		ctx:          context.Background(),
	}
}

// containerSpec answers the container VPP and the daemon both run in.
//
// It holds NET_ADMIN, the host's /dev/net/tun and /dev/vhost-net, and writable
// /proc/sys/net (confined under ze-lab-net-sysctl when AppArmor applies), never
// --privileged: VPP's tap interfaces (the LCP pair) open a TUN device and a
// vhost-net backend, and ze writes per-interface net sysctls (accept_ra=0) on
// LCP TAPs in the container's own network namespace.
// It holds no IPC_LOCK: on an amd64 Linux host VPP started, created its tap and
// moved traffic without it, and ze's memlock plugin fails soft. VPP needs no hugepages: with none
// reserved its buffer pool sits on default pages. It holds the checkout at /src and the
// run's scratch directory at /run/vpp. The entry point is replaced by a sleep
// so the image's own VPP is not started before its configuration has been
// written.
func (v *vppIface) containerSpec(name, work string) interoplab.DetachedContainer {
	return interoplab.DetachedContainer{
		Name:              name,
		Image:             v.Image,
		Platform:          v.Platform,
		Capabilities:      []string{capabilityNetAdmin},
		Devices:           []string{"/dev/net/tun", "/dev/vhost-net"},
		WritableNetSysctl: true,
		Mounts:            []interoplab.Mount{{Source: v.Tree, Target: srcMount}, {Source: work, Target: vppMount}},
		WorkingDirectory:  srcMount,
		Entrypoint:        sleepProgram,
		Command:           []string{sleepForever},
	}
}

// vppDaemonCommand is VPP itself, started detached inside the container so the run
// keeps the container's foreground for the queries that follow.
var vppDaemonCommand = []string{"vpp", "-c", "/run/vpp/startup.conf"}

// daemonExec answers ze, started inside the container reading the named
// configuration file out of a private container-owned directory.
//
// Each scenario stages its input from the scratch mount before launch.
// The `start` keyword is explicit because the bare `ze <config>` launch form
// was removed from the CLI (learned 1248).
func (v *vppIface) daemonExec(name, binaryRel, configFile string) interoplab.ContainerExec {
	var tb textbuf.Buffer
	binary := tb.Str("/src/").Str(filepath.ToSlash(binaryRel)).String()
	config := filepath.Join(zeRunDir, configFile, "ze.conf")

	return interoplab.ContainerExec{
		Container: name,
		Command:   []string{binary, "start", config},
		Environment: []interoplab.EnvironmentVariable{
			{Name: "ZE_LOG_VPP", Value: zeLogInfo},
			{Name: "ZE_LOG_INTERFACE", Value: zeLogDebug},
			{Name: "ZE_LOG_BGP", Value: zeLogInfo},
			{Name: zeConfigDirVariable, Value: filepath.Dir(config)},
			{Name: "ZE_BACKUP_DIRECTORY", Value: vppManagedBackupDir},
			{Name: zeFolderVariable, Value: vppManagedLocalFolder},
		},
		Interactive: true,
	}
}

// stageConfig copies the explicit input and, once per container, the unpacked
// VPP bundle onto container-local storage so virtio-9p latency in docker-lab
// does not miss VPP's connect window and the root daemon owns every ancestor
// of its database folder.
func (v *vppIface) stageConfig(container, configFile string) error {
	directory := filepath.Join(zeRunDir, configFile)
	source := filepath.Join(vppMount, "ze", configFile, "ze.conf")
	stageCmd := "mkdir -p " + directory + " " + vppManagedRunDir + " " + vppManagedLogDir + " " + vppManagedLocalFolder + " " + vppManagedBackupDir +
		" && if [ ! -f " + vppManagedLocalFolder + "/vpp/manifest.json ] && [ -d " + vppManagedFolderTarget + "/vpp ]; then" +
		" cp -a " + vppManagedFolderTarget + "/. " + vppManagedLocalFolder + "/; fi" +
		" && cp " + source + " " + filepath.Join(directory, "ze.conf")
	if output, ok := v.containerText(container, "sh", runScript, stageCmd); !ok {
		return errors.New("stage explicit ze configuration: " + output)
	}
	return nil
}

// vppctlArgs answers one query put to VPP's own command line, as the words
// docker is given. The query's words are separate arguments because vppctl
// takes a command as argv rather than as one string.
func vppctlArgs(query string) []string {
	return vppctlArgsForSocket(vppCLISock, query)
}

func vppctlArgsForSocket(sock, query string) []string {
	words := strings.Fields(query)
	argv := make([]string, 0, len(words)+3)
	argv = append(argv, "vppctl", "-s", sock)
	return append(argv, words...)
}

func (v *vppIface) effectiveCLISock() string {
	if v.cliSock != "" {
		return v.cliSock
	}
	return vppCLISock
}

// vppReadyWait bounds waiting for a managed Ze + VPP daemon to print
// vppDaemonReadyLine. Custom short ScenarioWait values in unit tests are
// preserved; the default 25s ScenarioWait expands to 60s so managed VPP
// bundle verification, startup, and plugin apply finish under docker-lab load.
func (v *vppIface) vppReadyWait() time.Duration {
	if v.ScenarioWait > 0 && v.ScenarioWait != VPPScenarioWait {
		return v.ScenarioWait
	}
	return vppManagedReadyWait
}

// cleanManagedVPPSockets removes stale managed VPP runtime sockets and start
// records before launching the next Ze + managed VPP instance in the container.
func (v *vppIface) cleanManagedVPPSockets(container string) {
	v.cliSock = vppManagedCLISock
	_, _ = v.containerText(container, "rm", "-f",
		vppManagedAPISock, vppManagedCLISock, vppManagedStatsSock, vppManagedStartRecord)
}

// prepareManagedVPPBundle validates the cached VPP runtime bundle for v.Goarch
// and unpacks it into work/folder/vpp so ZE_FOLDER=/run/vpp/folder
// resolves it without adding mounts to containerSpec.
func (v *vppIface) prepareManagedVPPBundle(work string) (*programbundle.Manifest, error) {
	if err := os.MkdirAll(work, 0o750); err != nil {
		return nil, err
	}
	entry, manifest, err := v.cachedVPPBundle()
	if err != nil {
		return nil, err
	}
	if err := unpackVPPBundleArchive(entry.ArchivePath, filepath.Join(work, "folder", "vpp")); err != nil {
		return nil, err
	}
	return manifest, nil
}

// cachedVPPBundle answers the cached VPP bundle of this checkout for v.Goarch. A
// cold cache is refused with the command that fills it.
func (v *vppIface) cachedVPPBundle() (appliance.VPPBundleEntry, *programbundle.Manifest, error) {
	entry, err := appliance.CachedVPPBundle(v.Tree, v.Goarch, appliance.VPPBundlePlatformDefault)
	if err != nil {
		return appliance.VPPBundleEntry{}, nil, opererr.Wrap(err,
			"cached VPP bundle for "+v.Goarch+" is absent",
			"Build and cache the self-contained VPP bundle before running managed VPP deployment proofs.",
			appliance.VPPBundleBuildCommand(v.Goarch, appliance.VPPBundlePlatformDefault))
	}
	manifest, err := programbundle.ValidateArchive(entry.ArchivePath)
	if err != nil {
		return appliance.VPPBundleEntry{}, nil, err
	}
	return entry, manifest, nil
}

// bundleHasPlugin reports whether plugin is listed in the unpacked VPP bundle
// manifest under its plugin directory.
func bundleHasPlugin(manifest *programbundle.Manifest, plugin string) bool {
	if manifest == nil {
		return false
	}
	target := plugin
	if manifest.PluginDir != "" {
		target = filepath.ToSlash(filepath.Join(manifest.PluginDir, plugin))
	}
	for i := range manifest.Files {
		if manifest.Files[i].Path == target {
			return true
		}
	}
	return false
}

// writeScratch creates VPP's startup file and the inputs stageConfig copies
// into each scenario's private configuration directory.
func (v *vppIface) writeScratch(work string) error {
	if err := os.MkdirAll(filepath.Join(work, "ze"), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(work, "startup.conf"), []byte(vppIfaceStartupConfig), 0o644); err != nil { //nolint:gosec // a scratch file VPP reads inside a container
		return err
	}
	for i := range vppScenarios {
		one := &vppScenarios[i]
		directory := filepath.Join(work, "ze", one.file)
		if err := os.MkdirAll(directory, 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(directory, "ze.conf"), []byte(one.config), 0o644); err != nil { //nolint:gosec // a scratch file ze reads inside a container
			return err
		}
	}
	return nil
}

// prepareDaemon readies the linux daemon and the VPP image: the steps a proof
// that starts one VPP container and Ze in it takes first, vpp-iface and
// TestVPPSRv6ServiceRoute (build tag integration). VPP userspace proofs need no
// special host kernel capabilities and run on stock Linux or older ze kernels
// (plan/records/ruling-interop-scoped-kernel-capabilities.md).
func (v *vppIface) prepareDaemon() error {
	if err := buildCheckedDaemon(v.ctx, v.Tree, v.Goarch, interoplab.KernelCapabilitiesNone(), func() error { return buildDaemon(v.ctx, v.Tree, v.Goarch, v.Progress) }); err != nil {
		return err
	}
	return v.readyImage()
}

// readyImage makes the VPP image the run boots present on the Docker host.
//
// The patched default (VPPImage) is a reusable image the run never builds: it
// is loaded from le's persistent image cache, and a cold cache refuses with the
// one command that builds it, which runs on its own outside any test deadline.
// Any other image, one an operator named through ZE_VPP_DOCKER_IMAGE, is pulled
// when absent, as before.
func (v *vppIface) readyImage() error {
	if v.Image != buildvpp.DeploymentImageName {
		return ensureImage(v.ctx, v.Docker, v.Image, v.Progress)
	}
	builds, _, err := interoplab.ResolveImages(interoplab.ImageContext{Root: v.Tree}, []string{v.Image})
	if err != nil {
		return err
	}
	if len(builds) != 1 {
		return errors.New("the VPP deployment image registration did not resolve exactly one build")
	}
	builds[0].Progress = v.Progress
	image, err := v.Docker.LoadCached(v.ctx, builds[0])
	if errors.Is(err, interoplab.ErrImageNotCached) {
		return opererr.Wrap(err, "the patched VPP image "+v.Image+" is not built on this machine",
			"The real-VPP run boots VPP v26.06 with Ze's patches, and a test never builds that image itself. Build it once; later runs load it from the image cache.",
			buildvpp.DeploymentBuildCommand)
	}
	if err != nil {
		return err
	}
	// The run boots the shared tag v.Image names; the run-owned tag the load
	// added is not needed, and the orphan sweep would otherwise judge it.
	return v.Docker.ReleaseImage(context.WithoutCancel(v.ctx), image)
}

// Run performs the proof and answers what happened.
//
// A step that the run cannot perform is an error. The operator has something to
// fix, and the run reached no verdict. A feature that did not appear is NOT an
// error. It is the verdict. The report includes that verdict, the query's own
// output and the daemon's last lines.
//
// ctx is the verb's signal root: a SIGINT ends the run, and the container is
// still removed.
func (v *vppIface) Run(ctx context.Context) (report VPPIfaceReport, err error) {
	v.ctx = ctx
	report = VPPIfaceReport{Image: v.Image}

	selected, err := selectedVPPIfaceScenarios()
	if err != nil {
		return report, err
	}
	if err := look("docker", "go"); err != nil {
		return report, err
	}
	if err := v.prepareDaemon(); err != nil {
		return report, err
	}

	work, err := scratchDir(v.Tree, "vpp-iface-")
	if err != nil {
		return report, err
	}
	if len(selected.shared) > 0 {
		report, err = v.proveShared(report, selected.shared, work)
		if err != nil {
			return report, err
		}
		if !report.Passed {
			return report, nil
		}
	}
	if len(selected.standalone) > 0 {
		if err := v.prepareStandaloneProbe(); err != nil {
			return report, err
		}
		passed, err := v.proveStandaloneScenarios(selected.standalone, work, &report)
		if err != nil {
			return report, err
		}
		if !passed {
			report.Passed = false
			return report, nil
		}
	}
	report.Passed, err = v.proveBGPScenarios(selected.bgp, work, &report)
	return report, err
}

// proveShared runs the selected scenarios of the shared table using Ze's
// managed VPP bundle in one container, removing the container before standalone
// or BGP labs start.
func (v *vppIface) proveShared(started VPPIfaceReport, selected []*vppScenario, work string) (report VPPIfaceReport, err error) {
	report = started
	v.cliSock = ""
	v.version = ""
	if err := v.writeScratch(work); err != nil {
		return report, err
	}

	report.Container = vppContainerName()
	remove, err := v.startContainer(report.Container, work)
	if remove != nil {
		defer func() { report.ContainerRemoval = remove() }()
	}
	if err != nil {
		return report, err
	}
	manifest, err := v.prepareManagedVPPBundle(work)
	if err != nil {
		return report, err
	}

	return v.proveScenarios(report, selected, manifest, work)
}

// proveScenarios checks bundle plugins and runs each scenario until one fails.
// Migrated scenarios start Ze supervising its own managed VPP child, while
// legacyExternal scenarios share an external /run/vpp daemon across restarts.
func (v *vppIface) proveScenarios(report VPPIfaceReport, selected []*vppScenario, manifest *programbundle.Manifest, work string) (VPPIfaceReport, error) {
	loaded := make(map[string]bool, len(vppReportedPlugins))
	for _, plugin := range vppReportedPlugins {
		state := bundleHasPlugin(manifest, plugin)
		loaded[plugin] = state
		report.Plugins = append(report.Plugins, PluginState{Name: plugin, Loaded: state})
	}

	externalStarted := false
	for _, one := range selected {
		if err := v.checkDaemonsStopped(); err != nil {
			return report, err
		}
		if one.legacyExternal {
			if externalStarted {
				v.cliSock = vppCLISock
			} else {
				if err := v.startVPP(report.Container, work); err != nil {
					return report, err
				}
				externalStarted = true
			}
		} else {
			v.cleanManagedVPPSockets(report.Container)
		}
		result, err := v.proveOne(report.Container, one, loaded)
		if err != nil {
			return report, err
		}
		report.Scenarios = append(report.Scenarios, result)
		if result.Outcome == OutcomeFail {
			return report, v.checkDaemonsStopped()
		}
	}
	if v.version != "" {
		report.Version = v.version
		v.note(report.Version)
	}
	if err := v.checkDaemonsStopped(); err != nil {
		return report, err
	}

	report.Passed = true
	return report, nil
}

// proveOne runs one scenario: start ze on its configuration, ask VPP whether
// the object exists, and answer what happened.
func (v *vppIface) proveOne(container string, one *vppScenario, loaded map[string]bool) (ScenarioResult, error) {
	result := ScenarioResult{Feature: one.feature}

	for _, plugin := range one.needsPlugins {
		if loaded[plugin] {
			continue
		}
		result.Outcome = OutcomeSkip
		result.Detail = one.skipDetail
		return result, nil
	}
	if one.prove != nil {
		return one.prove(v, container, one)
	}

	if err := v.stageConfig(container, one.file); err != nil {
		return result, err
	}

	// The collector does not watch for a verdict. The verdict comes from VPP's
	// own command line, not from what ze logged.
	daemon, seen, err := v.startReloadable(container, one.file)
	if err != nil {
		return result, err
	}
	defer v.stopVPPProcess(daemon, seen)

	if !await(seen, vppDaemonReadyLine, daemon, v.vppReadyWait()) {
		result.Outcome = OutcomeFail
		result.Detail = one.missingDetail
		result.LogTail = seen.tailLines()
		return result, nil
	}

	text, matched, err := v.awaitFeature(container, one)
	if err != nil {
		return result, fmt.Errorf("the run stopped while VPP was asked for %s: %w", one.feature, err)
	}
	if v.version == "" {
		if ver, ok := v.vppctl(container, "show version"); ok {
			v.version = strings.TrimSpace(ver)
		}
	}
	if !matched {
		result.Outcome = OutcomeFail
		result.Detail = one.missingDetail
		result.Evidence = tailLines(text)
		result.LogTail = seen.tailLines()
		return result, nil
	}

	result.Outcome = OutcomePass
	result.Detail = one.provenDetail
	return result, nil
}

// awaitFeature polls VPP for the scenario's object until the bound. If the first
// query never matches, it asks the scenario's second query when the scenario has
// one.
//
// Only a query that SUCCEEDED contributes evidence. The Python matched the
// failed query's own error text. Thus, `show gre tunnel: unknown input` supplied
// the needle `gre`, and the fallback reported a tunnel that was never created
// (plan/journal/zero-value-as-valid-answer.md). awaitFeature always answers the
// last text it saw. Thus, a failure still reports what VPP said.
//
// An interrupted run answers the interruption as its error, at once: after a
// Ctrl-C every query fails, so polling on until the bound and answering "not
// matched" would turn the interruption into a FAIL verdict for a feature the run
// never finished probing.
func (v *vppIface) awaitFeature(container string, one *vppScenario) (string, bool, error) {
	deadline := time.Now().Add(v.ScenarioWait)
	last := ""
	for {
		text, ok := v.vppctl(container, one.probe)
		if ok {
			last = text
			if containsAny(text, one.needles) {
				return text, true, nil
			}
		}
		if err := v.ctx.Err(); err != nil {
			return last, false, err
		}
		if !time.Now().Before(deadline) {
			break
		}
		select {
		case <-v.ctx.Done():
			return last, false, v.ctx.Err()
		case <-time.After(scenarioPoll):
		}
	}

	if one.fallback == "" {
		return last, false, nil
	}

	text, ok := v.vppctl(container, one.fallback)
	if !ok {
		if err := v.ctx.Err(); err != nil {
			return last, false, err
		}
		return last, false, nil
	}
	return text, containsAny(text, one.fallbackNeedles), nil
}

// vppctl puts one query to VPP's own command line and answers its output and
// whether it succeeded.
func (v *vppIface) vppctl(container, query string) (string, bool) {
	if v.cliContainer != "" {
		container = v.cliContainer
	}
	return v.containerText(container, vppctlArgsForSocket(v.effectiveCLISock(), query)...)
}

// containerText runs one command inside the container and answers its combined
// output and whether it succeeded.
//
// containerText captures both streams. vppctl reports an unknown command on
// standard error and the answer to a known one on standard output. A reader of
// a failure needs the stream that contains the reason.
func (v *vppIface) containerText(container string, argv ...string) (string, bool) {
	return v.containerTextWith(container, nil, argv...)
}

// containerTextWith is containerText with an environment for the command.
func (v *vppIface) containerTextWith(container string, environ []interoplab.EnvironmentVariable, argv ...string) (string, bool) {
	return v.containerTextWithin(vppctlTimeout, container, environ, argv...)
}

// containerTextWithin is containerTextWith with a limit of its own, for a command
// whose work grows with the container.
func (v *vppIface) containerTextWithin(limit time.Duration, container string, environ []interoplab.EnvironmentVariable, argv ...string) (string, bool) {
	var output textbuf.Buffer
	_, err := v.Docker.ExecAttached(v.ctx, interoplab.ContainerExec{
		Container: container, Command: argv, Environment: environ,
		Stdout: &output, Stderr: &output, Timeout: limit,
	})
	if err != nil {
		var tb textbuf.Buffer
		return tb.Str(output.String()).Str(err.Error()).String(), false
	}
	return output.String(), true
}

// startContainer starts the container the proof runs in, and answers the
// removal the caller MUST defer whenever docker may have created it, a failed
// start included (startProofContainer).
func (v *vppIface) startContainer(name, work string) (func() string, error) {
	remove, err := startProofContainer(v.ctx, v.Docker, v.containerSpec(name, work))
	if err != nil {
		return remove, fmt.Errorf("failed to start the VPP evidence container: %w", err)
	}
	return remove, nil
}

// startVPP starts VPP inside the container and waits for the two sockets it
// creates.
//
// The process waits for the sockets on the HOST side of the bind mount. This
// keeps the wait cheap. The scratch directory is the container's /run/vpp. When
// a socket appears there, this process can see the filesystem event.
//
// If VPP never creates its API socket, the container's own log is the only
// evidence of the cause. Thus, the error includes the log.
func (v *vppIface) startVPP(name, work string) error {
	v.cliSock = vppCLISock
	if err := v.Docker.ExecDetached(v.ctx, name, vppDaemonCommand, nil); err != nil {
		return errors.New("failed to start VPP inside the evidence container: " + err.Error())
	}

	if !waitForPath(filepath.Join(work, "api.sock"), v.SocketWait) {
		var tb textbuf.Buffer
		return errors.New(tb.Str("the VPP API socket did not appear: ").
			Str(strings.TrimSpace(v.containerLog(name))).String())
	}
	if !waitForPath(filepath.Join(work, "cli.sock"), v.SocketWait) {
		return errors.New("the VPP CLI socket did not appear")
	}
	return nil
}

// containerLogLines bounds the container log a failed start reports.
const containerLogLines = 200

// containerLog answers what the container has written for a failure with no
// other evidence. If this process cannot read the log, containerLog says so
// with the reason: the caller already holds the failure the report describes,
// and an empty log would read as a container that wrote nothing.
func (v *vppIface) containerLog(name string) string {
	log, err := v.Docker.Logs(v.ctx, name, containerLogLines)
	if err != nil {
		return "(the container log could not be read: " + err.Error() + ")"
	}
	return log.Text
}

// note writes one line of narration to the progress stream. The report is the
// answer, so everything a person watches the run by goes to the other stream.
func (v *vppIface) note(line string) {
	if v.Progress == nil || line == "" {
		return
	}
	var tb textbuf.Buffer
	io.WriteString(v.Progress, tb.Str(line).Byte('\n').String()) //nolint:errcheck // progress output
}

// waitForPath reports whether path exists before the bound. It polls the
// filesystem instead of using a watch. Another process creates the file inside
// a container. Docker bind-mount implementations do not provide a portable
// inotify watch on the host.
func waitForPath(path string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(socketPoll)
	}
}

// containsAny reports whether text carries any needle, without regard to case.
// Each needle is a VPP object name or a port number. The case of VPP command
// headings varies between releases.
func containsAny(text string, needles []string) bool {
	lowered := strings.ToLower(text)
	for _, needle := range needles {
		if strings.Contains(lowered, strings.ToLower(needle)) {
			return true
		}
	}
	return false
}

// tailLines answers the last lines of text, at most LogTailLines of them.
//
// Every tail in this package is bounded. A VPP interface listing grows with the
// interface count, so an unbounded tail CAN fill a JSON document with that
// listing. The lines that explain a failure are the last ones.
func tailLines(text string) []string {
	trimmed := strings.TrimRight(text, "\n")
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > LogTailLines {
		lines = lines[len(lines)-LogTailLines:]
	}
	return lines
}

// vppContainerName answers a name that no other run on this machine will pick.
// Thus, two developers or two runs from one developer do not collide.
func vppContainerName() string {
	var tb textbuf.Buffer
	return tb.Str("ze-vpp-iface-").Int(int64(os.Getpid())).String()
}
