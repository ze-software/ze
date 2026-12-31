// Design: docs/functional-tests.md -- Prometheus exposition parser and show vpp assertions for VPP telemetry tests.
// Related: vpp_telemetry_groups.go -- main end-to-end driver for AC-1 through AC-8.

package fixture

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppTelGroupInterfaces  = "interfaces"
	vppTelGroupNodes       = "nodes"
	vppTelGroupSystem      = "system"
	vppTelGroupErrors      = "errors"
	vppTelGroupBufferPools = "buffer-pools"
	vppTelGroupMemory      = "memory"
	vppTelGroupWorkers     = "workers"

	vppTelStateOK       = "ok"
	vppTelStateEmpty    = "empty"
	vppTelStateError    = "error"
	vppTelStateDisabled = "disabled"

	vppTelMetricStatsUp        = "ze_vpp_stats_up"
	vppTelMetricGroupUp        = "ze_vpp_stats_group_up"
	vppTelMetricErrorCount     = "ze_vpp_error_count_total"
	vppTelMetricBufCached      = "ze_vpp_buffer_pool_cached"
	vppTelMetricBufUsed        = "ze_vpp_buffer_pool_used"
	vppTelMetricBufAvailable   = "ze_vpp_buffer_pool_available"
	vppTelMetricMemTotal       = "ze_vpp_memory_heap_total_bytes"
	vppTelMetricMemUsed        = "ze_vpp_memory_heap_used_bytes"
	vppTelMetricMemFree        = "ze_vpp_memory_heap_free_bytes"
	vppTelMetricWorkerRate     = "ze_vpp_worker_vector_rate"
	vppTelMetricNodeClocks     = "ze_vpp_node_clocks"
	vppTelMetricNodeVectors    = "ze_vpp_node_vectors"
	vppTelMetricNodeCalls      = "ze_vpp_node_calls"
	vppTelMetricSysVectorRate  = "ze_vpp_system_vector_rate"
	vppTelMetricSysInputRate   = "ze_vpp_system_input_rate"
	vppTelMetricIfaceRxPackets = "ze_vpp_interface_rx_packets"
	vppTelMetricIfaceTxPackets = "ze_vpp_interface_tx_packets"
	vppTelMetricIfaceRxBytes   = "ze_vpp_interface_rx_bytes"
	vppTelMetricIfaceTxBytes   = "ze_vpp_interface_tx_bytes"
	vppTelMetricIfaceDrops     = "ze_vpp_interface_drops"
	vppTelMetricIfaceRxErrors  = "ze_vpp_interface_rx_errors"
	vppTelMetricIfaceTxErrors  = "ze_vpp_interface_tx_errors"

	vppTelLabelGroup     = "group"
	vppTelLabelNode      = "node"
	vppTelLabelReason    = "reason"
	vppTelLabelPool      = "pool"
	vppTelLabelHeap      = "heap"
	vppTelLabelWorker    = "worker"
	vppTelLabelInterface = "interface"

	vppTelErrNodeIP4   = "ip4-input"
	vppTelErrReasonTTL = "ip4-ttl-exceeded"
	vppTelErrNodeEth   = "ethernet-input"
	vppTelErrReasonMAC = "l3-mac-mismatch"
	vppTelPoolDefault  = "default"
	vppTelHeapMain     = "main"
	vppTelHeapStatSeg  = "stat-segment"
	vppTelIfaceEth0    = "eth0"
	vppTelIfaceLocal0  = "local0"
)

var vppTelCanonicalGroupOrder = []string{
	vppTelGroupInterfaces,
	vppTelGroupNodes,
	vppTelGroupSystem,
	vppTelGroupErrors,
	vppTelGroupBufferPools,
	vppTelGroupMemory,
	vppTelGroupWorkers,
}

// promSample is one parsed sample line from a Prometheus text exposition body.
type promSample struct {
	name   string
	labels map[string]string
	value  float64
}

// promMetricsSnapshot holds every parsed sample from one `/metrics` scrape.
type promMetricsSnapshot struct {
	raw     string
	samples []promSample
}

// vppTelShowPayload mirrors VPPStatusPayload returned by `show vpp | json`.
type vppTelShowPayload struct {
	Enabled     bool              `json:"enabled"`
	StartMethod string            `json:"start-method"`
	Connected   bool              `json:"connected"`
	APISocket   string            `json:"api-socket"`
	Telemetry   vppTelShowSection `json:"telemetry"`
}

// vppTelShowSection mirrors VPPTelemetryStatus returned by `show vpp | telemetry | json`.
type vppTelShowSection struct {
	Connected       bool                `json:"connected"`
	SocketPath      string              `json:"socket-path"`
	PollInterval    uint16              `json:"poll-interval"`
	PerNodeCounters bool                `json:"per-node-counters"`
	Groups          []vppTelShowRowSpec `json:"groups"`
}

