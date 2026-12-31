// Design: docs/architecture/testing/interop.md -- native accel-ppp and pppd Docker interop gate.
// Related: scenarios.go -- typed container plans for both PPPoE roles.
// Related: check_client.go -- Ze client assertions against accel-ppp.
// Related: check_ac.go -- Ze access-concentrator assertions against pppd.
// Related: checkers_l2tp.go -- the ze_l2tp half of the scenario table.
package pppoe

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
	suitePath = "test/interop-pppoe"

	zeImageName     = "ze"
	accelImageName  = "accel"
	clientImageName = "client"
	pppdExecutable  = "pppd"

	zeImageTag     = "ze-pppoe-interop"
	accelImageTag  = "ze-pppoe-accel"
	clientImageTag = "ze-pppoe-client"

	roleZeClient = "ze-client"
	roleZeAC     = "ze-ac"

	zeHost     = 2
	accelHost  = 3
	clientHost = 4

	commandShow  = "show"
	commandPkill = "pkill"
	commandCat   = "cat"
	commandAdd   = "add"
	commandDev   = "dev"
	commandLink  = "link"
	commandRoute = "route"
	// commandAccel is accel-ppp's CLI client, which speaks to its `cli` module.
	commandAccel = "accel-cmd"
	// signalTERM asks pkill for a graceful stop.
	signalTERM = "-TERM"
	// procNetPPPoE is the kernel's table of PPPoE sessions.
	procNetPPPoE = "/proc/net/pppoe"
	// accessInterface is the lab interface PPPoE runs over in every container.
	accessInterface = "eth0"
	zeConfigPath    = "/etc/ze/ze.conf"

	// netAdminCapability is what a PPPoE daemon needs beyond Docker's default
	// grants besides the PPP device (interoplab.PPPDeviceArguments): NET_ADMIN
	// to create the PPP unit (PPPIOCNEWUNIT for accel-ppp and pppd, an rtnetlink
	// link of kind ppp for Ze's client), its addresses, routes and nft rules.
	// The discovery sockets need NET_RAW, which Docker grants by default. The
	// modules are the host's: a lab container never loads one
	// (spec-lab-containers-least-privilege, D-7).
	netAdminCapability = "NET_ADMIN"

	// radiusPeerName is the FreeRADIUS peer of pppoe-accounting-freeradius.
	// It is declared here, untagged, so privilege_test.go can name it.
	radiusPeerName = "freeradius"
)

// Options carries the native scenario selector and image-build controls.
type Options struct {
	Scenario string
	NoBuild  bool
	Suffix   string
}

// Run resolves the checkout and runs the native PPPoE interop suite.
func Run(ctx context.Context, options Options) interoplab.SuiteReport {
	root, err := lepath.Root()
	if err != nil {
		return setupFailure(err)
	}
	return RunAt(ctx, root, options)
}

// RunAt runs the native PPPoE interop suite against root.
func RunAt(ctx context.Context, root string, options Options) interoplab.SuiteReport {
	environment := interoplab.ReadEnvironment(interoplab.EnvironmentOptions{
		SelectorVariable: selectorVariable,
		SuffixVariable:   "ZE_PPPOE_INTEROP_SUFFIX",
	})
	if options.Scenario == "" {
		options.Scenario = environment.Selector
	}
	if options.Suffix == "" {
		options.Suffix = environment.Suffix
	}
	options.NoBuild = options.NoBuild || environment.NoBuild

	sources, err := interoplab.Discover(
		filepath.Join(root, filepath.FromSlash(scenarioDirectory)),
		options.Scenario,
		checkers(),
	)
	if err != nil {
		return setupFailure(err)
	}
	if options.Scenario == "" {
		sources = withoutAwaiting(sources, os.Stderr)
		sources = slices.DeleteFunc(sources, func(source interoplab.ScenarioSource) bool {
			return source.Name == blasterScenario && bngblaster.LeaveOut(source.Name, runtime.GOARCH, os.Stderr)
		})
	}
	plans := make([]interoplab.ScenarioPlan, 0, len(sources))
	for _, source := range sources {
		plan, planErr := scenarioPlan(source, options.Suffix)
		if planErr != nil {
			return setupFailure(planErr)
		}
		plans = append(plans, plan)
	}

	images, err := plannedImages(root, plans)
	if err != nil {
		return setupFailure(err)
	}
	docker := interoplab.NewDocker()
	suite := interoplab.Suite{
		SuffixVariable:     environment.SuffixVariable,
		Docker:             docker,
		StagedZe:           interoplab.StagedZePath(root, LabBinaries()),
		KernelCapabilities: interoplab.KernelCapabilitiesRequired("pppoe"),
		// The kernel probe runs FIRST: a machine with no pppox module cannot
		// run this lab, and refusing it before the cross-compile costs that
		// machine nothing.
		Preflight: interoplab.Preflights(
			preflight(),
			interoplab.StageBinaries(root, options.NoBuild, LabBinaries()...),
		),
		Images:    images,
		Scenarios: plans,
		NoBuild:   options.NoBuild,
		Checkout:  root,
	}
	return suite.Run(ctx)
}

