// Design: docs/architecture/testing/interop.md -- standalone veth/AF_PACKET VPP labs
// Overview: vppiface.go -- the run that drives these scenarios after the shared table
// Related: vppifaceqos.go -- AC-2 VLAN QoS wire PCP reload proof
// Related: vppifacempls.go -- AC-5 MPLS LCP TAP preservation and index-reuse proof
// Related: vppiface_wire_probe_integration_linux_test.go -- Linux AF_PACKET raw-socket probe

package testdeployment

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	vppWireProbeTestName    = "^TestVPPIfaceWireProbe$" //nolint:gosec // G101: test filter regex, not a credential
	vppWireProbeReady       = "WIRE-PROBE-READY"
	vppWireProbeFramePrefix = "WIRE-PROBE-FRAME:" //nolint:gosec // G101: stdout marker prefix, not a credential
	vppWireProbeNone        = "WIRE-PROBE-NONE"   //nolint:gosec // G101: test probe marker, not a credential
	vppWireProbeModeSend    = "send"
	vppWireProbeModeRecv    = "recv"
	vppWireTestRunFlag      = "-test.run"
	vppWireTestVerboseFlag  = "-test.v"
	vppWireModeFlag         = "-vpp-wire-mode"    //nolint:gosec // G101: test probe flag name, not a credential
	vppWireIfFlag           = "-vpp-wire-if"      //nolint:gosec // G101: test probe flag name, not a credential
	vppWireTimeoutFlag      = "-vpp-wire-timeout" //nolint:gosec // G101: test probe flag name, not a credential
	vppWireProbeReadyWait   = 10 * time.Second
	vppWireProbeRecvTimeout = "8s"
	// AF_PACKET locks ~76 MiB per host-interface RX/TX ring; 512 MiB covers
	// multiple AF_PACKET interfaces without granting IPC_LOCK or --privileged.
	vppStandaloneMemlockLimit = "memlock=536870912:536870912"
	standalonePortsCLI        = vppMount + "/ports.cli"
)

// standaloneUnmet is a claim a standalone proof disproved (verdict FAIL, not a
// harness operating error).
type standaloneUnmet struct {
	step    string
	pending string
}

func (e *standaloneUnmet) Error() string { return joined(e.step, ": ", e.pending) }

// standaloneLab owns the containers, veth cables, and running Ze daemon for one
// standalone veth/AF_PACKET interface proof. NOT safe for concurrent use.
type standaloneLab struct {
	*VPP
	one     *standaloneScenario
	work    string
	vpp     string
	peerA   string
	peerB   string
	daemon  *running
	seen    *collector
	done    []string
	logTail []string
}

func newStandaloneLab(v *vppIface, one *standaloneScenario, work string) *standaloneLab {
	lab := &standaloneLab{VPP: &VPP{vppIface: v}, one: one, work: work}
	lab.vpp = lab.object("vpp")
	lab.peerA = lab.object("peera")
	lab.peerB = lab.object("peerb")
	return lab
}

func (l *standaloneLab) object(role string) string {
	return joined("ze-", l.one.feature, "-", role, "-", strconv.Itoa(os.Getpid()))
}

func vppIfaceProbeRel(goarch string) string {
	var tb textbuf.Buffer
	return filepath.Join("tmp", "evidence", "bin", tb.Str("vpp-iface-probe-linux-").Str(goarch).String())
}

func (v *vppIface) standaloneProbeBinary() string {
	var tb textbuf.Buffer
	return tb.Str("/src/").Str(filepath.ToSlash(vppIfaceProbeRel(v.Goarch))).String()
}

