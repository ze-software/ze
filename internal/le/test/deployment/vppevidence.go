// Design: docs/architecture/testing/interop.md -- ze against a real VPP daemon
// Overview: actions.go -- the deployment action that reaches this run
// Detail: vppevidencescenarios.go -- the fifteen scenario inputs
// Detail: vppevidencerun.go -- the legacy scenario producers
// Detail: vppevidenceipsecnumbers.go -- what VPP answers about the numbers of IPsec SPDs and SAs
// Detail: vppevidencempls.go -- the mpls-label-pop producer, packet trace and show mpls forwarding
// Detail: vppevidencefib.go -- the fib-ecmp and fib-stale-sweep producers
// Detail: vppevidencefibtable.go -- the fib-vrf-table producer
// Detail: vppevidencenat44.go -- the firewall-nat44 producer
// Detail: vppevidencefirewallwait.go -- the firewall-links-wait producer
// Detail: vppevidencelimitrate.go -- the firewall-limit-rate producer
// Detail: vppevidencetelemetry.go -- the telemetry-stat-groups producer
// Detail: vppevidenceipsec_tunnel.go -- the opt-in ipsec-vpp-tunnel producer
// Detail: vppevidenceipsec_teardown.go -- what VPP holds as that tunnel ends
// Detail: vppevidencememory.go -- the two opt-in producers in which ze carries VPP
// Detail: vppevidencereceivebuffer.go -- what the tunnel scenarios need of net.core.rmem_max
// Detail: vppevidencereport.go -- the structured result of each scenario
// Related: vppiface.go -- the shared VPP container and command machinery
//
// This runner ports the legacy effective-VPP harness without starting it. One VPP container is
// shared by seventeen ordered scenarios. A proof failure stops the sequence because
// the next scenario would inherit state that the failed scenario did not prove.
package testdeployment

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/linuxle"
)

const (
	vppPeerWait           = 5 * time.Second
	vppApplyWait          = 25 * time.Second
	vppQueryWait          = 15 * time.Second
	vppWithdrawWait       = 15 * time.Second
	vppReconcileWait      = 25 * time.Second
	vppQueryPoll          = 500 * time.Millisecond
	vppPeerReadyLine      = "listening on"
	vppTrafficLogLine     = "traffic-control config applied"
	vppFirewallLine       = "firewall config applied"
	vppDaemonReadyLine    = "Ze running."
	vppReloadCompleteLine = "sighup reload complete"
	vppReloadErrorLine    = "reload error:"
	zeStartSubcmd         = "start"
)

// vppStaleSweepWait bounds the stale IP route sweep wait: fib-vpp fires its
// sweep after labelSweepDelay (30s, internal/plugins/fib/vpp/mplsstale.go),
// so 45s gives a 15s margin past the timer.
const vppStaleSweepWait = 45 * time.Second

// vppDaemonStopWait bounds a daemon's own stop after SIGTERM. ze waits for its
// boot-configuration record before it exits, with no bound of its own, and a
// slow store holds that for many seconds; two minutes is far past any stop the
// runs have shown, so reaching it means the stop is stuck, not slow.
// vppDaemonKillWait then bounds the reaping after SIGKILL, which stays pending
// while the process sits in an uninterruptible disk sync.
const (
	vppDaemonStopWait = 2 * time.Minute
	vppDaemonKillWait = 30 * time.Second
)

// VPP is one run of the seventeen deployment scenarios. It
// embeds the existing VPP runner because both proofs use the same image,
// container, sockets, vppctl path, daemon settings, and bounded process helpers.
// When Scenarios is non-empty, Run validates every name against the declared
// scenario table and runs only those scenarios in declaration order.
//
// Not safe for concurrent use.
type VPP struct {
	*vppIface
	Scenarios []string
	iface     string
	// carried is the manifest of the VPP inside ze, while a scenario runs in which
	// VPP starts from memory. It is nil when ZE_FOLDER names the files of VPP.
	carried *programbundle.Manifest
}

