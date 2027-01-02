// Design: docs/architecture/testing/interop.md -- native FreeRADIUS scenario selection, images, topology, and verdicts.
// Detail: checkers.go -- every typed observation this suite makes, on ze's side and on the server's.
// Related: docs/guide/radius.md -- the admin config surface these scenarios drive.
//
// This suite exists because every other RADIUS proof ze holds runs against a
// mock ze wrote. A mock built beside ze's encoder agrees with ze by
// construction, and ze now computes a CHAP digest a server must reproduce from
// its own stored password. Only a server ze did not write can disagree.
//
// It is its own suite rather than four more L2TP scenarios. The L2TP lab probes
// for the l2tp_ppp or pppol2tp kernel module and refuses to run without it
// (internal/le/interoplab/l2tp/l2tp.go, preflight), which is correct for a suite
// that carries PPP sessions. Admin login is ze's SSH listener, a UDP socket and
// a RADIUS server, so it declares no preflight and no kernel dependency at all.
package radius

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

const (
	// Action is the native action identity served by this callable runner.
	Action = "test integration/interop-radius"

	zeImage = "ze-radius-interop"

	zePeer     = "ze"
	serverPeer = "freeradius"

	scenarioPAP         = "radius-admin-pap-freeradius"
	scenarioCHAP        = "radius-admin-chap-freeradius"
	scenarioCHAPHashed  = "radius-admin-chap-hashed-freeradius"
	scenarioEAP         = "radius-admin-eap-freeradius"
	scenarioEAPUnsigned = "radius-admin-eap-unsigned-freeradius"
	scenarioPAPUnsigned = "radius-admin-pap-unsigned-freeradius"
	// scenarioPAPUnsignedLegacy is the same stripped Access-Accept on a server
	// row whose require-message-authenticator is false.
	scenarioPAPUnsignedLegacy = "radius-admin-pap-unsigned-legacy-freeradius"
	// scenarioLoginServiceRefused proves OD-1 option (d): a FreeRADIUS-accepted
	// admin is refused on the door system/authentication/radius/login-service
	// excludes (web) and admitted on a door it holds (ssh), with NAS-Port-Id
	// unchanged on the wire.
	scenarioLoginServiceRefused = "radius-admin-login-service-refused-freeradius"
	// scenarioLoginSourceAuto proves source-address auto sends NAS-Identifier
	// alone (no NAS-IP-Address) and FreeRADIUS accepts the login.
	scenarioLoginSourceAuto = "radius-login-source-auto"

	// nasIdentifier is the container hostname, and ze sends it as
	// NAS-Identifier (RFC 2865 Section 4.1) because radiusBackend.Build reads
	// os.Hostname(). The server records it, so a checker can tell a request ze
	// sent from a request anything else on the lab network sent.
	nasIdentifier = "ze-interop-nas"

	// labRoot is the directory holding the lab-wide FreeRADIUS configuration
	// every scenario mounts, plus the ze image definition.
	labDirectory = "test/interop-radius"

	// serverLogPath is where the lab's linelog module writes one line per
	// answered request. checkers.go reads it as the server's own record.
	serverLogPath = "/var/log/freeradius/ze-request.log"

	zeConfigTarget      = "/etc/ze/ze.conf"
	sshPort             = "2222"
	radiusLogLevelDebug = "debug"
)

// networkPrefix is this lab's own subnet. The BGP suite holds 172.30.0.0/24,
// L2TP 172.29.0.0/24 and IPsec 172.28.0.0/24, so a concurrent run of any of
// them cannot collide with this one. The scenario ze.conf files name
// 172.27.0.3 directly, which is what makes them readable as operator config.
var networkPrefix = netip.MustParsePrefix("172.27.0.0/24")

// Report is the structured result returned by the callable RADIUS interop gate.
type Report struct {
	interoplab.SuiteReport
}

