// Design: docs/functional-tests.md -- end-to-end VPP telemetry stat-groups functional fixture (AC-1..AC-8).
// Related: register_vpp_telemetry_groups.go -- registers vpp/vpp-telemetry-groups.
// Related: vpp_telemetry_groups_rig.go -- daemon, stub, SSH CLI, and REST API rig helpers.
// Related: vpp_telemetry_groups_prom.go -- Prometheus exposition parser and show vpp payload assertions.

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppTelemetryGroupsDriverName = "vpp/vpp-telemetry-groups"

	vppTelDoctorCodePerNode = "doctor-vpp-stats-per-node-counters"
	vppTelDoctorFixPerNode  = "set vpp stats per-node-counters true"
	vppTelDoctorSubjPerNode = "vpp/stats"
	vppTelRefusalHeadline   = "vpp stats telemetry settings require VPP to be enabled"
	vppTelRefusalFix        = "set vpp enabled true"

	vppTelCmdShowVPP              = "show vpp"
	vppTelCmdShowVPPJSON          = "show vpp | json"
	vppTelCmdShowVPPTelemetry     = "show vpp | telemetry"
	vppTelCmdShowVPPTelemetryJSON = "show vpp | telemetry | json"
	vppTelCmdShowVPPShortJSON     = "show vpp telemetry | json"
	vppTelCmdShowDoctorJSON       = "show doctor | json"

	vppTelSectionStats     = "stats"
	vppTelLeafGroups       = "groups"
	vppTelLeafPollInterval = "poll-interval"

	vppTelPollDelay    = 100 * time.Millisecond
	vppTelCLIPollDelay = 150 * time.Millisecond
	vppTelStubDeadline = 180
)

// vppTelemetryGroupsDriver proves AC-1 through AC-8 end to end against real
// VPP v26.06 memfd statseg sockets served by `le test vpp stub --stats-socket`.
func vppTelemetryGroupsDriver(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: " + vppTelemetryGroupsDriverName + " <prom-port> <rest-port> <per-node-prom-port>")
	}
	promPort, err := parsePort(args, 0)
	if err != nil {
		return fmt.Errorf("prometheus port: %w", err)
	}
	restPort, err := parsePort(args, 1)
	if err != nil {
		return fmt.Errorf("REST port: %w", err)
	}
	perNodePromPort, err := parsePort(args, 2)
	if err != nil {
		return fmt.Errorf("per-node prometheus port: %w", err)
	}

	login, err := vppForwardingShowLogin(ctx)
	if err != nil {
		return err
	}

	if err := runVPPTelemetryDisabledCases(ctx, login); err != nil {
		return fmt.Errorf("AC-7 / disabled VPP: %w", err)
	}
	if err := runVPPTelemetryLiveCase(ctx, login, promPort, restPort); err != nil {
		return fmt.Errorf("AC-1..AC-4, AC-6, AC-8 live telemetry: %w", err)
	}
	if err := runVPPTelemetryPerNodeCountersCase(ctx, login, perNodePromPort); err != nil {
		return fmt.Errorf("AC-5 per-node-counters: %w", err)
	}

	var ok textbuf.Buffer
	return ok.Str("OK: VPP telemetry stat groups verified AC-1..AC-8 end to end\n").StdErr()
}