// vppTelShowRowSpec mirrors one row of telemetry.groups in `show vpp`.
type vppTelShowRowSpec struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	State     string `json:"state"`
	LastPoll  string `json:"last-poll"`
	LastError string `json:"last-error"`
}

// vppTelExpectedGroup describes expected state for one group row in `show vpp`.
type vppTelExpectedGroup struct {
	enabled      bool
	state        string
	wantErrorMsg bool
}

// parsePromMetrics parses Prometheus text exposition lines into structured samples.
func parsePromMetrics(body string) promMetricsSnapshot {
	lines := strings.Split(body, "\n")
	samples := make([]promSample, 0, len(lines))
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if line[0] == '#' {
			continue
		}
		sample, ok := parsePromSampleLine(line)
		if !ok {
			continue
		}
		samples = append(samples, sample)
	}
	return promMetricsSnapshot{raw: body, samples: samples}
}

func parsePromSampleLine(line string) (promSample, bool) {
	braceOpen := strings.IndexByte(line, '{')
	var name string
	var labels map[string]string
	var rest string

	if braceOpen >= 0 {
		braceClose := strings.IndexByte(line[braceOpen:], '}')
		if braceClose < 0 {
			return promSample{}, false
		}
		braceClose += braceOpen
		name = strings.TrimSpace(line[:braceOpen])
		var ok bool
		labels, ok = parsePromLabels(line[braceOpen+1 : braceClose])
		if !ok {
			return promSample{}, false
		}
		rest = strings.TrimSpace(line[braceClose+1:])
	} else {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return promSample{}, false
		}
		name = fields[0]
		rest = fields[1]
	}

	valFields := strings.Fields(rest)
	if len(valFields) == 0 {
		return promSample{}, false
	}
	val, err := strconv.ParseFloat(valFields[0], 64)
	if err != nil {
		return promSample{}, false
	}
	return promSample{name: name, labels: labels, value: val}, true
}

func parsePromLabels(raw string) (map[string]string, bool) {
	labels := make(map[string]string)
	i := 0
	for i < len(raw) {
		for i < len(raw) && isPromLabelSep(raw[i]) {
			i++
		}
		if i >= len(raw) {
			break
		}
		eq := strings.IndexByte(raw[i:], '=')
		if eq <= 0 {
			return nil, false
		}
		key := strings.TrimSpace(raw[i : i+eq])
		i += eq + 1
		if i >= len(raw) {
			return nil, false
		}
		if raw[i] != '"' {
			return nil, false
		}
		i++
		val, next, ok := readPromQuotedValue(raw, i)
		if !ok {
			return nil, false
		}
		i = next
		labels[key] = val
	}
	return labels, true
}

func isPromLabelSep(ch byte) bool {
	switch ch {
	case ' ', ',', '\t':
		return true
	default:
		return false
	}
}

func readPromQuotedValue(raw string, start int) (string, int, bool) {
	var val textbuf.Buffer
	i := start
	for i < len(raw) {
		ch := raw[i]
		i++
		if ch == '\\' {
			if i >= len(raw) {
				return "", i, false
			}
			val.Byte(raw[i])
			i++
			continue
		}
		if ch == '"' {
			return val.String(), i, true
		}
		val.Byte(ch)
	}
	return "", i, false
}

func (s *promMetricsSnapshot) value(name string, want map[string]string) (float64, bool) {
	for i := range s.samples {
		sample := &s.samples[i]
		if sample.name != name {
			continue
		}
		if !promLabelsEqual(sample.labels, want) {
			continue
		}
		return sample.value, true
	}
	return 0, false
}

func (s *promMetricsSnapshot) hasAny(name string) bool {
	for i := range s.samples {
		if s.samples[i].name == name {
			return true
		}
	}
	return false
}

func (s *promMetricsSnapshot) hasExact(name string, wantLabels map[string]string, want float64) bool {
	got, ok := s.value(name, wantLabels)
	if !ok {
		return false
	}
	return math.Abs(got-want) <= 1e-6
}

func (s *promMetricsSnapshot) requireExact(name string, wantLabels map[string]string, want float64) error {
	got, ok := s.value(name, wantLabels)
	if !ok {
		return fmt.Errorf("missing metric %s%v in /metrics", name, wantLabels)
	}
	if math.Abs(got-want) > 1e-6 {
		return fmt.Errorf("metric %s%v = %v, want %v", name, wantLabels, got, want)
	}
	return nil
}

func (s *promMetricsSnapshot) requireSeriesAbsent(name string, labels map[string]string) error {
	if got, ok := s.value(name, labels); ok {
		return fmt.Errorf("expected metric %s%v to be absent, got %v", name, labels, got)
	}
	return nil
}

