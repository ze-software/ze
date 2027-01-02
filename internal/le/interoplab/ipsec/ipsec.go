// Design: docs/architecture/testing/interop.md -- native strongSwan scenario selection, images, topology, and verdicts.
// Detail: checkers.go and helpers.go carry every typed protocol observation.
// Related: test/interop-ipsec/parity_test.go pins the complete fixture population.
package ipsec

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/test/labconfig"
)

const (
	// Action is the native action identity served by this callable runner.
	Action = "test integration/interop-ipsec"

	zeImage   = "ze-ipsec-interop"
	swanImage = "ze-ipsec-strongswan"
	natImage  = "ze-ipsec-nat"

	// capabilityNetAdmin is the one capability beyond Docker's default set every
	// peer of this lab needs: XFRM state and policy, addresses, routes, rules and
	// netfilter NAT are all netlink socket or iptables writes CAP_NET_ADMIN admits.
	// Raw sockets (rawprobe, ping -M do) are CAP_NET_RAW, which Docker grants.
	capabilityNetAdmin = "NET_ADMIN"

	// capabilityBPF is the second capability the Ze peer holds: `vpn ipsec
	// application-override` defaults to deny, and the guard that enforces it is a
	// cgroup setsockopt BPF program, which the kernel loads only for CAP_BPF and
	// attaches only for CAP_NET_ADMIN (internal/component/ike/dataplane,
	// override_guard_linux.go). Without it every IPsec apply in the lab fails.
	capabilityBPF = "BPF"

	zePasswordHash = "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO" // #nosec G101 -- published bcrypt hash for the fixture-only testpass account, not a secret.

	// swanLabConfig holds the charon settings every strongSwan peer in this lab
	// needs, and today that is one: bypass-lan off, without which the PASS shunt
	// for the lab subnet outranks the Child SA policy and no scenario can observe
	// protected traffic. It sorts BEFORE a scenario's own 99-interop.conf, so a
	// scenario drop-in still composes with it.
	swanLabConfig = "strongswan-lab.conf"
	swanLabTarget = "/etc/strongswan.d/98-lab.conf"
)

var networkPrefix = netip.MustParsePrefix("172.28.0.0/24")

// Report is the structured result returned by the callable IPsec gate.
type Report struct {
	interoplab.SuiteReport
}

// Text renders the native scenario and summary presentation.
func (r Report) Text() string {
	var out textbuf.Buffer
	out.SetColor(slogutil.UseColor(os.Stdout))
	color := textbuf.C
	out.Str("\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	out.Str(" Ze IPsec Interop Lab\n")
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
		} else {
			out.Str("  ").Colored(color.BoldRed).Str("✗ FAIL: ").Str(scenario.Error).
				Colored(color.Reset).Str("\n\n")
		}
		for _, cleanup := range scenario.CleanupErrors {
			out.Str("  cleanup: ").Str(cleanup).Byte('\n')
		}
	}
	for _, cleanup := range r.CleanupErrors {
		out.Str("  image cleanup: ").Str(cleanup).Byte('\n')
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

// LabBinaries answers the binaries this lab's registered images copy into their
// build contexts. The same declarations serve suites that reuse these images.
func LabBinaries() []interoplab.LabBinary {
	images := interoplab.SuiteImages(imageOwner, interoplab.ImageContext{})
	names := make([]string, 0, len(images))
	for index := range images {
		names = append(names, images[index].Name)
	}
	_, binaries, err := interoplab.ResolveImages(interoplab.ImageContext{}, names)
	if err != nil {
		panic("BUG: IPsec build declares an unresolved image: " + err.Error())
	}
	return binaries
}

// Run resolves the checkout and invokes the native gate.
func Run() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		report := Report{SetupError: err.Error(), Code: 1}
		return report, 1
	}
	// SIGINT and SIGTERM cancel the run, so the teardown Suite.Run defers
	// runs rather than Go's default action leaving the containers behind.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report, code := RunAt(ctx, root, "")
	return report, code
}