// runVPPTelemetryDisabledCases verifies AC-7 config refusals when vpp enabled
// is false and confirms `show vpp | json` stays reachable when VPP is disabled.
func runVPPTelemetryDisabledCases(ctx context.Context, login string) error {
	dir, _, _, err := vppWorkPaths("vpp-tel-off-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	valEnv := childEnvironment(daemonEnvironment(os.Environ(), dir, daemonStoreMemory), map[string]string{
		vppEnvXDGDataHome: dir,
	})
	refusedConfigs := []struct {
		label string
		stats string
	}{
		{label: "explicit groups", stats: "groups [ errors ];"},
		{label: "explicit per-node-counters", stats: "per-node-counters true;"},
	}
	for _, tc := range refusedConfigs {
		var cfg textbuf.Buffer
		cfg.Str("environment {\n}\n").
			Str("bgp { router-id 10.0.0.1; session { asn { local 65533; } } }\n").
			Str("vpp { enabled false; stats { ").Str(tc.stats).Str(" } }\n")
		code, stdout, stderr, runErr := runCaptured(ctx, valEnv, cfg.String(), "ze", argConfig, "validate", "-")
		if runErr != nil {
			return fmt.Errorf("validate (%s): %w", tc.label, runErr)
		}
		combined := stdout + "\n" + stderr
		if code == 0 {
			return fmt.Errorf("validate (%s) unexpectedly succeeded (exit 0): %s", tc.label, combined)
		}
		if !strings.Contains(combined, vppTelRefusalHeadline) {
			return fmt.Errorf("validate (%s) refusal missing %q: %s", tc.label, vppTelRefusalHeadline, combined)
		}
		if !strings.Contains(combined, vppTelRefusalFix) {
			return fmt.Errorf("validate (%s) refusal missing fix %q: %s", tc.label, vppTelRefusalFix, combined)
		}
	}

	// Judge note #3: `show vpp | json` stays reachable when `vpp enabled false`.
	var disabledCfg textbuf.Buffer
	disabledCfg.Str("environment {\n}\n").
		Str("bgp { router-id 10.0.0.1; session { asn { local 65533; } } }\n").
		Str("vpp { enabled false; }\n").
		Str(login)

	rig, stop, err := startVPPTelRig(ctx, &vppTelStartSpec{
		prefix: "vpp-tel-disabled-",
		config: disabledCfg.String(),
	})
	if err != nil {
		return err
	}
	defer stop()

	raw, err := rig.askSSH(ctx, vppTelCmdShowVPPJSON)
	if err != nil {
		return fmt.Errorf("show vpp while VPP disabled: %w", err)
	}
	payload, err := decodeShowVPPPayload(raw)
	if err != nil {
		return err
	}
	if payload.Enabled {
		return fmt.Errorf("show vpp enabled = true while vpp enabled false: %+v", payload)
	}
	if payload.StartMethod != "" {
		return fmt.Errorf("show vpp start-method = %q while disabled, want empty", payload.StartMethod)
	}
	if payload.Connected {
		return fmt.Errorf("show vpp connected = true while vpp enabled false: %+v", payload)
	}
	if err := verifyVPPTelemetrySection(&payload.Telemetry, false, "", 0, false, vppTelExpectDisabledGroups()); err != nil {
		return fmt.Errorf("show vpp while disabled: %w", err)
	}
	return nil
}

