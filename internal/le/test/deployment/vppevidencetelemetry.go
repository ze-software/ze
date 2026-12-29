// Design: docs/architecture/testing/interop.md -- real VPP v26.06 telemetry stat-groups proof
// Overview: vppevidence.go -- the shared container and ordered scenario dispatch
// Related: vppevidencempls.go -- packet-generator pcap and ephemeral SSH CLI helpers
// Related: vppevidencefirewallwait.go -- managed VPP lifecycle and reload helpers
//
// telemetry-stat-groups proves Ze's VPP stats-segment telemetry against real
// VPP v26.06 in four stages:
//  1. Default 6 groups with per-node-counters off: proves STAT_DIR_TYPE_GAUGE
//     (9) buffer pools, main and stat-segment memory heaps, system vector rate,
//     6 healthy default groups with workers absent, and show vpp / show vpp |
//     telemetry reporting nodes state "empty" (confirming A-1).
//  2. Live error counter update on Poll 2+: injects unrouted TTL=1 IPv4 frames
//     on pg0 and proves both ze_vpp_interface_rx_packets and a real
//     ze_vpp_error_count_total{node,reason} counter advance across polls
//     (proving the symlink UpdateDir vendor patch on live VPP v26.06).
//  3. Hot-reload adding workers and dropping nodes: proves VPP PID stays
//     unchanged (zero VPP restart), nodes series clear, and
//     ze_vpp_worker_vector_rate exports worker "0" (plus "1" when the host has
//     >= 2 CPUs, proving the [1][n_threads] vector_rate_per_worker patch).
//  4. Enabling per-node-counters true: proves managed VPP restarts (PID changes
//     and /etc/vpp/startup.conf carries "per-node-counters on"), real non-zero
//     ze_vpp_node_{calls,vectors,clocks} populate, and show vpp reports
//     per-node-counters true with nodes state "ok".
package testdeployment

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// VPPScenarioTelemetryStatGroups is the real-VPP v26.06 telemetry stat-groups
// deployment scenario name registered in VPP.scenarioRuns.
const VPPScenarioTelemetryStatGroups = "telemetry-stat-groups"

const (
	telConfigFile            = "telemetry-stat-groups.conf"
	telSSHAddrFile           = "/run/ze/telemetry-stat-groups.conf/ssh.addr"
	telStartupConf           = "/etc/vpp/startup.conf"
	telPromHost              = "127.0.0.1"
	telPromPort              = "9100"
	telPGInterface           = "pg0"
	telPGMAC                 = "02:fe:00:00:40:01"
	telPGPeerMAC             = "02:fe:00:00:40:02"
	telPGLocalCIDR           = "10.77.0.1/24"
	telPGSrcIP               = "10.77.0.2"
	telPGUnroutedIP          = "198.51.100.99"
	telPGPcapPath            = "/run/vpp/tel-err.pcap"
	telPGStreamStep2         = "tel-err-step2"
	telPGStreamStep4         = "tel-node-step4"
	telStep2Packets          = 10
	telStep4Packets          = 5
	telMetricsWait           = 30 * time.Second
	telReloadWait            = 90 * time.Second
	telShowVPPCmd            = "show vpp | json"
	telShowVPPTelCmd         = "show vpp | telemetry | json"
	telCLISubcmd             = "cli"
	telTeeBin                = "tee"
	telGroupLabel            = "group"
	telStateOK               = "ok"
	telStateEmpty            = "empty"
	telStateDisabled         = "disabled"
	telGroupInterfaces       = "interfaces"
	telGroupNodes            = "nodes"
	telGroupSystem           = "system"
	telGroupErrors           = "errors"
	telGroupBufferPools      = "buffer-pools"
	telGroupMemory           = "memory"
	telGroupWorkers          = "workers"
	telCheckDefaultGroups    = "default-6-groups"
	telCheckLiveError        = "live-error-update"
	telCheckHotReloadWorkers = "hot-reload-workers"
	telCheckPerNodeCounters  = "per-node-counters-on"
	telMetricStatsUp         = "ze_vpp_stats_up"
	telMetricGroupUp         = "ze_vpp_stats_group_up"
	telMetricIfaceRx         = "ze_vpp_interface_rx_packets"
	telMetricSysRate         = "ze_vpp_system_vector_rate"
	telMetricErrTotal        = "ze_vpp_error_count_total"
	telMetricBufAvail        = "ze_vpp_buffer_pool_available"
	telMetricMemTotal        = "ze_vpp_memory_heap_total_bytes"
	telMetricWorker          = "ze_vpp_worker_vector_rate"
	telMetricNodeCall        = "ze_vpp_node_calls"
	telMetricNodeVec         = "ze_vpp_node_vectors"
	telMetricNodeClk         = "ze_vpp_node_clocks"
)

var telDefaultGroups = []string{
	telGroupInterfaces,
	telGroupNodes,
	telGroupSystem,
	telGroupErrors,
	telGroupBufferPools,
	telGroupMemory,
}