type vppEvidenceRunStep struct {
	name string
	run  func(string, string) (VPPScenarioReport, error)
	// fromMemory says that ze carries VPP. The scenario then runs in a container of
	// its own, which holds no file of VPP, and kernel is what it needs of the host.
	fromMemory bool
	kernel     interoplab.KernelCapabilities
	// withoutReadlink builds that ze with a library that leaves readlink unanswered.
	withoutReadlink bool
}

// newVPP answers the real VPP deployment run over tree.
func newVPP(tree string) *VPP {
	return &VPP{vppIface: newVPPIface(tree)}
}

// Run performs the selected scenarios (all seventeen when Scenarios is empty) and
// returns the completed report.
// Operating failures return an error. A VPP answer that disproves a claim is a
// failed report with a nil error.
//
// ctx is the verb's signal root: a SIGINT ends the run, and the container is
// still removed.
func (v *VPP) Run(ctx context.Context) (report VPPReport, err error) {
	v.ctx = ctx
	v.cliSock = ""
	v.version = ""
	report = VPPReport{Image: v.Image}
	steps, err := v.selectedScenarioRuns()
	if err != nil {
		return report, err
	}
	if err := look("docker", "go"); err != nil {
		return report, err
	}
	shared, fromMemory := splitMemoryRuns(steps)
	if len(shared) > 0 {
		report, err = v.runShared(report, shared)
		if err != nil {
			return report, err
		}
		if !vppRunGoesOn(&report) {
			return report, nil
		}
	}
	for i := range fromMemory {
		report, err = v.runFromMemory(report, &fromMemory[i])
		if err != nil {
			return report, err
		}
		if !vppRunGoesOn(&report) {
			return report, nil
		}
	}
	return report, nil
}

// vppRunGoesOn reports whether the scenarios so far passed and left no container.
func vppRunGoesOn(report *VPPReport) bool {
	return report.Passed && report.ContainerRemoval == ""
}

// splitMemoryRuns parts the scenarios of the shared container from those in which
// ze carries VPP. Both keep their order.
func splitMemoryRuns(steps []vppEvidenceRunStep) (shared, fromMemory []vppEvidenceRunStep) {
	for _, step := range steps {
		if step.fromMemory {
			fromMemory = append(fromMemory, step)
			continue
		}
		shared = append(shared, step)
	}
	return shared, fromMemory
}

// runShared runs steps one after the other in one container, and adds what they
// prove to started.
func (v *VPP) runShared(started VPPReport, steps []vppEvidenceRunStep) (report VPPReport, err error) {
	report = started
	// Pure-VPP userspace scenarios require no special host kernel capabilities
	// and skip the host kernel probe on stock Linux; opt-in scenarios that pair
	// VPP with a kernel XFRM peer declare their required IPsec capabilities via
	// evidenceKernelCapabilities (plan/records/ruling-interop-scoped-kernel-capabilities.md).
	if err := buildCheckedDaemon(v.ctx, v.Tree, v.Goarch, evidenceKernelCapabilities(steps), func() error {
		return v.buildBinaries(steps)
	}); err != nil {
		return report, err
	}
	if err := v.checkReceiveBuffer(steps); err != nil {
		return report, err
	}
	if err := v.readyImage(); err != nil {
		return report, err
	}

	work, err := scratchDir(v.Tree, "vpp-real-")
	if err != nil {
		return report, err
	}
	if err := v.writeEvidenceScratch(work); err != nil {
		return report, err
	}

	report.Container = vppEvidenceContainerName()
	containerSpec := v.evidenceContainerSpec(report.Container, work, needsNetns(steps))
	if needsFirewallWaitProbe(steps) {
		containerSpec.LockedMemoryBytes = vppFirewallWaitMemlockBytes
	}
	remove, err := startProofContainer(v.ctx, v.Docker, containerSpec)
	if remove != nil {
		defer func() { report.ContainerRemoval = remove() }()
	}
	if err != nil {
		return report, fmt.Errorf("failed to start the VPP evidence container: %w", err)
	}
	if _, err := v.prepareManagedVPPBundle(work); err != nil {
		return report, err
	}

	externalVPP := needsExternalVPP(steps)
	if externalVPP {
		if err := v.startVPP(report.Container, work); err != nil {
			return report, err
		}
		version, err := v.query(report.Container, "show version")
		if err != nil {
			return report, err
		}
		report.Version = strings.TrimSpace(version)
		v.note(report.Version)

		iface, err := v.createLoopback(report.Container)
		if err != nil {
			return report, err
		}
		report.Interface = iface
		v.iface = iface
	} else {
		report.Interface = lcpLoopbackHostName
		v.iface = lcpLoopbackHostName
	}

	for _, step := range steps {
		if isExternalVPPScenario(step.name) {
			v.cliSock = vppCLISock
		} else {
			v.cleanManagedVPPSockets(report.Container)
		}
		scenario, runErr := step.run(report.Container, work)
		if runErr != nil {
			return report, runErr
		}
		if report.Version == "" && v.version != "" {
			report.Version = v.version
			v.note(report.Version)
		}
		if scenario.Scenario != step.name {
			var tb textbuf.Buffer
			return report, errors.New(tb.Str("VPP scenario ").Quoted(step.name).
				Str(" answered as ").Quoted(scenario.Scenario).String())
		}
		stopped := v.checkDaemonsStopped()
		if appendVPPScenario(&report, scenario) {
			return report, stopped
		}
		if stopped != nil {
			return report, stopped
		}
	}
	report.Passed = true
	return report, nil
}