// runVPPTelemetryLiveCase proves AC-1, AC-2, AC-3, AC-4, AC-6, and AC-8 over
// one continuous VPP stub process with zero VPP disconnect or restart.
func runVPPTelemetryLiveCase(ctx context.Context, login string, promPort, restPort int) error {
	dir, apiSocket, logPath, err := vppWorkPaths("vpp-tel-live-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	statsSocket := filepath.Join(dir, "stats.sock")
	if len(statsSocket) >= 108 {
		return fmt.Errorf("stats socket path too long: %s", statsSocket)
	}
	errorBumpFile := filepath.Join(dir, "error.bump")
	errorsFaultFile := filepath.Join(dir, "errors.fail")

	var cfg textbuf.Buffer
	cfg.Str("environment {\n\tapi-server {\n\t\trest {\n\t\t\tenabled true;\n\t\t\tserver main {\n\t\t\t\tip ").
		Str(addrLoopback).Str(";\n\t\t\t\tport ").Int(int64(restPort)).Str(";\n\t\t\t}\n\t\t}\n\t}\n}\n").
		Str("bgp { router-id 10.0.0.1; session { asn { local 65533; } } }\n").
		Str("telemetry {\n\tprometheus {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip ").
		Str(addrLoopback).Str(";\n\t\t\tport ").Int(int64(promPort)).Str(";\n\t\t}\n\t\tnetdata { enabled false; }\n\t}\n}\n").
		Str("vpp {\n\tenabled true;\n\tapi-socket ").Str(apiSocket).Str(";\n").
		Str("\tlcp { enabled false; }\n").
		Str("\tstats {\n\t\tsocket-path ").Str(statsSocket).Str(";\n\t\tpoll-interval 1;\n\t}\n}\n").
		Str(login)

	rig, stop, err := startVPPTelRig(ctx, &vppTelStartSpec{
		dir:         dir,
		apiSocket:   apiSocket,
		statsSocket: statsSocket,
		stubLog:     logPath,
		stubArgs: []string{
			"--stats-socket", statsSocket,
			"--stats-error-bump-file", errorBumpFile,
			"--inject", "stats:errors:fail:while=" + errorsFaultFile,
		},
		config:   cfg.String(),
		promPort: promPort,
		restPort: restPort,
	})
	if err != nil {
		return err
	}
	defer stop()

	// Step 2 (AC-1 & AC-8): default 6 groups, legacy 13 names preserved, workers absent.
	if err := verifyVPPTelStepInitialDefaults(ctx, rig); err != nil {
		return fmt.Errorf("AC-1/AC-8 default groups: %w", err)
	}

	// Step 3 (AC-6): Poll 2+ symlink UpdateDir refresh advances /err/ counters 17->42, 5->30.
	if err := verifyVPPTelStepErrorBump(ctx, rig, errorBumpFile); err != nil {
		return fmt.Errorf("AC-6 symlink UpdateDir refresh: %w", err)
	}

	connectsBefore, err := vppTelCountStubConnects(rig.stubLog)
	if err != nil {
		return fmt.Errorf("count stub connects before hot-reload: %w", err)
	}
	zeConnectsBefore := strings.Count(rig.ze.output.String(), vppFWConnectedMsg)

	// Step 4 (AC-2 & AC-3): live hot-reload to [interfaces errors nodes workers]
	// with poll-interval 15, non-blocking VerifyWarning, doctor warning, zero VPP restart.
	if err := verifyVPPTelStepHotReloadAndWarning(ctx, rig, connectsBefore, zeConnectsBefore); err != nil {
		return fmt.Errorf("AC-2/AC-3 hot-reload & warning: %w", err)
	}

	// Step 5 (AC-4): isolated single-group failure for errors and clean recovery.
	if err := verifyVPPTelStepErrorFaultAndRecovery(ctx, rig, errorsFaultFile, connectsBefore, zeConnectsBefore); err != nil {
		return fmt.Errorf("AC-4 isolated failure & recovery: %w", err)
	}
	return nil
}

// runVPPTelemetryPerNodeCountersCase proves AC-5: enabling per-node-counters
// against a stub with --stats-per-node-counters populates exact ze_vpp_node_*
// metrics, marks show vpp nodes state "ok", and clears the per-node-counters warning.
func runVPPTelemetryPerNodeCountersCase(ctx context.Context, login string, promPort int) error {
	dir, apiSocket, logPath, err := vppWorkPaths("vpp-tel-nodes-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	statsSocket := filepath.Join(dir, "stats.sock")
	if len(statsSocket) >= 108 {
		return fmt.Errorf("stats socket path too long: %s", statsSocket)
	}

	var cfg textbuf.Buffer
	cfg.Str("environment {\n}\n").
		Str("bgp { router-id 10.0.0.1; session { asn { local 65533; } } }\n").
		Str("telemetry {\n\tprometheus {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip ").
		Str(addrLoopback).Str(";\n\t\t\tport ").Int(int64(promPort)).Str(";\n\t\t}\n\t\tnetdata { enabled false; }\n\t}\n}\n").
		Str("vpp {\n\tenabled true;\n\tapi-socket ").Str(apiSocket).Str(";\n").
		Str("\tlcp { enabled false; }\n").
		Str("\tstats {\n\t\tsocket-path ").Str(statsSocket).Str(";\n\t\tpoll-interval 1;\n\t\tper-node-counters true;\n\t}\n}\n").
		Str(login)

	rig, stop, err := startVPPTelRig(ctx, &vppTelStartSpec{
		dir:         dir,
		apiSocket:   apiSocket,
		statsSocket: statsSocket,
		stubLog:     logPath,
		stubArgs: []string{
			"--stats-socket", statsSocket,
			"--stats-per-node-counters",
		},
		config:   cfg.String(),
		promPort: promPort,
	})
	if err != nil {
		return err
	}
	defer stop()

	snap, err := awaitPromMetrics(
		ctx,
		rig.metricsURL,
		WaitAttempts(20, vppTelPollDelay, 150),
		"await per-node-counters metrics",
		func(s *promMetricsSnapshot) bool {
			if !s.hasExact(vppTelMetricStatsUp, nil, 1) {
				return false
			}
			return s.hasExact(vppTelMetricNodeClocks, map[string]string{vppTelLabelNode: vppTelErrNodeIP4}, 9000)
		},
	)
	if err != nil {
		return err
	}

	checks := []struct {
		metric string
		node   string
		want   float64
	}{
		{vppTelMetricNodeClocks, vppTelErrNodeIP4, 9000},
		{vppTelMetricNodeVectors, vppTelErrNodeIP4, 300},
		{vppTelMetricNodeCalls, vppTelErrNodeIP4, 75},
		{vppTelMetricNodeClocks, vppTelErrNodeEth, 5000},
		{vppTelMetricNodeVectors, vppTelErrNodeEth, 200},
		{vppTelMetricNodeCalls, vppTelErrNodeEth, 60},
	}
	for _, c := range checks {
		if err := snap.requireExact(c.metric, map[string]string{vppTelLabelNode: c.node}, c.want); err != nil {
			return err
		}
	}
	if err := snap.requireExact(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: vppTelGroupNodes}, 1); err != nil {
		return err
	}

	raw, err := rig.askSSH(ctx, vppTelCmdShowVPPTelemetryJSON)
	if err != nil {
		return err
	}
	sec, err := decodeShowVPPTelemetry(raw)
	if err != nil {
		return err
	}
	wantGroups := map[string]vppTelExpectedGroup{
		vppTelGroupInterfaces:  {enabled: true, state: vppTelStateOK},
		vppTelGroupNodes:       {enabled: true, state: vppTelStateOK},
		vppTelGroupSystem:      {enabled: true, state: vppTelStateOK},
		vppTelGroupErrors:      {enabled: true, state: vppTelStateOK},
		vppTelGroupBufferPools: {enabled: true, state: vppTelStateOK},
		vppTelGroupMemory:      {enabled: true, state: vppTelStateOK},
		vppTelGroupWorkers:     {enabled: false, state: vppTelStateDisabled},
	}
	if err := verifyVPPTelemetrySection(&sec, true, statsSocket, 1, true, wantGroups); err != nil {
		return fmt.Errorf("show vpp telemetry with per-node-counters true: %w", err)
	}

	findings, err := rig.doctorFindings(ctx)
	if err != nil {
		return err
	}
	if wedgedFinding(findings, vppTelDoctorCodePerNode, false) != nil {
		return fmt.Errorf("unexpected %s doctor warning when per-node-counters is true: %v", vppTelDoctorCodePerNode, findings)
	}
	return nil
}

func verifyVPPTelStepInitialDefaults(ctx context.Context, rig *vppTelDaemonRig) error {
	snap, err := awaitPromMetrics(
		ctx,
		rig.metricsURL,
		WaitAttempts(25, vppTelPollDelay, 200),
		"await initial default 6 groups on /metrics",
		vppTelAllDefaultGroupUp,
	)
	if err != nil {
		return err
	}

	if err := snap.requireSeriesAbsent(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: vppTelGroupWorkers}); err != nil {
		return err
	}
	if err := snap.requireMetricAbsent(vppTelMetricWorkerRate); err != nil {
		return err
	}
	if err := snap.requireMetricAbsent(vppTelMetricNodeClocks); err != nil {
		return err
	}
	if err := snap.requireMetricAbsent(vppTelMetricNodeVectors); err != nil {
		return err
	}
	if err := snap.requireMetricAbsent(vppTelMetricNodeCalls); err != nil {
		return err
	}

	exactChecks := []struct {
		metric string
		labels map[string]string
		want   float64
	}{
		// Legacy 13 names (interface + system + stats_up).
		{vppTelMetricIfaceRxPackets, map[string]string{vppTelLabelInterface: vppTelIfaceEth0}, 150},
		{vppTelMetricIfaceTxPackets, map[string]string{vppTelLabelInterface: vppTelIfaceEth0}, 120},
		{vppTelMetricIfaceRxBytes, map[string]string{vppTelLabelInterface: vppTelIfaceEth0}, 96000},
		{vppTelMetricIfaceTxBytes, map[string]string{vppTelLabelInterface: vppTelIfaceEth0}, 76800},
		{vppTelMetricIfaceDrops, map[string]string{vppTelLabelInterface: vppTelIfaceEth0}, 5},
		{vppTelMetricIfaceRxErrors, map[string]string{vppTelLabelInterface: vppTelIfaceEth0}, 3},
		{vppTelMetricIfaceTxErrors, map[string]string{vppTelLabelInterface: vppTelIfaceEth0}, 2},
		{vppTelMetricIfaceRxPackets, map[string]string{vppTelLabelInterface: vppTelIfaceLocal0}, 15},
		{vppTelMetricSysVectorRate, nil, 42},
		{vppTelMetricSysInputRate, nil, 1000},
		// New default groups: errors (Poll 1), buffer-pools, memory.
		{vppTelMetricErrorCount, map[string]string{vppTelLabelNode: vppTelErrNodeIP4, vppTelLabelReason: vppTelErrReasonTTL}, 17},
		{vppTelMetricErrorCount, map[string]string{vppTelLabelNode: vppTelErrNodeEth, vppTelLabelReason: vppTelErrReasonMAC}, 5},
		{vppTelMetricBufCached, map[string]string{vppTelLabelPool: vppTelPoolDefault}, 256},
		{vppTelMetricBufUsed, map[string]string{vppTelLabelPool: vppTelPoolDefault}, 1024},
		{vppTelMetricBufAvailable, map[string]string{vppTelLabelPool: vppTelPoolDefault}, 15104},
		{vppTelMetricMemTotal, map[string]string{vppTelLabelHeap: vppTelHeapMain}, 67108864},
		{vppTelMetricMemUsed, map[string]string{vppTelLabelHeap: vppTelHeapMain}, 16777216},
		{vppTelMetricMemFree, map[string]string{vppTelLabelHeap: vppTelHeapMain}, 50331648},
		{vppTelMetricMemTotal, map[string]string{vppTelLabelHeap: vppTelHeapStatSeg}, 33554432},
		{vppTelMetricMemUsed, map[string]string{vppTelLabelHeap: vppTelHeapStatSeg}, 4194304},
		{vppTelMetricMemFree, map[string]string{vppTelLabelHeap: vppTelHeapStatSeg}, 29360128},
	}
	for _, c := range exactChecks {
		if err := snap.requireExact(c.metric, c.labels, c.want); err != nil {
			return err
		}
	}

	// AC-8: show vpp | json, show vpp | telemetry | json, show vpp telemetry | json,
	// and REST /api/v1/execute all return identical telemetry subtrees.
	wantGroups := map[string]vppTelExpectedGroup{
		vppTelGroupInterfaces:  {enabled: true, state: vppTelStateOK},
		vppTelGroupNodes:       {enabled: true, state: vppTelStateEmpty},
		vppTelGroupSystem:      {enabled: true, state: vppTelStateOK},
		vppTelGroupErrors:      {enabled: true, state: vppTelStateOK},
		vppTelGroupBufferPools: {enabled: true, state: vppTelStateOK},
		vppTelGroupMemory:      {enabled: true, state: vppTelStateOK},
		vppTelGroupWorkers:     {enabled: false, state: vppTelStateDisabled},
	}

	rawFull, err := rig.askSSH(ctx, vppTelCmdShowVPPJSON)
	if err != nil {
		return err
	}
	fullPayload, err := decodeShowVPPPayload(rawFull)
	if err != nil {
		return err
	}
	if !fullPayload.Enabled {
		return errors.New("show vpp enabled = false, want true")
	}
	if fullPayload.StartMethod != "exec" {
		return fmt.Errorf("show vpp start-method = %q, want %q", fullPayload.StartMethod, "exec")
	}
	if !fullPayload.Connected {
		return errors.New("show vpp connected = false, want true")
	}
	if fullPayload.APISocket != rig.apiSocket {
		return fmt.Errorf("show vpp api-socket = %q, want %q", fullPayload.APISocket, rig.apiSocket)
	}
	if err := verifyVPPTelemetrySection(&fullPayload.Telemetry, true, rig.statsSocket, 1, false, wantGroups); err != nil {
		return fmt.Errorf("show vpp | json: %w", err)
	}

	rawPipe, err := rig.askSSH(ctx, vppTelCmdShowVPPTelemetryJSON)
	if err != nil {
		return err
	}
	pipeSection, err := decodeShowVPPTelemetry(rawPipe)
	if err != nil {
		return err
	}
	if err := telemetrySectionsStructurallyEqual(&fullPayload.Telemetry, &pipeSection); err != nil {
		return fmt.Errorf("show vpp | telemetry | json vs show vpp | json: %w", err)
	}

	rawShort, err := rig.askSSH(ctx, vppTelCmdShowVPPShortJSON)
	if err != nil {
		return err
	}
	shortSection, err := decodeShowVPPTelemetry(rawShort)
	if err != nil {
		return err
	}
	if err := telemetrySectionsStructurallyEqual(&fullPayload.Telemetry, &shortSection); err != nil {
		return fmt.Errorf("show vpp telemetry | json vs show vpp | json: %w", err)
	}

	restFullRaw, err := rig.restExecute(ctx, vppTelCmdShowVPP)
	if err != nil {
		return fmt.Errorf("REST execute %q: %w", vppTelCmdShowVPP, err)
	}
	restFull, err := decodeShowVPPPayload(string(restFullRaw))
	if err != nil {
		return err
	}
	if err := telemetrySectionsStructurallyEqual(&fullPayload.Telemetry, &restFull.Telemetry); err != nil {
		return fmt.Errorf("REST show vpp vs SSH show vpp: %w", err)
	}

	restPipeRaw, err := rig.restExecute(ctx, vppTelCmdShowVPPTelemetry)
	if err != nil {
		return fmt.Errorf("REST execute %q: %w", vppTelCmdShowVPPTelemetry, err)
	}
	restPipe, err := decodeShowVPPTelemetry(string(restPipeRaw))
	if err != nil {
		return err
	}
	if err := telemetrySectionsStructurallyEqual(&fullPayload.Telemetry, &restPipe); err != nil {
		return fmt.Errorf("REST show vpp | telemetry vs SSH show vpp: %w", err)
	}
	return nil
}