var telAllGroups = []string{
	telGroupInterfaces,
	telGroupNodes,
	telGroupSystem,
	telGroupErrors,
	telGroupBufferPools,
	telGroupMemory,
	telGroupWorkers,
}

type telConfigSpec struct {
	withWorker      bool
	groups          []string
	perNodeCounters bool
	loginBlock      string
}

type promSample struct {
	name   string
	labels map[string]string
	value  float64
}

type promSnapshot struct {
	samples []promSample
}

type telShowVPPStatus struct {
	Enabled     bool                   `json:"enabled"`
	StartMethod string                 `json:"start-method"`
	Connected   bool                   `json:"connected"`
	APISocket   string                 `json:"api-socket"`
	Telemetry   telShowTelemetryStatus `json:"telemetry"`
}

type telShowTelemetryStatus struct {
	Connected       bool                `json:"connected"`
	SocketPath      string              `json:"socket-path"`
	PollInterval    uint16              `json:"poll-interval"`
	PerNodeCounters bool                `json:"per-node-counters"`
	Groups          []telShowGroupState `json:"groups"`
}

type telShowGroupState struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	State     string `json:"state"`
	LastPoll  string `json:"last-poll"`
	LastError string `json:"last-error"`
}

func (s promSnapshot) matching(name string) []promSample {
	var out []promSample
	for i := range s.samples {
		if s.samples[i].name == name {
			out = append(out, s.samples[i])
		}
	}
	return out
}

func (s promSnapshot) value(name string, want map[string]string) (float64, bool) {
	for i := range s.samples {
		sample := &s.samples[i]
		if sample.name != name {
			continue
		}
		if len(sample.labels) != len(want) {
			continue
		}
		matched := true
		for k, v := range want {
			if sample.labels[k] != v {
				matched = false
				break
			}
		}
		if matched {
			return sample.value, true
		}
	}
	return 0, false
}

func (s promSnapshot) hasPositive(name string) bool {
	for i := range s.samples {
		if s.samples[i].name != name {
			continue
		}
		if s.samples[i].value > 0 {
			return true
		}
	}
	return false
}

func (s promSnapshot) errorTotals() map[string]float64 {
	totals := make(map[string]float64)
	for i := range s.samples {
		sample := &s.samples[i]
		if sample.name != telMetricErrTotal {
			continue
		}
		var tb textbuf.Buffer
		key := tb.Str(sample.labels["node"]).Byte('/').Str(sample.labels["reason"]).String()
		totals[key] = sample.value
	}
	return totals
}

func (s promSnapshot) firstIncreasedError(baseline map[string]float64, minDelta float64) (string, float64, float64, bool) {
	current := s.errorTotals()
	keys := make([]string, 0, len(current))
	for k := range current {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		before := baseline[k]
		after := current[k]
		if after-before >= minDelta {
			return k, before, after, true
		}
	}
	return "", 0, 0, false
}

func vppTelemetryConfig(spec telConfigSpec) string {
	var tb textbuf.Buffer
	tb.Str("vpp {\n    enabled true;\n    api-socket /run/vpp/api.sock;\n")
	tb.Str("    lcp { enabled false; }\n")
	tb.Str("    cpu {\n        poll-sleep 1ms;\n")
	if spec.withWorker {
		tb.Str("        main-core 0;\n        workers 1;\n")
	}
	tb.Str("    }\n")
	tb.Str("    memory { main-heap 64M; buffers 1024; hugepage-size default; }\n")
	tb.Str("    plugins { dpdk false; }\n")
	tb.Str("    stats {\n        segment-size 16M;\n        socket-path /run/vpp/stats.sock;\n        poll-interval 1;\n")
	if len(spec.groups) > 0 {
		tb.Str("        groups [ ").Join(spec.groups, " ").Str(" ];\n")
	}
	if spec.perNodeCounters {
		tb.Str("        per-node-counters true;\n")
	}
	tb.Str("    }\n}\n")
	tb.Str("interface { backend vpp; }\n")
	tb.Str("telemetry {\n    prometheus {\n        enabled true;\n")
	tb.Str("        server main {\n            ip ").Str(telPromHost).Str(";\n            port ").Str(telPromPort).Str(";\n        }\n")
	tb.Str("        netdata { enabled false; }\n    }\n}\n")
	tb.Str(spec.loginBlock)
	return tb.String()
}

func parseHTTPResponseBody(raw string) (string, error) {
	head, body, found := strings.Cut(raw, "\r\n\r\n")
	if !found {
		head, body, found = strings.Cut(raw, "\n\n")
	}
	if !found {
		return "", errors.New("HTTP response missing header separator")
	}
	statusLine, _, _ := strings.Cut(head, "\n")
	statusLine = strings.TrimSpace(statusLine)
	if !strings.Contains(statusLine, " 200 ") && !strings.HasSuffix(statusLine, " 200") {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("HTTP metrics scrape returned non-200 status: ").Str(statusLine).String())
	}
	return body, nil
}

