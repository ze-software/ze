// VALIDATES: Stage 1 drift-subsystems validation, daemon drift-check fan-out
// over both MuxConn (forked) and DirectBridge (internal), finding cap at 64,
// timeout/error reporting, and clean registration/unregistration on Start/Stop.
// PREVENTS: forked plugins failing drift checks, unbounded findings, held locks
// across RPC calls, or stale drift registrations leaking across restarts.

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func runSDKPluginForDriftTest(ctx context.Context, p *sdk.Plugin, reg *sdk.Registration, errCh chan<- error) {
	errCh <- p.Run(ctx, reg)
}

func runHandshakeForDriftTest(ctx context.Context, sink *engineStartupSink, errCh chan<- error) {
	errCh <- runStartupHandshake(ctx, sink)
}

func serveBridgeDriftCallbacks(bridge *rpc.DirectBridge) {
	for cb := range bridge.CallbackCh() {
		if cb.Method != "ze-plugin-callback:drift-check" {
			cb.Result <- rpc.BridgeCallbackResult{Err: errors.New("unexpected method: " + cb.Method)}
			continue
		}
		var in rpc.DriftCheckInput
		if err := json.Unmarshal(cb.Params, &in); err != nil {
			cb.Result <- rpc.BridgeCallbackResult{Err: err}
			continue
		}
		raw, err := json.Marshal(&rpc.DriftCheckOutput{
			Subsystem: in.Subsystem,
			Status:    string(drift.StatusClean),
			Checked:   7,
			Drifted:   0,
			Findings:  []rpc.DriftFinding{},
		})
		cb.Result <- rpc.BridgeCallbackResult{Data: raw, Err: err}
	}
}

func TestValidateDriftSubsystemDecls(t *testing.T) {
	t.Parallel()

	t.Run("valid declarations", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, stage1.ValidateDriftSubsystemDecls(nil))
		require.NoError(t, stage1.ValidateDriftSubsystemDecls([]string{}))
		require.NoError(t, stage1.ValidateDriftSubsystemDecls([]string{"firewall", "fib-kernel", "interface", "dp0"}))
		require.NoError(t, stage1.ValidateDriftSubsystemDecls([]string{strings.Repeat("a", stage1.MaxDriftSubsystemNameLen)}))

		maxAllowed := make([]string, stage1.MaxDriftSubsystemsPerPlugin)
		for i := range maxAllowed {
			maxAllowed[i] = "sub-" + strconv.Itoa(i)
		}
		require.NoError(t, stage1.ValidateDriftSubsystemDecls(maxAllowed))
	})

	t.Run("invalid declarations", func(t *testing.T) {
		t.Parallel()
		tooMany := make([]string, stage1.MaxDriftSubsystemsPerPlugin+1)
		for i := range tooMany {
			tooMany[i] = "sub-" + strconv.Itoa(i)
		}

		cases := []struct {
			name string
			in   []string
		}{
			{name: "too many", in: tooMany},
			{name: "empty name", in: []string{""}},
			{name: "too long", in: []string{strings.Repeat("x", stage1.MaxDriftSubsystemNameLen+1)}},
			{name: "uppercase", in: []string{"Firewall"}},
			{name: "space", in: []string{"bad name"}},
			{name: "tab", in: []string{"bad\tname"}},
			{name: "control char", in: []string{"bad\x1bname"}},
			{name: "underscore", in: []string{"fib_kernel"}},
			{name: "duplicate", in: []string{"firewall", "firewall"}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				require.Error(t, stage1.ValidateDriftSubsystemDecls(tc.in))
			})
		}
	})
}

