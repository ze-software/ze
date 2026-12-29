// Design: docs/research/vpp-deployment-reference.md -- runtime statistics ownership
// Related: vpp.go -- the API-connected lifecycle enters and closes this owner
// Related: runtime_stats_counters.go -- the shared per-interface counter snapshot
// Related: runtime_stats_ipsec.go -- generation-bound IPsec SA counter readback

package vpp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/report"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

type runtimeStatsClient interface {
	statsProvider
	statsDisconnector
}

// runtimeStats owns one stats connection and its optional telemetry worker.
// The manager MUST Close it before closing its binary API connection. Close
// cancels and joins the poller, withdraws this publication, then disconnects.
// Reads, UpdateStatsSettings, and Close are safe for concurrent use; reads
// serialize access to the GoVPP client's cached directories and refuse a
// retired API generation.
// The lease is bound to one owner and generation, so the counter snapshot it
// holds can never answer for another generation: a replacement is a new lease.
type runtimeStats struct {
	mu         sync.Mutex
	owner      *Connector
	generation uint64
	client     runtimeStatsClient
	clock      clock.Clock
	counters   interfaceCounterSnapshot // guarded by mu
	poller     *statsPoller             // guarded by mu
	closed     bool
	stopOnce   sync.Once
	cancel     context.CancelFunc
	done       chan struct{}
}

// statsForGeneration selects the published lease only when it belongs to this
// exact owner and generation. The lease re-checks the live generation itself.
func statsForGeneration(owner *Connector, generation uint64) (*runtimeStats, error) {
	if owner == nil {
		return nil, errors.New("vpp: session statistics require an API owner")
	}
	reader, ok := GetActiveStatsProvider().(*runtimeStats)
	if !ok {
		return nil, errors.New("vpp: no generation-bound interface statistics are available")
	}
	if reader.owner != owner {
		return nil, errors.New("vpp: interface statistics belong to another API owner")
	}
	if reader.generation != generation {
		return nil, errVppGenerationChanged
	}
	return reader, nil
}

// updateActiveStatsSettings hot-reloads the running telemetry poller on the
// currently published runtimeStats lease, if one is active. Safe for
// concurrent use.
func updateActiveStatsSettings(stats StatsSettings) {
	reader, ok := GetActiveStatsProvider().(*runtimeStats)
	if !ok {
		return
	}
	reader.UpdateStatsSettings(stats)
}

// currentStatsSettings returns the latest adopted StatsSettings for this
// manager, preferring requirements.settings so hot-reloaded telemetry settings
// survive a VPP crash/reconnect.
func (m *VPPManager) currentStatsSettings() StatsSettings {
	if m.requirements != nil {
		m.requirements.mu.Lock()
		if m.requirements.settings != nil {
			stats := cloneStatsSettings(m.requirements.settings.Stats)
			m.requirements.mu.Unlock()
			return stats
		}
		m.requirements.mu.Unlock()
	}
	return cloneStatsSettings(m.settings.Stats)
}

// activateRuntimeStats is the manager's post-API activation step. Statistics
// are attempted regardless of telemetry, and success or failure is published
// before observers receive connected/reconnected. The API can remain useful
// when stats fail; consumers needing counters receive an explicit refusal.
func (m *VPPManager) activateRuntimeStats(ctx context.Context,
	connect func(string) (runtimeStatsClient, error)) (*runtimeStats, error) {
	generation, err := m.connector.ConnectionGeneration()
	if err != nil {
		return nil, err
	}
	return m.activateRuntimeStatsGeneration(ctx, generation, connect)
}

// activateRuntimeStatsGeneration retains a completed bootstrap's exact epoch
// through statistics, plugin checks and the original final readiness fence.
func (m *VPPManager) activateRuntimeStatsGeneration(ctx context.Context, generation uint64,
	connect func(string) (runtimeStatsClient, error)) (*runtimeStats, error) {
	mode := vppevents.EventConnected
	if m.hasRunOnce {
		mode = vppevents.EventReconnected
	}
	return m.activateRuntimeStatsWithMode(ctx, generation, connect, mode)
}

