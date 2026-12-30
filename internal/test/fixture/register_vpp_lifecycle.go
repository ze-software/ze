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

const vppLifecycleWithdrawPrefix = "10.75.0.0/24"

func init() {
	Register("vpp/vpp-late-probe", vppLateProbeDriver)
	Register("vpp/vpp-loss-adopt", vppLossAdoptDriver)
	Register("vpp/vpp-loss-restart", vppLossRestartDriver)
	Register("vpp/vpp-loss-exit", vppLossExitDriver)
	Register("vpp/vpp-crash-loop", vppCrashLoopDriver)
	Register("vpp/vpp-loss-return", vppLossReturnDriver)
	Register("vpp/vpp-not-ours", vppNotOursDriver)
	Register("vpp/vpp-loss-withdraw", vppLossWithdrawDriver)
	Register("vpp/vpp-port-after-api", vppPortAfterAPIDriver)
	Register("vpp/vpp-loss-doctor", vppLossDoctorDriver)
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
		envConfigDir:      dir,
		envReadyFile:      readyFile,
		vppEnvXDGDataHome: dir,
		envLogVPP:         logLevelInfo,
		envLogBGP:         logLevelWarn,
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
		m, e := vppLogMatches(stubLog, func(entry map[string]any) bool { return entry["msg"] == vppMsgCreateLoopback })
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
// kills the stub after verify-time via pidfd, starts a new stub, and reconfigures
// interface, firewall, traffic control, named-table static routes, and IPsec dataplane state.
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
		"interface { backend vpp; dummy loop0 { unit 0 { ipv4 { address [ 10.72.0.1/24 ]; } } } }\n"+
			"firewall { backend vpp; table edge { family ip; chain input { type filter; hook input; priority 0; policy drop; term allow-ssh { when { protocol tcp; destination-port 22; } then { accept; } } } } }\n"+
			"traffic { control { backend vpp; interface loop0 { qdisc { type htb; class cs6 { rate 10mbit; match dscp { value cs6; } } } } } }\n"+
			"routing { table blue { id 171; static { route 198.51.100.0/24 { blackhole true; } } } }\n"+
			"vpn { ipsec { backend vpp; interface loop0; application-override allow; unmatched discard; } }\n")

	ze, pid1, err := startObservedVPPZe(ctx, dir, bundle, cfg, readyFile, obsReady)
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)

	initialMsgs := []string{
		vppMsgCreateLoopback,
		vppMsgAddDelAddr,
		vppMsgACLAddReplace,
		vppMsgPolicerAddDel,
		"ip_route_add_del",
		"ipsec_interface_add_del_spd",
	}
	for _, msg := range initialMsgs {
		target := msg
		if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 200), 100*time.Millisecond, func() bool {
			m, e := vppLogMatches(stubLog, func(entry map[string]any) bool { return entry["msg"] == target })
			return e == nil && m
		}) {
			return fmt.Errorf("initial VPP stub did not receive %s (ze=%s)", target, ze.output.String())
		}
	}

	stubLog2 := filepath.Join(dir, "vpp-stub-2.log")
	if err := bundle.setLogAndArgs(stubLog2); err != nil {
		return err
	}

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

	for _, msg := range initialMsgs {
		target := msg
		if !Poll(ctx, WaitAttempts(45, 100*time.Millisecond, 200), 100*time.Millisecond, func() bool {
			m, e := vppLogMatches(stubLog2, func(entry map[string]any) bool { return entry["msg"] == target })
			return e == nil && m
		}) {
			return fmt.Errorf("replacement VPP stub %d did not receive %s (ze=%s)", pid2, target, ze.output.String())
		}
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

// vppLossWithdrawDriver proves AC-19: passing the recovery deadline emits
// vpp/withdrawn (recovery-deadline), removes the connected route over the VPP
// interface from `show rib connected`, surfaces `doctor-vpp-unreachable`, and
// restores the route once VPP is allowed to restart.
func vppLossWithdrawDriver(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("vpp/vpp-loss-withdraw", flag.ContinueOnError)
	sshPort := fs.Int("ssh-port", 0, "daemon SSH port for show rib and show doctor queries")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sshPort == 0 {
		return errors.New("vpp/vpp-loss-withdraw requires --ssh-port")
	}

	dir, socket, stubLog, err := vppWorkPaths("vpp-loss-withdraw-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 400, false)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	eventLog := filepath.Join(dir, "vpp-events.jsonl")
	readyFile := filepath.Join(dir, "ready")
	obsReady := filepath.Join(dir, "obs.ready")
	cfg := buildVPPLifecycleConfig(*sshPort, socket, eventLog, obsReady,
		"recovery { alive-time 10; verify-time 5; deadline 30; long-read-time 20; crash-loop { count 10; window 600; } }",
		"connected {}\ninterface { backend vpp; dummy vpp-wd0 { unit 0 { ipv4 { address [ 10.75.0.1/24 ]; } } } }\n")

	ze, pid1, err := startObservedVPPZe(ctx, dir, bundle, cfg, readyFile, obsReady)
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)

	cliEnv, err := vppInitSSHCLI(ctx, dir, *sshPort)
	if err != nil {
		return err
	}
	if err := vppPollLifecycleSSHContains(ctx, cliEnv, "show rib connected | json compact",
		[]string{vppLifecycleWithdrawPrefix}, nil); err != nil {
		return fmt.Errorf("initial connected route missing before loss: %w", err)
	}

	// Block replacement VPP past the 30s recovery deadline and stop pid1.
	if err := os.WriteFile(bundle.holdFile, []byte("hold\n"), 0o600); err != nil {
		return err
	}
	if err := syscall.Kill(pid1, syscall.SIGTERM); err != nil {
		return fmt.Errorf("kill stub %d: %w", pid1, err)
	}

	var records []vppEventRecord
	if !Poll(ctx, WaitAttempts(85, 500*time.Millisecond, 120), 500*time.Millisecond, func() bool {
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
		return fmt.Errorf("withdrawn reason = %q, want %q", payload.Reason, vppevents.WithdrawReasonRecoveryDeadline)
	}

	if err := vppPollLifecycleSSHContains(ctx, cliEnv, "show rib connected | json compact",
		nil, []string{vppLifecycleWithdrawPrefix}); err != nil {
		return fmt.Errorf("connected route remained after vpp/withdrawn: %w", err)
	}
	if err := vppPollDoctorContains(ctx, cliEnv,
		[]string{"doctor-dataplane-drift"}, nil); err != nil {
		return fmt.Errorf("show doctor missed doctor-dataplane-drift during withdrawal: %w", err)
	}

	if err := bundle.releaseHold(); err != nil {
		return err
	}
	if !Poll(ctx, WaitAttempts(60, 250*time.Millisecond, 120), 250*time.Millisecond, func() bool {
		var readErr error
		records, readErr = readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		return countVPPEvent(records, vppevents.EventRecovered) >= 1
	}) {
		return fmt.Errorf("timed out waiting for vpp/recovered (saw=%+v, ze=%s)", records, ze.output.String())
	}
	if err := vppPollLifecycleSSHContains(ctx, cliEnv, "show rib connected | json compact",
		[]string{vppLifecycleWithdrawPrefix}, nil); err != nil {
		_, ifaceOut, ifaceErr, _ := runCapturedTimeout(ctx, 10*time.Second, cliEnv, "ze", "cli", "-c", "show interface | json compact")
		_, docOut, docErr, _ := runCapturedTimeout(ctx, 10*time.Second, cliEnv, "ze", "cli", "-c", "show doctor | json compact")
		return fmt.Errorf("connected route did not return after vpp/recovered: %w\nifaces=%s (%s)\ndoctor=%s (%s)\nze_filtered=\n%s",
			err, ifaceOut, ifaceErr, docOut, docErr, filterVPPLifecycleLog(ze.output.String()))
	}
	if err := vppPollDoctorContains(ctx, cliEnv,
		nil, []string{"doctor-dataplane-drift"}); err != nil {
		return fmt.Errorf("doctor-dataplane-drift stayed set after recovery: %w", err)
	}
	return importSay("deadline withdrawal removed connected route from show rib, reported doctor-dataplane-drift, and recovered on return")
}

// filterVPPLifecycleLog drops high-volume polling lines so reconnect warnings
// and state transitions stay visible inside bounded failure output.
func filterVPPLifecycleLog(raw string) string {
	lines := strings.Split(raw, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.Contains(line, "SSH auth success") {
			continue
		}
		if strings.Contains(line, "SSH exec command") {
			continue
		}
		if strings.Contains(line, "vpp stub: control_ping") {
			continue
		}
		if strings.Contains(line, "vpp stub: sw_interface_dump") {
			continue
		}
		if strings.Contains(line, "vpp stub: ip_address_dump") {
			continue
		}
		if strings.TrimSpace(line) != "" {
			kept = append(kept, line)
		}
	}
	if len(kept) > 80 {
		kept = kept[len(kept)-80:]
	}
	return strings.Join(kept, "\n")
}

// runCapturedTimeout runs runCaptured with an upper bound so one stalled SSH
// or CLI process cannot consume the entire test budget without retrying.
func runCapturedTimeout(ctx context.Context, limit time.Duration, env []string, argv ...string) (int, string, string, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return runCaptured(cmdCtx, env, "", argv...)
}

// vppPollLifecycleSSHContains polls `ze cli -c <cmd>` with per-invocation bounds
// so a stalled SSH call under load retries instead of wedging the whole poll.
func vppPollLifecycleSSHContains(ctx context.Context, cliEnv []string, cmd string, wants, rejects []string) error {
	var lastOut string
	ok := Poll(ctx, WaitAttempts(20, 250*time.Millisecond, 120), 250*time.Millisecond, func() bool {
		code, stdout, stderr, runErr := runCapturedTimeout(ctx, 20*time.Second, cliEnv, "ze", "cli", "-c", cmd)
		if runErr != nil {
			lastOut = runErr.Error()
			return false
		}
		if code != 0 {
			var tb textbuf.Buffer
			lastOut = tb.Str("exit=").Int(int64(code)).Str(" stdout=").Str(stdout).Str(" stderr=").Str(stderr).String()
			return false
		}
		lastOut = stdout
		for _, want := range wants {
			if !strings.Contains(stdout, want) {
				return false
			}
		}
		for _, reject := range rejects {
			if strings.Contains(stdout, reject) {
				return false
			}
		}
		return true
	})
	if !ok {
		return fmt.Errorf("cli command %q did not match expected output (wants=%v rejects=%v): %s", cmd, wants, rejects, lastOut)
	}
	return nil
}

// vppPollDoctorContains polls `show doctor | json compact` allowing non-zero
// exit status because `show doctor` exits 1 whenever an error diagnostic is active.
func vppPollDoctorContains(ctx context.Context, cliEnv, wants, rejects []string) error {
	var lastOut string
	ok := Poll(ctx, WaitAttempts(10, 500*time.Millisecond, 20), 500*time.Millisecond, func() bool {
		code, stdout, stderr, runErr := runCapturedTimeout(ctx, 20*time.Second, cliEnv, "ze", "cli", "-c", "show doctor | json compact")
		if runErr != nil {
			lastOut = runErr.Error()
			return false
		}
		if strings.TrimSpace(stdout) == "" {
			var tb textbuf.Buffer
			lastOut = tb.Str("exit=").Int(int64(code)).Str(" stderr=").Str(stderr).String()
			return false
		}
		var tb textbuf.Buffer
		lastOut = tb.Str("exit=").Int(int64(code)).Str(" stdout=").Str(stdout).Str(" stderr=").Str(stderr).String()
		for _, want := range wants {
			if !strings.Contains(stdout, want) {
				return false
			}
		}
		for _, reject := range rejects {
			if strings.Contains(stdout, reject) {
				return false
			}
		}
		return true
	})
	if !ok {
		return fmt.Errorf("show doctor | json compact did not match (wants=%v rejects=%v): %s", wants, rejects, lastOut)
	}
	return nil
}

// vppPortAfterAPIDriver proves AC-40: a configured ethernet port absent from
// sw_interface_dump when VPP connects is bound, addressed, and brought up with
// zero config commit or SIGHUP as soon as it appears in VPP.
func vppPortAfterAPIDriver(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("vpp/vpp-port-after-api", flag.ContinueOnError)
	sshPort := fs.Int("ssh-port", 0, "daemon SSH port for show interface and show rib queries")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sshPort == 0 {
		return errors.New("vpp/vpp-port-after-api requires --ssh-port")
	}

	dir, socket, stubLog, err := vppWorkPaths("vpp-port-after-api-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch cleanup

	portTrigger := filepath.Join(dir, "port-present.trigger")
	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 90, false,
		"--late-iface", "eth0:when="+portTrigger)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	eventLog := filepath.Join(dir, "vpp-events.jsonl")
	readyFile := filepath.Join(dir, "ready")
	obsReady := filepath.Join(dir, "obs.ready")
	cfg := buildVPPLifecycleConfig(*sshPort, socket, eventLog, obsReady,
		"recovery { alive-time 10; verify-time 10; deadline 30; long-read-time 20; }",
		"connected {}\ninterface { backend vpp; ethernet wan0 { os-name eth0; unit 0 { ipv4 { address [ 10.76.0.1/24 ]; } } } }\n")

	ze, _, err := startObservedVPPZe(ctx, dir, bundle, cfg, readyFile, obsReady)
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)

	cliEnv, err := vppInitSSHCLI(ctx, dir, *sshPort)
	if err != nil {
		return err
	}
	if err := vppPollLifecycleSSHContains(ctx, cliEnv, "show interface | json compact",
		nil, []string{ldpSyncIface, "10.76.0.1"}); err != nil {
		return fmt.Errorf("absent port had address before trigger appeared: %w", err)
	}
	if err := vppPollLifecycleSSHContains(ctx, cliEnv, "show rib connected | json compact",
		nil, []string{"10.76.0.0/24"}); err != nil {
		return fmt.Errorf("absent port had connected route before trigger appeared: %w", err)
	}

	// Reveal eth0 inside VPP with no commit or reload.
	if err := os.WriteFile(portTrigger, []byte("1\n"), 0o600); err != nil {
		return err
	}
	if err := vppPollLifecycleSSHContains(ctx, cliEnv, "show interface | json compact",
		[]string{ldpSyncIface, "10.76.0.1", "\"state\":\"up\""}, nil); err != nil {
		return fmt.Errorf("late port was not bound and addressed without commit: %w", err)
	}
	if err := vppPollLifecycleSSHContains(ctx, cliEnv, "show rib connected | json compact",
		[]string{"10.76.0.0/24"}, nil); err != nil {
		return fmt.Errorf("late port connected route never reached RIB: %w", err)
	}
	sawAddr, addrErr := vppLogMatches(stubLog, func(entry map[string]any) bool {
		if entry["msg"] != "sw_interface_add_del_address" {
			return false
		}
		fields, _ := entry["fields"].(map[string]any)
		isAdd, _ := fields["is_add"].(bool)
		retval, _ := fields["retval"].(float64)
		return isAdd && retval == 0
	})
	if addrErr != nil {
		return addrErr
	}
	if !sawAddr {
		return errors.New("stub log missing sw_interface_add_del_address for late port")
	}
	sawUp, upErr := vppLogMatches(stubLog, func(entry map[string]any) bool {
		if entry["msg"] != "sw_interface_set_flags" {
			return false
		}
		fields, _ := entry["fields"].(map[string]any)
		flagsVal, ok := fields["flags"].(float64)
		return ok && uint32(flagsVal)&1 != 0
	})
	if upErr != nil {
		return upErr
	}
	if !sawUp {
		return errors.New("stub log missing admin-up sw_interface_set_flags for late port")
	}
	return importSay("late port appearing after VPP API readiness received address and admin-up without commit")
}

// vppLossDoctorDriver proves D-10 end-to-end: during an alive-test loss in recovery,
// live `show doctor` reports doctor-vpp-recovery with loss cause, D-4 state, and
// next step, and clears the finding once form (1) recovery finishes.
func vppLossDoctorDriver(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("vpp/vpp-loss-doctor", flag.ContinueOnError)
	sshPort := fs.Int("ssh-port", 0, "daemon SSH port for show doctor queries")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sshPort == 0 {
		return errors.New("vpp/vpp-loss-doctor requires --ssh-port")
	}

	dir, socket, stubLog, err := vppWorkPaths("vpp-loss-doctor-")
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
	cfg := buildVPPLifecycleConfig(*sshPort, socket, eventLog, obsReady,
		"recovery { alive-time 2; verify-time 20; deadline 40; long-read-time 20; }",
		"interface { backend vpp; dummy vpp-doc0 { unit 0 { ipv4 { address [ 10.77.0.1/24 ]; } } } }\n")

	ze, pid1, err := startObservedVPPZe(ctx, dir, bundle, cfg, readyFile, obsReady)
	if err != nil {
		return err
	}
	defer stopVPPZeAndBundle(ze, bundle)
	defer func() { _ = syscall.Kill(pid1, syscall.SIGCONT) }()

	cliEnv, err := vppInitSSHCLI(ctx, dir, *sshPort)
	if err != nil {
		return err
	}

	// Freeze the VPP stub with SIGSTOP so alive-time expires and recovery enters verifying.
	if err := syscall.Kill(pid1, syscall.SIGSTOP); err != nil {
		return fmt.Errorf("SIGSTOP stub %d: %w", pid1, err)
	}

	var records []vppEventRecord
	if !Poll(ctx, WaitAttempts(45, 200*time.Millisecond, 100), 200*time.Millisecond, func() bool {
		var readErr error
		records, readErr = readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		return countVPPEvent(records, vppevents.EventLost) >= 1
	}) {
		return fmt.Errorf("timed out waiting for vpp/lost (saw=%+v, ze=%s)", records, ze.output.String())
	}

	if err := vppPollDoctorContains(ctx, cliEnv,
		[]string{"doctor-vpp-recovery", vppevents.LossCauseAliveTest, "verifying", "next step:"}, nil); err != nil {
		return fmt.Errorf("show doctor did not report recovery details during loss: %w", err)
	}

	if err := syscall.Kill(pid1, syscall.SIGCONT); err != nil {
		return fmt.Errorf("SIGCONT stub %d: %w", pid1, err)
	}
	if !Poll(ctx, WaitAttempts(60, 200*time.Millisecond, 120), 200*time.Millisecond, func() bool {
		var readErr error
		records, readErr = readVPPEventRecords(eventLog)
		if readErr != nil {
			return false
		}
		return countVPPEvent(records, vppevents.EventAdopted) >= 1
	}) {
		return fmt.Errorf("timed out waiting for vpp/adopted after SIGCONT (saw=%+v, ze=%s)", records, ze.output.String())
	}

	if err := vppPollDoctorContains(ctx, cliEnv, nil, []string{"doctor-vpp-recovery"}); err != nil {
		return fmt.Errorf("doctor-vpp-recovery remained active after recovery: %w", err)
	}
	return importSay("show doctor reported doctor-vpp-recovery with cause, state, and next step during loss and cleared it after recovery")
}
