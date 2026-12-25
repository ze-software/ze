// Design: docs/architecture/isis/isis-13-cli-diag-interop.md -- multi-VRF IS-IS CLI dispatch, show rib isis, network_instance metrics, and doctor checks.
// Related: register.go -- OnExecuteInstanceCommand wiring.
// Related: instance.go -- isisRuntime.executeCommand and vrfISIS.close gauge cleanup.
// Related: show_rib_provider.go -- multi-instance show rib isis rows.
// Related: doctor.go -- checkISISConfigSanity across default and named instances.

package isis

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	isisredistribute "github.com/ze-software/ze/internal/plugins/isis/redistribute"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestISISInstanceCommandsAndShowRIB exercises all 9 IS-IS commands across
// default, red, and blue instances: each show/clear command targets its own
// vrfISIS without touching sibling instances, bare `show rib isis` lists all
// instances with `table` and `attributes.table-id`, `show network instance red
// rib isis` lists `red` alone, and querying an unconfigured named instance is
// refused with an opererr rather than falling back to default-instance data.
//
// VALIDATES: spec-vrf-4g AC-1 (all 9 commands routed to target vrfISIS,
// multi-instance show rib isis, and unconfigured-instance refusal).
// PREVENTS: named-instance commands silently answering from default, cross-VRF
// clear actions disturbing another VRF, or show rib isis dropping named-VRF
// routes or omitting table/table-id fields.
func TestISISInstanceCommandsAndShowRIB(t *testing.T) {
	tables := locrib.NewTableSet()
	rt := newISISRuntime(nil, isisRuntimeOptions{
		buildEngine: func(instance string, table uint32) (*engine, error) {
			return newEngineForTableSet(transport.New(&fakeBackend{}), instance, table, tables)
		},
	})
	t.Cleanup(rt.shutdownAll)

	defVRF, err := rt.newVRF(ni.DefaultName, ni.DefaultTableID)
	require.NoError(t, err)
	redVRF, err := rt.newVRF("red", 1001)
	require.NoError(t, err)
	blueVRF, err := rt.newVRF("blue", 1002)
	require.NoError(t, err)

	rt.mu.Lock()
	rt.instances[ni.DefaultName] = defVRF
	rt.instances["red"] = redVRF
	rt.instances["blue"] = blueVRF
	rt.mu.Unlock()

	defCfg, err := parseISISConfig(sec(`{"isis":{"net":"49.0001.0000.0000.0001.00","hostname":"r-def","level":"l2","interfaces":{"interface":{"eth0":{"circuit-type":"point-to-point","hello-interval":"3600","address-family":{"ipv6-unicast":{}}}}}}}`))
	require.NoError(t, err)
	redCfg, err := parseISISConfig(sec(`{"isis":{"net":"49.0001.0000.0000.0001.00","hostname":"r-red","level":"l2","interfaces":{"interface":{"eth1":{"circuit-type":"point-to-point","hello-interval":"3600","address-family":{"ipv6-unicast":{}}}}}}}`))
	require.NoError(t, err)
	blueCfg, err := parseISISConfig(sec(`{"isis":{"net":"49.0001.0000.0000.0001.00","hostname":"r-blue","level":"l2","interfaces":{"interface":{"eth2":{"circuit-type":"point-to-point","hello-interval":"3600"}}}}}`))
	require.NoError(t, err)

	defVRF.eng.setConfig(defCfg)
	redVRF.eng.setConfig(redCfg)
	blueVRF.eng.setConfig(blueCfg)
	require.NoError(t, defVRF.eng.openCircuits())
	require.NoError(t, redVRF.eng.openCircuits())
	require.NoError(t, blueVRF.eng.openCircuits())

	// Bring up distinct neighbors on default (0000.0000.0010 on eth0) and red
	// (0000.0000.0020 on eth1), and install peer LSPs with overlapping IPv4/IPv6
	// prefixes plus distinct hostnames so every show command returns distinct
	// data per instance.
	seedPeerAndRoute(t, defVRF.eng, "eth0", types.SystemID{0, 0, 0, 0, 0, 0x10}, "peer-def",
		netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("fe80::10"),
		netip.MustParsePrefix("10.99.0.0/24"), netip.MustParsePrefix("2001:db8:99::/48"))
	seedPeerAndRoute(t, redVRF.eng, "eth1", types.SystemID{0, 0, 0, 0, 0, 0x20}, "peer-red",
		netip.MustParseAddr("192.0.2.20"), netip.MustParseAddr("fe80::20"),
		netip.MustParsePrefix("10.99.0.0/24"), netip.MustParsePrefix("2001:db8:99::/48"))
	seedPeerAndRoute(t, blueVRF.eng, "eth2", types.SystemID{0, 0, 0, 0, 0, 0x30}, "peer-blue",
		netip.MustParseAddr("192.0.2.30"), netip.Addr{},
		netip.MustParsePrefix("10.88.0.0/24"), netip.Prefix{})

	execJSON := func(inst sdk.CommandInstance, cmd string, pipes ...sdk.PipeOperation) map[string]any {
		t.Helper()
		status, data, execErr := rt.executeCommand(inst, cmd, pipes)
		require.NoError(t, execErr, "cmd=%q instance=%+v", cmd, inst)
		require.Equal(t, rpc.StatusDone, status)
		raw, mErr := json.Marshal(data)
		require.NoError(t, mErr)
		var out map[string]any
		require.NoError(t, json.Unmarshal(raw, &out))
		return out
	}

	defInst := sdk.CommandInstance{Name: ni.DefaultName, TableID: ni.DefaultTableID}
	bareInst := sdk.CommandInstance{}
	redInst := sdk.CommandInstance{Name: "red", TableID: 1001}
	blueInst := sdk.CommandInstance{Name: "blue", TableID: 1002}

	// 1. show isis
	assert.Equal(t, "r-def", execJSON(bareInst, cmdShowISIS)["hostname"])
	assert.Equal(t, "r-def", execJSON(defInst, cmdShowISIS)["hostname"])
	assert.Equal(t, "r-red", execJSON(redInst, cmdShowISIS)["hostname"])
	assert.Equal(t, "r-blue", execJSON(blueInst, cmdShowISIS)["hostname"])

	// 2. show isis neighbor
	defNeighbors := mustSlice(t, execJSON(bareInst, cmdShowNeighbor)["neighbors"])
	redNeighbors := mustSlice(t, execJSON(redInst, cmdShowNeighbor)["neighbors"])
	require.Len(t, defNeighbors, 1)
	require.Len(t, redNeighbors, 1)
	assert.Equal(t, "0000.0000.0010", mustMap(t, defNeighbors[0])["system-id"])
	assert.Equal(t, "0000.0000.0020", mustMap(t, redNeighbors[0])["system-id"])

	// 3. show isis database
	defLSPs := lspIDsFromAnswer(execJSON(bareInst, cmdShowDatabase))
	redLSPs := lspIDsFromAnswer(execJSON(redInst, cmdShowDatabase))
	assert.Contains(t, defLSPs, "0000.0000.0010.00-00")
	assert.NotContains(t, defLSPs, "0000.0000.0020.00-00")
	assert.Contains(t, redLSPs, "0000.0000.0020.00-00")
	assert.NotContains(t, redLSPs, "0000.0000.0010.00-00")

	// 4. show isis interface
	defIfaces := mustSlice(t, execJSON(bareInst, cmdShowInterface)["interfaces"])
	redIfaces := mustSlice(t, execJSON(redInst, cmdShowInterface)["interfaces"])
	require.Len(t, defIfaces, 1)
	require.Len(t, redIfaces, 1)
	assert.Equal(t, "eth0", mustMap(t, defIfaces[0])["name"])
	assert.Equal(t, "eth1", mustMap(t, redIfaces[0])["name"])

	// 5. show isis hostname
	defHostnames := hostnamesFromAnswer(execJSON(bareInst, cmdShowHostname))
	redHostnames := hostnamesFromAnswer(execJSON(redInst, cmdShowHostname))
	assert.Contains(t, defHostnames, "r-def")
	assert.Contains(t, defHostnames, "peer-def")
	assert.NotContains(t, defHostnames, "r-red")
	assert.Contains(t, redHostnames, "r-red")
	assert.Contains(t, redHostnames, "peer-red")
	assert.NotContains(t, redHostnames, "r-def")

	// 6. show isis spf-log
	assert.NotEmpty(t, mustSlice(t, execJSON(bareInst, cmdShowSPFLog)["entries"]))
	assert.NotEmpty(t, mustSlice(t, execJSON(redInst, cmdShowSPFLog)["entries"]))

	// 7. show rib isis (bare = all instances; named = that instance alone)
	bareRIB := execJSON(bareInst, cmdShowRIBProvider)
	bareRows := ribTestRows(t, bareRIB)
	// default (v4+v6 = 2) + red (v4+v6 = 2) + blue (v4 = 1) = 5 rows.
	require.Len(t, bareRows, 5, "bare show rib isis must include routes from default, red, and blue")

	seenTables := map[string]int{}
	for _, row := range bareRows {
		tbl, _ := row["table"].(string)
		seenTables[tbl]++
		attrs := ribTestAttributes(t, row)
		switch tbl {
		case "default":
			_, hasID := attrs["table-id"]
			assert.False(t, hasID, "default-instance row must omit attributes.table-id")
		case "red":
			assert.Equal(t, float64(1001), attrs["table-id"])
		case "blue":
			assert.Equal(t, float64(1002), attrs["table-id"])
		default:
			t.Errorf("unexpected table %q in bare show rib isis row", tbl)
		}
	}
	assert.Equal(t, 2, seenTables["default"])
	assert.Equal(t, 2, seenTables["red"])
	assert.Equal(t, 1, seenTables["blue"])

	// Named instance `show network instance red rib isis` lists red alone.
	redRIB := execJSON(redInst, cmdShowRIBProvider)
	redRows := ribTestRows(t, redRIB)
	require.Len(t, redRows, 2)
	for _, row := range redRows {
		assert.Equal(t, "red", row["table"])
		assert.Equal(t, float64(1001), ribTestAttributes(t, row)["table-id"])
	}

	// Explicit default `show network instance default rib isis` lists default alone.
	defRIB := execJSON(defInst, cmdShowRIBProvider)
	defRows := ribTestRows(t, defRIB)
	require.Len(t, defRows, 2)
	for _, row := range defRows {
		assert.Equal(t, "default", row["table"])
		_, hasID := ribTestAttributes(t, row)["table-id"]
		assert.False(t, hasID)
	}

	// Bare `show rib isis | limit table-id 1002` narrows to blue alone.
	blueLimited := execJSON(bareInst, cmdShowRIBProvider, limitOp("table-id", "1002"))
	blueRows := ribTestRows(t, blueLimited)
	require.Len(t, blueRows, 1)
	assert.Equal(t, "blue", blueRows[0]["table"])
	assert.Equal(t, "10.88.0.0/24", blueRows[0]["prefix"])

	// 8. clear isis adjacency on red clears red ONLY; default stays untouched.
	cleared := execJSON(redInst, cmdClearAdjacency)
	assert.Equal(t, float64(1), cleared["cleared"])
	assert.Empty(t, mustSlice(t, execJSON(redInst, cmdShowNeighbor)["neighbors"]))
	assert.Len(t, mustSlice(t, execJSON(bareInst, cmdShowNeighbor)["neighbors"]), 1,
		"clearing red adjacencies must not disturb default adjacencies")

	// 9. clear isis counters on red resets red's SPF log ONLY; default keeps its log.
	execJSON(redInst, cmdClearCounters)
	assert.Empty(t, mustSlice(t, execJSON(redInst, cmdShowSPFLog)["entries"]))
	assert.NotEmpty(t, mustSlice(t, execJSON(bareInst, cmdShowSPFLog)["entries"]),
		"clearing red counters must not reset default SPF log")

	// Unconfigured named instance: EVERY command MUST be refused with opererr,
	// never falling back to default-instance data.
	greenInst := sdk.CommandInstance{Name: "green", TableID: 1003}
	for _, cmd := range []string{
		cmdShowISIS, cmdShowNeighbor, cmdShowDatabase, cmdShowInterface,
		cmdShowHostname, cmdShowSPFLog, cmdShowRIBProvider, cmdClearAdjacency, cmdClearCounters,
	} {
		status, _, execErr := rt.executeCommand(greenInst, cmd, nil)
		assert.Equal(t, rpc.StatusError, status, "unconfigured instance green must error for %q", cmd)
		require.Error(t, execErr, "unconfigured instance green must return an error for %q", cmd)
		assert.Contains(t, execErr.Error(), "green")
		assert.Contains(t, execErr.Error(), "set network instance green isis")
	}

	// Named-only runtime (no default engine): bare `show rib isis` still answers
	// for named instances, while bare `show isis` refuses cleanly.
	rt.mu.Lock()
	delete(rt.instances, ni.DefaultName)
	rt.mu.Unlock()
	defVRF.close()

	namedOnlyRIB := execJSON(bareInst, cmdShowRIBProvider)
	assert.Len(t, ribTestRows(t, namedOnlyRIB), 3, "named-only bare show rib isis must still list red and blue routes")
	status, _, bareErr := rt.executeCommand(bareInst, cmdShowISIS, nil)
	assert.Equal(t, rpc.StatusError, status)
	require.Error(t, bareErr)
	assert.Contains(t, bareErr.Error(), "ze show network instance")
	_ = blueInst
}