func parsePrometheusMetrics(text string) (promSnapshot, error) {
	var snap promSnapshot
	for rawLine := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		sample, err := parsePrometheusLine(line)
		if err != nil {
			return promSnapshot{}, err
		}
		snap.samples = append(snap.samples, sample)
	}
	return snap, nil
}

func parsePrometheusLine(line string) (promSample, error) {
	i := 0
	for i < len(line) && line[i] != '{' && line[i] != ' ' && line[i] != '\t' {
		i++
	}
	if i == 0 {
		return promSample{}, errors.New("prometheus sample missing metric name: " + line)
	}
	name := line[:i]
	rest := line[i:]

	var labels map[string]string
	if strings.HasPrefix(rest, "{") {
		parsed, after, err := parsePrometheusLabels(rest[1:])
		if err != nil {
			return promSample{}, err
		}
		labels = parsed
		rest = after
	}

	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return promSample{}, errors.New("prometheus sample missing value: " + line)
	}
	val, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		var tb textbuf.Buffer
		return promSample{}, fmt.Errorf("%s: %w", tb.Str("prometheus sample invalid value ").Quoted(fields[0]).String(), err)
	}
	return promSample{name: name, labels: labels, value: val}, nil
}

func parsePrometheusLabels(input string) (map[string]string, string, error) {
	labels := make(map[string]string)
	i := 0
	for {
		for i < len(input) && (input[i] == ' ' || input[i] == '\t' || input[i] == ',') {
			i++
		}
		if i >= len(input) {
			return nil, "", errors.New("unterminated prometheus label block")
		}
		if input[i] == '}' {
			return labels, input[i+1:], nil
		}
		keyStart := i
		for i < len(input) && input[i] != '=' && input[i] != '}' {
			i++
		}
		if i >= len(input) {
			return nil, "", errors.New("malformed prometheus label key in: " + input)
		}
		if input[i] != '=' {
			return nil, "", errors.New("malformed prometheus label key in: " + input)
		}
		key := strings.TrimSpace(input[keyStart:i])
		i++ // skip '='
		if i >= len(input) {
			return nil, "", errors.New("prometheus label value must start with quote: " + input)
		}
		if input[i] != '"' {
			return nil, "", errors.New("prometheus label value must start with quote: " + input)
		}
		i++ // skip opening '"'
		var val textbuf.Buffer
		closed := false
		for i < len(input) {
			ch := input[i]
			if ch == '\\' {
				i++
				if i >= len(input) {
					return nil, "", errors.New("unterminated escape in prometheus label value")
				}
				switch input[i] {
				case 'n':
					val.Byte('\n')
				case '"':
					val.Byte('"')
				case '\\':
					val.Byte('\\')
				default:
					val.Byte('\\').Byte(input[i])
				}
				i++
				continue
			}
			if ch == '"' {
				i++
				closed = true
				break
			}
			val.Byte(ch)
			i++
		}
		if !closed {
			return nil, "", errors.New("unterminated prometheus label value")
		}
		labels[key] = val.String()
	}
}

func telFindGroup(groups []telShowGroupState, name string) (telShowGroupState, bool) {
	for i := range groups {
		if groups[i].Name == name {
			return groups[i], true
		}
	}
	return telShowGroupState{}, false
}

func telStep1MetricsFault(snap promSnapshot) string {
	up, ok := snap.value(telMetricStatsUp, nil)
	if !ok {
		return "ze_vpp_stats_up metric absent"
	}
	if up != 1 {
		return "ze_vpp_stats_up is not 1"
	}
	for _, group := range telDefaultGroups {
		val, found := snap.value(telMetricGroupUp, map[string]string{telGroupLabel: group})
		if !found {
			return tbDetail("ze_vpp_stats_group_up missing for default group ", group)
		}
		if val != 1 {
			return tbDetail("ze_vpp_stats_group_up not 1 for default group ", group)
		}
	}
	if _, found := snap.value(telMetricGroupUp, map[string]string{telGroupLabel: telGroupWorkers}); found {
		return "workers group should be absent from ze_vpp_stats_group_up by default"
	}
	if len(snap.matching(telMetricWorker)) > 0 {
		return "ze_vpp_worker_vector_rate should be absent by default"
	}
	if !snap.hasPositive(telMetricBufAvail) {
		return "ze_vpp_buffer_pool_available has no positive series (STAT_DIR_TYPE_GAUGE patch required)"
	}
	mainMem, ok := snap.value(telMetricMemTotal, map[string]string{"heap": "main"})
	if !ok {
		return "ze_vpp_memory_heap_total_bytes{heap=\"main\"} is missing"
	}
	if mainMem <= 0 {
		return "ze_vpp_memory_heap_total_bytes{heap=\"main\"} is non-positive"
	}
	statMem, ok := snap.value(telMetricMemTotal, map[string]string{"heap": "stat-segment"})
	if !ok {
		return "ze_vpp_memory_heap_total_bytes{heap=\"stat-segment\"} is missing"
	}
	if statMem <= 0 {
		return "ze_vpp_memory_heap_total_bytes{heap=\"stat-segment\"} is non-positive"
	}
	if _, ok := snap.value(telMetricSysRate, nil); !ok {
		return "ze_vpp_system_vector_rate metric absent"
	}
	if len(snap.matching(telMetricErrTotal)) == 0 {
		return "ze_vpp_error_count_total has no series"
	}
	if len(snap.matching(telMetricNodeCall)) > 0 {
		return "ze_vpp_node_calls should be empty while per-node-counters is false"
	}
	return ""
}

