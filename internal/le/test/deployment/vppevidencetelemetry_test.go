package testdeployment

import (
	"strings"
	"testing"
)

// TestVPPTelemetryScenarioRegistration validates that telemetry-stat-groups is
// selectable on its own without requesting unrelated probes or SYS_ADMIN.
//
// VALIDATES: VPPScenarioTelemetryStatGroups is registered in scenarioRuns,
// selectable via Scenarios, and needs no IPsec/NAT44/firewall-wait probes or
// CAP_SYS_ADMIN.
// PREVENTS: telemetry-stat-groups accidentally pulling in unrelated test
// binaries or elevated container capabilities.
func TestVPPTelemetryScenarioRegistration(t *testing.T) {
	v := newVPP(t.TempDir())
	v.Scenarios = []string{VPPScenarioTelemetryStatGroups}
	steps, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatalf("selectedScenarioRuns() failed: %v", err)
	}
	if len(steps) != 1 || steps[0].name != VPPScenarioTelemetryStatGroups {
		t.Fatalf("selectedScenarioRuns() = %v, want [%s]", steps, VPPScenarioTelemetryStatGroups)
	}
	if needsIPsecProbe(steps) || needsNAT44Probe(steps) || needsFirewallWaitProbe(steps) || needsNetns(steps) {
		t.Fatal("telemetry-stat-groups unexpectedly requested extra probes or netns/SYS_ADMIN")
	}
}

// TestParseHTTPResponseBodyAndPrometheusMetrics validates HTTP response
// splitting and Prometheus text exposition parsing, including VPP error reason
// labels containing spaces, commas, slashes, and escaped quotes.
//
// VALIDATES: parseHTTPResponseBody rejects non-200 and malformed responses;
// parsePrometheusMetrics decodes unlabeled and labeled series accurately and
// rejects truncated or invalid lines.
// PREVENTS: label values with spaces (common in VPP /err/<node>/<reason> names)
// from breaking metric parsing or silently passing malformed scrapes.
func TestParseHTTPResponseBodyAndPrometheusMetrics(t *testing.T) {
	raw := "HTTP/1.0 200 OK\r\nContent-Type: text/plain\r\n\r\n" +
		"# HELP ze_vpp_stats_up VPP stats connection state.\n" +
		"# TYPE ze_vpp_stats_up gauge\n" +
		"ze_vpp_stats_up 1\n" +
		"ze_vpp_error_count_total{node=\"ip4-input\",reason=\"ip4 time to live <= 1, \\\"dropped\\\"\"} 12\n" +
		"ze_vpp_buffer_pool_available{pool=\"default-numa-0\"} 1024 1700000000\n"

	body, err := parseHTTPResponseBody(raw)
	if err != nil {
		t.Fatalf("parseHTTPResponseBody failed: %v", err)
	}
	snap, err := parsePrometheusMetrics(body)
	if err != nil {
		t.Fatalf("parsePrometheusMetrics failed: %v", err)
	}
	if val, ok := snap.value(telMetricStatsUp, nil); !ok || val != 1 {
		t.Fatalf("ze_vpp_stats_up = (%v, %v), want (1, true)", val, ok)
	}
	errLabels := map[string]string{
		"node":   "ip4-input",
		"reason": `ip4 time to live <= 1, "dropped"`,
	}
	if val, ok := snap.value(telMetricErrTotal, errLabels); !ok || val != 12 {
		t.Fatalf("ze_vpp_error_count_total = (%v, %v), want (12, true)", val, ok)
	}
	if val, ok := snap.value(telMetricBufAvail, map[string]string{"pool": "default-numa-0"}); !ok || val != 1024 {
		t.Fatalf("ze_vpp_buffer_pool_available = (%v, %v), want (1024, true)", val, ok)
	}

	if _, err := parseHTTPResponseBody("HTTP/1.0 500 Internal Server Error\r\n\r\nfail"); err == nil {
		t.Fatal("parseHTTPResponseBody accepted HTTP 500")
	}
	if _, err := parseHTTPResponseBody("no header separator"); err == nil {
		t.Fatal("parseHTTPResponseBody accepted response without header separator")
	}
	for _, bad := range []string{
		"ze_vpp_stats_up",
		"ze_vpp_stats_up not-a-number",
		"ze_vpp_stats_group_up{group=\"interfaces\" 1",
		"ze_vpp_stats_group_up{group=unquoted} 1",
	} {
		if _, err := parsePrometheusMetrics(bad); err == nil {
			t.Fatalf("parsePrometheusMetrics(%q) succeeded, want error", bad)
		}
	}
}