func verifyVPPTelStepErrorBump(ctx context.Context, rig *vppTelDaemonRig, errorBumpFile string) error {
	if err := writeFileAtomic(errorBumpFile, "25\n"); err != nil {
		return fmt.Errorf("write error bump file: %w", err)
	}
	_, err := awaitPromMetrics(
		ctx,
		rig.metricsURL,
		WaitAttempts(15, vppTelPollDelay, 120),
		"await Poll 2+ symlink UpdateDir error bump (17->42, 5->30)",
		func(s *promMetricsSnapshot) bool {
			if !s.hasExact(vppTelMetricErrorCount, map[string]string{vppTelLabelNode: vppTelErrNodeIP4, vppTelLabelReason: vppTelErrReasonTTL}, 42) {
				return false
			}
			return s.hasExact(vppTelMetricErrorCount, map[string]string{vppTelLabelNode: vppTelErrNodeEth, vppTelLabelReason: vppTelErrReasonMAC}, 30)
		},
	)
	return err
}

func verifyVPPTelStepHotReloadAndWarning(ctx context.Context, rig *vppTelDaemonRig, connectsBefore, zeConnectsBefore int) error {
	verifyResp, err := rig.restEditVerifyAndCommit(ctx, []vppTelConfigEdit{
		{path: []string{actionVPPTest, vppTelSectionStats, vppTelLeafGroups}, value: vppTelGroupInterfaces},
		{path: []string{actionVPPTest, vppTelSectionStats, vppTelLeafGroups}, value: vppTelGroupErrors},
		{path: []string{actionVPPTest, vppTelSectionStats, vppTelLeafGroups}, value: vppTelGroupNodes},
		{path: []string{actionVPPTest, vppTelSectionStats, vppTelLeafGroups}, value: vppTelGroupWorkers},
		{path: []string{actionVPPTest, vppTelSectionStats, vppTelLeafPollInterval}, value: "15"},
	})
	if err != nil {
		return err
	}
	if !verifyResp.Valid {
		return fmt.Errorf("expected verify valid=true with non-blocking warning, got %+v", verifyResp)
	}
	if err := requireVPPTelPerNodeWarning(verifyResp.Warnings); err != nil {
		return err
	}

	snap, err := awaitPromMetrics(
		ctx,
		rig.metricsURL,
		WaitAttempts(20, vppTelPollDelay, 150),
		"await hot-reloaded workers enabled and buffer-pools/memory/system cleared",
		func(s *promMetricsSnapshot) bool {
			if !s.hasExact(vppTelMetricWorkerRate, map[string]string{vppTelLabelWorker: "0"}, 12) {
				return false
			}
			if !s.hasExact(vppTelMetricWorkerRate, map[string]string{vppTelLabelWorker: "1"}, 34) {
				return false
			}
			if !s.hasExact(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: vppTelGroupWorkers}, 1) {
				return false
			}
			if s.hasAny(vppTelMetricBufCached) {
				return false
			}
			if s.hasAny(vppTelMetricMemTotal) {
				return false
			}
			if _, ok := s.value(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: vppTelGroupBufferPools}); ok {
				return false
			}
			if _, ok := s.value(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: vppTelGroupMemory}); ok {
				return false
			}
			_, sysUpPresent := s.value(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: vppTelGroupSystem})
			return !sysUpPresent
		},
	)
	if err != nil {
		return err
	}

	for _, absentMetric := range []string{
		vppTelMetricBufCached, vppTelMetricBufUsed, vppTelMetricBufAvailable,
		vppTelMetricMemTotal, vppTelMetricMemUsed, vppTelMetricMemFree,
	} {
		if err := snap.requireMetricAbsent(absentMetric); err != nil {
			return err
		}
	}

	if err := assertNoVPPRestart(rig, connectsBefore, zeConnectsBefore); err != nil {
		return err
	}

	if err := rig.awaitDoctorFinding(ctx, vppTelDoctorCodePerNode, vppTelDoctorFixPerNode); err != nil {
		return fmt.Errorf("AC-3 post-config doctor warning: %w", err)
	}

	raw, err := rig.askSSH(ctx, vppTelCmdShowVPPTelemetryJSON)
	if err != nil {
		return err
	}
	sec, err := decodeShowVPPTelemetry(raw)
	if err != nil {
		return err
	}
	wantGroups := map[string]vppTelExpectedGroup{
		vppTelGroupInterfaces:  {enabled: true, state: vppTelStateOK},
		vppTelGroupNodes:       {enabled: true, state: vppTelStateEmpty},
		vppTelGroupSystem:      {enabled: false, state: vppTelStateDisabled},
		vppTelGroupErrors:      {enabled: true, state: vppTelStateOK},
		vppTelGroupBufferPools: {enabled: false, state: vppTelStateDisabled},
		vppTelGroupMemory:      {enabled: false, state: vppTelStateDisabled},
		vppTelGroupWorkers:     {enabled: true, state: vppTelStateOK},
	}
	return verifyVPPTelemetrySection(&sec, true, rig.statsSocket, 15, false, wantGroups)
}

