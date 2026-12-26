package peer

import (
	"context"
	"net/netip"

	"github.com/ze-software/ze/pkg/plugin/rpc"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"

	"github.com/ze-software/ze/internal/component/bgp/rib"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/selector"
)

// requireBGPReactor type-asserts at RUNTIME, so a mock that drifts out of
// bgptypes.BGPReactor still COMPILES and every handler under test silently takes
// the refusal of pluginserver.RequireBGPAs instead. This line makes that drift a
// build failure. It was added when the send permission put a process name on
// eight of the interface's methods and seven mocks went stale in silence.
var _ bgptypes.BGPReactor = (*mockReactor)(nil)

// mockReactor implements plugin.ReactorLifecycle for handler tests.
type mockReactor struct {
	peers []plugin.PeerInfo
	// flushedPeers records each address FlushForwardPoolPeer was asked to drain.
	flushedPeers []string
	stats        plugin.ReactorStats
	history      map[string][]plugin.FSMTransitionRecord

	// updateDelay is what `show bgp update-delay` reads. Left unset it means an
	// UNCONFIGURED daemon, which UpdateDelayStatus below completes into the
	// record a producer would answer for that state.
	updateDelay plugin.UpdateDelayStatus

	rawMessages []struct {
		addr    netip.Addr
		msgType uint8
		payload []byte
	}

	// clear bgp rib advertised: the selector each call named, the family
	// (AFI 0 for every family), and the answer the mock gives.
	advertisedCalls []string
	advertisedAFI   uint16
	advertisedSAFI  uint8
	advertisedCount int
	advertisedErr   error

	sendRefreshCalled bool
	sendBoRRCalled    bool
	sendEoRRCalled    bool

	// Soft clear tracking
	softClearCalls []string // peer selectors

	// Peer operations tracking
	adminCalls    []adminCall
	teardownCalls []struct {
		addr    netip.Addr
		code    uint8
		subcode uint8
		data    []byte
	}
	configTree     map[string]any   // returned by GetConfigTree
	appliedConfigs []map[string]any // captured by ApplyConfigDiff
	createdGrants  []createdPeerGrantRecord
	inheritedRIB   map[netip.Addr]plugin.BusRIBConfig
	createdBusPath map[netip.Addr]string
	removedPeers   []netip.Addr
	pausedPeers    []netip.Addr
	resumedPeers   []netip.Addr

	// NLRI batch tracking (used by update_wire integration tests)
	announcedBatches []struct {
		peer  string
		batch bgptypes.NLRIBatch
	}
	withdrawnBatches []struct {
		peer  string
		batch bgptypes.NLRIBatch
	}

	// Cache tracking
	cachedIDs []uint64 // returned by ListUpdates
	retainedIDs,
	releasedIDs,
	deletedIDs []uint64
	forwardedUpdates []struct {
		sel *selector.Selector
		id  uint64
	}
}

func (m *mockReactor) Peers() []plugin.PeerInfo { return m.peers }

// UpdateDelayStatus answers what a real producer answers, not the Go zero value.
//
// An unconfigured daemon carries Reason UpdateDelayReasonNotReleased, and BOTH
// producers write it: updateDelayHold.report through Reactor.UpdateDelayStatus,
// and the Coordinator's no-reactor branch. An empty Reason is a record no daemon
// emits, so a mock returning one would let a test pin a state that cannot happen
// and would hide the day a producer stopped naming it (ai/rules/principles.md).
func (m *mockReactor) UpdateDelayStatus() plugin.UpdateDelayStatus {
	status := m.updateDelay
	if status.Reason == "" {
		status.Reason = plugin.UpdateDelayReasonNotReleased
	}
	return status
}

func (m *mockReactor) Stats() plugin.ReactorStats            { return m.stats }
func (m *mockReactor) Stop()                                 {}
func (m *mockReactor) Reload() error                         { return nil }
func (m *mockReactor) DrainPeerSync(_ context.Context) error { return nil }
func (m *mockReactor) VerifyConfig(_ map[string]any) error   { return nil }
func (m *mockReactor) ApplyConfigDiff(tree map[string]any) error {
	m.appliedConfigs = append(m.appliedConfigs, tree)
	return nil
}