func (m *VPPManager) activateRuntimeStatsWithMode(ctx context.Context, generation uint64,
	connect func(string) (runtimeStatsClient, error), readyEvent string) (*runtimeStats, error) {
	lease, err := m.connectRuntimeStatsGeneration(ctx, generation, connect)
	// refuse-by-default: guards VPPManager.runOnce -- cancellation ends activation without publishing readiness or a failed-service warning.
	if ctx.Err() != nil {
		if lease != nil {
			lease.Close()
		}
		return nil, ctx.Err()
	}
	if err != nil {
		reportRuntimeStatsFailure("connection", err)
		if errors.Is(err, errVppStatsPeerMismatch) {
			return nil, err
		}
		if errors.Is(err, errVppGenerationChanged) {
			return nil, err
		}
		logger().Warn("vpp: statistics unavailable; consumers requiring counters will refuse",
			"code", codeDoctorVPPStats, "fix", runtimeStatsFix, "error", err)
	}
	if err := m.requirements.check(ctx, m.connector); err != nil {
		if lease != nil {
			lease.Close()
		}
		return nil, err
	}
	current, err := m.connector.ConnectionGeneration()
	if err == nil {
		if current != generation {
			err = errVppGenerationChanged
		}
	}
	if err == nil {
		err = m.connector.checkAPIProcess(generation)
	}
	if err != nil {
		if lease != nil {
			lease.Close()
		}
		return nil, err
	}
	hold := m.activeLinkHold()
	holdsLinks := m.settings.HoldsLinks()
	if m.requirements != nil {
		holdsLinks = m.requirements.holdsLinks()
	}
	hold.SetDesiredHold(holdsLinks)
	peerLease, leaseErr := m.connector.RetainProcessForGeneration(generation)
	if leaseErr != nil {
		logger().Warn("vpp: could not retain process lease for link hold; treating connection as a new process",
			"code", codeDoctorVPPProcess, "fix", processReportFix, "error", leaseErr)
		peerLease = nil
	}
	hold.OnConnected(peerLease)
	switch readyEvent {
	case vppevents.EventAdopted:
		m.emitEvent(vppevents.EventAdopted)
		m.hasRunOnce = true
	case vppevents.EventReconnected:
		m.emitEvent(vppevents.EventReconnected)
		m.hasRunOnce = true
	default:
		if m.hasRunOnce {
			m.emitEvent(vppevents.EventReconnected)
		} else {
			m.emitEvent(vppevents.EventConnected)
			m.hasRunOnce = true
		}
	}
	m.ready = true
	m.notifyStartup(nil)
	return lease, nil
}

// connectRuntimeStatsGeneration MUST retain the supplied original epoch rather
// than select a replacement between the caller's entry check and this helper.
func (m *VPPManager) connectRuntimeStatsGeneration(ctx context.Context, generation uint64,
	connect func(string) (runtimeStatsClient, error)) (*runtimeStats, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	current, err := m.connector.ConnectionGeneration()
	if err != nil {
		return nil, err
	}
	if current != generation {
		return nil, errVppGenerationChanged
	}
	statsSettings := m.currentStatsSettings()
	client, err := connect(statsSettings.SocketPath)
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, errors.New("vpp: stats connection returned no client")
	}
	if err := m.connector.checkStatsProcess(generation, client); err != nil {
		client.Disconnect()
		return nil, err
	}
	lease := &runtimeStats{owner: m.connector, generation: generation, client: client, clock: clock.RealClock{}}
	if err := lease.probeInitialGroups(statsSettings); err != nil {
		lease.Close()
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		lease.Close()
		return nil, err
	}
	interval := statsPollIntervalDuration(statsSettings)
	if reg := getMetricsRegistry(); reg != nil {
		lease.poller = newStatsPollerWithSettings(lease, newVPPMetrics(reg), statsSettings, interval)
	}
	if err := lease.publish(ctx); err != nil {
		lease.Close()
		return nil, err
	}
	report.ClearWarning(runtimeStatsReportSource, codeDoctorVPPStats, "connection")
	if lease.poller != nil {
		pollerCtx, cancel := context.WithCancel(ctx)
		lease.cancel = cancel
		lease.done = make(chan struct{})
		poller := lease.poller
		go func() { defer close(lease.done); poller.run(pollerCtx) }()
		logger().Info("vpp: stats telemetry started", "interval", interval)
	}
	return lease, nil
}

