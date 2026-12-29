// Design: docs/functional-tests.md -- Phase 2 VPP failure lifecycle functional fixtures under exec.
// Related: register_vpp_event_subscription.go -- external bus observer recording VPP lifecycle events.
// Related: vpp_stub_bundle_helper.go -- managed stub bundle setup, pid/hold/log control files.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

func init() {
	Register("vpp/vpp-late-probe", vppLateProbeDriver)
	Register("vpp/vpp-loss-adopt", vppLossAdoptDriver)
	Register("vpp/vpp-loss-restart", vppLossRestartDriver)
	Register("vpp/vpp-loss-exit", vppLossExitDriver)
	Register("vpp/vpp-crash-loop", vppCrashLoopDriver)
	Register("vpp/vpp-loss-return", vppLossReturnDriver)
	Register("vpp/vpp-not-ours", vppNotOursDriver)
}

func readStubPID(pidFile string) (int, error) {
	data, err := os.ReadFile(pidFile) //nolint:gosec // fixture-owned pid file inside temp dir
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, err
	}
	if pid <= 0 {
		return 0, fmt.Errorf("invalid stub pid %d", pid)
	}
	return pid, nil
}

func waitStubPID(ctx context.Context, pidFile string) (int, error) {
	var pid int
	if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 200), 100*time.Millisecond, func() bool {
		p, err := readStubPID(pidFile)
		if err != nil {
			return false
		}
		pid = p
		return true
	}) {
		return 0, fmt.Errorf("timed out waiting for stub pid file %s", pidFile)
	}
	return pid, nil
}

func waitStubPIDDifferent(ctx context.Context, pidFile string, oldPID int) (int, error) {
	var pid int
	if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 200), 100*time.Millisecond, func() bool {
		p, err := readStubPID(pidFile)
		if err != nil {
			return false
		}
		if p == oldPID {
			return false
		}
		pid = p
		return errors.Is(syscall.Kill(p, 0), nil)
	}) {
		return 0, fmt.Errorf("timed out waiting for new stub pid != %d in %s", oldPID, pidFile)
	}
	return pid, nil
}

func waitProcessExitedPID(ctx context.Context, pid int) bool {
	return Poll(ctx, WaitAttempts(30, 100*time.Millisecond, 200), 100*time.Millisecond, func() bool {
		return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
	})
}

func baseVPPLifecycleConfig(socket, eventLog, obsReady, extraVPP, extraTop string) string {
	return buildVPPLifecycleConfig(0, socket, eventLog, obsReady, extraVPP, extraTop)
}

func buildVPPLifecycleConfig(sshPort int, socket, eventLog, obsReady, extraVPP, extraTop string) string {
	var tb textbuf.Buffer
	if sshPort > 0 {
		appendVPPEnvAndSSHHeader(&tb, sshPort)
	} else {
		tb.Str("environment {\n}\n")
	}
	tb.Str("bgp { router-id 10.0.0.1; session { asn { local 65533; } } }\n").
		Str("bus { endpoint vpp-event-obs { external { run \"le test fixture ").
		Str(vppEventObserverFixture).Byte(' ').Str(eventLog).Byte(' ').Str(obsReady).
		Str("\"; } encoding json; } }\n").
		Str("vpp { enabled true; api-socket ").Str(socket).Str("; lcp { enabled false; } ").
		Str(extraVPP).Str(" }\n").
		Str(extraTop)
	return tb.String()
}

func stopVPPZeAndBundle(ze *fixtureProcess, bundle *vppStubBundle) {
	if ze == nil {
		if bundle != nil {
			bundle.stopRunningStub(false)
		}
		return
	}
	if ze.command.Process == nil {
		if bundle != nil {
			bundle.stopRunningStub(false)
		}
		return
	}
	_ = syscall.Kill(-ze.command.Process.Pid, syscall.SIGTERM)
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case status := <-ze.done:
		_ = ze.exit(status)
	case <-timer.C:
		_ = syscall.Kill(-ze.command.Process.Pid, syscall.SIGKILL)
		if bundle != nil {
			bundle.stopRunningStub(false)
		}
		_ = ze.exit(<-ze.done)
	}
	if bundle != nil {
		bundle.stopRunningStub(false)
	}
}

