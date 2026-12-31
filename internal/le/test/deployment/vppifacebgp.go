// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppiface.go -- the run that proves these scenarios after its own table
// Detail: vppifacebgplab.go -- the containers, the cables and the commands of one scenario
// Detail: vppifacebgpcheck.go -- the states a scenario waits for
// Detail: vppifacebgpread.go -- the readers of what VPP, Linux, FRR and Ze answer
// Detail: vppifacebgpconfig.go -- the configurations of Ze and FRR
// Detail: vppifacebgpproofs.go -- the steps of the scenarios over ports
// Detail: vppifacebgpnetns.go -- the steps about the kernel settings and a named namespace
// Detail: vppifacebgptunnel.go -- the steps over tunnels, and to a neighbor further away
// Detail: vppifacebgpsrv6.go -- the change between IP and SRv6, and the measured traffic
// Detail: vppifacebgpslaac.go -- the IPv6 Router Advertisement delivery proof over LCP taps
//
// Each scenario here has a VPP of its own, because it restarts VPP, changes how
// VPP starts, or leaves routes behind. The containers are those of
// interoplab.Suite, which removes them whatever the scenario does.

package testdeployment

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// VPPIfaceScenarioKey selects scenarios of the vpp-iface proof by name. The
// environment spelling is ZE_VPP_IFACE_SCENARIO. Commas separate the names.
const VPPIfaceScenarioKey = "ze.vpp.iface.scenario"

var vppIfaceScenarioEntry = stringSetting(VPPIfaceScenarioKey, "",
	"the scenarios of the VPP interface proof to run, separated by commas; empty runs all")

// bgpScenario is one scenario with a VPP of its own.
type bgpScenario struct {
	feature string
	// zeApart gives Ze a container of its own, so VPP runs in another network
	// namespace than Ze.
	zeApart bool
	// readOnlySettings keeps /proc/sys read-only for Ze, as Docker makes it.
	readOnlySettings bool
	// namedNetns lets VPP and Ze enter a namespace the scenario makes.
	namedNetns bool
	// wireguard needs WireGuard in the kernel, and the image with its tool.
	wireguard bool
	// frr is configuration FRR gets beside bgpFRRConfig.
	frr     string
	proven  string
	missing string
	prove   func(*bgpLab) error
}