func (v *VPP) scenarioRuns() []vppEvidenceRunStep {
	return []vppEvidenceRunStep{
		{name: VPPScenarioIPsec, run: v.runIPsec},
		{name: VPPScenarioIPv4FIB, run: v.runIPv4FIB},
		{name: VPPScenarioMPLSFIB, run: v.runMPLSFIB},
		{name: VPPScenarioMPLSLabelPop, run: v.runMPLSLabelPop},
		{name: VPPScenarioFIBECMP, run: v.runFIBECMP},
		{name: VPPScenarioFIBStaleSweep, run: v.runFIBStaleSweep},
		{name: VPPScenarioFIBVRFTable, run: v.runFIBVRFTable},
		{name: VPPScenarioTrafficInterface, run: v.runTrafficInterface},
		{name: VPPScenarioTrafficProtocol, run: v.runTrafficProtocol},
		{name: VPPScenarioTrafficDSCP, run: v.runTrafficDSCP},
		{name: VPPScenarioTrafficMultiClass, run: v.runTrafficMultiClass},
		{name: VPPScenarioFirewall, run: v.runFirewall},
		{name: VPPScenarioFirewallNAT44, run: v.runFirewallNAT44},
		{name: VPPScenarioFirewallLinksWait, run: v.runFirewallLinksWait},
		{name: VPPScenarioFirewallLinksWaitPPPoE, run: v.runFirewallLinksWaitPPPoE},
		{name: VPPScenarioFirewallLimitRate, run: v.runFirewallLimitRate},
		{name: VPPScenarioTelemetryStatGroups, run: v.runTelemetryStatGroups},
	}
}

