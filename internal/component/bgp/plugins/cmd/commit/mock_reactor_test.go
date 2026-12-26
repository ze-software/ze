package commit

import (
	"context"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/pkg/plugin/rpc"

	"github.com/ze-software/ze/internal/component/bgp/rib"
	"github.com/ze-software/ze/internal/component/bgp/transaction"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// requireBGPReactor type-asserts at RUNTIME, so a mock that drifts out of
// bgptypes.BGPReactor still COMPILES and every handler under test silently takes
// the refusal of pluginserver.RequireBGPAs instead. This line makes that drift a
// build failure. It was added when the send permission put a process name on
// eight of the interface's methods and seven mocks went stale in silence.
var _ bgptypes.BGPReactor = (*mockReactor)(nil)

// mockReactor implements plugin.ReactorLifecycle and bgptypes.BGPReactor
// with only the methods needed by commit handler tests.
type mockReactor struct {
	// commitResult, when set, holds in Peers the rows reportingReactor puts in the
	// report of a commit. A test that renders a per-peer outcome states that outcome
	// here rather than trying to provoke it through a reactor this package does not
	// hold.
	commitResult *bgptypes.TransactionResult
}

// --- ReactorIntrospector ---

func (m *mockReactor) Peers() []plugin.PeerInfo { return nil }

func (m *mockReactor) UpdateDelayStatus() plugin.UpdateDelayStatus { return plugin.UpdateDelayStatus{} }

func (m *mockReactor) Stats() plugin.ReactorStats { return plugin.ReactorStats{} }

// --- ReactorPeerController ---

func (m *mockReactor) Stop()                                                         {}
func (m *mockReactor) DisablePeer(netip.Addr, string) error                          { return nil }
func (m *mockReactor) EnablePeer(netip.Addr) error                                   { return nil }
func (m *mockReactor) TeardownPeer(_ netip.Addr, _, _ uint8, _ []byte) error         { return nil }
func (m *mockReactor) PausePeer(_ context.Context, _ netip.Addr, _, _ uint64) error  { return nil }
func (m *mockReactor) ResumePeer(_ context.Context, _ netip.Addr, _, _ uint64) error { return nil }
func (m *mockReactor) FlushForwardPool(_ context.Context) error                      { return nil }
func (m *mockReactor) FlushForwardPoolPeer(_ context.Context, _ string) error        { return nil }
func (m *mockReactor) DrainPeerSync(_ context.Context) error                         { return nil }
func (m *mockReactor) RemovePeer(_ netip.Addr) error                                 { return nil }
func (m *mockReactor) AddDynamicPeer(_ netip.Addr, _ map[string]any) error           { return nil }

// --- ReactorConfigurator ---

func (m *mockReactor) Reload() error                          { return nil }
func (m *mockReactor) VerifyConfig(_ map[string]any) error    { return nil }
func (m *mockReactor) ApplyConfigDiff(_ map[string]any) error { return nil }
func (m *mockReactor) GetConfigTree() map[string]any          { return nil }

// ReloadRunning answers the running config: the mock keeps no runtime state across a reload.
func (m *mockReactor) ReloadRunning(map[string]any) map[string]any { return m.GetConfigTree() }

// CreatedPeers answers none: the mock creates no peer at runtime.
func (m *mockReactor) CreatedPeers() map[netip.Addr]string { return nil }

// RestoreCreatedPeers marks and rebuilds nothing: the mock creates no peer at
// runtime.
func (m *mockReactor) RestoreCreatedPeers(map[string]any, map[netip.Addr]string) error { return nil }

func (m *mockReactor) SetConfigTree(_ map[string]any) {}

// --- ReactorStartupCoordinator ---

func (m *mockReactor) SignalAPIReady()                    {}
func (m *mockReactor) AddAPIProcessCount(_ int)           {}
func (m *mockReactor) SignalPluginStartupComplete() error { return nil }
func (m *mockReactor) SignalPeerAPIReady(_ context.Context, _ string, _ plugin.Sender, _ uint64) error {
	return nil
}
func (m *mockReactor) SetPeerUpBarrier(_ string, _ int) {}
func (m *mockReactor) SignalPeerUpBarrier(_ string)     {}

// --- ReactorCacheCoordinator ---

func (m *mockReactor) RegisterCacheConsumer(_ string, _ bool) {}
func (m *mockReactor) UnregisterCacheConsumer(_ string)       {}
func (m *mockReactor) ForwardUpdatesDirect(_ []uint64, _ []netip.AddrPort, _ string, _ plugin.Sender) error {
	return nil
}

// RelayStoredRoute satisfies plugin.ReactorRelayCoordinator; this stub relays
// nothing because these tests exercise command dispatch, not the forward rail.
func (m *mockReactor) RelayStoredRoute(_ netip.Addr, _ []rpc.StoredRoute, _ plugin.Sender) error {
	return nil
}
func (m *mockReactor) ReleaseUpdates(_ []uint64, _ string) error { return nil }

// --- BGPReactor: route operations ---

func (m *mockReactor) SelectedPeersCarry(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}

func (m *mockReactor) AnnounceNLRIBatch(_ context.Context, _ *selector.Selector, _ bgptypes.NLRIBatch, _ plugin.Sender) error {
	return nil

}
func (m *mockReactor) AnnounceEOR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}
func (m *mockReactor) AnnounceReplayEOR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}
func (m *mockReactor) WithdrawNLRIBatch(_ context.Context, _ *selector.Selector, _ bgptypes.NLRIBatch, _ plugin.Sender) error {
	return nil

}
func (m *mockReactor) SendBoRR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}
func (m *mockReactor) SendEoRR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}
func (m *mockReactor) SendRefresh(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}
func (m *mockReactor) SoftClearPeer(_ *selector.Selector, _ plugin.Sender) ([]string, error) {
	return nil, nil
}
func (m *mockReactor) SendRawMessage(_ netip.Addr, _ uint8, _ []byte, _ plugin.Sender) error {
	return nil
}
func (m *mockReactor) RIBInRoutes(_ string) []rib.RouteJSON { return nil }
func (m *mockReactor) RIBStats() bgptypes.RIBStatsInfo      { return bgptypes.RIBStatsInfo{} }
func (m *mockReactor) ClearRIBIn() int                      { return 0 }

