// Design: docs/architecture/ddos/cp-survival-5-detect-5-characterization.md -- flow-source readiness.
// Related: register.go -- DoctorChecks registration (ddos-detect-flow-source)
// Related: characterize.go -- the trafficusage / flow-export queries this guards
// Related: blind.go -- the rate feed watch checkRateFeed reports
//
// Characterization needs an on-box flow source: traffic-usage (track-ip) for the
// fast victim target and/or flow-export (conntrack) for the classifier. With
// neither enabled the detector still runs but degrades to generic-flood with
// no target, so `ze doctor` warns rather than leaving the gap silent. A
// responder that acts on the characterized event alone (ddos-flowspec) needs the
// classifier's source, and reports its own finding (ddos/flowspec/doctor_flow_data.go).
package detect

import (
	"errors"
	"strconv"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// rateFeedCheck is the plugin runtime doctor check that reports an armed
// detector whose rate feed shows no traffic. It is declared in the SDK
// registration (register.go) and answered by the plugin's OnDoctorCheck
// callback, because only the running plugin holds the detector: a check in the
// daemon's registry runs in the daemon process and sees no detector when the
// plugin runs external.
const rateFeedCheck = "ddos-detect-rate-feed"

// rateFeedCheckDecl is the Stage 1 declaration of rateFeedCheck.
var rateFeedCheckDecl = rpc.DoctorCheckDecl{
	Name:  rateFeedCheck,
	Phase: rpc.DoctorPhasePostConfig,
	Codes: []string{codeDoctorDDoSDetectBlind},
}

// checkRateFeed answers the plugin doctor callback. det is the armed detector,
// or nil while ddos detect is disabled. A blind feed is a warning, not an
// error: an idle lab or standby router legitimately carries no traffic.
func checkRateFeed(name string, det *detector) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != rateFeedCheck {
		return nil, errors.New("ddos-detect has no doctor check named " + strconv.Quote(name) +
			"; it declares only " + rateFeedCheck)
	}
	// refuse-by-default: guards runEngine -- it publishes a nil detector while ddos detect is disabled, and a disabled detector subscribes to no feed, so it cannot be blind
	if det == nil {
		return nil, nil
	}
	f := det.rateFeedFinding()
	switch f.state {
	case feedStateSeeing:
		return nil, nil
	case feedStateExternal, feedStateNoSample, feedStateZeroTraffic, feedStateNoInterface:
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorDDoSDetectBlind,
			Fix:      "ze show ddos | status",
			Severity: severityWarning,
			Message:  blindMessage(f),
		}}, nil
	case feedStateUnarmed:
		return nil, errors.New("ddos-detect is enabled but its detector is not subscribed to a rate feed, so its state cannot be judged")
	case feedStateUnspecified:
		return nil, errors.New("ddos-detect: the rate feed state was never set")
	}
	return nil, errors.New("ddos-detect: unknown rate feed state " + strconv.Itoa(int(f.state)))
}

// severityWarning is the severity of every finding this plugin reports.
const severityWarning = "warning"

// vppDataPlane is the `interface backend` value under which neither flow source
// sees the forwarded traffic.
const vppDataPlane = "vpp"

// checkFlowSource warns when ddos-detect is enabled and nothing can name the
// victim of an attack. With characterization on, traffic-usage or flow-export
// names it. With characterization off the detector reads no flow record, so
// traffic-usage alone does. On VPP neither does. A container that is present
// and not enabled feeds nothing, so the leaves are read, not the containers.
// Which interfaces traffic usage counts addresses on is read the way that plugin
// resolves them (ddosevent.TrafficUsageNamesVictim).
// ddos-detect owns the characterization behavior, so it owns this readiness
// check (repo-maintenance.md).
func checkFlowSource(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	dd := tree.GetContainerPath(configRoot)
	if !leafTrue(dd, cfgKeyEnabled) {
		return nil
	}
	if config.PrimaryDataPlaneIs(tree, vppDataPlane) {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorDDoSDetectNoFlowSource,
			Fix:      "set ddos detect enabled false",
			Severity: severityWarning,
			Message: "ddos detect cannot name the victim of an attack on traffic VPP forwards, so no responder can act on it, because Ze has " +
				"no source of flow records on VPP (`interface backend vpp`). `flow-export conntrack` and `traffic usage` read the Linux " +
				"kernel, which sees none of that traffic. Detection continues, and Ze still reports each attack and its events. Leave the " +
				"detector on if those reports are enough. The command turns it off, and is for an operator who needs a response and " +
				"uses another tool for it",
		}}
	}
	usage := tree.GetContainerPath("traffic/usage").ToMap()
	if ddosevent.TrafficUsageNamesVictim(usage) {
		return nil
	}
	// characterize-enable defaults true; only a value present is authoritative.
	ce, written := dd.Get("characterize-enable")
	characterizing := !written || ce != cfgValFalse
	conntrack := leafTrue(tree.GetContainerPath("flow-export/conntrack"), cfgKeyEnabled)
	if characterizing && conntrack {
		return nil
	}
	fix, message := flowSourceRemedy(usage, characterizing, conntrack, localConsequence(tree.GetContainerPath("ddos/local")))
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorDDoSDetectNoFlowSource,
		Fix:      fix,
		Severity: severityWarning,
		Message:  message,
	}}
}