// optInScenarioRuns lists VPP evidence scenarios selectable explicitly via
// `scenario <name>` that stay outside the seventeen default pure-VPP runs
// because they require additional image or host kernel prerequisites.
func (v *VPP) optInScenarioRuns() []vppEvidenceRunStep {
	return []vppEvidenceRunStep{
		{name: VPPScenarioIPsecVPPTunnel, run: v.runIPsecVPPTunnel},
		{name: VPPScenarioMemoryTunnels, run: v.runMemoryTunnels, fromMemory: true,
			kernel: interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*", "wireguard")},
		{name: VPPScenarioMemoryNoReadlink, run: v.runMemoryWithoutReadlink, fromMemory: true,
			kernel: interoplab.KernelCapabilitiesNone(), withoutReadlink: true},
	}
}

func (v *VPP) selectedScenarioRuns() ([]vppEvidenceRunStep, error) {
	all := v.scenarioRuns()
	if len(v.Scenarios) == 0 {
		return all, nil
	}
	selectable := append(slices.Clone(all), v.optInScenarioRuns()...)
	valid := make(map[string]struct{}, len(selectable))
	names := make([]string, 0, len(selectable))
	for _, step := range selectable {
		valid[step.name] = struct{}{}
		names = append(names, step.name)
	}
	wanted := make(map[string]struct{}, len(v.Scenarios))
	for _, name := range v.Scenarios {
		if _, ok := valid[name]; !ok {
			var tb textbuf.Buffer
			return nil, opererr.New(
				tb.Str("unknown VPP deployment scenario ").Quoted(name).String(),
				tb.Reset().Str("valid scenarios are: ").Join(names, ", ").String(),
				"pass declared names with `scenario <name>`, or omit `scenario` to run all seventeen default scenarios",
			)
		}
		wanted[name] = struct{}{}
	}
	selected := make([]vppEvidenceRunStep, 0, len(wanted))
	for _, step := range selectable {
		if _, ok := wanted[step.name]; ok {
			selected = append(selected, step)
		}
	}
	return selected, nil
}

func needsIPsecProbe(steps []vppEvidenceRunStep) bool {
	for _, step := range steps {
		if step.name == VPPScenarioIPsec {
			return true
		}
	}
	return false
}

// isExternalVPPScenario reports whether one scenario still relies on an
// externally started /run/vpp daemon rather than Ze's managed VPP bundle.
func isExternalVPPScenario(name string) bool {
	switch name {
	case VPPScenarioIPsec,
		VPPScenarioFIBStaleSweep,
		VPPScenarioTrafficInterface,
		VPPScenarioTrafficProtocol,
		VPPScenarioTrafficDSCP,
		VPPScenarioTrafficMultiClass,
		VPPScenarioFirewall,
		VPPScenarioFirewallNAT44:
		return true
	}
	return false
}

// needsExternalVPP reports whether any selected evidence step still relies on
// an externally started /run/vpp daemon rather than Ze's managed VPP bundle.
func needsExternalVPP(steps []vppEvidenceRunStep) bool {
	for _, step := range steps {
		if isExternalVPPScenario(step.name) {
			return true
		}
	}
	return false
}

func needsNAT44Probe(steps []vppEvidenceRunStep) bool {
	for _, step := range steps {
		if step.name == VPPScenarioFirewallNAT44 {
			return true
		}
	}
	return false
}

func needsFirewallWaitProbe(steps []vppEvidenceRunStep) bool {
	for _, step := range steps {
		if step.name == VPPScenarioFirewallLinksWait {
			return true
		}
		if step.name == VPPScenarioFirewallLinksWaitPPPoE {
			return true
		}
		if step.name == VPPScenarioFirewallLimitRate {
			return true
		}
	}
	return false
}

func needsIPsecVPPTunnel(steps []vppEvidenceRunStep) bool {
	for _, step := range steps {
		if step.name == VPPScenarioIPsecVPPTunnel {
			return true
		}
	}
	return false
}

// evidenceKernelCapabilities returns the host kernel capabilities required by
// the selected VPP evidence scenarios. Pure-VPP scenarios return
// KernelCapabilitiesNone so stock Linux hosts skip the probe; selecting
// ipsec-vpp-tunnel requires Linux IPsec XFRM capabilities for its kernel peer.
func evidenceKernelCapabilities(steps []vppEvidenceRunStep) interoplab.KernelCapabilities {
	if needsIPsecVPPTunnel(steps) {
		return interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*")
	}
	return interoplab.KernelCapabilitiesNone()
}

func needsNetns(steps []vppEvidenceRunStep) bool {
	if needsNAT44Probe(steps) {
		return true
	}
	if needsFirewallWaitProbe(steps) {
		return true
	}
	return needsIPsecVPPTunnel(steps)
}

// evidenceContainerSpec builds the detached container specification for VPP
// evidence runs. It adds SYS_ADMIN only when withNetns is true (required by
// firewall-nat44, firewall-links-wait, firewall-limit-rate, and
// ipsec-vpp-tunnel to run `ip netns add` inside the container), never
// --privileged, and leaves vppIface.containerSpec unchanged with NET_ADMIN
// alone.
func (v *VPP) evidenceContainerSpec(name, work string, withNetns bool) interoplab.DetachedContainer {
	spec := v.containerSpec(name, work)
	if withNetns {
		spec.Capabilities = append(slices.Clone(spec.Capabilities), bgpCapabilitySysAdmin)
	}
	return spec
}

func appendVPPScenario(report *VPPReport, scenario VPPScenarioReport) bool {
	report.Scenarios = append(report.Scenarios, scenario)
	return scenario.Verdict != VPPProofPass
}

const (
	// integrationTag admits the tests that run against a real VPP.
	integrationTag = "integration"
	// deploymentPackage is this package, which holds probes of its own.
	deploymentPackage = "./internal/le/test/deployment"
)

func (v *VPP) buildBinaries(steps []vppEvidenceRunStep) error {
	if err := buildDaemon(v.ctx, v.Tree, v.Goarch, v.Progress); err != nil {
		return err
	}
	// The container runs the harness as `le test peer`, from a linux le built
	// by linuxle's recipe. runBuild adds the go command and the linux
	// environment itself, so the recipe's leading "go" is dropped.
	tags, err := linuxle.Tags(v.Tree)
	if err != nil {
		return err
	}
	if err := v.runBuild(linuxle.Argv(tags, filepath.Join(v.Tree, vppLeRel(v.Goarch)))[1:],
		errors.New("building the linux le (./cmd/ze) failed")); err != nil {
		return err
	}
	if needsIPsecProbe(steps) {
		if err := v.runBuild([]string{
			leTestArea, "-c", goBuildTagsArg, "ze_core ze_vpp integration",
			"-o", filepath.Join(v.Tree, vppIPsecProbeRel(v.Goarch)),
			"./internal/component/ike/dataplane",
		}, errors.New("go test -c ./internal/component/ike/dataplane failed")); err != nil {
			return err
		}
		if err := v.runBuild([]string{
			leTestArea, "-c", goBuildTagsArg, integrationTag,
			"-o", filepath.Join(v.Tree, vppIPsecNumbersProbeRel(v.Goarch)),
			deploymentPackage,
		}, errors.New("go test -c ./internal/le/test/deployment failed for the IPsec numbers probe")); err != nil {
			return err
		}
	}
	if needsNAT44Probe(steps) {
		if err := v.runBuild([]string{
			leTestArea, "-c", goBuildTagsArg, integrationTag,
			"-o", filepath.Join(v.Tree, vppNAT44ProbeRel(v.Goarch)),
			deploymentPackage,
		}, errors.New("go test -c ./internal/le/test/deployment failed")); err != nil {
			return err
		}
	}
	if needsFirewallWaitProbe(steps) {
		if err := v.runBuild([]string{
			leTestArea, "-c", goBuildTagsArg, integrationTag,
			"-o", filepath.Join(v.Tree, vppFirewallWaitProbeRel(v.Goarch)),
			deploymentPackage,
		}, errors.New("go test -c ./internal/le/test/deployment failed for firewall-wait probe")); err != nil {
			return err
		}
	}
	return nil
}

func (v *VPP) runBuild(argv []string, failed error) error {
	out := ""
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == "-o" {
			out = argv[i+1]
			break
		}
	}
	if out != "" {
		if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(v.ctx, buildTimeout)
	defer cancel()

	build := exec.CommandContext(ctx, "go", argv...) //nolint:gosec // the argv is package data and manifest tags
	build.Dir = v.Tree
	build.Stdout = v.Progress
	build.Stderr = v.Progress
	var tb textbuf.Buffer
	build.Env = append(os.Environ(), "GOOS=linux", tb.Str("GOARCH=").Str(v.Goarch).String(), "CGO_ENABLED=0")
	if os.Getenv("GOCACHE") == "" {
		build.Env = append(build.Env, tb.Reset().Str("GOCACHE=").Str(gotoolchain.GoCache(v.Tree)).String())
	}
	if err := build.Run(); err != nil {
		return failed
	}
	return nil
}

func (v *VPP) writeEvidenceScratch(work string) error {
	if err := os.MkdirAll(filepath.Join(work, "ze"), 0o750); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(work, "startup.conf"), []byte(VPPStartupConfig), 0o644) //nolint:gosec // a scratch file VPP reads
}