// prepareStandaloneProbe cross-compiles the Linux AF_PACKET raw-socket probe
// binary once per run, or verifies it exists when NO_BUILD=1 is set.
func (v *vppIface) prepareStandaloneProbe() error {
	rel := vppIfaceProbeRel(v.Goarch)
	full := filepath.Join(v.Tree, rel)
	if interoplab.ReadEnvironment(interoplab.EnvironmentOptions{}).NoBuild {
		if _, err := os.Stat(full); err != nil {
			var tb textbuf.Buffer
			return errors.New(tb.Str("NO_BUILD=1 reuses the standalone wire probe at ").Str(rel).
				Str(", and there is none: ").Err(err).String())
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(v.ctx, buildTimeout)
	defer cancel()

	build := exec.CommandContext(ctx, "go", "test", "-c", goBuildTagsArg, "integration", "-o", full, "./internal/le/test/deployment") //nolint:gosec // package path and tags are fixed constants
	build.Dir = v.Tree
	build.Stdout = v.Progress
	build.Stderr = v.Progress
	var tb textbuf.Buffer
	build.Env = append(os.Environ(), "GOOS=linux", tb.Str("GOARCH=").Str(v.Goarch).String(), "CGO_ENABLED=0")
	if os.Getenv("GOCACHE") == "" {
		build.Env = append(build.Env, tb.Reset().Str("GOCACHE=").Str(gotoolchain.GoCache(v.Tree)).String())
	}
	if err := runNativeCommand(ctx, build); err != nil {
		return fmt.Errorf("build standalone VPP wire probe (%s): %w", rel, err)
	}
	return nil
}

// proveStandaloneScenarios runs each selected standalone veth/AF_PACKET proof
// in order, stopping at the first failure.
func (v *vppIface) proveStandaloneScenarios(selected []*standaloneScenario, work string, report *VPPIfaceReport) (bool, error) {
	for _, one := range selected {
		if err := v.checkDaemonsStopped(); err != nil {
			return false, err
		}
		result, err := v.proveStandaloneScenario(one, filepath.Join(work, one.feature))
		if err != nil {
			return false, err
		}
		report.Scenarios = append(report.Scenarios, result)
		if err := v.checkDaemonsStopped(); err != nil {
			return false, err
		}
		if result.Outcome != OutcomePass {
			return false, nil
		}
	}
	return true, nil
}

// proveStandaloneScenario runs one standalone proof inside an interoplab.Suite
// so every container and network is deterministically removed on exit.
func (v *vppIface) proveStandaloneScenario(one *standaloneScenario, work string) (ScenarioResult, error) {
	result := ScenarioResult{Feature: one.feature, Outcome: OutcomeFail, Detail: one.missing}
	v.cliSock = vppManagedCLISock
	if _, err := v.prepareManagedVPPBundle(work); err != nil {
		return result, err
	}
	lab := newStandaloneLab(v, one, work)
	if err := lab.writeStartup(); err != nil {
		return result, err
	}
	var proof error
	reached := false
	suite := interoplab.Suite{
		Docker: v.Docker, Checkout: v.Tree, Progress: v.Progress,
		StagedZe:           filepath.Join(v.Tree, daemonRel(v.Goarch)),
		KernelCapabilities: interoplab.KernelCapabilitiesNone(),
		Scenarios: []interoplab.ScenarioPlan{lab.plan(func(context.Context, *interoplab.CheckContext) error {
			reached = true
			proof = one.prove(lab)
			lab.stopZe()
			return proof
		})},
	}
	outcome := suite.Run(v.ctx)
	if !reached {
		return result, errors.New(joined("the lab of ", one.feature, " did not start: ", outcome.Text()))
	}
	unmet, disproved := errors.AsType[*standaloneUnmet](proof)
	if proof != nil && !disproved {
		return result, errors.New(joined(one.feature, " stopped before its verdict: ", proof.Error()))
	}
	var left []string
	for i := range outcome.Scenarios {
		left = append(left, outcome.Scenarios[i].CleanupErrors...)
	}
	if left = append(left, outcome.CleanupErrors...); len(left) > 0 {
		return result, errors.New(joined("the lab of ", one.feature, " was not removed: ", strings.Join(left, "; "),
			". Fix: run `", cleanupCommand, "`"))
	}
	if disproved {
		result.Evidence = append(slices.Clone(lab.done), tailLines(unmet.Error())...)
		result.LogTail = lab.logTail
		return result, nil
	}
	result.Outcome = OutcomePass
	result.Detail = one.proven
	result.Evidence = lab.done
	return result, nil
}

func standaloneStartupConfig(linuxCP bool) string {
	var tb textbuf.Buffer
	tb.Str(vppStartupBase).Str("plugins {\n  plugin dpdk_plugin.so { disable }\n  plugin af_packet_plugin.so { enable }\n")
	if linuxCP {
		tb.Str("  plugin linux_cp_plugin.so { enable }\n  plugin linux_nl_plugin.so { enable }\n")
	}
	tb.Str("}\n")
	if linuxCP {
		tb.Str("\nlinux-cp {\n  lcp-sync\n  lcp-auto-subint\n}\n")
	}
	return tb.String()
}

func (l *standaloneLab) writeStartup() error {
	if err := os.MkdirAll(l.work, 0o750); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(l.work, "startup.conf"), []byte(standaloneStartupConfig(l.one.linuxCP)), 0o644) //nolint:gosec // scratch file VPP reads inside the container
}

// writePortsCLI writes VPP startup CLI commands into work/ports.cli.
func (l *standaloneLab) writePortsCLI(lines ...string) error {
	if err := os.MkdirAll(l.work, 0o750); err != nil {
		return err
	}
	body := strings.Join(lines, "\n")
	if body != "" {
		body += "\n"
	}
	if err := os.WriteFile(filepath.Join(l.work, "ports.cli"), []byte(body), 0o644); err != nil { //nolint:gosec // scratch startup CLI VPP reads inside the container
		return err
	}
	return nil
}

// plan builds the VPP container and two peer containers connected by moved
// veth pairs using NET_ADMIN only (never --privileged, never SYS_ADMIN).
func (l *standaloneLab) plan(check interoplab.Checker) interoplab.ScenarioPlan {
	vppArgs := []string{
		dockerPlatformFlag, l.Platform,
		"--workdir", srcMount,
		"--ulimit", vppStandaloneMemlockLimit,
		"--device", "/dev/net/tun",
		"--device", "/dev/vhost-net",
	}
	if l.one.writable {
		vppArgs = append(vppArgs, interoplab.NetSysctlWriteArguments()...)
	}
	vppPeer := sleepingPeer("vpp", l.vpp, l.Image, 2, vppArgs...)
	vppPeer.Mounts = []interoplab.Mount{
		{Source: l.Tree, Target: srcMount},
		{Source: l.work, Target: vppMount},
	}
	if l.one.writable {
		vppPeer.AppArmorProfile = interoplab.NetSysctlAppArmorProfileName
	}

	peerArgs := []string{dockerPlatformFlag, l.Platform, "--workdir", srcMount}
	peerA := sleepingPeer("peera", l.peerA, l.Image, 3, peerArgs...)
	peerA.Mounts = []interoplab.Mount{{Source: l.Tree, Target: srcMount}}
	peerB := sleepingPeer("peerb", l.peerB, l.Image, 4, peerArgs...)
	peerB.Mounts = []interoplab.Mount{{Source: l.Tree, Target: srcMount}}

	return interoplab.ScenarioPlan{
		Source: interoplab.ScenarioSource{Name: l.one.feature, Directory: l.work, Checker: check},
		Network: interoplab.NetworkSpec{Name: l.object("net"), Candidates: []interoplab.Subnet{
			{IPv4: netip.MustParsePrefix("10.215.77.0/24"), IPv6: netip.MustParsePrefix("fd00:215:77::/64")},
			{IPv4: netip.MustParsePrefix("10.216.77.0/24"), IPv6: netip.MustParsePrefix("fd00:216:77::/64")},
		}},
		Peers: []interoplab.PeerConfig{vppPeer, peerA, peerB},
	}
}

func (l *standaloneLab) run(container string, argv ...string) error {
	if output, ok := l.containerText(container, argv...); !ok {
		return errors.New(joined(strings.Join(argv, " "), " in ", container, ": ", strings.TrimSpace(output)))
	}
	return nil
}

// createVethToPeer creates a veth pair in the VPP container, moves peerDev into
// peerContainer via a NET_ADMIN-only one-shot helper, and brings both ends up.
func (l *standaloneLab) createVethToPeer(vppDev, peerDev, peerContainer string) error {
	if err := l.run(l.vpp, "ip", ipLink, ipAdd, vppDev, "type", "veth", "peer", "name", peerDev); err != nil {
		return err
	}
	if err := l.run(l.vpp, "ip", ipLink, ipSet, vppDev, "up"); err != nil {
		return err
	}
	if err := l.moveCable(peerDev, peerContainer); err != nil {
		return err
	}
	return l.run(peerContainer, "ip", ipLink, ipSet, peerDev, "up")
}

func (l *standaloneLab) moveCable(device, container string) error {
	spec := interoplab.OneShotContainer{
		Image:   l.Image,
		Network: joined(bgpContainerNetwork, l.vpp),
		Arguments: []string{
			dockerPlatformFlag, l.Platform,
			"--pid", joined(bgpContainerNetwork, container),
			"--cap-add", capabilityNetAdmin,
			entrypointFlag, "ip",
		},
		Command: []string{ipLink, ipSet, device, ipNetns, "1"},
		Timeout: vppctlTimeout,
	}
	result, err := l.Docker.RunOneShot(l.ctx, spec)
	if err != nil {
		return errors.New(joined("move ", device, " to ", container, ": ", err.Error(), " ", strings.TrimSpace(result.Stderr)))
	}
	return nil
}

// createHostInterface attaches vppDev to VPP via af_packet_plugin.so with the
// given MAC address and sets it admin up.
func (l *standaloneLab) createHostInterface(vppDev, hwAddr string) (string, error) {
	wantName := "host-" + vppDev
	out, ok := l.vppctl(l.vpp, joined("create host-interface name ", vppDev, " hw-addr ", hwAddr))
	if !ok {
		return "", errors.New(joined("VPP create host-interface ", vppDev, " failed: ", strings.TrimSpace(out)))
	}
	if got := strings.TrimSpace(out); got != wantName {
		return "", errors.New(joined("VPP create host-interface ", vppDev, " answered ", strconv.Quote(got), ", want ", strconv.Quote(wantName)))
	}
	if err := l.configure(joined("set interface state ", wantName, " up")); err != nil {
		return "", err
	}
	return wantName, nil
}

func (l *standaloneLab) configure(commands ...string) error {
	for _, command := range commands {
		output, ok := l.vppctl(l.vpp, command)
		if !ok {
			return errors.New(joined("VPP did not run ", command, ": ", strings.TrimSpace(output)))
		}
		if output = strings.TrimSpace(output); output != "" {
			return errors.New(joined("VPP answered ", strconv.Quote(output), " to ", command))
		}
	}
	return nil
}

func (l *standaloneLab) startZe(configFile, config string) error {
	return l.startZeWithEnv(configFile, config)
}

func (l *standaloneLab) startZeWithEnv(configFile, config string, extra ...interoplab.EnvironmentVariable) error {
	if err := l.writeConfig(l.work, configFile, config); err != nil {
		return err
	}
	if err := l.stageConfig(l.vpp, configFile); err != nil {
		return err
	}
	daemon, seen, err := l.startReloadableWithEnv(l.vpp, configFile, extra...)
	if err != nil {
		return err
	}
	if !await(seen, vppDaemonReadyLine, daemon, l.vppReadyWait()) {
		l.stopVPPProcess(daemon, seen)
		l.logTail = seen.tailLines()
		return &standaloneUnmet{step: "Ze starts", pending: "daemon did not reach ready line"}
	}
	l.daemon, l.seen = daemon, seen
	return nil
}

func (l *standaloneLab) reloadZe(configFile, config string) error {
	return l.reloadConfig(l.vpp, configFile, config, l.daemon)
}

func (l *standaloneLab) stopZe() {
	if l.daemon == nil {
		return
	}
	l.stopVPPProcess(l.daemon, l.seen)
	l.logTail = l.seen.tailLines()
	l.daemon = nil
}

func (l *standaloneLab) pass(step string) {
	l.done = append(l.done, joined("ok: ", step))
	l.note(joined(l.one.feature, ": ", step))
}

// awaitCondition polls check until it returns empty string or ScenarioWait
// expires, failing early if the Ze daemon exits.
func (l *standaloneLab) awaitCondition(step string, check func() (string, error)) error {
	deadline := time.Now().Add(l.ScenarioWait)
	for {
		if l.daemon != nil && l.daemon.exited() {
			l.logTail = l.seen.tailLines()
			return &standaloneUnmet{step: step, pending: "the Ze daemon exited unexpectedly"}
		}
		pending, err := check()
		if err != nil {
			return err
		}
		if pending == "" {
			return nil
		}
		if !time.Now().Before(deadline) {
			return &standaloneUnmet{step: step, pending: pending}
		}
		select {
		case <-l.ctx.Done():
			return l.ctx.Err()
		case <-time.After(vppQueryPoll):
		}
	}
}

// captureAndSendWireFrame starts an AF_PACKET receiver on recvContainer/recvIf,
// waits for its ready marker, transmits frame from sendContainer/sendIf, and
// returns the raw captured Ethernet bytes matching matchTag.
func (l *standaloneLab) captureAndSendWireFrame(recvContainer, recvIf, sendContainer, sendIf string, frame []byte, matchTag string) ([]byte, error) {
	return l.captureWireFrame(joined("capture ", matchTag, " on ", recvIf),
		recvContainer, recvIf, sendContainer, sendIf, frame, 3,
		[]string{"-vpp-wire-match-tag", matchTag})
}

// captureAndSendRSVPFrame starts an AF_PACKET receiver filtering for IPv4
// protocol-46 RSVP messages of rsvpType, transmits frame once from
// sendContainer/sendIf, and returns the raw captured Ethernet bytes.
func (l *standaloneLab) captureAndSendRSVPFrame(recvContainer, recvIf, sendContainer, sendIf string, frame []byte, rsvpType uint8) ([]byte, error) {
	return l.captureWireFrame(joined("capture RSVP type ", strconv.Itoa(int(rsvpType)), " on ", recvIf),
		recvContainer, recvIf, sendContainer, sendIf, frame, 1,
		[]string{"-vpp-wire-rsvp-type", strconv.Itoa(int(rsvpType))})
}

func (l *standaloneLab) sendWireFrame(sendContainer, sendIf string, frame []byte, count int) error {
	sendOut, ok := l.containerText(sendContainer,
		l.standaloneProbeBinary(), vppWireTestRunFlag, vppWireProbeTestName, vppWireTestVerboseFlag,
		vppWireModeFlag, vppWireProbeModeSend,
		vppWireIfFlag, sendIf,
		"-vpp-wire-frame", hex.EncodeToString(frame),
		"-vpp-wire-count", strconv.Itoa(count),
	)
	if !ok {
		return errors.New(joined("wire sender on ", sendContainer, "/", sendIf, " failed: ", strings.TrimSpace(sendOut)))
	}
	return nil
}

func (l *standaloneLab) captureWireFrame(step, recvContainer, recvIf, sendContainer, sendIf string, frame []byte, sendCount int, filterFlags []string) ([]byte, error) {
	probe := l.standaloneProbeBinary()
	recvSeen := newCollector(vppWireProbeReady, vppWireProbeFramePrefix)
	cmd := make([]string, 0, 10+len(filterFlags))
	cmd = append(cmd,
		probe, vppWireTestRunFlag, vppWireProbeTestName, vppWireTestVerboseFlag,
		vppWireModeFlag, vppWireProbeModeRecv,
		vppWireIfFlag, recvIf,
		vppWireTimeoutFlag, vppWireProbeRecvTimeout,
	)
	cmd = append(cmd, filterFlags...)
	recvProc, err := startWatchedExec(l.ctx, l.Docker, interoplab.ContainerExec{
		Container: recvContainer,
		Command:   cmd,
	}, "wire-recv> ", recvSeen, l.Progress)
	if err != nil {
		return nil, err
	}
	defer l.stopVPPProcess(recvProc, recvSeen)

	if !await(recvSeen, vppWireProbeReady, recvProc, vppWireProbeReadyWait) {
		return nil, errors.New(joined("wire receiver on ", recvContainer, "/", recvIf, " did not become ready: ",
			strings.Join(recvSeen.tailLines(), "\n")))
	}

	if err := l.sendWireFrame(sendContainer, sendIf, frame, sendCount); err != nil {
		return nil, err
	}

	if !await(recvSeen, vppWireProbeFramePrefix, recvProc, vppWireProbeReadyWait) {
		return nil, &standaloneUnmet{
			step:    step,
			pending: joined("no matching frame arrived: ", strings.Join(recvSeen.tailLines(), " | ")),
		}
	}

	lines := recvSeen.carrying(vppWireProbeFramePrefix)
	if len(lines) == 0 {
		return nil, errors.New("wire receiver reported ready frame marker without a payload line")
	}
	_, hexPayload, found := strings.Cut(lines[0], vppWireProbeFramePrefix)
	if !found {
		return nil, errors.New("wire receiver frame line missing prefix")
	}
	raw, err := hex.DecodeString(strings.TrimSpace(hexPayload))
	if err != nil {
		return nil, fmt.Errorf("decode captured wire frame hex: %w", err)
	}
	return raw, nil
}

// assertNoWireFrame starts an AF_PACKET negative receiver on
// recvContainer/recvIf, waits until ready, transmits frame from
// sendContainer/sendIf, and fails only if a matching frame arrives or the
// probe crashes before completing the capture window.
func (l *standaloneLab) assertNoWireFrame(step, recvContainer, recvIf, sendContainer, sendIf string, frame []byte, matchTag string, timeout time.Duration) error {
	probe := l.standaloneProbeBinary()
	recvSeen := newCollector(vppWireProbeReady, vppWireProbeFramePrefix, vppWireProbeNone)
	recvProc, err := startWatchedExec(l.ctx, l.Docker, interoplab.ContainerExec{
		Container: recvContainer,
		Command: []string{
			probe, vppWireTestRunFlag, vppWireProbeTestName, vppWireTestVerboseFlag,
			vppWireModeFlag, vppWireProbeModeRecv,
			vppWireIfFlag, recvIf,
			"-vpp-wire-match-tag", matchTag,
			vppWireTimeoutFlag, timeout.String(),
			"-vpp-wire-expect-absent",
		},
	}, "wire-neg> ", recvSeen, l.Progress)
	if err != nil {
		return err
	}
	defer func() {
		recvProc.stop()
		recvSeen.wait()
	}()

	if !await(recvSeen, vppWireProbeReady, recvProc, vppWireProbeReadyWait) {
		return errors.New(joined("negative wire receiver on ", recvContainer, "/", recvIf, " did not become ready: ",
			strings.Join(recvSeen.tailLines(), "\n")))
	}

	if err := l.sendWireFrame(sendContainer, sendIf, frame, 3); err != nil {
		return err
	}

	timer := time.NewTimer(timeout + vppWireProbeReadyWait)
	defer timer.Stop()
	select {
	case <-recvProc.done:
	case <-l.ctx.Done():
		return l.ctx.Err()
	case <-timer.C:
		return errors.New(joined("negative wire receiver on ", recvContainer, "/", recvIf, " did not finish within window"))
	}
	recvSeen.wait()
	if recvSeen.saw(vppWireProbeFramePrefix) {
		return &standaloneUnmet{
			step:    step,
			pending: joined("unexpected frame matching ", matchTag, " arrived on ", recvIf),
		}
	}
	if !recvSeen.saw(vppWireProbeNone) {
		return errors.New(joined("negative wire receiver on ", recvContainer, "/", recvIf, " crashed during capture: ",
			strings.Join(recvSeen.tailLines(), "\n")))
	}
	return nil
}