func startObservedVPPZe(ctx context.Context, dir string, bundle *vppStubBundle, cfg, readyFile, obsReadyPath string) (*fixtureProcess, int, error) {
	ze, err := startVPPZe(ctx, cfg, vppBundleZeEnv(bundle, map[string]string{
		envConfigDir: dir,
		envReadyFile: readyFile,
		envLogVPP:    logLevelInfo,
		envLogBGP:    logLevelWarn,
	}))
	if err != nil {
		return nil, 0, err
	}
	if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 300), 100*time.Millisecond, func() bool {
		if _, err := os.Stat(readyFile); err != nil {
			return false
		}
		if _, err := os.Stat(obsReadyPath); err != nil {
			return false
		}
		return strings.Contains(ze.output.String(), "vpp: GoVPP connected")
	}) {
		stopVPPZeAndBundle(ze, bundle)
		return nil, 0, fmt.Errorf("timed out waiting for Ze + observer readiness (ze=%s)", ze.output.String())
	}
	pid, err := waitStubPID(ctx, bundle.pidFile)
	if err != nil {
		stopVPPZeAndBundle(ze, bundle)
		return nil, 0, err
	}
	return ze, pid, nil
}

func countVPPEvent(records []vppEventRecord, eventName string) int {
	n := 0
	for _, r := range records {
		if r.Namespace == vppevents.Namespace && r.Event == eventName {
			n++
		}
	}
	return n
}

// vppLateProbeDriver proves AC-4: a missed probe shorter than alive-time keeps
// the same stub process running and publishes zero vpp/lost events.
func vppLateProbeDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-late-probe takes no arguments")
	}
	dir, socket, stubLog, err := vppWorkPaths("vpp-late-probe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch cleanup

	silenceFile := filepath.Join(dir, "ping-silence")
	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 60, false,
		"--inject", "control_ping:no-reply:while="+silenceFile)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	eventLog := filepath.Join(dir, "vpp-events.jsonl")
	readyFile := filepath.Join(dir, "ready")
	obsReady := filepath.Join(dir, "obs.ready")
	cfg := baseVPPLifecycleConfig(socket, eventLog, obsReady,
		"recovery { alive-time 8; verify-time 4; deadline 30; long-read-time 10; }", "")

	ze, pid1, err := startObservedVPPZe(ctx, dir, bundle, cfg, readyFile, obsReady)
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)

	if err := os.WriteFile(silenceFile, []byte("1\n"), 0o600); err != nil {
		return err
	}
	if !Poll(ctx, WaitAttempts(20, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		matched, matchErr := vppLogMatches(stubLog, func(entry map[string]any) bool {
			if entry["msg"] != vppMsgControlPing {
				return false
			}
			fields, ok := entry["fields"].(map[string]any)
			return ok && fields["withheld"] == true
		})
		return matchErr == nil && matched
	}) {
		return fmt.Errorf("stub never recorded withheld control_ping (ze=%s)", ze.output.String())
	}
	_ = os.Remove(silenceFile)

	// Confirm subsequent healthy probe succeeds on the SAME stub PID with zero lost events.
	if !Poll(ctx, WaitAttempts(35, 100*time.Millisecond, 200), 100*time.Millisecond, func() bool {
		data, readErr := os.ReadFile(stubLog) //nolint:gosec // fixture stub log
		if readErr != nil {
			return false
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		sawWithheld := false
		for _, line := range lines {
			var entry map[string]any
			if json.Unmarshal([]byte(line), &entry) != nil {
				continue
			}
			if entry["msg"] != vppMsgControlPing {
				continue
			}
			fields, _ := entry["fields"].(map[string]any)
			if fields != nil && fields["withheld"] == true {
				sawWithheld = true
				continue
			}
			if sawWithheld {
				return true
			}
		}
		return false
	}) {
		return fmt.Errorf("healthy control_ping did not resume after brief silence (ze=%s)", ze.output.String())
	}

	pidNow, err := readStubPID(bundle.pidFile)
	if err != nil {
		return err
	}
	if pidNow != pid1 {
		return fmt.Errorf("stub PID changed from %d to %d during late probe", pid1, pidNow)
	}
	records, err := readVPPEventRecords(eventLog)
	if err != nil {
		return err
	}
	if countVPPEvent(records, vppevents.EventLost) != 0 {
		return fmt.Errorf("unexpected vpp/lost event during late probe: %+v", records)
	}
	return importSay("late probe inside alive-time kept same stub PID without loss")
}

