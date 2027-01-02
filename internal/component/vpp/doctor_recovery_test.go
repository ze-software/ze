// Design: docs/research/vpp-deployment-reference.md -- unit tests for Phase 7 doctor checks and lifecycle metrics (D-5, D-10, D-12).

package vpp

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/systemdunit"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

// VALIDATES: D-10 -- vpp-recovery reports active loss recovery (cause, since, D-4 state, next step),
// withdrawal (reason, restarts in window, next attempt), and crash-loop return (remaining wait time),
// and is silent when ready or starting.
// PREVENTS: hiding VPP failure recovery state or withdrawal progress from `ze doctor`.
func TestRecoveryDoctorReportsEachState(t *testing.T) {
	t.Cleanup(clearRecoveryDoctorStatus)
	clearRecoveryDoctorStatus()

	prevNow := recoveryDoctorNowFn
	t.Cleanup(func() { recoveryDoctorNowFn = prevNow })
	now := time.Unix(1700000000, 0).UTC()
	recoveryDoctorNowFn = func() time.Time { return now }

	chk := vppRecoveryDoctorCheck()

	for _, quietState := range []LifecycleState{LifecycleStarting, LifecycleReady} {
		setRecoveryDoctorStatus(recoveryDoctorStatus{state: quietState})
		if diags := chk.Check(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
			t.Fatalf("state %s produced diagnostics %+v, want nil", quietState, diags)
		}
	}

	lossAt := now.Add(-15 * time.Second)
	setRecoveryDoctorStatus(recoveryDoctorStatus{
		state:     LifecycleVerifying,
		lossCause: vppevents.LossCauseAliveTest,
		since:     lossAt,
		nextStep:  lifecycleDoctorNextStep(LifecycleVerifying),
	})
	diags := chk.Check(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 || diags[0].Code != doctorVPPRecoveryCode || diags[0].Severity != diagnostic.SeverityWarning {
		t.Fatalf("verifying diags = %+v, want single warning %s", diags, doctorVPPRecoveryCode)
	}
	for _, want := range []string{vppevents.LossCauseAliveTest, lossAt.UTC().Format(time.RFC3339), LifecycleVerifying.String(), "next step:"} {
		if !strings.Contains(diags[0].Message, want) {
			t.Fatalf("verifying message %q missing %q", diags[0].Message, want)
		}
	}

	nextAttempt := now.Add(8 * time.Second)
	setRecoveryDoctorStatus(recoveryDoctorStatus{
		state:            LifecycleBackoff,
		lossCause:        vppevents.LossCauseProcessExit,
		since:            lossAt,
		nextStep:         lifecycleDoctorNextStep(LifecycleBackoff),
		withdrawn:        true,
		withdrawReason:   vppevents.WithdrawReasonCrashLoop,
		restartsInWindow: 3,
		crashLoopWindow:  60 * time.Second,
		nextAttempt:      nextAttempt,
	})
	diags = chk.Check(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 || diags[0].Code != doctorVPPRecoveryCode || diags[0].Severity != diagnostic.SeverityError {
		t.Fatalf("withdrawn diags = %+v, want single error %s", diags, doctorVPPRecoveryCode)
	}
	for _, want := range []string{vppevents.WithdrawReasonCrashLoop, "restarts 3", "next attempt at", nextAttempt.UTC().Format(time.RFC3339)} {
		if !strings.Contains(diags[0].Message, want) {
			t.Fatalf("withdrawn message %q missing %q", diags[0].Message, want)
		}
	}

	setRecoveryDoctorStatus(recoveryDoctorStatus{
		state:        LifecycleStabilizing,
		lossCause:    vppevents.LossCauseProcessExit,
		since:        lossAt,
		withdrawn:    true,
		stabilityDue: now.Add(42 * time.Second),
	})
	diags = chk.Check(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 || diags[0].Code != doctorVPPRecoveryCode || diags[0].Severity != diagnostic.SeverityWarning {
		t.Fatalf("stabilizing diags = %+v, want single warning %s", diags, doctorVPPRecoveryCode)
	}
	if !strings.Contains(diags[0].Message, "stabilizing") || !strings.Contains(diags[0].Message, "42s") {
		t.Fatalf("stabilizing message %q missing state or remaining wait 42s", diags[0].Message)
	}
}

// VALIDATES: D-5, D-10 -- extended vpp-unit check for doctor-vpp-outside-unit
// reports PID, cgroup/unit, expected unit, D-5 wording, and exact restart fix,
// never reading or naming /proc/<pid>/exe.
// PREVENTS: stripped outside-unit doctor diagnostics lacking operator identity context.
func TestOutsideUnitDoctorNamesProcessUnitAndFix(t *testing.T) {
	t.Cleanup(clearUnitIdentityReports)
	clearUnitIdentityReports()

	c := peerIdentityClassification{
		verdict: peerIdentityOutsideUnit,
		pid:     4123,
		cgroup:  "/system.slice/manual-vpp.service",
	}
	msg, fix, detail := formatOutsideUnitDiagnostic(c, "ze-vpp@26.50.32.service", "/run/ze-vpp/api.sock", errors.New("cgroup mismatch"))
	report.RaiseWarningFix(processReportSource, doctorVPPOutsideUnitCode, componentVPP, msg, fix, detail)

	diags := vppUnitDoctorCheck().Check(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 || diags[0].Code != doctorVPPOutsideUnitCode {
		t.Fatalf("got diagnostics %+v, want single %s", diags, doctorVPPOutsideUnitCode)
	}
	for _, want := range []string{"4123", "/system.slice/manual-vpp.service", "ze-vpp@26.50.32.service", "start-record", "out of date"} {
		if !strings.Contains(diags[0].Message, want) {
			t.Fatalf("message %q missing %q", diags[0].Message, want)
		}
	}
	if strings.Contains(diags[0].Message, "/proc/") || strings.Contains(diags[0].Message, "/exe") {
		t.Fatalf("message %q leaked /proc/<pid>/exe", diags[0].Message)
	}
	if want := "sudo kill 4123 && tail --pid=4123 -f /dev/null && sudo systemctl start ze-vpp@26.50.32.service"; diags[0].Fix != want {
		t.Fatalf("Fix = %q, want %s", diags[0].Fix, want)
	}
}

// VALIDATES: D-5, D-10 -- extended vpp-unit check for doctor-vpp-not-ours reports
// PID, socket path, cgroup/unit, start-record/manifest status, D-5 refusal to
// program or signal, and exact fix, never reading or naming /proc/<pid>/exe.
// PREVENTS: opaque foreign-VPP diagnostics or hints that rely on /proc/<pid>/exe.
func TestNotOursDoctorNamesStartRecordAndFix(t *testing.T) {
	t.Cleanup(clearUnitIdentityReports)
	clearUnitIdentityReports()

	c := peerIdentityClassification{
		verdict: peerIdentityNotOurs,
		pid:     9876,
		cgroup:  "/system.slice/upstream-vpp.service",
		record: StartRecord{
			ManifestSHA256: "deadbeef",
		},
	}
	msg, fix, detail := formatNotOursDiagnostic(c, "/run/ze-vpp/api.sock", "/run/ze-vpp/start-record", "ze-vpp@26.50.32.service", errors.New("manifest digest mismatch"))
	report.RaiseWarningFix(processReportSource, doctorVPPNotOursCode, componentVPP, msg, fix, detail)

	diags := vppUnitDoctorCheck().Check(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 || diags[0].Code != doctorVPPNotOursCode {
		t.Fatalf("got diagnostics %+v, want single %s", diags, doctorVPPNotOursCode)
	}
	for _, want := range []string{"9876", "/run/ze-vpp/api.sock", "/system.slice/upstream-vpp.service", "/run/ze-vpp/start-record", "deadbeef", "never programs or signals"} {
		if !strings.Contains(diags[0].Message, want) {
			t.Fatalf("message %q missing %q", diags[0].Message, want)
		}
	}
	if strings.Contains(diags[0].Message, "/proc/") || strings.Contains(diags[0].Message, "/exe") {
		t.Fatalf("message %q leaked /proc/<pid>/exe", diags[0].Message)
	}
	if !strings.Contains(diags[0].Fix, "upstream-vpp.service") {
		t.Fatalf("Fix = %q, want unit name upstream-vpp.service", diags[0].Fix)
	}
}

// VALIDATES: D-10, D-12 -- vpp-port-absent reports each absent configured port
// with name, selector, preserved Since timestamp, and auto-bind explanation,
// and clears cleanly when bound.
// PREVENTS: silent late-port wait with no doctor visibility or stale entries after bind.
func TestPortAbsentDoctorNamesPort(t *testing.T) {
	t.Cleanup(func() { SetAbsentPorts(nil) })
	SetAbsentPorts(nil)

	prevNow := recoveryDoctorNowFn
	t.Cleanup(func() { recoveryDoctorNowFn = prevNow })
	t0 := time.Unix(1700001000, 0).UTC()
	recoveryDoctorNowFn = func() time.Time { return t0 }

	SetAbsentPorts([]AbsentPortStatus{
		{Name: "wan1", Selector: "match mac 02:00:00:00:00:02"},
		{Name: "wan0", Selector: "os-name eth0"},
	})
	// Advancing clock should preserve initial Since timestamp for remaining ports.
	recoveryDoctorNowFn = func() time.Time { return t0.Add(30 * time.Second) }
	SetAbsentPorts([]AbsentPortStatus{
		{Name: "wan0", Selector: "os-name eth0"},
	})

	diags := vppPortAbsentDoctorCheck().Check(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 || diags[0].Code != doctorVPPPortAbsentCode {
		t.Fatalf("got diagnostics %+v, want single %s", diags, doctorVPPPortAbsentCode)
	}
	for _, want := range []string{"wan0", "os-name eth0", t0.UTC().Format(time.RFC3339), "binds and brings it up automatically"} {
		if !strings.Contains(diags[0].Message, want) {
			t.Fatalf("message %q missing %q", diags[0].Message, want)
		}
	}

	SetAbsentPorts(nil)
	if diags := vppPortAbsentDoctorCheck().Check(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("expected nil diagnostics after SetAbsentPorts(nil), got %+v", diags)
	}
}

// VALIDATES: D-1, D-9, D-10 -- vpp-start-method covers exec caps and memlock warning
// (< 256 MiB without CAP_IPC_LOCK), systemd User=/signal-0, RestartUSec > deadline,
// and ze.service coupling, while deferring unit-missing/control faults to vpp-unit.
// PREVENTS: duplicate unit findings or unflagged start-method prerequisites.
func TestStartMethodDoctorChecks(t *testing.T) {
	prevMode := forcedVPPSystemdModeFn
	prevRoot := forcedVPPSystemdRootFn
	prevUnit := forcedVPPUnitNameFn
	prevShow := showVPPUnitPropsFn
	prevEuid := vppEuidFn
	prevUser := vppCurrentUserFn
	prevSignal := probeLiveVPPSignalFn
	prevCaps := checkExecVPPCapsFn
	prevMemlock := checkExecVPPMemlockFn
	t.Cleanup(func() {
		forcedVPPSystemdModeFn = prevMode
		forcedVPPSystemdRootFn = prevRoot
		forcedVPPUnitNameFn = prevUnit
		showVPPUnitPropsFn = prevShow
		vppEuidFn = prevEuid
		vppCurrentUserFn = prevUser
		probeLiveVPPSignalFn = prevSignal
		checkExecVPPCapsFn = prevCaps
		checkExecVPPMemlockFn = prevMemlock
	})

	chk := vppStartMethodDoctorCheck()
	tree := enabledManagedVPPTree()

	t.Run("defers to vpp-unit when template unit or polkit missing", func(t *testing.T) {
		setupSystemdDoctorTestRoot(t, false, false, "pkcheck version 124\n", nil)
		checkExecVPPCapsFn = func() error { return errors.New("should not run under systemd") }
		if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
			t.Fatalf("got duplicate diagnostics %+v when unit missing, want nil", diags)
		}

		setupSystemdDoctorTestRoot(t, true, false, "pkcheck version 124\n", nil)
		if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
			t.Fatalf("got duplicate diagnostics %+v when polkit missing, want nil", diags)
		}
	})

	t.Run("systemd User mismatch, RestartUSec > deadline, signal-0 failure, and ze.service coupling", func(t *testing.T) {
		setupSystemdDoctorTestRoot(t, true, true, "pkcheck version 124\n", nil)
		forcedVPPUnitNameFn = func() string { return "ze-vpp@26.50.32.service" }
		vppEuidFn = func() int { return 1000 }
		vppCurrentUserFn = func() (string, error) { return "ze", nil }
		probeLiveVPPSignalFn = func() error { return syscall.EPERM }
		showVPPUnitPropsFn = func(_ context.Context, unit string, _ ...string) (systemdunit.Properties, error) {
			if unit == vppZEUnitName {
				return systemdunit.ParseProperties([]byte("LoadState=loaded\nRequires=ze-vpp@26.50.32.service\nPartOf=ze-vpp@26.50.32.service\n")), nil
			}
			return systemdunit.ParseProperties([]byte("LoadState=loaded\nUser=root\nRestartUSec=150s\n")), nil
		}

		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 4 {
			t.Fatalf("got %d diagnostics (%+v), want 4 (signal-0, User=, RestartUSec, ze.service coupling)", len(diags), diags)
		}
		var joined strings.Builder
		for _, d := range diags {
			if d.Code != doctorVPPStartMethodCode {
				t.Fatalf("unexpected code %q, want %q", d.Code, doctorVPPStartMethodCode)
			}
			joined.WriteString(d.Message)
			joined.WriteByte('\n')
		}
		allMsg := joined.String()
		for _, want := range []string{"signal", "User=root", "RestartUSec", "Requires=/PartOf="} {
			if !strings.Contains(allMsg, want) {
				t.Fatalf("diagnostics %q missing %q", allMsg, want)
			}
		}

		// Clean systemd configuration and errSignalProbeUnsupported pass silently.
		probeLiveVPPSignalFn = func() error { return errSignalProbeUnsupported }
		showVPPUnitPropsFn = func(_ context.Context, unit string, _ ...string) (systemdunit.Properties, error) {
			if unit == vppZEUnitName {
				return systemdunit.ParseProperties([]byte("LoadState=loaded\n")), nil
			}
			return systemdunit.ParseProperties([]byte("LoadState=loaded\nUser=ze\nRestartUSec=5s\n")), nil
		}
		if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
			t.Fatalf("expected clean systemd config to return nil, got %+v", diags)
		}
	})

	t.Run("exec mode reports missing capabilities and RLIMIT_MEMLOCK < 256 MiB", func(t *testing.T) {
		forcedVPPSystemdModeFn = func() string { return "off" }
		checkExecVPPCapsFn = func() error {
			return opererr.New("VPP direct child supervision lacks CAP_NET_ADMIN", "Required for DPDK", "sudo setcap cap_net_admin,cap_net_raw+ep /usr/bin/ze")
		}
		checkExecVPPMemlockFn = func() (bool, uint64, error) {
			return false, 64 * 1024 * 1024, nil
		}
		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 2 {
			t.Fatalf("got %d diagnostics (%+v), want 2 (caps + memlock)", len(diags), diags)
		}
		if diags[0].Severity != diagnostic.SeverityError || diags[1].Severity != diagnostic.SeverityWarning {
			t.Fatalf("unexpected severities: %+v", diags)
		}
		if !strings.Contains(diags[1].Message, "256 MiB") || !strings.Contains(diags[1].Fix, "--ulimit memlock=-1") {
			t.Fatalf("unexpected memlock warning: %+v", diags[1])
		}

		// With CAP_IPC_LOCK or RLIMIT_MEMLOCK >= 256 MiB and valid caps, check stays silent.
		checkExecVPPCapsFn = func() error { return nil }
		checkExecVPPMemlockFn = func() (bool, uint64, error) { return true, 64 * 1024, nil }
		if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
			t.Fatalf("expected CAP_IPC_LOCK to clear memlock warning, got %+v", diags)
		}
		checkExecVPPMemlockFn = func() (bool, uint64, error) { return false, 256 * 1024 * 1024, nil }
		if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
			t.Fatalf("expected 256 MiB RLIMIT_MEMLOCK to clear warning, got %+v", diags)
		}
	})
}

// VALIDATES: Integration checklist -- VPP failure lifecycle Prometheus metrics
// record losses by cause, restarts by method and starter, adoptions, withdrawals
// by reason, and active lifecycle state gauge.
// PREVENTS: broken or unlabelled Prometheus lifecycle counters/gauges.
func TestLifecycleMetricsRecorded(t *testing.T) {
	oldReg := metricsRegPtr.Load()
	reg := newTestRegistry()
	var regIface metrics.Registry = reg
	metricsRegPtr.Store(&regIface)
	t.Cleanup(func() { metricsRegPtr.Store(oldReg) })
	if activeLifecycleMetrics() == nil {
		t.Fatal("expected initialized lifecycle metrics registry")
	}

	evs := captureVPPEvents(t)
	s := RecoverySettings{
		AliveTime:    2,
		VerifyTime:   5,
		Deadline:     30,
		LongReadTime: 10,
		CrashLoop:    CrashLoopSettings{Count: 2, Window: 60},
	}
	m := newLifecycleTestManager(t, s)
	clock := newFakeLifecycleClock(time.Unix(20000, 0))

	lease1, _ := newSignalTestLease(t, 8101)
	lease1Adopted, desc1Adopted := newSignalTestLease(t, 8101)
	lease2, _ := newSignalTestLease(t, 8102)
	loss1 := make(chan error, 1)
	loss1Adopted := make(chan error, 1)
	loss2 := make(chan error, 1)
	var starts atomic.Int32
	var adoptCalls atomic.Int32

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, "", lifecycleOps{
			now: clock.Now,
			waitDuration: func(waitCtx context.Context, d time.Duration) error {
				if d <= 0 {
					d = time.Millisecond
				}
				clock.Advance(d)
				return waitCtx.Err()
			},
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				n := starts.Add(1)
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				if n == 1 {
					return &activeVPPInstance{lease: lease1, exited: make(chan error, 1), lossCh: loss1}, nil
				}
				return &activeVPPInstance{lease: lease2, exited: make(chan error, 1), lossCh: loss2}, nil
			},
			reconnectSameProcess: func(_ context.Context, _ *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error) {
				if adoptCalls.Add(1) == 1 {
					m.emitEvent(vppevents.EventAdopted)
					m.ready = true
					return lease1Adopted, nil, loss1Adopted, nil
				}
				return nil, nil, nil, errors.New("verify failed on second loss")
			},
			checkRecoveryEnd: func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventConnected) &&
			reg.gaugeVecs["ze_vpp_lifecycle_state"].get(LifecycleReady.String()) == 1
	})

	// Trigger alive-test loss -> form (1) adoption.
	aliveLossErr := &connectionLossError{cause: vppevents.LossCauseAliveTest, err: context.DeadlineExceeded}
	loss1 <- aliveLossErr
	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventAdopted)
	})

	// Trigger process-exit -> restart 2 -> alive-test loss -> crash-loop withdrawal.
	desc1Adopted.markDead()
	loss1Adopted <- errors.New("process exited")
	waitUntilCondition(t, func() bool { return starts.Load() >= 2 })
	loss2 <- aliveLossErr
	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventWithdrawn)
	})

	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("runLifecycleWithOps error: %v", err)
	}

	if got := reg.counterVecs["ze_vpp_losses_total"].get(vppevents.LossCauseAliveTest); got != 2 {
		t.Fatalf("ze_vpp_losses_total{cause=alive-test} = %v, want 2", got)
	}
	if got := reg.counterVecs["ze_vpp_losses_total"].get(vppevents.LossCauseProcessExit); got != 1 {
		t.Fatalf("ze_vpp_losses_total{cause=process-exit} = %v, want 1", got)
	}
	if got := reg.counters["ze_vpp_adoptions_total"].get(); got != 1 {
		t.Fatalf("ze_vpp_adoptions_total = %v, want 1", got)
	}
	if got := reg.counterVecs["ze_vpp_restarts_total"].get(string(StartMethodExec), vppStarterZe); got < 1 {
		t.Fatalf("ze_vpp_restarts_total{method=exec,starter=ze} = %v, want >= 1", got)
	}
	if got := reg.counterVecs["ze_vpp_withdrawals_total"].get(vppevents.WithdrawReasonCrashLoop); got != 1 {
		t.Fatalf("ze_vpp_withdrawals_total{reason=crash-loop} = %v, want 1", got)
	}

	// Verify systemd tracker records systemd-initiated unseen restarts cleanly.
	tracker := newSystemdUnitTracker()
	restarts := &restartWindow{}
	tracker.observeConnected(systemdunit.ParseProperties([]byte("InvocationID=inv-1\nNRestarts=1\n")))
	added := tracker.syncUnseenRestarts(systemdunit.ParseProperties([]byte("NRestarts=3\n")), clock.Now(), time.Minute, restarts)
	for range added {
		recordVPPRestartMetric(string(StartMethodSystemd), vppStarterSystemd)
	}
	if got := reg.counterVecs["ze_vpp_restarts_total"].get(string(StartMethodSystemd), vppStarterSystemd); got != 2 {
		t.Fatalf("ze_vpp_restarts_total{method=systemd,starter=systemd} = %v, want 2", got)
	}
}