// Text renders the native scenario and summary presentation.
func (r Report) Text() string {
	var out textbuf.Buffer
	out.SetColor(slogutil.UseColor(os.Stdout))
	color := textbuf.C
	out.Str("\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	out.Str(" Ze RADIUS Admin Interop Lab (FreeRADIUS)\n")
	out.Str("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n\n")
	if r.SetupError != "" {
		out.Str("  ").Colored(color.BoldRed).Str("✗ FAIL: ").Str(r.SetupError).
			Colored(color.Reset).Byte('\n')
	}
	for _, scenario := range r.Scenarios {
		out.Str("── ").Str(scenario.Name).Str(" ──\n")
		if scenario.Passed {
			out.Str("  ").Colored(color.BrightGreen).Str("✓ PASS").
				Colored(color.Reset).Str("\n\n")
			continue
		}
		out.Str("  ").Colored(color.BoldRed).Str("✗ FAIL: ").Str(scenario.Error).
			Colored(color.Reset).Str("\n\n")
	}
	out.Str("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	if r.Code == 0 {
		out.Colored(color.BrightGreen).Str("PASS  ").Int(int64(r.Passed)).
			Str(" scenario(s)").Colored(color.Reset).Byte('\n')
	} else {
		out.Colored(color.BoldRed).Str("FAIL  ").Int(int64(r.Passed)).Str(" passed, ").
			Int(int64(r.Failed)).Str(" failed: ").Join(r.FailedNames, " ").
			Colored(color.Reset).Byte('\n')
	}
	out.Str("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	return out.String()
}

// scenarioCheckerMap binds every scenario directory to its typed checker.
// Discover refuses a directory this map does not name, so a fixture added
// without a checker breaks the run instead of passing silently.
func scenarioCheckerMap(timeout time.Duration) map[string]interoplab.Checker {
	return map[string]interoplab.Checker{
		scenarioPAP:         checker(checkPAP, timeout),
		scenarioCHAP:        checker(checkCHAP, timeout),
		scenarioCHAPHashed:  checker(checkCHAPHashed, timeout),
		scenarioEAP:         checker(checkEAP, timeout),
		scenarioEAPUnsigned: checker(checkEAPUnsigned, timeout),
		scenarioPAPUnsigned: checker(checkPAPUnsigned, timeout),

		scenarioPAPUnsignedLegacy:   checker(checkPAPUnsignedLegacy, timeout),
		scenarioLoginServiceRefused: checker(checkLoginServiceRefused, timeout),
		scenarioLoginSourceAuto:     checker(checkLoginSourceAuto, timeout),
	}
}

// ScenarioNames returns every RADIUS interop scenario in lexical selection order.
func ScenarioNames() []string {
	names := make([]string, 0, len(scenarioCheckerMap(0)))
	for name := range scenarioCheckerMap(0) {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// setupFailure answers the report of a lab that never reached a scenario. The
// suite ran nothing, so it reports no scenario result at all rather than a
// scenario that failed: an empty Scenarios list and a SetupError is what tells
// the reader the peer was never contacted.
func setupFailure(err error) (Report, int) {
	var report Report
	report.SetupError = err.Error()
	report.Code = 1
	return report, 1
}

// Run resolves the checkout and invokes the native gate.
func Run() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		return setupFailure(err)
	}
	// SIGINT and SIGTERM cancel the run, so the teardown Suite.Run defers
	// runs rather than Go's default action leaving the containers behind.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report, code := RunAt(ctx, root, "")
	return report, code
}

// RunAt runs the selected FreeRADIUS scenarios against root.
// A non-empty selector names the one scenario to run and wins over RADIUS_INTEROP_SCENARIO;
// an empty one leaves the variable to choose.
func RunAt(ctx context.Context, root, selector string) (Report, int) {
	environment := interoplab.ReadEnvironment(interoplab.EnvironmentOptions{
		SelectorVariable: selectorVariable,
		SuffixVariable:   "ZE_RADIUS_INTEROP_SUFFIX",
		DefaultSuffix:    strconv.Itoa(os.Getpid()),
	})
	if selector != "" {
		environment.Selector = selector
	}
	return runAt(ctx, root, environment, interoplab.NewDocker())
}

func runAt(ctx context.Context, root string, environment interoplab.Environment, docker *interoplab.Docker) (Report, int) {
	suite, err := suiteFor(root, environment, docker)
	if err != nil {
		return setupFailure(err)
	}
	suiteReport := suite.Run(ctx)
	report := Report{SuiteReport: suiteReport}
	return report, suiteReport.Code
}

// suiteFor builds the complete suite without starting anything, so a test can
// assert the topology this lab declares.
func suiteFor(root string, environment interoplab.Environment, docker *interoplab.Docker) (interoplab.Suite, error) {
	scenarioRoot := filepath.Join(root, filepath.FromSlash(scenarioDirectory))
	sources, err := interoplab.Discover(scenarioRoot, environment.Selector, scenarioCheckerMap(environment.SessionTimeout))
	if err != nil {
		return interoplab.Suite{}, err
	}

	plans := make([]interoplab.ScenarioPlan, 0, len(sources))
	for _, source := range sources {
		plans = append(plans, scenarioPlan(root, environment.Suffix, source))
	}

	images, _, err := interoplab.ResolveImages(interoplab.ImageContext{Root: root},
		[]string{zeImage, interoplab.FreeRADIUSImageName})
	if err != nil {
		return interoplab.Suite{}, err
	}
	return interoplab.Suite{
		SuffixVariable:     environment.SuffixVariable,
		Docker:             docker,
		StagedZe:           interoplab.StagedZePath(root, LabBinaries()),
		KernelCapabilities: interoplab.KernelCapabilitiesNone(),
		// The only preflight this lab owns is the ze cross-compile. It loads
		// no kernel module, because nothing on the admin login path needs one;
		// Suite.Run still checks the daemon's kernel with the staged ze.
		Preflight: interoplab.StageBinaries(root, environment.NoBuild, LabBinaries()...),
		Images:    images,
		Scenarios: plans,
		NoBuild:   environment.NoBuild,
		Checkout:  root,
	}, nil
}

func scenarioPlan(root, suffix string, source interoplab.ScenarioSource) interoplab.ScenarioPlan {
	var tb textbuf.Buffer
	zeContainer := tb.Str("ze-radius-ze-").Str(suffix).String()
	serverContainer := tb.Reset().Str("ze-radius-server-").Str(suffix).String()
	networkName := tb.Reset().Str("ze-radius-").Str(suffix).String()
	return interoplab.ScenarioPlan{
		Source: source,
		Network: interoplab.NetworkSpec{
			Name:       networkName,
			Candidates: []interoplab.Subnet{{IPv4: networkPrefix}},
		},
		Containers: []string{zeContainer, serverContainer},
		// The server starts first so ze's first Access-Request meets a
		// listening socket rather than the retransmit path.
		Peers: []interoplab.PeerConfig{
			serverPeerConfig(root, source, serverContainer),
			zePeerConfig(source, zeContainer),
		},
	}
}

func serverPeerConfig(root string, source interoplab.ScenarioSource, container string) interoplab.PeerConfig {
	lab := filepath.Join(root, labDirectory)
	return interoplab.PeerConfig{
		Name:      serverPeer,
		Container: container,
		Image:     interoplab.FreeRADIUSImageName,
		Host:      3,
		Mounts: []interoplab.Mount{
			{Source: filepath.Join(lab, "clients.conf"), Target: "/etc/raddb/clients.conf", ReadOnly: true},
			{Source: filepath.Join(lab, "site-default"), Target: "/etc/raddb/sites-enabled/default", ReadOnly: true},
			{Source: filepath.Join(lab, "mods-ze-request-log"), Target: "/etc/raddb/mods-enabled/ze_request_log", ReadOnly: true},
			{Source: filepath.Join(source.Directory, "users"), Target: "/etc/raddb/mods-config/files/authorize", ReadOnly: true},
			// The relay radius-admin-eap-unsigned-freeradius starts, mounted in every
			// scenario because the mount is inert until a checker runs it.
			{Source: filepath.Join(lab, "unsigned-relay.pl"), Target: relayScript, ReadOnly: true},
		},
		// -X keeps the full request and reply on the container log, so a failed
		// scenario names what the server decoded rather than only that it said no.
		Command: []string{"radiusd", "-f", "-X"},
		Ready: &interoplab.ReadyProbe{
			// 0714 is 1812. The probe reads the listening socket rather than
			// sleeping, so a slow start delays the scenario instead of failing it.
			Command:  []string{"sh", "-c", "grep -q ':0714 ' /proc/net/udp"},
			Timeout:  90 * time.Second,
			Interval: time.Second,
		},
	}
}

func zePeerConfig(source interoplab.ScenarioSource, container string) interoplab.PeerConfig {
	configTarget := zeConfigTarget
	if source.Name == scenarioLoginServiceRefused {
		// StoreDir(configPath) derives the persistent store folder from
		// filepath.Dir(configPath), so placing ze.conf inside the pre-initialized
		// /var/lib/ze-web-store gives the web HTTPS listener its store for its
		// self-signed TLS certificate while leaving every other scenario untouched.
		configTarget = "/var/lib/ze-web-store/ze.conf"
	}
	return interoplab.PeerConfig{
		Name:      zePeer,
		Container: container,
		Image:     zeImage,
		Host:      2,
		// Only the input file is mounted; its writable, container-owned parent
		// isolates the database tree from the source checkout and other peers.
		Mounts: []interoplab.Mount{
			{Source: filepath.Join(source.Directory, "ze.conf"), Target: configTarget, ReadOnly: true},
		},
		Environment: []interoplab.EnvironmentVariable{
			// ze.log.ssh enables the Info "SSH auth success" line checkers.go
			// assertAuthSource reads; ze.log.aaa enables the RADIUS admin
			// authenticator logger; ze.log.daemon.startup enables the
			// ServerMonitor recovery Info line logged via buildAAABundle;
			// ze.log.radius covers the radius component's own logger.
			// ZE_LOG_LEVEL names a subsystem called "level" and leaves every
			// logger at WARN.
			{Name: "ze.log.ssh", Value: radiusLogLevelDebug},
			{Name: "ze.log.aaa", Value: radiusLogLevelDebug},
			{Name: "ze.log.daemon.startup", Value: radiusLogLevelDebug},
			{Name: "ze.log.radius", Value: radiusLogLevelDebug},
		},
		// The hostname is what ze sends as NAS-Identifier, so fixing it here
		// makes the server's record name ze rather than a container id.
		Arguments: []string{"--hostname", nasIdentifier},
		Command:   []string{"start", configTarget},
		Ready: &interoplab.ReadyProbe{
			Command:  []string{"sh", "-c", "ss -ltn | grep -q ':" + sshPort + " '"},
			Timeout:  90 * time.Second,
			Interval: time.Second,
		},
	}
}

// LabBinaries declares the one binary this lab stages into its Docker build
// context, which is what test/interop-radius/Dockerfile.ze copies in.
//
// The base is repofeaturetags.DaemonBase, so the lab daemon carries the same
// personality and the same features as every other build of this tree and a
// scenario cannot fail on a feature that was compiled out.
func LabBinaries() []interoplab.LabBinary {
	return []interoplab.LabBinary{
		{Name: "ze", Base: repofeaturetags.DaemonBase, Output: "bin/interop-radius/ze-linux"},
	}
}

// checker adapts a scenario body to the protocol-neutral Checker signature.
func checker(body func(context.Context, *scenarioLab) error, timeout time.Duration) interoplab.Checker {
	return func(ctx context.Context, check *interoplab.CheckContext) error {
		if check == nil || check.Lab == nil {
			return errors.New("RADIUS scenario received no lab")
		}
		return body(ctx, &scenarioLab{lab: check.Lab, timeout: timeout})
	}
}