// enableConntrackFix starts the worker that records the flows the detector
// characterizes an attack from.
const enableConntrackFix = "set flow-export conntrack enabled true"

// flowSourceRemedy answers the fix and the message of a detector that nothing
// names the victim for. The fix holds only commands this build has and the
// operator can paste as they are:
//   - with both sources in the build, conntrack while the detector
//     characterizes, and traffic usage while it does not;
//   - with one source in the build, the commands of that source.
//
// A build with neither never gets here. It refuses `ddos detect enabled true`
// (ConfigNeeds, register.go), so doctor reports the refused configuration and
// stops before this check.
//
// Traffic usage has no complete command until the operator lists an interface.
// The fix is then conntrack, or the interface names when this build has no
// flow-export, and the message asks for the interface. consequence is what the
// missing victim does to the responders (localConsequence).
func flowSourceRemedy(usage map[string]any, characterizing, conntrack bool, consequence string) (fix, message string) {
	noVictim := "ddos detect cannot name the victim of an attack, " + consequence + ". "

	hasConntrack := registry.Has(flowExportPlugin)
	hasUsage := registry.Has(trafficUsagePlugin)

	if characterizing && hasConntrack {
		message = "ddos detect has no source of flow data to characterize an attack with, so it cannot name the victim address and " +
			"no responder can act on the attack. Enable `flow-export conntrack enabled`, which names the victim and the attack traffic"
		if hasUsage {
			message += ", or `traffic usage enabled` with `track-ip` true on a listed interface that is not disabled, which names the victim only"
		}
		return enableConntrackFix, message
	}

	usageFix, interfaceListed := ddosevent.TrafficUsageVictimFix(usage)
	if hasUsage && interfaceListed {
		return usageFix, noVictim + usageNeed(characterizing)
	}
	if !hasConntrack {
		return ddosevent.ShowInterfacesCommand, noVictim + usageNeed(characterizing) + ". To name the victim, " +
			ddosevent.TrafficUsageInterfaceRequest + ". The command shows the interface names"
	}

	// Characterization is off here: the detector that characterizes and can
	// have conntrack was answered above.
	fix = "set ddos detect characterize-enable true"
	if !conntrack {
		fix += "\n" + enableConntrackFix
	}
	message = noVictim + "`ddos detect characterize-enable` is false, so the detector reads no flow record. The fix turns characterization " +
		"on, and the detector then reads the victim from the flows `flow-export conntrack` records"
	if hasUsage {
		message += ". To keep characterization off, " + ddosevent.TrafficUsageInterfaceRequest
	}
	return fix, message
}

// localConsequence says what an attack with no victim does to the responders of
// this configuration. local is the `ddos local` section, nil when it is absent.
// Only `response-level enforce` installs a drop, and a drop with no victim is
// refused. In alert, the default, the responder logs the attack and nothing else.
func localConsequence(local *config.Tree) string {
	if local == nil {
		return "so no responder can act"
	}
	level, _ := local.Get("response-level")
	if level == "enforce" {
		return "so `ddos local` refuses every drop and no other responder can act"
	}
	return "so no responder can act. `ddos local response-level` is alert, which only logs the attack"
}

// usageNeed says what makes `traffic usage` name the victim, for a detector
// that has no other source.
func usageNeed(characterizing bool) string {
	const need = "`traffic usage` with `track-ip` true on a listed interface that is not disabled can name the victim"
	if characterizing {
		return "In this ze, only " + need
	}
	return "`ddos detect characterize-enable` is false, so the detector reads no flow record, and only " + need
}

// leafTrue reports whether the container holds the leaf with the value true. An
// absent container or leaf is false, the default of every leaf read here.
func leafTrue(container *config.Tree, leaf string) bool {
	if container == nil {
		return false
	}
	value, ok := container.Get(leaf)
	return ok && value == cfgValTrue
}