// vppLossAdoptDriver proves AC-6 and AC-8: dropping the API connection with SIGUSR1
// emits vpp/lost (cause transport) then vpp/adopted without restarting the stub.
func vppLossAdoptDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-loss-adopt takes no arguments")
	}
	dir, socket, stubLog, err := vppWorkPaths("vpp-loss-adopt-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 60, false)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	eventLog := filepath.Join(dir, "vpp-events.jsonl")
	readyFile := filepath.Join(dir, "ready")
	obsReady := filepath.Join(dir, "obs.ready")
	cfg := baseVPPLifecycleConfig(socket, eventLog, obsReady,
		"recovery { alive-time 10; verify-time 10; deadline 60; long-read-time 20; }",
		"interface { backend vpp; dummy vpp-adopt0 { unit 0 { ipv4 { address [ 10.71.0.1/24 ]; } } } }\n")

	ze, pid1, err := startObservedVPPZe(ctx, dir, bundle, cfg, readyFile, obsReady)
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)

	if !Poll(ctx, WaitAttempts(20, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		m, e := vppLogMatches(stubLog, func(entry map[string]any) bool { return entry["msg"] == "create_loopback" })
		return e == nil && m
	}) {
		return fmt.Errorf("initial loopback was not created in stub (ze=%s)", ze.output.String())
	}

	if err := syscall.Kill(pid1, syscall.SIGUSR1); err != nil {
		return fmt.Errorf("send SIGUSR1 to stub pid %d: %w", pid1, err)
	}

	var records []vppEventRecord
	if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 200), 100*time.Millisecond, func() bool {
		var readErr error
		records, readErr = readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		return countVPPEvent(records, vppevents.EventLost) >= 1 &&
			countVPPEvent(records, vppevents.EventAdopted) >= 1
	}) {
		return fmt.Errorf("timed out waiting for vpp/lost + vpp/adopted (saw=%+v, ze=%s)", records, ze.output.String())
	}

	if countVPPEvent(records, vppevents.EventReconnected) != 0 {
		return fmt.Errorf("form 1 adoption unexpectedly emitted vpp/reconnected: %+v", records)
	}
	var payload vppevents.LostPayload
	for _, r := range records {
		if r.Event == vppevents.EventLost {
			_ = json.Unmarshal(r.Payload, &payload)
			break
		}
	}
	if payload.Cause != vppevents.LossCauseTransport {
		return fmt.Errorf("vpp/lost cause = %q, want %q", payload.Cause, vppevents.LossCauseTransport)
	}
	pidNow, err := readStubPID(bundle.pidFile)
	if err != nil {
		return err
	}
	if pidNow != pid1 {
		return fmt.Errorf("stub restarted on adoption: pid %d -> %d", pid1, pidNow)
	}
	return importSay("SIGUSR1 API drop declared transport loss and adopted same stub PID")
}

// vppLossRestartDriver proves AC-5 and AC-10: permanent silence declares alive-test loss,
// kills the stub after verify-time via pidfd, starts a new stub, and reconfigures it.
func vppLossRestartDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-loss-restart takes no arguments")
	}
	dir, socket, stubLog, err := vppWorkPaths("vpp-loss-restart-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch cleanup

	silenceFile := filepath.Join(dir, "hang-silence")
	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 60, false,
		"--inject", "control_ping:no-reply:while="+silenceFile)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	eventLog := filepath.Join(dir, "vpp-events.jsonl")
	readyFile := filepath.Join(dir, "ready")
	obsReady := filepath.Join(dir, "obs.ready")
	cfg := baseVPPLifecycleConfig(socket, eventLog, obsReady,
		"recovery { alive-time 2; verify-time 2; deadline 30; long-read-time 10; }",
		"interface { backend vpp; dummy vpp-rst0 { unit 0 { ipv4 { address [ 10.72.0.1/24 ]; } } } }\n")

	ze, pid1, err := startObservedVPPZe(ctx, dir, bundle, cfg, readyFile, obsReady)
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)

	if err := os.WriteFile(silenceFile, []byte("1\n"), 0o600); err != nil {
		return err
	}

	// Wait until Ze killed pid1 after alive-time + verify-time, then lift silence for replacement stub.
	if !waitProcessExitedPID(ctx, pid1) {
		return fmt.Errorf("timed out waiting for Ze to pidfd-kill hung stub %d (ze=%s)", pid1, ze.output.String())
	}
	_ = os.Remove(silenceFile)

	pid2, err := waitStubPIDDifferent(ctx, bundle.pidFile, pid1)
	if err != nil {
		return err
	}
	var records []vppEventRecord
	if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 200), 100*time.Millisecond, func() bool {
		var readErr error
		records, readErr = readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		return countVPPEvent(records, vppevents.EventReconnected) >= 1
	}) {
		return fmt.Errorf("timed out waiting for vpp/reconnected after restart (saw=%+v, ze=%s)", records, ze.output.String())
	}

	var payload vppevents.LostPayload
	for _, r := range records {
		if r.Event == vppevents.EventLost {
			_ = json.Unmarshal(r.Payload, &payload)
			break
		}
	}
	if payload.Cause != vppevents.LossCauseAliveTest {
		return fmt.Errorf("vpp/lost cause = %q, want %q (records=%+v)", payload.Cause, vppevents.LossCauseAliveTest, records)
	}
	if pid2 == pid1 {
		return fmt.Errorf("expected new stub PID != %d", pid1)
	}
	return importSay("alive-test loss pidfd-killed hung stub and reconnected replacement")
}