func setupFailure(err error) interoplab.SuiteReport {
	return interoplab.SuiteReport{SetupError: err.Error(), Code: 1}
}

// wireCheckers holds the scenarios whose checkers decode PPPoE frames with
// internal/component/l2tp/pppoe, the feature's own codec. That package is
// compile-out-able under ze_l2tp, so an always-on file MUST NOT import it
// (ai/rules/architecture.md, `./le arch tier check`). checkers_l2tp.go carries the
// import behind the tag and fills this map from its init().
//
// The map is empty rather than absent in a build without the tag, because such
// a build holds no PPPoE access concentrator to drive: offering a scenario that
// cannot run is worse than offering none. Every build that RUNS this lab
// carries the tag, so nothing is lost -- the `le` script and the CI workflows
// both build the le personality with every tag feature-gates.txt declares.
// The map also holds the scenarios that drive the access concentrator's own
// build, such as pppoe-accounting-freeradius (register_accounting_freeradius.go).
var wireCheckers = map[string]interoplab.Checker{}

func checkers() map[string]interoplab.Checker {
	all := map[string]interoplab.Checker{
		"01-pppoe-chap-ipv4":                checkZeClient,
		"02-ze-ac-pppd-client":              checkZeAccessConcentrator,
		"pppoe-pap-ze-client":               checkZeClientPAP,
		"pppoe-ipcp-dns-rejected-ze-client": checkZeClientDNSRejected,
		"pppoe-chap-rechallenge-ze-client":  checkCHAPRechallenge,
		"pppoe-peer-terminate-ze-ac":        checkPeerTerminate,
		namedDeviceScenario:                 checkNamedDeviceReconnect,
		"pppoe-ipv6cp-ze-client":            checkZeClientIPv6CP,
		"pppoe-ipv6cp-rejected-ze-client":   checkZeClientIPv6CPRejected,
	}
	maps.Copy(all, wireCheckers)
	return all
}

// ScenarioNames returns every typed PPPoE scenario in lexical selection order.
func ScenarioNames() []string {
	names := make([]string, 0, len(checkers()))
	for name := range checkers() {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// LabBinaries declares the one binary this lab stages into its Docker build
// context, which is what test/interop-pppoe/Dockerfile.ze copies in.
//
// The base is ze_core alone. This lab runs the daemon and asserts nothing from
// inside the container, so it needs neither the ze_distro plugin mode nor the
// harness that le carries. The producer adds every gate feature-gates.txt declares.
func LabBinaries() []interoplab.LabBinary {
	return []interoplab.LabBinary{
		{Name: "ze", Base: "ze_core", Output: "bin/interop-pppoe/ze-linux"},
	}
}

// imageBuilds answers the three images this suite builds, from its
// registrations (register_images.go).
func imageBuilds(root string) []interoplab.ImageBuild {
	return interoplab.SuiteImages(imageOwner, interoplab.ImageContext{Root: root})
}

// plannedImages answers this suite's own images and every other registered
// image a planned peer names, such as FreeRADIUS for
// pppoe-accounting-freeradius, so a run pulls only what its scenarios start.
// A peer image nobody registered is refused before any container runs. A
// foreign image several planned scenarios name is resolved once, in the order
// the plans first name it.
func plannedImages(root string, plans []interoplab.ScenarioPlan) ([]interoplab.ImageBuild, error) {
	builds := imageBuilds(root)
	var foreign []string
	for index := range plans {
		for peerIndex := range plans[index].Peers {
			peer := &plans[index].Peers[peerIndex]
			if slices.ContainsFunc(builds, func(build interoplab.ImageBuild) bool { return build.Name == peer.Image }) {
				continue
			}
			if slices.Contains(foreign, peer.Image) {
				continue
			}
			foreign = append(foreign, peer.Image)
		}
	}
	if len(foreign) == 0 {
		return builds, nil
	}
	resolved, _, err := interoplab.ResolveImages(interoplab.ImageContext{Root: root}, foreign)
	if err != nil {
		return nil, err
	}
	return append(builds, resolved...), nil
}

func preflight() interoplab.PreflightCheck {
	return func(ctx context.Context, docker *interoplab.Docker) error {
		for _, key := range [...]string{
			"ZE_PPPOE_SKIP_KERNEL_PROBE",
			"ze.pppoe.skip-kernel-probe",
		} {
			if _, exists := os.LookupEnv(key); exists {
				return fmt.Errorf(
					"refusing to run with %s set; full proof must not skip the kernel probe",
					key,
				)
			}
		}

		result, err := docker.RunOneShot(ctx, preflightContainer())
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return errors.New("preflight probe container timed out")
			}
			return interoplab.PPPPreflightRunRefusal("PPPoE", err)
		}

		return validatePreflightOutput(result.Stdout)
	}
}