var bgpScenarios = []bgpScenario{
	{
		feature: "bgp-route-wins",
		proven:  "real VPP forwards by Ze's route where Linux learned one, by a route typed in Linux where there is one, and by SRv6 steering before both",
		missing: "real VPP did not prefer the routes in the order Ze states",
		prove:   (*bgpLab).proveRouteWins,
	},
	{
		feature: "bgp-session",
		proven:  "BGP sessions with FRR over a port and a VLAN of real VPP, in both families and opened by either side, came back after a restart of Ze and of VPP",
		missing: "BGP with FRR did not work over a port or a VLAN of real VPP",
		prove:   (*bgpLab).proveSession,
	},
	{
		feature: "bgp-port-without-pair",
		proven:  "a port of real VPP forwards where it can have no Linux side, Ze names the cause, and the Linux side comes when the cause is gone",
		missing: "a port of real VPP that can have no Linux side was not handled as designed",
		prove:   (*bgpLab).provePortWithoutPair,
	},
	{
		feature: "bgp-pair-late",
		proven:  "the Linux side of a real VPP interface holds an address that is older than the pair",
		missing: "the Linux side of a real VPP interface lacks an address that is older than the pair",
		prove:   (*bgpLab).provePairLate,
	},
	{
		feature: "bgp-bond-move",
		proven:  "a port of real VPP lost its Linux side when it joined a bond and when it was disabled, and got it back afterwards",
		missing: "the Linux side of a real VPP port did not follow the configuration",
		prove:   (*bgpLab).proveBondMove,
	},
	{
		feature: "bgp-vpp-elsewhere",
		zeApart: true,
		proven:  "a port of a real VPP in another network namespace forwards and Ze says why BGP cannot use it, and a session establishes when both share one",
		missing: "a real VPP in another network namespace than Ze was not handled as designed",
		prove:   (*bgpLab).proveVPPElsewhere,
	},
	{
		feature:          "bgp-setting-refused",
		readOnlySettings: true,
		namedNetns:       true,
		proven:           "ports of real VPP forward with no Linux side where the kernel refuses a setting of it, a dummy keeps its own, and Ze names the refusal, in its own network namespace and in a named one",
		missing:          "a kernel setting that cannot be written was not handled as designed on a real VPP",
		prove:            (*bgpLab).proveSettingRefused,
	},
	{
		feature:    "bgp-named-netns",
		namedNetns: true,
		proven:     "a port of real VPP got its Linux side in a named network namespace once that existed, and it learned nothing from router advertisements",
		missing:    "the Linux side of a real VPP port in a named network namespace was not as designed",
		prove:      (*bgpLab).proveNamedNetns,
	},
	{
		feature:   "bgp-over-tunnel",
		wireguard: true,
		frr:       bgpFRRPeers(bgpTunnelPeers...),
		proven:    "BGP sessions with FRR work over a GRE, an IPIP, a VXLAN and a WireGuard interface of real VPP, and VPP forwards to WireGuard peers by the routes Ze keeps for them",
		missing:   "BGP over a tunnel of real VPP, or the routes to WireGuard peers, did not work",
		prove:     (*bgpLab).proveOverTunnel,
	},
	{
		feature: "bgp-far-neighbor",
		frr:     bgpFRRPeers(bgpFarPeer),
		proven:  "Ze names a BGP neighbor that Linux cannot reach through real VPP, and with its fix the session is up",
		missing: "a BGP neighbor beyond the networks of real VPP was not handled as designed",
		prove:   (*bgpLab).proveFarNeighbor,
	},
	{
		feature: "bgp-srv6-change",
		proven:  "real VPP lost no packet while Ze changed a prefix between IP and SRv6, and used SRv6 after a Ze that left the IP route behind",
		missing: "real VPP did not forward a prefix as designed while it changed between IP and SRv6",
		prove:   (*bgpLab).proveSRv6Change,
	},
	{
		feature: "vpp-slaac-tap",
		frr:     bgpSLAACFRRConfig,
		proven:  "real VPP counted FRR router advertisements on parent and VLAN interfaces while Linux received none on their LCP taps with accept_ra=2 and autoconf=1, and the same-container kernel control learned SLAAC addresses on both",
		missing: "real VPP LCP tap router advertisement delivery or the same-container kernel control did not match the premise",
		prove:   (*bgpLab).proveSLAACTap,
	},
	{
		feature:   "vpp-vrf",
		wireguard: true,
		proven:    "real VPP v26.06 isolated named VRFs, enslaved LCP TAPs in Linux VRFs, opened a named-instance SSH listener, rebound addressed ports without -114, forwarded end-to-end across a pipe0 cross-connect, and separated GRE/WireGuard underlay (table 7) from overlay (table 1001)",
		missing:   "real VPP v26.06 VRF isolation, LCP TAP mirroring, rebind, pipe cross-connect forwarding, or underlay separation did not match the premise",
		prove:     (*bgpLab).proveVPPVRF,
	},
}

// bgpUnmet is a claim the scenario disproved. Every other error of a scenario
// is a step the run could not perform, and gives no verdict.
type bgpUnmet struct {
	step    string
	pending string
}

func (e *bgpUnmet) Error() string { return joined(e.step, ": ", e.pending) }

// vppIfaceSelection is the part of the proof one run performs.
type vppIfaceSelection struct {
	shared     []*vppScenario
	standalone []*standaloneScenario
	bgp        []*bgpScenario
}