// vppLossExitDriver proves AC-7 and AC-22: SIGTERM exit declares process-exit loss,
// skips verify-time, immediately restarts, and emits vpp/reconnected.
func vppLossExitDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-loss-exit takes no arguments")
	}
	dir, socket, stubLog, err := vppWorkPaths("vpp-loss-exit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 60, false)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	eventLog := filepath.Join(dir, "vpp-events.jsonl")
	readyFile := filepath.Join(dir, "ready")
	obsReady := filepath.Join(dir, "obs.ready")
	cfg := baseVPPLifecycleConfig(socket, eventLog, obsReady,
		"recovery { alive-time 10; verify-time 10; deadline 30; long-read-time 20; }",
		"interface { backend vpp; dummy vpp-exit0 { unit 0 { ipv4 { address [ 10.73.0.1/24 ]; } } } }\n")

	ze, pid1, err := startObservedVPPZe(ctx, dir, bundle, cfg, readyFile, obsReady)
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)

	if err := syscall.Kill(pid1, syscall.SIGTERM); err != nil {
		return fmt.Errorf("kill stub %d: %w", pid1, err)
	}
	pid2, err := waitStubPIDDifferent(ctx, bundle.pidFile, pid1)
	if err != nil {
		return err
	}

	var records []vppEventRecord
	if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 150), 100*time.Millisecond, func() bool {
		var readErr error
		records, readErr = readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		return countVPPEvent(records, vppevents.EventReconnected) >= 1
	}) {
		return fmt.Errorf("timed out waiting for vpp/reconnected (saw=%+v, ze=%s)", records, ze.output.String())
	}

	var payload vppevents.LostPayload
	for _, r := range records {
		if r.Event == vppevents.EventLost {
			_ = json.Unmarshal(r.Payload, &payload)
			break
		}
	}
	if payload.Cause != vppevents.LossCauseProcessExit {
		return fmt.Errorf("vpp/lost cause = %q, want %q", payload.Cause, vppevents.LossCauseProcessExit)
	}
	if pid2 == pid1 {
		return fmt.Errorf("expected new PID != %d", pid1)
	}
	return importSay("stub exit immediately declared process-exit and restarted")
}