// preflightContainer probes the host kernel with the grants the lab's peers
// hold and nothing more, so it passes only where they can run: it loads no
// module, because a module it loaded would hide the host's missing setup. The
// shared PPP device probe runs first, then the PPPoE probe. RunOneShot names
// the container, so the probe passes no --name of its own: a second one would
// win, and the remove-by-name after a cancel would then miss.
func preflightContainer() interoplab.OneShotContainer {
	arguments := append([]string{"--cap-add", netAdminCapability}, interoplab.PPPDeviceArguments()...)
	return interoplab.OneShotContainer{
		Image:     interoplab.PPPProbeImage,
		Arguments: arguments,
		Command: []string{
			"sh",
			"-c",
			interoplab.PPPDeviceProbe + "; " +
				"echo PPPOE=$(test -d /sys/module/pppoe -o -f /proc/net/pppoe && echo ok || echo missing)",
		},
		Timeout: 120 * time.Second,
	}
}

// validatePreflightOutput names each part of PPPoE the host kernel lacks and
// the host command that loads it, or answers nil when nothing is missing.
func validatePreflightOutput(output string) error {
	checks := interoplab.ParsePreflight(output)
	missing := make([]string, 0, 2)
	if device, absent := interoplab.PPPDeviceMissing(checks); absent {
		missing = append(missing, device)
	}
	if checks["PPPOE"] != "ok" {
		missing = append(missing, "PPPoE sockets (module pppoe)")
	}
	if len(missing) != 0 {
		return fmt.Errorf("the host kernel cannot run the PPPoE lab: it lacks %s.\n"+
			"Lab containers never load kernel modules, so the host must provide them.\n"+
			"Load them on the Docker host, then run the lab again:\n"+
			"  sudo modprobe -a ppp_generic pppoe", strings.Join(missing, ", "))
	}
	return nil
}

// scenarioPlans lets a leaf register a topology with its own peer ownership.
// Unregistered scenarios retain the role-selected plan below.
var scenarioPlans = map[string]func(interoplab.ScenarioSource, string) (interoplab.ScenarioPlan, error){}

func scenarioPlan(
	source interoplab.ScenarioSource,
	suffix string,
) (interoplab.ScenarioPlan, error) {
	if plan, exists := scenarioPlans[source.Name]; exists {
		return plan(source, suffix)
	}
	return rolePlan(source, suffix)
}

// rolePlan answers the plan the scenario's role file selects: Ze as the client
// against accel-ppp, or Ze as the access concentrator against pppd. A
// registered plan that only adds to this topology starts from it.
func rolePlan(
	source interoplab.ScenarioSource,
	suffix string,
) (interoplab.ScenarioPlan, error) {
	containers := containerNames(suffix)
	role, err := readRole(source.Directory)
	if err != nil {
		return interoplab.ScenarioPlan{}, err
	}
	var peers []interoplab.PeerConfig
	if role == roleZeAC {
		peers, err = prepareZeAccessConcentrator(source, containers)
	} else {
		peers, err = prepareZeClient(source, containers)
	}
	if err != nil {
		return interoplab.ScenarioPlan{}, err
	}
	var tb textbuf.Buffer
	networkName := tb.Str("ze-pppoe-").Str(suffix).String()
	return interoplab.ScenarioPlan{
		Source: source,
		Network: interoplab.NetworkSpec{
			Name: networkName,
			Candidates: []interoplab.Subnet{
				{IPv4: netip.MustParsePrefix("172.30.0.0/24")},
			},
		},
		Peers:      peers,
		Containers: []string{containers.ze, containers.accel, containers.client},
	}, nil
}
