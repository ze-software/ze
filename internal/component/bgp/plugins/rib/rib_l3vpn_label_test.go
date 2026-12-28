// VALIDATES: l3vpnLabelAllocator allocates distinct per-(VRF, AF) MPLS OpPop
// labels (0.0.0.0/0 and ::/0), retries on EEXIST collisions, fails closed and
// raises/clears doctor-bgp-l3vpn-label with an explicit Fix on exhaustion or
// missing writer, answers (mpls-fib, replay-request) via ApplyMPLSReplayEntries,
// releases VRF labels and RemoveMPLSLabelSource on teardown, updates Prometheus
// metrics, never holds allocator locks across RPC calls, and enforces label
// boundaries (0, 15, 1048575, 1048576).
// PREVENTS: dual-stack VRFs sharing one label on VPP DEAG, advertising VPN
// routes when MPLS label installation failed, deadlocking during RPCs, or
// silently leaving stale doctor findings or labels after recovery/teardown.

package rib

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type fakeL3VPNMPLSClient struct {
	mu           sync.Mutex
	occupied     map[uint32]error
	applyErr     error
	replayErr    error
	removeSrcErr error

	applied     []rpc.MPLSFIBEntry
	removed     []rpc.MPLSFIBEntry
	replayed    []rpc.MPLSFIBApplyInput
	removedSrcs []uint16

	onRPC func()
}