// seedPeerAndRoute brings up one P2P L2 adjacency on ifaceName, installs a
// peer L2 LSP carrying peerHostname and the supplied IPv4/IPv6 prefixes, and
// runs SPF synchronously so the engine's route snapshots and SPF log are live.
func seedPeerAndRoute(
	t *testing.T,
	eng *engine,
	ifaceName string,
	peerID types.SystemID,
	peerHostname string,
	peerV4, peerV6 netip.Addr,
	pfxV4, pfxV6 netip.Prefix,
) {
	t.Helper()
	eng.circuitsMu.RLock()
	c := eng.circuitByName[ifaceName]
	eng.circuitsMu.RUnlock()
	require.NotNil(t, c, "circuit %s must be open", ifaceName)

	eng.mu.Lock()
	area := eng.cfg.NETs[0].AreaID().Bytes()
	localID := eng.cfg.SystemID
	eng.mu.Unlock()

	h := packet.P2PHello{
		CircuitType:    packet.CircuitType(2),
		SystemID:       peerID,
		HoldingTime:    types.HoldingTime(30),
		LocalCircuitID: 1,
		TLVs: []packet.TLV{
			{Type: packet.TLVAreaAddresses, Value: append([]byte{byte(len(area))}, area...)},
			{Type: packet.TLVProtocolsSupported, Value: []byte{packet.NLPIDIPv4, packet.NLPIDIPv6}},
			{Type: packet.TLVIPInterfaceAddress, Value: peerV4.AsSlice()},
		},
	}
	if peerV6.IsValid() {
		h.TLVs = append(h.TLVs, packet.TLV{Type: packet.TLVIPv6InterfaceAddress, Value: peerV6.AsSlice()})
	}
	buf := make([]byte, h.EncodedLen())
	n := h.WriteTo(buf, 0)
	tr := c.Receive(adjacency.SNPA{0x02, 0, 0, 0, 0, 0x99}, buf[:n])
	require.True(t, tr.SessionUp, "peer %s on %s must bring adjacency up", peerID, ifaceName)

	// Build peer L2 LSP advertising adjacency back to localID, hostname, and prefixes.
	tlvs := []packet.TLV{
		{Type: packet.TLVAreaAddresses, Value: append([]byte{byte(len(area))}, area...)},
		{Type: packet.TLVProtocolsSupported, Value: []byte{packet.NLPIDIPv4, packet.NLPIDIPv6}},
		{Type: packet.TLVDynamicHostname, Value: []byte(peerHostname)},
	}
	// TLV 22 Extended IS Reachability back to localID (metric 10).
	extIS := make([]byte, 11)
	copy(extIS[0:6], localID[:])
	extIS[6] = 0
	extIS[7], extIS[8], extIS[9] = 0, 0, 10
	extIS[10] = 0
	tlvs = append(tlvs, packet.TLV{Type: packet.TLVExtendedISReach, Value: extIS})

	if pfxV4.IsValid() {
		tlvs = append(tlvs, packet.TLV{Type: packet.TLVExtendedIPReach, Value: encodeExtIPv4Prefix(pfxV4, 20)})
	}
	if pfxV6.IsValid() {
		tlvs = append(tlvs, packet.TLV{Type: packet.TLVIPv6Reachability, Value: encodeIPv6Prefix(pfxV6, 20)})
	}

	lsp := packet.LSP{
		PDUType:           packet.PDUTypeL2LSP,
		RemainingLifetime: types.RemainingLifetime(1200),
		LSPID:             types.NewLSPID(types.NewSourceID(peerID, 0), 0),
		SequenceNumber:    types.SequenceNumber(1),
		TypeBlock:         0x03,
		TLVs:              tlvs,
	}
	raw := make([]byte, lsp.EncodedLen())
	m := lsp.WriteTo(raw, 0)
	raw = raw[:m]
	decoded, err := packet.DecodePDU(raw)
	require.NoError(t, err)
	eng.lsdb.Insert(lsdb.Level2, decoded.LSP, raw)
	eng.originate()
	eng.spf.Run()
}