func telStep1ShowFault(status telShowVPPStatus, tel telShowTelemetryStatus) string {
	if !status.Enabled {
		return "show vpp reports enabled=false"
	}
	if vppcomp.StartMethod(status.StartMethod) != vppcomp.StartMethodExec {
		return tbDetail("show vpp reports start-method=", status.StartMethod, ", want exec")
	}
	if !status.Connected {
		return "show vpp reports connected=false"
	}
	if !status.Telemetry.Connected {
		return "show vpp reports telemetry.connected=false"
	}
	if status.Telemetry.PerNodeCounters {
		return "show vpp reports telemetry.per-node-counters=true before enabling"
	}
	if !tel.Connected {
		return "show vpp | telemetry reports connected=false"
	}
	if tel.PerNodeCounters {
		return "show vpp | telemetry reports per-node-counters=true before enabling"
	}
	if len(tel.Groups) != len(telAllGroups) {
		return tbDetail("show vpp | telemetry returned ", strconv.Itoa(len(tel.Groups)), " groups, want 7")
	}
	for _, name := range telAllGroups {
		row, ok := telFindGroup(tel.Groups, name)
		if !ok {
			return tbDetail("show vpp | telemetry missing group row ", name)
		}
		switch name {
		case telGroupNodes:
			if !row.Enabled {
				return "nodes row reports enabled=false in default config"
			}
			if row.State != telStateEmpty {
				return tbDetail("nodes row state = ", row.State, ", want empty (A-1)")
			}
		case telGroupWorkers:
			if row.Enabled {
				return "workers row reports enabled=true in default config"
			}
			if row.State != telStateDisabled {
				return tbDetail("workers row state = ", row.State, ", want disabled")
			}
		default:
			if !row.Enabled {
				return tbDetail("default group ", name, " reports enabled=false")
			}
			if row.State != telStateOK {
				return tbDetail("default group ", name, " state = ", row.State, ", want ok")
			}
		}
	}
	return ""
}

func telStep3MetricsFault(snap promSnapshot, withWorker bool) string {
	up, ok := snap.value(telMetricStatsUp, nil)
	if !ok {
		return "ze_vpp_stats_up is missing after hot-reload"
	}
	if up != 1 {
		return "ze_vpp_stats_up is not 1 after hot-reload"
	}
	workersUp, ok := snap.value(telMetricGroupUp, map[string]string{telGroupLabel: telGroupWorkers})
	if !ok {
		return "ze_vpp_stats_group_up{group=\"workers\"} is missing after hot-reload"
	}
	if workersUp != 1 {
		return "ze_vpp_stats_group_up{group=\"workers\"} is not 1 after hot-reload"
	}
	if _, found := snap.value(telMetricGroupUp, map[string]string{telGroupLabel: telGroupNodes}); found {
		return "ze_vpp_stats_group_up{group=\"nodes\"} still present after hot-reload removed nodes"
	}
	if _, ok := snap.value(telMetricWorker, map[string]string{"worker": "0"}); !ok {
		return "ze_vpp_worker_vector_rate{worker=\"0\"} missing after enabling workers"
	}
	if withWorker {
		if _, ok := snap.value(telMetricWorker, map[string]string{"worker": "1"}); !ok {
			return "ze_vpp_worker_vector_rate{worker=\"1\"} missing (VPP v26.06 [1][n_threads] patch required)"
		}
	}
	return ""
}

func telStep3ShowFault(tel telShowTelemetryStatus) string {
	if !tel.Connected {
		return "show vpp | telemetry reports connected=false after hot-reload"
	}
	workersRow, ok := telFindGroup(tel.Groups, telGroupWorkers)
	if !ok {
		return "show vpp | telemetry missing workers row after hot-reload"
	}
	if !workersRow.Enabled {
		return "show vpp | telemetry workers row is not enabled after hot-reload"
	}
	if workersRow.State != telStateOK {
		return "show vpp | telemetry workers row is not ok after hot-reload"
	}
	nodesRow, ok := telFindGroup(tel.Groups, telGroupNodes)
	if !ok {
		return "show vpp | telemetry missing nodes row after hot-reload"
	}
	if nodesRow.Enabled {
		return "show vpp | telemetry nodes row is still enabled after hot-reload"
	}
	if nodesRow.State != telStateDisabled {
		return "show vpp | telemetry nodes row is not disabled after hot-reload"
	}
	return ""
}