func (s *promMetricsSnapshot) requireMetricAbsent(name string) error {
	if s.hasAny(name) {
		return fmt.Errorf("expected metric family %s to have zero samples, found samples in /metrics", name)
	}
	return nil
}

func (s *promMetricsSnapshot) vppLinesSummary() string {
	var tb textbuf.Buffer
	for line := range strings.SplitSeq(s.raw, "\n") {
		if strings.HasPrefix(line, "ze_vpp_") {
			tb.Str(line).Byte('\n')
		}
	}
	return tb.String()
}

// promPeerLabels names the series one BGP peer of the default network instance
// has in a per-peer metric.
func promPeerLabels(peer string) map[string]string {
	return map[string]string{"network_instance": networkinstance.DefaultName, "peer": peer}
}

func promLabelsEqual(got, want map[string]string) bool {
	if len(got) != len(want) {
		return false
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}

func vppTelScrapeMetrics(ctx context.Context, metricsURL string) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, metricsURL, http.NoBody)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, metricsURL, strings.TrimSpace(string(body)))
	}
	return string(body), nil
}

func awaitPromMetrics(
	ctx context.Context,
	metricsURL string,
	attempts int,
	what string,
	predicate func(*promMetricsSnapshot) bool,
) (*promMetricsSnapshot, error) {
	var lastSnap promMetricsSnapshot
	var lastErr error
	ok := Poll(ctx, attempts, vppTelPollDelay, func() bool {
		body, err := vppTelScrapeMetrics(ctx, metricsURL)
		if err != nil {
			lastErr = err
			return false
		}
		lastErr = nil
		lastSnap = parsePromMetrics(body)
		return predicate(&lastSnap)
	})
	if ok {
		return &lastSnap, nil
	}
	if lastErr != nil {
		return nil, fmt.Errorf("%s: last scrape failed: %w", what, lastErr)
	}
	return nil, fmt.Errorf("%s: condition not met; ze_vpp_* samples:\n%s", what, lastSnap.vppLinesSummary())
}

func verifyVPPTelemetrySection(
	got *vppTelShowSection,
	wantConnected bool,
	wantSocket string,
	wantInterval uint16,
	wantPerNode bool,
	wantGroups map[string]vppTelExpectedGroup,
) error {
	if got.Connected != wantConnected {
		return fmt.Errorf("telemetry.connected = %v, want %v", got.Connected, wantConnected)
	}
	if wantSocket != "" {
		if got.SocketPath != wantSocket {
			return fmt.Errorf("telemetry.socket-path = %q, want %q", got.SocketPath, wantSocket)
		}
	}
	if wantInterval > 0 {
		if got.PollInterval != wantInterval {
			return fmt.Errorf("telemetry.poll-interval = %d, want %d", got.PollInterval, wantInterval)
		}
	}
	if got.PerNodeCounters != wantPerNode {
		return fmt.Errorf("telemetry.per-node-counters = %v, want %v", got.PerNodeCounters, wantPerNode)
	}
	if len(got.Groups) != len(vppTelCanonicalGroupOrder) {
		return fmt.Errorf("telemetry.groups len = %d, want %d (%+v)", len(got.Groups), len(vppTelCanonicalGroupOrder), got.Groups)
	}
	for i, wantName := range vppTelCanonicalGroupOrder {
		row := got.Groups[i]
		if row.Name != wantName {
			return fmt.Errorf("telemetry.groups[%d].name = %q, want canonical %q", i, row.Name, wantName)
		}
		exp, ok := wantGroups[wantName]
		if !ok {
			return fmt.Errorf("missing expected spec for group %q", wantName)
		}
		if row.Enabled != exp.enabled {
			return fmt.Errorf("group %s enabled = %v, want %v", wantName, row.Enabled, exp.enabled)
		}
		if row.State != exp.state {
			return fmt.Errorf("group %s state = %q, want %q (last-error=%q)", wantName, row.State, exp.state, row.LastError)
		}
		if err := verifyVPPGroupTimestamps(wantName, &row, &exp); err != nil {
			return err
		}
	}
	return nil
}

func verifyVPPGroupTimestamps(name string, row *vppTelShowRowSpec, exp *vppTelExpectedGroup) error {
	if exp.enabled {
		if row.LastPoll == "" {
			return fmt.Errorf("enabled group %s has empty last-poll", name)
		}
		if _, err := time.Parse(time.RFC3339, row.LastPoll); err != nil {
			return fmt.Errorf("enabled group %s last-poll %q is not RFC3339: %w", name, row.LastPoll, err)
		}
	} else if row.LastPoll != "" {
		return fmt.Errorf("disabled group %s has non-empty last-poll %q", name, row.LastPoll)
	}
	if exp.wantErrorMsg {
		if strings.TrimSpace(row.LastError) == "" {
			return fmt.Errorf("error group %s has empty last-error", name)
		}
	} else if row.LastError != "" {
		return fmt.Errorf("healthy/disabled group %s has unexpected last-error %q", name, row.LastError)
	}
	return nil
}

