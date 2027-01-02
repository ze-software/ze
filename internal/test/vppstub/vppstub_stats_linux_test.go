//go:build linux

// Design: docs/functional-tests.md -- Linux round-trip proof for the VPP v2 memfd statseg stub.
// Related: cmd_vpp_stub_stats_linux.go -- VPP v2 memfd statseg server under test.

package vppstub

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go.fd.io/govpp/adapter/statsclient"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/core"
)

func sumUint64s(vals []uint64) uint64 {
	var total uint64
	for _, v := range vals {
		total += v
	}
	return total
}

func findErrorCounterSum(t *testing.T, stats *api.ErrorStats, name string) uint64 {
	t.Helper()
	for _, entry := range stats.Errors {
		if entry.CounterName == name {
			return sumUint64s(entry.Values)
		}
	}
	t.Fatalf("error counter %q not found in %+v", name, stats.Errors)
	return 0
}

func assertHealthyNonErrorGroups(t *testing.T, conn *core.StatsConnection, ifaceStats *api.InterfaceStats, sysStats *api.SystemStats, bufStats *api.BufferStats, memStats *api.MemoryStats) {
	t.Helper()
	if err := conn.GetInterfaceStats(ifaceStats); err != nil {
		t.Fatalf("GetInterfaceStats failed while another group faulted: %v", err)
	}
	if err := conn.GetSystemStats(sysStats); err != nil {
		t.Fatalf("GetSystemStats failed while another group faulted: %v", err)
	}
	if err := conn.GetBufferStats(bufStats); err != nil {
		t.Fatalf("GetBufferStats failed while another group faulted: %v", err)
	}
	if err := conn.GetMemoryStats(memStats); err != nil {
		t.Fatalf("GetMemoryStats failed while another group faulted: %v", err)
	}
}

// VALIDATES: --stats-traffic-file adds its octets to those that eth0 received, and to
// no other count, for a reader that is connected already.
// PREVENTS: a functional test that waits for traffic VPP never counts.
// MUTATION: leave syncTrafficLocked out of syncState, and eth0 keeps 96000 octets.
func TestVPPStubStatsegTraffic(t *testing.T) {
	dir := t.TempDir()
	traffic := filepath.Join(dir, "traffic")
	cfg := &vppStubStatsConfig{socketPath: filepath.Join(dir, "stats.sock"), trafficFile: traffic}
	if err := cfg.validate(); err != nil {
		t.Fatalf("validate stats config: %v", err)
	}
	srv, err := newVPPStubStatsServer(t.Context(), cfg, false)
	if err != nil {
		t.Fatalf("start stub stats server: %v", err)
	}
	defer srv.Close() //nolint:errcheck // test cleanup
	conn, err := core.ConnectStats(statsclient.NewStatsClient(cfg.socketPath, statsclient.SetSocketRetryTimeout(2*time.Second)))
	if err != nil {
		t.Fatalf("ConnectStats: %v", err)
	}
	defer conn.Disconnect()

	var before, after api.InterfaceStats
	if err := conn.GetInterfaceStats(&before); err != nil {
		t.Fatalf("GetInterfaceStats: %v", err)
	}
	if got := before.Interfaces[1].Rx.Bytes; got != 96000 {
		t.Fatalf("eth0 received %d octets before the file exists, want 96000", got)
	}
	// Another name first: the watcher of the stub could read a file that is half written.
	if err := os.WriteFile(traffic+".new", []byte("1500\n"), 0o600); err != nil {
		t.Fatalf("write traffic file: %v", err)
	}
	if err := os.Rename(traffic+".new", traffic); err != nil {
		t.Fatalf("rename traffic file: %v", err)
	}
	if err := srv.syncState(); err != nil {
		t.Fatalf("syncState: %v", err)
	}
	if err := conn.GetInterfaceStats(&after); err != nil {
		t.Fatalf("GetInterfaceStats after the traffic: %v", err)
	}
	want := before.Interfaces[1]
	want.Rx.Bytes += 1500
	if after.Interfaces[1] != want {
		t.Errorf("eth0 = %+v, want %+v", after.Interfaces[1], want)
	}
	if after.Interfaces[0] != before.Interfaces[0] {
		t.Errorf("local0 went from %+v to %+v", before.Interfaces[0], after.Interfaces[0])
	}
	if err := (&vppStubStatsConfig{trafficFile: traffic}).validate(); err == nil {
		t.Error("--stats-traffic-file was accepted without --stats-socket")
	}
}