func telStep4MetricsFault(snap promSnapshot) string {
	up, ok := snap.value(telMetricStatsUp, nil)
	if !ok {
		return "ze_vpp_stats_up is missing after per-node-counters restart"
	}
	if up != 1 {
		return "ze_vpp_stats_up is not 1 after per-node-counters restart"
	}
	nodesUp, ok := snap.value(telMetricGroupUp, map[string]string{telGroupLabel: telGroupNodes})
	if !ok {
		return "ze_vpp_stats_group_up{group=\"nodes\"} is missing after per-node-counters restart"
	}
	if nodesUp != 1 {
		return "ze_vpp_stats_group_up{group=\"nodes\"} is not 1 after per-node-counters restart"
	}
	if _, found := snap.value(telMetricGroupUp, map[string]string{telGroupLabel: telGroupWorkers}); found {
		return "ze_vpp_stats_group_up{group=\"workers\"} still present after disabling workers"
	}
	if len(snap.matching(telMetricWorker)) > 0 {
		return "ze_vpp_worker_vector_rate still present after disabling workers"
	}
	if !snap.hasPositive(telMetricNodeCall) {
		return "ze_vpp_node_calls has no positive series with per-node-counters on"
	}
	if !snap.hasPositive(telMetricNodeVec) {
		return "ze_vpp_node_vectors has no positive series with per-node-counters on"
	}
	if !snap.hasPositive(telMetricNodeClk) {
		return "ze_vpp_node_clocks has no positive series with per-node-counters on"
	}
	return ""
}

func telStep4ShowFault(status telShowVPPStatus) string {
	if !status.Connected {
		return "show vpp reports connected=false after per-node-counters restart"
	}
	if !status.Telemetry.Connected {
		return "show vpp reports telemetry.connected=false after per-node-counters restart"
	}
	if !status.Telemetry.PerNodeCounters {
		return "show vpp reports telemetry.per-node-counters=false after enabling"
	}
	nodesRow, ok := telFindGroup(status.Telemetry.Groups, telGroupNodes)
	if !ok {
		return "show vpp missing nodes row after per-node-counters restart"
	}
	if !nodesRow.Enabled {
		return "show vpp nodes row enabled=false after per-node-counters restart"
	}
	if nodesRow.State != telStateOK {
		return tbDetail("show vpp nodes row state = ", nodesRow.State, ", want ok")
	}
	return ""
}

func telIPv4DropFrame(frame []byte) error {
	if len(frame) != 60 {
		panic("BUG: telIPv4DropFrame needs a 60-octet frame")
	}
	dstMAC, err := net.ParseMAC(telPGMAC)
	if err != nil {
		return err
	}
	srcMAC, err := net.ParseMAC(telPGPeerMAC)
	if err != nil {
		return err
	}
	clear(frame)
	copy(frame[0:6], dstMAC)
	copy(frame[6:12], srcMAC)
	binary.BigEndian.PutUint16(frame[12:14], 0x0800)

	ip := frame[14:34]
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:4], 46)
	ip[8] = 1 // TTL=1 triggers a real VPP ip4-input/ip4-lookup error counter on forwarding/drop.
	ip[9] = 17
	copy(ip[12:16], net.ParseIP(telPGSrcIP).To4())
	copy(ip[16:20], net.ParseIP(telPGUnroutedIP).To4())
	binary.BigEndian.PutUint16(ip[10:12], ipv4HeaderChecksum(ip))

	udp := frame[34:60]
	binary.BigEndian.PutUint16(udp[0:2], 4100)
	binary.BigEndian.PutUint16(udp[2:4], 4100)
	binary.BigEndian.PutUint16(udp[4:6], 26)
	copy(udp[8:], "ze-vpp-tel-err")
	return nil
}

