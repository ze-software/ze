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
// across AC-51 (probes in DOWN or timing out) and AC-55 (unapplied or
// unremoved service IPs). Safe for concurrent use.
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
		if diag, ok := probeDownFinding(&rp.config, state, lastFailure, lastTimedOut); ok {
			findings = append(findings, diag)
		}
		if ipt != nil {
			findings = append(findings, ipt.unappliedFindings(rp.config.Name)...)
		}
	}
	return findings
}

// probeDownFinding builds an AC-51 warning when an enabled probe is in DOWN
// state or timing out. Probes disabled by config are not reported.
func probeDownFinding(cfg *ProbeConfig, state State, lastFailure string, lastTimedOut bool) (rpc.DoctorCheckDiagnostic, bool) {
	if cfg.Disable {
		return rpc.DoctorCheckDiagnostic{}, false
	}
	if state == StateDisabled {
		return rpc.DoctorCheckDiagnostic{}, false
	}
	if state != StateDown && !lastTimedOut {
		return rpc.DoctorCheckDiagnostic{}, false
	}

	var tb textbuf.Buffer
	tb.Str(probeMsgPrefix).Str(cfg.Name).Str(" is in state ").Str(stateName(state))
	if lastFailure != "" {
		tb.Str(" (last failure: ").Str(lastFailure).Byte(')')
	}
	tb.Str("; ").Str(probeRouteEffect(cfg, state)).Byte('.')

	return rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorBGPHealthcheckDown,
		Severity: string(diagnostic.SeverityWarning),
		Message:  tb.String(),
		Fix:      fixShowHealthcheckPrefix + cfg.Name,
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

// reportWatchdogDispatchFailed logs and raises a transient error event under
// codeDoctorBGPHealthcheckWatchdogFailed when healthcheck cannot drive
// bgp-watchdog (AC-53). Safe for concurrent use.
func (m *probeManager) reportWatchdogDispatchFailed(probeName, command string, args []string, status string, err error) {
	var msgBuf textbuf.Buffer
	msgBuf.Str(probeMsgPrefix).Str(probeName)
	if err != nil {
		msgBuf.Str(" could not drive bgp-watchdog (").Str(command).Str(": ").Err(err).Byte(')')
	} else {
		msgBuf.Str(" received unexpected bgp-watchdog status ").Quoted(status).Str(" for ").Str(command)
	}
	msgBuf.Str("; the state change did not reach the route")
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)
	subject := fitReportText(probeName, rpc.ReportSubjectMax)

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
