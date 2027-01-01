// Design: docs/architecture/core-design.md -- the deployment area, as one command
// Detail: l2tp.go -- the L2TP peer proof this table reaches
// Detail: vppiface.go -- the VPP interface proof this table reaches
// Detail: vppevidence.go -- the seventeen real VPP deployment scenarios
// Detail: l2tpppp.go -- the on-host L2TP PPP proof this table reaches
// Detail: l2tpdiag.go -- the two gateless native L2TP diagnostics
//
// actions.go is the table. The dispatch, the listing, the help line and the two
// refusals are internal/le/le/action, which every ported area shares.
//
// The gate names are the family: ze-deployment-l2tp-test, -vpp-test,
// -vpp-iface-test and the rest all begin ze-deployment-, so each verb is that
// name with the area's prefix removed and every new proof is one row here.

package testdeployment

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/ze-software/ze/internal/core/opererr"
	interopl2tp "github.com/ze-software/ze/internal/le/interoplab/l2tp"
	interoppppoe "github.com/ze-software/ze/internal/le/interoplab/pppoe"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// area is the name this command is typed as, and the prefix leaction removes
// from each gate name to derive its verb.
const area = "test deployment"

// doesRun is the vocabulary verb every suite name of this area performs.
const doesRun = "run"

// vppScenarioKeyword names the repeatable scenario selector on `test deployment vpp`.
const vppScenarioKeyword = "scenario"

func vppParameters() []leaction.Parameter {
	return []leaction.Parameter{
		{
			Keyword:     vppScenarioKeyword,
			Kind:        leaction.KindString,
			Value:       "name",
			Requirement: leaction.Optional,
			Repeat:      true,
			Help:        "run only the named scenario; repeat for several",
		},
	}
}