// RunAt runs the selected strongSwan scenarios against root.
// A non-empty selector names the one scenario to run and wins over IPSEC_INTEROP_SCENARIO;
// an empty one leaves the variable to choose.
func RunAt(ctx context.Context, root, selector string) (Report, int) {
	environment := interoplab.ReadEnvironment(interoplab.EnvironmentOptions{
		SelectorVariable: selectorVariable,
		SuffixVariable:   "ZE_IPSEC_INTEROP_SUFFIX",
		DefaultImage:     interoplab.FRRImage,
		DefaultSuffix:    strconv.Itoa(os.Getpid()),
	})
	if selector != "" {
		environment.Selector = selector
	}
	return runAt(ctx, root, environment, interoplab.NewDocker())
}

func runAt(ctx context.Context, root string, environment interoplab.Environment, docker *interoplab.Docker) (Report, int) {
	scenarioRoot := filepath.Join(root, filepath.FromSlash(scenarioDirectory))
	sources, err := interoplab.Discover(scenarioRoot, environment.Selector, checkerAdapters())
	if err != nil {
		report := Report{SetupError: err.Error(), Code: 1}
		return report, 1
	}

	plans := make([]interoplab.ScenarioPlan, 0, len(sources))
	needFRR := false
	needNAT := false
	needDNS := false
	for _, source := range sources {
		state := &scenarioState{}
		checker := scenarioCheckers[source.Name].run
		source.Checker = func(ctx context.Context, checkContext *interoplab.CheckContext) error {
			err := checker(ctx, newScenarioLab(checkContext, environment.SessionTimeout, state))
			if err == nil {
				return nil
			}
			return checkerFailure(ctx, checkContext.Lab, err)
		}
		plan := scenarioPlan(root, environment, source, state)
		plans = append(plans, plan)
		if fileExists(filepath.Join(source.Directory, "frr.conf")) {
			needFRR = true
		}
		if fileExists(filepath.Join(source.Directory, natConfigName)) {
			needNAT = true
		}
		if fileExists(filepath.Join(source.Directory, dnsConfigName)) {
			needDNS = true
		}
	}

	// The Ze and strongSwan images always, the NAT image only when a planned
	// scenario carries a NAT config, the name server's only when one carries a DNS
	// config, and FRR from the run's environment.
	images := slices.DeleteFunc(interoplab.SuiteImages(imageOwner, interoplab.ImageContext{Root: root}),
		func(build interoplab.ImageBuild) bool {
			if build.Name == natImage {
				return !needNAT
			}
			if build.Name == dnsImage {
				return !needDNS
			}
			return false
		})
	if needFRR {
		images = append(images, interoplab.ImageBuild{Name: frrPeer, Tag: environment.Image, Required: true, Pull: true})
	}

	suite := interoplab.Suite{
		SuffixVariable:     environment.SuffixVariable,
		Docker:             docker,
		Preflight:          interoplab.StageBinaries(root, environment.NoBuild, LabBinaries()...),
		StagedZe:           interoplab.StagedZePath(root, LabBinaries()),
		KernelCapabilities: interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*", "ipsec-transform-*"),
		Images:             images,
		Scenarios:          plans,
		NoBuild:            environment.NoBuild,
		Checkout:           root,
	}
	suiteReport := suite.Run(ctx)
	report := Report{SuiteReport: suiteReport}
	return report, suiteReport.Code
}

type scenarioState struct {
	root           string
	renderedConfig string
}

func scenarioPlan(root string, environment interoplab.Environment, source interoplab.ScenarioSource, state *scenarioState) interoplab.ScenarioPlan {
	var tb textbuf.Buffer
	zeContainer := tb.Str("ze-ipsec-ze-").Str(environment.Suffix).String()
	swanContainer := tb.Reset().Str("ze-ipsec-swan-").Str(environment.Suffix).String()
	frrContainer := tb.Reset().Str("ze-ipsec-frr-").Str(environment.Suffix).String()
	natContainer := tb.Reset().Str("ze-ipsec-nat-").Str(environment.Suffix).String()
	dnsContainer := tb.Reset().Str("ze-ipsec-dns-").Str(environment.Suffix).String()
	networkName := tb.Reset().Str("ze-ipsec-").Str(environment.Suffix).String()
	var extraKernelCaps []string
	if strings.HasPrefix(source.Name, "mobike-") {
		extraKernelCaps = append(extraKernelCaps, "ipsec-mobike")
	}
	if zeBytes, err := os.ReadFile(filepath.Join(source.Directory, "ze.conf")); err == nil && strings.Contains(string(zeBytes), "xfrm") {
		extraKernelCaps = append(extraKernelCaps, "xfrm-interface")
	}
	return interoplab.ScenarioPlan{
		Source: source,
		Network: interoplab.NetworkSpec{
			Name:       networkName,
			Candidates: []interoplab.Subnet{{IPv4: networkPrefix, IPv6: scenarioCheckers[source.Name].networkIPv6}},
		},
		Containers:         []string{zeContainer, swanContainer, frrContainer, natContainer, dnsContainer},
		KernelCapabilities: extraKernelCaps,
		Prepare: func(_ context.Context, prepare interoplab.PrepareContext) (interoplab.PreparedScenario, error) {
			return prepareScenario(root, source, state, labContainers{ze: zeContainer, swan: swanContainer,
				frr: frrContainer, nat: natContainer, dns: dnsContainer})
		},
	}
}