// probeInitialGroups verifies that at least one active enabled stat group can
// read from the pinned stats segment. An unselected or singly failing group
// does not block publication when another enabled group succeeds; generation,
// disconnect, and peer-identity errors abort immediately.
func (s *runtimeStats) probeInitialGroups(stats StatsSettings) error {
	groups := stats.EffectiveGroups()
	if len(groups) == 0 {
		return nil
	}
	var firstErr error
	for _, group := range groups {
		err := s.probeGroup(group)
		if err == nil {
			return nil
		}
		if isFatalStatsSessionError(err) {
			return err
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func isFatalStatsSessionError(err error) bool {
	if errors.Is(err, errVppNotConnected) {
		return true
	}
	if errors.Is(err, errVppGenerationChanged) {
		return true
	}
	if errors.Is(err, errVppStatsPeerMismatch) {
		return true
	}
	return errors.Is(err, io.ErrClosedPipe)
}

func (s *runtimeStats) probeGroup(group string) error {
	switch group {
	case StatGroupInterfaces:
		var out api.InterfaceStats
		return s.GetInterfaceStats(&out)
	case StatGroupNodes:
		var out api.NodeStats
		return s.GetNodeStats(&out)
	case StatGroupSystem:
		var out api.SystemStats
		return s.GetSystemStats(&out)
	case StatGroupErrors:
		var out api.ErrorStats
		return s.GetErrorStats(&out)
	case StatGroupBufferPools:
		var out api.BufferStats
		return s.GetBufferStats(&out)
	case StatGroupMemory:
		var out api.MemoryStats
		return s.GetMemoryStats(&out)
	case StatGroupWorkers:
		var out api.SystemStats
		return s.getSystemStatsForSubject(StatGroupWorkers, &out)
	default:
		return fmt.Errorf("vpp: unknown stat group %q", group)
	}
}

// publish admits a fresh unpublished lease only while its original API epoch
// is live. The caller MUST own this newly constructed lease exclusively. The
// connector lock covers the final check and provider installation together;
// only bounded nonblocking pidfd observations run under it; no API or socket
// I/O runs under it. Readers release statsProviderMu before entering a lease,
// so the lock order is connector.mu then statsProviderMu then statusStateMu,
// never the reverse.
func (s *runtimeStats) publish(ctx context.Context) error {
	s.owner.mu.Lock()
	defer s.owner.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.owner.connected {
		return errVppNotConnected
	}
	if s.owner.conn == nil {
		return errVppNotConnected
	}
	if s.owner.generation != s.generation {
		return errVppGenerationChanged
	}
	if err := s.owner.checkStatsProcessLocked(s.generation, s.client); err != nil {
		return err
	}
	statsProviderMu.Lock()
	statsProviderRef = s
	if s.poller != nil {
		setOwnedTelemetrySnapshot(s, s.telemetrySnapshot)
	}
	statsProviderMu.Unlock()
	return nil
}

// UpdateStatsSettings hot-reloads the running statsPoller without closing the
// stats lease. Safe for concurrent use.
func (s *runtimeStats) UpdateStatsSettings(stats StatsSettings) {
	s.mu.Lock()
	poller := s.poller
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return
	}
	if poller == nil {
		return
	}
	poller.UpdateSettings(stats)
}

func (s *runtimeStats) telemetrySnapshot() (VPPTelemetryStatus, bool) {
	s.mu.Lock()
	poller := s.poller
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return VPPTelemetryStatus{}, false
	}
	if poller == nil {
		return VPPTelemetryStatus{}, false
	}
	return poller.Snapshot(), true
}

func (s *runtimeStats) GetInterfaceStats(out *api.InterfaceStats) error {
	return s.read(StatGroupInterfaces, func() error { return s.client.GetInterfaceStats(out) })
}

func (s *runtimeStats) GetNodeStats(out *api.NodeStats) error {
	return s.read(StatGroupNodes, func() error { return s.client.GetNodeStats(out) })
}

func (s *runtimeStats) GetSystemStats(out *api.SystemStats) error {
	return s.read(StatGroupSystem, func() error { return s.client.GetSystemStats(out) })
}

func (s *runtimeStats) GetErrorStats(out *api.ErrorStats) error {
	return s.read(StatGroupErrors, func() error { return s.client.GetErrorStats(out) })
}

func (s *runtimeStats) GetBufferStats(out *api.BufferStats) error {
	return s.read(StatGroupBufferPools, func() error { return s.client.GetBufferStats(out) })
}

func (s *runtimeStats) GetMemoryStats(out *api.MemoryStats) error {
	return s.read(StatGroupMemory, func() error { return s.client.GetMemoryStats(out) })
}

func (s *runtimeStats) getSystemStatsForSubject(subject string, out *api.SystemStats) error {
	return s.read(subject, func() error { return s.client.GetSystemStats(out) })
}

func (*runtimeStats) reportSubjectOutcome(subject string, err error) {
	if err != nil {
		reportRuntimeStatsFailure(subject, err)
		return
	}
	report.ClearWarning(runtimeStatsReportSource, codeDoctorVPPStats, subject)
}

func (*runtimeStats) clearSubjectWarning(subject string) {
	report.ClearWarning(runtimeStatsReportSource, codeDoctorVPPStats, subject)
}

func (s *runtimeStats) read(subject string, read func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLocked(subject, read)
}

// readLocked MUST be called with mu held. The generation is checked before and
// after the read, so a completed read from a retired generation is refused.
func (s *runtimeStats) readLocked(subject string, read func() error) error {
	if s.closed {
		return io.ErrClosedPipe
	}
	if err := s.checkGeneration(); err != nil {
		return err
	}
	if err := read(); err != nil {
		reportRuntimeStatsFailure(subject, err)
		return err
	}
	if err := s.checkGeneration(); err != nil {
		return err
	}
	// This exact category was read successfully from the same live owner;
	// success from another category or API generation cannot clear it.
	report.ClearWarning(runtimeStatsReportSource, codeDoctorVPPStats, subject)
	return nil
}

func (s *runtimeStats) checkGeneration() error {
	current, err := s.owner.ConnectionGeneration()
	if err != nil {
		return err
	}
	if current != s.generation {
		return errVppGenerationChanged
	}
	return s.owner.checkStatsProcess(s.generation, s.client)
}

func (s *runtimeStats) Close() {
	s.stopOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		if s.done != nil {
			<-s.done
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.closed = true
		statsProviderMu.Lock()
		wasActive := statsProviderRef == s
		if wasActive {
			statsProviderRef = nil
		}
		clearOwnedTelemetrySnapshot(s)
		statsProviderMu.Unlock()
		if wasActive && s.poller != nil {
			s.poller.clearAll()
		}
		s.client.Disconnect()
	})
}
