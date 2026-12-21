// Design: docs/architecture/doctor-and-health-checks.md -- runtime and config doctor checks for bgp-healthcheck.
// Related: healthcheck.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: register.go -- post-config DoctorCheckDef registration.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-healthcheck.

package healthcheck

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// healthcheckRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-healthcheck.
	healthcheckRuntimeDoctorName = "bgp-healthcheck-runtime"
	// healthcheckConfigDoctorName names the post-config doctor check for bgp-healthcheck.
	healthcheckConfigDoctorName = "bgp-healthcheck-groups"

	fixShowDoctor                = "ze show doctor"
	fixShowErrors                = "ze show errors"
	fixConfigValidate            = "ze config validate"
	fixShowHealthcheckPrefix     = "ze show bgp healthcheck | limit name "
	fixClearHealthcheckPrefix    = "ze clear bgp healthcheck "
	fixSetHealthcheckGroupPrefix = "set bgp healthcheck probe "
	fixSetHealthcheckGroupSuffix = " group <watchdog-name>"
	probeMsgPrefix               = "healthcheck probe "
	routeEffectGroupPrefix       = "routes in watchdog group "
)

var errHealthcheckInvalidBGPConfigJSON = errors.New("bgp-healthcheck: invalid bgp configuration JSON")

// healthcheckDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-healthcheck.
func healthcheckDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  healthcheckRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPHealthcheckDown,
			codeDoctorBGPHealthcheckWatchdogFailed,
			codeDoctorBGPHealthcheckIPUnapplied,
		},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-healthcheck.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (m *probeManager) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != healthcheckRuntimeDoctorName {
		return nil, opererr.New(
			"bgp-healthcheck has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-healthcheck.",
			fixShowDoctor,
		)
	}
	return m.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-healthcheck runtime health findings
// across AC-51 (probes in DOWN or timing out), a probe whose last watchdog
// command failed, and AC-55 (unapplied or unremoved service IPs). Safe for
// concurrent use.
func (m *probeManager) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	m.mu.Lock()
	names := slices.Sorted(maps.Keys(m.probes))
	probes := make([]*runningProbe, 0, len(names))
	for _, name := range names {
		probes = append(probes, m.probes[name])
	}
	m.mu.Unlock()

	var findings []rpc.DoctorCheckDiagnostic
	for _, rp := range probes {
		state, lastFailure, lastTimedOut, ipt := rp.doctorSnapshot()
		if diag, ok := probeDownFinding(&rp.config, state, rp.decidedState(state), lastFailure, lastTimedOut); ok {
			findings = append(findings, diag)
		}
		if failure := rp.standingWatchdogFailure(); failure != "" {
			findings = append(findings, watchdogFailedFinding(rp.config.Name, failure))
		}
		if ipt != nil {
			findings = append(findings, ipt.unappliedFindings(rp.config.Name)...)
		}
	}
	return findings
}

// probeDownFinding builds an AC-51 warning when an enabled probe is in DOWN
// state or timing out. Probes disabled by config are not reported. shown is the
// state show bgp healthcheck answers, and decided the one the probe is judged
// by: they differ for a dormant probe, which shows END (decidedState).
func probeDownFinding(cfg *ProbeConfig, shown, decided State, lastFailure string, lastTimedOut bool) (rpc.DoctorCheckDiagnostic, bool) {
	if cfg.Disable {
		return rpc.DoctorCheckDiagnostic{}, false
	}
	if decided == StateDisabled {
		return rpc.DoctorCheckDiagnostic{}, false
	}
	if decided != StateDown && !lastTimedOut {
		return rpc.DoctorCheckDiagnostic{}, false
	}

	var tb textbuf.Buffer
	tb.Str(probeMsgPrefix).Str(cfg.Name).Str(" is in state ").Str(stateName(shown))
	if shown == StateEnd {
		tb.Str(", reached from ").Str(stateName(decided))
	}
	if lastFailure != "" {
		tb.Str(" (last failure: ").Str(lastFailure).Byte(')')
	}
	tb.Str("; ").Str(probeRouteEffect(cfg, decided)).Byte('.')
	fix := fixShowHealthcheckPrefix + cfg.Name
	if shown == StateEnd {
		fix = fixClearHealthcheckPrefix + cfg.Name
		tb.Str(" Its checks are over (interval 0): after the service is repaired, run ").
			Str(fixClearHealthcheckPrefix).Str(cfg.Name).Str(" to check it again.")
	}

	return rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorBGPHealthcheckDown,
		Severity: string(diagnostic.SeverityWarning),
		Message:  tb.String(),
		Fix:      fix,
	}, true
}