// PeerFSMHistory answers the history recorded under the peer's address; the
// mock holds one peer per address, so the port of key selects nothing more.
func (m *mockReactor) PeerFSMHistory(key netip.AddrPort) ([]plugin.FSMTransitionRecord, bool) {
	transitions, held := m.history[key.Addr().String()]
	return transitions, held
}
func (m *mockReactor) GetConfigTree() map[string]any { return m.configTree }

// ReloadRunning answers the running config: the mock keeps no runtime state across a reload.
func (m *mockReactor) ReloadRunning(map[string]any) map[string]any { return m.GetConfigTree() }

// CreatedPeers answers none: the mock creates no peer at runtime.
func (m *mockReactor) CreatedPeers() map[netip.Addr]string { return nil }

// RestoreCreatedPeers marks and rebuilds nothing: the mock creates no peer at
// runtime.
func (m *mockReactor) RestoreCreatedPeers(map[string]any, map[netip.Addr]string) error { return nil }

func (m *mockReactor) SetConfigTree(_ map[string]any)     {}
func (m *mockReactor) SignalAPIReady()                    {}
func (m *mockReactor) AddAPIProcessCount(_ int)           {}
func (m *mockReactor) SignalPluginStartupComplete() error { return nil }
func (m *mockReactor) SignalPeerAPIReady(context.Context, string, plugin.Sender, uint64) error {
	return nil
}
func (m *mockReactor) SetPeerUpBarrier(_ string, _ int)       {}
func (m *mockReactor) SignalPeerUpBarrier(_ string)           {}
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

func (m *mockReactor) PausePeer(_ context.Context, addr netip.Addr, _, _ uint64) error {
	m.pausedPeers = append(m.pausedPeers, addr)
	return nil
}

func (m *mockReactor) ResumePeer(_ context.Context, addr netip.Addr, _, _ uint64) error {
	m.resumedPeers = append(m.resumedPeers, addr)
	return nil
}

func (m *mockReactor) FlushForwardPool(_ context.Context) error { return nil }
func (m *mockReactor) FlushForwardPoolPeer(_ context.Context, addr string) error {
	m.flushedPeers = append(m.flushedPeers, addr)
	return nil
}

func (m *mockReactor) DisablePeer(addr netip.Addr, shutdownMsg string) error {
	m.adminCalls = append(m.adminCalls, adminCall{addr: addr, disable: true, message: shutdownMsg})
	return nil
}

func (m *mockReactor) EnablePeer(addr netip.Addr) error {
	m.adminCalls = append(m.adminCalls, adminCall{addr: addr})
	return nil
}

// adminCall records one DisablePeer (disable true) or EnablePeer call.
type adminCall struct {
	addr    netip.Addr
	disable bool
	message string
}

func (m *mockReactor) TeardownPeer(addr netip.Addr, code, subcode uint8, data []byte) error {
	m.teardownCalls = append(m.teardownCalls, struct {
		addr    netip.Addr
		code    uint8
		subcode uint8
		data    []byte
	}{addr, code, subcode, data})
	return nil
}

func (m *mockReactor) RemovePeer(addr netip.Addr) error {
	m.removedPeers = append(m.removedPeers, addr)
	return nil
}

type createdPeerGrantRecord struct {
	addr             netip.Addr
	tree             map[string]any
	createdBy        string
	grantedEndpoints []string
}

func (m *mockReactor) AddDynamicPeer(addr netip.Addr, tree map[string]any) error {
	return m.AddDynamicPeerWithGrant(addr, tree, "", nil)
}

func (m *mockReactor) AddDynamicPeerWithGrant(addr netip.Addr, tree map[string]any, createdBy string, grantedEndpoints []string) error {
	m.appliedConfigs = append(m.appliedConfigs, tree)
	m.createdGrants = append(m.createdGrants, createdPeerGrantRecord{
		addr:             addr,
		tree:             tree,
		createdBy:        createdBy,
		grantedEndpoints: append([]string(nil), grantedEndpoints...),
	})
	return nil
}

func (m *mockReactor) CreatedPeerInheritedRIB(addr netip.Addr) (plugin.BusRIBConfig, string, bool) {
	if len(m.inheritedRIB) == 0 {
		return plugin.BusRIBConfig{}, "", false
	}
	ribCfg, ok := m.inheritedRIB[addr.Unmap()]
	if !ok || ribCfg.IsEmpty() {
		return plugin.BusRIBConfig{}, "", false
	}
	return ribCfg, "created by test-script", true
}