func (v *VPP) query(container, command string) (string, error) {
	text, ok := v.vppctl(container, command)
	return requireVPPQuery(text, ok, command)
}

func requireVPPQuery(text string, ok bool, command string) (string, error) {
	if ok {
		return text, nil
	}
	var tb textbuf.Buffer
	return "", errors.New(tb.Str("vppctl ").Quoted(command).Str(" failed: ").Str(strings.TrimSpace(text)).String())
}

func (v *VPP) createLoopback(container string) (string, error) {
	text, err := v.query(container, "create loopback interface")
	if err != nil {
		return "", err
	}
	iface := parseVPPInterface(text)
	if _, err := v.query(container, vppCommand("set interface state", iface, "up")); err != nil {
		return "", err
	}
	interfaces, err := v.query(container, "show interface")
	if err != nil {
		return "", err
	}
	if !strings.Contains(interfaces, iface) {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("created VPP loopback ").Quoted(iface).
			Str(" not visible in show interface: ").Str(interfaces).String())
	}
	return iface, nil
}

func parseVPPInterface(text string) string {
	for token := range strings.FieldsSeq(text) {
		if !strings.HasPrefix(token, "loop") {
			continue
		}
		if _, err := strconv.Atoi(strings.TrimPrefix(token, "loop")); err == nil {
			return token
		}
	}
	return "loop0"
}