func verifyVPPTelStepErrorFaultAndRecovery(
	ctx context.Context,
	rig *vppTelDaemonRig,
	errorsFaultFile string,
	connectsBefore, zeConnectsBefore int,
) error {
	if err := os.WriteFile(errorsFaultFile, nil, 0o600); err != nil {
		return fmt.Errorf("create errors fault file: %w", err)
	}

	// Trigger one immediate poll via hot-reloading poll-interval >= 20s so the
	// ticker stays quiet past GoVPP's UpdateDir failure before any later poll
	// could call PrepareDir. Retry distinct intervals if the stub's 25ms watch
	// loop had not yet applied the fault when the first immediate poll ran.
	var faultedSnap *promMetricsSnapshot
	var lastInterval uint16
	for _, iv := range []uint16{20, 21, 22, 23} {
		lastInterval = iv
		if _, err := rig.restEditVerifyAndCommit(ctx, []vppTelConfigEdit{
			{path: []string{actionVPPTest, vppTelSectionStats, vppTelLeafPollInterval}, value: strconv.Itoa(int(iv))},
		}); err != nil {
			return fmt.Errorf("trigger fault poll (poll-interval %d): %w", iv, err)
		}
		snap, err := awaitPromMetrics(
			ctx,
			rig.metricsURL,
			20,
			"await isolated errors failure",
			func(s *promMetricsSnapshot) bool {
				if !s.hasExact(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: vppTelGroupErrors}, 0) {
					return false
				}
				return !s.hasAny(vppTelMetricErrorCount)
			},
		)
		if err == nil {
			faultedSnap = snap
			break
		}
	}
	if faultedSnap == nil {
		return errors.New("errors group never transitioned to group_up=0 after fault injection")
	}

	if err := faultedSnap.requireExact(vppTelMetricStatsUp, nil, 1); err != nil {
		return err
	}
	if err := faultedSnap.requireExact(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: vppTelGroupErrors}, 0); err != nil {
		return err
	}
	if err := faultedSnap.requireMetricAbsent(vppTelMetricErrorCount); err != nil {
		return err
	}
	for _, healthyGrp := range []string{vppTelGroupInterfaces, vppTelGroupNodes, vppTelGroupWorkers} {
		if err := faultedSnap.requireExact(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: healthyGrp}, 1); err != nil {
			return err
		}
	}
	if err := faultedSnap.requireExact(vppTelMetricWorkerRate, map[string]string{vppTelLabelWorker: "0"}, 12); err != nil {
		return err
	}
	if err := faultedSnap.requireExact(vppTelMetricWorkerRate, map[string]string{vppTelLabelWorker: "1"}, 34); err != nil {
		return err
	}

	raw, err := rig.askSSH(ctx, vppTelCmdShowVPPTelemetryJSON)
	if err != nil {
		return err
	}
	sec, err := decodeShowVPPTelemetry(raw)
	if err != nil {
		return err
	}
	wantFaulted := map[string]vppTelExpectedGroup{
		vppTelGroupInterfaces:  {enabled: true, state: vppTelStateOK},
		vppTelGroupNodes:       {enabled: true, state: vppTelStateEmpty},
		vppTelGroupSystem:      {enabled: false, state: vppTelStateDisabled},
		vppTelGroupErrors:      {enabled: true, state: vppTelStateError, wantErrorMsg: true},
		vppTelGroupBufferPools: {enabled: false, state: vppTelStateDisabled},
		vppTelGroupMemory:      {enabled: false, state: vppTelStateDisabled},
		vppTelGroupWorkers:     {enabled: true, state: vppTelStateOK},
	}
	if err := verifyVPPTelemetrySection(&sec, true, rig.statsSocket, lastInterval, false, wantFaulted); err != nil {
		return fmt.Errorf("show vpp telemetry during errors fault: %w", err)
	}

	// Remove fault file and hot-reload poll-interval to 1s for recovery.
	if err := os.Remove(errorsFaultFile); err != nil {
		return fmt.Errorf("remove errors fault file: %w", err)
	}
	if _, err := rig.restEditVerifyAndCommit(ctx, []vppTelConfigEdit{
		{path: []string{actionVPPTest, vppTelSectionStats, vppTelLeafPollInterval}, value: "1"},
	}); err != nil {
		return fmt.Errorf("hot-reload poll-interval 1 for recovery: %w", err)
	}

	_, err = awaitPromMetrics(
		ctx,
		rig.metricsURL,
		WaitAttempts(20, vppTelPollDelay, 150),
		"await errors group recovery on /metrics",
		func(s *promMetricsSnapshot) bool {
			if !s.hasExact(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: vppTelGroupErrors}, 1) {
				return false
			}
			if !s.hasExact(vppTelMetricErrorCount, map[string]string{vppTelLabelNode: vppTelErrNodeIP4, vppTelLabelReason: vppTelErrReasonTTL}, 42) {
				return false
			}
			return s.hasExact(vppTelMetricErrorCount, map[string]string{vppTelLabelNode: vppTelErrNodeEth, vppTelLabelReason: vppTelErrReasonMAC}, 30)
		},
	)
	if err != nil {
		return err
	}

	wantRecovered := map[string]vppTelExpectedGroup{
		vppTelGroupInterfaces:  {enabled: true, state: vppTelStateOK},
		vppTelGroupNodes:       {enabled: true, state: vppTelStateEmpty},
		vppTelGroupSystem:      {enabled: false, state: vppTelStateDisabled},
		vppTelGroupErrors:      {enabled: true, state: vppTelStateOK},
		vppTelGroupBufferPools: {enabled: false, state: vppTelStateDisabled},
		vppTelGroupMemory:      {enabled: false, state: vppTelStateDisabled},
		vppTelGroupWorkers:     {enabled: true, state: vppTelStateOK},
	}
	var lastShowErr error
	recovered := Poll(ctx, WaitAttempts(15, vppTelCLIPollDelay, 80), vppTelCLIPollDelay, func() bool {
		out, askErr := rig.askSSH(ctx, vppTelCmdShowVPPTelemetryJSON)
		if askErr != nil {
			lastShowErr = askErr
			return false
		}
		got, decErr := decodeShowVPPTelemetry(out)
		if decErr != nil {
			lastShowErr = decErr
			return false
		}
		lastShowErr = verifyVPPTelemetrySection(&got, true, rig.statsSocket, 1, false, wantRecovered)
		// refuse-by-default: guards verifyVPPTelStepErrorFaultAndRecovery -- false retries until show vpp reports recovery; lastShowErr is returned on timeout.
		return lastShowErr == nil
	})
	if !recovered {
		return fmt.Errorf("show vpp telemetry did not recover after fault removal: %w", lastShowErr)
	}

	return assertNoVPPRestart(rig, connectsBefore, zeConnectsBefore)
}