func (m *mockReactor) SendRoutes(_ *selector.Selector, routes []*rib.Route, withdrawals []nlri.NLRI, sendEOR bool, _ plugin.Sender) (bgptypes.TransactionResult, error) {
	if m.commitResult != nil {
		return *m.commitResult, nil
	}

	// One established peer that took everything the commit queued. The counts
	// are stated on the ROW and the totals summed from it, which is the shape
	// the real SendRoutes answers: a total assigned from a queue length is the
	// defect this mock used to reproduce.
	row := bgptypes.PeerCommitResult{
		Address:         mockCommitPeerAddress,
		State:           "established",
		RoutesAnnounced: len(routes),
		RoutesWithdrawn: len(withdrawals),
		UpdatesSent:     1,
	}
	return bgptypes.TransactionResult{
		RoutesQueued:      len(routes),
		WithdrawalsQueued: len(withdrawals),
		RoutesAnnounced:   row.RoutesAnnounced,
		RoutesWithdrawn:   row.RoutesWithdrawn,
		UpdatesSent:       row.UpdatesSent,
		EORRequested:      sendEOR,
		Peers:             []bgptypes.PeerCommitResult{row},
	}, nil
}

// mockCommitPeerAddress is the one peer every mock commit answers for.
const mockCommitPeerAddress = "10.0.0.2"

// --- BGPReactor: cache operations ---

func (m *mockReactor) ListUpdates() []uint64                  { return nil }
func (m *mockReactor) RetainUpdate(_ uint64) error            { return nil }
func (m *mockReactor) ReleaseUpdate(_ uint64, _ string) error { return nil }
func (m *mockReactor) DeleteUpdate(_ uint64) error            { return nil }
func (m *mockReactor) ForwardUpdate(_ *selector.Selector, _ uint64, _ string, _ plugin.Sender) error {
	return nil
}

// reportingReactor is a mockReactor that states what each peer took, as the
// reactor does. It is a type of its own so that a mock embedding mockReactor
// and overriding its sends does not take these in their place.
type reportingReactor struct{ *mockReactor }

var _ bgptypes.EORReportReactor = (*reportingReactor)(nil)

// peerResults are the rows of commitResult, or one established peer that took
// everything.
func (r *reportingReactor) peerResults(routes int) []bgptypes.PeerCommitResult {
	if r.commitResult != nil {
		return r.commitResult.Peers
	}
	return []bgptypes.PeerCommitResult{{
		Address: mockCommitPeerAddress, State: "established", RoutesWithdrawn: routes, UpdatesSent: 1, EORSent: 1,
	}}
}

func (r *reportingReactor) WithdrawNLRIBatch(_ context.Context, _ *selector.Selector, batch bgptypes.NLRIBatch, _ plugin.Sender) error {
	results := r.peerResults(len(batch.NLRIs))
	for i := range results {
		result := &results[i]
		row := batch.Report.Offer(result.Address, result.Name, result.State, len(batch.NLRIs))
		if slices.Contains(result.Reasons, bgptypes.CommitReasonNotEstablished) {
			row.LoseWithdrawals(batch.NLRIs, bgptypes.CommitReasonNotEstablished)
			continue
		}
		row.Wrote(result.UpdatesSent, 0, result.RoutesWithdrawn)
		row.Sent(len(batch.NLRIs), result.RoutesWithdrawn)
	}
	return nil
}

func (r *reportingReactor) AnnounceEORReport(_ *selector.Selector, afi uint16, safi uint8, _ plugin.Sender, report *bgptypes.PeerReport) error {
	fam := family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}
	results := r.peerResults(0)
	for i := range results {
		result := &results[i]
		row := report.Offer(result.Address, result.Name, result.State, 0)
		if slices.Contains(result.Reasons, bgptypes.CommitReasonEORRefused) {
			row.LoseEOR(fam, bgptypes.CommitReasonEORRefused)
			continue
		}
		row.TookEOR()
	}
	return nil
}

// newTestContext creates a CommandContext backed by a mock reactor. A plain
// mockReactor states what each peer took.
func newTestContext(reactor plugin.ReactorLifecycle) *plugindispatch.CommandContext {
	if base, ok := reactor.(*mockReactor); ok {
		reactor = &reportingReactor{mockReactor: base}
	}
	server, _ := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	server.SetCommitManager(transaction.NewCommitManager())
	return &plugindispatch.CommandContext{Server: server}
}

func (m *mockReactor) WithdrawAdvertised(_ context.Context, _ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) (int, error) {
	return 0, nil
}