func parseVPPInterfaceIndex(text, iface string) (int, error) {
	for line := range strings.SplitSeq(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[0] != iface {
			continue
		}
		index, err := strconv.Atoi(fields[1])
		if err != nil {
			var tb textbuf.Buffer
			return 0, errors.New(tb.Str("interface ").Quoted(iface).Str(" has an invalid index in show interface: ").Str(text).String())
		}
		return index, nil
	}
	var tb textbuf.Buffer
	return 0, errors.New(tb.Str("interface ").Quoted(iface).Str(" has no index in show interface: ").Str(text).String())
}

func vppCommand(parts ...string) string {
	return textbuf.Join(parts, " ")
}

// vppLeRel answers where the linux le the container runs is written, relative
// to the checkout. The file MUST be named le: cmd/ze selects its personality
// from that name.
func vppLeRel(goarch string) string {
	return filepath.Join("tmp", "evidence", "bin", "linux-"+goarch, linuxle.Name)
}

// vppPeerCommand answers the command line of the harness peer inside the
// container, without its arguments. It is also the pattern that stops the
// peer, because a bare `le` would match every process whose command line
// holds those two letters.
func vppPeerCommand(goarch string) string {
	return "/src/" + filepath.ToSlash(vppLeRel(goarch)) + " test peer"
}

func vppIPsecProbeRel(goarch string) string {
	var tb textbuf.Buffer
	return filepath.Join("tmp", "evidence", "bin", tb.Str("ipsec-vpp-linux-").Str(goarch).String())
}

func vppEvidenceContainerName() string {
	var tb textbuf.Buffer
	return tb.Str("ze-vpp-evidence-").Int(int64(os.Getpid())).String()
}

func (v *VPP) freePort() (int, error) {
	var listen net.ListenConfig
	listener, err := listen.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close() //nolint:errcheck // the operating result is the allocated port
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("the free-port listener did not return a TCP address")
	}
	return addr.Port, nil
}

func passVPPCheck(check, detail string, evidence ...string) VPPCheck {
	return VPPCheck{Check: check, Verdict: VPPProofPass, Detail: detail, Evidence: evidence}
}

func failVPPCheck(check, detail, evidence string, seen *collector) VPPCheck {
	result := VPPCheck{Check: check, Verdict: VPPProofFail, Detail: detail}
	if evidence != "" {
		result.Evidence = tailLines(evidence)
	}
	if seen != nil {
		result.LogTail = seen.tailLines()
	}
	return result
}