// VALIDATES: spec-vpp-telemetry-stat-groups Phase 3a -- VPP stub --stats-socket
// serves a real VPP v2 memfd statseg over Unix SOCK_SEQPACKET + SCM_RIGHTS
// readable by patched GoVPP across all 7 groups, advances /err/* via UpdateDir
// symlinks when --stats-error-bump-file is triggered (AC-6), isolates
// --inject stats:<group>:fail:while=<path> faults to only the targeted group
// with clean recovery, and toggles /sys/node/ via --stats-per-node-counters.
// PREVENTS: a stub statseg with stale v1 layout, missing GAUGE(9) or symlink
// entries, broken UpdateDir refresh, or cross-group fault contamination.
func TestVPPStubStatsegRoundTrip(t *testing.T) {
	dir := t.TempDir()
	statsSock := filepath.Join(dir, "stats.sock")
	bumpFile := filepath.Join(dir, "err-bump")
	errFaultFile := filepath.Join(dir, "fail-errors")
	bufFaultFile := filepath.Join(dir, "fail-buffer-pools")

	ctx := t.Context()

	cfg := &vppStubStatsConfig{
		socketPath:      statsSock,
		perNodeCounters: false,
		errorBumpFile:   bumpFile,
		faults: vppStubStatsFaults{
			vppStubStatsGroupErrors:      errFaultFile,
			vppStubStatsGroupBufferPools: bufFaultFile,
		},
	}
	if err := cfg.validate(); err != nil {
		t.Fatalf("validate stats config: %v", err)
	}

	srv, err := newVPPStubStatsServer(ctx, cfg, false)
	if err != nil {
		t.Fatalf("start stub stats server: %v", err)
	}
	defer srv.Close() //nolint:errcheck // test cleanup

	sc := statsclient.NewStatsClient(statsSock, statsclient.SetSocketRetryTimeout(2*time.Second))
	conn, err := core.ConnectStats(sc)
	if err != nil {
		t.Fatalf("ConnectStats: %v", err)
	}
	defer conn.Disconnect()

	// 1. Poll 1: verify exact non-zero values for all default groups and empty
	// nodes when --stats-per-node-counters is false.
	var ifaceStats api.InterfaceStats
	if err := conn.GetInterfaceStats(&ifaceStats); err != nil {
		t.Fatalf("poll 1 GetInterfaceStats: %v", err)
	}
	if len(ifaceStats.Interfaces) != 2 {
		t.Fatalf("poll 1 interface count = %d, want 2", len(ifaceStats.Interfaces))
	}
	if ifaceStats.Interfaces[0].InterfaceName != vppStubIfaceLocal0 || ifaceStats.Interfaces[0].Rx.Packets != 15 || ifaceStats.Interfaces[0].Rx.Bytes != 960 {
		t.Fatalf("poll 1 local0 = %+v, want rx 15/960", ifaceStats.Interfaces[0])
	}
	if ifaceStats.Interfaces[1].InterfaceName != vppStubIfaceEth0 || ifaceStats.Interfaces[1].Rx.Packets != 150 || ifaceStats.Interfaces[1].Tx.Packets != 120 || ifaceStats.Interfaces[1].Drops != 5 || ifaceStats.Interfaces[1].RxErrors != 3 || ifaceStats.Interfaces[1].TxErrors != 2 {
		t.Fatalf("poll 1 eth0 = %+v, want rx 150 tx 120 drops 5 rxErr 3 txErr 2", ifaceStats.Interfaces[1])
	}

	var sysStats api.SystemStats
	if err := conn.GetSystemStats(&sysStats); err != nil {
		t.Fatalf("poll 1 GetSystemStats: %v", err)
	}
	if sysStats.VectorRate != 42 || sysStats.InputRate != 1000 || sysStats.NumWorkerThreads != 1 {
		t.Fatalf("poll 1 sysStats = %+v, want vector_rate=42 input_rate=1000 workers=1", sysStats)
	}
	if !slices.Equal(sysStats.VectorRatePerWorker, []uint64{12, 34}) {
		t.Fatalf("poll 1 VectorRatePerWorker = %v, want [12 34]", sysStats.VectorRatePerWorker)
	}

	var errStats api.ErrorStats
	if err := conn.GetErrorStats(&errStats); err != nil {
		t.Fatalf("poll 1 GetErrorStats: %v", err)
	}
	wantInitialTTL := vppStubErrTTLThread0 + vppStubErrTTLThread1
	wantInitialMAC := vppStubErrMACThread0 + vppStubErrMACThread1
	if got := findErrorCounterSum(t, &errStats, vppStubErrTTLName); got != wantInitialTTL {
		t.Fatalf("poll 1 %s sum = %d, want %d", vppStubErrTTLName, got, wantInitialTTL)
	}
	if got := findErrorCounterSum(t, &errStats, vppStubErrMACName); got != wantInitialMAC {
		t.Fatalf("poll 1 %s sum = %d, want %d", vppStubErrMACName, got, wantInitialMAC)
	}

	var bufStats api.BufferStats
	if err := conn.GetBufferStats(&bufStats); err != nil {
		t.Fatalf("poll 1 GetBufferStats: %v", err)
	}
	if len(bufStats.Buffer) != 1 {
		t.Fatalf("poll 1 buffer pool count = %d, want 1 (%+v)", len(bufStats.Buffer), bufStats.Buffer)
	}
	pool := bufStats.Buffer[vppStubPoolDefault]
	if pool.Cached != 256 || pool.Used != 1024 || pool.Available != 15104 {
		t.Fatalf("poll 1 buffer pool default = %+v, want cached=256 used=1024 available=15104", pool)
	}

	var memStats api.MemoryStats
	if err := conn.GetMemoryStats(&memStats); err != nil {
		t.Fatalf("poll 1 GetMemoryStats: %v", err)
	}
	if memStats.Main[0].Total != 67108864 || memStats.Main[0].Used != 16777216 || memStats.Main[0].Free != 50331648 {
		t.Fatalf("poll 1 main heap = %+v, want 67108864/16777216/50331648", memStats.Main[0])
	}
	if memStats.Stat[0].Total != 33554432 || memStats.Stat[0].Used != 4194304 || memStats.Stat[0].Free != 29360128 {
		t.Fatalf("poll 1 stat segment heap = %+v, want 33554432/4194304/29360128", memStats.Stat[0])
	}

	var nodeStats api.NodeStats
	if err := conn.GetNodeStats(&nodeStats); err != nil {
		t.Fatalf("poll 1 GetNodeStats (per-node-counters=false): %v", err)
	}
	if len(nodeStats.Nodes) != 0 {
		t.Fatalf("poll 1 node count = %d, want 0 when per-node-counters=false", len(nodeStats.Nodes))
	}

	// 2. Poll 2 on the SAME StatsConnection: trigger error bump file and prove
	// UpdateDir refreshes symlinked /err/* counters to N2 without epoch bump.
	if err := os.WriteFile(bumpFile, []byte("25\n"), 0o600); err != nil {
		t.Fatalf("write error bump file: %v", err)
	}
	if err := srv.syncState(); err != nil {
		t.Fatalf("syncState after bump: %v", err)
	}
	if err := conn.GetErrorStats(&errStats); err != nil {
		t.Fatalf("poll 2 GetErrorStats: %v", err)
	}
	if got := findErrorCounterSum(t, &errStats, vppStubErrTTLName); got != wantInitialTTL+25 {
		t.Fatalf("poll 2 %s sum = %d, want %d", vppStubErrTTLName, got, wantInitialTTL+25)
	}
	if got := findErrorCounterSum(t, &errStats, vppStubErrMACName); got != wantInitialMAC+25 {
		t.Fatalf("poll 2 %s sum = %d, want %d", vppStubErrMACName, got, wantInitialMAC+25)
	}

	// 3a. Fault injection for errors: ONLY GetErrorStats fails while all other
	// groups keep succeeding; removing the file restores GetErrorStats.
	if err := os.WriteFile(errFaultFile, nil, 0o600); err != nil {
		t.Fatalf("write error fault file: %v", err)
	}
	if err := srv.syncState(); err != nil {
		t.Fatalf("syncState with error fault: %v", err)
	}
	if err := conn.GetErrorStats(&errStats); err == nil {
		t.Fatal("GetErrorStats succeeded while errors fault file existed, want error")
	}
	assertHealthyNonErrorGroups(t, conn, &ifaceStats, &sysStats, &bufStats, &memStats)

	if err := os.Remove(errFaultFile); err != nil {
		t.Fatalf("remove error fault file: %v", err)
	}
	if err := srv.syncState(); err != nil {
		t.Fatalf("syncState after removing error fault: %v", err)
	}
	if err := conn.GetErrorStats(&errStats); err != nil {
		t.Fatalf("GetErrorStats failed after fault cleared: %v", err)
	}
	if got := findErrorCounterSum(t, &errStats, vppStubErrTTLName); got != wantInitialTTL+25 {
		t.Fatalf("recovered %s sum = %d, want %d", vppStubErrTTLName, got, wantInitialTTL+25)
	}
	assertHealthyNonErrorGroups(t, conn, &ifaceStats, &sysStats, &bufStats, &memStats)

	// 3b. Fault injection for buffer-pools: ONLY GetBufferStats fails while
	// GetErrorStats and every other group keep succeeding, then recovers.
	if err := os.WriteFile(bufFaultFile, nil, 0o600); err != nil {
		t.Fatalf("write buffer-pools fault file: %v", err)
	}
	if err := srv.syncState(); err != nil {
		t.Fatalf("syncState with buffer-pools fault: %v", err)
	}
	if err := conn.GetBufferStats(&bufStats); err == nil {
		t.Fatal("GetBufferStats succeeded while buffer-pools fault file existed, want error")
	}
	if err := conn.GetErrorStats(&errStats); err != nil {
		t.Fatalf("GetErrorStats failed while buffer-pools faulted: %v", err)
	}
	if err := conn.GetInterfaceStats(&ifaceStats); err != nil {
		t.Fatalf("GetInterfaceStats failed while buffer-pools faulted: %v", err)
	}
	if err := conn.GetSystemStats(&sysStats); err != nil {
		t.Fatalf("GetSystemStats failed while buffer-pools faulted: %v", err)
	}
	if err := conn.GetMemoryStats(&memStats); err != nil {
		t.Fatalf("GetMemoryStats failed while buffer-pools faulted: %v", err)
	}

	if err := os.Remove(bufFaultFile); err != nil {
		t.Fatalf("remove buffer-pools fault file: %v", err)
	}
	if err := srv.syncState(); err != nil {
		t.Fatalf("syncState after removing buffer-pools fault: %v", err)
	}
	if err := conn.GetBufferStats(&bufStats); err != nil {
		t.Fatalf("GetBufferStats failed after fault cleared: %v", err)
	}
	pool = bufStats.Buffer[vppStubPoolDefault]
	if pool.Cached != 256 || pool.Used != 1024 || pool.Available != 15104 {
		t.Fatalf("recovered buffer pool default = %+v, want 256/1024/15104", pool)
	}

	// 4. Starting with --stats-per-node-counters populates non-zero GetNodeStats.
	nodeSock := filepath.Join(dir, "stats-nodes.sock")
	nodeSrv, err := newVPPStubStatsServer(ctx, &vppStubStatsConfig{
		socketPath:      nodeSock,
		perNodeCounters: true,
	}, false)
	if err != nil {
		t.Fatalf("start per-node-counters stats server: %v", err)
	}
	defer nodeSrv.Close() //nolint:errcheck // test cleanup

	nodeSC := statsclient.NewStatsClient(nodeSock, statsclient.SetSocketRetryTimeout(2*time.Second))
	nodeConn, err := core.ConnectStats(nodeSC)
	if err != nil {
		t.Fatalf("ConnectStats (per-node-counters=true): %v", err)
	}
	defer nodeConn.Disconnect()

	var populatedNodes api.NodeStats
	if err := nodeConn.GetNodeStats(&populatedNodes); err != nil {
		t.Fatalf("GetNodeStats (per-node-counters=true): %v", err)
	}
	if len(populatedNodes.Nodes) != 2 {
		t.Fatalf("node count = %d, want 2", len(populatedNodes.Nodes))
	}
	if populatedNodes.Nodes[0].NodeName != vppStubNodeIP4Input || populatedNodes.Nodes[0].Clocks != 9000 || populatedNodes.Nodes[0].Vectors != 300 || populatedNodes.Nodes[0].Calls != 75 {
		t.Fatalf("node 0 = %+v, want ip4-input clocks=9000 vectors=300 calls=75", populatedNodes.Nodes[0])
	}
	if populatedNodes.Nodes[1].NodeName != vppStubNodeEthInput || populatedNodes.Nodes[1].Clocks != 5000 || populatedNodes.Nodes[1].Vectors != 200 || populatedNodes.Nodes[1].Calls != 60 {
		t.Fatalf("node 1 = %+v, want ethernet-input clocks=5000 vectors=200 calls=60", populatedNodes.Nodes[1])
	}
}