func encodeExtIPv4Prefix(pfx netip.Prefix, metric uint32) []byte {
	masked := pfx.Masked()
	bits := masked.Bits()
	nbytes := (bits + 7) / 8
	out := make([]byte, 5+nbytes)
	out[0] = byte(metric >> 24)
	out[1] = byte(metric >> 16)
	out[2] = byte(metric >> 8)
	out[3] = byte(metric)
	out[4] = byte(bits)
	copy(out[5:], masked.Addr().AsSlice()[:nbytes])
	return out
}

func encodeIPv6Prefix(pfx netip.Prefix, metric uint32) []byte {
	masked := pfx.Masked()
	bits := masked.Bits()
	nbytes := (bits + 7) / 8
	out := make([]byte, 6+nbytes)
	out[0] = byte(metric >> 24)
	out[1] = byte(metric >> 16)
	out[2] = byte(metric >> 8)
	out[3] = byte(metric)
	out[4] = 0 // up/down=0, external=0, sub-tlvs=0
	out[5] = byte(bits)
	copy(out[6:], masked.Addr().AsSlice()[:nbytes])
	return out
}

func mustSlice(t *testing.T, v any) []any {
	t.Helper()
	out, ok := v.([]any)
	require.True(t, ok, "expected JSON array, got %T", v)
	return out
}