// selectVPPIfaceScenarios reads the setting. An unknown name is refused before
// anything is built, because a run of nothing would look like a pass.
func selectVPPIfaceScenarios(setting string) (vppIfaceSelection, error) {
	wanted := map[string]bool{}
	for name := range strings.SplitSeq(setting, ",") {
		if name = strings.TrimSpace(name); name != "" {
			wanted[name] = true
		}
	}
	all := len(wanted) == 0
	var selection vppIfaceSelection
	names := make([]string, 0, len(vppScenarios)+len(standaloneScenarios)+len(bgpScenarios))
	for i := range vppScenarios {
		one := &vppScenarios[i]
		names = append(names, one.feature)
		if all || wanted[one.feature] {
			selection.shared = append(selection.shared, one)
		}
		delete(wanted, one.feature)
	}
	for i := range standaloneScenarios {
		one := &standaloneScenarios[i]
		names = append(names, one.feature)
		if all || wanted[one.feature] {
			selection.standalone = append(selection.standalone, one)
		}
		delete(wanted, one.feature)
	}
	for i := range bgpScenarios {
		one := &bgpScenarios[i]
		names = append(names, one.feature)
		if all || wanted[one.feature] {
			selection.bgp = append(selection.bgp, one)
		}
		delete(wanted, one.feature)
	}
	for name := range wanted {
		return vppIfaceSelection{}, opererr.New(
			joined("ZE_VPP_IFACE_SCENARIO names ", name, ", which is no scenario of the VPP interface proof"),
			joined("the scenarios are: ", strings.Join(names, ", ")),
			joined("ZE_VPP_IFACE_SCENARIO=", bgpScenarios[0].feature, " ./le test deployment vpp-iface"))
	}
	return selection, nil
}

func selectedVPPIfaceScenarios() (vppIfaceSelection, error) {
	return selectVPPIfaceScenarios(env.Get(vppIfaceScenarioEntry.Key))
}

// proveBGPScenarios runs each selected scenario until one fails, as the shared
// table does.
func (v *vppIface) proveBGPScenarios(selected []*bgpScenario, work string, report *VPPIfaceReport) (bool, error) {
	if len(selected) == 0 {
		return true, nil
	}
	if err := ensureImage(v.ctx, v.Docker, interoplab.FRRImage, v.Progress); err != nil {
		return false, err
	}
	for _, one := range selected {
		if err := v.checkDaemonsStopped(); err != nil {
			return false, err
		}
		result, err := v.proveBGPScenario(one, filepath.Join(work, one.feature))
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

// proveBGPScenario starts the containers of one scenario, proves it and removes
// them. A container left behind is an error, whatever the verdict.
func (v *vppIface) proveBGPScenario(one *bgpScenario, work string) (ScenarioResult, error) {
	result := ScenarioResult{Feature: one.feature, Outcome: OutcomeFail, Detail: one.missing}
	lab := newBGPLab(v, one, work)
	if err := lab.writeInputs(); err != nil {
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
			lab.stopSender()
			return proof
		})},
	}
	if one.wireguard {
		suite.KernelCapabilities = interoplab.KernelCapabilitiesRequired("wireguard")
		suite.Images = interoplab.SuiteImages(imageOwner, interoplab.ImageContext{Root: v.Tree})
	}
	outcome := suite.Run(v.ctx)
	if !reached {
		return result, errors.New(joined("the lab of ", one.feature, " did not start: ", outcome.Text()))
	}
	unmet, disproved := errors.AsType[*bgpUnmet](proof)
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

// writeInputs makes the scratch directory that VPP sees as /run/vpp and unpacks
// the cached VPP runtime bundle into work/folder/vpp/runtime.
func (l *bgpLab) writeInputs() error {
	if _, err := l.prepareManagedVPPBundle(l.work); err != nil {
		return err
	}
	if err := os.MkdirAll(l.work, 0o750); err != nil {
		return err
	}
	for name, text := range map[string]string{"ports.cli": bgpPortsCLI, "frr.conf": joined(bgpFRRConfig, l.one.frr)} {
		if err := l.writeInput(name, text); err != nil {
			return err
		}
	}
	return l.writeInput("startup.conf", bgpStartupConfig(true))
}

func (l *bgpLab) writeInput(name, text string) error {
	return os.WriteFile(filepath.Join(l.work, name), []byte(text), 0o644) //nolint:gosec // a scratch file the containers read
}