func finishVPPScenario(scenario string, checks []VPPCheck) VPPScenarioReport {
	result := VPPScenarioReport{Scenario: scenario, Verdict: VPPProofFail, Checks: checks}
	if len(checks) == 0 {
		return result
	}
	result.Verdict = VPPProofPass
	for i := range checks {
		if checks[i].Verdict != VPPProofPass {
			result.Verdict = VPPProofFail
			break
		}
	}
	return result
}

func (v *VPP) awaitQuery(container, command string, want bool, timeout time.Duration, present func(string) bool) (bool, string, error) {
	deadline := time.Now().Add(timeout)
	last := ""
	for {
		text, err := v.query(container, command)
		if err != nil {
			return false, last, err
		}
		last = text
		if present(text) == want {
			return true, text, nil
		}
		if !time.Now().Before(deadline) {
			return false, last, nil
		}
		time.Sleep(vppQueryPoll)
	}
}

func (v *VPP) writeConfig(work, name, content string) error {
	directory := filepath.Join(work, "ze", name)
	if err := os.MkdirAll(directory, 0o750); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(directory, "ze.conf"), []byte(content), 0o644) //nolint:gosec // a scratch config ze reads
}

func (v *VPP) startEvidenceDaemon(container, configFile string, port int) (*running, *collector, error) {
	return v.startEvidenceDaemonWithEnv(container, configFile, port, nil)
}

func (v *VPP) startEvidenceDaemonWithEnv(container, configFile string, port int,
	extra []interoplab.EnvironmentVariable,
) (*running, *collector, error) {
	if err := v.checkDaemonsStopped(); err != nil {
		return nil, nil, err
	}
	if err := v.stageConfig(container, configFile); err != nil {
		return nil, nil, err
	}
	seen := newCollector(
		vppTrafficLogLine,
		vppFirewallLine,
		vppDaemonReadyLine,
		vppReloadCompleteLine,
		vppReloadErrorLine,
	)
	spec := v.evidenceDaemonExecWithEnv(container, configFile, port, extra)
	daemon, err := startWatchedExec(v.ctx, v.Docker, spec, "ze> ", seen, v.Progress)
	if err != nil {
		return nil, nil, err
	}
	// docker exec is a client, not the daemon's signal owner. Stop the exact
	// container command and let its exec client observe the real process exit.
	pattern := "^" + regexp.QuoteMeta(strings.Join(spec.Command, " ")) + "$"
	daemon.signal = func(signal syscall.Signal) error {
		_, err := v.Docker.ExecAttached(context.WithoutCancel(v.ctx), interoplab.ContainerExec{
			Container: container,
			Command:   []string{"pkill", "-" + strconv.Itoa(int(signal)), "-f", pattern},
			Timeout:   stopGrace,
		})
		return err
	}
	// Existing VPP state cannot prove that a replacement Ze process started.
	if !await(seen, vppDaemonReadyLine, daemon, v.vppReadyWait()) {
		v.stopVPPProcess(daemon, seen)
		return nil, nil, errors.New("VPP evidence daemon did not become ready: " + strings.Join(seen.tailLines(), "\n"))
	}
	if v.version == "" {
		if ver, ok := v.vppctl(container, "show version"); ok {
			v.version = strings.TrimSpace(ver)
		}
	}
	return daemon, seen, nil
}

// daemonBinary answers the path of the cross-compiled ze binary inside the
// container.
func (v *VPP) daemonBinary() string {
	if v.carried != nil {
		return vppMemoryZe
	}
	var tb textbuf.Buffer
	return tb.Str("/src/").Str(filepath.ToSlash(daemonRel(v.Goarch))).String()
}

