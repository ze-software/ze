// Design: docs/architecture/testing/interop.md -- real-VPP Docker exec harness for failure lifecycle proofs.
// Related: report.go -- scenario registry and report types.
// Related: exec_scenarios.go -- Stage 8A exec lifecycle scenarios.

package vpplifecycle

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	buildvpp "github.com/ze-software/ze/internal/le/build/vpp"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/linuxle"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

const (
	vppRunDir                  = "/run/ze-vpp"
	vppAPISocket               = vppRunDir + "/api.sock"
	vppCLISocket               = vppRunDir + "/cli.sock"
	vppStatsSocket             = vppRunDir + "/stats.sock"
	labMount                   = "/run/vpp-lab"
	srcMount                   = "/src"
	localRuntimeDir            = "/var/lib/ze-local"
	localZeBinary              = localRuntimeDir + "/ze"
	localLeBinary              = localRuntimeDir + "/le"
	localFolderDir             = localRuntimeDir + "/folder"
	zeRunConfDir               = "/run/ze/lifecycle"
	zeSSHAddrPath              = zeRunConfDir + "/ssh.addr"
	zeSSHUser                  = "ci"
	zeSSHPass                  = "vpp-lifecycle-cli-login" //nolint:gosec // G101: isolated container lab credential
	labMemlockBytes     uint64 = 512 << 20
	capNetAdmin                = "NET_ADMIN"
	capNetRaw                  = "NET_RAW"
	capSysAdmin                = "SYS_ADMIN"
	dockerCapAdd               = "--cap-add"
	sleepEntrypoint            = "sleep"
	sleepForever               = "infinity"
	envZEConfigDir             = "ZE_CONFIG_DIR"
	logLevelInfo               = "info"
	shDashEC                   = "-ec"
	vppReadyTimeout            = 45 * time.Second
	vppQueryTimeout            = 30 * time.Second
	oneShotTimeout             = 2 * time.Minute
	stageRuntimeTimeout        = 5 * time.Minute
	buildBudget                = 20 * time.Minute
	pollSleep                  = 200 * time.Millisecond
)

type builtArtifacts struct {
	arch      string
	platform  string
	image     string
	zeRel     string
	leRel     string
	bundle    appliance.VPPBundleEntry
	bundleKey string
	version   string
}