func TestDriftCheckOverMuxConn(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.StartWithContext(t.Context()))
	t.Cleanup(s.Stop)

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() {
		_ = engineSide.Close()
		_ = pluginSide.Close()
	})

	conn := muxPluginConn(t, engineSide)
	proc := process.NewProcess(plugin.PluginConfig{Name: "ext-dp-plugin", Internal: false})
	markProcessRunning(t, proc)
	proc.SetConn(conn)

	pm := process.NewProcessManager(nil)
	require.NoError(t, pm.Add(proc.Name(), proc))
	s.procManager.Store(pm)

	p := sdk.NewWithConn("ext-dp-plugin", pluginSide)
	p.OnDriftCheck(func(subsystem string) (rpc.DriftCheckOutput, error) {
		switch subsystem {
		case "test-dp":
			return rpc.DriftCheckOutput{
				Subsystem: "test-dp",
				Status:    string(drift.StatusDrifted),
				Checked:   4,
				Drifted:   1,
				Findings: []rpc.DriftFinding{
					{
						Subject:  "table ze_filter",
						Kind:     string(drift.KindMissing),
						Expected: "present",
						Actual:   "absent",
						Detail:   "missing in kernel",
					},
				},
			}, nil
		case "test-cap":
			findings := make([]rpc.DriftFinding, drift.MaxFindingsPerSubsystem+10)
			for i := range findings {
				findings[i] = rpc.DriftFinding{
					Subject: "item-" + strconv.Itoa(i),
					Kind:    string(drift.KindExtra),
				}
			}
			return rpc.DriftCheckOutput{
				Subsystem: "test-cap",
				Status:    string(drift.StatusDrifted),
				Checked:   len(findings),
				Drifted:   len(findings),
				Findings:  findings,
			}, nil
		case "test-err":
			return rpc.DriftCheckOutput{}, errors.New("backend unavailable")
		case "test-slow":
			time.Sleep(300 * time.Millisecond)
			return rpc.DriftCheckOutput{Subsystem: "test-slow", Status: string(drift.StatusClean)}, nil
		default:
			return rpc.DriftCheckOutput{Subsystem: subsystem, Status: string(drift.StatusUnavailable)}, nil
		}
	})

	runCtx, cancelRun := context.WithCancel(t.Context())
	defer cancelRun()

	pluginErrCh := make(chan error, 1)
	go runSDKPluginForDriftTest(runCtx, p, &sdk.Registration{
		DriftSubsystems: []string{"test-dp", "test-cap", "test-err", "test-slow"},
	}, pluginErrCh)

	handshakeCtx, cancelHandshake := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelHandshake()
	sink := &engineStartupSink{s: s, proc: proc, startup: handshakeCtx}
	handshakeErrCh := make(chan error, 1)
	go runHandshakeForDriftTest(handshakeCtx, sink, handshakeErrCh)

	require.NoError(t, <-handshakeErrCh)

	// Subsystems lister wired via drift.RegisterRemoteLister reports sorted names.
	subsystems := drift.Subsystems()
	assert.Contains(t, subsystems, "test-dp")
	assert.Contains(t, subsystems, "test-cap")
	assert.Contains(t, subsystems, "test-err")
	assert.Contains(t, subsystems, "test-slow")

	// Direct SendDriftCheck and drift.Check round-trip findings over MuxConn.
	rep, found := drift.Check(t.Context(), "test-dp")
	require.True(t, found)
	assert.Equal(t, "test-dp", rep.Subsystem)
	assert.Equal(t, drift.StatusDrifted, rep.Status)
	assert.Equal(t, 4, rep.Checked)
	assert.Equal(t, 1, rep.Drifted)
	assert.False(t, rep.Truncated)
	require.Len(t, rep.Findings, 1)
	assert.Equal(t, drift.Finding{
		Subject:  "table ze_filter",
		Kind:     drift.KindMissing,
		Expected: "present",
		Actual:   "absent",
		Detail:   "missing in kernel",
	}, rep.Findings[0])

	// Findings past drift.MaxFindingsPerSubsystem are capped and marked Truncated.
	capRep, capFound := drift.Check(t.Context(), "test-cap")
	require.True(t, capFound)
	assert.Equal(t, drift.StatusDrifted, capRep.Status)
	assert.True(t, capRep.Truncated)
	assert.Len(t, capRep.Findings, drift.MaxFindingsPerSubsystem)

	// Plugin callback error produces drift.StatusError with non-nil empty findings.
	errRep, errFound := drift.Check(t.Context(), "test-err")
	require.True(t, errFound)
	assert.Equal(t, "test-err", errRep.Subsystem)
	assert.Equal(t, drift.StatusError, errRep.Status)
	assert.NotNil(t, errRep.Findings)
	assert.Empty(t, errRep.Findings)
	assert.Contains(t, errRep.Error, "backend unavailable")

	// Caller deadline shorter than drift.CheckTimeout bounds the RPC and returns drift.StatusError.
	shortCtx, cancelShort := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancelShort()
	slowReports := s.collectPluginDrift(shortCtx, "test-slow")
	require.Len(t, slowReports, 1)
	assert.Equal(t, "test-slow", slowReports[0].Subsystem)
	assert.Equal(t, drift.StatusError, slowReports[0].Status)
	assert.NotNil(t, slowReports[0].Findings)
	assert.Empty(t, slowReports[0].Findings)
	assert.NotEmpty(t, slowReports[0].Error)

	cancelRun()
	_ = engineSide.Close()
	_ = pluginSide.Close()
	require.NoError(t, <-pluginErrCh)

	// Stopping the server unregisters the remote collector and lister cleanly.
	s.Stop()
	assert.NotContains(t, drift.Subsystems(), "test-dp")
}