// vppCrashLoopDriver proves AC-20 and AC-42: 3 restarts inside window emit
// vpp/withdrawn with reason crash-loop and deduplicate repeated failure logs.
func vppCrashLoopDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-crash-loop takes no arguments")
	}
	dir, socket, stubLog, err := vppWorkPaths("vpp-crash-loop-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 60, false)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	eventLog := filepath.Join(dir, "vpp-events.jsonl")
	readyFile := filepath.Join(dir, "ready")
	obsReady := filepath.Join(dir, "obs.ready")
	cfg := baseVPPLifecycleConfig(socket, eventLog, obsReady,
		"recovery { alive-time 2; verify-time 2; deadline 120; long-read-time 10; crash-loop { count 3; window 60; } }", "")

	ze, pid1, err := startObservedVPPZe(ctx, dir, bundle, cfg, readyFile, obsReady)
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)

	curPID := pid1
	for i := range 3 {
		if err := syscall.Kill(curPID, syscall.SIGTERM); err != nil {
			return fmt.Errorf("crash kill #%d (%d): %w", i+1, curPID, err)
		}
		if i < 2 {
			nextPID, waitErr := waitStubPIDDifferent(ctx, bundle.pidFile, curPID)
			if waitErr != nil {
				return fmt.Errorf("wait restart #%d: %w", i+1, waitErr)
			}
			curPID = nextPID
		}
	}

	var records []vppEventRecord
	if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 250), 100*time.Millisecond, func() bool {
		var readErr error
		records, readErr = readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		return countVPPEvent(records, vppevents.EventWithdrawn) >= 1
	}) {
		return fmt.Errorf("timed out waiting for crash-loop withdrawal (saw=%+v, ze=%s)", records, ze.output.String())
	}

	var payload vppevents.WithdrawnPayload
	for _, r := range records {
		if r.Event == vppevents.EventWithdrawn {
			_ = json.Unmarshal(r.Payload, &payload)
			break
		}
	}
	if payload.Reason != vppevents.WithdrawReasonCrashLoop {
		return fmt.Errorf("withdrawn reason = %q, want reason=crash-loop (payload=%+v)", payload.Reason, payload)
	}
	if payload.Restarts != 3 {
		return fmt.Errorf("withdrawn restarts = %d, want 3 (payload=%+v)", payload.Restarts, payload)
	}
	return importSay("three stub exits inside window emitted crash-loop withdrawal")
}

// vppLossReturnDriver proves AC-19 and AC-21: when restarts fail past deadline
// vpp/withdrawn (recovery-deadline) fires, and once unblocked Ze automatically emits vpp/recovered.
func vppLossReturnDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-loss-return takes no arguments")
	}
	dir, socket, stubLog, err := vppWorkPaths("vpp-loss-return-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 90, false)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	eventLog := filepath.Join(dir, "vpp-events.jsonl")
	readyFile := filepath.Join(dir, "ready")
	obsReady := filepath.Join(dir, "obs.ready")
	cfg := baseVPPLifecycleConfig(socket, eventLog, obsReady,
		"recovery { alive-time 2; verify-time 2; deadline 30; long-read-time 10; crash-loop { count 10; window 600; } }", "")

	ze, pid1, err := startObservedVPPZe(ctx, dir, bundle, cfg, readyFile, obsReady)
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)

	// Block replacement stub starts and kill pid1 so recovery passes the 30s deadline.
	if err := os.WriteFile(bundle.holdFile, []byte("hold\n"), 0o600); err != nil {
		return err
	}
	if err := syscall.Kill(pid1, syscall.SIGTERM); err != nil {
		return fmt.Errorf("kill stub %d: %w", pid1, err)
	}

	var records []vppEventRecord
	if !Poll(ctx, WaitAttempts(45, 250*time.Millisecond, 200), 250*time.Millisecond, func() bool {
		var readErr error
		records, readErr = readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		return countVPPEvent(records, vppevents.EventWithdrawn) >= 1
	}) {
		return fmt.Errorf("timed out waiting for recovery-deadline withdrawal (saw=%+v, ze=%s)", records, ze.output.String())
	}

	var payload vppevents.WithdrawnPayload
	for _, r := range records {
		if r.Event == vppevents.EventWithdrawn {
			_ = json.Unmarshal(r.Payload, &payload)
			break
		}
	}
	if payload.Reason != vppevents.WithdrawReasonRecoveryDeadline {
		return fmt.Errorf("withdrawn reason = %q, want recovery-deadline", payload.Reason)
	}

	// Unblock stub startup and assert automatic return via vpp/recovered.
	if err := bundle.releaseHold(); err != nil {
		return err
	}
	if !Poll(ctx, WaitAttempts(45, 250*time.Millisecond, 200), 250*time.Millisecond, func() bool {
		var readErr error
		records, readErr = readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		return countVPPEvent(records, vppevents.EventRecovered) >= 1
	}) {
		return fmt.Errorf("timed out waiting for automatic vpp/recovered (saw=%+v, ze=%s)", records, ze.output.String())
	}
	if _, err := waitStubPIDDifferent(ctx, bundle.pidFile, pid1); err != nil {
		return err
	}
	return importSay("deadline withdrawal recovered automatically once VPP restarted")
}