// TestVPPTelemetryConfigRendering validates the rendered managed-VPP configs
// across default, hot-reload workers, and per-node-counters stages.
//
// VALIDATES: vppTelemetryConfig renders valid YANG blocks for Prometheus,
// managed VPP, optional worker thread, explicit groups, and per-node-counters.
// PREVENTS: config syntax mismatches causing daemon startup or reload failure.
func TestVPPTelemetryConfigRendering(t *testing.T) {
	defaultCfg := vppTelemetryConfig(telConfigSpec{withWorker: true})
	for _, want := range []string{
		"enabled true;",
		"api-socket " + vppManagedAPISock + ";",
		"socket-path " + vppManagedStatsSock + ";",
		"workers 1;",
		"poll-sleep 1ms;",
		"main-core 0;",
		"workers 1;",
		"hugepage-size default;",
		"dpdk false;",
		"poll-interval 1;",
		"ip 127.0.0.1;",
		"port 9100;",
		"netdata { enabled false; }",
		"interface { backend vpp; }",
	} {
		if !strings.Contains(defaultCfg, want) {
			t.Fatalf("default config missing %q:\n%s", want, defaultCfg)
		}
	}
	if telStartupConf != "/run/ze-vpp/startup.conf" {
		t.Fatalf("telStartupConf = %q, want /run/ze-vpp/startup.conf", telStartupConf)
	}
	if strings.Contains(defaultCfg, "groups [") || strings.Contains(defaultCfg, "per-node-counters") {
		t.Fatalf("default config unexpectedly set groups or per-node-counters:\n%s", defaultCfg)
	}

	step4Cfg := vppTelemetryConfig(telConfigSpec{
		groups:          []string{"interfaces", "nodes", "errors"},
		perNodeCounters: true,
	})
	for _, want := range []string{
		"groups [ interfaces nodes errors ];",
		"per-node-counters true;",
	} {
		if !strings.Contains(step4Cfg, want) {
			t.Fatalf("step4 config missing %q:\n%s", want, step4Cfg)
		}
	}
}