func mustMap(t *testing.T, v any) map[string]any {
	t.Helper()
	out, ok := v.(map[string]any)
	require.True(t, ok, "expected JSON object, got %T", v)
	return out
}

func lspIDsFromAnswer(ans map[string]any) []string {
	list, _ := ans["lsps"].([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if row, ok := item.(map[string]any); ok {
			if id, ok := row["lsp-id"].(string); ok {
				out = append(out, id)
			}
		}
	}
	return out
}

func hostnamesFromAnswer(ans map[string]any) []string {
	list, _ := ans["hostnames"].([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if row, ok := item.(map[string]any); ok {
			if name, ok := row["hostname"].(string); ok {
				out = append(out, name)
			}
		}
	}
	return out
}

// TestISISInstanceMetricsLabel exercises all 31 ze_isis_* Prometheus series
// across both default and red instances on one shared PrometheusRegistry,
// verifying every series carries network_instance="default" and
// network_instance="red", and that closing red removes/zeroes every red gauge
// without disturbing default gauges (spec-vrf-4g AC-6, P-5, R-5).
//
// VALIDATES: AC-6 (all 31 ze_isis_* series labeled with network_instance across
// default and named instances) and R-5 (removing a VRF leaves zero stale
// non-zero gauges for the removed VRF).
// PREVENTS: series colliding across VRFs, missing network_instance labels on
// any subsystem, or stale non-zero gauges surviving VRF removal.
func TestISISInstanceMetricsLabel(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	prevReg := metricsPtr.Load()
	setMetricsRegistry(reg)
	t.Cleanup(func() { metricsPtr.Store(prevReg) })

	tables := locrib.NewTableSet()
	rt := newISISRuntime(nil, isisRuntimeOptions{
		buildEngine: func(instance string, table uint32) (*engine, error) {
			return newEngineForTableSet(transport.New(&fakeBackend{}), instance, table, tables)
		},
	})
	t.Cleanup(rt.shutdownAll)

	defVRF, err := rt.newVRF(ni.DefaultName, ni.DefaultTableID)
	require.NoError(t, err)
	redVRF, err := rt.newVRF("red", 1001)
	require.NoError(t, err)

	driveAllMetricsForVRF(t, defVRF, reg, "eth0", netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("fe80::10"))
	driveAllMetricsForVRF(t, redVRF, reg, "eth1", netip.MustParseAddr("192.0.2.20"), netip.MustParseAddr("fe80::20"))

	out := scrapePrometheus(t, reg)

	all31 := []string{
		"ze_isis_frames_sent_total",
		"ze_isis_frames_received_total",
		"ze_isis_frames_dropped_total",
		"ze_isis_sockets_open",
		"ze_isis_adjacencies_up",
		"ze_isis_adjacencies_total",
		"ze_isis_lsp_change_events_refused_total",
		"ze_isis_lsps",
		"ze_isis_lsp_fragments",
		"ze_isis_lsp_originations_total",
		"ze_isis_sequence_wraps_total",
		"ze_isis_purges_total",
		"ze_isis_lsps_received_total",
		"ze_isis_lsps_transmitted_total",
		"ze_isis_csnp_sent_total",
		"ze_isis_csnp_received_total",
		"ze_isis_psnp_sent_total",
		"ze_isis_psnp_received_total",
		"ze_isis_srm_resends_total",
		"ze_isis_lsps_dropped_total",
		"ze_isis_dis_elections_total",
		"ze_isis_pseudonode_lsps",
		"ze_isis_spf_runs_total",
		"ze_isis_spf_duration_seconds_count",
		"ze_isis_spf_nodes",
		"ze_isis_routes_installed",
		"ze_isis_auth_failures_total",
		"ze_isis_redist_injected_total",
		"ze_isis_redist_withdrawn_total",
		"ze_isis_redist_inject_failures_total",
		"ze_isis_lsp_reoriginations_total",
	}

	for _, name := range all31 {
		assert.Truef(t, hasSeriesWithInstance(out, name, "default"),
			"series %q missing network_instance=\"default\" sample", name)
		assert.Truef(t, hasSeriesWithInstance(out, name, "red"),
			"series %q missing network_instance=\"red\" sample", name)
	}

	// Confirm red gauges are non-zero before close so the post-close assertion
	// is non-vacuous.
	assert.True(t, hasNonZeroGauge(out, "ze_isis_sockets_open", "red"))
	assert.True(t, hasNonZeroGauge(out, "ze_isis_lsps", "red"))
	assert.True(t, hasNonZeroGauge(out, "ze_isis_routes_installed", "red"))
	assert.True(t, hasNonZeroGauge(out, "ze_isis_adjacencies_up", "red"))

	// R-5: closing red MUST remove/zero every gauge for network_instance="red"
	// while keeping default gauges alive.
	redVRF.close()
	afterClose := scrapePrometheus(t, reg)

	gauges := []string{
		"ze_isis_sockets_open",
		"ze_isis_adjacencies_up",
		"ze_isis_adjacencies_total",
		"ze_isis_lsps",
		"ze_isis_lsp_fragments",
		"ze_isis_pseudonode_lsps",
		"ze_isis_spf_nodes",
		"ze_isis_routes_installed",
	}
	for _, g := range gauges {
		assert.Falsef(t, hasNonZeroGauge(afterClose, g, "red"),
			"gauge %q still has a stale non-zero sample for removed VRF red:\n%s", g, afterClose)
	}
	assert.True(t, hasNonZeroGauge(afterClose, "ze_isis_sockets_open", "default"),
		"removing red must leave default sockets_open gauge intact")
	assert.True(t, hasNonZeroGauge(afterClose, "ze_isis_lsps", "default"),
		"removing red must leave default lsps gauge intact")

	defVRF.close()
}

// driveAllMetricsForVRF drives every metric-producing subsystem on v so all 31
// ze_isis_* series emit at least one labeled sample for v's network_instance.
func driveAllMetricsForVRF(
	t *testing.T,
	v *vrfISIS,
	reg metrics.Registry,
	ifaceName string,
	peerV4, peerV6 netip.Addr,
) {
	t.Helper()
	eng := v.eng
	// Exercise frames_received_total first on a short-lived receive-capable
	// transport before eng.openCircuits() sets sockets_open to 1.
	trRecv := transport.New(&injectableBackend{frame: transport.RawFrame{IfIndex: 1, PDU: []byte{0x83, 0x1b, 0x01, 0x00, 0x11}}})
	trRecv.SetNetworkInstance(eng.metricInstance())
	trRecv.SetMetrics(reg)
	trRecv.EnableInterface(ifaceName, transport.Level2)
	require.NoError(t, trRecv.HandleLinkUp(ifaceName))
	<-trRecv.Receive()
	trRecv.Close()

	cfgJSON := `{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l2","interfaces":{"interface":{"` +
		ifaceName + `":{"circuit-type":"point-to-point","hello-interval":"3600","address-family":{"ipv6-unicast":{}}}}}}}`
	cfg, err := parseISISConfig(sec(cfgJSON))
	require.NoError(t, err)
	eng.setConfig(cfg)
	require.NoError(t, eng.openCircuits())

	// Transport send, drop, sockets_open.
	_ = eng.transport.SendPDU(ifaceName, transport.Level2, []byte{0x83, 0x1b, 0x01, 0x00, 0x11})
	eng.transport.CountDrop(ifaceName, "test-drop")

	// Adjacency, LSDB, SPF, routes_installed.
	seedPeerAndRoute(t, eng, ifaceName, types.SystemID{0, 0, 0, 0, 0, 0x10}, "peer-"+v.name,
		peerV4, peerV6, netip.MustParsePrefix("10.99.0.0/24"), netip.MustParsePrefix("2001:db8:99::/48"))
	eng.publishAdjMetrics()

	// Refused lsp-change event counter.
	eng.noteLSPChangeRefused("l2", "0000.0000.0010.00-00", errTestRefused)

	// LSDB wraparound + purge counters.
	frag0 := types.NewLSPID(types.NewSourceID(cfg.SystemID, 0), 0)
	purgeLSP := packet.LSP{
		PDUType:           packet.PDUTypeL2LSP,
		RemainingLifetime: types.RemainingLifetime(0),
		LSPID:             types.NewLSPID(types.NewSourceID(types.SystemID{0, 0, 0, 0, 0, 0x77}, 0), 0),
		SequenceNumber:    types.SequenceNumber(5),
		TypeBlock:         0x03,
	}
	pbuf := make([]byte, purgeLSP.EncodedLen())
	pn := purgeLSP.WriteTo(pbuf, 0)
	pdec, err := packet.DecodePDU(pbuf[:pn])
	require.NoError(t, err)
	eng.lsdb.Receive(lsdb.Level2, pdec.LSP, pbuf[:pn], false)
	eng.originator.RaiseSequenceFloor(frag0, types.MaxSequenceNumber)
	eng.originator.Originate(lsdb.Level2, lsdb.NodeInfo{SystemID: cfg.SystemID, AdvertiseIPv4: true, MaxLifetime: 1200}, lsdb.LevelState{})

	// Flooding + SNP counters (received, transmitted, resend, dropped, csnp/psnp sent+recv).
	fLSP := packet.LSP{
		PDUType:           packet.PDUTypeL2LSP,
		RemainingLifetime: types.RemainingLifetime(1000),
		LSPID:             types.NewLSPID(types.NewSourceID(types.SystemID{0, 0, 0, 0, 0, 0x55}, 0), 0),
		SequenceNumber:    types.SequenceNumber(10),
		TypeBlock:         0x03,
	}
	fbuf := make([]byte, fLSP.EncodedLen())
	fn := fLSP.WriteTo(fbuf, 0)
	fdec, err := packet.DecodePDU(fbuf[:fn])
	require.NoError(t, err)
	cid := lsdb.CircuitID(99)
	eng.flooder.ReceiveLSP(cid, false, fdec.LSP, fbuf[:fn])
	eng.flooder.FloodTick()
	eng.flooder.FloodTick()
	eng.flooder.RecordBadChecksum(packet.PDUTypeL2LSP)

	fc := lsdb.FloodCircuit{Name: ifaceName, ID: 1, FormsL2: true}
	srcID := types.NewSourceID(cfg.SystemID, 0)
	eng.flooder.SendCSNP(fc, lsdb.Level2, srcID)
	eng.flooder.ReceiveCSNP(cid, &packet.CSNP{PDUType: packet.PDUTypeL2CSNP, SourceID: srcID})
	// Duplicate ReceiveLSP on non-P2P circuit 1 sets SSN on circuit 1 so SendPSNP emits a PSNP.
	eng.flooder.ReceiveLSP(fc.ID, false, fdec.LSP, fbuf[:fn])
	eng.flooder.SendPSNP(fc, lsdb.Level2, srcID)
	eng.flooder.ReceivePSNP(cid, &packet.PSNP{PDUType: packet.PDUTypeL2PSNP, SourceID: srcID})

	// DIS elections + pseudonode gauge.
	eng.disMu.Lock()
	eng.disElections.With(lsdb.Level2.String(), eng.metricInstance()).Inc()
	eng.disPseudonode[disKey{name: ifaceName, level: lsdb.Level2}] = types.NewSourceID(cfg.SystemID, 1)
	eng.disMu.Unlock()
	eng.publishPseudonodeMetric()

	// Auth failure counter.
	eng.ksMu.RLock()
	eng.authFailures.With("l2", ifaceName, eng.metricInstance()).Inc()
	eng.ksMu.RUnlock()

	// Redistribution consumer counters (injected, withdrawn, inject_failures) + lsp_reoriginations_total.
	consumer := isisredistribute.NewConsumer(eng)
	consumer.SetNetworkInstance(eng.metricInstance())
	consumer.SetMetrics(reg)
	consumer.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{
		Prefix: "198.51.100.0/24",
		Source: "static",
	})
	_ = consumer.WithdrawRoute(context.Background(), family.IPv4Unicast, configredist.RouteRemoval{
		Prefix: "198.51.100.0/24",
	})

	failConsumer := isisredistribute.NewConsumer(&failingRedistInjector{})
	failConsumer.SetNetworkInstance(eng.metricInstance())
	failConsumer.SetMetrics(reg)
	failConsumer.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{
		Prefix: "203.0.113.0/24",
		Source: "static",
	})
}