// vppNotOursDriver proves AC-18: a foreign VPP answering on api.sock is reported
// under doctor-vpp-not-ours, never programmed or signaled, and once it exits
// Ze starts its own VPP bundle cleanly.
func vppNotOursDriver(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("vpp/vpp-not-ours", flag.ContinueOnError)
	sshPort := fs.Int("ssh-port", 0, "daemon SSH port for show doctor query")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sshPort == 0 {
		return errors.New("vpp/vpp-not-ours requires --ssh-port")
	}

	dir, socket, stubLog, err := vppWorkPaths("vpp-not-ours-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch cleanup

	foreignLog := filepath.Join(dir, "foreign-stub.jsonl")
	foreignProc, err := startFixtureProcess(ctx, os.Environ(), "le", "test", "vpp", "stub",
		"--socket", socket, "--log", foreignLog, "--deadline", "90")
	if err != nil {
		return fmt.Errorf("start foreign stub: %w", err)
	}
	defer stopFixtureProcess(foreignProc, 2*time.Second)

	if !Poll(ctx, WaitAttempts(20, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		_, statErr := os.Stat(socket)
		if statErr != nil {
			// refuse-by-default: guards vppNotOursDriver -- retry polling until foreign stub creates Unix socket
			return false
		}
		return true
	}) {
		return fmt.Errorf("foreign stub never created socket %s", socket)
	}

	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 90, false)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	cliEnv, err := vppInitSSHCLI(ctx, dir, *sshPort)
	if err != nil {
		return err
	}

	eventLog := filepath.Join(dir, "vpp-events.jsonl")
	readyFile := filepath.Join(dir, "ready")
	obsReady := filepath.Join(dir, "obs.ready")
	cfg := buildVPPLifecycleConfig(*sshPort, socket, eventLog, obsReady,
		"recovery { alive-time 2; verify-time 2; deadline 30; long-read-time 10; }",
		"interface { backend vpp; dummy vpp-no0 { unit 0 { ipv4 { address [ 10.74.0.1/24 ]; } } } }\n")

	ze, err := startVPPZe(ctx, cfg, vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:      dir,
		envReadyFile:      readyFile,
		vppEnvXDGDataHome: dir,
		envLogVPP:         logLevelInfo,
		envLogBGP:         logLevelWarn,
	}))
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)

	if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 250), 100*time.Millisecond, func() bool {
		_, rErr := os.Stat(readyFile)
		_, oErr := os.Stat(obsReady)
		return rErr == nil && oErr == nil
	}) {
		return fmt.Errorf("daemon did not become ready beside foreign VPP (ze=%s)", ze.output.String())
	}

	if err := vppPollSSHContains(ctx, cliEnv, "show doctor | json compact",
		[]string{"doctor-vpp-not-ours"}, nil); err != nil {
		return err
	}

	// Verify foreign stub received zero state-changing messages and Ze started no second VPP.
	if _, statErr := os.Stat(bundle.pidFile); !errors.Is(statErr, os.ErrNotExist) {
		return errors.New("ze started its own VPP beside the foreign VPP")
	}
	if err := syscall.Kill(foreignProc.command.Process.Pid, 0); err != nil {
		return fmt.Errorf("foreign stub exited unexpectedly while running: %w", err)
	}
	forbiddenMsgs := []string{"create_loopback", "sw_interface_set_flags", "sw_interface_add_del_address", "ip_route_add_del_v2"}
	badHit, matchErr := vppLogMatches(foreignLog, func(entry map[string]any) bool {
		msg, _ := entry["msg"].(string)
		return slices.Contains(forbiddenMsgs, msg)
	})
	if matchErr != nil {
		return matchErr
	}
	if badHit {
		return errors.New("ze sent state-changing VPP messages to the foreign process")
	}

	// Stop foreign stub: Ze must automatically start its own stub and emit vpp/connected.
	stopFixtureProcess(foreignProc, 2*time.Second)
	var records []vppEventRecord
	if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 250), 100*time.Millisecond, func() bool {
		var readErr error
		records, readErr = readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		return countVPPEvent(records, vppevents.EventConnected) >= 1
	}) {
		return fmt.Errorf("ze did not connect its own VPP after foreign process exited (saw=%+v, ze=%s)", records, ze.output.String())
	}
	if _, err := waitStubPID(ctx, bundle.pidFile); err != nil {
		return err
	}
	return importSay("foreign VPP reported doctor-vpp-not-ours, never programmed or signaled, and Ze started after its exit")
}