func TestDriftCheckOverDirectBridgeAndClosedConn(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.StartWithContext(t.Context()))
	t.Cleanup(s.Stop)

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() {
		_ = engineSide.Close()
		_ = pluginSide.Close()
	})

	conn := ipc.NewPluginConn(engineSide, engineSide)
	bridge := rpc.NewDirectBridge()
	t.Cleanup(bridge.CloseCallbacks)
	go serveBridgeDriftCallbacks(bridge)
	bridge.SetReady()
	conn.SetBridge(bridge)

	intProc := process.NewProcess(plugin.PluginConfig{Name: "int-fw", Internal: true})
	markProcessRunning(t, intProc)
	intProc.SetStage(plugin.StageRunning)
	intProc.SetConn(conn)

	deadProc := process.NewProcess(plugin.PluginConfig{Name: "disconnected-dp", Internal: true})
	markProcessRunning(t, deadProc)
	deadProc.SetStage(plugin.StageRunning)

	pm := process.NewProcessManager(nil)
	require.NoError(t, pm.Add(intProc.Name(), intProc))
	require.NoError(t, pm.Add(deadProc.Name(), deadProc))
	s.procManager.Store(pm)

	require.NoError(t, s.registerPluginDriftSubsystems(intProc, []string{"bridge-fw"}))
	require.NoError(t, s.registerPluginDriftSubsystems(deadProc, []string{"dead-dp"}))

	reports := s.collectPluginDrift(t.Context(), "")
	require.Len(t, reports, 2)

	assert.Equal(t, "bridge-fw", reports[0].Subsystem)
	assert.Equal(t, drift.StatusClean, reports[0].Status)
	assert.Equal(t, 7, reports[0].Checked)
	assert.NotNil(t, reports[0].Findings)
	assert.Empty(t, reports[0].Findings)

	assert.Equal(t, "dead-dp", reports[1].Subsystem)
	assert.Equal(t, drift.StatusError, reports[1].Status)
	assert.NotNil(t, reports[1].Findings)
	assert.Empty(t, reports[1].Findings)
	assert.Contains(t, reports[1].Error, dispatch.ErrPluginConnectionClosed.Error())
}