// labContainers names one scenario's containers, one per peer the lab can start.
type labContainers struct {
	ze, swan, frr, nat, dns string
}

func prepareScenario(root string, source interoplab.ScenarioSource, state *scenarioState, containers labContainers) (interoplab.PreparedScenario, error) {
	scratchRoot := filepath.Join(root, "tmp", interoplab.RenderedConfigDirectory)
	if err := os.MkdirAll(scratchRoot, 0o750); err != nil {
		return interoplab.PreparedScenario{}, fmt.Errorf("create rendered config directory: %w", err)
	}
	var tb textbuf.Buffer
	pattern := tb.Str("ze-ipsec-").Str(source.Name).Byte('-').String()
	workDir, err := os.MkdirTemp(scratchRoot, pattern)
	if err != nil {
		return interoplab.PreparedScenario{}, fmt.Errorf("create scenario work directory: %w", err)
	}
	cleanup := func() error { return os.RemoveAll(workDir) }
	fail := func(cause error) (interoplab.PreparedScenario, error) {
		return interoplab.PreparedScenario{Cleanup: cleanup}, cause
	}

	pkiDir := labconfig.FindPKIDir(root, source.Directory)
	renderedConfig := filepath.Join(workDir, "ze.conf")
	if err := renderZeConfig(filepath.Join(source.Directory, "ze.conf"), pkiDir, renderedConfig); err != nil {
		return fail(err)
	}
	state.root = root
	state.renderedConfig = renderedConfig

	peers := make([]interoplab.PeerConfig, 0, 4)

	// The NAT box is FIRST, so its secondary addresses answer ARP before either
	// daemon sends its first IKE datagram. A peer that started ahead of it would
	// retry, which turns a scenario's first seconds into a race.
	if natConfig := filepath.Join(source.Directory, natConfigName); fileExists(natConfig) {
		translations, natErr := readNATConfig(source.Directory)
		if natErr != nil {
			return fail(natErr)
		}
		peers = append(peers, interoplab.PeerConfig{
			Name:         natPeer,
			Container:    containers.nat,
			Image:        natImage,
			Host:         natHost,
			Capabilities: []string{capabilityNetAdmin},
			Arguments:    natSysctlArguments(),
			Command:      []string{"-c", natSetupScript(translations)},
			Ready: &interoplab.ReadyProbe{
				Command:  []string{"sh", "-c", "iptables -t nat -S | grep -q SNAT"},
				Timeout:  30 * time.Second,
				Interval: time.Second,
			},
		})
	}

	// The name server is keyed on dns.conf as the NAT box is on nat.conf. It starts with
	// no server running (dnsPeerConfig), so its place in the order decides nothing; Ze
	// asks 172.28.0.8 via `system name-server` in ze.conf, while the mounted resolv.conf
	// points at the decoy 172.28.0.9.
	zeMounts := []interoplab.Mount{{Source: renderedConfig, Target: "/etc/ze/ze.conf", ReadOnly: true}}
	if fileExists(filepath.Join(source.Directory, dnsConfigName)) {
		if _, dnsErr := readDNSConfig(source.Directory); dnsErr != nil {
			return fail(dnsErr)
		}
		resolvMount, dnsErr := zeResolvConf(workDir)
		if dnsErr != nil {
			return fail(dnsErr)
		}
		zeMounts = append(zeMounts, resolvMount)
		peers = append(peers, dnsPeerConfig(containers.dns))
	}

	if swanConfig := filepath.Join(source.Directory, "swanctl.conf"); fileExists(swanConfig) {
		mounts := []interoplab.Mount{
			{Source: swanConfig, Target: "/etc/swanctl/conf.d/interop.conf", ReadOnly: true},
			{Source: filepath.Join(root, "test", "interop-ipsec", swanLabConfig), Target: swanLabTarget, ReadOnly: true},
		}
		if daemonConfig := filepath.Join(source.Directory, "strongswan.conf"); fileExists(daemonConfig) {
			mounts = append(mounts, interoplab.Mount{Source: daemonConfig, Target: "/etc/strongswan.d/99-interop.conf", ReadOnly: true})
		}
		if pkiDir != "" {
			for _, mount := range []struct{ source, target string }{
				{"server.pem", "/etc/swanctl/x509/server.pem"},
				{"server-key.pem", "/etc/swanctl/private/server-key.pem"},
				{"ca.pem", "/etc/swanctl/x509ca/ca.pem"},
			} {
				path := filepath.Join(pkiDir, mount.source)
				if !fileExists(path) {
					return fail(fmt.Errorf("missing PKI file %s", path))
				}
				mounts = append(mounts, interoplab.Mount{Source: path, Target: mount.target, ReadOnly: true})
			}
			// A scenario that gives strongSwan a second identity, such as a leaf from
			// a CA Ze does not trust (x509-ed448-ze-responder), carries the pair under
			// these names; every other scenario has neither file.
			for _, mount := range []struct{ source, target string }{
				{"server-untrusted.pem", "/etc/swanctl/x509/server-untrusted.pem"},
				{"server-untrusted-key.pem", "/etc/swanctl/private/server-untrusted-key.pem"},
			} {
				path := filepath.Join(pkiDir, mount.source)
				if fileExists(path) {
					mounts = append(mounts, interoplab.Mount{Source: path, Target: mount.target, ReadOnly: true})
				}
			}
		}
		// A checker that writes strongSwan's sysctls while the scenario runs
		// (dropFragmentsAtPeer cuts its reassembly marks, vtiIPv6PeerInner enables
		// IPv6 on its lab interface, icmpErrorRoutes turns on forwarding) needs
		// /proc/sys writable, which Docker mounts
		// read-only and docker-default denies; the generic lab profile then confines
		// the writes to the peer's own network namespace. Every other scenario keeps
		// Docker's defaults.
		var swanArguments []string
		swanProfile := ""
		if scenarioCheckers[source.Name].writesPeerSysctl {
			swanArguments = interoplab.NetSysctlWriteArguments()
			swanProfile = interoplab.NetSysctlAppArmorProfileName
		}
		peers = append(peers, interoplab.PeerConfig{
			Name:         swanPeer,
			Container:    containers.swan,
			Image:        swanImage,
			Host:         3,
			Mounts:       mounts,
			Capabilities: []string{capabilityNetAdmin},
			Arguments:    swanArguments,
			// An empty profile keeps docker-default.
			AppArmorProfile: swanProfile,
			Ready: &interoplab.ReadyProbe{
				Command:  []string{"sh", "-c", "swanctl --stats | grep -q uptime && swanctl --load-all >/dev/null"},
				Timeout:  30 * time.Second,
				Interval: time.Second,
			},
		})
	}

	if frrConfig := filepath.Join(source.Directory, "frr.conf"); fileExists(frrConfig) {
		peers = append(peers, interoplab.PeerConfig{
			Name:      frrPeer,
			Container: containers.frr,
			Image:     frrPeer,
			Host:      4,
			Mounts: []interoplab.Mount{
				{Source: frrConfig, Target: "/etc/frr/frr.conf", ReadOnly: true},
				{Source: filepath.Join(root, "test", "interop-ipsec", "daemons"), Target: "/etc/frr/daemons", ReadOnly: true},
				{Source: filepath.Join(root, "test", "interop-ipsec", "vtysh.conf"), Target: "/etc/frr/vtysh.conf", ReadOnly: true},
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
		})
	}

	environment, err := zeEnvironment(source.Directory)
	if err != nil {
		return fail(err)
	}
	zeArguments := append(interoplab.TUNDeviceArguments(), interoplab.NetSysctlWriteArguments()...)
	zeCommand := []string{"start", "/etc/ze/ze.conf"}
	if scenarioCheckers[source.Name].restartsZe {
		zeArguments = append(zeArguments, "--entrypoint", "tini")
		zeCommand = []string{"--", "sh", "-c", restartingZe}
	}
	peers = append(peers, interoplab.PeerConfig{
		Name:      zePeer,
		Container: containers.ze,
		Image:     zeImage,
		Host:      2,
		// Mount only the input file (and, with a dns.conf, the decoy resolv.conf);
		// /etc/ze remains container-owned and writable for the
		// database tree created beside that explicit configuration.
		Mounts:       zeMounts,
		Environment:  environment,
		Capabilities: []string{capabilityNetAdmin, capabilityBPF},
		// Every Child SA that receives UDP-encapsulated ESP makes Ze create the
		// ze-espform TUN device and write its disable_policy and rp_filter
		// (openESPFormTUN, internal/component/ike/dataplane/espform_tun_linux.go),
		// and the install is refused when either fails. Ze decides at run time
		// whether an SA is encapsulated: NAT detection, MOBIKE (which floats IKE
		// to port 4500 before IKE_AUTH) or a peer that came in on 4500. So every
		// scenario's ze holds the host's /dev/net/tun, and /proc/sys writable
		// under the generic lab profile, which confines the writes to its own
		// network namespace.
		Arguments:       zeArguments,
		AppArmorProfile: interoplab.NetSysctlAppArmorProfileName,
		Command:         zeCommand,
	})
	return interoplab.PreparedScenario{Peers: peers, Cleanup: cleanup}, nil
}

func zeEnvironment(directory string) ([]interoplab.EnvironmentVariable, error) {
	variables := []interoplab.EnvironmentVariable{
		{Name: "ZE_LOG", Value: "debug"},
	}
	content, err := readFileUnder(directory, "ze-env")
	if errors.Is(err, os.ErrNotExist) {
		return variables, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open ze-env: %w", err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok || name == "" {
			return nil, fmt.Errorf("ze-env line in %s is not KEY=VALUE: %q", filepath.Base(directory), line)
		}
		variables = append(variables, interoplab.EnvironmentVariable{Name: name, Value: value})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read ze-env: %w", err)
	}
	return variables, nil
}