// VALIDATES: AC-4 (Decision C-4) -- ops.runOnce exit updates vpp-recovery status
// and emits doctor-vpp-recovery (clearing on shutdown), and interface backend
// vpp with non-running vpp emits doctor-vpp-recovery with Fix while silent when
// running or kernel backend.
func TestDoctorVPPRecoveryRunOnceAndStopped(t *testing.T) {
	t.Cleanup(clearRecoveryDoctorStatus)
	clearRecoveryDoctorStatus()

	prevRuntimeActive := vppRuntimeActiveFn
	t.Cleanup(func() { vppRuntimeActiveFn = prevRuntimeActive })

	chk := vppRecoveryDoctorCheck()

	// Part 1: interface backend vpp with non-running vpp component.
	vppRuntimeActiveFn = func() bool { return false }

	vppDisabledTree := config.NewTree()
	vppDisabledTree.GetOrCreateContainer("interface").Set("backend", componentVPP)
	diags := chk.Check(diagnostic.DoctorCheckContext{Tree: vppDisabledTree})
	if len(diags) != 1 || diags[0].Code != doctorVPPRecoveryCode || diags[0].Severity != diagnostic.SeverityError {
		t.Fatalf("disabled vpp under backend vpp: diags = %+v, want single error %s", diags, doctorVPPRecoveryCode)
	}
	if diags[0].Fix != "set vpp enabled true" {
		t.Fatalf("disabled vpp Fix = %q, want %q", diags[0].Fix, "set vpp enabled true")
	}

	vppEnabledStoppedTree := config.NewTree()
	vppEnabledStoppedTree.GetOrCreateContainer("interface").Set("backend", componentVPP)
	vppEnabledStoppedTree.GetOrCreateContainer(componentVPP).Set("enabled", yangTrue)
	diags = chk.Check(diagnostic.DoctorCheckContext{Tree: vppEnabledStoppedTree})
	if len(diags) != 1 || diags[0].Code != doctorVPPRecoveryCode || diags[0].Severity != diagnostic.SeverityError {
		t.Fatalf("enabled stopped vpp: diags = %+v, want single error %s", diags, doctorVPPRecoveryCode)
	}
	if strings.TrimSpace(diags[0].Fix) == "" || diags[0].Fix == "set vpp enabled true" {
		t.Fatalf("enabled stopped vpp Fix = %q, want diagnostic remediation command", diags[0].Fix)
	}

	// Silent when kernel backend or when vpp runtime is active.
	kernelTree := config.NewTree()
	kernelTree.GetOrCreateContainer("interface").Set("backend", "kernel")
	if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: kernelTree}); len(diags) != 0 {
		t.Fatalf("kernel backend: diags = %+v, want nil", diags)
	}
	vppRuntimeActiveFn = func() bool { return true }
	if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: vppEnabledStoppedTree}); len(diags) != 0 {
		t.Fatalf("active vpp runtime: diags = %+v, want nil", diags)
	}

	// Part 2: ops.runOnce unexpected exit updates vpp-recovery status and clears on cancel.
	s := &VPPSettings{
		Enabled:   true,
		APISocket: "/run/ze-vpp/test-api.sock",
		Memory:    MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
		Stats:     StatsSettings{SegmentSize: "512M", SocketPath: "/run/ze-vpp/test-stats.sock", PollInterval: 30},
	}
	mgr := NewVPPManager(s, t.TempDir(), "/bin/false")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	exited := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- mgr.runWithOps(ctx, managerRunOps{
			bindAll:   func([]DPDKInterface) error { return nil },
			unbindAll: func() error { return nil },
			runOnce: func(runCtx context.Context, _ string) error {
				select {
				case exited <- struct{}{}:
				default:
				}
				if runCtx.Err() != nil {
					return runCtx.Err()
				}
				return errors.New("vpp crashed")
			},
		})
	}()

	select {
	case <-exited:
	case err := <-done:
		t.Fatalf("runWithOps returned before runOnce: %v", err)
	}
	waitUntilCondition(t, func() bool {
		diags := chk.Check(diagnostic.DoctorCheckContext{})
		return len(diags) == 1 &&
			diags[0].Code == doctorVPPRecoveryCode &&
			strings.Contains(diags[0].Message, "vpp crashed")
	})

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("runWithOps on cancel = %v, want nil", err)
	}
	if diags := chk.Check(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("after shutdown: diags = %+v, want nil", diags)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-18 -- IsWithdrawn reports true
// from before EventWithdrawn through the stabilizing wait, clears before
// EventRecovered is delivered, and clears on manager shutdown.
// PREVENTS: a newly started interface monitor racing between withdrawal and
// recovery and staying silent forever.
func TestWithdrawnIsPublishedForTheWholeWait(t *testing.T) {
	t.Cleanup(clearRecoveryDoctorStatus)
	clearRecoveryDoctorStatus()

	s := RecoverySettings{
		AliveTime:    2,
		VerifyTime:   5,
		Deadline:     10,
		LongReadTime: 10,
		CrashLoop:    CrashLoopSettings{Count: 2, Window: 60},
	}
	m := newLifecycleTestManager(t, s)
	clock := newFakeLifecycleClock(time.Unix(30000, 0))

	var sawWithdrawn atomic.Bool
	var withdrawnAtWithdrawn atomic.Bool
	var withdrawnAtReconnected atomic.Bool
	withdrawnAtRecovered := atomic.Bool{}
	withdrawnAtRecovered.Store(true)
	gotWithdrawnEv := make(chan struct{})
	gotReconnectedEv := make(chan struct{})
	gotRecoveredEv := make(chan struct{})
	stabilizingEntered := make(chan struct{})
	releaseStabilizing := make(chan struct{})

	prevBus := getEventBus()
	t.Cleanup(func() { setVPPEventBus(prevBus) })
	setVPPEventBus(runtimeStatsTestBus{emit: func(ns, ev string, _ any) {
		if ns != vppevents.Namespace {
			return
		}
		switch ev {
		case vppevents.EventWithdrawn:
			sawWithdrawn.Store(true)
			withdrawnAtWithdrawn.Store(IsWithdrawn())
			select {
			case <-gotWithdrawnEv:
			default:
				close(gotWithdrawnEv)
			}
		case vppevents.EventReconnected:
			if sawWithdrawn.Load() {
				withdrawnAtReconnected.Store(IsWithdrawn())
				select {
				case <-gotReconnectedEv:
				default:
					close(gotReconnectedEv)
				}
			}
		case vppevents.EventRecovered:
			withdrawnAtRecovered.Store(IsWithdrawn())
			select {
			case <-gotRecoveredEv:
			default:
				close(gotRecoveredEv)
			}
		}
	}})

	lease1, _ := newSignalTestLease(t, 8201)
	lease2, _ := newSignalTestLease(t, 8202)
	loss1 := make(chan error, 1)
	var starts atomic.Int32

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, "", lifecycleOps{
			now: clock.Now,
			waitDuration: func(waitCtx context.Context, d time.Duration) error {
				if snapshotRecoveryDoctorStatus().state == LifecycleStabilizing {
					select {
					case <-stabilizingEntered:
					default:
						close(stabilizingEntered)
					}
					select {
					case <-releaseStabilizing:
					case <-waitCtx.Done():
						return waitCtx.Err()
					}
					clock.Advance(d)
					return nil
				}
				if d <= 0 {
					d = time.Millisecond
				}
				clock.Advance(d)
				return nil
			},
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				n := starts.Add(1)
				if n == 1 {
					m.emitEvent(readyEvent)
					m.ready = true
					m.notifyStartup(nil)
					return &activeVPPInstance{lease: lease1, exited: make(chan error, 1), lossCh: loss1}, nil
				}
				if !sawWithdrawn.Load() {
					return nil, errors.New("restart failed before withdrawal")
				}
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				return &activeVPPInstance{lease: lease2, exited: make(chan error, 1), lossCh: make(chan error, 1)}, nil
			},
			reconnectSameProcess: func(context.Context, *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error) {
				return nil, nil, nil, errors.New("verify failed")
			},
			checkRecoveryEnd: func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool { return starts.Load() >= 1 && snapshotRecoveryDoctorStatus().state == LifecycleReady })
	loss1 <- &connectionLossError{cause: vppevents.LossCauseAliveTest, err: context.DeadlineExceeded}

	select {
	case <-gotWithdrawnEv:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for EventWithdrawn")
	}
	if !withdrawnAtWithdrawn.Load() {
		t.Fatal("IsWithdrawn() was false when EventWithdrawn was delivered")
	}

	select {
	case <-gotReconnectedEv:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for EventReconnected")
	}
	if !withdrawnAtReconnected.Load() {
		t.Fatal("IsWithdrawn() was false when EventReconnected was delivered")
	}

	select {
	case <-stabilizingEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for LifecycleStabilizing")
	}
	if !IsWithdrawn() {
		t.Fatal("IsWithdrawn() became false during LifecycleStabilizing wait")
	}
	close(releaseStabilizing)

	select {
	case <-gotRecoveredEv:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for EventRecovered")
	}
	if withdrawnAtRecovered.Load() {
		t.Fatal("IsWithdrawn() was still true when EventRecovered was delivered")
	}
	if IsWithdrawn() {
		t.Fatal("IsWithdrawn() remained true after EventRecovered")
	}

	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("runLifecycleWithOps error: %v", err)
	}
	if IsWithdrawn() {
		t.Fatal("IsWithdrawn() remained true after manager stop")
	}
}