// evidenceDaemonExec answers ze started on one evidence configuration, with
// the debug logging the scenario's verdict lines come from.
func (v *VPP) evidenceDaemonExec(container, configFile string, port int) interoplab.ContainerExec {
	binary := v.daemonBinary()
	config := filepath.Join(zeRunDir, configFile, "ze.conf")
	environ := []interoplab.EnvironmentVariable{
		{Name: "ZE_LOG_VPP", Value: zeLogInfo},
		{Name: "ZE_LOG_FIB_VPP", Value: zeLogDebug},
		{Name: "ZE_LOG_TRAFFIC", Value: zeLogDebug},
		{Name: "ZE_LOG_TRAFFIC_VPP", Value: zeLogDebug},
		{Name: "ZE_LOG_FIREWALL", Value: zeLogDebug},
		{Name: "ZE_LOG_FIREWALL_VPP", Value: zeLogDebug},
		{Name: "ZE_LOG_BGP", Value: zeLogInfo},
		{Name: zeConfigDirVariable, Value: filepath.Dir(config)},
		{Name: "ZE_BACKUP_DIRECTORY", Value: vppManagedBackupDir},
	}
	// With ZE_FOLDER ze takes VPP from those files, and never from memory.
	if v.carried == nil {
		environ = append(environ, interoplab.EnvironmentVariable{Name: zeFolderVariable, Value: vppManagedLocalFolder})
	}
	if port != 0 {
		environ = append(environ, interoplab.EnvironmentVariable{Name: "ZE_TEST_BGP_PORT", Value: strconv.Itoa(port)})
	}
	return interoplab.ContainerExec{
		Container: container, Command: []string{binary, zeStartSubcmd, config},
		Environment: environ, Interactive: true,
	}
}

// evidenceDaemonExecWithEnv answers ze started on one evidence configuration,
// with the debug logging the scenario's verdict lines come from and any extra
// scenario environment variables.
func (v *VPP) evidenceDaemonExecWithEnv(container, configFile string, port int,
	extra []interoplab.EnvironmentVariable,
) interoplab.ContainerExec {
	spec := v.evidenceDaemonExec(container, configFile, port)
	spec.Environment = append(spec.Environment, extra...)
	return spec
}

// killVPPProcess abruptly terminates proc with SIGKILL and awaits its exit,
// recording a stop failure only if the process survived SIGKILL.
func (v *vppIface) killVPPProcess(proc *running, seen *collector) {
	err := proc.killAwaitingExit(vppDaemonKillWait)
	seen.wait()
	if err == nil {
		return
	}
	v.recordStopFailure(err)
}

// stopVPPProcess is the stop contract of every daemon a VPP scenario starts:
// it answers only once the process has exited, so the next daemon never meets
// a predecessor that still owns the config store. ze's own stop can take many
// seconds while it finishes recording its boot configuration to a slow store
// (awaitBootRecordAtStop, cmd/ze/hub/config_source.go), so the SIGTERM wait is
// vppDaemonStopWait rather than the short default grace.
//
// A stop that did not end in a clean exit is kept in v.stopFailure, the first
// one only. checkDaemonsStopped answers it, and every daemon start and every
// scenario loop MUST call that, so the run fails naming the daemon. A deferred
// call has nowhere to return an error, which is why the failure is kept on v.
func (v *vppIface) stopVPPProcess(proc *running, seen *collector) {
	err := proc.stopAwaitingExit(vppDaemonStopWait, vppDaemonKillWait)
	seen.wait()
	if err == nil {
		return
	}
	v.recordStopFailure(err)
}

// recordStopFailure keeps err as the run's stop failure unless an earlier one
// is already kept: the first daemon that did not exit is the one that explains
// what followed.
func (v *vppIface) recordStopFailure(err error) {
	if v.stopFailure != nil {
		return
	}
	v.stopFailure = fmt.Errorf("ze daemon did not stop cleanly: %w; it may still own its config store, "+
		"so this run starts no further daemon. Its last output above shows what held the stop; "+
		"once that is fixed, rerun the `./le test deployment vpp` or `vpp-iface` action that failed", err)
}

// checkDaemonsStopped answers the first daemon stop that did not end in a
// clean exit, or nil. MUST be called before a daemon starts and after each
// scenario.
func (v *vppIface) checkDaemonsStopped() error {
	return v.stopFailure
}

func (v *VPP) waitDaemonLine(seen *collector, proc *running, line string) bool {
	return await(seen, line, proc, v.vppApplyWait())
}

func (v *VPP) vppApplyWait() time.Duration {
	if v.ScenarioWait > 0 {
		return v.ScenarioWait
	}
	return vppApplyWait
}