func probeRouteEffect(cfg *ProbeConfig, state State) string {
	var tb textbuf.Buffer
	if cfg.WithdrawOnDown {
		if state == StateDown {
			return tb.Str(routeEffectGroupPrefix).Str(cfg.Group).Str(" are withdrawn").String()
		}
		return tb.Str(routeEffectGroupPrefix).Str(cfg.Group).Str(" will be withdrawn once fall threshold is reached").String()
	}
	if state == StateDown {
		return tb.Str(routeEffectGroupPrefix).Str(cfg.Group).Str(" are announced with down-metric ").Uint32(cfg.DownMetric).String()
	}
	return tb.Str(routeEffectGroupPrefix).Str(cfg.Group).Str(" will be degraded to down-metric ").Uint32(cfg.DownMetric).Str(" once fall threshold is reached").String()
}

// watchdogFailedFinding builds the warning for a probe whose last watchdog
// command failed, from failure, the text reportWatchdogDispatchFailed kept.
func watchdogFailedFinding(probeName, failure string) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorBGPHealthcheckWatchdogFailed,
		Severity: string(diagnostic.SeverityWarning),
		Message:  failure,
		Fix:      fixShowHealthcheckPrefix + probeName,
	}
}

// reportWatchdogDispatchFailed keeps on rp that healthcheck could not drive
// bgp-watchdog, for the runtime doctor check, and logs and raises a transient
// error event under codeDoctorBGPHealthcheckWatchdogFailed (AC-53). A probe
// sends a failed command again until it is carried out, so this log line and
// the event come once per state change. The engine logs a line of its own for
// each refusal. Safe for concurrent use.
func (m *probeManager) reportWatchdogDispatchFailed(rp *runningProbe, command string, args []string, status string, err error) {
	probeName := rp.config.Name
	var msgBuf textbuf.Buffer
	msgBuf.Str(probeMsgPrefix).Str(probeName)
	if err != nil {
		// A refusal of bgp-watchdog holds its problem, reason and fix on lines
		// of their own. The report has a fix of its own, so it takes the
		// problem, and the log line below keeps the whole refusal.
		problem, _, _ := strings.Cut(err.Error(), "\n")
		msgBuf.Str(" could not drive bgp-watchdog (").Str(command).Str(": ").Str(problem).Byte(')')
	} else {
		msgBuf.Str(" received unexpected bgp-watchdog status ").Quoted(status).Str(" for ").Str(command)
	}
	msgBuf.Str("; the state change did not reach the route")
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)
	subject := fitReportText(probeName, rpc.ReportSubjectMax)
	if !rp.recordWatchdogFailure(msg) {
		return
	}

	reportErr := m.issues.RaiseError(codeDoctorBGPHealthcheckWatchdogFailed, subject, msg, fixShowDoctor, func(cbErr error) {
		logger().Warn("healthcheck: failed to report watchdog dispatch failure to daemon",
			"code", codeDoctorBGPHealthcheckWatchdogFailed,
			"fix", fixShowDoctor,
			"probe", probeName,
			"command", command,
			"error", cbErr)
	})

	if err != nil {
		logger().Warn("dispatch failed",
			"code", codeDoctorBGPHealthcheckWatchdogFailed,
			"fix", fixShowDoctor,
			"probe", probeName,
			"command", command,
			"args", args,
			"error", err,
			issuequeue.Outcome(reportErr))
		return
	}
	logger().Warn("dispatch unexpected status",
		"code", codeDoctorBGPHealthcheckWatchdogFailed,
		"fix", fixShowDoctor,
		"probe", probeName,
		"command", command,
		"args", args,
		"status", status,
		issuequeue.Outcome(reportErr))
}