var actions = leaction.New(area,
	leaction.Action{Verb: "l2tp", Does: doesRun, Summary: "test the L2TP control session against a peer", Why: "the L2TP control session against an external peer." +
		" Needs Docker and the host's /dev/ppp",
		Answer: signalRooted(runL2TPAt)},
	leaction.Action{Verb: "l2tp-ppp", Does: doesRun, Summary: "test L2TP PPP and NCP end to end on the host", Why: "the full L2TP PPP/NCP path on the host: LCP, IPCP, a kernel PPP" +
		" interface at each end, a dataplane ping and a clean teardown." +
		" Needs Linux root, xl2tpd, pppd, ping and PPPoL2TP kernel support",
		Answer: signalRooted(runL2TPPPPAt)},
	leaction.Action{Verb: L2TPScaleAction, Does: doesRun, Summary: "run the loopback L2TP scale registry", Why: "the native loopback L2TP scale registry: 2,000 sessions," +
		" clean teardown, pool exhaustion, and delayed RADIUS." +
		" L2TP_SCALE_SCENARIO=<name> runs one scenario",
		Answer: runL2TPScaleHere},
	leaction.Action{Verb: "gokrazy-l2tp-ppp", Does: doesRun, Summary: "test L2TP PPP on the gokrazy appliance image", Why: "the same L2TP PPP/NCP path proven on the gokrazy appliance image" +
		" rather than on a dev host. Needs Linux root, QEMU, dnsmasq," +
		" xl2tpd, pppd and PPPoL2TP kernel support",
		Answer: signalRooted(runGokrazyL2TPAt)},
	leaction.Action{Verb: "vpp-iface", Does: doesRun, Summary: "test VPP interface features against a real daemon", Why: "the VPP interface features against a real daemon: tunnels, mirror," +
		" wireguard, LCP. Needs Docker and the host's /dev/net/tun and /dev/vhost-net",
		Answer: signalRooted(runVPPIfaceAt)},
	leaction.Action{
		Verb:    "vpp",
		Does:    doesRun,
		Summary: "test ze driving a real VPP daemon",
		Why: "ze driving a real VPP daemon, not a fake channel. Pass `scenario <name>`" +
			" one or more times to run a subset in declaration order; omit it to run all seventeen." +
			" Needs Docker and the host's /dev/net/tun and /dev/vhost-net",
		Parameters: vppParameters(),
		AnswerArgs: runVPPHere,
	},
	leaction.Action{
		Verb:    vppBundleVerb,
		Does:    doesRun,
		Summary: "run the cached VPP bundle across Linux container distros",
		Why: "unpack the cached self-contained VPP bundle and run it via its bundled loader across Alpine, Debian, Ubuntu (root and uid 1000), and Rocky Linux containers. " +
			"Needs Docker, `/dev/net/tun`, and `/dev/vhost-net`",
		Answer: signalRooted(runVPPBundleAt),
	},
	leaction.Action{
		Verb:    vppDirectStartVerb,
		Does:    doesRun,
		Summary: "check that systemd's VPP runs from the ze binary",
		Why: "read, on a Linux server whose installed ze runs real VPP, what that VPP was started from. " +
			"Changes nothing on the host. Needs systemd and root",
		Answer: signalRooted(runVPPDirectStartAt),
	},
	leaction.Action{
		Verb:       l2tpPPPoXDiagnosticName,
		Does:       doesRun,
		Summary:    "diagnose the netlink socket, PPPoX and PPP ioctl path",
		Why:        "the native Linux netlink socket, PPPoX and PPP ioctl path. Leaves created L2TP objects for inspection",
		Parameters: pppoxDiagnosticParameters(),
		AnswerArgs: runL2TPPPoXDiagnosticHere,
	},
	leaction.Action{
		Verb:       l2tpTunnelDiagnosticName,
		Does:       doesRun,
		Summary:    "diagnose L2TPv3 tunnel creation in the kernel",
		Why:        "the native Linux protocol-v3 L2TP tunnel create and kernel dump. Leaves the tunnel for inspection",
		Parameters: tunnelDiagnosticParameters(),
		AnswerArgs: runL2TPTunnelDiagnosticHere,
	},
	leaction.Action{Verb: "docker-l2tp-ppp", Does: doesRun, Summary: "test L2TP PPP in a peer-isolated Docker lab", Why: "the same L2TP PPP/NCP path in a peer-isolated Docker lab. Needs" +
		" PPPoL2TP support in the Docker host kernel",
		Answer: signalRooted(runDockerL2TPAt)},
	leaction.Action{Verb: "docker-pppoe-accel", Does: doesRun, Summary: "test the PPPoE client against accel-ppp in Docker", Why: "Ze's PPPoE client against a real accel-ppp access concentrator in a" +
		" Docker lab. Needs PPPoE support in the Docker host kernel",
		Answer: signalRooted(runDockerPPPoEAt)},
	leaction.Action{
		Verb:    composeActionName,
		Does:    doesRun,
		Summary: "test Compose container persistence across recreation",
		Why: "walk the Docker guide's Compose journey: ze init and config import on the named volume, up," +
			" an SSH editor commit, down, up again, then require the same login, host key and committed change." +
			" image <tag> runs a loaded image (a tagged preview image) instead of building deploy/docker/Dockerfile" +
			" from the checkout. Two counterfactuals must each answer FAIL, and only one at a time:" +
			" break-volume mounts no volume at the store path and fails at import; break-commit imports" +
			" deploy/docker/ze.conf again between the containers and fails at second-login." +
			" The live run drops the published 179:179, so it proves persistence only; the ports," +
			" capabilities and network settings are a file-against-guide check (TestComposeFileMatchesTheDockerGuide)." +
			" Needs Docker with the Compose plugin",
		Parameters: composeParameters(),
		AnswerArgs: runComposeHere,
	},
	leaction.Action{
		Verb:    "vpn-kernel",
		Does:    doesRun,
		Summary: "prove five ESP transforms and WireGuard on the Docker host",
		Why: "run AES-GCM, AES-CBC/SHA256, ChaCha20-Poly1305, 3DES/SHA1 and NULL/SHA256 against" +
			" strongSwan, plus a WireGuard ping and guest module-loading assertions." +
			" Use test qemu vpn-kernel for Ze guest provenance and isolated preparation",
		Answer: signalRooted(runVPNKernelAt),
	},
	leaction.Action{
		Verb:    "ipsec-mobike",
		Does:    doesRun,
		Summary: "test MOBIKE movement against strongSwan",
		Why: "prove both MOBIKE initiator and responder address movement against packaged strongSwan" +
			" in private Linux namespaces, retaining IKE/Child identities and encrypted traffic",
		Parameters: []leaction.Parameter{
			{Keyword: "daemon", Kind: leaction.KindPath, Help: "the prebuilt ze binary under test", Value: "prebuilt-ze-path", Requirement: leaction.Required},
			{Keyword: "charon", Kind: leaction.KindPath, Help: "the strongSwan charon binary to use", Value: "path", Requirement: leaction.Optional},
			{Keyword: "swanctl", Kind: leaction.KindPath, Help: "the swanctl binary to use", Value: "path", Requirement: leaction.Optional},
		},
		AnswerArgs: runIPsecMOBIKEHere,
	},
)