func renderZeConfig(source, pkiDir, destination string) error {
	content, err := readFileUnder(filepath.Dir(source), filepath.Base(source))
	if err != nil {
		return fmt.Errorf("read ze config: %w", err)
	}
	resolved, err := labconfig.RenderPKIPlaceholders(string(content), pkiDir)
	if err != nil {
		return err
	}
	var tb textbuf.Buffer
	text := tb.Str(strings.TrimRight(resolved, "\n")).Byte('\n').Str(zeCLIConfig()).String()
	if err := os.WriteFile(destination, []byte(text), 0o600); err != nil {
		return fmt.Errorf("write rendered ze config: %w", err)
	}
	return nil
}

func zeCLIConfig() string {
	var tb textbuf.Buffer
	return tb.Str("\nsystem {\n\tauthentication {\n\t\tuser ").Str(interoplab.ZeCLIUser).
		Str(" {\n\t\t\tpassword ").Quoted(zePasswordHash).
		Str("\n\t\t}\n\t}\n}\n\nenvironment {\n\tssh {\n\t\tenabled true\n").
		Str("\t\tserver main {\n\t\t\tip 127.0.0.1;\n\t\t\tport ").Str(interoplab.ZeCLIPort).
		Str(";\n\t\t}\n\t}\n}\n").String()
}

func readFileUnder(directory, name string) ([]byte, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	content, readErr := root.ReadFile(name)
	return content, errors.Join(readErr, root.Close())
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Commands the scenarios run inside a peer, the ip(8) words they use to move
// an address, and the container interface that address lives on. Each is
// named once for every place that runs or resolves it.
const (
	cmdSwanctl         = "swanctl"
	cmdPing            = "ping"
	ipArgDev           = "dev"
	containerInterface = "eth0"
	ipObjectAddress    = "address"
	ipObjectLink       = "link"
)