type vppEventEntry struct {
	Namespace string          `json:"namespace"`
	Event     string          `json:"event"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

type execLab struct {
	ctx           context.Context
	root          string
	work          string
	scenario      string
	artifacts     *builtArtifacts
	docker        *interoplab.Docker
	vpp           string
	peerA         string
	peerB         string
	login         string
	zePIDFile     string
	zeLogPath     string
	eventLog      string
	ifaceEventLog string
	obsReady      string
	progress      func(string)
}

// Run executes all selected scenarios (or all declared scenarios if none are named).
func Run(ctx context.Context, root string, names []string) (Report, error) {
	selected, err := SelectScenarios(names)
	if err != nil {
		return Report{Image: buildvpp.DeploymentImageName}, err
	}
	report := Report{Image: buildvpp.DeploymentImageName}
	var dockerArtifacts *builtArtifacts
	var systemdPool *systemdGuestPool
	var lastSystemdIdx = -1

	if needDockerScenarios(selected) {
		var err error
		dockerArtifacts, err = prepareArtifacts(ctx, root, needFRRImage(selected), progressPrint)
		if err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				report.Interrupted = true
			}
			report.Error = err.Error()
			return report, err
		}
		report.BundleKey = dockerArtifacts.bundleKey
		report.Version = dockerArtifacts.version
	} else {
		_, entry, _, err := resolveHostVPPBundle(root)
		if err != nil {
			report.Error = err.Error()
			return report, err
		}
		report.BundleKey = entry.Key.Key
		report.Version = entry.Key.Version
	}

	defer func() {
		if systemdPool != nil {
			closeErr := systemdPool.close()
			if closeErr != nil && lastSystemdIdx >= 0 && lastSystemdIdx < len(report.Scenarios) {
				if report.Scenarios[lastSystemdIdx].CleanupError == "" {
					report.Scenarios[lastSystemdIdx].CleanupError = closeErr.Error()
				} else {
					report.Scenarios[lastSystemdIdx].CleanupError += "; " + closeErr.Error()
				}
				report.Passed = false
			}
		}
	}()

	passed := true
	for i := range selected {
		if ctx.Err() != nil {
			report.Interrupted = true
			report.Error = ctx.Err().Error()
			return report, ctx.Err()
		}
		spec := selected[i]
		var (
			scReport ScenarioReport
			runErr   error
		)
		if isSystemdScenario(spec.Name) {
			if systemdPool == nil {
				var poolErr error
				systemdPool, poolErr = startSystemdGuestPool(ctx, root, progressPrint)
				if poolErr != nil {
					if errors.Is(ctx.Err(), context.Canceled) {
						report.Interrupted = true
					}
					report.Error = poolErr.Error()
					return report, poolErr
				}
			}
			scReport, runErr = runSystemdScenarioWithPool(ctx, systemdPool, spec.Name, progressPrint)
			lastSystemdIdx = len(report.Scenarios)
		} else {
			scReport, runErr = runPreparedScenario(ctx, root, dockerArtifacts, spec.Name, progressPrint)
		}
		report.Scenarios = append(report.Scenarios, scReport)
		if scReport.CleanupError != "" {
			passed = false
		}
		if runErr != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				report.Interrupted = true
			}
			report.Error = runErr.Error()
			return report, runErr
		}
		if !scReport.Passed {
			passed = false
		}
	}
	report.Passed = passed
	return report, nil
}

func progressPrint(msg string) {
	_, _ = fmt.Fprintln(os.Stderr, msg)
}

func needDockerScenarios(selected []ScenarioSpec) bool {
	for i := range selected {
		if !isSystemdScenario(selected[i].Name) {
			return true
		}
	}
	return false
}

func isSystemdScenario(name string) bool {
	switch name {
	case ScenarioFullTableDump,
		ScenarioSystemdBoot,
		ScenarioSystemdRestart,
		ScenarioSystemdOutside,
		ScenarioSystemdNotOurs,
		ScenarioSystemdRights,
		ScenarioCapIPCLock:
		return true
	default:
		return false
	}
}

func runPreparedScenario(ctx context.Context, root string, artifacts *builtArtifacts, scenario string, progress func(string)) (ScenarioReport, error) {
	switch scenario {
	case ScenarioFreezeShort:
		return runFreezeShortWithArtifacts(ctx, root, artifacts, progress)
	case ScenarioFreezeAdopt:
		return runFreezeAdoptWithArtifacts(ctx, root, artifacts, progress)
	case ScenarioPortAfterAPI:
		return runPortAfterAPIWithArtifacts(ctx, root, artifacts, progress)
	case ScenarioIGPAdjacencyFRR:
		return runIGPAdjacencyFRRWithArtifacts(ctx, root, artifacts, progress)
	case ScenarioRestartLDPBFDFRR:
		return runRestartLDPBFDFRRWithArtifacts(ctx, root, artifacts, progress)
	case ScenarioFreezeRestartFRR:
		return runFreezeRestartFRRWithArtifacts(ctx, root, artifacts, progress)
	case ScenarioCrashRebindFRR:
		return runCrashRebindFRRWithArtifacts(ctx, root, artifacts, progress)
	case ScenarioFreezeTimersFRR:
		return runFreezeTimersFRRWithArtifacts(ctx, root, artifacts, progress)
	case ScenarioWithdrawFRR:
		return runWithdrawFRRWithArtifacts(ctx, root, artifacts, progress)
	default:
		return ScenarioReport{Scenario: scenario, Error: "unknown scenario"}, fmt.Errorf("unknown scenario %q", scenario)
	}
}

func needFRRImage(selected []ScenarioSpec) bool {
	for i := range selected {
		if strings.HasSuffix(selected[i].Name, "-frr") {
			return true
		}
	}
	return false
}

func resolveHostVPPBundle(root string) (string, appliance.VPPBundleEntry, *programbundle.Manifest, error) {
	arch := kernelbuilder.HostArch()
	entry, err := appliance.CachedVPPBundle(root, arch, appliance.VPPBundlePlatformDefault)
	if err != nil {
		return "", appliance.VPPBundleEntry{}, nil, opererr.Wrap(err,
			"cached VPP bundle for "+arch+" is absent",
			"Build and cache the self-contained VPP bundle before running vpp-lifecycle.",
			appliance.VPPBundleBuildCommand(arch, appliance.VPPBundlePlatformDefault))
	}
	manifest, err := programbundle.ValidateArchive(entry.ArchivePath)
	if err != nil {
		return "", appliance.VPPBundleEntry{}, nil, err
	}
	return arch, entry, manifest, nil
}

func prepareArtifacts(ctx context.Context, root string, withFRR bool, progress func(string)) (*builtArtifacts, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, opererr.Wrap(err, "docker binary is unavailable", "Install Docker or add it to PATH before running vpp-lifecycle.", "which docker")
	}
	if _, err := exec.LookPath("go"); err != nil {
		return nil, opererr.Wrap(err, "go toolchain is unavailable", "Install Go or add it to PATH before running vpp-lifecycle.", "which go")
	}
	arch, entry, _, err := resolveHostVPPBundle(root)
	if err != nil {
		return nil, err
	}

	docker := interoplab.NewDocker()
	if err := ensureCachedDeploymentImage(ctx, docker, root); err != nil {
		return nil, err
	}
	if withFRR {
		if err := ensureFRRImage(ctx, docker, progress); err != nil {
			return nil, err
		}
	}

	zeRel := filepath.Join("tmp", "evidence", "bin", "ze-linux-"+arch)
	if err := buildLinuxZeBinary(ctx, root, arch, zeRel, progress); err != nil {
		return nil, err
	}
	leRel := filepath.Join("tmp", "evidence", "bin", "linux-"+arch, linuxle.Name)
	if err := buildLinuxLeBinary(ctx, root, arch, leRel, progress); err != nil {
		return nil, err
	}

	return &builtArtifacts{
		arch:      arch,
		platform:  "linux/" + arch,
		image:     buildvpp.DeploymentImageName,
		zeRel:     zeRel,
		leRel:     leRel,
		bundle:    entry,
		bundleKey: entry.Key.Key,
		version:   entry.Key.Version,
	}, nil
}

func ensureCachedDeploymentImage(ctx context.Context, docker *interoplab.Docker, root string) error {
	builds, _, err := interoplab.ResolveImages(interoplab.ImageContext{Root: root}, []string{buildvpp.DeploymentImageName})
	if err != nil {
		return err
	}
	if len(builds) != 1 {
		return errors.New("VPP deployment image registration did not resolve one build")
	}
	builds[0].Progress = os.Stderr
	image, err := docker.LoadCached(ctx, builds[0])
	if errors.Is(err, interoplab.ErrImageNotCached) {
		return opererr.Wrap(err,
			"patched VPP image "+buildvpp.DeploymentImageName+" is not cached on this machine",
			"Build the cached VPP deployment image once outside test deadlines, then retry.",
			buildvpp.DeploymentBuildCommand)
	}
	if err != nil {
		return err
	}
	return docker.ReleaseImage(context.WithoutCancel(ctx), image)
}

func buildLinuxZeBinary(ctx context.Context, root, goarch, outRel string, progress func(string)) error {
	if _, statErr := os.Stat(filepath.Join(root, yangglue.CompilerCacheMarker)); statErr == nil {
		if _, err := yangglue.EnsureBuildCache(ctx, root); err != nil {
			return fmt.Errorf("prepare YANG cache for linux ze: %w", err)
		}
	}
	tags, err := repofeaturetags.DaemonBuildTags(root, repofeaturetags.DaemonBase)
	if err != nil {
		return err
	}
	outPath := filepath.Join(root, outRel)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o750); err != nil {
		return err
	}
	if progress != nil {
		progress("building linux " + outRel + "...")
	}
	buildCtx, cancel := context.WithTimeout(ctx, buildBudget)
	defer cancel()
	cmd := exec.CommandContext(buildCtx, "go", "build", "-tags", tags, "-o", outPath, "./cmd/ze") //nolint:gosec // fixed build arguments from manifest tags
	cmd.Dir = root
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	var tb textbuf.Buffer
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", tb.Str("GOARCH=").Str(goarch).String())
	if os.Getenv("GOCACHE") == "" {
		cmd.Env = append(cmd.Env, tb.Reset().Str("GOCACHE=").Str(gotoolchain.GoCache(root)).String())
	}
	return cmd.Run()
}

func buildLinuxLeBinary(ctx context.Context, root, goarch, outRel string, progress func(string)) error {
	tags, err := linuxle.Tags(root)
	if err != nil {
		return err
	}
	outPath := filepath.Join(root, outRel)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o750); err != nil {
		return err
	}
	if progress != nil {
		progress("building linux " + outRel + "...")
	}
	buildCtx, cancel := context.WithTimeout(ctx, buildBudget)
	defer cancel()
	argv := linuxle.Argv(tags, outPath)
	cmd := exec.CommandContext(buildCtx, argv[0], argv[1:]...) //nolint:gosec // argv derived from linuxle.Argv
	cmd.Dir = root
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	var tb textbuf.Buffer
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", tb.Str("GOARCH=").Str(goarch).String())
	if os.Getenv("GOCACHE") == "" {
		cmd.Env = append(cmd.Env, tb.Reset().Str("GOCACHE=").Str(gotoolchain.GoCache(root)).String())
	}
	return cmd.Run()
}

func newExecLab(ctx context.Context, root string, artifacts *builtArtifacts, scenario string, progress func(string)) (*execLab, error) {
	scratchBase := filepath.Join(root, "tmp")
	if err := os.MkdirAll(scratchBase, 0o750); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(scratchBase, "vpplifecycle-"+scenario+"-")
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(work, 0o755); err != nil { //nolint:gosec // container scratch mount permissions
		return nil, err
	}
	bundleTar := filepath.Join(work, "vpp-bundle.tar")
	if err := decompressZstdTar(artifacts.bundle.ArchivePath, bundleTar); err != nil {
		_ = os.RemoveAll(work)
		return nil, err
	}
	xdgDir := filepath.Join(work, "xdg")
	if err := os.MkdirAll(xdgDir, 0o750); err != nil {
		_ = os.RemoveAll(work)
		return nil, err
	}
	pidStr := strconv.Itoa(os.Getpid())
	return &execLab{
		ctx:       ctx,
		root:      root,
		work:      work,
		scenario:  scenario,
		artifacts: artifacts,
		docker:    interoplab.NewDocker(),
		vpp:       "ze-vpplife-" + scenario + "-vpp-" + pidStr,
		peerA:     "ze-vpplife-" + scenario + "-peera-" + pidStr,
		peerB:     "ze-vpplife-" + scenario + "-peerb-" + pidStr,
		zePIDFile: filepath.Join(work, "ze.pid"),
		zeLogPath: filepath.Join(work, "ze.log"),
		eventLog:  filepath.Join(work, "vpp-events.jsonl"),
		obsReady:  filepath.Join(work, "obs.ready"),
		progress:  progress,
	}, nil
}

func (l *execLab) startContainers() (cleanup func() string, err error) {
	started := make([]string, 0, 3)
	cleanup = func() string {
		l.stopZe()
		rmCtx := context.WithoutCancel(l.ctx)
		var errs []string
		for _, cname := range slices.Backward(started) {
			if rmErr := l.docker.RemoveContainer(rmCtx, cname); rmErr != nil {
				errs = append(errs, cname+": "+rmErr.Error())
			}
		}
		if rmErr := os.RemoveAll(l.work); rmErr != nil {
			errs = append(errs, "scratch "+l.work+": "+rmErr.Error())
		}
		return strings.Join(errs, "; ")
	}

	mounts := []interoplab.Mount{
		{Source: l.root, Target: srcMount, ReadOnly: true},
		{Source: l.work, Target: labMount},
	}

	vppSpec := interoplab.DetachedContainer{
		Name:              l.vpp,
		Image:             l.artifacts.image,
		Platform:          l.artifacts.platform,
		Capabilities:      []string{capNetAdmin, capNetRaw, capSysAdmin},
		Devices:           []string{"/dev/net/tun", "/dev/vhost-net"},
		LockedMemoryBytes: labMemlockBytes,
		WritableNetSysctl: true,
		Mounts:            mounts,
		WorkingDirectory:  srcMount,
		Entrypoint:        sleepEntrypoint,
		Command:           []string{sleepForever},
	}
	if err := l.docker.RunDetached(l.ctx, vppSpec); err != nil {
		if interoplab.ContainerMayExist(err) {
			started = append(started, l.vpp)
		}
		return cleanup, fmt.Errorf("start vpp container: %w", err)
	}
	started = append(started, l.vpp)

	for _, name := range []string{l.peerA, l.peerB} {
		peerSpec := interoplab.DetachedContainer{
			Name:             name,
			Image:            l.artifacts.image,
			Platform:         l.artifacts.platform,
			Capabilities:     []string{capNetAdmin},
			Mounts:           mounts,
			WorkingDirectory: srcMount,
			Entrypoint:       sleepEntrypoint,
			Command:          []string{sleepForever},
		}
		if err := l.docker.RunDetached(l.ctx, peerSpec); err != nil {
			if interoplab.ContainerMayExist(err) {
				started = append(started, name)
			}
			return cleanup, fmt.Errorf("start peer container %s: %w", name, err)
		}
		started = append(started, name)
	}

	if err := l.wireVethTopology(); err != nil {
		return cleanup, err
	}
	if err := l.prepareZeSSHLogin(); err != nil {
		return cleanup, err
	}
	return cleanup, nil
}

func (l *execLab) wireVethTopology() error {
	setupVPP := "ip link add eth1 type veth peer name peer0 && " +
		"ip link add eth2 type veth peer name peer1 && " +
		"ip link set eth1 up && ip link set eth2 up && " +
		"sysctl -qw net.ipv4.conf.all.rp_filter=0 net.ipv4.conf.default.rp_filter=0"
	if out, err := l.containerExec(l.vpp, "sh", shDashEC, setupVPP); err != nil {
		return fmt.Errorf("create veth cables in vpp container: %w (%s)", err, out)
	}
	if err := l.moveDevToContainer("peer0", l.peerA); err != nil {
		return err
	}
	if err := l.moveDevToContainer("peer1", l.peerB); err != nil {
		return err
	}

	setupPeerA := "ip addr replace 198.18.10.9/24 dev peer0 && " +
		"ip link set peer0 up && " +
		"ip route replace 198.18.20.0/24 via 198.18.10.1 && " +
		"ip route replace 198.19.0.0/16 via 198.18.10.1"
	if out, err := l.containerExec(l.peerA, "sh", shDashEC, setupPeerA); err != nil {
		return fmt.Errorf("configure peerA interfaces: %w (%s)", err, out)
	}
	if err := l.disableTXOffload(l.peerA, "peer0"); err != nil {
		return err
	}

	setupPeerB := "ip addr replace 198.18.20.9/24 dev peer1 && " +
		"ip link set peer1 up && " +
		"ip route replace 198.18.10.0/24 via 198.18.20.1"
	if out, err := l.containerExec(l.peerB, "sh", shDashEC, setupPeerB); err != nil {
		return fmt.Errorf("configure peerB interfaces: %w (%s)", err, out)
	}
	if err := l.disableTXOffload(l.peerB, "peer1"); err != nil {
		return err
	}
	if err := l.disableTXOffload(l.vpp, "eth1", "eth2"); err != nil {
		return err
	}
	return nil
}

func (l *execLab) moveDevToContainer(dev, targetContainer string) error {
	res, err := l.docker.RunOneShot(l.ctx, interoplab.OneShotContainer{
		Image:   l.artifacts.image,
		Network: "container:" + l.vpp,
		Arguments: []string{
			"--platform", l.artifacts.platform,
			"--pid", "container:" + targetContainer,
			dockerCapAdd, capNetAdmin,
			"--entrypoint", "ip",
		},
		Command: []string{"link", "set", dev, "netns", "1"},
		Timeout: oneShotTimeout,
	})
	if err != nil {
		return fmt.Errorf("move %s into %s: %w (%s)", dev, targetContainer, err, strings.TrimSpace(res.Stderr))
	}
	return nil
}

func (l *execLab) disableTXOffload(container string, devs ...string) error {
	for _, dev := range devs {
		if _, err := l.containerExec(container, "sh", shDashEC,
			"if command -v ethtool >/dev/null 2>&1; then ethtool -K "+dev+" tx off rx off tso off gso off >/dev/null 2>&1 || true; fi"); err != nil {
			return fmt.Errorf("disable tx offload on %s in %s: %w", dev, container, err)
		}
	}
	return nil
}

func (l *execLab) zeBinaryInContainer() string {
	return localZeBinary
}

func (l *execLab) leBinaryInContainer() string {
	return localLeBinary
}

func (l *execLab) stageLocalRuntime() error {
	srcZe := srcMount + "/" + filepath.ToSlash(l.artifacts.zeRel)
	srcLe := srcMount + "/" + filepath.ToSlash(l.artifacts.leRel)
	runtimeDir := localFolderDir + "/vpp/runtime"
	copyCmd := "rm -rf " + localFolderDir + " && " +
		"mkdir -p " + runtimeDir + " && " +
		"tar -xf " + labMount + "/vpp-bundle.tar -C " + runtimeDir + " && " +
		"rm -f " + labMount + "/vpp-bundle.tar && " +
		"cp " + srcZe + " " + localZeBinary + " && " +
		"cp " + srcLe + " " + localLeBinary + " && " +
		"chmod 0755 " + localZeBinary + " " + localLeBinary
	var stdout, stderr textbuf.Buffer
	_, err := l.docker.ExecAttached(l.ctx, interoplab.ContainerExec{
		Container: l.vpp,
		Command:   []string{"sh", shDashEC, copyCmd},
		Stdout:    &stdout,
		Stderr:    &stderr,
		Timeout:   stageRuntimeTimeout,
	})
	if err != nil {
		return fmt.Errorf("stage local runtime in vpp container: %w (%s %s)",
			err, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (l *execLab) prepareZeSSHLogin() error {
	if err := l.stageLocalRuntime(); err != nil {
		return err
	}
	var stdout, stderr textbuf.Buffer
	_, err := l.docker.ExecAttached(l.ctx, interoplab.ContainerExec{
		Container:   l.vpp,
		Command:     []string{l.zeBinaryInContainer(), "passwd"},
		Interactive: true,
		Stdin:       strings.NewReader(zeSSHPass + "\n"),
		Stdout:      &stdout,
		Stderr:      &stderr,
		Timeout:     vppQueryTimeout,
	})
	if err != nil {
		return fmt.Errorf("ze passwd: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	hash := strings.TrimSpace(stdout.String())
	if hash == "" {
		return errors.New("ze passwd returned empty hash")
	}
	var tb textbuf.Buffer
	tb.Str("\nsystem {\n    authentication {\n        user ").Str(zeSSHUser).
		Str(" {\n            password ").Quoted(hash).
		Str("\n            profile [ admin ]\n        }\n    }\n").
		Str("    authorization {\n        profile admin { run { default-action allow; } edit { default-action allow; } }\n    }\n}\n")
	l.login = tb.String()
	return nil
}

func (l *execLab) buildZeConfig(portsCLI, recoveryBlock, extraTop string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n").
		Str("bgp { router-id 198.18.10.1; session { asn { local 65501; } } }\n").
		Str("bus {\n    endpoint vpp-event-obs {\n        external { run \"").
		Str(l.leBinaryInContainer()).
		Str(" test fixture vpp/vpp-event-sub-observer ").
		Str(labMount).Str("/vpp-events.jsonl ").
		Str(labMount).Str("/obs.ready\"; }\n        encoding json;\n    }\n}\n").
		Str("vpp {\n    enabled true;\n    api-socket ").Str(vppAPISocket).Str(";\n").
		Str("    stats { socket-path ").Str(vppStatsSocket).Str("; }\n").
		Str("    lcp { enabled false; }\n").
		Str("    cpu { poll-sleep 1ms; }\n").
		Str("    memory { main-heap 64M; buffers 1024; hugepage-size default; }\n").
		Str("    plugins { dpdk false; af-packet true; }\n")
	if portsCLI != "" {
		tb.Str("    startup-cli-file ").Str(portsCLI).Str(";\n")
	}
	tb.Str("    ").Str(recoveryBlock).Str("\n}\n").
		Str("interface {\n    backend vpp;\n").
		Str("    ethernet port0 {\n        os-name host-eth1;\n        unit default {\n            ipv4 { address [ 198.18.10.1/24 ]; }\n        }\n    }\n").
		Str("    ethernet port1 {\n        os-name host-eth2;\n        unit default {\n            ipv4 { address [ 198.18.20.1/24 ]; }\n        }\n    }\n}\n").
		Str("fib { vpp { } }\n").
		Str(extraTop).
		Str(l.login)
	return tb.String()
}

func (l *execLab) startZe(zeConf, portsCLIContent string) error {
	if err := os.WriteFile(filepath.Join(l.work, "ze.conf"), []byte(zeConf), 0o644); err != nil { //nolint:gosec // lab config mounted into container
		return err
	}
	if portsCLIContent != "" {
		if err := os.WriteFile(filepath.Join(l.work, "ports.cli"), []byte(portsCLIContent), 0o644); err != nil { //nolint:gosec // lab VPP CLI file mounted into container
			return err
		}
	}
	_ = os.Remove(l.zePIDFile)
	_ = os.Remove(l.zeLogPath)
	_ = os.Remove(l.eventLog)
	_ = os.Remove(l.obsReady)
	// Pre-create event log readable by host user when container root appends with 0600 umask.
	if err := os.WriteFile(l.eventLog, nil, 0o666); err != nil { //nolint:gosec // world-writable container scratch event log
		return err
	}
	if err := os.Chmod(l.eventLog, 0o666); err != nil { //nolint:gosec // override host umask so container can append
		return err
	}
	if l.ifaceEventLog != "" {
		if err := os.WriteFile(l.ifaceEventLog, nil, 0o666); err != nil { //nolint:gosec // world-writable container scratch iface log
			return err
		}
		if err := os.Chmod(l.ifaceEventLog, 0o666); err != nil { //nolint:gosec // override host umask so container can append
			return err
		}
	}

	stageCmd := "mkdir -p " + zeRunConfDir + " /run/ze-vpp /var/log/ze-vpp && " +
		"rm -f " + zeSSHAddrPath + " && " +
		"cp " + labMount + "/ze.conf " + zeRunConfDir + "/ze.conf"
	if out, err := l.containerExec(l.vpp, "sh", shDashEC, stageCmd); err != nil {
		return fmt.Errorf("stage ze config in container: %w (%s)", err, out)
	}

	env := []interoplab.EnvironmentVariable{
		{Name: "ZE_FOLDER", Value: localFolderDir},
		{Name: envZEConfigDir, Value: zeRunConfDir},
		{Name: "XDG_DATA_HOME", Value: labMount + "/xdg"},
		{Name: "ZE_SSH_EPHEMERAL", Value: zeSSHAddrPath},
		{Name: "ZE_LOG_VPP", Value: logLevelInfo},
		{Name: "ZE_LOG_INTERFACE", Value: logLevelInfo},
		{Name: "ZE_LOG_FIB", Value: logLevelInfo},
		{Name: "ZE_LOG_LDP", Value: logLevelInfo},
	}
	launch := "echo $$ > " + labMount + "/ze.pid && exec " + l.zeBinaryInContainer() +
		" start " + zeRunConfDir + "/ze.conf > " + labMount + "/ze.log 2>&1"
	return l.docker.ExecDetached(l.ctx, l.vpp, []string{"sh", "-c", launch}, env)
}

func (l *execLab) stopZe() {
	raw, err := os.ReadFile(l.zePIDFile) //nolint:gosec // lab-owned pid file inside scratch dir
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return
	}
	if pid <= 0 {
		return
	}
	pidText := strconv.Itoa(pid)
	_, _ = l.containerExec(l.vpp, "kill", "-TERM", pidText)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := l.containerExec(l.vpp, "kill", "-0", pidText); err != nil {
			_ = os.Remove(l.zePIDFile)
			return
		}
		time.Sleep(pollSleep)
	}
	_, _ = l.containerExec(l.vpp, "kill", "-KILL", pidText)
	_ = os.Remove(l.zePIDFile)
}

func (l *execLab) containerExec(container string, argv ...string) (string, error) {
	var stdout, stderr textbuf.Buffer
	_, err := l.docker.ExecAttached(l.ctx, interoplab.ContainerExec{
		Container: container,
		Command:   argv,
		Stdout:    &stdout,
		Stderr:    &stderr,
		Timeout:   vppQueryTimeout,
	})
	combined := strings.TrimSpace(stdout.String())
	errText := strings.TrimSpace(stderr.String())
	if errText != "" {
		if combined == "" {
			combined = errText
		} else {
			combined += "\n" + errText
		}
	}
	return combined, err
}

func (l *execLab) vppctl(command string) (string, error) {
	fields := strings.Fields(command)
	argv := make([]string, 0, len(fields)+3)
	argv = append(argv, "vppctl", "-s", vppCLISocket)
	argv = append(argv, fields...)
	out, err := l.containerExec(l.vpp, argv...)
	if err != nil {
		return out, fmt.Errorf("vppctl %q failed: %w (%s)", command, err, out)
	}
	return out, nil
}

func (l *execLab) zeCLI(cmd string) (string, error) {
	addrOut, err := l.containerExec(l.vpp, "cat", zeSSHAddrPath)
	if err != nil {
		return "", fmt.Errorf("read %s: %w (%s)", zeSSHAddrPath, err, addrOut)
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(addrOut))
	if err != nil {
		return "", fmt.Errorf("parse ssh.addr %q: %w", addrOut, err)
	}
	var stdout, stderr textbuf.Buffer
	_, err = l.docker.ExecAttached(l.ctx, interoplab.ContainerExec{
		Container: l.vpp,
		Command:   []string{l.zeBinaryInContainer(), "cli", "-c", cmd},
		Environment: []interoplab.EnvironmentVariable{
			{Name: "ZE_SSH_HOST", Value: host},
			{Name: "ZE_SSH_PORT", Value: port},
			{Name: "ZE_SSH_USERNAME", Value: zeSSHUser},
			{Name: "ZE_SSH_PASSWORD", Value: zeSSHPass},
			{Name: envZEConfigDir, Value: zeRunConfDir},
		},
		Stdout:  &stdout,
		Stderr:  &stderr,
		Timeout: vppQueryTimeout,
	})
	if err != nil {
		return "", fmt.Errorf("ze cli %q: %w (%s)", cmd, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func (l *execLab) readEvents() ([]vppEventEntry, error) {
	return readJSONLEventFile(l.eventLog)
}

func readJSONLEventFile(path string) ([]vppEventEntry, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // lab event log inside scratch dir
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []vppEventEntry
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var item vppEventEntry
		if jsonErr := json.Unmarshal([]byte(trimmed), &item); jsonErr != nil {
			return nil, fmt.Errorf("decode event line %q: %w", trimmed, jsonErr)
		}
		out = append(out, item)
	}
	return out, nil
}

func countEvent(events []vppEventEntry, eventName string) int {
	return countNamespacedEvent(events, vppevents.Namespace, eventName)
}

func countNamespacedEvent(events []vppEventEntry, namespace, eventName string) int {
	n := 0
	for i := range events {
		if events[i].Namespace != namespace {
			continue
		}
		if events[i].Event == eventName {
			n++
		}
	}
	return n
}

func (l *execLab) zePID() (int, error) {
	raw, err := os.ReadFile(l.zePIDFile) //nolint:gosec // lab-owned pid file inside scratch dir
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", l.zePIDFile, err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return 0, fmt.Errorf("parse ze pid %q: %w", string(raw), err)
	}
	if pid <= 0 {
		return 0, fmt.Errorf("non-positive ze pid %d", pid)
	}
	return pid, nil
}

func (l *execLab) vppPID() (int, error) {
	out, err := l.containerExec(l.vpp, "sh", shDashEC,
		`for p in /proc/[0-9]*; do c=$(cat "$p/comm" 2>/dev/null || true); if [ "$c" = "vpp_main" ]; then echo "${p##*/}"; fi; done`)
	if err != nil {
		return 0, fmt.Errorf("query vpp_main pid: %w (%s)", err, out)
	}
	var pids []int
	for line := range strings.SplitSeq(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		pid, err := strconv.Atoi(trimmed)
		if err != nil {
			continue
		}
		if pid > 0 {
			pids = append(pids, pid)
		}
	}
	if len(pids) != 1 {
		var tb textbuf.Buffer
		return 0, fmt.Errorf("expected 1 vpp_main pid, found %d (%s)", len(pids), tb.Str(out).String())
	}
	return pids[0], nil
}

func (l *execLab) checkVPPAlive(pid int) error {
	_, err := l.containerExec(l.vpp, "kill", "-0", strconv.Itoa(pid))
	return err
}

func (l *execLab) signalVPP(sig string, pid int) error {
	out, err := l.containerExec(l.vpp, "kill", "-"+sig, strconv.Itoa(pid))
	if err != nil {
		return fmt.Errorf("kill -%s %d failed: %w (%s)", sig, pid, err, out)
	}
	return nil
}

func (l *execLab) await(desc string, timeout time.Duration, cond func() (bool, string)) error {
	deadline := time.Now().Add(timeout)
	lastReason := ""
	for {
		done, reason := cond()
		if done {
			return nil
		}
		if reason != "" {
			lastReason = reason
		}
		if l.ctx.Err() != nil {
			return l.ctx.Err()
		}
		if !time.Now().Before(deadline) {
			logTail := l.tailZeLog(40)
			return fmt.Errorf("timed out after %s waiting for %s (last=%s)\n--- ze.log ---\n%s", timeout, desc, lastReason, logTail)
		}
		time.Sleep(pollSleep)
	}
}

func (l *execLab) awaitEvent(eventName string, timeout time.Duration) ([]vppEventEntry, error) {
	var seen []vppEventEntry
	err := l.await(eventName, timeout, func() (bool, string) {
		events, readErr := l.readEvents()
		if readErr != nil {
			return false, readErr.Error()
		}
		seen = events
		got := countEvent(events, eventName)
		if got >= 1 {
			return true, ""
		}
		var tb textbuf.Buffer
		return false, tb.Str(eventName).Str(" count=").Int(int64(got)).String()
	})
	return seen, err
}

func (l *execLab) awaitZeReady() (int, error) {
	err := l.await("obs.ready, ssh.addr, and vpp connected", vppReadyTimeout, func() (bool, string) {
		if _, statErr := os.Stat(l.obsReady); statErr != nil {
			return false, "obs.ready missing: " + statErr.Error()
		}
		if _, err := l.containerExec(l.vpp, "test", "-s", zeSSHAddrPath); err != nil {
			return false, "ssh.addr missing"
		}
		zeRaw, readErr := os.ReadFile(l.zeLogPath)
		if readErr != nil {
			return false, "ze.log unreadable: " + readErr.Error()
		}
		if !strings.Contains(string(zeRaw), "vpp: GoVPP connected") {
			return false, "ze.log missing vpp: GoVPP connected"
		}
		return true, ""
	})
	if err != nil {
		return 0, err
	}
	pid, err := l.vppPID()
	if err != nil {
		return 0, err
	}
	if err := l.checkVPPAlive(pid); err != nil {
		return 0, fmt.Errorf("recorded VPP PID %d is not alive: %w", pid, err)
	}
	return pid, nil
}

func (l *execLab) awaitPing(desc string, timeout time.Duration) error {
	return l.await(desc, timeout, func() (bool, string) {
		out, err := l.containerExec(l.peerA, "ping", "-c", "3", "-W", "1", "-i", "0.2", peerBDstIP)
		if err == nil {
			return true, ""
		}
		return false, out
	})
}

func (l *execLab) tailZeLog(lines int) string {
	raw, err := os.ReadFile(l.zeLogPath) //nolint:gosec // lab scratch log
	if err != nil {
		return "(ze.log unreadable: " + err.Error() + ")"
	}
	all := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n")
}

func (l *execLab) diagnosticContext() string {
	var tb textbuf.Buffer
	tb.Str("\n--- ze.log ---\n").Str(l.tailZeLog(60))
	if out, err := l.containerExec(l.vpp, "tail", "-n", "40", "/var/log/ze-vpp/vpp.log"); err == nil {
		if strings.TrimSpace(out) != "" {
			tb.Str("\n--- /var/log/ze-vpp/vpp.log ---\n").Str(out)
		}
	}
	if raw, err := os.ReadFile(l.eventLog); err == nil && strings.TrimSpace(string(raw)) != "" { //nolint:gosec // lab scratch event log
		tb.Str("\n--- vpp-events.jsonl ---\n").Str(strings.TrimSpace(string(raw)))
	}
	return tb.String()
}

func decompressZstdTar(archivePath, tarPath string) error {
	f, err := os.Open(archivePath) //nolint:gosec // validated cached archive path
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	zr, err := zstd.NewReader(bufio.NewReader(f))
	if err != nil {
		return err
	}
	defer zr.Close()

	out, err := os.OpenFile(tarPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644) //nolint:gosec // container-readable single tar archive in lab scratch
	if err != nil {
		return err
	}
	const maxTarBytes = 2 << 30
	if _, err := io.Copy(out, io.LimitReader(zr, maxTarBytes)); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