// signalRooted gives each process-owning verb the checkout and one context
// SIGINT or SIGTERM cancels. The verb MUST join its owned processes and finish
// its deferred cleanup before returning.
func signalRooted(run func(context.Context, string) (any, int)) func() (any, int) {
	return func() (any, int) {
		root, err := lepath.Root()
		if err != nil {
			leaction.ReportError(err)
			return nil, 1
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return run(ctx, root)
	}
}

func runDockerL2TPAt(ctx context.Context, root string) (any, int) {
	report := interopl2tp.RunAt(ctx, root, "")
	return report, report.Code
}

func runDockerPPPoEAt(ctx context.Context, root string) (any, int) {
	report := interoppppoe.RunAt(ctx, root, interoppppoe.Options{})
	return report, report.Code
}

// Actions answers the command surface as data, so the listing, the Subs line
// help renders, and the test that checks them all read one table.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le test deployment` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }

// proofRun is one deployment proof run: *L2TP, *vppIface and *VPP. The
// answer functions take it rather than the concrete run, so a test reads the
// answer a run's error produces without building a daemon.
type proofRun[R any] interface {
	Run(ctx context.Context) (R, error)
}

// runL2TPAt proves L2TP over the checkout at root.
func runL2TPAt(ctx context.Context, root string) (any, int) {
	return runL2TP(ctx, NewL2TP(root))
}

// runL2TP answers the proof over one run. A step that could not be performed is
// an error and answers 1 with no verdict; a session that did not establish is
// the verdict, and it answers 1 with the daemon's last lines behind it. A
// container the run could not remove answers 1 whatever the verdict.
func runL2TP(ctx context.Context, run proofRun[L2TPReport]) (any, int) {
	report, err := run.Run(ctx)
	if err != nil {
		return notReached(err, report.Container, report.ContainerRemoval)
	}
	return report, l2tpExitCode(report)
}

// l2tpExitCode is the verdict of a run that reached one.
func l2tpExitCode(report L2TPReport) int {
	if !report.Established {
		return 1
	}
	if report.ContainerRemoval != "" {
		return 1
	}
	return 0
}

func runL2TPScaleHere() (any, int) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report, code := runL2TPScale(ctx, l2tpScaleOptions())
	return report, code
}

// runL2TPPPPAt proves the native PPP path under the originating signal root.
func runL2TPPPPAt(ctx context.Context, root string) (any, int) {
	return runL2TPPPP(ctx, NewL2TPPPP(root))
}

// runL2TPPPP answers the proof over one run. It uses the same terms as the
// container L2TP proof. A step that cannot be performed is an error. A step in
// the path that did not happen is the verdict.
func runL2TPPPP(ctx context.Context, run *L2TPPPP) (any, int) {
	report, err := run.Run(ctx)
	if err != nil {
		return notReached(err, "", "")
	}
	if !report.Proven {
		return report, 1
	}
	return report, 0
}

// runGokrazyL2TPAt proves the L2TP PPP path against the appliance image built
// from the checkout at root, under the verb's signal root ctx.
func runGokrazyL2TPAt(ctx context.Context, root string) (any, int) {
	return runGokrazyL2TP(ctx, newGokrazyL2TP(root))
}