var errTestRefused = errors.New("test refused")

type failingRedistInjector struct{}

func (*failingRedistInjector) OriginationLevels() []lsdb.Level                  { return []lsdb.Level{lsdb.Level2} }
func (*failingRedistInjector) SetRedistPrefix(lsdb.Level, lsdb.PrefixInfo)      {}
func (*failingRedistInjector) RemoveRedistPrefix(lsdb.Level, netip.Prefix) bool { return false }
func (*failingRedistInjector) SetRedistPrefixV6(lsdb.Level, lsdb.PrefixInfoV6)  {}
func (*failingRedistInjector) RemoveRedistPrefixV6(lsdb.Level, netip.Prefix) bool {
	return false
}
func (*failingRedistInjector) Originate() error { return errTestRefused }

type injectableBackend struct {
	frame transport.RawFrame
}

func (b *injectableBackend) OpenCircuit(string) (transport.CircuitHandle, error) {
	ch := make(chan transport.RawFrame, 1)
	ch <- b.frame
	return &injectableHandle{ch: ch}, nil
}

type injectableHandle struct {
	ch chan transport.RawFrame
}

func (*injectableHandle) IfIndex() int { return 1 }
func (*injectableHandle) HWAddr() [transport.MACLen]byte {
	return [transport.MACLen]byte{0x02, 0, 0, 0, 0, 1}
}
func (*injectableHandle) MTU() int { return 1500 }
func (*injectableHandle) Send([transport.MACLen]byte, [transport.MACLen]byte, []byte) error {
	return nil
}
func (h *injectableHandle) Recv() <-chan transport.RawFrame { return h.ch }
func (h *injectableHandle) Close() error                    { close(h.ch); return nil }