// telemetrySectionsStructurallyEqual compares two telemetry subtrees across
// CLI, pipe, shorthand, and REST surfaces, ignoring per-second last-poll drift
// while requiring every structural field and group row to match identically.
func telemetrySectionsStructurallyEqual(a, b *vppTelShowSection) error {
	if a.Connected != b.Connected {
		return fmt.Errorf("connected mismatch: %v vs %v", a.Connected, b.Connected)
	}
	if a.SocketPath != b.SocketPath {
		return fmt.Errorf("socket-path mismatch: %q vs %q", a.SocketPath, b.SocketPath)
	}
	if a.PollInterval != b.PollInterval {
		return fmt.Errorf("poll-interval mismatch: %d vs %d", a.PollInterval, b.PollInterval)
	}
	if a.PerNodeCounters != b.PerNodeCounters {
		return fmt.Errorf("per-node-counters mismatch: %v vs %v", a.PerNodeCounters, b.PerNodeCounters)
	}
	if len(a.Groups) != len(b.Groups) {
		return fmt.Errorf("groups len mismatch: %d vs %d", len(a.Groups), len(b.Groups))
	}
	for i := range a.Groups {
		if err := compareVPPShowGroupRows(i, &a.Groups[i], &b.Groups[i]); err != nil {
			return err
		}
	}
	return nil
}

func compareVPPShowGroupRows(index int, ga, gb *vppTelShowRowSpec) error {
	if ga.Name != gb.Name {
		return fmt.Errorf("group[%d] name mismatch: %q vs %q", index, ga.Name, gb.Name)
	}
	if ga.Enabled != gb.Enabled {
		return fmt.Errorf("group[%d] enabled mismatch: %v vs %v", index, ga.Enabled, gb.Enabled)
	}
	if ga.State != gb.State {
		return fmt.Errorf("group[%d] state mismatch: %q vs %q", index, ga.State, gb.State)
	}
	if ga.LastError != gb.LastError {
		return fmt.Errorf("group[%d] last-error mismatch: %q vs %q", index, ga.LastError, gb.LastError)
	}
	if (ga.LastPoll == "") != (gb.LastPoll == "") {
		return fmt.Errorf("group[%d] last-poll presence mismatch: %q vs %q", index, ga.LastPoll, gb.LastPoll)
	}
	return nil
}

// writeFileAtomic publishes content to path via temp-file write and rename on
// the same directory so a watching process never observes a partial file.
func writeFileAtomic(path, content string) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".atomic-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()        //nolint:errcheck // error path cleanup
		_ = os.Remove(tmpPath) //nolint:errcheck // error path cleanup
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath) //nolint:errcheck // error path cleanup
		return err
	}
	return os.Rename(tmpPath, path)
}

func decodeShowVPPPayload(raw string) (vppTelShowPayload, error) {
	var payload vppTelShowPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return vppTelShowPayload{}, fmt.Errorf("decode show vpp JSON (%s): %w", strings.TrimSpace(raw), err)
	}
	return payload, nil
}

func decodeShowVPPTelemetry(raw string) (vppTelShowSection, error) {
	var section vppTelShowSection
	if err := json.Unmarshal([]byte(raw), &section); err != nil {
		return vppTelShowSection{}, fmt.Errorf("decode show vpp telemetry JSON (%s): %w", strings.TrimSpace(raw), err)
	}
	return section, nil
}

func vppTelAllDefaultGroupUp(snap *promMetricsSnapshot) bool {
	if !snap.hasExact(vppTelMetricStatsUp, nil, 1) {
		return false
	}
	defaults := []string{
		vppTelGroupInterfaces,
		vppTelGroupNodes,
		vppTelGroupSystem,
		vppTelGroupErrors,
		vppTelGroupBufferPools,
		vppTelGroupMemory,
	}
	for _, grp := range defaults {
		if !snap.hasExact(vppTelMetricGroupUp, map[string]string{vppTelLabelGroup: grp}, 1) {
			return false
		}
	}
	return true
}

func vppTelCountStubConnects(logPath string) (int, error) {
	entries, err := plugin16ReadVPPLog(logPath)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, entry := range entries {
		if entry.Message == vppMsgConnect {
			count++
		}
	}
	return count, nil
}

// vppTelExpectDisabledGroups builds the expected group map when VPP is disabled.
func vppTelExpectDisabledGroups() map[string]vppTelExpectedGroup {
	out := make(map[string]vppTelExpectedGroup, len(vppTelCanonicalGroupOrder))
	for _, grp := range vppTelCanonicalGroupOrder {
		out[grp] = vppTelExpectedGroup{enabled: false, state: vppTelStateDisabled}
	}
	return out
}
