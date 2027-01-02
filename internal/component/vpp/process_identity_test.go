// Design: docs/research/vpp-deployment-reference.md -- tests for peer identity verification (doctor-vpp-not-ours and doctor-vpp-outside-unit).

package vpp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

type identityWitnessedConnection struct {
	connectorConnection
	peer *processWitness
}

func (c *identityWitnessedConnection) processPeer() *processWitness { return c.peer }

func clearUnitIdentityReports() {
	report.ClearWarning(processReportSource, doctorVPPNotOursCode, componentVPP)
	report.ClearWarning(processReportSource, doctorVPPOutsideUnitCode, componentVPP)
}

func hasWarningWithCode(code string) bool {
	warnings := report.Warnings()
	for i := range warnings {
		w := &warnings[i]
		if w.Source == processReportSource && w.Code == code {
			return true
		}
	}
	return false
}

// VALIDATES: AC-39: when a process without a matching start record answers on
// VPP's API socket, Ze reports doctor-vpp-not-ours and sends neither
// state-changing messages nor any signal.
// PREVENTS: programming or killing an operator's /usr/bin/vpp instance.
func TestVPPNotOursIsNotProgrammed(t *testing.T) {
	t.Cleanup(clearUnitIdentityReports)
	clearUnitIdentityReports()

	dir := t.TempDir()
	apiSock := filepath.Join(dir, "api.sock")
	if err := os.WriteFile(apiSock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	startRecordPath := filepath.Join(dir, "start-record")
	const wantDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := writeStartRecordAtomic(startRecordPath, StartRecord{
		PID:            4242,
		PidfdInode:     1001,
		Version:        PinnedVPPVersion,
		SourceCommit:   PinnedVPPSourceCommit,
		PatchDigest:    PinnedVPPPatchDigest,
		ManifestSHA256: wantDigest,
	}); err != nil {
		t.Fatal(err)
	}
	cliFile := filepath.Join(dir, "startup.cli")
	if err := os.WriteFile(cliFile, []byte("create loopback\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var channels atomic.Int32
	foreignPeer, _ := newPeerTestWitness(t, 9999)
	rec := &recordingConnection{
		channel: &startupProbeChannel{check: func(...api.Message) error {
			channels.Add(1)
			return nil
		}},
		open: func(ctx context.Context) (api.Stream, error) {
			return &processIdentityStream{ctx: ctx, pid: 4242}, nil
		},
	}

	prevConnect := connectVPPOnceFn
	prevTerminate := terminateWitnessFn
	prevStart := startVPPUnitFn
	prevStop := stopVPPUnitFn
	prevPeerInUnit := peerInUnitFn
	t.Cleanup(func() {
		connectVPPOnceFn = prevConnect
		terminateWitnessFn = prevTerminate
		startVPPUnitFn = prevStart
		stopVPPUnitFn = prevStop
		peerInUnitFn = prevPeerInUnit
	})

	var signalsSent, unitStarts, unitStops atomic.Int32
	connectVPPOnceFn = func(context.Context, string) (connectorConnection, error) {
		return &identityWitnessedConnection{connectorConnection: rec, peer: foreignPeer}, nil
	}
	terminateWitnessFn = func(*processWitness) error {
		signalsSent.Add(1)
		return nil
	}
	startVPPUnitFn = func(context.Context, string) error {
		unitStarts.Add(1)
		return nil
	}
	stopVPPUnitFn = func(context.Context, string) error {
		unitStops.Add(1)
		return nil
	}
	peerInUnitFn = func(*processWitness, string) (bool, string, error) {
		return true, "/system.slice/ze-vpp@26.50.31.service", nil
	}

	settings := &VPPSettings{
		Enabled:        true,
		APISocket:      apiSock,
		StartupCLIFile: cliFile,
	}
	manager := NewVPPManagerCommand(settings, dir, nil)
	manager.unitName = "ze-vpp@26.50.31.service"
	manager.manifestSHA256 = wantDigest
	manager.startRecordPath = startRecordPath

	err := manager.runOnceSystemdUnit(t.Context())
	if err == nil {
		t.Fatal("foreign VPP peer was accepted, want doctor-vpp-not-ours refusal")
	}
	refusal, ok := errors.AsType[*bundleRefusalError](err)
	if !ok || refusal.Code != doctorVPPNotOursCode {
		t.Fatalf("err = %v, want *bundleRefusalError with %s", err, doctorVPPNotOursCode)
	}
	if channels.Load() != 0 || rec.streams.Load() != 0 {
		t.Fatalf("foreign VPP received state-changing calls: channels=%d streams=%d", channels.Load(), rec.streams.Load())
	}
	if signalsSent.Load() != 0 || unitStarts.Load() != 0 || unitStops.Load() != 0 {
		t.Fatalf("foreign VPP caused process/unit control: signals=%d starts=%d stops=%d",
			signalsSent.Load(), unitStarts.Load(), unitStops.Load())
	}
	if !hasWarningWithCode(doctorVPPNotOursCode) {
		t.Fatal("expected doctor-vpp-not-ours warning to be raised")
	}
	if diags := vppUnitDoctorCheck().Check(diagnostic.DoctorCheckContext{}); len(diags) == 0 || diags[0].Code != doctorVPPNotOursCode {
		t.Fatalf("vppUnitDoctorCheck diagnostics = %+v, want %s", diags, doctorVPPNotOursCode)
	}
}

// VALIDATES: AC-39: when Ze's own VPP (matching start record) runs outside
// ze-vpp@<release>.service, Ze reports doctor-vpp-outside-unit and uses it
// while it stays healthy, then terminates it through its retained pidfd on
// failure and starts ze-vpp@<release>.service.
// PREVENTS: killing a healthy Ze VPP prematurely or abandoning unit recovery on failure.
func TestZeVPPOutsideUnitIsUsedUntilFailure(t *testing.T) {
	t.Cleanup(clearUnitIdentityReports)
	clearUnitIdentityReports()

	dir := t.TempDir()
	apiSock := filepath.Join(dir, "api.sock")
	if err := os.WriteFile(apiSock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	startRecordPath := filepath.Join(dir, "start-record")
	const wantDigest = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const outsideInode uint64 = 7001
	const insideInode uint64 = 7002
	if err := writeStartRecordAtomic(startRecordPath, StartRecord{
		PID:            5151,
		PidfdInode:     outsideInode,
		Version:        PinnedVPPVersion,
		SourceCommit:   PinnedVPPSourceCommit,
		PatchDigest:    PinnedVPPPatchDigest,
		ManifestSHA256: wantDigest,
	}); err != nil {
		t.Fatal(err)
	}

	outsidePeer, outsideDesc := newPeerTestWitness(t, outsideInode)
	insidePeer, _ := newPeerTestWitness(t, insideInode)

	var failOutside atomic.Bool
	outsideRec := &recordingConnection{
		open: func(ctx context.Context) (api.Stream, error) {
			if failOutside.Load() {
				return nil, errors.New("outside VPP dropped")
			}
			return &processIdentityStream{ctx: ctx, pid: 5151}, nil
		},
	}
	insideRec := &recordingConnection{
		open: func(ctx context.Context) (api.Stream, error) {
			return &processIdentityStream{ctx: ctx, pid: 5252}, nil
		},
	}

	prevConnect := connectVPPOnceFn
	prevTerminate := terminateWitnessFn
	prevStart := startVPPUnitFn
	prevStop := stopVPPUnitFn
	prevPeerInUnit := peerInUnitFn
	t.Cleanup(func() {
		connectVPPOnceFn = prevConnect
		terminateWitnessFn = prevTerminate
		startVPPUnitFn = prevStart
		stopVPPUnitFn = prevStop
		peerInUnitFn = prevPeerInUnit
	})

	var phase atomic.Int32
	var terminatedInode atomic.Uint64
	var startedUnit atomic.Bool
	connectVPPOnceFn = func(context.Context, string) (connectorConnection, error) {
		if phase.Load() == 0 {
			return &identityWitnessedConnection{connectorConnection: outsideRec, peer: outsidePeer}, nil
		}
		return &identityWitnessedConnection{connectorConnection: insideRec, peer: insidePeer}, nil
	}
	terminateWitnessFn = func(w *processWitness) error {
		terminatedInode.Store(w.identity.inode)
		outsideDesc.mu.Lock()
		outsideDesc.dead = true
		outsideDesc.mu.Unlock()
		_ = os.Remove(apiSock)
		return nil
	}
	startVPPUnitFn = func(ctx context.Context, unit string) error {
		startedUnit.Store(true)
		phase.Store(1)
		if err := writeStartRecordAtomic(startRecordPath, StartRecord{
			PID:            5252,
			PidfdInode:     insideInode,
			Version:        PinnedVPPVersion,
			SourceCommit:   PinnedVPPSourceCommit,
			PatchDigest:    PinnedVPPPatchDigest,
			ManifestSHA256: wantDigest,
		}); err != nil {
			return err
		}
		return os.WriteFile(apiSock, nil, 0o600)
	}
	var unitStops atomic.Int32
	stopVPPUnitFn = func(context.Context, string) error {
		unitStops.Add(1)
		return nil
	}
	peerInUnitFn = func(peer *processWitness, _ string) (bool, string, error) {
		pid, _ := peer.pid()
		_ = pid
		if phase.Load() == 0 {
			return false, "/user.slice/user-1000.slice/session-1.scope", nil
		}
		return true, "/system.slice/ze-vpp@26.50.31.service", nil
	}

	settings := &VPPSettings{
		Enabled:   true,
		APISocket: apiSock,
		LCP:       LCPSettings{Enabled: false},
	}
	readyCh := make(chan startupSignal, 1)
	manager := NewVPPManagerCommand(settings, dir, nil)
	manager.unitName = "ze-vpp@26.50.31.service"
	manager.manifestSHA256 = wantDigest
	manager.startRecordPath = startRecordPath
	manager.startup = readyCh

	// Step 1: outside-unit Ze VPP connects, reports doctor-vpp-outside-unit,
	// publishes readiness, and runs until connection fails.
	runCtx, cancel := context.WithCancel(t.Context())
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- manager.runOnceSystemdUnit(runCtx)
	}()

	select {
	case sig := <-readyCh:
		if sig != (startupReady{}) {
			t.Fatalf("outside-unit VPP startup failed: %#v", sig)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for outside-unit VPP readiness")
	}
	if !hasWarningWithCode(doctorVPPOutsideUnitCode) {
		t.Fatal("expected doctor-vpp-outside-unit warning while using outside-unit VPP")
	}
	if startedUnit.Load() {
		t.Fatal("unit was started prematurely while healthy outside-unit VPP was working")
	}

	failOutside.Store(true)
	select {
	case err := <-doneCh:
		if err == nil {
			t.Fatal("expected runOnceSystemdUnit to return failure after outside-unit drop")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for outside-unit VPP loss")
	}
	cancel()

	if got := terminatedInode.Load(); got != outsideInode {
		t.Fatalf("terminated pidfd inode = %d, want %d", got, outsideInode)
	}

	// Step 2: recovery iteration starts ze-vpp@26.50.31.service and clears warning.
	ready2 := make(chan startupSignal, 1)
	manager.startup = ready2
	runCtx2, cancel2 := context.WithCancel(t.Context())
	done2 := make(chan error, 1)
	go func() {
		done2 <- manager.runOnceSystemdUnit(runCtx2)
	}()
	select {
	case sig := <-ready2:
		if sig != (startupReady{}) {
			t.Fatalf("unit recovery startup failed: %#v", sig)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for recovered unit readiness")
	}
	if !startedUnit.Load() {
		t.Fatal("expected startVPPUnitFn to start ze-vpp@26.50.31.service after outside-unit failure")
	}
	if hasWarningWithCode(doctorVPPOutsideUnitCode) {
		t.Fatal("expected doctor-vpp-outside-unit warning to clear once unit VPP connected")
	}
	if strings.TrimSpace(manager.unitName) == "" {
		t.Fatal("unitName cleared")
	}
	cancel2()
	if err := <-done2; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected recovery exit error: %v", err)
	}
	if unitStops.Load() != 0 {
		t.Fatalf("clean shutdown stopped systemd unit %d times, want 0 (AC-25/C-4)", unitStops.Load())
	}
}

// VALIDATES: N-10 (a), AC-38: in systemd unit mode VPPManager writes
// /run/ze-vpp/cards atomically and omits direct root/sysfs bindAll/unbindAll,
// removing the cards file on teardown or when DPDK interfaces are cleared.
// PREVENTS: user ze calling direct sysfs bind/unbind or leaving stale cards.
func TestSystemdModeWritesAndRemovesCardsFile(t *testing.T) {
	setupVPPTestHostRoot(t)
	dir := t.TempDir()
	settings := &VPPSettings{
		Enabled:   true,
		APISocket: filepath.Join(dir, "api.sock"),
		Memory:    MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
		Stats:     StatsSettings{SegmentSize: "512M", SocketPath: filepath.Join(dir, "stats.sock"), PollInterval: 30},
		DPDK: DPDKSettings{
			Interfaces: []DPDKInterface{
				{Name: "eth0", PCIAddress: "0000:03:00.0"},
				{Name: "eth1", PCIAddress: "0000:04:00.0"},
			},
		},
	}
	manager := NewVPPManagerCommand(settings, dir, nil)
	manager.unitName = "ze-vpp@26.50.31.service"

	var bound, unbound atomic.Int32
	var seenCards atomic.Value
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	err := manager.runWithOps(ctx, managerRunOps{
		bindAll: func([]DPDKInterface) error {
			bound.Add(1)
			return nil
		},
		runOnce: func(runCtx context.Context, _ string) error {
			data, err := os.ReadFile(filepath.Join(dir, "cards"))
			if err != nil {
				return err
			}
			seenCards.Store(string(data))
			cancel()
			<-runCtx.Done()
			return runCtx.Err()
		},
		unbindAll: func() error {
			unbound.Add(1)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("runWithOps returned unexpected error: %v", err)
	}
	if bound.Load() != 0 || unbound.Load() != 0 {
		t.Fatalf("systemd mode called bindAll=%d unbindAll=%d, want 0/0", bound.Load(), unbound.Load())
	}
	if got, _ := seenCards.Load().(string); got != "0000:03:00.0\n0000:04:00.0\n" {
		t.Fatalf("cards file content = %q, want PCI address list", got)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "cards")); !os.IsNotExist(statErr) {
		t.Fatalf("cards file remained after runWithOps exited: %v", statErr)
	}

	// Clearing DPDK interfaces removes any leftover cards file cleanly.
	if err := os.WriteFile(filepath.Join(dir, "cards"), []byte("0000:03:00.0\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	manager.settings.DPDK.Interfaces = nil
	if err := manager.syncCardsFile(); err != nil {
		t.Fatalf("syncCardsFile with empty DPDK interfaces: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "cards")); !os.IsNotExist(statErr) {
		t.Fatalf("syncCardsFile did not remove stale cards file: %v", statErr)
	}
}