// runGokrazyL2TP answers the proof over one run. It uses the same terms as its
// on-host sibling. A step that cannot be performed, or a run the signal root
// stopped, is an error and answers 1 with no verdict (notReached): the
// appliance proof starts no container, so nothing is left to name. A step in
// the path that did not happen is the verdict.
func runGokrazyL2TP(ctx context.Context, run proofRun[GokrazyL2TPReport]) (any, int) {
	report, err := run.Run(ctx)
	if err != nil {
		return notReached(err, "", "")
	}
	if !report.Proven {
		return report, 1
	}
	return report, 0
}

// runVPPIfaceAt proves the VPP interface features over the checkout at root.
func runVPPIfaceAt(ctx context.Context, root string) (any, int) {
	return runVPPIface(ctx, newVPPIface(root))
}

// runVPPIface answers the proof over one run. It uses the same terms as the L2TP
// proof. A step that cannot be performed is an error. A feature that VPP never
// showed is the verdict.
func runVPPIface(ctx context.Context, run proofRun[VPPIfaceReport]) (any, int) {
	report, err := run.Run(ctx)
	if err != nil {
		return notReached(err, report.Container, report.ContainerRemoval)
	}
	if !report.Passed {
		return report, 1
	}
	if report.ContainerRemoval != "" {
		return report, 1
	}
	return report, 0
}

// runVPPHere proves the selected VPP deployment scenarios (all seventeen when none
// are named) over the checkout under one signal root.
func runVPPHere(args leaction.Arguments) (any, int) {
	scenarios := args.Values(vppScenarioKeyword)
	var check VPP
	check.Scenarios = scenarios
	if _, err := check.selectedScenarioRuns(); err != nil {
		leaction.ReportError(err)
		return nil, composeUsageExit
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the VPP deployment proof cannot find the Ze checkout",
			"it builds ze and le from the checkout to drive VPP inside the container",
			"change to the Ze checkout, then run `./le test deployment vpp`"))
		return nil, 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	run := newVPP(root)
	run.Scenarios = scenarios
	return runVPP(ctx, run)
}

// runVPP maps the report and operating error onto the action exit code, in
// the same terms as the L2TP proof: an operating error answers 1 with no
// verdict, and a claim VPP disproved is the verdict.
func runVPP(ctx context.Context, run proofRun[VPPReport]) (any, int) {
	report, err := run.Run(ctx)
	if err != nil {
		return notReached(err, report.Container, report.ContainerRemoval)
	}
	return report, vppExitCode(report.Passed && report.ContainerRemoval == "", nil)
}

func vppExitCode(passed bool, err error) int {
	if err != nil {
		return 1
	}
	if !passed {
		return 1
	}
	return 0
}

// notReached answers a proof run that returned an error: it reports the error
// and answers 1 with a payload that carries no verdict, only the container
// removal the operator may still owe (proofNotReached).
func notReached(err error, container, removal string) (any, int) {
	leaction.ReportError(err)
	return proofNotReached{Container: container, ContainerRemoval: removal}, 1
}

// runL2TPPPoXDiagnosticHere validates every selector before the Linux path can
// create a socket, load a module, or send a netlink request.
func runL2TPPPoXDiagnosticHere(args leaction.Arguments) (any, int) {
	options, err := parsePPPoXDiagnosticArguments(args)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return runL2TPPPoXDiagnostic(options)
}

func runL2TPPPoXDiagnostic(options l2tpDiagnosticOptions) (l2tpDiagnosticReport, int) {
	report, err := executeL2TPPPoXDiagnostic(options)
	reportL2TPDiagnosticError(err)
	return report, diagnosticExitCode(report.Verdict, err)
}

// runL2TPTunnelDiagnosticHere validates the six protocol-v3 selectors before
// the Linux path resolves the generic netlink family.
func runL2TPTunnelDiagnosticHere(args leaction.Arguments) (any, int) {
	options, err := parseTunnelDiagnosticArguments(args)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return runL2TPTunnelDiagnostic(options)
}

func runL2TPTunnelDiagnostic(options l2tpDiagnosticOptions) (l2tpDiagnosticReport, int) {
	report, err := executeL2TPTunnelDiagnostic(options)
	reportL2TPDiagnosticError(err)
	return report, diagnosticExitCode(report.Verdict, err)
}