// checkHealthcheckGroupsConfig inspects the pruned BGP config tree for
// healthcheck probes whose group names no watchdog pool configured by any
// peer (AC-54).
func checkHealthcheckGroupsConfig(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	if ctx.Tree == nil {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPHealthcheckGroupUnused,
			Severity: string(diagnostic.SeverityWarning),
			Message:  "bgp-healthcheck: could not inspect probe groups because the doctor runner passed an unexpected config tree type.",
			Fix:      fixConfigValidate,
		}}
	}
	if tree == nil {
		return nil
	}
	if tree.GetContainer(configRootBGP) == nil {
		return nil
	}
	bgpSubtree, err := healthcheckBGPSubtreeFromTree(tree)
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPHealthcheckGroupUnused,
			Severity: string(diagnostic.SeverityWarning),
			Message: textbuf.New().
				Str("bgp-healthcheck: could not inspect probe groups because the bgp configuration could not be read: ").
				Err(err).Byte('.').String(),
			Fix: fixConfigValidate,
		}}
	}
	if bgpSubtree == nil {
		return nil
	}
	return healthcheckUnusedGroupFindings(bgpSubtree)
}

func healthcheckBGPSubtreeFromTree(tree *config.Tree) (map[string]any, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)

	sections, err := config.BuildPluginConfigSections(clone.ToPluginMap(), []string{configRootBGP})
	if err != nil {
		return nil, err
	}
	for _, section := range sections {
		if section.Root != configRootBGP {
			continue
		}
		bgpSubtree, ok := configjson.ParseBGPSubtree(section.Data)
		if !ok {
			return nil, errHealthcheckInvalidBGPConfigJSON
		}
		return bgpSubtree, nil
	}
	return map[string]any{}, nil
}

// healthcheckUnusedGroupFindings reports a warning for every healthcheck probe
// whose group matches no watchdog pool configured on any BGP peer.
func healthcheckUnusedGroupFindings(bgpSubtree map[string]any) []rpc.DoctorCheckDiagnostic {
	hcTree, ok := getMap(bgpSubtree, "healthcheck")
	// refuse-by-default: guards checkHealthcheckGroupsConfig -- absent healthcheck section configures zero probes so no unused-group finding applies
	if !ok {
		return nil
	}
	probeMap, ok := getMap(hcTree, "probe")
	// refuse-by-default: guards checkHealthcheckGroupsConfig -- absent probe map configures zero probes so no unused-group finding applies
	if !ok {
		return nil
	}
	if len(probeMap) == 0 {
		return nil
	}

	configuredPools := collectPeerWatchdogPools(bgpSubtree)
	probeNames := slices.Sorted(maps.Keys(probeMap))
	var findings []rpc.DoctorCheckDiagnostic
	for _, name := range probeNames {
		m, ok := probeMap[name].(map[string]any)
		if !ok {
			continue
		}
		group := getString(m, "group")
		if group == "" {
			continue
		}
		if _, exists := configuredPools[group]; exists {
			continue
		}
		var tb textbuf.Buffer
		tb.Str(probeMsgPrefix).Str(name).
			Str(" targets watchdog group ").Str(group).
			Str(", which no BGP peer configures; announce and withdraw affect zero peers.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPHealthcheckGroupUnused,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fixSetHealthcheckGroupPrefix + name + fixSetHealthcheckGroupSuffix,
		})
	}
	return findings
}

func collectPeerWatchdogPools(bgpSubtree map[string]any) map[string]struct{} {
	pools := make(map[string]struct{})
	configjson.ForEachPeer(bgpSubtree, func(_ string, peerMap, groupMap map[string]any, _ configjson.PeerOrigin) {
		collectWatchdogPoolNamesFromUpdates(groupMap, pools)
		collectWatchdogPoolNamesFromUpdates(peerMap, pools)
	})
	return pools
}

func collectWatchdogPoolNamesFromUpdates(owner map[string]any, pools map[string]struct{}) {
	updateMap, ok := getMap(owner, "update")
	if !ok {
		return
	}
	for _, updateData := range updateMap {
		updateTree, ok := updateData.(map[string]any)
		if !ok {
			continue
		}
		wdMap, ok := getMap(updateTree, "watchdog")
		if !ok {
			continue
		}
		if name := getString(wdMap, "name"); name != "" {
			pools[name] = struct{}{}
		}
	}
}

func fitReportText(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "..."
	if maxBytes <= len(suffix) {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}