// TestDriftHungPluginLeavesTheOthersTheirTime sweeps three plugins while the one
// that declares three subsystems never answers.
//
// VALIDATES: the plugin that hangs takes the limit of one check, its other
// subsystems say why they were not checked, and the plugins after it are checked.
// PREVENTS: one plugin that hangs taking the time of every other one.
// Red when: collectPluginDriftWithin asks a plugin again after it ran out of time:
// the hung one then takes three limits, and the sweep is over before "z-last".
func TestDriftHungPluginLeavesTheOthersTheirTime(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)
	pm := process.NewProcessManager(nil)
	s.procManager.Store(pm)
	addPlugin := func(name string, answers bool, subsystems ...string) *rpc.DirectBridge {
		engineSide, pluginSide := net.Pipe()
		t.Cleanup(func() {
			_ = engineSide.Close()
			_ = pluginSide.Close()
		})
		conn := ipc.NewPluginConn(engineSide, engineSide)
		bridge := rpc.NewDirectBridge()
		t.Cleanup(bridge.CloseCallbacks)
		if answers {
			go serveBridgeDriftCallbacks(bridge)
		}
		bridge.SetReady()
		conn.SetBridge(bridge)
		proc := process.NewProcess(plugin.PluginConfig{Name: name, Internal: true})
		markProcessRunning(t, proc)
		proc.SetStage(plugin.StageRunning)
		proc.SetConn(conn)
		require.NoError(t, pm.Add(name, proc))
		require.NoError(t, s.registerPluginDriftSubsystems(proc, subsystems))
		return bridge
	}
	addPlugin("first", true, "a-first")
	hung := addPlugin("hung", false, "h-1", "h-2", "h-3")
	addPlugin("last", true, "z-last")

	// The sweep has time for two limits, as drift.SweepTimeout has.
	const limit = time.Second
	ctx, cancel := context.WithTimeout(t.Context(), 2*limit)
	defer cancel()
	reports := s.collectPluginDriftWithin(ctx, "", limit)

	require.Len(t, reports, 5)
	assert.Equal(t, drift.StatusClean, reports[0].Status, reports[0].Error)
	for _, report := range reports[1:4] {
		assert.Equal(t, drift.StatusError, report.Status, report.Subsystem)
	}
	assert.Contains(t, reports[1].Error, "did not answer within 1s")
	assert.Contains(t, reports[2].Error, "did not answer an earlier check")
	assert.Contains(t, reports[3].Error, "did not answer an earlier check")
	assert.Equal(t, "z-last", reports[4].Subsystem)
	assert.Equal(t, drift.StatusClean, reports[4].Status, reports[4].Error)
	assert.Len(t, hung.CallbackCh(), 1, "the plugin that hangs was asked again")

	// A sweep that is over asks nobody.
	cancel()
	for _, report := range s.collectPluginDriftWithin(ctx, "", limit) {
		assert.Equal(t, drift.StatusError, report.Status, report.Subsystem)
	}
	assert.Len(t, hung.CallbackCh(), 1, "a check was sent after the sweep was over")
}

func TestDriftSubsystemsCrossPluginConflictAndRestart(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)

	procA := process.NewProcess(plugin.PluginConfig{Name: "dp-owner-a", Internal: true})
	markProcessRunning(t, procA)
	procA.SetStage(plugin.StageRunning)
	procB := process.NewProcess(plugin.PluginConfig{Name: "dp-owner-b", Internal: true})
	markProcessRunning(t, procB)
	procB.SetStage(plugin.StageRunning)

	pm := process.NewProcessManager(nil)
	require.NoError(t, pm.Add(procA.Name(), procA))
	require.NoError(t, pm.Add(procB.Name(), procB))
	s.procManager.Store(pm)

	sinkA := &engineStartupSink{s: s, proc: procA, startup: t.Context()}
	require.NoError(t, sinkA.onRegistration(&rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		DriftSubsystems: []string{"shared-dp", "only-a"},
	}))
	assert.Equal(t, []string{"only-a", "shared-dp"}, s.listPluginDriftSubsystems())

	// Second live plugin claiming an already-owned subsystem is refused at Stage 1
	// and leaves zero residual drift or registry state.
	sinkB := &engineStartupSink{s: s, proc: procB, startup: t.Context()}
	err := sinkB.onRegistration(&rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands:        []rpc.CommandDecl{{Name: "show dp-owner-b status"}},
		DriftSubsystems: []string{"only-b", "shared-dp"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "shared-dp")
	assert.Contains(t, err.Error(), "dp-owner-a")
	assert.Equal(t, []string{"only-a", "shared-dp"}, s.listPluginDriftSubsystems())
	assert.Empty(t, s.registry.LookupCommand("show dp-owner-b status"))

	// A plugin whose Stage 1 fails before drift registration (e.g. invalid family)
	// must never leave drift subsystems behind.
	procFail := process.NewProcess(plugin.PluginConfig{Name: "dp-fail-family", Internal: true})
	markProcessRunning(t, procFail)
	require.NoError(t, pm.Add(procFail.Name(), procFail))
	sinkFail := &engineStartupSink{s: s, proc: procFail, startup: t.Context()}
	err = sinkFail.onRegistration(&rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		DriftSubsystems: []string{"never-registered"},
		Families:        []rpc.FamilyDecl{{Name: "invalid-family-name", Mode: "both", AFI: 1, SAFI: 204}},
	})
	require.Error(t, err)
	assert.NotContains(t, s.listPluginDriftSubsystems(), "never-registered")

	// After releasing the first plugin's registrations, a replacement can claim
	// the subsystem cleanly.
	procA.RunRuntimeCleanupOnce(func() {})
	s.releasePluginRegistrations(procA)
	assert.Empty(t, s.listPluginDriftSubsystems())

	require.NoError(t, sinkB.onRegistration(&rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands:        []rpc.CommandDecl{{Name: "show dp-owner-b status"}},
		DriftSubsystems: []string{"only-b", "shared-dp"},
	}))
	assert.Equal(t, []string{"only-b", "shared-dp"}, s.listPluginDriftSubsystems())
	assert.Equal(t, "dp-owner-b", s.registry.LookupCommand("show dp-owner-b status"))
}

