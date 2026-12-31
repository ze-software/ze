// Design: docs/architecture/testing/interop.md -- native L2TP interoperability gate.
// Related: checkers.go -- protocol-specific observations and assertions.
// Related: radiusmock/main.go -- independent RADIUS wire peer for scenario 04.
package l2tp

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/bngblaster"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	peerZe     = "ze"
	peerLAC    = "xl2tpd"
	peerFRR    = "frr"
	peerRadius = "radius"

	scenarioPPPIPv4             = "01-ppp-ipv4"
	scenarioBGPRedistribute     = "02-ppp-bgp-redistribute-frr"
	scenarioInitiator           = "03-ze-lac-xl2tpd-lns"
	scenarioRadiusAttrs         = "04-radius-acct-attrs"
	scenarioUnknownMandatoryAVP = "l2tp-unknown-mandatory-avp-xl2tpd"
	scenarioDNSResolver         = "dns-resolver-l2tp-subscriber"
	scenarioPPPCodeReject       = "ppp-code-reject-xl2tpd"
	scenarioLNSMRU              = "l2tp-lns-mru-xl2tpd"
	scenarioLNSOmittedMRU       = "l2tp-lns-omitted-mru-xl2tpd"
	scenarioLNSNegotiatedMRU    = "l2tp-lns-negotiated-mru-xl2tpd"
	scenarioLNSCHAPOnly         = "l2tp-lns-chap-only-xl2tpd"
	scenarioProxyMRU            = "l2tp-proxy-mru-transmit-cap"
	scenarioRadiusFixture       = "l2tp-radius-acct-wire-fixture"
	scenarioLCPRestart          = "lcp-restart-timer-pppd"
	scenarioIPv6CPRejectedByLNS = "l2tp-lns-pppd-ipv6cp-rejected-by-lns"
	scenarioNoIPRejectsIPCP     = "l2tp-lns-pppd-noip-rejects-ipcp"
	scenarioIPCPTerminateRedist = "l2tp-lns-pppd-ipcp-terminate-redistribute"
	// The two LCP renegotiation scenarios differ only in ze.conf's
	// reauth-interval (lcp_renegotiation.go).
	scenarioLCPRenegotiation       = "l2tp-renegotiation-xl2tpd"
	scenarioLCPRenegotiationReauth = "l2tp-renegotiation-reauth-xl2tpd"

	// relayFRRHost is FRR's host in the one topology that runs both the relay
	// and FRR. Both constructors default to host 4: the relay keeps it,
	// because its xl2tpd dials 172.29.0.4 as its LNS, and FRR moves here,
	// where that scenario's frr.conf and ze.conf place it.
	relayFRRHost = 6

	commandShow  = "show"
	commandLink  = "link"
	commandRoute = "route"
	commandType  = "type"
	commandL2TP  = "l2tp"
	commandVTYSH = "vtysh"
	commandCat   = "cat"

	// ipOptionDevice is the `ip` keyword that names a device: an argument of
	// `ip link show` and `ip addr show`, and a token of the route `ip` prints.
	ipOptionDevice = "dev"

	// The lab's Ze answers operator commands on the REST execute endpoint its
	// ze.conf opens, and a checker drives it with wget inside the Ze container:
	// quiet, the answer on stdout, the bearer token and JSON body the endpoint
	// requires.
	commandWget        = "wget"
	wgetQuietStdout    = "-qO-"
	zeRESTBearerHeader = "--header=Authorization: Bearer secret"
	zeRESTJSONHeader   = "--header=Content-Type: application/json"
	zeRESTExecuteURL   = "http://127.0.0.1:17012/api/v1/execute"

	// netAdminCapability is what a PPP over L2TP daemon needs beyond Docker's
	// default grants besides the PPP device (interoplab.PPPDeviceArguments):
	// NET_ADMIN for the L2TP Generic Netlink tunnels and sessions and for
	// PPPIOCNEWUNIT. The modules themselves are the host's: a lab container
	// never loads one (spec-lab-containers-least-privilege, D-7).
	netAdminCapability = "NET_ADMIN"

	// kernelCapL2TP and kernelCapL2TPPPP are the kernel capabilities standard
	// L2TP scenarios require from the Docker host.
	kernelCapL2TP    = "l2tp"
	kernelCapL2TPPPP = "l2tp-ppp"
)