func (c *fakeL3VPNMPLSClient) ApplyMPLSEntries(_ context.Context, entries []rpc.MPLSFIBEntry) (uint32, error) {
	if c.onRPC != nil {
		c.onRPC()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.applyErr != nil {
		return 0, c.applyErr
	}
	for _, e := range entries {
		if err := e.Validate(); err != nil {
			return 0, err
		}
		if e.Action == rpc.MPLSFIBActionAdd {
			if colErr, hit := c.occupied[e.InLabel]; hit {
				return 0, colErr
			}
			c.applied = append(c.applied, e)
			continue
		}
		if e.Action == rpc.MPLSFIBActionRemove {
			c.removed = append(c.removed, e)
		}
	}
	return uint32(len(entries)), nil
}

func (c *fakeL3VPNMPLSClient) ApplyMPLSReplayEntries(_ context.Context, token uint64, entries []rpc.MPLSFIBEntry) (uint32, error) {
	if c.onRPC != nil {
		c.onRPC()
	}
	if token == 0 {
		return 0, errors.New("mpls-fib-apply: replay requires a nonzero replay-token")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.replayErr != nil {
		return 0, c.replayErr
	}
	c.replayed = append(c.replayed, rpc.MPLSFIBApplyInput{
		ReplayToken: token,
		Entries:     append([]rpc.MPLSFIBEntry(nil), entries...),
	})
	return uint32(len(entries)), nil
}

func (c *fakeL3VPNMPLSClient) RemoveMPLSLabelSource(_ context.Context, source uint16) error {
	if c.onRPC != nil {
		c.onRPC()
	}
	if source == 0 {
		return errors.New("mpls-fib-apply: remove-label-source requires a nonzero source")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.removeSrcErr != nil {
		return c.removeSrcErr
	}
	c.removedSrcs = append(c.removedSrcs, source)
	return nil
}

func TestL3VPNLabelAllocatorCollisionAndReplay(t *testing.T) {
	oldMetrics := l3vpnMetricsPtr.Load()
	defer l3vpnMetricsPtr.Store(oldMetrics)
	reg := metrics.NewPrometheusRegistry()
	SetL3VPNMetricsRegistry(reg)

	// 1. Verify register.go declarations and doctor metadata.
	assert.Contains(t, ribBusSends(), rpc.MessageSendDecl{Message: mplsfib.Namespace + ":" + mplsfib.EventEntry})
	assert.Contains(t, ribBusReceives(), rpc.MessageReceiveDecl{Message: mplsfib.Namespace + ":" + mplsfib.EventReplayRequest})
	require.NotNil(t, diagnostic.Lookup(codeDoctorBGPL3VPNLabel))
	assert.Equal(t, rpc.DoctorPhaseRuntime, l3vpnLabelDoctorCheckDecl().Phase)
	assert.Equal(t, []string{codeDoctorBGPL3VPNLabel}, l3vpnLabelDoctorCheckDecl().Codes)

	t.Run("distinct_per_vrf_af_collision_skip_replay_teardown_and_lock_freedom", func(t *testing.T) {
		client := &fakeL3VPNMPLSClient{
			occupied: map[uint32]error{
				// In-process wrapped unix.EEXIST on 100001 and JSON-serialized error on 100002.
				100001: fmt.Errorf("mpls-fib: in-label 100001 belongs to LDP: %w", unix.EEXIST),
				100002: errors.New("rpc error: mpls-fib: in-label 100002: file exists"),
			},
		}
		alloc := newL3VPNLabelAllocator(client)

		// Attach issuequeue to verify raise/clear lifecycle.
		pub := &recordingIssuePublisher{}
		q := issuequeue.Start(pub)
		t.Cleanup(q.Stop)
		alloc.SetIssues(q)

		// Lock-freedom proof: read allocator state synchronously from inside RPC callback.
		client.onRPC = func() {
			_, _ = alloc.LabelsForTable(1001)
			_ = alloc.DoctorStatus()
		}

		ctx := t.Context()

		// VRF table 1001 gets 100000 (IPv4) and skips 100001, 100002 -> gets 100003 (IPv6).
		labels1001, err := alloc.EnsureVRFLabels(ctx, 1001)
		require.NoError(t, err)
		assert.Equal(t, uint32(100000), labels1001.IPv4)
		assert.Equal(t, uint32(100003), labels1001.IPv6)
		assert.NotEqual(t, labels1001.IPv4, labels1001.IPv6)

		got1001, ok := alloc.LabelsForTable(1001)
		require.True(t, ok)
		assert.Equal(t, labels1001, got1001)

		// Verify wire entry fields for IPv4 (0.0.0.0/0) and IPv6 (::/0).
		client.mu.Lock()
		require.Len(t, client.applied, 2)
		assert.Equal(t, rpc.MPLSFIBEntry{
			Action:  rpc.MPLSFIBActionAdd,
			Op:      rpc.MPLSFIBOpPop,
			InLabel: 100000,
			FEC:     "0.0.0.0/0",
			TableID: 1001,
			Source:  mplsfib.SourceL3VPN,
		}, client.applied[0])
		assert.Equal(t, rpc.MPLSFIBEntry{
			Action:  rpc.MPLSFIBActionAdd,
			Op:      rpc.MPLSFIBOpPop,
			InLabel: 100003,
			FEC:     "::/0",
			TableID: 1001,
			Source:  mplsfib.SourceL3VPN,
		}, client.applied[1])
		client.mu.Unlock()

		// VRF table 1002 gets distinct labels 100004 and 100005.
		labels1002, err := alloc.EnsureVRFLabels(ctx, 1002)
		require.NoError(t, err)
		assert.Equal(t, uint32(100004), labels1002.IPv4)
		assert.Equal(t, uint32(100005), labels1002.IPv6)

		// Idempotent re-ensure makes no redundant allocations.
		again1001, err := alloc.EnsureVRFLabels(ctx, 1001)
		require.NoError(t, err)
		assert.Equal(t, labels1001, again1001)

		// Zero/nil replay token ignored.
		require.NoError(t, alloc.HandleReplayRequest(ctx, nil))
		require.NoError(t, alloc.HandleReplayRequest(ctx, &replay.Request{ReplayID: 0}))

		// Valid (mpls-fib, replay-request) with token re-applies all 4 labels via ApplyMPLSReplayEntries.
		require.NoError(t, alloc.HandleReplayRequest(ctx, &replay.Request{ReplayID: 88}))
		client.mu.Lock()
		require.Len(t, client.replayed, 1)
		assert.Equal(t, uint64(88), client.replayed[0].ReplayToken)
		require.Len(t, client.replayed[0].Entries, 4)
		assert.Equal(t, uint32(1001), client.replayed[0].Entries[0].TableID)
		assert.Equal(t, "0.0.0.0/0", client.replayed[0].Entries[0].FEC)
		assert.Equal(t, uint32(1001), client.replayed[0].Entries[1].TableID)
		assert.Equal(t, "::/0", client.replayed[0].Entries[1].FEC)
		assert.Equal(t, uint32(1002), client.replayed[0].Entries[2].TableID)
		assert.Equal(t, uint32(1002), client.replayed[0].Entries[3].TableID)
		client.mu.Unlock()

		// Check Prometheus metrics.
		scraped := scrapeRIBMetrics(t, reg)
		assert.Contains(t, scraped, "ze_rib_l3vpn_labels_active 4")
		assert.Contains(t, scraped, "ze_rib_l3vpn_label_collisions_total 2")

		// Teardown of table 1001 releases its 2 labels and preserves 1002.
		require.NoError(t, alloc.ReleaseVRFLabels(ctx, 1001))
		_, ok = alloc.LabelsForTable(1001)
		assert.False(t, ok)
		_, ok = alloc.LabelsForTable(1002)
		assert.True(t, ok)

		scraped = scrapeRIBMetrics(t, reg)
		assert.Contains(t, scraped, "ze_rib_l3vpn_labels_active 2")

		// Full teardown calls RemoveMPLSLabelSource(SourceL3VPN).
		require.NoError(t, alloc.ReleaseAllLabels(ctx))
		_, ok = alloc.LabelsForTable(1002)
		assert.False(t, ok)
		client.mu.Lock()
		assert.Equal(t, []uint16{mplsfib.SourceL3VPN}, client.removedSrcs)
		client.mu.Unlock()

		scraped = scrapeRIBMetrics(t, reg)
		assert.Contains(t, scraped, "ze_rib_l3vpn_labels_active 0")
	})

	t.Run("no_writer_and_exhaustion_fail_closed_with_doctor_and_recover", func(t *testing.T) {
		// No-writer failure raises doctor-bgp-l3vpn-label with concrete Fix, then clears on recovery.
		client := &fakeL3VPNMPLSClient{
			applyErr: errors.New("mpls-fib: no native forwarding owner acknowledged the batch"),
		}
		alloc := newL3VPNLabelAllocator(client)
		pub := &recordingIssuePublisher{}
		q := issuequeue.Start(pub)
		t.Cleanup(q.Stop)
		alloc.SetIssues(q)

		ctx := t.Context()
		_, err := alloc.EnsureVRFLabels(ctx, 1001)
		require.Error(t, err)
		_, ok := alloc.LabelsForTable(1001)
		assert.False(t, ok, "failed install must fail closed and leave no active labels")

		findings := alloc.DoctorStatus()
		require.Len(t, findings, 1)
		assert.Equal(t, codeDoctorBGPL3VPNLabel, findings[0].Code)
		assert.Equal(t, doctorSeverityError, findings[0].Severity)
		assert.NotEmpty(t, findings[0].Fix)
		assert.Contains(t, findings[0].Message, "1001")

		q.Flush()
		raised := pub.issues()
		require.NotEmpty(t, raised)
		assert.Equal(t, codeDoctorBGPL3VPNLabel, raised[0].Code)
		assert.NotEmpty(t, raised[0].Fix)

		// Recovery clears doctor finding and raises clear on issuequeue.
		client.mu.Lock()
		client.applyErr = nil
		client.mu.Unlock()
		labels, err := alloc.EnsureVRFLabels(ctx, 1001)
		require.NoError(t, err)
		assert.Equal(t, uint32(100000), labels.IPv4)
		assert.Equal(t, uint32(100001), labels.IPv6)
		assert.Empty(t, alloc.DoctorStatus())

		q.Flush()
		pub.mu.Lock()
		cleared := append([]struct{ code, subject string }(nil), pub.cleared...)
		pub.mu.Unlock()
		require.NotEmpty(t, cleared)
		assert.Equal(t, codeDoctorBGPL3VPNLabel, cleared[0].code)

		// Retry exhaustion on EEXIST fails closed and rolls back newly allocated IPv4 if IPv6 fails.
		exhaustClient := &fakeL3VPNMPLSClient{
			occupied: map[uint32]error{
				100001: unix.EEXIST,
				100002: unix.EEXIST,
				100003: unix.EEXIST,
			},
		}
		exhaustAlloc := newL3VPNLabelAllocatorRange(exhaustClient, 100000, 100010, 2)
		_, err = exhaustAlloc.EnsureVRFLabels(ctx, 1003)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exhausted")
		_, ok = exhaustAlloc.LabelsForTable(1003)
		assert.False(t, ok, "IPv4 label must roll back when IPv6 exhausts retries")
		exhaustClient.mu.Lock()
		require.Len(t, exhaustClient.removed, 1, "rollback must remove newly installed IPv4 label")
		assert.Equal(t, uint32(100000), exhaustClient.removed[0].InLabel)
		exhaustClient.mu.Unlock()

		exhaustFindings := exhaustAlloc.DoctorStatus()
		require.Len(t, exhaustFindings, 1)
		assert.Equal(t, codeDoctorBGPL3VPNLabel, exhaustFindings[0].Code)
		assert.NotEmpty(t, exhaustFindings[0].Fix)

		// Full label-space exhaustion fails closed with doctor finding.
		tinyClient := &fakeL3VPNMPLSClient{}
		tinyAlloc := newL3VPNLabelAllocatorRange(tinyClient, 100000, 100001, 4)
		_, err = tinyAlloc.EnsureVRFLabels(ctx, 1001)
		require.NoError(t, err)
		_, err = tinyAlloc.EnsureVRFLabels(ctx, 1002)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exhausted")
		assert.NotEmpty(t, tinyAlloc.DoctorStatus())

		scraped := scrapeRIBMetrics(t, reg)
		assert.Contains(t, scraped, "ze_rib_l3vpn_apply_errors_total")
	})

	t.Run("boundary_checks", func(t *testing.T) {
		client := &fakeL3VPNMPLSClient{}
		ctx := t.Context()

		// Labels below l3vpnLabelMin (0, 15) are valid 20-bit MPLS RPC boundary values,
		// while default allocator keeps them separate from [100000..1048575].
		for _, lbl := range []uint32{0, 15, mplsfib.MaxLabel} {
			entry := rpc.MPLSFIBEntry{
				Action:  rpc.MPLSFIBActionAdd,
				Op:      rpc.MPLSFIBOpPop,
				InLabel: lbl,
				FEC:     "0.0.0.0/0",
				TableID: 1001,
				Source:  mplsfib.SourceL3VPN,
			}
			require.NoError(t, entry.Validate())
			_, err := client.ApplyMPLSEntries(ctx, []rpc.MPLSFIBEntry{entry})
			require.NoError(t, err)
		}

		// 1048576 (> 20 bits) is invalid at both wire and allocator boundaries.
		over := rpc.MPLSFIBEntry{
			Action:  rpc.MPLSFIBActionAdd,
			Op:      rpc.MPLSFIBOpPop,
			InLabel: mplsfib.MaxLabel + 1,
			FEC:     "0.0.0.0/0",
			TableID: 1001,
			Source:  mplsfib.SourceL3VPN,
		}
		require.Error(t, over.Validate())
		_, err := client.ApplyMPLSEntries(ctx, []rpc.MPLSFIBEntry{over})
		require.Error(t, err)

		// Allocator reaches last valid label 1048575 without error and never emits 1048576.
		topAlloc := newL3VPNLabelAllocatorRange(client, mplsfib.MaxLabel-1, mplsfib.MaxLabel, 4)
		topLabels, err := topAlloc.EnsureVRFLabels(ctx, 1005)
		require.NoError(t, err)
		assert.Equal(t, mplsfib.MaxLabel-1, topLabels.IPv4)
		assert.Equal(t, mplsfib.MaxLabel, topLabels.IPv6)

		assert.Panics(t, func() {
			_ = newL3VPNLabelAllocatorRange(client, 100000, mplsfib.MaxLabel+1, 4)
		})
	})

	t.Run("config_doctor_check_fib_dummy", func(t *testing.T) {
		tree := config.NewTree()
		inst := config.NewTree()
		inst.Set("table", "1001")
		inst.Set("route-distinguisher", "65000:10")
		rt := inst.GetOrCreateContainer("route-target")
		rt.SetSlice("export", []string{"65000:10"})
		tree.GetOrCreateContainer("network").AddListEntry("instance", "red", inst)
		tree.GetOrCreateContainer("fib").GetOrCreateContainer("dummy")

		findings := checkL3VPNLabelWriter(registry.DoctorCheckContext{Tree: tree})
		require.Len(t, findings, 1)
		assert.Equal(t, codeDoctorBGPL3VPNLabel, findings[0].Code)
		assert.Equal(t, doctorSeverityError, findings[0].Severity)
		assert.Equal(t, l3vpnLabelDummyFix, findings[0].Fix)
		assert.Contains(t, findings[0].Message, "red")

		// DaemonConfig=true defers to runtime doctor check.
		assert.Empty(t, checkL3VPNLabelWriter(registry.DoctorCheckContext{Tree: tree, DaemonConfig: true}))
	})
}
