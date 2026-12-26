// Design: docs/architecture/config/transaction-protocol.md -- VPP config verify warnings
// Related: register.go -- wires registerVPPVerifyWarnings into runVPPEngine
// Related: runtime_stats_doctor.go -- companion post-config doctor check sharing needsPerNodeCountersWarning

package vpp

import (
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	vppStatsPerNodeCountersFix     = "set vpp stats per-node-counters true"
	vppStatsPerNodeCountersSubject = "vpp/stats"
	vppStatsPerNodeCountersMessage = "vpp stats groups explicitly selects nodes while per-node-counters is false; VPP publishes no per-node graph counters until per-node-counters is enabled"
)

// needsPerNodeCountersWarning reports whether settings explicitly request the
// nodes telemetry group while leaving per-node-counters disabled. Shared by
// commit verification and the companion post-config doctor check.
func needsPerNodeCountersWarning(settings *VPPSettings) bool {
	if settings == nil {
		return false
	}
	if !settings.Enabled {
		return false
	}
	if !settings.Stats.GroupsExplicit {
		return false
	}
	if !settings.Stats.HasGroup(StatGroupNodes) {
		return false
	}
	return !settings.Stats.PerNodeCounters
}

func verifyVPPWarnings(sections []sdk.ConfigSection) ([]rpc.VerifyWarning, error) {
	settings, present, err := parseVPPTransaction(sections)
	if err != nil {
		return nil, err
	}
	// refuse-by-default: guards vppConfigVerifyHandler -- a delivery without a vpp root carries no vpp telemetry settings to warn about
	if !present {
		return nil, nil
	}
	if !needsPerNodeCountersWarning(settings) {
		return nil, nil
	}
	return []rpc.VerifyWarning{{
		Code:     codeDoctorVPPStatsPerNodeCounters,
		Severity: rpc.VerifyWarningSeverityInfo,
		Subject:  vppStatsPerNodeCountersSubject,
		Message:  vppStatsPerNodeCountersMessage,
		Fix:      vppStatsPerNodeCountersFix,
	}}, nil
}

func vppConfigVerifyHandler(cfgTx *sdk.ConfigTx[*VPPSettings]) sdk.ConfigVerifyWithContextHandler {
	return func(sections []sdk.ConfigSection, _ *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		if err := cfgTx.Verify(sections); err != nil {
			return nil, err
		}
		return verifyVPPWarnings(sections)
	}
}

// registerVPPVerifyWarnings wraps cfgTx.Verify inside OnConfigVerifyWithContext
// so accepted commits return non-blocking info warnings when nodes is selected
// without per-node-counters. MUST be called after cfgTx.Register(p).
func registerVPPVerifyWarnings(p *sdk.Plugin, cfgTx *sdk.ConfigTx[*VPPSettings]) {
	p.OnConfigVerifyWithContext(vppConfigVerifyHandler(cfgTx))
}