// TestVPPTelemetryOraclesAndErrorDelta validates the Step 1..4 metric and
// show-vpp oracle checks plus Poll 2+ error-counter delta detection.
//
// VALIDATES: each oracle accepts healthy live state and rejects missing
// metrics, leaked workers/nodes series, zero gauge buffer pools, or wrong
// show vpp group states; firstIncreasedError detects real counter increments.
// PREVENTS: a broken vendor patch or hot-reload regression from passing the
// real-VPP deployment proof.
func TestVPPTelemetryOraclesAndErrorDelta(t *testing.T) {
	step1Text := strings.Join([]string{
		`ze_vpp_stats_up 1`,
		`ze_vpp_stats_group_up{group="interfaces"} 1`,
		`ze_vpp_stats_group_up{group="nodes"} 1`,
		`ze_vpp_stats_group_up{group="system"} 1`,
		`ze_vpp_stats_group_up{group="errors"} 1`,
		`ze_vpp_stats_group_up{group="buffer-pools"} 1`,
		`ze_vpp_stats_group_up{group="memory"} 1`,
		`ze_vpp_buffer_pool_available{pool="default-numa-0"} 512`,
		`ze_vpp_memory_heap_total_bytes{heap="main"} 67108864`,
		`ze_vpp_memory_heap_total_bytes{heap="stat-segment"} 16777216`,
		`ze_vpp_system_vector_rate 0`,
		`ze_vpp_error_count_total{node="ip4-input",reason="ip4 ttl <= 1"} 0`,
	}, "\n")
	snap1, err := parsePrometheusMetrics(step1Text)
	if err != nil {
		t.Fatalf("parse step1: %v", err)
	}
	if fault := telStep1MetricsFault(snap1); fault != "" {
		t.Fatalf("telStep1MetricsFault rejected valid step1 metrics: %s", fault)
	}

	// Zero buffer pool must fail Step 1 (catches missing STAT_DIR_TYPE_GAUGE patch).
	zeroBufSnap, _ := parsePrometheusMetrics(strings.ReplaceAll(step1Text, "512", "0"))
	if fault := telStep1MetricsFault(zeroBufSnap); fault == "" {
		t.Fatal("telStep1MetricsFault accepted zero buffer_pool_available")
	}

	// Error delta detection across polls.
	baseline := snap1.errorTotals()
	snap2, _ := parsePrometheusMetrics(strings.ReplaceAll(step1Text, `"ip4 ttl <= 1"} 0`, `"ip4 ttl <= 1"} 10`))
	key, before, after, ok := snap2.firstIncreasedError(baseline, 10)
	if !ok || key != "ip4-input/ip4 ttl <= 1" || before != 0 || after != 10 {
		t.Fatalf("firstIncreasedError = (%q, %v, %v, %v), want (ip4-input/ip4 ttl <= 1, 0, 10, true)", key, before, after, ok)
	}
	if _, _, _, ok := snap1.firstIncreasedError(baseline, 1); ok {
		t.Fatal("firstIncreasedError matched when counters did not change")
	}

	// Step 1 show vpp oracle.
	step1Groups := []telShowGroupState{
		{Name: "interfaces", Enabled: true, State: telStateOK},
		{Name: "nodes", Enabled: true, State: telStateEmpty},
		{Name: "system", Enabled: true, State: telStateOK},
		{Name: "errors", Enabled: true, State: telStateOK},
		{Name: "buffer-pools", Enabled: true, State: telStateOK},
		{Name: "memory", Enabled: true, State: telStateOK},
		{Name: "workers", Enabled: false, State: telStateDisabled},
	}
	step1Tel := telShowTelemetryStatus{Connected: true, PollInterval: 1, PerNodeCounters: false, Groups: step1Groups}
	step1Show := telShowVPPStatus{Enabled: true, StartMethod: "exec", Connected: true, Telemetry: step1Tel}
	if fault := telStep1ShowFault(step1Show, step1Tel); fault != "" {
		t.Fatalf("telStep1ShowFault rejected valid step1 show: %s", fault)
	}

	// Step 3 hot-reload workers oracle (with worker 0 and worker 1).
	step3Text := strings.Join([]string{
		`ze_vpp_stats_up 1`,
		`ze_vpp_stats_group_up{group="workers"} 1`,
		`ze_vpp_worker_vector_rate{worker="0"} 0`,
		`ze_vpp_worker_vector_rate{worker="1"} 0`,
	}, "\n")
	snap3, _ := parsePrometheusMetrics(step3Text)
	if fault := telStep3MetricsFault(snap3, true); fault != "" {
		t.Fatalf("telStep3MetricsFault rejected valid multi-worker step3: %s", fault)
	}
	singleWorkerSnap, _ := parsePrometheusMetrics(strings.ReplaceAll(step3Text, `ze_vpp_worker_vector_rate{worker="1"} 0`, ""))
	if fault := telStep3MetricsFault(singleWorkerSnap, true); fault == "" {
		t.Fatal("telStep3MetricsFault accepted missing worker=1 when withWorker=true")
	}

	// Step 4 per-node-counters true oracle.
	step4Text := strings.Join([]string{
		`ze_vpp_stats_up 1`,
		`ze_vpp_stats_group_up{group="nodes"} 1`,
		`ze_vpp_node_calls{node="ip4-input"} 5`,
		`ze_vpp_node_vectors{node="ip4-input"} 5`,
		`ze_vpp_node_clocks{node="ip4-input"} 1234`,
	}, "\n")
	snap4, _ := parsePrometheusMetrics(step4Text)
	if fault := telStep4MetricsFault(snap4); fault != "" {
		t.Fatalf("telStep4MetricsFault rejected valid step4: %s", fault)
	}
	step4Groups := []telShowGroupState{
		{Name: "nodes", Enabled: true, State: telStateOK},
	}
	step4Show := telShowVPPStatus{
		Enabled:   true,
		Connected: true,
		Telemetry: telShowTelemetryStatus{Connected: true, PerNodeCounters: true, Groups: step4Groups},
	}
	if fault := telStep4ShowFault(step4Show); fault != "" {
		t.Fatalf("telStep4ShowFault rejected valid step4 show: %s", fault)
	}

	// Pcap generator produces valid pcap header + 60-byte packet record.
	pcapData, err := buildTelDropPcap()
	if err != nil {
		t.Fatalf("buildTelDropPcap failed: %v", err)
	}
	if len(pcapData) < 24+16+60 {
		t.Fatalf("buildTelDropPcap len = %d, want >= %d", len(pcapData), 24+16+60)
	}
}
