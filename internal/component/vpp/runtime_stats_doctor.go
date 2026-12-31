// Design: docs/research/vpp-deployment-reference.md -- VPP runtime statistics diagnostics

package vpp

import (
	"encoding/json"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	runtimeStatsReportSource = "vpp-stats"
	runtimeStatsFix          = "show warnings"
	doctorDepConfigTree      = "config-tree"
)

func init() {
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name: "vpp-runtime-stats", Phase: diagnostic.DoctorPhaseRuntime, Order: 750,
		Component: componentVPP, Platforms: []string{diagnostic.DoctorPlatformAny},
		Dependencies: []string{"vpp-stats-segment"}, Codes: []string{codeDoctorVPPStats},
		Check: checkRuntimeStats,
	}); err != nil {
		panic("BUG: VPP stats doctor registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name: "vpp-stats-per-node-counters", Phase: diagnostic.DoctorPhasePostConfig, Order: 752,
		Component: componentVPP, Platforms: []string{diagnostic.DoctorPlatformAny},
		Dependencies: []string{doctorDepConfigTree},
		Codes:        []string{codeDoctorVPPStatsPerNodeCounters},
		Check:        checkStatsPerNodeCounters,
	}); err != nil {
		panic("BUG: VPP stats per-node-counters doctor registration failed: " + err.Error())
	}
	health.Register("vpp-stats", report.HealthProbeDegraded(codeDoctorVPPStats))
}

func reportRuntimeStatsFailure(subject string, err error) {
	report.RaiseWarningFix(runtimeStatsReportSource, codeDoctorVPPStats, subject,
		"VPP statistics are unavailable", runtimeStatsFix, map[string]any{reportDetailErrorKey: err.Error()})
}

func checkRuntimeStats(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	var findings []diagnostic.Diagnostic
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Source != runtimeStatsReportSource {
			continue
		}
		if issue.Code != codeDoctorVPPStats {
			continue
		}
		message := issue.Message
		if cause, ok := issue.Detail[reportDetailErrorKey].(string); ok {
			message += ": " + cause
		}
		findings = append(findings, diagnostic.Diagnostic{Code: codeDoctorVPPStats,
			Severity: diagnostic.SeverityWarning, Message: message, Fix: runtimeStatsFix})
	}
	if len(findings) != 0 {
		return findings
	}
	status, reason := report.HealthProbeDegraded(codeDoctorVPPStats)()
	if status != health.StatusHealthy {
		return []diagnostic.Diagnostic{{Code: codeDoctorVPPStats,
			Severity: diagnostic.SeverityWarning, Message: reason, Fix: runtimeStatsFix}}
	}
	if finding, ok := telemetryStatsDoctorFinding(); ok {
		return []diagnostic.Diagnostic{finding}
	}
	return findings
}

func telemetryStatsDoctorFinding() (diagnostic.Diagnostic, bool) {
	if conn := GetActiveConnector(); conn != nil && !conn.IsConnected() {
		return diagnostic.Diagnostic{}, false
	}
	snap, ok := getActiveTelemetrySnapshot()
	if !ok {
		return diagnostic.Diagnostic{}, false
	}
	var enabledCount, pendingCount int
	var failedGroups []string
	var firstErr string
	for i := range snap.Groups {
		g := &snap.Groups[i]
		if !g.Enabled {
			continue
		}
		enabledCount++
		switch g.State {
		case statGroupStatePending:
			pendingCount++
		case statGroupStateError:
			failedGroups = append(failedGroups, g.Name)
			if firstErr == "" && g.LastError != "" {
				firstErr = g.LastError
			}
		}
	}
	if pendingCount > 0 {
		if pendingCount == enabledCount {
			if snap.Connected {
				return diagnostic.Diagnostic{}, false
			}
		}
	}
	if !snap.Connected {
		return telemetryStatsFailureDiag(failedGroups, firstErr), true
	}
	if len(failedGroups) > 0 {
		return telemetryStatsFailureDiag(failedGroups, firstErr), true
	}
	if len(snap.Groups) > 0 && enabledCount == 0 {
		return diagnostic.Diagnostic{
			Code:     codeDoctorVPPStats,
			Severity: diagnostic.SeverityWarning,
			Message:  "VPP stats telemetry has all stat groups disabled",
			Fix:      "set vpp stats groups interfaces",
		}, true
	}
	return diagnostic.Diagnostic{}, false
}

func telemetryStatsFailureDiag(failedGroups []string, firstErr string) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	tb.Str("VPP stats telemetry polling failed")
	if len(failedGroups) > 0 {
		tb.Str(" (groups: ")
		for i, name := range failedGroups {
			if i > 0 {
				tb.Str(", ")
			}
			tb.Str(name)
		}
		tb.Byte(')')
	}
	if firstErr != "" {
		tb.Str(": ").Str(firstErr)
	}
	return diagnostic.Diagnostic{
		Code:     codeDoctorVPPStats,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      runtimeStatsFix,
	}
}

func checkStatsPerNodeCounters(input diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if input.Tree == nil {
		return nil
	}
	tree, ok := input.Tree.(*config.Tree)
	if !ok {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorVPPStatsPerNodeCounters,
			Severity: diagnostic.SeverityError,
			Message:  "vpp stats per-node-counters check received an unexpected config tree value",
			Fix:      validateCmd,
		}}
	}
	container := tree.GetContainer(componentVPP)
	if container == nil {
		return nil
	}
	data, err := json.Marshal(container.ToPluginMap())
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorVPPStatsPerNodeCounters,
			Severity: diagnostic.SeverityError,
			Message:  "vpp stats configuration could not be serialized for inspection: " + err.Error(),
			Fix:      validateCmd,
		}}
	}
	settings, err := ParseSettings(data)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorVPPStatsPerNodeCounters,
			Severity: diagnostic.SeverityError,
			Message:  "vpp stats configuration could not be parsed: " + err.Error(),
			Fix:      validateCmd,
		}}
	}
	if !needsPerNodeCountersWarning(settings) {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorVPPStatsPerNodeCounters,
		Severity: diagnostic.SeverityWarning,
		Message:  vppStatsPerNodeCountersMessage,
		Fix:      vppStatsPerNodeCountersFix,
	}}
}