func (m *mockReactor) CreatedPeerBusPath(addr netip.Addr) (string, bool) {
	if len(m.createdBusPath) == 0 {
		return "", false
	}
	path, ok := m.createdBusPath[addr.Unmap()]
	return path, ok
}

// BGP reactor stubs (not tracked unless needed).
func (m *mockReactor) AnnounceEOR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}
func (m *mockReactor) AnnounceReplayEOR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}
func (m *mockReactor) SelectedPeersCarry(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}

func (m *mockReactor) AnnounceNLRIBatch(_ context.Context, sel *selector.Selector, batch bgptypes.NLRIBatch, _ plugin.Sender) error {
	m.announcedBatches = append(m.announcedBatches, struct {
		peer  string
		batch bgptypes.NLRIBatch
	}{sel.String(), batch})
	return nil

}

func (m *mockReactor) WithdrawNLRIBatch(_ context.Context, sel *selector.Selector, batch bgptypes.NLRIBatch, _ plugin.Sender) error {
	m.withdrawnBatches = append(m.withdrawnBatches, struct {
		peer  string
		batch bgptypes.NLRIBatch
	}{sel.String(), batch})
	return nil

}

// RIB stubs.
func (m *mockReactor) RIBInRoutes(_ string) []rib.RouteJSON { return nil }
func (m *mockReactor) RIBStats() bgptypes.RIBStatsInfo      { return bgptypes.RIBStatsInfo{} }
func (m *mockReactor) ClearRIBIn() int                      { return 0 }

func (m *mockReactor) SendRoutes(_ *selector.Selector, routes []*rib.Route, withdrawals []nlri.NLRI, sendEOR bool, _ plugin.Sender) (bgptypes.TransactionResult, error) {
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

// Cache operations (tracked).
func (m *mockReactor) RetainUpdate(id uint64) error {
	m.retainedIDs = append(m.retainedIDs, id)
	return nil
}

func (m *mockReactor) ReleaseUpdate(id uint64, _ string) error {
	m.releasedIDs = append(m.releasedIDs, id)
	return nil
}

func (m *mockReactor) DeleteUpdate(id uint64) error {
	m.deletedIDs = append(m.deletedIDs, id)
	return nil
}

func (m *mockReactor) ForwardUpdate(sel *selector.Selector, id uint64, _ string, _ plugin.Sender) error {
	m.forwardedUpdates = append(m.forwardedUpdates, struct {
		sel *selector.Selector
		id  uint64
	}{sel, id})
	return nil
}

func (m *mockReactor) ListUpdates() []uint64 { return m.cachedIDs }

// Raw message sending (tracked).
func (m *mockReactor) SendRawMessage(addr netip.Addr, msgType uint8, payload []byte, _ plugin.Sender) error {
	m.rawMessages = append(m.rawMessages, struct {
		addr    netip.Addr
		msgType uint8
		payload []byte
	}{addr, msgType, payload})
	return nil
}

func (m *mockReactor) SendRefresh(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	m.sendRefreshCalled = true
	return nil
}

func (m *mockReactor) SendBoRR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	m.sendBoRRCalled = true
	return nil
}

func (m *mockReactor) SendEoRR(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	m.sendEoRRCalled = true
	return nil
}

func (m *mockReactor) SoftClearPeer(sel *selector.Selector, _ plugin.Sender) ([]string, error) {
	m.softClearCalls = append(m.softClearCalls, sel.String())
	return []string{"ipv4/unicast", "ipv6/unicast"}, nil
}

// newTestContext creates a CommandContext backed by a mock reactor.
//
// A context that also carries a config path is newSaveContext (save_test.go),
// which writes the file that path names.
func newTestContext(reactor plugin.ReactorLifecycle) *plugindispatch.CommandContext {
	server, _ := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	return &plugindispatch.CommandContext{Server: server, Sender: plugin.OperatorSender()}
}

func (m *mockReactor) WithdrawAdvertised(_ context.Context, sel *selector.Selector, afi uint16, safi uint8, _ plugin.Sender) (int, error) {
	m.advertisedCalls = append(m.advertisedCalls, sel.String())
	m.advertisedAFI, m.advertisedSAFI = afi, safi
	return m.advertisedCount, m.advertisedErr
}