// VALIDATES: manual-only drift subsystems are never probed by general sweeps
// (CheckAll) and still execute when targeted explicitly via drift.Check.
// PREVENTS: automatic or general drift sweeps pausing forwarding on a router.
func TestDriftManualOnlySubsystemSkippedByCheckAllAndRunsOnTargetedCheck(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.StartWithContext(t.Context()))
	t.Cleanup(s.Stop)

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() {
		_ = engineSide.Close()
		_ = pluginSide.Close()
	})

	conn := muxPluginConn(t, engineSide)
	proc := process.NewProcess(plugin.PluginConfig{Name: "manual-dp-plugin", Internal: false})
	markProcessRunning(t, proc)
	proc.SetConn(conn)

	pm := process.NewProcessManager(nil)
	require.NoError(t, pm.Add(proc.Name(), proc))
	s.procManager.Store(pm)

	var (
		mu    sync.Mutex
		calls []string
	)
	p := sdk.NewWithConn("manual-dp-plugin", pluginSide)
	p.OnDriftCheck(func(subsystem string) (rpc.DriftCheckOutput, error) {
		mu.Lock()
		calls = append(calls, subsystem)
		mu.Unlock()
		return rpc.DriftCheckOutput{
			Subsystem: subsystem,
			Status:    string(drift.StatusClean),
			Checked:   1,
			Findings:  []rpc.DriftFinding{},
		}, nil
	})

	runCtx, cancelRun := context.WithCancel(t.Context())
	defer cancelRun()

	pluginErrCh := make(chan error, 1)
	go runSDKPluginForDriftTest(runCtx, p, &sdk.Registration{
		DriftSubsystems: []string{"pause-dp", "safe-dp"},
		ManualDriftSubsystems: map[string]string{
			"pause-dp": "pauses forwarding while dumping table",
		},
	}, pluginErrCh)

	handshakeCtx, cancelHandshake := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelHandshake()
	sink := &engineStartupSink{s: s, proc: proc, startup: handshakeCtx}
	handshakeErrCh := make(chan error, 1)
	go runHandshakeForDriftTest(handshakeCtx, sink, handshakeErrCh)
	require.NoError(t, <-handshakeErrCh)

	reports := drift.CheckAll(t.Context())
	var byName = make(map[string]drift.Report, len(reports))
	for _, rep := range reports {
		byName[rep.Subsystem] = rep
	}
	assert.Equal(t, drift.StatusUnavailable, byName["pause-dp"].Status)
	assert.Contains(t, byName["pause-dp"].Error, "pauses forwarding while dumping table")
	assert.Contains(t, byName["pause-dp"].Error, "ze show system drift | limit subsystem pause-dp")
	assert.Equal(t, drift.StatusClean, byName["safe-dp"].Status)

	mu.Lock()
	assert.Equal(t, []string{"safe-dp"}, calls, "CheckAll must not call the manual subsystem handler")
	mu.Unlock()

	rep, found := drift.Check(t.Context(), "pause-dp")
	require.True(t, found)
	assert.Equal(t, drift.StatusClean, rep.Status)

	mu.Lock()
	assert.Equal(t, []string{"safe-dp", "pause-dp"}, calls, "targeted drift.Check must run the manual subsystem")
	mu.Unlock()

	cancelRun()
	_ = engineSide.Close()
	_ = pluginSide.Close()
	require.NoError(t, <-pluginErrCh)
}