func scrapePrometheus(t *testing.T, reg *metrics.PrometheusRegistry) string {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), "GET", "/metrics", http.NoBody)
	w := httptest.NewRecorder()
	reg.Handler().ServeHTTP(w, req)
	return w.Body.String()
}

func hasSeriesWithInstance(scrapeText, seriesName, instance string) bool {
	needle := `network_instance="` + instance + `"`
	prefix := seriesName + "{"
	for line := range strings.SplitSeq(scrapeText, "\n") {
		if strings.HasPrefix(line, prefix) && strings.Contains(line, needle) {
			return true
		}
	}
	return false
}

func hasNonZeroGauge(scrapeText, gaugeName, instance string) bool {
	needle := `network_instance="` + instance + `"`
	prefix := gaugeName + "{"
	for line := range strings.SplitSeq(scrapeText, "\n") {
		if !strings.HasPrefix(line, prefix) || !strings.Contains(line, needle) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseFloat(fields[len(fields)-1], 64)
		if err == nil && v != 0 {
			return true
		}
	}
	return false
}

// TestISISInstanceDoctorConfigSanity validates checkISISConfigSanity across
// named network instances: clean configs pass, missing NET, system-id
// mismatch, interface level mismatch, and key-chain faults inside a named
// instance emit instance-scoped messages and exact `set`/`delete network
// instance <name> isis ...` fixes while preserving default-instance diagnostics
// verbatim.
//
// VALIDATES: spec-vrf-4g Phase 4 doctor check requirement.
// PREVENTS: broken named-instance IS-IS blocks slipping past `ze doctor` or
// emitting fixes pointing at top-level `isis`.
func TestISISInstanceDoctorConfigSanity(t *testing.T) {
	t.Run("clean named instance emits no diagnostic", func(t *testing.T) {
		tree := treeFrom(t, `
network {
	instance red {
		table 1001
		isis {
			net 49.0001.0000.0000.0001.00
		}
	}
}
`)
		diags := checkISISConfigSanity(diagnostic.DoctorCheckContext{Tree: tree})
		assert.Empty(t, diags)
	})

	t.Run("missing net in named instance", func(t *testing.T) {
		tree := treeFrom(t, `
network {
	instance red {
		table 1001
		isis {
			level l2
		}
	}
}
`)
		diags := checkISISConfigSanity(diagnostic.DoctorCheckContext{Tree: tree})
		require.Len(t, diags, 1)
		assert.Equal(t, codeNETMissing, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "network instance red isis")
		assert.Equal(t, "set network instance red isis net 49.0001.0000.0000.0001.00", diags[0].Fix)
	})

	t.Run("system-id mismatch in named instance", func(t *testing.T) {
		tree := treeFrom(t, `
network {
	instance red {
		table 1001
		isis {
			net 49.0001.0000.0000.0001.00
			system-id 0000.0000.0002
		}
	}
}
`)
		diags := checkISISConfigSanity(diagnostic.DoctorCheckContext{Tree: tree})
		require.Len(t, diags, 1)
		assert.Equal(t, codeSystemIDMismatch, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "network instance red isis")
		assert.Equal(t, "delete network instance red isis system-id", diags[0].Fix)
	})

	t.Run("interface level mismatch in named instance", func(t *testing.T) {
		tree := treeFrom(t, `
network {
	instance red {
		table 1001
		isis {
			net 49.0001.0000.0000.0001.00
			level l1
			interfaces {
				interface eth1 {
					level l2
				}
			}
		}
	}
}
`)
		diags := checkISISConfigSanity(diagnostic.DoctorCheckContext{Tree: tree})
		require.Len(t, diags, 1)
		assert.Equal(t, codeInterfaceLevelMismatch, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "network instance red isis interfaces interface eth1")
		assert.Equal(t, "set network instance red isis interfaces interface eth1 level l1-l2", diags[0].Fix)
	})

	t.Run("key-chain fault in named instance", func(t *testing.T) {
		tree := treeFrom(t, `
network {
	instance red {
		table 1001
		isis {
			net 49.0001.0000.0000.0001.00
			level l2
			level-2 {
				key-chain expired-chain
			}
			key-chains expired-chain {
				key 1 {
					algorithm hmac-sha-256
					secret topsecret
					send-lifetime {
						start 2020-01-01T00:00:00Z
						end 2020-01-02T00:00:00Z
					}
					accept-lifetime {
						start 2020-01-01T00:00:00Z
						end 2020-01-02T00:00:00Z
					}
				}
			}
		}
	}
}
`)
		diags := checkISISConfigSanity(diagnostic.DoctorCheckContext{Tree: tree})
		require.Len(t, diags, 2, "expired send and accept windows must both warn")
		for _, d := range diags {
			assert.Equal(t, codeNoUsableKey, d.Code)
			assert.Equal(t, diagnostic.SeverityWarning, d.Severity)
			assert.Contains(t, d.Message, "network instance red isis key-chains expired-chain")
			assert.Contains(t, d.Fix, "delete network instance red isis key-chains expired-chain key 1 ")
		}
	})

	t.Run("default and named instances reported together preserving default verbatim", func(t *testing.T) {
		tree := treeFrom(t, `
isis {
	level l2
}
network {
	instance red {
		table 1001
		isis {
			level l2
		}
	}
}
`)
		diags := checkISISConfigSanity(diagnostic.DoctorCheckContext{Tree: tree})
		require.Len(t, diags, 2)
		assert.Equal(t, "IS-IS is configured but no net is set; add at least one net (e.g. 49.0001.0000.0000.0001.00)", diags[0].Message)
		assert.Contains(t, diags[1].Message, "network instance red isis")
		assert.Equal(t, "set network instance red isis net 49.0001.0000.0000.0001.00", diags[1].Fix)
	})
}