// ScenarioNames returns every typed L2TP scenario in lexical selection order.
func ScenarioNames() []string {
	names := make([]string, 0, len(scenarioCheckerMap(0)))
	for name := range scenarioCheckerMap(0) {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Run resolves the repository root and reads the optional native selector.
func Run(ctx context.Context) interoplab.SuiteReport {
	root, err := lepath.Root()
	if err != nil {
		var tb textbuf.Buffer
		return interoplab.SuiteReport{
			SetupError: tb.Str("resolve repository root: ").Err(err).String(),
			Code:       1,
		}
	}
	return RunAt(ctx, root, "")
}

// RunAt runs the selected L2TP scenarios from an explicit repository tree.
func RunAt(ctx context.Context, root, selector string) interoplab.SuiteReport {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		var tb textbuf.Buffer
		return interoplab.SuiteReport{
			SetupError: tb.Str("resolve L2TP tree: ").Err(err).String(),
			Code:       1,
		}
	}
	environment := interoplab.ReadEnvironment(interoplab.EnvironmentOptions{
		SelectorVariable: selectorVariable,
		SuffixVariable:   "ZE_L2TP_INTEROP_SUFFIX",
		DefaultImage:     interoplab.FRRImage,
	})
	if strings.TrimSpace(selector) == "" {
		selector = environment.Selector
	}
	return runAt(ctx, absoluteRoot, selector, interoplab.NewDocker(), environment)
}

func runAt(ctx context.Context, root, selector string, docker *interoplab.Docker, environment interoplab.Environment) interoplab.SuiteReport {
	plans, standardFlow, err := plansAt(root, selector, environment)
	if err != nil {
		return interoplab.SuiteReport{SetupError: err.Error(), Code: 1}
	}
	if selector == "" {
		plans = slices.DeleteFunc(plans, func(plan interoplab.ScenarioPlan) bool {
			return plan.Source.Name == scenarioBNGBlaster && bngblaster.LeaveOut(plan.Source.Name, runtime.GOARCH, os.Stderr)
		})
	}

	images := imageBuilds(root, plans, environment.Image)
	binaries := binariesForImages(root, images)
	stage := interoplab.StageBinaries(root, environment.NoBuild, binaries...)
	suite := interoplab.Suite{
		SuffixVariable:     environment.SuffixVariable,
		Docker:             docker,
		Preflight:          stage,
		StagedZe:           interoplab.StagedZePath(root, binaries),
		KernelCapabilities: interoplab.KernelCapabilitiesNone(),
		Images:             images,
		Scenarios:          plans,
		NoBuild:            environment.NoBuild,
		Checkout:           root,
	}
	// The kernel probe runs FIRST where it runs at all: a machine with no
	// PPPoL2TP module cannot run this lab, and refusing it before the
	// cross-compile costs that machine nothing.
	if standardFlow {
		suite.Preflight = interoplab.Preflights(preflight(), stage)
	}
	return suite.Run(ctx)
}

func plansAt(root, selector string, environment interoplab.Environment) ([]interoplab.ScenarioPlan, bool, error) {
	scenariosRoot := filepath.Join(root, filepath.FromSlash(scenarioDirectory))
	sources, err := interoplab.Discover(scenariosRoot, selector, scenarioCheckerMap(environment.SessionTimeout))
	if err != nil {
		return nil, false, err
	}

	plans := make([]interoplab.ScenarioPlan, 0, len(sources))
	standardFlow := false
	for _, source := range sources {
		plan := scenarioPlan(root, source, environment)
		if scenarioRegistrations[source.Name].needsKernel {
			standardFlow = true
			plan.KernelCapabilities = []string{kernelCapL2TP, kernelCapL2TPPPP}
		}
		plans = append(plans, plan)
	}
	return plans, standardFlow, nil
}

func standardScenarioPlan(root string, source interoplab.ScenarioSource, environment interoplab.Environment) interoplab.ScenarioPlan {
	var tb textbuf.Buffer
	networkName := tb.Str("ze-l2tp-").Str(environment.Suffix).String()
	containers := []string{
		tb.Reset().Str("ze-l2tp-ze-").Str(environment.Suffix).String(),
		tb.Reset().Str("ze-l2tp-lac-").Str(environment.Suffix).String(),
		tb.Reset().Str("ze-l2tp-frr-").Str(environment.Suffix).String(),
		tb.Reset().Str("ze-l2tp-radius-").Str(environment.Suffix).String(),
		tb.Reset().Str("ze-l2tp-avp-relay-").Str(environment.Suffix).String(),
		tb.Reset().Str("ze-l2tp-knot-").Str(environment.Suffix).String(),
	}
	plan := interoplab.ScenarioPlan{
		Source: source,
		Network: interoplab.NetworkSpec{
			Name:       networkName,
			Candidates: []interoplab.Subnet{{IPv4: netip.MustParsePrefix("172.29.0.0/24")}},
		},
		Containers: containers,
	}
	plan.Prepare = func(ctx context.Context, prepared interoplab.PrepareContext) (interoplab.PreparedScenario, error) {
		return prepareScenario(ctx, root, source, environment, prepared.Network)
	}
	return plan
}

func prepareScenario(_ context.Context, root string, source interoplab.ScenarioSource, environment interoplab.Environment, network interoplab.Network) (interoplab.PreparedScenario, error) {
	directory := source.Directory
	zeConfig := filepath.Join(directory, "ze.conf")
	var cleanup func() error
	if source.Name == scenarioInitiator {
		rendered, remove, err := renderInitiatorConfig(root, directory, network)
		if err != nil {
			return interoplab.PreparedScenario{}, err
		}
		zeConfig = rendered
		cleanup = remove
	}

	ze := zePeer(environment.Suffix, zeConfig)
	if source.Name == scenarioInitiator {
		ze.Environment = append(ze.Environment,
			interoplab.EnvironmentVariable{Name: "ze.l2tp.skip-kernel-probe", Value: "true"},
			interoplab.EnvironmentVariable{Name: "ze.log.l2tp", Value: "debug"})
		ze.Ready.Command = []string{"sh", "-c",
			"ss -lun | grep -q ':17011 ' && ss -ltn | grep -q ':17012 '"}
	}
	lac := lacPeer(environment.Suffix, directory)
	peers := []interoplab.PeerConfig{ze}
	switch source.Name {
	case scenarioPPPIPv4:
		peers = append(peers, lac)
	case scenarioBGPRedistribute:
		peers = append(peers, frrPeer(root, environment.Suffix, directory), lac)
	case scenarioInitiator:
		peers = []interoplab.PeerConfig{lac, ze}
	case scenarioRadiusAttrs, scenarioLNSMRU, scenarioLNSOmittedMRU, scenarioLNSNegotiatedMRU, scenarioLNSCHAPOnly:
		peers = []interoplab.PeerConfig{radiusPeer(environment.Suffix), ze, lac}
	case scenarioProxyMRU, scenarioRadiusFixture:
		// The registered native LAC fixture runs inside Ze's container so it
		// shares the kernel PPP namespace whose installed MTU it measures.
		peers = []interoplab.PeerConfig{ze}
	case scenarioUnknownMandatoryAVP, scenarioPPPCodeReject, scenarioLCPRestart,
		scenarioIPv6CPRejectedByLNS, scenarioNoIPRejectsIPCP:
		// The relay observes control messages and PPP frames without
		// replacing xl2tpd's tunnel or pppd's negotiation.
		relay, err := avpRelayPeer(environment.Suffix, network)
		if err != nil {
			return interoplab.PreparedScenario{}, err
		}
		peers = []interoplab.PeerConfig{ze, relay, lac}
	case scenarioIPCPTerminateRedist:
		// The relay injects the IPCP Terminate-Request on the live session
		// while FRR, which peers with Ze as in 02-ppp-bgp-redistribute-frr,
		// reads the redistributed /32 leave and return.
		relay, err := avpRelayPeer(environment.Suffix, network)
		if err != nil {
			return interoplab.PreparedScenario{}, err
		}
		frr := frrPeer(root, environment.Suffix, directory)
		frr.Host = relayFRRHost
		peers = []interoplab.PeerConfig{ze, relay, frr, lac}
	case scenarioLCPRenegotiation, scenarioLCPRenegotiationReauth:
		// The relay injects one LCP Configure-Request on the live session
		// and forwards every frame, while the RADIUS peer, started first as
		// in 04-radius-acct-attrs, logs each Access-Request and accounting
		// record the renegotiation could cause.
		relay, err := avpRelayPeer(environment.Suffix, network)
		if err != nil {
			return interoplab.PreparedScenario{}, err
		}
		peers = []interoplab.PeerConfig{radiusPeer(environment.Suffix), ze, relay, lac}
	case scenarioDNSResolver:
		// The resolver listens on the pool gateway, an address the kernel
		// holds only while a PPP session is up; the resolver sets
		// IP_FREEBIND on its sockets, so the listener binds before the
		// first session with no sysctl. Its allow-from admits the pool.
		// Knot starts first, so the resolver's upstream is up.
		peers = []interoplab.PeerConfig{knotPeer(environment.Suffix, directory), ze, lac}
	default:
		if cleanup != nil {
			_ = cleanup()
		}
		return interoplab.PreparedScenario{}, fmt.Errorf("unsupported L2TP scenario %s", source.Name)
	}
	return interoplab.PreparedScenario{Peers: peers, Cleanup: cleanup}, nil
}

func zePeer(suffix, config string) interoplab.PeerConfig {
	// The file is read-only, while its parent belongs to this container and
	// stays writable for the database tree beside the explicit configuration.
	mounts := []interoplab.Mount{{Source: config, Target: "/etc/ze/ze.conf", ReadOnly: true}}
	var tb textbuf.Buffer
	return interoplab.PeerConfig{
		Name:         peerZe,
		Container:    tb.Str("ze-l2tp-ze-").Str(suffix).String(),
		Image:        imageZe,
		Host:         2,
		Mounts:       mounts,
		Capabilities: []string{netAdminCapability},
		Arguments:    interoplab.PPPDeviceArguments(),
		Environment: []interoplab.EnvironmentVariable{
			{Name: "ZE_LOG_L2TP", Value: "debug"},
			{Name: "ze.l2tp.auth.timeout", Value: "15s"},
		},
		Command: []string{"start", "/etc/ze/ze.conf"},
		Ready: &interoplab.ReadyProbe{
			Command:  []string{"sh", "-c", "ss -lun | grep -q ':1701 '"},
			Timeout:  30 * time.Second,
			Interval: time.Second,
		},
	}
}

// lacInitScript runs xl2tpd in the foreground as a child of the shell, then
// keeps the shell alive after xl2tpd exits, for the life of the lab. The trap
// forwards TERM to xl2tpd and waits for it to exit, so a container stop ends
// both promptly instead of waiting for Docker's kill timeout, because a shell
// as PID 1 has no default TERM action.
const lacInitScript = `trap 'kill -TERM $child 2>/dev/null; wait $child; exit 0' TERM INT
xl2tpd -D -c /etc/xl2tpd/xl2tpd.conf &
child=$!
wait $child
sleep 2147483647 &
wait $!`

func lacPeer(suffix, directory string) interoplab.PeerConfig {
	mounts := make([]interoplab.Mount, 0, 4)
	for _, file := range []struct{ source, target string }{
		{"xl2tpd.conf", "/etc/xl2tpd/xl2tpd.conf"},
		{"ppp-options", "/etc/ppp/options.l2tpd.client"},
		{"l2tp-secrets", "/etc/xl2tpd/l2tp-secrets"},
		{"options.xl2tpd", "/etc/ppp/options.xl2tpd"},
	} {
		source := filepath.Join(directory, file.source)
		if _, err := os.Stat(source); err == nil {
			mounts = append(mounts, interoplab.Mount{Source: source, Target: file.target, ReadOnly: true})
		}
	}
	var tb textbuf.Buffer
	return interoplab.PeerConfig{
		Name:         peerLAC,
		Container:    tb.Str("ze-l2tp-lac-").Str(suffix).String(),
		Image:        imageLAC,
		Host:         3,
		Mounts:       mounts,
		Capabilities: []string{netAdminCapability},
		Arguments:    interoplab.PPPDeviceArguments(),
		// A shell stays PID 1 and xl2tpd runs as its child, so a teardown that
		// stops xl2tpd (stopLACDaemon) leaves the container running for the
		// cleanup check. TERM to PID 1 (container stop) ends xl2tpd and exits.
		Command: []string{"sh", "-c", lacInitScript},
		Ready:   &interoplab.ReadyProbe{Command: []string{"pidof", "xl2tpd"}, Timeout: 15 * time.Second, Interval: time.Second},
	}
}

func frrPeer(root, suffix, directory string) interoplab.PeerConfig {
	var tb textbuf.Buffer
	container := tb.Str("ze-l2tp-frr-").Str(suffix).String()
	readyCommand := tb.Reset().Str(commandShow).Str(" bgp summary").String()
	return interoplab.PeerConfig{
		Name:      peerFRR,
		Container: container,
		Image:     imageFRR,
		Host:      4,
		Mounts: []interoplab.Mount{
			{Source: filepath.Join(directory, "frr.conf"), Target: "/etc/frr/frr.conf", ReadOnly: true},
			{Source: filepath.Join(root, "test", "interop-l2tp", "daemons"), Target: "/etc/frr/daemons", ReadOnly: true},
			{Source: filepath.Join(root, "test", "interop-l2tp", "vtysh.conf"), Target: "/etc/frr/vtysh.conf", ReadOnly: true},
		},
		// FRR's zebra and bgpd put CAP_SYS_ADMIN in their permitted set at start
		// (read at frr-10.5.3, at frr-10.3.1 and at frr-10.7.1, the tag of the
		// interoplab.FRRImage image the labs pin: zebra/main.c and
		// bgpd/bgp_main.c _caps_p: "ZCAP_NET_ADMIN,
		// ZCAP_SYS_ADMIN"), and lib/privs.c zprivs_caps_init exits when
		// cap_set_proc cannot raise it ("privs_init: initial cap_set_proc
		// failed"), which it cannot outside Docker's bounding set. NET_RAW and
		// NET_BIND_SERVICE, which they also ask for, are in Docker's default set.
		Capabilities: []string{"NET_ADMIN", "SYS_ADMIN"},
		Ready: &interoplab.ReadyProbe{
			Command:  []string{commandVTYSH, "-c", readyCommand},
			Timeout:  30 * time.Second,
			Interval: 2 * time.Second,
		},
	}
}

func radiusPeer(suffix string) interoplab.PeerConfig {
	var tb textbuf.Buffer
	return interoplab.PeerConfig{
		Name:      peerRadius,
		Container: tb.Str("ze-l2tp-radius-").Str(suffix).String(),
		Image:     imageRadius,
		Host:      5,
		Ready: &interoplab.ReadyProbe{
			Command:  []string{"sh", "-c", "grep -q ':0714 ' /proc/net/udp"},
			Timeout:  20 * time.Second,
			Interval: 500 * time.Millisecond,
		},
	}
}

// knotPeer is Knot DNS, authoritative for lab.example. and the upstream of
// Ze's LAN DNS resolver in dns-resolver-l2tp-subscriber. The image is the
// BGP lab's (test/interop/Dockerfile.knot), whose default command runs knotd.
func knotPeer(suffix, directory string) interoplab.PeerConfig {
	var tb textbuf.Buffer
	return interoplab.PeerConfig{
		Name:      peerKnot,
		Container: tb.Str("ze-l2tp-knot-").Str(suffix).String(),
		Image:     imageKnot,
		Host:      7,
		Mounts: []interoplab.Mount{
			{Source: filepath.Join(directory, "knot.conf"), Target: "/etc/knot/knot.conf", ReadOnly: true},
			{Source: filepath.Join(directory, "lab.example.zone"), Target: "/etc/knot/lab.example.zone", ReadOnly: true},
		},
		Ready: &interoplab.ReadyProbe{Command: []string{"pidof", "knotd"}, Timeout: 20 * time.Second, Interval: time.Second},
	}
}

// LabBinaries answers this lab's full staging inventory from image declarations.
// A run stages only its selected images' binaries, so ordinary scenarios never
// prepare the scale allocator overlay.
func LabBinaries() []interoplab.LabBinary {
	return binariesForImages("", interoplab.SuiteImages(imageOwner, interoplab.ImageContext{}))
}

// binariesForImages reuses the image registry's staging declarations. FRR is
// the sole external reference: its image comes from the run's environment.
func binariesForImages(root string, images []interoplab.ImageBuild) []interoplab.LabBinary {
	names := make([]string, 0, len(images))
	for index := range images {
		if images[index].Name != imageFRR {
			names = append(names, images[index].Name)
		}
	}
	_, binaries, err := interoplab.ResolveImages(interoplab.ImageContext{Root: root}, names)
	if err != nil {
		panic("BUG: L2TP build declares an unresolved image: " + err.Error())
	}
	return binaries
}

// standardImageBuilds answers the established plans' images: Ze and LAC always,
// each other registered image only when a scenario that needs it is planned,
// and FRR from the run's environment reference.
func standardImageBuilds(root string, plans []interoplab.ScenarioPlan, frrImage string) []interoplab.ImageBuild {
	needed := map[string]bool{imageZe: true, imageLAC: true}
	needFRR := false
	for index := range plans {
		name := plans[index].Source.Name
		needFRR = needFRR || name == scenarioBGPRedistribute || name == scenarioIPCPTerminateRedist
		needed[imageRadius] = needed[imageRadius] || name == scenarioRadiusAttrs ||
			name == scenarioLNSMRU || name == scenarioLNSOmittedMRU ||
			name == scenarioLNSNegotiatedMRU || name == scenarioLNSCHAPOnly ||
			name == scenarioLCPRenegotiation || name == scenarioLCPRenegotiationReauth
		needed[imageAVPRelay] = needed[imageAVPRelay] || name == scenarioUnknownMandatoryAVP ||
			name == scenarioPPPCodeReject || name == scenarioLCPRestart ||
			name == scenarioIPv6CPRejectedByLNS || name == scenarioNoIPRejectsIPCP ||
			name == scenarioIPCPTerminateRedist ||
			name == scenarioLCPRenegotiation || name == scenarioLCPRenegotiationReauth
		needed[imageKnot] = needed[imageKnot] || name == scenarioDNSResolver
	}
	builds := slices.DeleteFunc(interoplab.SuiteImages(imageOwner, interoplab.ImageContext{Root: root}),
		func(build interoplab.ImageBuild) bool { return !needed[build.Name] })
	if needFRR {
		builds = append(builds, interoplab.ImageBuild{Name: imageFRR, Tag: frrImage, Pull: true, Required: true})
	}
	return builds
}

func preflight() interoplab.PreflightCheck {
	return func(ctx context.Context, docker *interoplab.Docker) error {
		for _, key := range []string{"ZE_L2TP_SKIP_KERNEL_PROBE", "ze.l2tp.skip-kernel-probe"} {
			if _, exists := os.LookupEnv(key); exists {
				return fmt.Errorf("refusing to run with %s set; full proof must not skip the kernel probe", key)
			}
		}
		result, err := docker.RunOneShot(ctx, preflightContainer())
		if err != nil {
			return interoplab.PPPPreflightRunRefusal("L2TP", err)
		}
		return preflightRefusal(interoplab.ParsePreflight(result.Stdout))
	}
}

// preflightContainer probes the host kernel with the grants the lab's peers
// hold and nothing more, so it passes only where they can run: it loads no
// module, because a module it loaded would hide the host's missing setup. The
// shared PPP device probe runs first, then the two L2TP probes. RunOneShot
// names the container, so the probe passes no --name of its own: a second
// one would win, and the remove-by-name after a cancel would then miss.
func preflightContainer() interoplab.OneShotContainer {
	arguments := append([]string{"--cap-add", netAdminCapability}, interoplab.PPPDeviceArguments()...)
	return interoplab.OneShotContainer{
		Image:     interoplab.PPPProbeImage,
		Arguments: arguments,
		Command: []string{"sh", "-c",
			interoplab.PPPDeviceProbe + "; " +
				"apk add --no-cache -q iproute2 > /dev/null 2>&1 && " +
				"echo L2TP_PPP=$(test -d /sys/module/l2tp_ppp -o -d /sys/module/pppol2tp -o -f /proc/net/pppol2tp && echo ok || echo missing); " +
				"echo IP_L2TP=$(ip l2tp show tunnel > /dev/null 2>&1 && echo ok || echo missing)"},
		Timeout: 120 * time.Second,
	}
}

// preflightRefusal names each part of PPP over L2TP the host kernel lacks and
// the host command that loads it, or answers nil when nothing is missing.
func preflightRefusal(checks map[string]string) error {
	missing := make([]string, 0, 3)
	if device, absent := interoplab.PPPDeviceMissing(checks); absent {
		missing = append(missing, device)
	}
	if checks["L2TP_PPP"] != "ok" {
		missing = append(missing, "PPP over L2TP (module l2tp_ppp)")
	}
	if checks["IP_L2TP"] != "ok" {
		missing = append(missing, "L2TP Generic Netlink (module l2tp_netlink)")
	}
	if len(missing) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	message := tb.Str("the host kernel cannot run the L2TP lab: it lacks ").Join(missing, ", ").
		Str(".\nLab containers never load kernel modules, so the host must provide them.\n").
		Str("Load them on the Docker host, then run the lab again:\n").
		Str("  sudo modprobe -a ppp_generic l2tp_ppp l2tp_netlink").String()
	return errors.New(message)
}

func renderInitiatorConfig(root, directory string, network interoplab.Network) (string, func() error, error) {
	configPath := filepath.Join(directory, "ze.conf")
	config, err := os.ReadFile(configPath) // #nosec G304 -- configPath is inside the discovered, repository-owned L2TP scenario fixture.
	if err != nil {
		return "", nil, fmt.Errorf("read initiator config: %w", err)
	}
	peerAddress, err := addressAtHost(network.IPv4, 3)
	if err != nil {
		return "", nil, err
	}
	oldLine := "\t\taddress 127.0.0.1"
	var tb textbuf.Buffer
	newLine := tb.Str("\t\taddress ").Addr(peerAddress).String()
	if strings.Count(string(config), oldLine) != 1 {
		return "", nil, errors.New("initiator config must contain exactly one xl2tpd address")
	}
	rendered := []byte(strings.Replace(string(config), oldLine, newLine, 1))
	scratchRoot := filepath.Join(root, "tmp", interoplab.RenderedConfigDirectory)
	if err := os.MkdirAll(scratchRoot, 0o750); err != nil {
		return "", nil, fmt.Errorf("create rendered config directory: %w", err)
	}
	directoryRendered, err := os.MkdirTemp(scratchRoot, "ze-l2tp-03-")
	if err != nil {
		return "", nil, fmt.Errorf("create initiator config directory: %w", err)
	}
	remove := func() error { return os.RemoveAll(directoryRendered) }
	path := filepath.Join(directoryRendered, "ze.conf")
	if err := os.WriteFile(path, rendered, 0o600); err != nil {
		_ = remove()
		return "", nil, fmt.Errorf("write initiator config: %w", err)
	}
	return path, remove, nil
}

func addressAtHost(prefix netip.Prefix, host byte) (netip.Addr, error) {
	if !prefix.IsValid() || !prefix.Addr().Is4() || prefix.Bits() != 24 {
		return netip.Addr{}, errors.New("L2TP scenario requires an IPv4 /24")
	}
	octets := prefix.Masked().Addr().As4()
	octets[3] = host
	return netip.AddrFrom4(octets), nil
}