func assertNoVPPRestart(rig *vppTelDaemonRig, connectsBefore, zeConnectsBefore int) error {
	connectsAfter, err := vppTelCountStubConnects(rig.stubLog)
	if err != nil {
		return fmt.Errorf("count stub connects after hot-reload: %w", err)
	}
	if connectsAfter != connectsBefore {
		return fmt.Errorf("VPP stub sockclnt_create count changed %d -> %d (unexpected VPP reconnect)", connectsBefore, connectsAfter)
	}
	zeConnectsAfter := strings.Count(rig.ze.output.String(), vppFWConnectedMsg)
	if zeConnectsAfter != zeConnectsBefore {
		return fmt.Errorf("daemon GoVPP connected count changed %d -> %d (unexpected VPP restart)", zeConnectsBefore, zeConnectsAfter)
	}
	return nil
}

func requireVPPTelPerNodeWarning(warnings []vppTelRESTWarning) error {
	for _, w := range warnings {
		if w.Code != vppTelDoctorCodePerNode {
			continue
		}
		if w.Severity != logLevelInfo {
			return fmt.Errorf("warning %s severity = %q, want info", w.Code, w.Severity)
		}
		if w.Subject != vppTelDoctorSubjPerNode {
			return fmt.Errorf("warning %s subject = %q, want %q", w.Code, w.Subject, vppTelDoctorSubjPerNode)
		}
		if w.Fix != vppTelDoctorFixPerNode {
			return fmt.Errorf("warning %s fix = %q, want %q", w.Code, w.Fix, vppTelDoctorFixPerNode)
		}
		return nil
	}
	return fmt.Errorf("verify response missing warning %s: %+v", vppTelDoctorCodePerNode, warnings)
}