func buildTelDropPcap() ([]byte, error) {
	var frame [60]byte
	if err := telIPv4DropFrame(frame[:]); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := pcap.WriteFileHeader(&buf, 65535, pcap.LinkTypeEthernet); err != nil {
		return nil, err
	}
	if err := pcap.WriteRecord(&buf, time.Now(), frame[:], len(frame)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (v *VPP) runTelemetryStatGroups(container, work string) (VPPScenarioReport, error) {
	checks := make([]VPPCheck, 0, 4)
	v.stopAnyVPP(container, work)
	defer v.stopAnyVPP(container, work)

	withWorker := v.containerHasMultiCPU(container)
	login, err := v.vppShowLogin(container)
	if err != nil {
		return VPPScenarioReport{}, err
	}

	step1Cfg := vppTelemetryConfig(telConfigSpec{
		withWorker: withWorker,
		loginBlock: login,
	})
	if err := v.writeConfig(work, telConfigFile, step1Cfg); err != nil {
		return VPPScenarioReport{}, err
	}
	_, _ = v.containerText(container, "rm", "-f", telSSHAddrFile)

	daemon, seen, err := v.startEvidenceDaemonWithEnv(container, telConfigFile, 0, []interoplab.EnvironmentVariable{
		{Name: vppSSHEphemeralEnv, Value: telSSHAddrFile},
	})
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.stopVPPProcess(daemon, seen)

	// Step 1: Default 6 groups with per-node-counters off on managed real VPP v26.06.
	snap1, raw1, fault1 := v.awaitTelemetryMetrics(container, telStep1MetricsFault)
	if fault1 != "" {
		checks = append(checks, failVPPCheck(telCheckDefaultGroups, fault1, raw1, seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	show1, rawShow1, tel1, rawTel1, err := v.queryTelemetryShowVPP(container)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if showFault := telStep1ShowFault(show1, tel1); showFault != "" {
		checks = append(checks, failVPPCheck(telCheckDefaultGroups, showFault, rawShow1+"\n"+rawTel1, seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	pid1, ok := v.vppPID(container)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		checks = append(checks, failVPPCheck(telCheckDefaultGroups, "managed VPP process PID not found", "", seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	checks = append(checks, passVPPCheck(telCheckDefaultGroups,
		tbDetail("real VPP v26.06 (pid=", pid1, ") exported all 6 default groups (gauge buffer pools, main+stat-segment heaps, system rate, errors), excluded workers, and reported nodes state=empty")))

	// Step 2: Inject unrouted TTL=1 packets on pg0 and verify Poll 2+ error and interface updates.
	errBaseline := snap1.errorTotals()
	if err := v.injectTelemetryDropTraffic(container, telPGStreamStep2, telStep2Packets); err != nil {
		return VPPScenarioReport{}, err
	}
	var incKey string
	var incBefore, incAfter float64
	_, raw2, fault2 := v.awaitTelemetryMetrics(container, func(snap promSnapshot) string {
		rx, hasRx := snap.value(telMetricIfaceRx, map[string]string{"interface": telPGInterface})
		if !hasRx {
			return "ze_vpp_interface_rx_packets{interface=\"pg0\"} missing after traffic injection"
		}
		if rx < float64(telStep2Packets) {
			return "ze_vpp_interface_rx_packets{interface=\"pg0\"} did not reach injected packet count"
		}
		key, before, after, increased := snap.firstIncreasedError(errBaseline, float64(telStep2Packets))
		if !increased {
			return "no ze_vpp_error_count_total counter increased on Poll 2+ after traffic injection (symlink UpdateDir patch required)"
		}
		incKey, incBefore, incAfter = key, before, after
		return ""
	})
	if fault2 != "" {
		checks = append(checks, failVPPCheck(telCheckLiveError, fault2, raw2, seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	checks = append(checks, passVPPCheck(telCheckLiveError,
		tbDetail("Poll 2+ updated ze_vpp_interface_rx_packets{interface=\"pg0\"} and ", incKey,
			" from ", strconv.FormatFloat(incBefore, 'f', 0, 64), " to ", strconv.FormatFloat(incAfter, 'f', 0, 64))))

	// Step 3: Hot-reload adding workers and dropping nodes without restarting VPP.
	step3Cfg := vppTelemetryConfig(telConfigSpec{
		withWorker: withWorker,
		groups:     []string{telGroupInterfaces, telGroupErrors, telGroupBufferPools, telGroupMemory, telGroupSystem, telGroupWorkers},
		loginBlock: login,
	})
	if err := v.reloadTelemetryZe(container, step3Cfg, daemon, seen); err != nil {
		checks = append(checks, failVPPCheck(telCheckHotReloadWorkers, err.Error(), "", seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	pid2, ok := v.vppPID(container)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		checks = append(checks, failVPPCheck(telCheckHotReloadWorkers, "managed VPP process PID disappeared on hot-reload", "", seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	if pid2 != pid1 {
		checks = append(checks, failVPPCheck(telCheckHotReloadWorkers,
			tbDetail("VPP PID changed on stats-only hot-reload: before=", pid1, " after=", pid2), "", seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	_, raw3, fault3 := v.awaitTelemetryMetrics(container, func(snap promSnapshot) string {
		return telStep3MetricsFault(snap, withWorker)
	})
	if fault3 != "" {
		checks = append(checks, failVPPCheck(telCheckHotReloadWorkers, fault3, raw3, seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	_, _, tel3, rawTel3, err := v.queryTelemetryShowVPP(container)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if showFault := telStep3ShowFault(tel3); showFault != "" {
		checks = append(checks, failVPPCheck(telCheckHotReloadWorkers, showFault, rawTel3, seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	workerNote := "worker=\"0\""
	if withWorker {
		workerNote = "worker=\"0\" and worker=\"1\""
	}
	checks = append(checks, passVPPCheck(telCheckHotReloadWorkers,
		tbDetail("hot-reload kept VPP pid=", pid2, " unchanged, cleared nodes, and exported ze_vpp_worker_vector_rate for ", workerNote)))

	// Step 4: Enable per-node-counters true -> VPP restarts with "per-node-counters on"
	// in startup.conf and populates real non-zero ze_vpp_node_{calls,vectors,clocks}.
	step4Cfg := vppTelemetryConfig(telConfigSpec{
		withWorker:      withWorker,
		groups:          telDefaultGroups,
		perNodeCounters: true,
		loginBlock:      login,
	})
	if err := v.reloadTelemetryZe(container, step4Cfg, daemon, seen); err != nil {
		checks = append(checks, failVPPCheck(telCheckPerNodeCounters, err.Error(), "", seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	pid3, ok := v.vppPID(container)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		checks = append(checks, failVPPCheck(telCheckPerNodeCounters, "managed VPP process PID missing after per-node-counters restart", "", seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	if pid3 == pid1 {
		checks = append(checks, failVPPCheck(telCheckPerNodeCounters,
			tbDetail("VPP did not restart when enabling per-node-counters: before=", pid1, " after=", pid3), "", seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	startupConf, ok := v.containerText(container, "cat", telStartupConf)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		checks = append(checks, failVPPCheck(telCheckPerNodeCounters,
			"could not read generated /etc/vpp/startup.conf", startupConf, seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	if !strings.Contains(startupConf, "per-node-counters on") {
		checks = append(checks, failVPPCheck(telCheckPerNodeCounters,
			"generated /etc/vpp/startup.conf missing \"per-node-counters on\"", startupConf, seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	if err := v.injectTelemetryDropTraffic(container, telPGStreamStep4, telStep4Packets); err != nil {
		return VPPScenarioReport{}, err
	}
	_, raw4, fault4 := v.awaitTelemetryMetrics(container, telStep4MetricsFault)
	if fault4 != "" {
		checks = append(checks, failVPPCheck(telCheckPerNodeCounters, fault4, raw4, seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	show4, rawShow4, _, _, err := v.queryTelemetryShowVPP(container)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if showFault := telStep4ShowFault(show4); showFault != "" {
		checks = append(checks, failVPPCheck(telCheckPerNodeCounters, showFault, rawShow4, seen))
		return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
	}
	checks = append(checks, passVPPCheck(telCheckPerNodeCounters,
		tbDetail("enabling per-node-counters restarted VPP (pid ", pid1, " -> ", pid3,
			"), emitted \"per-node-counters on\", populated non-zero ze_vpp_node_{calls,vectors,clocks}, and reported nodes state=ok")))

	return finishVPPScenario(VPPScenarioTelemetryStatGroups, checks), nil
}

func (v *VPP) containerHasMultiCPU(container string) bool {
	out, ok := v.containerText(container, "nproc")
	if !ok {
		return false
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return false
	}
	return n >= 2
}

func (v *VPP) scrapeTelemetryMetrics(container string) (promSnapshot, string, error) {
	var script textbuf.Buffer
	script.Str("exec 3<>/dev/tcp/").Str(telPromHost).Byte('/').Str(telPromPort).
		Str(" && printf 'GET /metrics HTTP/1.0\\r\\nHost: ").Str(telPromHost).
		Str("\\r\\nConnection: close\\r\\n\\r\\n' >&3 && cat <&3")
	raw, ok := v.containerText(container, "bash", "-c", script.String())
	if !ok {
		return promSnapshot{}, raw, errors.New("scrape Prometheus /metrics failed: " + strings.TrimSpace(raw))
	}
	body, err := parseHTTPResponseBody(raw)
	if err != nil {
		return promSnapshot{}, raw, err
	}
	snap, err := parsePrometheusMetrics(body)
	if err != nil {
		return promSnapshot{}, body, err
	}
	return snap, body, nil
}

func (v *VPP) awaitTelemetryMetrics(container string, check func(promSnapshot) string) (promSnapshot, string, string) {
	deadline := time.Now().Add(telMetricsWait)
	for {
		snap, raw, err := v.scrapeTelemetryMetrics(container)
		var fault string
		if err == nil {
			fault = check(snap)
			if fault == "" {
				return snap, raw, ""
			}
		} else {
			fault = err.Error()
		}
		if !time.Now().Before(deadline) {
			return promSnapshot{}, raw, fault
		}
		time.Sleep(vppQueryPoll)
	}
}

func (v *VPP) queryTelemetryCLI(container, cmd string) (string, error) {
	host, port, err := v.awaitContainerAddress(container, telSSHAddrFile)
	if err != nil {
		return "", err
	}
	var stdout, stderr textbuf.Buffer
	_, err = v.Docker.ExecAttached(v.ctx, interoplab.ContainerExec{
		Container: container,
		Command:   []string{v.daemonBinary(), telCLISubcmd, "-c", cmd},
		Environment: []interoplab.EnvironmentVariable{
			{Name: fwWaitEnvSSHHost, Value: host},
			{Name: fwWaitEnvSSHPort, Value: port},
			{Name: fwWaitEnvSSHUser, Value: vppShowUser},
			{Name: fwWaitEnvSSHPass, Value: vppShowCredential},
			{Name: zeConfigDirVariable, Value: filepath.Join(zeRunDir, telConfigFile)},
		},
		Stdout:  &stdout,
		Stderr:  &stderr,
		Timeout: vppctlTimeout,
	})
	raw := strings.TrimSpace(stdout.String())
	if err != nil {
		return raw, fmt.Errorf("ze cli %q: %w: %s %s", cmd, err, raw, strings.TrimSpace(stderr.String()))
	}
	return raw, nil
}

func (v *VPP) queryTelemetryShowVPP(container string) (telShowVPPStatus, string, telShowTelemetryStatus, string, error) {
	rawShow, err := v.queryTelemetryCLI(container, telShowVPPCmd)
	if err != nil {
		return telShowVPPStatus{}, rawShow, telShowTelemetryStatus{}, "", err
	}
	var status telShowVPPStatus
	if err := json.Unmarshal([]byte(rawShow), &status); err != nil {
		return telShowVPPStatus{}, rawShow, telShowTelemetryStatus{}, "", fmt.Errorf("decode show vpp JSON: %w: %s", err, rawShow)
	}
	rawTel, err := v.queryTelemetryCLI(container, telShowVPPTelCmd)
	if err != nil {
		return status, rawShow, telShowTelemetryStatus{}, rawTel, err
	}
	var tel telShowTelemetryStatus
	if err := json.Unmarshal([]byte(rawTel), &tel); err != nil {
		return status, rawShow, telShowTelemetryStatus{}, rawTel, fmt.Errorf("decode show vpp | telemetry JSON: %w: %s", err, rawTel)
	}
	return status, rawShow, tel, rawTel, nil
}

func (v *VPP) reloadTelemetryZe(container, config string, daemon *running, seen *collector) error {
	beforeDone := len(seen.carrying(vppReloadCompleteLine))
	beforeErr := len(seen.carrying(vppReloadErrorLine))
	if err := v.reloadEvidenceConfig(container, telConfigFile, config, daemon); err != nil {
		return err
	}
	deadline := time.Now().Add(telReloadWait)
	for {
		if len(seen.carrying(vppReloadCompleteLine)) > beforeDone {
			return nil
		}
		errHits := seen.carrying(vppReloadErrorLine)
		if len(errHits) > beforeErr {
			return errors.New(tbDetail("telemetry-stat-groups reload refused: ", errHits[len(errHits)-1]))
		}
		if daemon.exited() {
			return errors.New("ze daemon exited while applying telemetry-stat-groups reload")
		}
		if !time.Now().Before(deadline) {
			return errors.New("reload completion log did not advance after telemetry-stat-groups reload")
		}
		time.Sleep(vppQueryPoll)
	}
}

func (v *VPP) injectTelemetryDropTraffic(container, streamName string, limit int) error {
	pcapBytes, err := buildTelDropPcap()
	if err != nil {
		return err
	}
	_, err = v.Docker.ExecAttached(v.ctx, interoplab.ContainerExec{
		Container:   container,
		Command:     []string{telTeeBin, telPGPcapPath},
		Interactive: true,
		Stdin:       bytes.NewReader(pcapBytes),
		Stdout:      io.Discard,
		Timeout:     vppctlTimeout,
	})
	if err != nil {
		return fmt.Errorf("write telemetry pcap inside container: %w", err)
	}
	ifaces, err := v.query(container, "show interface")
	if err != nil {
		return err
	}
	if !strings.Contains(ifaces, telPGInterface) {
		for _, cmd := range []string{
			vppCommand("create packet-generator interface", telPGInterface, "hw-addr", telPGMAC),
			vppCommand("set interface state", telPGInterface, "up"),
			vppCommand("set interface ip address", telPGInterface, telPGLocalCIDR),
		} {
			if _, err := v.query(container, cmd); err != nil {
				return err
			}
		}
	}
	limitStr := strconv.Itoa(limit)
	for _, cmd := range []string{
		vppCommand("packet-generator new { name", streamName, "node ethernet-input interface", telPGInterface,
			"pcap", telPGPcapPath, "limit", limitStr, "}"),
		vppCommand("packet-generator enable-stream", streamName),
	} {
		if _, err := v.query(container, cmd); err != nil {
			return err
		}
	}
	generated, streams, err := v.awaitQuery(container, "show packet-generator", true, vppPGGenerateWait,
		func(text string) bool { return pgGenerated(text, streamName) >= int64(limit) })
	if err != nil {
		return err
	}
	_, _ = v.query(container, vppCommand("packet-generator delete", streamName))
	if !generated {
		return errors.New(tbDetail("packet-generator stream ", streamName, " did not generate ", limitStr, " frames: ", streams))
	}
	return nil
}
